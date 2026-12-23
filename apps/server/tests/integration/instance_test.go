package integration_test

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	mockcontainer "webridge/apps/server/_mocks/webridge/apps/server/builder/container"
	"webridge/apps/server/builder/container"
	"webridge/apps/server/common/config"
	"webridge/apps/server/common/types"
	"webridge/apps/server/component"
)

func TestNewInstanceComponent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "instances.db")
	c, err := component.NewInstanceComponent(&config.Config{Runtime: "invalid", DBPath: path})
	require.ErrorContains(t, err, "invalid runtime")
	require.Nil(t, c)
	require.NoFileExists(t, path)

	c, err = component.NewInstanceComponent(&config.Config{Runtime: "wslc", DBPath: t.TempDir()})
	require.Error(t, err)
	require.Nil(t, c)

	for _, mode := range []string{"wslc", "docker"} {
		t.Run(mode, func(t *testing.T) {
			c, err := component.NewInstanceComponent(&config.Config{Runtime: mode, DBPath: ":memory:"})
			require.NoError(t, err)
			defer c.Close()
			_, err = c.Create(t.Context(), "key", "test")
			require.NoError(t, err)
		})
	}
}

func runController(t *testing.T, c component.InstanceComponent) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); c.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		<-done
		require.NoError(t, c.Close())
	})
}

func waitForOperation(t *testing.T, c component.InstanceComponent, id string) types.Operation {
	t.Helper()
	var op types.Operation
	require.Eventually(t, func() bool {
		var err error
		op, err = c.Operation(t.Context(), id)
		return err == nil && op.Status != "QUEUED" && op.Status != "RUNNING"
	}, 35*time.Second, 50*time.Millisecond)
	return op
}

func TestConcurrentSubmissionAndRecovery(t *testing.T) {
	ctx := t.Context()
	runtime := mockcontainer.NewMockRuntime(t)
	c, err := component.NewTestInstanceComponent(runtime)
	require.NoError(t, err)
	a, err := c.Create(ctx, "key", "alpha")
	require.NoError(t, err)
	b, err := c.Create(ctx, "key2", "beta")
	require.NoError(t, err)
	require.NotEqual(t, a.ID, b.ID)
	const n = 16
	var wg sync.WaitGroup
	ops := make([]types.Operation, n)
	errs := make([]error, n)
	for j := range n {
		wg.Go(func() { ops[j], errs[j] = c.Submit(ctx, a.ID, "start", "same") })
	}
	wg.Wait()
	for j := range n {
		require.NoError(t, errs[j])
		require.Equal(t, ops[0], ops[j])
	}

	// Startup must reuse an existing container for the pending operation.
	runtime.EXPECT().Inspect(mock.Anything, container.Spec{InstanceID: a.ID}).Return(
		container.State{Exists: true, Running: true, Ready: true, BootID: "boot1"}, nil)
	runtime.EXPECT().Inspect(mock.Anything, container.Spec{InstanceID: b.ID}).Return(container.State{}, nil)
	runController(t, c)
	op := waitForOperation(t, c, ops[0].ID)
	require.Equal(t, "SUCCEEDED", op.Status)
	replay, err := c.Submit(ctx, a.ID, "start", "same")
	require.NoError(t, err)
	require.Equal(t, op, replay)
}

func TestDeleteRecoveryAndReplay(t *testing.T) {
	ctx := t.Context()
	runtime := mockcontainer.NewMockRuntime(t)
	c, err := component.NewTestInstanceComponent(runtime)
	require.NoError(t, err)
	item, err := c.Create(ctx, "create", "alpha")
	require.NoError(t, err)
	op, err := c.Submit(ctx, item.ID, "delete", "key")
	require.NoError(t, err)
	pending, err := c.Get(ctx, item.ID)
	require.NoError(t, err)
	require.Equal(t, "DELETING", pending.State)
	_, err = c.Submit(ctx, item.ID, "start", "start")
	require.ErrorIs(t, err, types.ErrBusy)
	_, err = c.Submit(ctx, item.ID, "delete", "other")
	require.ErrorIs(t, err, types.ErrBusy)

	// Recovery must remove the container exactly once.
	spec := container.Spec{InstanceID: item.ID}
	runtime.EXPECT().Remove(mock.Anything, spec).Return(nil).Once()
	runController(t, c)
	done := waitForOperation(t, c, op.ID)
	require.Equal(t, "SUCCEEDED", done.Status)
	require.Equal(t, item.ID, done.Instance)
	replay, err := c.Submit(ctx, item.ID, "delete", "key")
	require.NoError(t, err)
	require.Equal(t, done, replay)
	_, err = c.Get(ctx, item.ID)
	require.ErrorIs(t, err, types.ErrNotFound)
	items, err := c.List(ctx)
	require.NoError(t, err)
	require.Empty(t, items)
	for _, kind := range []string{"start", "stop", "delete"} {
		_, err := c.Submit(ctx, item.ID, kind, "new-key")
		require.ErrorIs(t, err, types.ErrNotFound)
	}
	_, err = c.Create(ctx, "create", "alpha")
	require.ErrorIs(t, err, types.ErrConflict)
}

func TestFailedDeleteCanBeRetried(t *testing.T) {
	ctx := t.Context()
	runtime := mockcontainer.NewMockRuntime(t)
	c, err := component.NewTestInstanceComponent(runtime)
	require.NoError(t, err)
	item, err := c.Create(ctx, "create", "alpha")
	require.NoError(t, err)
	op, err := c.Submit(ctx, item.ID, "delete", "first")
	require.NoError(t, err)
	spec := container.Spec{InstanceID: item.ID}
	runtime.EXPECT().Remove(mock.Anything, spec).Return(container.ErrMismatch).Once()
	runtime.EXPECT().Inspect(mock.Anything, spec).Return(container.State{}, container.ErrMismatch).Maybe()
	runController(t, c)
	done := waitForOperation(t, c, op.ID)
	require.Equal(t, "FAILED", done.Status)
	current, err := c.Get(ctx, item.ID)
	require.NoError(t, err)
	require.Equal(t, "CONTAINER_MISMATCH", current.LastError)
	require.Empty(t, current.Pending)

	runtime.EXPECT().Remove(mock.Anything, spec).Return(nil).Once()
	retry, err := c.Submit(ctx, item.ID, "delete", "second")
	require.NoError(t, err)
	require.Equal(t, "SUCCEEDED", waitForOperation(t, c, retry.ID).Status)
}
