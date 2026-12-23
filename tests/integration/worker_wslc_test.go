//go:build windows && wslc

package integration_test

import (
	"bytes"
	"context"
	"image/png"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"webridge/apps/server/builder/container"
	"webridge/apps/server/builder/worker"
	"webridge/apps/server/common/config"
	"webridge/apps/server/common/types"
	"webridge/apps/server/component"
)

// Run explicitly with a local webridge/wechat:local image. No frame is saved.
func TestWSLCWorker(t *testing.T) {
	key := uuid.NewString()
	t.Chdir(t.TempDir())
	t.Setenv("WEBRIDGE_API_KEY", "ignored-host-key")
	require.NoError(t, os.WriteFile("config.toml", []byte("WEBRIDGE_API_KEY = '"+key+"'\n"), 0600))
	cfg, err := config.Load()
	require.NoError(t, err)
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
	rt := container.NewWSLC(cfg.WorkerAPIKey)
	spec := container.Spec{InstanceID: instance.ID}
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		require.NoError(t, rt.Stop(cleanup, spec))
	})
	runController(t, c)
	token := uuid.NewString()
	var oldPreview string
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
		if oldPreview != "" {
			_, err := c.PreviewFrame(ctx, instance.ID, oldPreview, token)
			require.ErrorIs(t, err, types.ErrNotFound)
		}
		preview, err := c.OpenPreview(ctx, instance.ID, token, uuid.NewString())
		require.NoError(t, err)
		require.EventuallyWithT(t, func(check *assert.CollectT) {
			status, err := client.Status(ctx)
			require.NoError(check, err)
			require.True(check, status.WindowReady)
			frame, err := c.PreviewFrame(ctx, instance.ID, preview.ID, token)
			require.NoError(check, err)
			require.True(check, frame.LoginQR, "expected a fresh login QR")
			cfg, err := png.DecodeConfig(bytes.NewReader(frame.PNG))
			require.NoError(check, err)
			require.EqualValues(check, status.Window.Width, cfg.Width)
			require.EqualValues(check, status.Window.Height, cfg.Height)
		}, 20*time.Second, 300*time.Millisecond)
		// Only the temporary test container is inspected. No desktop pixels
		// are read through VNC or written to disk.
		containerID, _, _ := strings.Cut(state.BootID, "@")
		checkVNC := func(want bool) {
			t.Helper()
			require.Eventually(t, func() bool {
				out, err := exec.CommandContext(ctx, "wslc.exe", "exec", containerID,
					"sh", "-c", "cat /proc/[0-9]*/comm").Output()
				return err == nil && strings.Contains(string(out), "X0tigervnc") == want
			}, 5*time.Second, 200*time.Millisecond)
		}
		checkVNC(false)
		controlCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		t.Cleanup(cancel)
		control, err := c.OpenControl(controlCtx, instance.ID, preview.ID, token)
		require.NoError(t, err)
		checkVNC(true)
		header := make([]byte, 12)
		_, err = io.ReadFull(control, header)
		require.NoError(t, err)
		require.Equal(t, "RFB 003.008\n", string(header))
		_, err = client.Control(controlCtx)
		require.ErrorIs(t, err, types.ErrBusy)
		require.NoError(t, c.ClosePreview(instance.ID, preview.ID, token))
		checkVNC(false)
		require.NoError(t, control.Close())
		preview, err = c.OpenPreview(ctx, instance.ID, token, uuid.NewString())
		require.NoError(t, err)
		oldPreview = preview.ID
		stop, err := c.Submit(ctx, instance.ID, "stop", uuid.NewString())
		require.NoError(t, err)
		require.Equal(t, "SUCCEEDED", waitForOperation(t, c, stop.ID).Status)
		stopped, err := c.Get(ctx, instance.ID)
		require.NoError(t, err)
		require.Equal(t, "STOPPED", stopped.State)
		require.Nil(t, stopped.WeChat)
		_, err = c.PreviewFrame(ctx, instance.ID, preview.ID, token)
		require.ErrorIs(t, err, types.ErrNotFound)
	}
}
