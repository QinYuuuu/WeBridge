package handler

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"webridge/apps/server/common/types"
)

type instanceReader interface {
	List(context.Context) ([]types.Instance, error)
	Get(context.Context, string) (types.Instance, error)
}

// Each tool call selects its own instance. No current instance or session
// handle is shared between requests.
type PlatformMCP struct {
	http.Handler
	instances instanceReader
}

func NewPlatformMCP(instances instanceReader) *PlatformMCP {
	p := &PlatformMCP{instances: instances}
	server := mcp.NewServer(&mcp.Implementation{Name: "webridge", Version: "1.0.0"}, &mcp.ServerOptions{
		Instructions: "Use list_instances to find instance IDs. Worker tools keep their original names and arguments; add instance_id to select the target Worker. Refresh tools/list after starting an instance to discover its tools.",
	})
	mcp.AddTool(server, readTool("list_instances", "List WeBridge instance IDs, names and lifecycle states."), p.list)
	mcp.AddTool(server, readTool("get_instance", "Read one instance's current login state and bridge availability."), p.get)
	mcp.AddTool(server, readTool("wmpf_status", "Call the selected running instance’s bridge status tool and report its CDP and appservice state."), p.status)
	server.AddReceivingMiddleware(p.bridgeToolsMiddleware)
	transport := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, &mcp.StreamableHTTPOptions{
		Stateless: true, JSONResponse: true, MaxRequestBodyBytes: 16 << 20, PropagateRequestCancellation: true,
	})
	p.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		peer, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil || !peer.Addr().IsLoopback() || !localRequest(r) || r.URL.RawQuery != "" {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		// Worker tools can run for minutes; their caller controls cancellation.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
		transport.ServeHTTP(w, r)
	})
	return p
}

func readTool(name, description string) *mcp.Tool {
	return &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}
}

type instanceInput struct {
	ID string `json:"instance_id" jsonschema:"Exact instance_id from list_instances"`
}

// Never serialize types.Instance here. Its WMPF field includes the Worker secret.
type summary struct {
	ID         string `json:"instance_id"`
	Name       string `json:"name"`
	State      string `json:"state"`
	Generation int    `json:"session_generation"`
}

type instanceList struct {
	Items []summary `json:"items"`
}

type instanceDetail struct {
	summary
	Login     string `json:"login_state"`
	Published bool   `json:"bridge_published"`
}

func summarize(i types.Instance) summary {
	return summary{i.ID, i.Name, i.State, i.Generation}
}

func (p *PlatformMCP) list(ctx context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, instanceList, error) {
	items, err := p.instances.List(ctx)
	if err != nil {
		return nil, instanceList{}, errors.New("INSTANCE_LIST_UNAVAILABLE")
	}
	out := instanceList{Items: make([]summary, len(items))}
	for j, item := range items {
		out.Items[j] = summarize(item)
	}
	return nil, out, nil
}

func (p *PlatformMCP) lookup(ctx context.Context, id string) (types.Instance, error) {
	if strings.TrimSpace(id) == "" {
		return types.Instance{}, types.ErrInvalid
	}
	item, err := p.instances.Get(ctx, id)
	if errors.Is(err, types.ErrNotFound) {
		return types.Instance{}, types.ErrNotFound
	}
	if err != nil || item.ID != id {
		return types.Instance{}, types.ErrWorkerUnavailable
	}
	return item, nil
}

func (p *PlatformMCP) get(ctx context.Context, _ *mcp.CallToolRequest, in instanceInput) (*mcp.CallToolResult, instanceDetail, error) {
	item, err := p.lookup(ctx, in.ID)
	if err != nil {
		return nil, instanceDetail{}, err
	}
	return nil, instanceDetail{summarize(item), item.Login, item.WMPF != nil && item.WMPF.Available}, nil
}
