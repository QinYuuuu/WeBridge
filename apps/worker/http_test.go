package main

import (
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

type testSource struct {
	ready bool
	calls []bool
}

func (s *testSource) healthy() bool { return s.ready }
func (s *testSource) observe(capture bool) (status, []byte) {
	s.calls = append(s.calls, capture)
	result := status{DisplayReady: true, ProcessRunning: true, LoginState: "UNKNOWN"}
	if !s.ready {
		return result, nil
	}
	result.Window = &window{Width: 2, Height: 1}
	result.WindowReady = true
	if !capture {
		return result, nil
	}
	canvas := image.NewRGBA(image.Rect(0, 0, 2, 1))
	drawWindow(canvas, canvas.Bounds(), 24, []byte{1, 2, 3, 0, 10, 20, 30, 0})
	return result, encodePNG(canvas)
}

func TestWorkerHTTP(t *testing.T) {
	source := &testSource{}
	server := routes(workerConfig{APIKey: "token"}, source)
	get := func(path, auth string, code int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("Authorization", auth)
		w := httptest.NewRecorder()
		server.ServeHTTP(w, r)
		require.Equal(t, code, w.Code)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		return w
	}
	get("/health", "", 503)
	get("/v1/wechat/status", "", 401)
	get("/v1/wmpf/status", "", 401)
	var debug wmpfStatus
	require.NoError(t, json.Unmarshal(get("/v1/wmpf/status", "Bearer token", 200).Body.Bytes(), &debug))
	require.True(t, debug.Enabled)
	get("/v1/wechat/frame?token=token", "Bearer wrong", 401)
	get("/v1/wechat/control", "Bearer wrong", 401)
	get("/v1/wechat/control", "Bearer token", 400)
	require.Empty(t, source.calls)
	get("/v1/wechat/frame", "Bearer token", 503)
	source.ready = true
	get("/health", "", 200)
	report := get("/v1/wechat/status", "Bearer token", 200)
	require.JSONEq(t, `{"display_ready":true,"process_running":true,"window_ready":true,
		"login_state":"UNKNOWN","window":{"width":2,"height":1}}`, report.Body.String())
	frame := get("/v1/wechat/frame", "Bearer token", 200)
	require.Equal(t, []bool{true, false, true}, source.calls)
	require.Equal(t, "image/png", frame.Header().Get("Content-Type"))
	img, err := png.Decode(frame.Body)
	require.NoError(t, err)
	require.Equal(t, color.RGBA{R: 3, G: 2, B: 1, A: 255}, img.At(0, 0))
	require.Equal(t, color.RGBA{R: 30, G: 20, B: 10, A: 255}, img.At(1, 0))

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/v1/wechat/frame", nil)
	r.Header.Set("Authorization", "Bearer token")
	server.ServeHTTP(w, r)
	require.Equal(t, 405, w.Code)
}

func TestMissingAPIKeyDisablesPreview(t *testing.T) {
	source := &testSource{ready: true}
	server := routes(workerConfig{}, source)
	for _, path := range []string{"/v1/wechat/status", "/v1/wechat/frame", "/v1/wechat/control"} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("Authorization", "Bearer ")
		server.ServeHTTP(w, r)
		require.Equal(t, 401, w.Code)
	}
	require.Empty(t, source.calls)
}
