package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"webridge/apps/server/api/handler"
	"webridge/apps/server/api/router"
)

func TestWorkerImageBuild(t *testing.T) {
	// No Dockerfile in this directory, so even a valid request cannot run WSLC.
	t.Chdir(t.TempDir())
	h, c := newHandler(t)
	api := router.NewWithHandler(h)
	c.EXPECT().Close().Return(nil).Once()
	t.Cleanup(func() { require.NoError(t, h.Close()) })
	const url = "http://127.0.0.1:3780/v1/worker-image/build"
	call := func(method, body, origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, url, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		return w
	}
	const local = "http://127.0.0.1:3780"
	require.Equal(t, 404, call("POST", "{}", "http://other.test").Code)
	require.Equal(t, 404, call("GET", "", "http://other.test").Code)
	for _, body := range []string{`{}`, `{"port":0}`, `{"port":65536}`, `{"port":-1}`, `{"port":8080,"tag":"other"}`} {
		require.Equal(t, 400, call("POST", body, local).Code)
	}
	const body = `{"port":23100}`
	checkResponse(t, call("GET", "", local), 200, map[string]any{"state": "IDLE", "log": "", "port": 0})
	checkResponse(t, call("POST", body, local), 202, map[string]any{"state": "RUNNING", "log": "", "port": 23100})
	require.Eventually(t, func() bool {
		return strings.Contains(call("GET", "", local).Body.String(), `"state":"FAILED"`)
	}, time.Second, time.Millisecond)
	require.Contains(t, call("POST", body, local).Body.String(), "Dockerfile")
	api = router.NewWithHandler(handler.NewInstanceHandlerWithComponent(c, "docker"))
	require.Equal(t, http.StatusNotFound, call("POST", "{}", local).Code)
}
