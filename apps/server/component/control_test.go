package component

import (
	"io"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"webridge/apps/server/builder/container"
	"webridge/apps/server/builder/store/database"
	"webridge/apps/server/common/types"
)

func TestControlLifetime(t *testing.T) {
	for _, scenario := range []string{"release", "close-preview", "stop", "delete", "shutdown", "rebound"} {
		t.Run(scenario, func(t *testing.T) {
			f := newPreviewFixture(t)
			item := runningInstance()
			ctx := t.Context()
			f.instances.EXPECT().FindByPublicID(mock.Anything, "a").Return(&item, nil)
			p, err := f.OpenPreview(ctx, "a", "page", "key")
			require.NoError(t, err)
			_, err = f.OpenControl(ctx, "a", p.ID, "wrong")
			require.ErrorIs(t, err, types.ErrNotFound)

			state := container.State{Exists: true, Running: true, Ready: true, BootID: item.Boot, WorkerPort: 62151}
			spec := container.Spec{InstanceID: "a"}
			f.runtime.EXPECT().Inspect(mock.Anything, spec).Return(state, nil).Once()
			local, remote := net.Pipe()
			defer remote.Close()
			f.client.EXPECT().Control(mock.Anything).Return(local, nil).Once()
			if scenario == "rebound" {
				state.WorkerPort++
			}
			f.runtime.EXPECT().Inspect(mock.Anything, spec).Return(state, nil).Once()
			stream, err := f.OpenControl(ctx, "a", p.ID, "page")
			if scenario == "rebound" {
				require.ErrorIs(t, err, types.ErrWorkerUnavailable)
				require.Nil(t, stream)
			} else {
				require.NoError(t, err)
				defer stream.Close()
				second, err := f.OpenPreview(ctx, "a", "another", "key2")
				require.NoError(t, err)
				_, err = f.OpenControl(ctx, "a", second.ID, "another")
				require.ErrorIs(t, err, types.ErrBusy)
				switch scenario {
				case "release":
					require.NoError(t, stream.Close())
					_, release, err := f.previews.Reserve(ctx, "a", second.ID, "another")
					require.NoError(t, err)
					release()
				case "close-preview":
					require.NoError(t, f.ClosePreview("a", p.ID, "page"))
				case "stop", "delete":
					op := &database.Operation{Instance: &item, Kind: scenario, Status: "QUEUED"}
					f.operations.EXPECT().Enqueue(ctx, "a", mock.Anything, "STOPPED", mock.Anything).Return(op, nil).Once()
					_, err := f.Submit(ctx, "a", scenario, "request")
					require.NoError(t, err)
					require.ErrorIs(t, f.ClosePreview("a", p.ID, "page"), types.ErrNotFound)
					require.ErrorIs(t, f.ClosePreview("a", second.ID, "another"), types.ErrNotFound)
				case "shutdown":
					require.NoError(t, f.Close())
				}
			}
			remote.SetReadDeadline(time.Now().Add(time.Second))
			_, err = remote.Read(make([]byte, 1))
			require.ErrorIs(t, err, io.EOF)
		})
	}
}
