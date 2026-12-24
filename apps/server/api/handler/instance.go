package handler

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"

	"webridge/apps/server/api/httpbase"
	"webridge/apps/server/common/config"
	"webridge/apps/server/common/types"
	"webridge/apps/server/component"
)

type InstanceHandler struct {
	instances component.Instance
	build     component.ImageBuild
	mode      string
	platform  *PlatformMCP
}

func NewInstanceHandler(cfg *config.Config) (*InstanceHandler, error) {
	instances, err := component.NewInstanceComponent(cfg)
	if err != nil {
		return nil, err
	}
	var build component.ImageBuild
	switch cfg.Runtime {
	case "wslc":
		build = component.NewImageBuild()
	case "docker":
		build = component.NewDockerImageBuild()
	}
	return &InstanceHandler{
		instances: instances,
		build:     build,
		mode:      cfg.Runtime,
		platform:  NewPlatformMCP(instances),
	}, nil
}

// NewTestInstanceHandler injects components without constructing production dependencies.
// Tests that do not need image builds can pass nil for build.
func NewTestInstanceHandler(instances component.Instance, build component.ImageBuild, mode string) *InstanceHandler {
	return &InstanceHandler{instances: instances, build: build, mode: mode, platform: NewPlatformMCP(instances)}
}

func (h *InstanceHandler) Run(ctx context.Context) {
	h.instances.Run(ctx)
}

func (h *InstanceHandler) Close() error {
	if h.build != nil {
		h.build.Close()
	}
	return h.instances.Close()
}

func (h *InstanceHandler) MCP(w http.ResponseWriter, r *http.Request) {
	h.platform.ServeHTTP(w, r)
}

func (h *InstanceHandler) WorkerImageBuild(w http.ResponseWriter, r *http.Request) {
	if h.build == nil || (h.mode != "wslc" && h.mode != "docker") || !localRequest(r) {
		httpbase.Respond(w, 0, nil, types.ErrNotFound)
		return
	}
	if r.Method == http.MethodPost {
		key, ok := writeRequest(w, r, &struct{}{})
		if !ok {
			return
		}
		httpbase.Respond(w, http.StatusAccepted, h.build.Start(key), nil)
		return
	}
	httpbase.Respond(w, http.StatusOK, h.build.Status(), nil)
}

func writeRequest(w http.ResponseWriter, r *http.Request, body any) (string, bool) {
	key := r.Header.Get("Idempotency-Key")
	if len(key) < 16 || len(key) > 200 || len(r.Header.Values("Idempotency-Key")) != 1 || r.URL.RawQuery != "" {
		httpbase.Respond(w, 0, nil, types.ErrInvalid)
		return "", false
	}
	if r.Method == http.MethodDelete && r.ContentLength == 0 {
		return key, true
	}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if media != "application/json" || dec.Decode(&body) != nil || body == nil || dec.Decode(new(any)) != io.EOF {
		httpbase.Respond(w, 0, nil, types.ErrInvalid)
		return "", false
	}
	return key, true
}

func (h *InstanceHandler) List(w http.ResponseWriter, r *http.Request) {
	items, err := h.instances.List(r.Context())
	httpbase.Respond(w, http.StatusOK, map[string]any{"runtime": h.mode, "items": items}, err)
}

func (h *InstanceHandler) Get(w http.ResponseWriter, r *http.Request) {
	i, err := h.instances.Get(r.Context(), r.PathValue("id"))
	httpbase.Respond(w, http.StatusOK, i, err)
}

func (h *InstanceHandler) Create(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name          string `json:"name"`
		WMPFDebugMain bool   `json:"wmpf_debug_main"`
	}
	key, ok := writeRequest(w, r, &req)
	if !ok {
		return
	}
	i, err := h.instances.Create(r.Context(), key, req.Name, req.WMPFDebugMain)
	httpbase.Respond(w, http.StatusCreated, i, err)
}

func (h *InstanceHandler) Submit(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key, ok := writeRequest(w, r, &struct{}{})
		if !ok {
			return
		}
		op, err := h.instances.Submit(r.Context(), r.PathValue("id"), kind, key)
		if err == nil {
			w.Header().Set("Location", "/v1/operations/"+op.ID)
		}
		httpbase.Respond(w, http.StatusAccepted, op, err)
	}
}

func (h *InstanceHandler) Operation(w http.ResponseWriter, r *http.Request) {
	op, err := h.instances.Operation(r.Context(), r.PathValue("id"))
	httpbase.Respond(w, http.StatusOK, op, err)
}
