// Package mcp implements the local Worker MCP client over HTTP.
package mcp

import (
	"context"
	"errors"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

var ErrUnavailable = errors.New("BRIDGE_UNAVAILABLE: check the running instance and retry")

// Client owns one upstream MCP session over HTTP. The caller selects the
// target, supplies any lifecycle checks, and closes the client after use.
type Client interface {
	ListTools(context.Context) ([]*mcpsdk.Tool, error)
	CallTool(context.Context, *mcpsdk.CallToolParams) (*mcpsdk.CallToolResult, error)
	Close() error
}

type client struct {
	session *mcpsdk.ClientSession
}

type clientOptions struct {
	checkClose func(context.Context) error
}

type Option func(*clientOptions)

// WithCloseCheck lets routing code verify that the target is still current
// before sending the credential-bearing session DELETE to that endpoint.
func WithCloseCheck(check func(context.Context) error) Option {
	return func(opts *clientOptions) { opts.checkClose = check }
}

// Do not send Worker credentials through environment proxies or redirects.
// The pool is shared; session state remains local to each client.
var mcpHTTP = &http.Transport{
	DialContext:     (&net.Dialer{Timeout: 4 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	IdleConnTimeout: 30 * time.Second, MaxResponseHeaderBytes: 16 << 10,
}

type mcpTransport struct {
	checkClose func(context.Context) error
}

func (t mcpTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == http.MethodDelete && t.checkClose != nil {
		if err := t.checkClose(r.Context()); err != nil {
			return nil, ErrUnavailable
		}
	}
	return mcpHTTP.RoundTrip(r)
}

// New connects to an inspected loopback MCP endpoint. Connection setup
// is bounded; long-running tools use their caller's context for cancellation.
func New(ctx context.Context, target string, options ...Option) (Client, error) {
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User != nil || u.Path != "/mcp" || u.Query().Get("token") == "" {
		return nil, ErrUnavailable
	}
	return connect(ctx, target, options...)
}

// NewInternal accepts only an endpoint from container inspection. Never
// relax New's loopback-only policy for URL strings.
func NewInternal(ctx context.Context, endpoint netip.AddrPort, token string, options ...Option) (Client, error) {
	if !endpoint.Addr().Is4() || !endpoint.Addr().IsGlobalUnicast() || endpoint.Port() == 0 || token == "" {
		return nil, ErrUnavailable
	}
	return connect(ctx, "http://"+endpoint.String()+"/mcp?token="+url.QueryEscape(token), options...)
}

func connect(ctx context.Context, target string, options ...Option) (Client, error) {
	var opts clientOptions
	for _, option := range options {
		option(&opts)
	}
	httpClient := &http.Client{
		Transport:     mcpTransport{checkClose: opts.checkClose},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	sdkClient := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "webridge", Version: "1.0.0"}, nil)
	connectCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	session, err := sdkClient.Connect(connectCtx, &mcpsdk.StreamableClientTransport{
		Endpoint: target, HTTPClient: httpClient, DisableStandaloneSSE: true, MaxRetries: -1, MaxEventSize: 16 << 20,
	}, nil)
	if err != nil {
		return nil, ErrUnavailable
	}
	return &client{session: session}, nil
}

func (c *client) ListTools(ctx context.Context) ([]*mcpsdk.Tool, error) {
	tools := []*mcpsdk.Tool{}
	// Tools follows pagination, so callers always receive the complete catalog.
	for tool, err := range c.session.Tools(ctx, nil) {
		if err != nil {
			return nil, ErrUnavailable
		}
		tools = append(tools, tool)
	}
	return tools, nil
}

func (c *client) CallTool(ctx context.Context, params *mcpsdk.CallToolParams) (*mcpsdk.CallToolResult, error) {
	out := *params
	out.Meta = maps.Clone(params.Meta)
	// Protocol negotiation belongs to this upstream session, not the Agent's.
	delete(out.Meta, mcpsdk.MetaKeyProtocolVersion)
	delete(out.Meta, mcpsdk.MetaKeyClientInfo)
	delete(out.Meta, mcpsdk.MetaKeyClientCapabilities)
	result, err := c.session.CallTool(ctx, &out)
	if err != nil || result == nil {
		// SDK errors may contain the credential-bearing endpoint URL.
		return nil, ErrUnavailable
	}
	return result, nil
}

func (c *client) Close() error {
	if err := c.session.Close(); err != nil {
		return ErrUnavailable
	}
	return nil
}
