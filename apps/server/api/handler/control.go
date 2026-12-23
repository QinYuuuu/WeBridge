package handler

import (
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"

	"webridge/apps/server/api/httpbase"
	"webridge/apps/server/common/types"
)

// Browsers cannot add an X-Preview-Token header to a WebSocket. Authenticate
// the first message before opening the Worker stream, never via the URL.
func (h *InstanceHandler) Control(w http.ResponseWriter, r *http.Request) {
	if !localPreview(r) || len(r.Header.Values("Origin")) != 1 || r.Header.Get("Origin") == "" || r.URL.RawQuery != "" {
		httpbase.Respond(w, 0, nil, types.ErrNotFound)
		return
	}
	upgrader := websocket.Upgrader{HandshakeTimeout: 5 * time.Second}
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	ws.SetReadLimit(36)
	ws.SetReadDeadline(time.Now().Add(5 * time.Second))
	kind, token, err := ws.ReadMessage()
	if err != nil || kind != websocket.TextMessage || len(token) != 36 || uuid.Validate(string(token)) != nil {
		return
	}
	stream, err := h.instances.OpenControl(r.Context(), r.PathValue("id"), r.PathValue("preview"), string(token))
	if err != nil {
		code := "CONTROL_UNAVAILABLE"
		if err == types.ErrBusy || err == types.ErrNotFound {
			code = err.Error()
		}
		ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(4000, code), time.Now().Add(time.Second))
		return
	}
	defer stream.Close()
	relayControl(ws, stream)
}

func relayControl(ws *websocket.Conn, stream io.ReadWriter) {
	end := make(chan struct{}, 2)
	ws.SetReadLimit(1 << 20)
	ws.SetReadDeadline(time.Now().Add(45 * time.Second))
	ws.SetPongHandler(func(string) error { return ws.SetReadDeadline(time.Now().Add(45 * time.Second)) })
	go func() {
		defer func() { end <- struct{}{} }()
		for {
			kind, msg, err := ws.ReadMessage()
			if err != nil || kind != websocket.BinaryMessage {
				return
			}
			if _, err := stream.Write(msg); err != nil {
				return
			}
		}
	}()
	go func() {
		defer func() { end <- struct{}{} }()
		buf := make([]byte, 32<<10)
		for {
			n, err := stream.Read(buf)
			if n > 0 {
				ws.SetWriteDeadline(time.Now().Add(10 * time.Second))
				if ws.WriteMessage(websocket.BinaryMessage, buf[:n]) != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	ping := time.NewTicker(15 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-end:
			return
		case <-ping.C:
			if ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)) != nil {
				return
			}
		}
	}
}
