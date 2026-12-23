package handler_test

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"webridge/apps/server/api/router"
)

func TestControlWebSocket(t *testing.T) {
	h, c := newHandler(t)
	server := httptest.NewServer(router.NewWithHandler(h))
	defer server.Close()
	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/v1/instances/a/previews/pv_1/control"
	for _, origin := range []string{"", "http://localhost:1234", "https://other.test"} {
		_, response, err := websocket.DefaultDialer.Dial(url, http.Header{"Origin": {origin}})
		require.Error(t, err)
		require.Equal(t, http.StatusNotFound, response.StatusCode)
		response.Body.Close()
	}
	dial := func() *websocket.Conn {
		ws, _, err := websocket.DefaultDialer.Dial(url, http.Header{"Origin": {server.URL}})
		require.NoError(t, err)
		ws.SetReadDeadline(time.Now().Add(3 * time.Second))
		return ws
	}
	bad := dial()
	require.NoError(t, bad.WriteMessage(websocket.TextMessage, []byte("bad")))
	_, _, err := bad.ReadMessage()
	require.Error(t, err)
	bad.Close()

	token := uuid.NewString()
	stream, remote := net.Pipe()
	defer remote.Close()
	remote.SetDeadline(time.Now().Add(3 * time.Second))
	c.EXPECT().OpenControl(mock.Anything, "a", "pv_1", token).Return(stream, nil).Once()
	ws := dial()
	defer ws.Close()
	require.NoError(t, ws.WriteMessage(websocket.TextMessage, []byte(token)))
	_, err = remote.Write([]byte("RFB 003.008\n"))
	require.NoError(t, err)
	kind, data, err := ws.ReadMessage()
	require.NoError(t, err)
	require.Equal(t, websocket.BinaryMessage, kind)
	require.Equal(t, "RFB 003.008\n", string(data))
	require.NoError(t, ws.WriteMessage(websocket.BinaryMessage, []byte{0, 1, 2}))
	got := make([]byte, 3)
	_, err = io.ReadFull(remote, got)
	require.NoError(t, err)
	require.Equal(t, []byte{0, 1, 2}, got)
	ws.Close()
	_, err = remote.Read(got)
	require.ErrorIs(t, err, io.EOF)
}
