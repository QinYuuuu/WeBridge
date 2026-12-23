//go:build windows && browser && wslc

package e2e

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"webridge/apps/server/builder/container"
	"webridge/apps/server/common/config"
	"webridge/apps/server/component"
)

// Never capture browser screenshots of a real login window.
func TestWSLCPreview(t *testing.T) {
	t.Setenv("SHOT_DIR", "")
	path := t.TempDir() + "/browser.db"
	cfg := &config.Config{Runtime: "wslc", DBPath: path, WorkerAPIKey: uuid.NewString()}
	c, err := component.NewInstanceComponent(cfg)
	require.NoError(t, err)
	t.Cleanup(func() {
		// runBrowser closes its controller even on failure.
		db, err := component.NewInstanceComponent(cfg)
		require.NoError(t, err)
		defer db.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		items, err := db.List(ctx)
		require.NoError(t, err)
		rt := container.NewWSLC(cfg.WorkerAPIKey)
		for _, item := range items {
			require.NoError(t, rt.Remove(ctx, container.Spec{InstanceID: item.ID}))
		}
		if !t.Failed() {
			require.Empty(t, items, "deleted instances must stay hidden after reopening the database")
		}
	})
	runBrowser(t, c, "wslc")
}
