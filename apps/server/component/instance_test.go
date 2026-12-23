package component

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	mockcontainer "webridge/_mocks/webridge/apps/server/builder/container"
	"webridge/apps/server/builder/container"
	"webridge/apps/server/common/config"
	"webridge/apps/server/common/types"
)

func TestNewInstanceComponent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "instances.db")
	c, err := NewInstanceComponent(&config.Config{Runtime: "invalid", DBPath: path})
	require.ErrorContains(t, err, "invalid runtime")
	require.Nil(t, c)
	require.NoFileExists(t, path)

	c, err = NewInstanceComponent(&config.Config{Runtime: "wslc", DBPath: t.TempDir()})
	require.Error(t, err)
	require.Nil(t, c)

	for _, mode := range []string{"wslc", "docker"} {
		t.Run(mode, func(t *testing.T) {
			c, err := NewInstanceComponent(&config.Config{Runtime: mode, DBPath: ":memory:"})
			require.NoError(t, err)
			defer c.Close()
			_, err = c.Create(t.Context(), "key", "test")
			require.NoError(t, err)
		})
	}
}

func TestConcurrentSubmissionAndRecovery(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "instances.db")
	runtime := mockcontainer.NewMockRuntime(t)
	c, err := newInstanceComponent(path, runtime)
	require.NoError(t, err)
	a, err := c.Create(ctx, "key", "alpha")
	require.NoError(t, err)
	b, err := c.Create(ctx, "key2", "beta")
	require.NoError(t, err)
	require.NotEqual(t, a.Profile, b.Profile)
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
	require.NoError(t, c.operations.MarkRunning(ctx, ops[0].ID))
	require.NoError(t, c.Close())

	c, err = newInstanceComponent(path, runtime)
	require.NoError(t, err)
	defer c.Close()
	spec := container.Spec{InstanceID: a.ID, Profile: a.Profile}
	// The container was started before a crash. Recover without starting it twice.
	runtime.EXPECT().Inspect(mock.Anything, spec).Return(container.State{Exists: true, Running: true, Ready: true, BootID: "boot1"}, nil).Twice()
	runtime.EXPECT().Inspect(mock.Anything, spec).Return(container.State{Exists: true, Running: true, Ready: true, BootID: "boot2"}, nil).Once()
	for _, generation := range []int{1, 1, 2} {
		i, err := c.instances.FindByPublicID(ctx, a.ID)
		require.NoError(t, err)
		require.NoError(t, c.reconcile(ctx, i, true))
		current, err := c.Get(ctx, a.ID)
		require.NoError(t, err)
		require.Equal(t, generation, current.Generation)
		require.Equal(t, a.Profile, current.Profile)
	}
	replay, err := c.Submit(ctx, a.ID, "start", "same")
	require.NoError(t, err)
	require.Equal(t, ops[0].ID, replay.ID)
	require.Equal(t, "SUCCEEDED", replay.Status)
}

func TestFailedAndUnconfirmedStarts(t *testing.T) {
	ctx := t.Context()
	for _, tc := range []struct {
		fault  error
		status string
	}{
		{container.ErrProfileInUse, "FAILED"},
		{errors.New("lost connection"), "UNKNOWN_EFFECT"},
	} {
		t.Run(tc.status, func(t *testing.T) {
			runtime := mockcontainer.NewMockRuntime(t)
			c, err := newInstanceComponent(":memory:", runtime)
			require.NoError(t, err)
			defer c.Close()
			i, err := c.Create(ctx, "a", "A")
			require.NoError(t, err)
			op, err := c.Submit(ctx, i.ID, "start", "key")
			require.NoError(t, err)
			pending, err := c.instances.FindByPublicID(ctx, i.ID)
			require.NoError(t, err)
			runtime.EXPECT().Inspect(mock.Anything, mock.Anything).Return(container.State{}, nil).Once()
			runtime.EXPECT().Start(mock.Anything, mock.Anything).Return(tc.fault).Once()
			require.NoError(t, c.reconcile(ctx, pending, false))
			result, err := c.Submit(ctx, i.ID, "start", "key")
			require.NoError(t, err)
			require.Equal(t, op.ID, result.ID)
			require.Equal(t, tc.status, result.Status)
			require.NotContains(t, result.Error, "lost connection")
		})
	}
}
