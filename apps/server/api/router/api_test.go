package router_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	mockcontainer "webridge/_mocks/webridge/apps/server/builder/container"
	"webridge/apps/server/api/router"
	"webridge/apps/server/builder/container"
	"webridge/apps/server/builder/store/database"
	"webridge/apps/server/common/types"
	"webridge/apps/server/component"
)

const key = "test-key-0123456789"

func TestInstances(t *testing.T) {
	db, err := database.NewDB(t.Context(), database.DBConfig{DSN: ":memory:"})
	require.NoError(t, err)
	defer db.Close()
	runtime := mockcontainer.NewMockRuntime(t)
	c := component.NewInstanceComponent(database.NewInstanceStoreWithDB(db), database.NewOperationStoreWithDB(db), runtime)
	h := router.New(c, "test")
	request := func(path, body, k string, status int, out any) {
		t.Helper()
		method := http.MethodGet
		if body != "" {
			method = http.MethodPost
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", k)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, w.Body.String())
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
		if out != nil {
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), out))
		}
	}
	const root = "/v1/instances"
	for _, body := range []string{"null", "{}{}", "[]", `{"image":"other"}`, `{"profile_ref":"file"}`} {
		request(root, body, key, 400, nil)
	}
	request(root, "{}", "", 400, nil)
	request(root+"/missing", "", "", 404, nil)
	request(root+"/missing/start", "{}", key, 404, nil)
	request("/v1/operations/missing", "", "", 404, nil)
	var a, retry types.Instance
	request(root, `{"name":"A"}`, key, 201, &a)
	request(root, `{"name":"A"}`, key, 201, &retry)
	require.Equal(t, a, retry)
	require.NotEmpty(t, a.Profile)
	require.Equal(t, "STOPPED", a.State)
	request(root, `{"name":"B"}`, key, 409, nil)
	path := root + "/" + a.ID
	request(path+"/start", `{"command":"other"}`, key, 400, nil)
	var op, again types.Operation
	request(path+"/start", "{}", key, 202, &op)
	request(path+"/start", "{}", key, 202, &again)
	require.Equal(t, op, again)
	request(path+"/stop", "{}", key, 409, nil)
	spec := container.Spec{InstanceID: a.ID, Profile: a.Profile}
	ready := container.State{Exists: true, Running: true, Ready: true, BootID: "boot1"}
	runtime.EXPECT().Inspect(mock.Anything, spec).Return(container.State{}, nil).Once()
	runtime.EXPECT().Start(mock.Anything, spec).Return(nil).Once()
	runtime.EXPECT().Inspect(mock.Anything, spec).Return(ready, nil)
	runtime.EXPECT().Stop(mock.Anything, spec).Return(nil).Once()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); c.Run(ctx) }()
	defer func() { cancel(); <-done }()
	wait := func(id string) {
		t.Helper()
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			var o types.Operation
			request("/v1/operations/"+id, "", "", 200, &o)
			if o.Status == "SUCCEEDED" {
				require.Equal(t, "confirmed", o.Effect)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("operation did not finish")
	}
	wait(op.ID)
	request(path, "", "", 200, &retry)
	require.Equal(t, "RUNNING", retry.State)
	require.Equal(t, "UNKNOWN", retry.Login)
	require.Equal(t, 1, retry.Generation)
	request(path+"/stop", "{}", key, 202, &again)
	wait(again.ID)
	request(path+"/start", "{}", key, 202, &again)
	require.Equal(t, op.ID, again.ID)
	var list struct{ Items []types.Instance }
	request(root, "", "", 200, &list)
	require.Len(t, list.Items, 1)
	require.Equal(t, "STOPPED", list.Items[0].State)
	require.Empty(t, list.Items[0].Boot)
	require.Equal(t, a.Profile, list.Items[0].Profile)
}
