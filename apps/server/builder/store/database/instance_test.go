package database_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"webridge/apps/server/builder/store/database"
	"webridge/apps/server/common/types"
)

func TestFinishOnlyAppliesToCurrentOperation(t *testing.T) {
	ctx := t.Context()
	previous := database.GetDB()
	require.NoError(t, database.InitDB(database.DBConfig{DSN: ":memory:"}))
	defer database.SetDB(previous)
	db := database.GetDB()
	defer db.Close()
	instances, operations := database.NewInstanceStore(), database.NewOperationStore()
	initial, err := instances.Create(ctx, &database.Instance{
		PublicID: "i1", Name: "实例 'A'", Profile: "p1", CreateKey: "create",
	})
	require.NoError(t, err)
	require.Equal(t, "STOPPED", initial.State)
	require.Equal(t, "实例 'A'", initial.Name)
	op, err := operations.Enqueue(ctx, initial.PublicID, &database.Operation{
		PublicID: "op1", Kind: "start", RequestKey: "start-1",
	}, "RUNNING", "STARTING")
	require.NoError(t, err)

	// An inspection started before Enqueue must not clear the new pending operation.
	require.NoError(t, instances.Finish(ctx, initial, "", ""))
	current, err := instances.FindByID(ctx, initial.ID)
	require.NoError(t, err)
	require.Equal(t, op.PublicID, current.Pending)
	require.Equal(t, "STARTING", current.State)

	// If writing the operation fails, the instance update must roll back too.
	_, err = db.Core.ExecContext(ctx, `CREATE TRIGGER fail_finish BEFORE UPDATE ON operations
		BEGIN SELECT RAISE(ABORT, 'failed to finish'); END`)
	require.NoError(t, err)
	current.State = "RUNNING"
	require.ErrorContains(t, instances.Finish(ctx, current, "SUCCEEDED", "confirmed"), "failed to finish")
	saved, err := instances.FindByID(ctx, initial.ID)
	require.NoError(t, err)
	require.Equal(t, op.PublicID, saved.Pending)
	require.Equal(t, "STARTING", saved.State)
	_, err = db.Core.ExecContext(ctx, "DROP TRIGGER fail_finish")
	require.NoError(t, err)
	require.NoError(t, instances.Finish(ctx, current, "SUCCEEDED", "confirmed"))
	require.NoError(t, operations.MarkRunning(ctx, op.PublicID))
	savedOp, err := operations.FindByPublicID(ctx, op.PublicID)
	require.NoError(t, err)
	require.Equal(t, "SUCCEEDED", savedOp.Status)
}

func TestEnqueueRollsBackOnInstanceUpdateFailure(t *testing.T) {
	ctx := t.Context()
	db, err := database.NewDB(ctx, database.DBConfig{DSN: ":memory:"})
	require.NoError(t, err)
	defer db.Close()
	instances := database.NewInstanceStoreWithDB(db)
	operations := database.NewOperationStoreWithDB(db)
	i, err := instances.Create(ctx, &database.Instance{PublicID: "i1", Profile: "p1", CreateKey: "create"})
	require.NoError(t, err)
	_, err = db.Core.ExecContext(ctx, `CREATE TRIGGER fail_enqueue BEFORE UPDATE ON instances
		BEGIN SELECT RAISE(ABORT, 'failed to enqueue'); END`)
	require.NoError(t, err)
	_, err = operations.Enqueue(ctx, i.PublicID, &database.Operation{
		PublicID: "op1", Kind: "start", RequestKey: "request",
	}, "RUNNING", "STARTING")
	require.ErrorContains(t, err, "failed to enqueue")
	_, err = operations.FindByPublicID(ctx, "op1")
	require.ErrorIs(t, err, types.ErrNotFound)
}
