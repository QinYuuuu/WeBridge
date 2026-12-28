package handler_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"webridge/apps/server/api/handler"
	"webridge/apps/server/common/types"
)

type fleet map[string]types.Instance

func (f fleet) List(context.Context) ([]types.Instance, error) {
	items := []types.Instance{}
	for _, item := range f {
		items = append(items, item)
	}
	return items, nil
}

func (f fleet) Get(_ context.Context, id string) (types.Instance, error) {
	i, ok := f[id]
	if !ok {
		return i, types.ErrNotFound
	}
	return i, nil
}

func testBridge(t *testing.T, id string, connected bool, configure ...func(*mcp.Server)) (types.Instance, *atomic.Int32) {
	t.Helper()
	s := mcp.NewServer(&mcp.Implementation{Name: "test-bridge", Version: "1"}, &mcp.ServerOptions{PageSize: 2})
	s.AddTool(&mcp.Tool{Name: "status", InputSchema: map[string]any{"type": "object", "additionalProperties": false}}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		body := fmt.Sprintf(`{"ok":true,"cdpConnected":%t,"appserviceSelected":{"detail":"hidden-value"}}`, connected)
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: body}}}, nil
	})
	for _, configure := range configure {
		configure(s)
	}
	upstream := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, nil)
	var deletes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mcp" || r.URL.Query().Get("token") != "hidden-"+id || r.Header.Get("Authorization") != "" {
			http.Error(w, "bad credential", 401)
			return
		}
		if r.Method == http.MethodDelete {
			deletes.Add(1)
		}
		upstream.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return types.Instance{
		ID: id, Name: id, State: "RUNNING", Boot: "boot", Generation: 2, Login: "LOGGED_IN",
		WMPF: &types.WMPFInfo{Available: true, MCPURL: srv.URL + "/mcp?token=hidden-" + id},
	}, &deletes
}

