package component

import (
	"encoding/json"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	mockcontainer "webridge/apps/server/_mocks/webridge/apps/server/builder/container"
	mockdb "webridge/apps/server/_mocks/webridge/apps/server/builder/store/database"
	mockpreview "webridge/apps/server/_mocks/webridge/apps/server/builder/store/preview"
	mockworker "webridge/apps/server/_mocks/webridge/apps/server/builder/worker"
	"webridge/apps/server/builder/container"
	"webridge/apps/server/builder/store/database"
	"webridge/apps/server/common/types"
)

type componentFixture struct {
	*instanceComponentImpl
	instances    *mockdb.MockInstanceStore
	operations   *mockdb.MockOperationStore
	previewStore *mockpreview.MockStore
	runtime      *mockcontainer.MockRuntime
	client       *mockworker.MockClient
}

func newFixture(t *testing.T) *componentFixture {
	t.Helper()
	f := &componentFixture{
		instances:    mockdb.NewMockInstanceStore(t),
		operations:   mockdb.NewMockOperationStore(t),
		previewStore: mockpreview.NewMockStore(t),
		runtime:      mockcontainer.NewMockRuntime(t),
		client:       mockworker.NewMockClient(t),
	}
	clients := mockworker.NewMockClientFactory(t)
	clients.EXPECT().ForEndpoint(netip.MustParseAddrPort("127.0.0.1:62151"), "saved-key").Return(f.client).Maybe()
	f.instanceComponentImpl = &instanceComponentImpl{
		instances: f.instances, operations: f.operations, runtime: f.runtime,
		wake:          make(chan struct{}, 1),
		previews:      f.previewStore,
		workerClients: clients,
	}
	return f
}

func TestCreate(t *testing.T) {
	f := newFixture(t)
	f.environment = map[string]string{"MCP_TOKEN": "saved-token", "WEBRIDGE_API_KEY": "saved-key"}
	ctx := t.Context()
	f.instances.EXPECT().Create(ctx, mock.MatchedBy(func(i *database.Instance) bool {
		return i.CreateKey == "key" && i.Name == "alpha" && strings.HasPrefix(i.PublicID, "inst_") && i.Environment["MCP_TOKEN"] == "saved-token" && i.Environment["WEBRIDGE_API_KEY"] == "saved-key" && i.Environment["WMPF_DEBUG_MAIN"] == "true"
	})).Return(&database.Instance{PublicID: "a", Name: "alpha", State: "STOPPED"}, nil).Once()
	item, err := f.Create(ctx, "key", "  alpha  ", true)
	require.NoError(t, err)
	require.Equal(t, "a", item.ID)
	require.Equal(t, "STOPPED", item.State)
	require.NotContains(t, f.environment, "WMPF_DEBUG_MAIN")
	_, err = f.Create(ctx, "key", strings.Repeat("名", 65), false)
	require.ErrorIs(t, err, types.ErrInvalid)
}

func TestSubmit(t *testing.T) {
	for _, tc := range []struct{ kind, desired, state, result string }{
		{"start", "RUNNING", "STARTING", "QUEUED"},
		{"stop", "STOPPED", "STOPPING", "SUCCEEDED"},
		{"stop", "STOPPED", "STOPPING", "QUEUED"},
		{"delete", "STOPPED", "DELETING", "QUEUED"},
	} {
		t.Run(tc.kind+"/"+tc.result, func(t *testing.T) {
			f := newFixture(t)
			ctx := t.Context()
			op := &database.Operation{PublicID: "op1", Instance: &database.Instance{PublicID: "a"}, Kind: tc.kind, Status: tc.result}
			f.operations.EXPECT().Enqueue(ctx, "a", mock.MatchedBy(func(o *database.Operation) bool {
				return o.RequestKey == "key" && o.Kind == tc.kind && strings.HasPrefix(o.PublicID, "op_")
			}), tc.desired, tc.state).Return(op, nil).Once()
			if tc.result == "QUEUED" && tc.kind != "start" {
				f.previewStore.EXPECT().Purge("a").Once()
			}
			result, err := f.Submit(ctx, "a", tc.kind, "key")
			require.NoError(t, err)
			require.Equal(t, "op1", result.ID)
			require.Equal(t, tc.result == "QUEUED", len(f.wake) == 1)
			f.operations.EXPECT().FindByPublicID(ctx, "op1").Return(op, nil).Once()
			saved, err := f.Operation(ctx, "op1")
			require.NoError(t, err)
			require.Equal(t, result, saved)
		})
	}
}

