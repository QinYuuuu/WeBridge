//go:build windows && browser && wslc

package e2e

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"webridge/apps/server/builder/container"
	"webridge/apps/server/builder/store/database"
	"webridge/apps/server/common/config"
	"webridge/apps/server/component"
	"webridge/apps/server/tests/internal/testutil"
)

// Never capture browser screenshots of a real login window.
func TestWSLCPreview(t *testing.T) {
	t.Setenv("SHOT_DIR", "")
	path := t.TempDir() + "/browser.db"
	cfg := &config.Config{Runtime: "wslc", DBPath: path, WorkerAPIKey: uuid.NewString()}
	cfg.WorkerConfig.Path = filepath.Join(filepath.Dir(path), "worker-config.toml")
	require.NoError(t, os.WriteFile(cfg.WorkerConfig.Path, []byte("WEBRIDGE_API_KEY = '"+cfg.WorkerAPIKey+"'\n"), 0600))
	closeDB := testutil.InitDB(t, path)
	c, err := component.NewInstanceComponent(cfg)
	require.NoError(t, err)
	t.Cleanup(func() {
		// runBrowser closes its controller even on failure.
		closeDB()
		testutil.InitDB(t, path)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		items, err := database.NewInstanceStore().List(ctx)
		require.NoError(t, err)
		rt := container.NewWSLC(cfg.WorkerAPIKey, cfg.WMPFEnabled, cfg.WorkerConfig.Path)
		for _, item := range items {
			require.NoError(t, rt.Remove(ctx, container.Spec{InstanceID: item.PublicID}))
		}
		if !t.Failed() {
			require.Empty(t, items, "deleted instances must stay hidden after reopening the database")
		}
	})
	runBrowser(t, c, "wslc")
}
