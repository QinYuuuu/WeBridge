package router

import (
	"context"
	"net/http"

	"webridge/apps/server/api/handler"
	"webridge/apps/server/common/config"
	"webridge/apps/server/web"
)

type Router struct {
	http.Handler
	instances *handler.InstanceHandler
}

func New(cfg *config.Config) (*Router, error) {
	h, err := handler.NewInstanceHandler(cfg)
	if err != nil {
		return nil, err
	}
	return NewWithHandler(h), nil
}

func (r *Router) Run(ctx context.Context) {
	r.instances.Run(ctx)
}

func (r *Router) Close() error {
	return r.instances.Close()
}

func NewWithHandler(h *handler.InstanceHandler) *Router {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /mcp", h.MCP)
	mux.HandleFunc("GET /mcp", h.MCP)
	mux.HandleFunc("DELETE /mcp", h.MCP)
	mux.HandleFunc("GET /v1/worker-image/build", h.WorkerImageBuild)
	mux.HandleFunc("POST /v1/worker-image/build", h.WorkerImageBuild)
	mux.HandleFunc("GET /v1/instances", h.List)
	mux.HandleFunc("GET /v1/instances/{id}", h.Get)
	mux.HandleFunc("POST /v1/instances", h.Create)
	mux.HandleFunc("POST /v1/instances/{id}/start", h.Submit("start"))
	mux.HandleFunc("POST /v1/instances/{id}/stop", h.Submit("stop"))
	mux.HandleFunc("DELETE /v1/instances/{id}", h.Submit("delete"))
	mux.HandleFunc("GET /v1/operations/{id}", h.Operation)
	mux.HandleFunc("POST /v1/instances/{id}/previews", h.Preview)
	mux.HandleFunc("GET /v1/instances/{id}/previews/{preview}/frame", h.Preview)
	mux.HandleFunc("GET /v1/instances/{id}/previews/{preview}/control", h.Control)
	mux.HandleFunc("DELETE /v1/instances/{id}/previews/{preview}", h.Preview)
	mux.Handle("GET /", http.FileServerFS(web.Assets))
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		// noVNC decodes JPEG rectangles as data URLs before drawing to canvas.
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' blob: data:; frame-ancestors 'none'; base-uri 'none'")
		mux.ServeHTTP(w, r)
	})
	return &Router{Handler: api, instances: h}
}