func TestRecoverRunningContainer(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	i := database.Instance{PublicID: "a", Desired: "RUNNING", State: "STARTING", Pending: "op1"}
	f.operations.EXPECT().MarkRunning(ctx, "op1").Return(nil).Once()
	first := database.Instance{PublicID: "a", Desired: "RUNNING", State: "RUNNING", Pending: "op1", Boot: "boot1", Generation: 1}
	f.instances.EXPECT().Finish(ctx, &first, "SUCCEEDED", "confirmed").Return(nil).Once()
	replaced := first
	replaced.Boot, replaced.Generation, replaced.Pending = "boot2", 2, ""
	f.instances.EXPECT().Finish(ctx, &replaced, "SUCCEEDED", "confirmed").Return(nil).Once()
	f.previewStore.EXPECT().Purge("a").Twice()
	for n, boot := range []string{"boot1", "boot1", "boot2"} {
		f.runtime.EXPECT().Inspect(mock.Anything, container.Spec{InstanceID: "a"}).Return(
			container.State{Exists: true, Running: true, Ready: true, BootID: boot}, nil).Once()
		require.NoError(t, f.reconcile(ctx, &i, true))
		require.Equal(t, []int{1, 1, 2}[n], i.Generation)
		i.Pending = ""
	}
}

func TestStopAndResumeContainer(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	spec := container.Spec{InstanceID: "a"}
	item := types.Instance{ID: "a", Desired: "STOPPED", Environment: map[string]string{"MCP_TOKEN": "saved-token", "WEBRIDGE_API_KEY": "saved-key"}}
	f.environment = map[string]string{"MCP_TOKEN": "changed-token", "WEBRIDGE_API_KEY": "changed-key"}
	running := container.State{Exists: true, Running: true, Ready: true, BootID: "id@first"}
	stopped := container.State{Exists: true, BootID: "id@first"}
	f.runtime.EXPECT().Inspect(ctx, spec).Return(running, nil).Once()
	f.runtime.EXPECT().Stop(ctx, spec).Return(nil).Once()
	require.Equal(t, types.Observation{State: "STOPPED"}, f.syncContainer(ctx, item, true))

	// Neither inspection nor startup recovery should remove a stopped container.
	f.runtime.EXPECT().Inspect(ctx, spec).Return(stopped, nil).Times(3)
	for _, apply := range []bool{false, true} {
		require.Equal(t, types.Observation{State: "STOPPED"}, f.syncContainer(ctx, item, apply))
	}
	item.Desired = "RUNNING"
	running.BootID = "id@second"
	startSpec := spec
	startSpec.Environment = item.Environment
	f.runtime.EXPECT().Start(ctx, startSpec).Return(nil).Once()
	f.runtime.EXPECT().Inspect(ctx, spec).Return(running, nil).Once()
	require.Equal(t, types.Observation{State: "RUNNING", Boot: "id@second"}, f.syncContainer(ctx, item, true))
}

func TestInstanceEnvironmentIsPrivate(t *testing.T) {
	i := database.Instance{Environment: map[string]string{"MCP_TOKEN": "private-token"}}
	item := instanceDTO(i)
	encoded, err := json.Marshal(item)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "private-token")
	require.NotContains(t, string(encoded), "Environment")
	item.Environment["MCP_TOKEN"] = "changed"
	require.Equal(t, "private-token", i.Environment["MCP_TOKEN"])
}

func TestFailedAndUnconfirmedStarts(t *testing.T) {
	for _, tc := range []struct {
		err                          error
		state, fault, status, effect string
	}{
		{container.ErrImageUnavailable, "ERROR", "IMAGE_UNAVAILABLE", "FAILED", "none"},
		{errors.New("lost connection"), "UNKNOWN", "RUNTIME_UNAVAILABLE", "UNKNOWN_EFFECT", "unknown"},
	} {
		t.Run(tc.status, func(t *testing.T) {
			f := newFixture(t)
			ctx := t.Context()
			i := database.Instance{PublicID: "a", Desired: "RUNNING", State: "STARTING", Pending: "op1"}
			expect := i
			expect.State, expect.LastError = tc.state, tc.fault
			spec := container.Spec{InstanceID: i.PublicID}
			f.operations.EXPECT().MarkRunning(ctx, i.Pending).Return(nil).Once()
			f.runtime.EXPECT().Inspect(mock.Anything, spec).Return(container.State{}, nil).Once()
			f.runtime.EXPECT().Start(mock.Anything, spec).Return(tc.err).Once()
			f.instances.EXPECT().Finish(ctx, &expect, tc.status, tc.effect).Return(nil).Once()
			f.previewStore.EXPECT().Purge("a").Once()
			require.NoError(t, f.reconcile(ctx, &i, false))
		})
	}
}
