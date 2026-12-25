//go:build browser

package e2e

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	mockcontainer "webridge/apps/server/_mocks/webridge/apps/server/builder/container"
	"webridge/apps/server/api/handler"
	"webridge/apps/server/api/router"
	"webridge/apps/server/builder/container"
	"webridge/apps/server/component"
	"webridge/apps/server/tests/internal/testutil"
)

func TestInstanceConsole(t *testing.T) {
	runtime := mockcontainer.NewMockRuntime(t)
	// Desktop stops before deleting. Mobile deletes a running instance.
	var running atomic.Bool
	var starts int
	runtime.EXPECT().Start(mock.Anything, mock.Anything).Run(func(_ context.Context, spec container.Spec) {
		want := "false"
		if starts == 0 {
			want = "true"
		}
		require.Equal(t, want, spec.Environment["WMPF_DEBUG_MAIN"])
		starts++
		running.Store(true)
	}).Return(nil).Twice()
	runtime.EXPECT().Stop(mock.Anything, mock.Anything).Run(func(context.Context, container.Spec) { running.Store(false) }).Return(nil).Once()
	runtime.EXPECT().Remove(mock.Anything, mock.Anything).Run(func(context.Context, container.Spec) { running.Store(false) }).Return(nil).Twice()
	runtime.EXPECT().Inspect(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, s container.Spec) (container.State, error) {
		if running.Load() {
			return container.State{Exists: true, Running: true, Ready: true, BootID: s.InstanceID}, nil
		}
		return container.State{}, nil
	})
	testutil.InitDB(t, ":memory:")
	c := component.NewInstanceComponentWithRuntime(runtime, "")
	runBrowser(t, c, nil, "mock")
}

func runBrowser(t *testing.T, c component.Instance, build component.ImageBuild, mode string) {
	api := router.NewWithHandler(handler.NewTestInstanceHandler(c, build, mode))
	defer api.Close()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); api.Run(ctx) }()
	defer func() { cancel(); <-done }()
	server := httptest.NewServer(api)
	defer server.Close()
	cmd := exec.CommandContext(ctx, "node", "--import", "tsx", "browser.ts")
	cmd.Env = append(os.Environ(), "WEBRIDGE_TEST_URL="+server.URL, "WEBRIDGE_TEST_RUNTIME="+mode)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	require.NoError(t, cmd.Run())
}
