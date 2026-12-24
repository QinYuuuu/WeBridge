package handler_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	mockcomponent "webridge/apps/server/_mocks/webridge/apps/server/component"
	"webridge/apps/server/api/handler"
	"webridge/apps/server/api/router"
	"webridge/apps/server/common/types"
)

const key = "test-key-0123456789"

func newHandler(t *testing.T) (*handler.InstanceHandler, *mockcomponent.MockInstance) {
	t.Helper()
	c := mockcomponent.NewMockInstance(t)
	return handler.NewInstanceHandlerWithComponent(c, "wslc"), c
}

func post(body string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", key)
	return req
}

func checkResponse(t *testing.T, w *httptest.ResponseRecorder, status int, want any) {
	t.Helper()
	require.Equal(t, status, w.Code)
	require.Equal(t, "application/json; charset=utf-8", w.Header().Get("Content-Type"))
	data, err := json.Marshal(want)
	require.NoError(t, err)
	require.JSONEq(t, string(data), w.Body.String())
}

func TestInstanceHandlerList(t *testing.T) {
	h, c := newHandler(t)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	items := []types.Instance{{ID: "inst_1", Name: "A"}}
	c.EXPECT().List(req.Context()).Return(items, nil).Once()

	w := httptest.NewRecorder()
	h.List(w, req)
	checkResponse(t, w, http.StatusOK, map[string]any{"runtime": "wslc", "items": items})
}

func TestInstanceHandlerGet(t *testing.T) {
	h, c := newHandler(t)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.SetPathValue("id", "inst_1")
	item := types.Instance{ID: "inst_1", State: "RUNNING"}
	c.EXPECT().Get(req.Context(), "inst_1").Return(item, nil).Once()

	w := httptest.NewRecorder()
	h.Get(w, req)
	checkResponse(t, w, http.StatusOK, item)
}

func TestInstanceHandlerCreate(t *testing.T) {
	for _, tc := range []struct {
		body      string
		debugMain bool
	}{{`{"name":"A"}`, false}, {`{"name":"A","wmpf_debug_main":false}`, false}, {`{"name":"A","wmpf_debug_main":true}`, true}} {
		h, c := newHandler(t)
		req := post(tc.body)
		item := types.Instance{ID: "inst_1", Name: "A", State: "STOPPED", WMPFDebugMain: tc.debugMain}
		c.EXPECT().Create(req.Context(), key, "A", tc.debugMain).Return(item, nil).Once()
		w := httptest.NewRecorder()
		h.Create(w, req)
		checkResponse(t, w, http.StatusCreated, item)
	}
}

func TestInstanceHandlerInvalidRequest(t *testing.T) {
	h, _ := newHandler(t)
	for _, body := range []string{"null", "{}{}", "[]", `{"image":"other"}`, `{"profile_ref":"file"}`, `{"wmpf_debug_main":"true"}`, `{"wmpf_debug_main":1}`} {
		w := httptest.NewRecorder()
		h.Create(w, post(body))
		require.Equal(t, http.StatusBadRequest, w.Code, body)
		require.JSONEq(t, `{"error":{"code":"BAD_INPUT"}}`, w.Body.String())
	}
	req := post("{}")
	req.Header.Del("Idempotency-Key")
	w := httptest.NewRecorder()
	h.Create(w, req)
	require.Equal(t, http.StatusBadRequest, w.Code)

	w = httptest.NewRecorder()
	h.Submit("start")(w, post(`{"command":"other"}`))
	require.Equal(t, http.StatusBadRequest, w.Code)
}

func TestInstanceHandlerSubmit(t *testing.T) {
	for _, kind := range []string{"start", "stop"} {
		t.Run(kind, func(t *testing.T) {
			h, c := newHandler(t)
			req := post("{}")
			req.SetPathValue("id", "inst_1")
			op := types.Operation{ID: "op_1", Instance: "inst_1", Kind: kind, Status: "QUEUED"}
			c.EXPECT().Submit(req.Context(), "inst_1", kind, key).Return(op, nil).Once()

			w := httptest.NewRecorder()
			h.Submit(kind)(w, req)
			checkResponse(t, w, http.StatusAccepted, op)
			require.Equal(t, "/v1/operations/op_1", w.Header().Get("Location"))
		})
	}
}

func TestDeleteInstance(t *testing.T) {
	h, c := newHandler(t)
	api := router.NewWithHandler(h)
	req := httptest.NewRequest(http.MethodDelete, "/v1/instances/inst_1", nil)
	w := httptest.NewRecorder()
	api.ServeHTTP(w, req)
	require.Equal(t, http.StatusBadRequest, w.Code)

	req.Header.Set("Idempotency-Key", key)
	op := types.Operation{ID: "op_1", Instance: "inst_1", Kind: "delete", Status: "QUEUED"}
	c.EXPECT().Submit(req.Context(), "inst_1", "delete", key).Return(op, nil).Once()
	w = httptest.NewRecorder()
	api.ServeHTTP(w, req)
	checkResponse(t, w, http.StatusAccepted, op)
	require.Equal(t, "/v1/operations/op_1", w.Header().Get("Location"))
}

func TestInstanceHandlerSubmitError(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{types.ErrBusy, http.StatusConflict, "INSTANCE_BUSY"},
		{types.ErrConflict, http.StatusConflict, "IDEMPOTENCY_CONFLICT"},
		{types.ErrNotFound, http.StatusNotFound, "RESOURCE_NOT_FOUND"},
		{errors.New("private detail"), http.StatusInternalServerError, "INTERNAL_ERROR"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			h, c := newHandler(t)
			req := post("{}")
			req.SetPathValue("id", "inst_1")
			c.EXPECT().Submit(req.Context(), "inst_1", "stop", key).Return(types.Operation{}, tc.err).Once()

			w := httptest.NewRecorder()
			h.Submit("stop")(w, req)
			checkResponse(t, w, tc.status, map[string]any{"error": map[string]string{"code": tc.code}})
			require.Empty(t, w.Header().Get("Location"))
		})
	}
}

func TestInstanceHandlerOperation(t *testing.T) {
	h, c := newHandler(t)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.SetPathValue("id", "op_1")
	op := types.Operation{ID: "op_1", Status: "SUCCEEDED"}
	c.EXPECT().Operation(req.Context(), "op_1").Return(op, nil).Once()

	w := httptest.NewRecorder()
	h.Operation(w, req)
	checkResponse(t, w, http.StatusOK, op)
}

func TestInstanceHandlerLifecycle(t *testing.T) {
	h, c := newHandler(t)
	c.EXPECT().Run(t.Context()).Return().Once()
	c.EXPECT().Close().Return(nil).Once()
	h.Run(t.Context())
	require.NoError(t, h.Close())
}
