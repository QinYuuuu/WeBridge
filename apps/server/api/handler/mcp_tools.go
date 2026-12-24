package handler

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"webridge/apps/server/common/types"
)

func platformTool(name string) bool {
	switch name {
	case "list_instances", "get_instance", "wmpf_status":
		return true
	}
	return false
}

func toolFailure(err error) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: err.Error()}}}
}

// Middleware keeps discovery request-local. Registering discovered tools on the
// shared server would leave stale tools behind and race across instance restarts.
func (p *PlatformMCP) bridgeToolsMiddleware(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		switch method {
		case "tools/list":
			result, err := next(ctx, method, req)
			if err != nil {
				return nil, err
			}
			listed := result.(*mcp.ListToolsResult)
			listed.Tools = append(listed.Tools, p.discoverBridgeTools(ctx)...)
			slices.SortFunc(listed.Tools, func(a, b *mcp.Tool) int { return strings.Compare(a.Name, b.Name) })
			return listed, nil
		case "tools/call":
			call := req.(*mcp.CallToolRequest)
			if !platformTool(call.Params.Name) {
				return p.callBridgeTool(ctx, call)
			}
		}
		return next(ctx, method, req)
	}
}

func (p *PlatformMCP) bridgeTools(ctx context.Context, id string) ([]*mcp.Tool, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	item, err := p.lookup(ctx, id)
	if err != nil {
		return nil, err
	}
	session, err := p.openBridge(ctx, item)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	return session.ListTools(ctx)
}

func (p *PlatformMCP) discoverBridgeTools(ctx context.Context) []*mcp.Tool {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	items, err := p.instances.List(ctx)
	if err != nil {
		return nil // Platform tools remain available even if discovery fails.
	}
	slices.SortFunc(items, func(a, b types.Instance) int { return strings.Compare(a.ID, b.ID) })
	lists := make([][]*mcp.Tool, len(items))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for i, item := range items {
		if item.State != "RUNNING" {
			continue
		}
		wg.Go(func() {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				return
			}
			// List returns database summaries; Get resolves current bridge ports.
			lists[i], _ = p.bridgeTools(ctx, item.ID)
		})
	}
	wg.Wait()
	seen := map[string]bool{}
	out := []*mcp.Tool{}
	for _, list := range lists {
		for _, tool := range list {
			if platformTool(tool.Name) || seen[tool.Name] {
				continue
			}
			if routed := routedTool(tool); routed != nil {
				seen[tool.Name] = true
				out = append(out, routed)
			}
		}
	}
	return out
}

func routedTool(tool *mcp.Tool) *mcp.Tool {
	schema, ok := tool.InputSchema.(map[string]any)
	if !ok {
		return nil
	}
	properties, _ := schema["properties"].(map[string]any)
	if _, exists := properties["instance_id"]; exists {
		// instance_id is reserved for routing at the platform endpoint.
		return nil
	}
	schema = maps.Clone(schema)
	properties = maps.Clone(properties)
	if properties == nil {
		properties = map[string]any{}
	}
	properties["instance_id"] = map[string]any{"type": "string", "minLength": 1, "description": "Target instance_id from list_instances"}
	schema["properties"] = properties
	required, _ := schema["required"].([]any)
	schema["required"] = append(slices.Clone(required), "instance_id")
	routed := *tool
	routed.InputSchema = schema
	return &routed
}

func (p *PlatformMCP) callBridgeTool(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var args map[string]json.RawMessage
	if json.Unmarshal(req.Params.Arguments, &args) != nil || args == nil {
		return toolFailure(types.ErrInvalid), nil
	}
	var id string
	if json.Unmarshal(args["instance_id"], &id) != nil || strings.TrimSpace(id) == "" {
		return toolFailure(types.ErrInvalid), nil
	}
	delete(args, "instance_id")
	item, err := p.lookup(ctx, id)
	if err != nil {
		return toolFailure(err), nil
	}
	session, err := p.openBridge(ctx, item)
	if err != nil {
		return toolFailure(err), nil
	}
	defer session.Close()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name: req.Params.Name, Arguments: args, Meta: req.Params.Meta,
		InputResponses: req.Params.InputResponses, RequestState: req.Params.RequestState,
	})
	if err != nil {
		return toolFailure(err), nil
	}
	// Preserve all content types, structured content, metadata and tool errors.
	// A cleanup failure must not turn a completed mutation into a retry.
	return result, nil
}
