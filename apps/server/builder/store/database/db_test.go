package database_test

import (
	"database/sql"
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

func TestReopenDoesNotRepeatMigrations(t *testing.T) {
	ctx := t.Context()
	config := database.DBConfig{DSN: filepath.Join(t.TempDir(), "database.db")}
	db, err := database.NewDB(ctx, config)
	require.NoError(t, err)
	applied, err := migrations.NewMigrator(db.BunDB).AppliedMigrations(ctx)
	require.NoError(t, err)
	require.Len(t, applied, len(migrations.Migrations.Sorted()))
	require.NoError(t, db.Close())

	db, err = database.NewDB(ctx, config)
	require.NoError(t, err)
	defer db.Close()
	reopened, err := migrations.NewMigrator(db.BunDB).AppliedMigrations(ctx)
	require.NoError(t, err)
	require.Equal(t, applied, reopened)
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

func TestEnvironmentMigrationPreservesExistingInstances(t *testing.T) {
	ctx := t.Context()
	config := database.DBConfig{DSN: filepath.Join(t.TempDir(), "legacy.db")}
	db, err := database.NewDB(ctx, config)
	require.NoError(t, err)
	migrator := migrations.NewMigrator(db.BunDB)
	applied, err := migrator.AppliedMigrations(ctx)
	require.NoError(t, err)
	// Recreate the schema and migration history from before environment storage.
	for _, migration := range applied {
		if migration.Name == "20261224000000" {
			_, err := db.Core.ExecContext(ctx, "ALTER TABLE instances DROP COLUMN environment")
			require.NoError(t, err)
			require.NoError(t, migrator.MarkUnapplied(ctx, &migration))
		}
	}
	_, err = db.Core.ExecContext(ctx, `INSERT INTO instances (public_id, name, create_key, created_at, updated_at)
		VALUES ('legacy', 'original', 'legacy-create', 'before', 'before')`)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	db, err = database.NewDB(ctx, config)
	require.NoError(t, err)
	defer db.Close()
	var name, state string
	var environment sql.NullString
	err = db.Core.QueryRowContext(ctx, "SELECT name, state, environment FROM instances WHERE public_id = 'legacy'").Scan(&name, &state, &environment)
	require.NoError(t, err)
	require.Equal(t, "original", name)
	require.Equal(t, "STOPPED", state)
	require.False(t, environment.Valid)
}
