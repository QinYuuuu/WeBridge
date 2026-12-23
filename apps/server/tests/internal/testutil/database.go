package testutil

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"webridge/apps/server/builder/store/database"
)

// InitDB installs a test database until cleanup. Call the returned function
// earlier when a test needs to reopen the file to simulate a server restart.
func InitDB(t *testing.T, path string) func() {
	t.Helper()
	previous := database.GetDB()
	require.NoError(t, database.InitDB(database.DBConfig{DSN: path}))
	db := database.GetDB()
	closeDB := sync.OnceFunc(func() {
		database.SetDB(previous)
		require.NoError(t, db.Close())
	})
	t.Cleanup(closeDB)
	return closeDB
}
