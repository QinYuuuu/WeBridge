//go:build mcp_node

package handler_test

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"webridge/apps/server/api/handler"
	"webridge/apps/server/common/types"
)

// Run with -tags=mcp_node after building third_party/wmpf-mcp-bridge.
// No WeChat or CDP target is needed for the bridge status tool.
func TestPlatformMCPNode(t *testing.T) {
	f := fleet{}
	for _, id := range []string{"first", "second"} {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		require.NoError(t, err)
		addr := l.Addr().String()
		_, port, err := net.SplitHostPort(addr)
		require.NoError(t, err)
		token := uuid.NewString()
		cmd := exec.CommandContext(t.Context(), "node", "dist/index.js")
		cmd.Dir = "../../../../third_party/wmpf-mcp-bridge"
		cmd.Env = append(os.Environ(), "MCP_HOST=127.0.0.1", "MCP_PORT="+port, "MCP_TOKEN="+token)
		cmd.Stderr = os.Stderr
		require.NoError(t, l.Close())
		require.NoError(t, cmd.Start())
		t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
		base := "http://" + addr
		require.Eventually(t, func() bool {
			res, err := http.Get(base + "/")
			if err != nil {
				return false
			}
			res.Body.Close()
			return res.StatusCode == 200
		}, 10*time.Second, 100*time.Millisecond)
		f[id] = types.Instance{ID: id, State: "RUNNING", Boot: "boot", Generation: 1, WMPF: &types.WMPFInfo{Available: true, MCPURL: base + "/mcp?token=" + token}}
	}
	h := handler.NewPlatformMCP(f)
	listed := listedTools(t, h)
	platform := httptest.NewServer(h)
	defer platform.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-agent", Version: "1"}, nil)
	agent, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: platform.URL + "/mcp", DisableStandaloneSSE: true}, nil)
	require.NoError(t, err)
	defer agent.Close()
	for id := range f {
		out := callPlatform(t, h, "wmpf_status", map[string]string{"instance_id": id}, false)
		require.Equal(t, id, out["instance_id"])
		require.Equal(t, false, out["cdp_connected"])
		require.Equal(t, "DISCONNECTED", out["appservice_state"])
		worker, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: f[id].WMPF.MCPURL, DisableStandaloneSSE: true}, nil)
		require.NoError(t, err)
		count := 0
		for tool, err := range worker.Tools(t.Context(), nil) {
			require.NoError(t, err)
			count++
			require.Contains(t, listed, tool.Name)
			original := tool.InputSchema.(map[string]any)
			routed := listed[tool.Name].InputSchema.(map[string]any)
			// Compare complete schemas after removing the routing addition.
			copyJSON, err := json.Marshal(routed)
			require.NoError(t, err)
			var restored map[string]any
			require.NoError(t, json.Unmarshal(copyJSON, &restored))
			delete(restored["properties"].(map[string]any), "instance_id")
			if required, exists := original["required"]; exists {
				restored["required"] = required
			} else {
				delete(restored, "required")
			}
			require.Equal(t, original, restored, tool.Name)
		}
		require.NoError(t, worker.Close())
		require.Len(t, listed, count+3, "all Worker tools must be exposed")
		for _, name := range []string{"status", "miniapp_visit_status"} {
			result, err := agent.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: map[string]any{"instance_id": id}})
			require.NoError(t, err)
			require.False(t, result.IsError, "%+v", result.Content)
			var data map[string]any
			require.NoError(t, json.Unmarshal([]byte(result.Content[0].(*mcp.TextContent).Text), &data))
			require.Equal(t, true, data["ok"], name)
		}
	}
}
