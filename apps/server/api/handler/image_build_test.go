package handler_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	mockcomponent "webridge/apps/server/_mocks/webridge/apps/server/component"
	"webridge/apps/server/api/handler"
	"webridge/apps/server/api/router"
	"webridge/apps/server/component"
)

func TestWorkerImageBuild(t *testing.T) {
	c := mockcomponent.NewMockInstance(t)
	build := mockcomponent.NewMockImageBuild(t)
	h := handler.NewTestInstanceHandler(c, build, "wslc")
	api := router.NewWithHandler(h)
	build.EXPECT().Close().Once()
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
	for _, body := range []string{`{"refresh_base":"yes"}`, `{"port":23100}`, `{"tag":"other"}`, `null`, `{}{}`} {
		require.Equal(t, 400, call("POST", body, local).Code)
	}
	build.EXPECT().Status().Return(component.BuildStatus{State: "IDLE"}).Once()
	checkResponse(t, call("GET", "", local), 200, map[string]any{"state": "IDLE", "log": ""})
	build.EXPECT().Start(key, false).Return(component.BuildStatus{State: "RUNNING"}).Once()
	checkResponse(t, call("POST", "{}", local), 202, map[string]any{"state": "RUNNING", "log": ""})
	build.EXPECT().Start(key, true).Return(component.BuildStatus{State: "RUNNING"}).Once()
	checkResponse(t, call("POST", `{"refresh_base":true}`, local), 202, map[string]any{"state": "RUNNING", "log": ""})
	build.EXPECT().Status().Return(component.BuildStatus{State: "FAILED", Log: "build failed"}).Once()
	checkResponse(t, call("GET", "", local), 200, map[string]any{"state": "FAILED", "log": "build failed"})

	api = router.NewWithHandler(handler.NewTestInstanceHandler(c, build, "unsupported"))
	require.Equal(t, http.StatusNotFound, call("POST", "{}", local).Code)
}
