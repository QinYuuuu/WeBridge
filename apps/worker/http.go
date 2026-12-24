package main

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"sync/atomic"
)

type status struct {
	DisplayReady   bool    `json:"display_ready"`
	ProcessRunning bool    `json:"process_running"`
	WindowReady    bool    `json:"window_ready"`
	LoginState     string  `json:"login_state"`
	Window         *window `json:"window,omitempty"`
}

type window struct {
	Width  uint16 `json:"width"`
	Height uint16 `json:"height"`
}

type source interface {
	healthy() bool
	observe(capture bool) (status, []byte)
}

func routes(cfg workerConfig, client source) http.Handler {
	var capturing atomic.Bool
	mux := http.NewServeMux()
	mux.Handle("GET /v1/wechat/control", controlHandler(startVNC))
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		if !client.healthy() {
			http.Error(w, "UNAVAILABLE", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("OK"))
	})
	mux.HandleFunc("GET /v1/wechat/status", func(w http.ResponseWriter, r *http.Request) {
		state, _ := client.observe(false)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(state)
	})
	mux.HandleFunc("GET /v1/wmpf/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(currentWMPFStatus(cfg.WMPFEnabled))
	})
	mux.HandleFunc("GET /v1/wechat/frame", func(w http.ResponseWriter, r *http.Request) {
		if !capturing.CompareAndSwap(false, true) {
			http.Error(w, "CAPTURE_BUSY", http.StatusTooManyRequests)
			return
		}
		defer capturing.Store(false)
		state, frame := client.observe(true)
		if !state.WindowReady || len(frame) == 0 {
			http.Error(w, "FRAME_UNAVAILABLE", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(frame)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.URL.Path != "/health" && (cfg.APIKey == "" || subtle.ConstantTimeCompare(
			[]byte(r.Header.Get("Authorization")), []byte("Bearer "+cfg.APIKey)) != 1) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "UNAUTHORIZED", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	})
}
