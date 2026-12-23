package component

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"webridge/apps/server/builder/container"
	"webridge/apps/server/builder/store/database"
	"webridge/apps/server/builder/worker"
	"webridge/apps/server/common/types"
)

func TestPreviewScope(t *testing.T) {
	f := newFixture(t)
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

func TestPreviewExpiry(t *testing.T) {
	for _, idle := range []bool{true, false} {
		f := newFixture(t)
		ctx := t.Context()
		item := runningInstance()
		f.instances.EXPECT().FindByPublicID(ctx, "a").Return(&item, nil).Once()
		p, err := f.OpenPreview(ctx, "a", "page", "key")
		require.NoError(t, err)
		grant := f.previews.grants[p.ID]
		if idle {
			grant.last = time.Now().Add(-previewIdle)
		} else {
			grant.ExpiresAt = time.Now()
		}
		f.previews.grants[p.ID] = grant
		_, err = f.PreviewFrame(ctx, "a", p.ID, "page")
		require.ErrorIs(t, err, types.ErrNotFound)
		f.previews.purge("")
		require.Empty(t, f.previews.grants)
	}
}

func TestPreviewRead(t *testing.T) {
	for _, scenario := range []string{"success", "closed", "stopping", "replaced", "port changed", "window switching"} {
		t.Run(scenario, func(t *testing.T) {
			f := newFixture(t)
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
			case "port changed":
				state.WorkerPort++
				expected = worker.ErrUnavailable
			case "window switching":
				expected = worker.ErrFrameUnavailable
			}
			if scenario != "window switching" {
				f.runtime.EXPECT().Inspect(mock.Anything, spec).Return(state, nil).Once()
				if scenario != "port changed" {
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

func TestPreviewUnavailable(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	f.instances.EXPECT().FindByPublicID(ctx, "a").Return(&database.Instance{State: "STOPPED"}, nil).Once()
	_, err := f.OpenPreview(ctx, "a", "page", "key")
	require.ErrorIs(t, err, types.ErrNotRunning)
	disabled := NewInstanceComponentWithRuntime(f.runtime, "")
	_, err = disabled.OpenPreview(ctx, "a", "page", "key")
	require.ErrorIs(t, err, types.ErrPreviewDisabled)
	_, err = disabled.PreviewFrame(ctx, "a", "pv_1", "page")
	require.ErrorIs(t, err, types.ErrPreviewDisabled)
	_, err = disabled.OpenControl(ctx, "a", "pv_1", "page")
	require.ErrorIs(t, err, types.ErrPreviewDisabled)
}
