//go:build windows && wslc

package integration_test

import (
	"bytes"
	"context"
	"image/png"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"webridge/apps/server/builder/container"
	"webridge/apps/server/builder/worker"
	"webridge/apps/server/common/config"
	"webridge/apps/server/component"
)

// Run explicitly with a local webridge/wechat:local image. No frame is saved.
func TestWSLCWorker(t *testing.T) {
	key := uuid.NewString()
	t.Setenv("WEBRIDGE_API_KEY", key)
	cfg := &config.Config{Runtime: "wslc", DBPath: filepath.Join(t.TempDir(), "instances.db")}
	ctx := t.Context()
	initial, err := component.NewInstanceComponent(cfg)
	require.NoError(t, err)
	instance, err := initial.Create(ctx, uuid.NewString(), "worker test")
	require.NoError(t, err)
	start, err := initial.Submit(ctx, instance.ID, "start", uuid.NewString())
	require.NoError(t, err)
	require.NoError(t, initial.Close())

	// Reopen the same SQLite file to recover the pending start.
	c, err := component.NewInstanceComponent(cfg)
	require.NoError(t, err)
	rt := container.NewWSLC()
	spec := container.Spec{InstanceID: instance.ID}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		require.NoError(t, rt.Stop(cleanup, spec))
	})
	runController(t, c)
	for generation := 1; generation <= 2; generation++ {
		if generation > 1 {
			start, err = c.Submit(ctx, instance.ID, "start", uuid.NewString())
			require.NoError(t, err)
		}
		require.Equal(t, "SUCCEEDED", waitForOperation(t, c, start.ID).Status)
		detail, err := c.Get(ctx, instance.ID)
		require.NoError(t, err)
		require.Equal(t, "RUNNING", detail.State, "%s", detail.LastError)
		require.Equal(t, generation, detail.Generation)
		require.Empty(t, detail.WorkerError)
		require.NotNil(t, detail.WeChat)
		require.True(t, detail.WeChat.ProcessRunning)
		state, err := rt.Inspect(ctx, spec)
		require.NoError(t, err)
		require.Equal(t, detail.Boot, state.BootID)
		client := worker.NewClient(state.WorkerPort, key)
		require.NoError(t, client.Health(ctx))
		require.EventuallyWithT(t, func(check *assert.CollectT) {
			status, err := client.Status(ctx)
			require.NoError(check, err)
			require.True(check, status.WindowReady)
			frame, err := client.Frame(ctx)
			require.NoError(check, err)
			cfg, err := png.DecodeConfig(bytes.NewReader(frame))
			require.NoError(check, err)
			require.EqualValues(check, status.Window.Width, cfg.Width)
			require.EqualValues(check, status.Window.Height, cfg.Height)
		}, 10*time.Second, 300*time.Millisecond)
		stop, err := c.Submit(ctx, instance.ID, "stop", uuid.NewString())
		require.NoError(t, err)
		require.Equal(t, "SUCCEEDED", waitForOperation(t, c, stop.ID).Status)
		stopped, err := c.Get(ctx, instance.ID)
		require.NoError(t, err)
		require.Equal(t, "STOPPED", stopped.State)
		require.Nil(t, stopped.WeChat)
	}
}
