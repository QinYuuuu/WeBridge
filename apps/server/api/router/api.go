package router

import (
	"net/http"

	"webridge/apps/server/api/handler"
	"webridge/apps/server/component"
	"webridge/apps/web"
)

func New(instances *component.InstanceComponent, mode string) http.Handler {
	h := handler.NewInstanceHandler(instances, mode)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/instances", h.List)
	mux.HandleFunc("GET /v1/instances/{id}", h.Get)
	mux.HandleFunc("POST /v1/instances", h.Create)
	mux.HandleFunc("POST /v1/instances/{id}/start", h.Submit("start"))
	mux.HandleFunc("POST /v1/instances/{id}/stop", h.Submit("stop"))
	mux.HandleFunc("GET /v1/operations/{id}", h.Operation)
	mux.Handle("GET /", http.FileServerFS(web.Assets))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		mux.ServeHTTP(w, r)
	})
}
