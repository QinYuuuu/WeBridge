package integration_test

import (
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"webridge/apps/server/api/router"
	"webridge/apps/server/common/config"
	"webridge/apps/server/tests/internal/testutil"
)

func TestPlatformMCPEndpoint(t *testing.T) {
	testutil.InitDB(t, filepath.Join(t.TempDir(), "instances.db"))
	api, err := router.New(&config.Config{Runtime: "wslc"})
	require.NoError(t, err)
	defer api.Close()
	srv := httptest.NewServer(api)
	defer srv.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "agent", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{
		Endpoint: srv.URL + "/mcp",
	}, nil)
	require.NoError(t, err)
	defer session.Close()
	tools, err := session.ListTools(t.Context(), nil)
	require.NoError(t, err)
	var names []string
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
	}
	require.ElementsMatch(t, []string{"list_instances", "get_instance", "wmpf_status"}, names)
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "list_instances", Arguments: struct{}{}})
	require.NoError(t, err)
	require.False(t, result.IsError)
	require.JSONEq(t, `{"items":[]}`, result.Content[0].(*mcp.TextContent).Text)
}
