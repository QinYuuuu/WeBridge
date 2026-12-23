package handler

import (
	"net"
	"net/http"

	"github.com/google/uuid"

	"webridge/apps/server/api/httpbase"
	"webridge/apps/server/common/types"
)

func localRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	origin, site := r.Header.Get("Origin"), r.Header.Get("Sec-Fetch-Site")
	return (host == "127.0.0.1" || host == "localhost") &&
		(origin == "" || origin == "http://"+r.Host) && (site == "" || site == "same-origin")
}

// Bind each preview to a random page secret. Never put it in an image URL.
func (h *InstanceHandler) Preview(w http.ResponseWriter, r *http.Request) {
	if !localRequest(r) {
		httpbase.Respond(w, 0, nil, types.ErrNotFound)
		return
	}
	token := r.Header.Get("X-Preview-Token")
	if len(token) != 36 || uuid.Validate(token) != nil || len(r.Header.Values("X-Preview-Token")) != 1 || r.URL.RawQuery != "" {
		httpbase.Respond(w, 0, nil, types.ErrInvalid)
		return
	}
	id, preview := r.PathValue("id"), r.PathValue("preview")
	switch r.Method {
	case http.MethodPost:
		key, ok := writeRequest(w, r, &struct{}{})
		if !ok {
			return
		}
		result, err := h.instances.OpenPreview(r.Context(), id, token, key)
		httpbase.Respond(w, http.StatusCreated, result, err)
	case http.MethodGet:
		frame, err := h.instances.PreviewFrame(r.Context(), id, preview, token)
		if err != nil {
			httpbase.Respond(w, 0, nil, err)
			return
		}
		if frame.LoginQR {
			w.Header().Set("X-WeBridge-Login-QR", "visible")
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(frame.PNG)
	case http.MethodDelete:
		if err := h.instances.ClosePreview(id, preview, token); err != nil {
			httpbase.Respond(w, 0, nil, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
