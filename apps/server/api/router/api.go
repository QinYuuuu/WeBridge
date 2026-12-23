package router

import (
	"context"
	"net/http"

	"webridge/apps/server/api/handler"
	"webridge/apps/server/common/config"
	"webridge/apps/web"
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
	mux.HandleFunc("GET /v1/instances", h.List)
	mux.HandleFunc("GET /v1/instances/{id}", h.Get)
	mux.HandleFunc("POST /v1/instances", h.Create)
	mux.HandleFunc("POST /v1/instances/{id}/start", h.Submit("start"))
	mux.HandleFunc("POST /v1/instances/{id}/stop", h.Submit("stop"))
	mux.HandleFunc("GET /v1/operations/{id}", h.Operation)
	mux.Handle("GET /", http.FileServerFS(web.Assets))
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
	return &Router{Handler: api, instances: h}
}
