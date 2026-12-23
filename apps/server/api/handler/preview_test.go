package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"webridge/apps/server/api/router"
	"webridge/apps/server/common/types"
)

func TestPreviewHTTP(t *testing.T) {
	h, c := newHandler(t)
	api := router.NewWithHandler(h)
	token := uuid.NewString()
	base := "http://127.0.0.1:3780/v1/instances/a/previews"
	call := func(r *http.Request) *httptest.ResponseRecorder {
		r.Header.Set("X-Preview-Token", token)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		return w
	}
	request := func(method, url string) *http.Request {
		r := httptest.NewRequest(method, url, strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key)
		return r
	}
	p := types.Preview{ID: "pv_1", Generation: 1}
	c.EXPECT().OpenPreview(mock.Anything, "a", token, key).Return(p, nil).Once()
	checkResponse(t, call(request("POST", base)), 201, p)
	frame := &types.PreviewFrame{PNG: []byte("png"), LoginQR: true}
	path := base + "/pv_1/frame"
	c.EXPECT().PreviewFrame(mock.Anything, "a", "pv_1", token).Return(frame, nil).Once()
	w := call(request("GET", path))
	require.Equal(t, 200, w.Code)
	require.Equal(t, "image/png", w.Header().Get("Content-Type"))
	require.Equal(t, "visible", w.Header().Get("X-WeBridge-Login-QR"))
	require.Equal(t, frame.PNG, w.Body.Bytes())
	for err, code := range map[error]int{
		types.ErrNotFound: 404, types.ErrCaptureBusy: 429, types.ErrFrameUnavailable: 503,
		types.ErrWorkerTimeout: 504, types.ErrWorkerUnauthorized: 502,
	} {
		c.EXPECT().PreviewFrame(mock.Anything, "a", "pv_1", token).Return(nil, err).Once()
		checkResponse(t, call(request("GET", path)), code, map[string]any{"error": map[string]string{"code": err.Error()}})
	}
	c.EXPECT().ClosePreview("a", "pv_1", token).Return(nil).Once()
	require.Equal(t, 204, call(request("DELETE", base+"/pv_1")).Code)
}

func TestPreviewRejectsForeignRequests(t *testing.T) {
	h, _ := newHandler(t)
	api := router.NewWithHandler(h)
	for _, tc := range []struct {
		host, origin, token, query string
		status                     int
	}{
		{"localhost", "", "", "", 400},
		{"localhost", "", uuid.NewString(), "?foo=1", 400},
		{"other.test", "", uuid.NewString(), "", 404},
		{"127.0.0.1:3780", "http://localhost:4444", uuid.NewString(), "", 404},
	} {
		r := httptest.NewRequest("GET", "http://"+tc.host+"/v1/instances/a/previews/b/frame"+tc.query, nil)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("X-Preview-Token", tc.token)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		require.Equal(t, tc.status, w.Code)
	}
}
