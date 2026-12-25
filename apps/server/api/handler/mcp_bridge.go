package handler

import (
	"context"
	"encoding/json"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	buildermcp "webridge/apps/server/builder/mcp"
	"webridge/apps/server/common/types"
)

func (p *PlatformMCP) openBridge(ctx context.Context, item types.Instance) (buildermcp.Client, error) {
	if item.State != "RUNNING" || item.Boot == "" {
		return nil, types.ErrNotRunning
	}
	if item.WMPF == nil || !item.WMPF.Available {
		return nil, buildermcp.ErrUnavailable
	}
	route := *item.WMPF
	token := item.Environment["MCP_TOKEN"]
	check := buildermcp.WithCloseCheck(func(ctx context.Context) error {
		// An old container's port may already belong to a different process.
		current, err := p.lookup(ctx, item.ID)
		if err != nil || current.State != "RUNNING" || current.Boot != item.Boot || current.Generation != item.Generation ||
			current.WMPF == nil || *current.WMPF != route || current.Environment["MCP_TOKEN"] != token {
			return buildermcp.ErrUnavailable
		}
		return nil
	})
	if route.InternalEndpoint.IsValid() {
		return buildermcp.NewInternal(ctx, route.InternalEndpoint, token, check)
	}
	return buildermcp.New(ctx, route.MCPURL, check)
}

type bridgeStatus struct {
	Instance      string `json:"instance_id"`
	Generation    int    `json:"session_generation"`
	Connected     bool   `json:"cdp_connected"`
	AppService    bool   `json:"appservice_selected"`
	State         string `json:"appservice_state,omitempty"`
	SelectedAppID string `json:"selected_app_id,omitempty"`
	PinnedAppID   string `json:"pinned_app_id,omitempty"`
}

func (p *PlatformMCP) status(ctx context.Context, _ *mcp.CallToolRequest, in instanceInput) (*mcp.CallToolResult, bridgeStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	item, err := p.lookup(ctx, in.ID)
	if err != nil {
		return nil, bridgeStatus{}, err
	}
	session, err := p.openBridge(ctx, item)
	if err != nil {
		return nil, bridgeStatus{}, err
	}
	// instance_id is only used for routing. The Worker status tool takes no arguments.
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "status", Arguments: struct{}{}})
	closeErr := session.Close()
	if err != nil || closeErr != nil || result.IsError || len(result.Content) != 1 {
		return nil, bridgeStatus{}, buildermcp.ErrUnavailable
	}
	// The bundled TypeScript bridge returns JSON text, including for tool failures.
	content, ok := result.Content[0].(*mcp.TextContent)
	var status struct {
		OK            bool      `json:"ok"`
		Connected     *bool     `json:"cdpConnected"`
		Selected      *struct{} `json:"appserviceSelected"`
		State         string    `json:"appserviceState"`
		SelectedAppID string    `json:"selected_app_id"`
		PinnedAppID   string    `json:"pinned_app_id"`
	}
	if !ok || json.Unmarshal([]byte(content.Text), &status) != nil || !status.OK || status.Connected == nil {
		return nil, bridgeStatus{}, buildermcp.ErrUnavailable
	}
	switch status.State {
	case "DISCONNECTED", "CONNECTING", "WAITING_MINIAPP", "SELECTING", "READY":
	default:
		status.State = "" // Older bridges provide only the two flags.
	}
	return nil, bridgeStatus{
		Instance: item.ID, Generation: item.Generation, Connected: *status.Connected,
		AppService: status.Selected != nil, State: status.State,
		SelectedAppID: status.SelectedAppID, PinnedAppID: status.PinnedAppID,
	}, nil
}
