package database_test

import (
	"path/filepath"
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
		PublicID: "i1", Name: "实例 'A'", CreateKey: "create",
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

func TestInstancePersistenceAndCreateRetry(t *testing.T) {
	ctx := t.Context()
	config := database.DBConfig{DSN: filepath.Join(t.TempDir(), "instances.db")}
	db, err := database.NewDB(ctx, config)
	require.NoError(t, err)
	instances := database.NewInstanceStoreWithDB(db)
	for j, name := range []string{"alpha", "beta"} {
		i, err := instances.Create(ctx, &database.Instance{
			PublicID: "inst_" + name, Name: name, CreateKey: name,
			Environment: map[string]string{"MCP_TOKEN": name + "-token", "WEBRIDGE_API_KEY": name + "-key", "EXAMPLE": "a=b 空格"},
		})
		require.NoError(t, err)
		require.Equal(t, int64(j+1), i.ID)
	}
	require.NoError(t, db.Close())

	db, err = database.NewDB(ctx, config)
	require.NoError(t, err)
	defer db.Close()
	instances = database.NewInstanceStoreWithDB(db)
	saved, err := instances.FindByPublicID(ctx, "inst_beta")
	require.NoError(t, err)
	require.Equal(t, int64(2), saved.ID)
	require.Equal(t, "beta", saved.Name)
	require.Equal(t, map[string]string{"MCP_TOKEN": "beta-token", "WEBRIDGE_API_KEY": "beta-key", "EXAMPLE": "a=b 空格"}, saved.Environment)
	replayed, err := instances.Create(ctx, &database.Instance{
		PublicID: "ignored", Name: "beta", CreateKey: "beta", Environment: map[string]string{"MCP_TOKEN": "changed"},
	})
	require.NoError(t, err)
	require.Equal(t, saved, replayed)
	_, err = instances.Create(ctx, &database.Instance{
		PublicID: "ignored", Name: "beta", CreateKey: "beta", Environment: map[string]string{"WMPF_DEBUG_MAIN": "true"},
	})
	require.ErrorIs(t, err, types.ErrConflict)
}