func mcpPost(h http.Handler, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "http://127.0.0.1:3780/mcp", strings.NewReader(body))
	req.RemoteAddr = "127.0.0.1:50000"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("MCP-Protocol-Version", "2025-06-18")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func callPlatform(t *testing.T, h http.Handler, name string, args any, fail bool) map[string]any {
	t.Helper()
	a, err := json.Marshal(args)
	require.NoError(t, err)
	w := mcpPost(h, fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, name, a))
	require.Equal(t, 200, w.Code, w.Body.String())
	require.NotContains(t, w.Body.String(), "hidden-")
	require.NotContains(t, w.Body.String(), "mcp_url")
	var response struct {
		Result *struct {
			Data  map[string]any `json:"structuredContent"`
			Error bool           `json:"isError"`
		} `json:"result"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	require.NotNil(t, response.Result, w.Body.String())
	require.Equal(t, fail, response.Result.Error, w.Body.String())
	return response.Result.Data
}

func TestPlatformMCPSelectedMiniapp(t *testing.T) {
	item, _ := testBridge(t, "a", true, func(s *mcp.Server) {
		s.AddTool(&mcp.Tool{Name: "status", InputSchema: map[string]any{"type": "object"}}, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			const body = `{"ok":true,"cdpConnected":true,"appserviceSelected":{},"appserviceState":"READY","selected_app_id":"wxTest","pinned_app_id":"wxTest"}`
			return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: body}}}, nil
		})
	})
	out := callPlatform(t, handler.NewPlatformMCP(fleet{"a": item}), "wmpf_status", map[string]string{"instance_id": "a"}, false)
	require.Equal(t, "wxTest", out["selected_app_id"])
	require.Equal(t, "wxTest", out["pinned_app_id"])
}

func TestPlatformMCPRouting(t *testing.T) {
	a, deletedA := testBridge(t, "a", true)
	b, deletedB := testBridge(t, "b", false)
	f := fleet{"a": a, "b": b, "c": {ID: "c", State: "STOPPED"}}
	h := handler.NewPlatformMCP(f)
	w := mcpPost(h, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	require.Equal(t, 200, w.Code)
	for _, tool := range []string{"list_instances", "get_instance", "wmpf_status"} {
		require.Contains(t, w.Body.String(), tool)
	}
	require.NotContains(t, w.Body.String(), "connect_instance")
	require.NotContains(t, w.Body.String(), "connection_id")
	list := callPlatform(t, h, "list_instances", struct{}{}, false)
	require.Len(t, list["items"], 3)
	details := callPlatform(t, h, "get_instance", map[string]string{"instance_id": "a"}, false)
	require.Equal(t, "a", details["instance_id"])
	require.Equal(t, "LOGGED_IN", details["login_state"])
	for _, id := range []string{"", "missing", "c"} {
		callPlatform(t, h, "wmpf_status", map[string]string{"instance_id": id}, true)
	}
	t.Run("simultaneous", func(t *testing.T) {
		for _, id := range []string{"a", "b"} {
			t.Run(id, func(t *testing.T) {
				t.Parallel()
				out := callPlatform(t, h, "wmpf_status", map[string]string{"instance_id": id}, false)
				require.Equal(t, id, out["instance_id"])
				require.Equal(t, id == "a", out["cdp_connected"])
				require.NotContains(t, out, "appservice_state", "legacy bridge only reports flags")
			})
		}
	})
	require.Equal(t, int32(2), deletedA.Load())
	require.Equal(t, int32(2), deletedB.Load())

	// A later call for the same instance must pick up the new port and boot.
	restarted, deletedNew := testBridge(t, "a", false)
	restarted.Generation++
	restarted.Boot = "restarted"
	f["a"] = restarted
	out := callPlatform(t, h, "wmpf_status", map[string]string{"instance_id": "a"}, false)
	require.Equal(t, false, out["cdp_connected"])
	require.EqualValues(t, restarted.Generation, out["session_generation"])
	require.Equal(t, int32(1), deletedNew.Load())
	require.Equal(t, int32(2), deletedA.Load())
}

type restartingFleet struct {
	fleet
	calls atomic.Int32
}

func (f *restartingFleet) Get(ctx context.Context, id string) (types.Instance, error) {
	item, err := f.fleet.Get(ctx, id)
	if f.calls.Add(1) > 1 {
		item.Generation++
	}
	return item, err
}

func TestPlatformMCPRejectsStaleBridge(t *testing.T) {
	item, deletes := testBridge(t, "a", true)
	h := handler.NewPlatformMCP(&restartingFleet{fleet: fleet{"a": item}})
	callPlatform(t, h, "wmpf_status", map[string]string{"instance_id": "a"}, true)
	require.Zero(t, deletes.Load(), "a stale endpoint must not receive a session DELETE")
}

func TestPlatformMCPLocalOnly(t *testing.T) {
	h := handler.NewPlatformMCP(fleet{})
	for _, tc := range []struct {
		peer, host, origin, query string
	}{
		{"192.0.2.1:50000", "127.0.0.1:3780", "", ""},
		{"127.0.0.1:50000", "untrusted.invalid", "", ""},
		{"127.0.0.1:50000", "127.0.0.1:3780", "https://untrusted.invalid", ""},
		{"127.0.0.1:50000", "127.0.0.1:3780", "", "?token=platform"},
	} {
		req := httptest.NewRequest("POST", "http://"+tc.host+"/mcp"+tc.query, nil)
		req.RemoteAddr = tc.peer
		req.Header.Set("Origin", tc.origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		require.Equal(t, http.StatusForbidden, w.Code)
	}
}

func TestPlatformMCPRejectsBadBridge(t *testing.T) {
	item, _ := testBridge(t, "bad", true)
	h := handler.NewPlatformMCP(fleet{"bad": item})
	item.WMPF.MCPURL += "wrong"
	callPlatform(t, h, "wmpf_status", map[string]string{"instance_id": "bad"}, true)
	item.WMPF.MCPURL = "http://example.invalid:7777/mcp?token=hidden-token"
	callPlatform(t, h, "wmpf_status", map[string]string{"instance_id": "bad"}, true)
}

func TestDockerIngressMCP(t *testing.T) {
	h := handler.DockerIngress(handler.NewPlatformMCP(fleet{}), netip.MustParseAddr("172.20.0.1"))
	for _, tc := range []struct {
		peer, host string
		want       int
	}{
		{"172.20.0.1:33333", "127.0.0.1:3780", 200},
		{"172.20.0.3:33333", "localhost:3780", 403},
		{"172.20.0.1:33333", "untrusted.invalid", 403},
		{"invalid", "localhost:3780", 403},
	} {
		req := httptest.NewRequest("POST", "http://"+tc.host+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"list_instances","arguments":{}}}`))
		req.RemoteAddr = tc.peer
		req.Header.Set("X-Forwarded-For", "127.0.0.1")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("MCP-Protocol-Version", "2025-06-18")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		require.Equal(t, tc.want, w.Code, w.Body.String())
	}
}
