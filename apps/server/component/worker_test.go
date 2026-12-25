package component

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"webridge/apps/server/builder/container"
	"webridge/apps/server/builder/store/database"
	"webridge/apps/server/builder/worker"
	"webridge/apps/server/common/types"
)

func runningInstance() database.Instance {
	return database.Instance{
		PublicID: "a", Desired: "RUNNING", State: "RUNNING", Boot: "boot1", Generation: 1,
		Environment: map[string]string{"WEBRIDGE_API_KEY": "saved-key"},
	}
}

func TestWorkerUsesSavedAPIKeyAfterServerEnvironmentChanges(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer original-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"display_ready":true,"process_running":true,"window_ready":false,"login_state":"UNKNOWN"}`))
	}))
	defer server.Close()
	port := uint16(server.Listener.Addr().(*net.TCPAddr).Port)
	for _, defaultKey := range []string{"changed-key", ""} {
		t.Run("default="+defaultKey, func(t *testing.T) {
			f := newFixture(t)
			f.workerClients = worker.NewClientFactory()
			f.environment = map[string]string{"WEBRIDGE_API_KEY": defaultKey}
			i := runningInstance()
			i.Environment = map[string]string{"WEBRIDGE_API_KEY": "original-key"}
			f.instances.EXPECT().FindByPublicID(mock.Anything, "a").Return(&i, nil).Twice()
			f.runtime.EXPECT().Inspect(mock.Anything, container.Spec{InstanceID: "a"}).Return(
				container.State{Exists: true, Running: true, Ready: true, BootID: i.Boot, WorkerPort: port}, nil).Once()
			detail, err := f.Get(t.Context(), "a")
			require.NoError(t, err)
			require.Empty(t, detail.WorkerError)
			require.NotNil(t, detail.WeChat)
		})
	}
}

func TestWorkerRequiresSavedAPIKey(t *testing.T) {
	f := newFixture(t)
	f.environment = map[string]string{"WEBRIDGE_API_KEY": "server-key"}
	ctx := t.Context()
	i := runningInstance()
	for _, env := range []map[string]string{nil, {"WEBRIDGE_API_KEY": "  "}} {
		i.Environment = env
		f.instances.EXPECT().FindByPublicID(ctx, "a").Return(&i, nil).Twice()
		detail, err := f.Get(ctx, "a")
		require.NoError(t, err)
		require.Nil(t, detail.WeChat)
		require.Empty(t, detail.WorkerError)
		_, err = f.OpenPreview(ctx, "a", "page", "key")
		require.ErrorIs(t, err, types.ErrPreviewDisabled)
	}
}

func TestWMPFEndpoint(t *testing.T) {
	for _, tc := range []struct {
		name, boot string
		port       uint16
		want       bool
	}{
		{"running", "boot1", 61234, true},
		{"stale container", "boot2", 61234, false},
		{"unpublished", "boot1", 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.runtime.EXPECT().Inspect(mock.Anything, container.Spec{InstanceID: "a"}).Return(
				container.State{Exists: true, Running: true, BootID: tc.boot, WMPFPort: tc.port}, nil).Once()
			i := runningInstance()
			i.Environment = map[string]string{"MCP_TOKEN": "saved+token&value"}
			f.environment = map[string]string{"MCP_TOKEN": "new-global-token"}
			item := f.withWMPF(t.Context(), instanceDTO(i))
			if tc.want {
				require.Equal(t, &types.WMPFInfo{Available: true, MCPURL: "http://127.0.0.1:61234/mcp?token=saved%2Btoken%26value"}, item.WMPF)
			} else {
				require.Nil(t, item.WMPF)
			}
		})
	}
}

func TestSkipWorker(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	i := runningInstance()
	f.instances.EXPECT().List(ctx).Return([]database.Instance{i}, nil).Once()
	items, err := f.List(ctx)
	require.NoError(t, err)
	require.Nil(t, items[0].WeChat)

	stopping := i
	stopping.Pending = "op1"
	f.instances.EXPECT().FindByPublicID(ctx, "a").Return(&stopping, nil).Once()
	detail, err := f.Get(ctx, "a")
	require.NoError(t, err)
	require.Nil(t, detail.WeChat)

	f.workerClients = nil
	f.instances.EXPECT().FindByPublicID(ctx, "a").Return(&i, nil).Once()
	detail, err = f.Get(ctx, "a")
	require.NoError(t, err)
	require.Nil(t, detail.WeChat)
	require.Empty(t, detail.WorkerError)
}

func TestWorkerBinding(t *testing.T) {
	for _, tc := range []struct {
		name, boot string
		port       uint16
	}{
		{"missing port", "boot1", 0},
		{"different boot", "boot2", 62151},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			ctx := t.Context()
			i := runningInstance()
			f.instances.EXPECT().FindByPublicID(ctx, "a").Return(&i, nil).Twice()
			f.runtime.EXPECT().Inspect(mock.Anything, container.Spec{InstanceID: "a"}).Return(
				container.State{Exists: true, Running: true, Ready: true, BootID: tc.boot, WorkerPort: tc.port}, nil).Once()
			detail, err := f.Get(ctx, "a")
			require.NoError(t, err)
			require.Nil(t, detail.WeChat)
			require.Equal(t, "WORKER_UNAVAILABLE", detail.WorkerError)
		})
	}
}

func TestLiveWorkerStatus(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"success", nil, ""},
		{"unauthorized", worker.ErrUnauthorized, "WORKER_UNAUTHORIZED"},
		{"timeout", context.DeadlineExceeded, "WORKER_TIMEOUT"},
		{"invalid", worker.ErrInvalidResponse, "WORKER_INVALID_RESPONSE"},
		{"private error", errors.New("private detail"), "WORKER_UNAVAILABLE"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			ctx := t.Context()
			i := runningInstance()
			f.instances.EXPECT().FindByPublicID(ctx, "a").Return(&i, nil).Twice()
			f.runtime.EXPECT().Inspect(mock.Anything, container.Spec{InstanceID: "a"}).Return(
				container.State{Exists: true, Running: true, Ready: true, BootID: i.Boot, WorkerPort: 62151}, nil).Once()
			status := types.WeChatStatus{DisplayReady: true, ProcessRunning: true, LoginState: "LOGGED_OUT"}
			f.client.EXPECT().Status(mock.Anything).Return(status, tc.err).Once()
			detail, err := f.Get(ctx, "a")
			require.NoError(t, err)
			require.Equal(t, "RUNNING", detail.State)
			require.Empty(t, detail.LastError)
			require.Equal(t, tc.want, detail.WorkerError)
			if tc.err == nil {
				require.Equal(t, &status, detail.WeChat)
				require.Equal(t, status.LoginState, detail.Login)
			} else {
				require.Nil(t, detail.WeChat)
				require.Equal(t, "UNKNOWN", detail.Login)
			}
		})
	}
}

func TestDiscardStaleWorkerReply(t *testing.T) {
	start := runningInstance()
	stopping, replaced := start, start
	stopping.State, stopping.Desired, stopping.Pending = "STOPPING", "STOPPED", "op2"
	replaced.Boot, replaced.Generation = "boot2", 2
	for _, current := range []database.Instance{stopping, replaced} {
		f := newFixture(t)
		ctx := t.Context()
		f.instances.EXPECT().FindByPublicID(ctx, "a").Return(&start, nil).Once()
		f.runtime.EXPECT().Inspect(mock.Anything, container.Spec{InstanceID: "a"}).Return(
			container.State{Exists: true, Running: true, Ready: true, BootID: start.Boot, WorkerPort: 62151}, nil).Once()
		f.client.EXPECT().Status(mock.Anything).Return(types.WeChatStatus{LoginState: "LOGGED_IN"}, nil).Once()
		f.instances.EXPECT().FindByPublicID(ctx, "a").Return(&current, nil).Once()
		detail, err := f.Get(ctx, "a")
		require.NoError(t, err)
		require.Equal(t, instanceDTO(current), detail)
	}
}

func TestInternalMCPRouteIsPrivate(t *testing.T) {
	f := newFixture(t)
	i := runningInstance()
	i.Environment["MCP_TOKEN"] = "saved-token"
	f.runtime.EXPECT().Inspect(mock.Anything, container.Spec{InstanceID: "a"}).Return(
		container.State{Exists: true, Running: true, BootID: i.Boot, InternalIP: netip.MustParseAddr("172.21.0.4"), WMPFPort: 43827}, nil).Once()
	item := f.withWMPF(t.Context(), instanceDTO(i))
	require.Equal(t, netip.MustParseAddrPort("172.21.0.4:43827"), item.WMPF.InternalEndpoint)
	data, err := json.Marshal(item.WMPF)
	require.NoError(t, err)
	require.JSONEq(t, `{"available":true}`, string(data))
}
