package database_test

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"webridge/apps/server/builder/store/database"
	"webridge/apps/server/builder/store/database/migrations"
)

func TestInitDBRejectsDirectory(t *testing.T) {
	previous := database.GetDB()
	require.Error(t, database.InitDB(database.DBConfig{DSN: t.TempDir()}))
	require.Same(t, previous, database.GetDB())
}

func TestAutoIncrementIDsAndReopen(t *testing.T) {
	ctx := t.Context()
	config := database.DBConfig{DSN: filepath.Join(t.TempDir(), "instances.db")}
	db, err := database.NewDB(ctx, config)
	require.NoError(t, err)
	instances := database.NewInstanceStoreWithDB(db)
	operations := database.NewOperationStoreWithDB(db)
	for j, name := range []string{"alpha", "beta"} {
		i, err := instances.Create(ctx, &database.Instance{
			PublicID: "inst_" + name, Name: name, CreateKey: name,
		})
		require.NoError(t, err)
		require.Equal(t, int64(j+1), i.ID)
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
	op, err := database.NewOperationStoreWithDB(db).FindByPublicID(ctx, "op_beta")
	require.NoError(t, err)
	require.Equal(t, "inst_beta", op.Instance.PublicID)
	require.Equal(t, "op_beta", op.Instance.Pending)
	applied, err := migrations.NewMigrator(db.BunDB).AppliedMigrations(ctx)
	require.NoError(t, err)
	require.Len(t, applied, len(migrations.Migrations.Sorted()))
	require.NoError(t, db.Close())
}

func TestMigrationRollbackAndReapply(t *testing.T) {
	ctx := t.Context()
	db, err := database.NewDB(ctx, database.DBConfig{DSN: ":memory:"})
	require.NoError(t, err)
	defer db.Close()
	migrator := migrations.NewMigrator(db.BunDB)
	checkSchema := func(want int) {
		t.Helper()
		var count int
		err := db.Core.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_master WHERE type = 'table'
			AND name IN ('instances', 'operations') AND sql LIKE '%PRIMARY KEY AUTOINCREMENT%'`).Scan(&count)
		require.NoError(t, err)
		require.Equal(t, want, count)
	}
	checkSchema(2)
	_, err = migrator.Rollback(ctx)
	require.NoError(t, err)
	checkSchema(0)
	_, err = migrator.Migrate(ctx)
	require.NoError(t, err)
	checkSchema(2)
	_, err = db.Core.NewInsert().Model(&database.Operation{PublicID: "op1", InstanceID: 42}).Exec(ctx)
	require.ErrorContains(t, err, "FOREIGN KEY constraint failed")
}
