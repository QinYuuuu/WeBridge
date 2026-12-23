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

	mockcontainer "webridge/_mocks/webridge/apps/server/builder/container"
	"webridge/apps/server/api/router"
	"webridge/apps/server/builder/container"
	"webridge/apps/server/builder/store/database"
	"webridge/apps/server/component"
)

func TestInstanceConsole(t *testing.T) {
	db, err := database.NewDB(t.Context(), database.DBConfig{DSN: ":memory:"})
	require.NoError(t, err)
	defer db.Close()
	runtime := mockcontainer.NewMockRuntime(t)
	// The desktop and mobile scenarios each start and stop one instance.
	var running atomic.Bool
	runtime.EXPECT().Start(mock.Anything, mock.Anything).Run(func(context.Context, container.Spec) { running.Store(true) }).Return(nil).Twice()
	runtime.EXPECT().Stop(mock.Anything, mock.Anything).Run(func(context.Context, container.Spec) { running.Store(false) }).Return(nil).Twice()
	runtime.EXPECT().Inspect(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, s container.Spec) (container.State, error) {
		if running.Load() {
			return container.State{Exists: true, Running: true, Ready: true, BootID: s.InstanceID}, nil
		}
		return container.State{}, nil
	})
	c := component.NewInstanceComponent(database.NewInstanceStoreWithDB(db), database.NewOperationStoreWithDB(db), runtime)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); c.Run(ctx) }()
	defer func() { cancel(); <-done }()
	server := httptest.NewServer(router.New(c, "mock"))
	defer server.Close()
	cmd := exec.CommandContext(ctx, "node", "--import", "tsx", "browser.ts")
	cmd.Env = append(os.Environ(), "WEBRIDGE_TEST_URL="+server.URL)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	require.NoError(t, cmd.Run())
}
