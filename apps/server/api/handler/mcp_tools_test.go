package handler_test

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"

	"webridge/apps/server/api/handler"
	"webridge/apps/server/common/types"
)

// Production List only returns database summaries, not bridge endpoints.
type summaryFleet struct{ fleet }

func (f summaryFleet) List(ctx context.Context) ([]types.Instance, error) {
	items, err := f.fleet.List(ctx)
	for i := range items {
		items[i].WMPF = nil
	}
	return items, err
}

func listedTools(t *testing.T, h *handler.PlatformMCP) map[string]*mcp.Tool {
	t.Helper()
	w := mcpPost(h, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	require.Equal(t, 200, w.Code, w.Body.String())
	require.NotContains(t, w.Body.String(), "hidden-")
	var response struct{ Result mcp.ListToolsResult }
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
	out := map[string]*mcp.Tool{}
	for _, tool := range response.Result.Tools {
		require.NotContains(t, out, tool.Name)
		out[tool.Name] = tool
	}
	return out
}

func TestPlatformMCPToolDiscovery(t *testing.T) {
	var upstream *mcp.Server
	schema := map[string]any{
		"type": "object", "additionalProperties": false, "required": []any{"expression"},
		"properties": map[string]any{
			"expression": map[string]any{"type": "string", "minLength": 1},
			"options":    map[string]any{"type": "object", "properties": map[string]any{"await": map[string]any{"type": "boolean", "default": true}}},
		},
	}
	noop := func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{}}, nil
	}
	a, _ := testBridge(t, "a", true, func(s *mcp.Server) {
		upstream = s
		s.AddTool(&mcp.Tool{Name: "runtime_eval", Description: "Original description", InputSchema: schema,
			Annotations:  &mcp.ToolAnnotations{ReadOnlyHint: false},
			OutputSchema: map[string]any{"type": "object"}}, noop)
		s.AddTool(&mcp.Tool{Name: "wmpf_start", InputSchema: map[string]any{"type": "object"}}, noop)
	})
	b, _ := testBridge(t, "b", false, func(s *mcp.Server) {
		s.AddTool(&mcp.Tool{Name: "second_worker_tool", InputSchema: map[string]any{"type": "object"}}, noop)
	})
	f := fleet{"a": a, "b": b, "stopped": {ID: "stopped", State: "STOPPED"}, "unavailable": {ID: "unavailable", State: "RUNNING"}}
	h := handler.NewPlatformMCP(summaryFleet{f})
	listed := listedTools(t, h)
	for _, name := range []string{"list_instances", "get_instance", "wmpf_status", "status", "runtime_eval", "wmpf_start", "second_worker_tool"} {
		require.Contains(t, listed, name)
	}
	routed := listed["runtime_eval"]
	require.Equal(t, "Original description", routed.Description)
	require.False(t, routed.Annotations.ReadOnlyHint)
	require.Equal(t, map[string]any{"type": "object"}, routed.OutputSchema)
	got := routed.InputSchema.(map[string]any)
	require.ElementsMatch(t, []any{"expression", "instance_id"}, got["required"])
	delete(got["properties"].(map[string]any), "instance_id")
	got["required"] = []any{"expression"}
	wantSchema, err := json.Marshal(schema)
	require.NoError(t, err)
	gotSchema, err := json.Marshal(got)
	require.NoError(t, err)
	require.JSONEq(t, string(wantSchema), string(gotSchema), "the original parameter schema must be preserved")

	upstream.AddTool(&mcp.Tool{Name: "new_tool", InputSchema: map[string]any{"type": "object"}}, noop)
	require.Contains(t, listedTools(t, h), "new_tool")
	upstream.RemoveTools("runtime_eval")
	require.NotContains(t, listedTools(t, h), "runtime_eval")
	delete(f, "a")
	require.NotContains(t, listedTools(t, h), "wmpf_start")
}

func TestPlatformMCPForwardsToolPayloads(t *testing.T) {
	for _, isError := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "tool_error"}[isError], func(t *testing.T) {
			payload := strings.Repeat("x", 128<<10)
			var received json.RawMessage
			a, deleted := testBridge(t, "a", true, func(s *mcp.Server) {
				s.AddTool(&mcp.Tool{Name: "future_tool", InputSchema: map[string]any{"type": "object"}}, func(_ context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
					received = req.Params.Arguments
					return &mcp.CallToolResult{
						IsError:           isError,
						Content:           []mcp.Content{&mcp.TextContent{Text: payload}, &mcp.ImageContent{MIMEType: "image/png", Data: []byte("image bytes")}},
						StructuredContent: map[string]any{"value": json.Number("9007199254740993"), "items": []any{true, "text"}},
					}, nil
				})
			})
			h := handler.NewPlatformMCP(fleet{"a": a})
			body, err := json.Marshal(map[string]any{
				"jsonrpc": "2.0", "id": 1, "method": "tools/call",
				"params": map[string]any{"name": "future_tool", "arguments": map[string]any{
					"instance_id": "a", "expression": payload, "number": json.Number("9007199254740993"), "nested": map[string]any{"instance_id": "keep", "flag": false},
				}},
			})
			require.NoError(t, err)
			w := mcpPost(h, string(body)) // Calling does not depend on prior discovery.
			require.Equal(t, 200, w.Code)
			var response struct{ Result *mcp.CallToolResult }
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &response))
			require.NotNil(t, response.Result, w.Body.String())
			require.Equal(t, isError, response.Result.IsError)
			require.Len(t, response.Result.Content, 2)
			require.Equal(t, payload, response.Result.Content[0].(*mcp.TextContent).Text)
			require.Equal(t, []byte("image bytes"), response.Result.Content[1].(*mcp.ImageContent).Data)
			require.Contains(t, w.Body.String(), `"value":9007199254740993`)
			want, err := json.Marshal(map[string]any{"expression": payload, "number": json.Number("9007199254740993"), "nested": map[string]any{"instance_id": "keep", "flag": false}})
			require.NoError(t, err)
			require.JSONEq(t, string(want), string(received))
			require.Contains(t, string(received), "9007199254740993")
			require.EqualValues(t, 1, deleted.Load())
			for _, args := range []any{map[string]any{}, map[string]any{"instance_id": 1}, map[string]any{"instance_id": "missing"}, []string{"a"}} {
				callPlatform(t, h, "future_tool", args, true)
			}
		})
	}
}

func TestPlatformMCPLongToolCall(t *testing.T) {
	a, _ := testBridge(t, "a", true, func(s *mcp.Server) {
		s.AddTool(&mcp.Tool{Name: "slow_tool", InputSchema: map[string]any{"type": "object"}}, func(ctx context.Context, _ *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			select {
			case <-time.After(4200 * time.Millisecond):
				return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "finished"}}}, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		})
	})
	srv := httptest.NewUnstartedServer(handler.NewPlatformMCP(fleet{"a": a}))
	srv.Config.WriteTimeout = 100 * time.Millisecond
	srv.Start()
	defer srv.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: srv.URL + "/mcp", DisableStandaloneSSE: true}, nil)
	require.NoError(t, err)
	defer session.Close()
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "slow_tool", Arguments: map[string]any{"instance_id": "a"}})
	require.NoError(t, err)
	require.False(t, result.IsError, "%+v", result.Content[0])
	require.Equal(t, "finished", result.Content[0].(*mcp.TextContent).Text)
}
