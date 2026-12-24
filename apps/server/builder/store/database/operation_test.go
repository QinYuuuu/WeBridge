package database_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"webridge/apps/server/builder/store/database"
	"webridge/apps/server/common/types"
)

func TestOperationPersistenceAndInstanceRelation(t *testing.T) {
	ctx := t.Context()
	config := database.DBConfig{DSN: filepath.Join(t.TempDir(), "operations.db")}
	db, err := database.NewDB(ctx, config)
	require.NoError(t, err)
	instances := database.NewInstanceStoreWithDB(db)
	operations := database.NewOperationStoreWithDB(db)
	for j, name := range []string{"alpha", "beta"} {
		i, err := instances.Create(ctx, &database.Instance{
			PublicID: "inst_" + name, Name: name, CreateKey: name,
			Environment: map[string]string{"EXAMPLE": name},
		})
		require.NoError(t, err)
		op, err := operations.Enqueue(ctx, i.PublicID, &database.Operation{
			PublicID: "op_" + name, Kind: "start", RequestKey: "start",
		}, "RUNNING", "STARTING")
		require.NoError(t, err)
		require.Equal(t, int64(j+1), op.ID)
		require.Equal(t, i.ID, op.InstanceID)
		require.Equal(t, op.PublicID, op.Instance.Pending)
	}
	require.NoError(t, db.Close())

	db, err = database.NewDB(ctx, config)
	require.NoError(t, err)
	defer db.Close()
	op, err := database.NewOperationStoreWithDB(db).FindByPublicID(ctx, "op_beta")
	require.NoError(t, err)
	require.Equal(t, int64(2), op.ID)
	require.Equal(t, "QUEUED", op.Status)
	require.Equal(t, op.InstanceID, op.Instance.ID)
	require.Equal(t, "inst_beta", op.Instance.PublicID)
	require.Equal(t, "op_beta", op.Instance.Pending)
	require.Equal(t, map[string]string{"EXAMPLE": "beta"}, op.Instance.Environment)
}

func TestEnqueueRollsBackOnInstanceUpdateFailure(t *testing.T) {
	ctx := t.Context()
	db, err := database.NewDB(ctx, database.DBConfig{DSN: ":memory:"})
	require.NoError(t, err)
	defer db.Close()
	instances := database.NewInstanceStoreWithDB(db)
	operations := database.NewOperationStoreWithDB(db)
	i, err := instances.Create(ctx, &database.Instance{PublicID: "i1", CreateKey: "create"})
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
