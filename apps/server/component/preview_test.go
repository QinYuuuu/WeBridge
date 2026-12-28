package component

import (
	"context"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"webridge/apps/server/builder/container"
	"webridge/apps/server/builder/store/preview"
	"webridge/apps/server/builder/worker"
	"webridge/apps/server/common/types"
)

func newPreviewFixture(t *testing.T) *componentFixture {
	t.Helper()
	f := newFixture(t)
	f.previews = preview.GetStore()
	t.Cleanup(f.previews.CloseAll)
	return f
}

func TestPreviewScope(t *testing.T) {
	f := newPreviewFixture(t)
	ctx := t.Context()
	item := runningInstance()
	f.instances.EXPECT().FindByPublicID(ctx, "a").Return(&item, nil).Twice()
	p, err := f.OpenPreview(ctx, "a", "page", "key")
	require.NoError(t, err)
	retry, err := f.OpenPreview(ctx, "a", "page", "key")
	require.NoError(t, err)
	require.Equal(t, p, retry)
	for _, pair := range [][2]string{{"b", "page"}, {"a", "other"}} {
		frame, err := f.PreviewFrame(ctx, pair[0], p.ID, pair[1])
		require.ErrorIs(t, err, types.ErrNotFound)
		require.Nil(t, frame)
		require.ErrorIs(t, f.ClosePreview(pair[0], p.ID, pair[1]), types.ErrNotFound)
	}
	require.NoError(t, f.ClosePreview("a", p.ID, "page"))
	_, err = f.PreviewFrame(ctx, "a", p.ID, "page")
	require.ErrorIs(t, err, types.ErrNotFound)
}

func TestComponentsSharePreviews(t *testing.T) {
	f := newFixture(t)
	first := NewInstanceComponentWithRuntime(f.runtime, "key").(*instanceComponentImpl)
	second := NewInstanceComponentWithRuntime(f.runtime, "key").(*instanceComponentImpl)
	t.Cleanup(func() { require.NoError(t, first.Close()) })
	first.instances, second.instances = f.instances, f.instances
	ctx := t.Context()
	item := runningInstance()
	f.instances.EXPECT().FindByPublicID(ctx, "a").Return(&item, nil).Twice()

	p, err := first.OpenPreview(ctx, "a", "page", "key")
	require.NoError(t, err)
	retry, err := second.OpenPreview(ctx, "a", "page", "key")
	require.NoError(t, err)
	require.Equal(t, p, retry)
	require.NoError(t, second.ClosePreview("a", p.ID, "page"))
	require.ErrorIs(t, first.ClosePreview("a", p.ID, "page"), types.ErrNotFound)
}

func TestPreviewRead(t *testing.T) {
	for _, scenario := range []string{"success", "closed", "stopping", "replaced", "port changed", "IP changed", "window switching"} {
		t.Run(scenario, func(t *testing.T) {
			f := newPreviewFixture(t)
			ctx := t.Context()
			item := runningInstance()
			state := container.State{Exists: true, Running: true, Ready: true, BootID: item.Boot, WorkerPort: 62151}
			f.instances.EXPECT().FindByPublicID(ctx, "a").Return(&item, nil).Twice()
			p, err := f.OpenPreview(ctx, "a", "page", "key")
			require.NoError(t, err)
			spec := container.Spec{InstanceID: "a"}
			f.runtime.EXPECT().Inspect(mock.Anything, spec).Return(state, nil).Once()
			want := &types.PreviewFrame{PNG: []byte{1, 2, 3}}
			f.client.EXPECT().Frame(mock.Anything).RunAndReturn(func(context.Context) (*types.PreviewFrame, error) {
				if scenario == "closed" {
					require.NoError(t, f.ClosePreview("a", p.ID, "page"))
				}
				if scenario == "window switching" {
					return nil, worker.ErrFrameUnavailable
				}
				return want, nil
			}).Once()
			var expected error
			current := item
			switch scenario {
			case "closed":
				expected = types.ErrNotFound
			case "replaced":
				current.Generation++
				expected = types.ErrNotFound
			case "stopping":
				current.Pending = "stop"
				expected = types.ErrNotFound
			case "IP changed":
				state.InternalIP = netip.MustParseAddr("172.21.0.4")
				expected = worker.ErrUnavailable
			case "port changed":
				state.WorkerPort++
				expected = worker.ErrUnavailable
			case "window switching":
				expected = worker.ErrFrameUnavailable
			}
			if scenario != "window switching" {
				f.runtime.EXPECT().Inspect(mock.Anything, spec).Return(state, nil).Once()
				if scenario != "port changed" && scenario != "IP changed" {
					f.instances.EXPECT().FindByPublicID(mock.Anything, "a").Return(&current, nil).Once()
				}
			}
			got, err := f.PreviewFrame(ctx, "a", p.ID, "page")
			require.ErrorIs(t, err, expected)
			if expected == nil {
				require.Equal(t, want, got)
			} else {
				require.Nil(t, got)
			}
		})
	}
}

func TestPreviewRechecksSavedWorkerKey(t *testing.T) {
	f := newPreviewFixture(t)
	ctx := t.Context()
	item := runningInstance()
	f.instances.EXPECT().FindByPublicID(ctx, "a").Return(&item, nil).Once()
	p, err := f.OpenPreview(ctx, "a", "page", "key")
	require.NoError(t, err)

	updated := item
	updated.Environment = nil
	f.instances.EXPECT().FindByPublicID(mock.Anything, "a").Return(&updated, nil).Twice()
	_, err = f.PreviewFrame(ctx, "a", p.ID, "page")
	require.ErrorIs(t, err, types.ErrPreviewDisabled)
	_, err = f.OpenControl(ctx, "a", p.ID, "page")
	require.ErrorIs(t, err, types.ErrPreviewDisabled)
}

func TestPreviewUnavailable(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	item := runningInstance()
	item.State = "STOPPED"
	f.instances.EXPECT().FindByPublicID(ctx, "a").Return(&item, nil).Once()
	_, err := f.OpenPreview(ctx, "a", "page", "key")
	require.ErrorIs(t, err, types.ErrNotRunning)
	disabled := newFixture(t)
	disabled.workerClients = nil
	_, err = disabled.OpenPreview(ctx, "a", "page", "key")
	require.ErrorIs(t, err, types.ErrPreviewDisabled)
	_, err = disabled.PreviewFrame(ctx, "a", "pv_1", "page")
	require.ErrorIs(t, err, types.ErrPreviewDisabled)
	_, err = disabled.OpenControl(ctx, "a", "pv_1", "page")
	require.ErrorIs(t, err, types.ErrPreviewDisabled)
}
