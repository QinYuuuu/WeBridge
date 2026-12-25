package worker

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func serve(t *testing.T, h http.HandlerFunc) uint16 {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return uint16(s.Listener.Addr().(*net.TCPAddr).Port)
}

func TestClientFactory(t *testing.T) {
	factory := NewClientFactory()
	first := factory.ForEndpoint(netip.MustParseAddrPort("127.0.0.1:62151"), " first-key ")
	second := factory.ForEndpoint(netip.MustParseAddrPort("127.0.0.1:62152"), "second-key")
	require.Equal(t, NewClient(62151, "first-key"), first)
	require.Equal(t, NewClient(62152, "second-key"), second)
}

func TestClient(t *testing.T) {
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 3))))
	port := serve(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "GET", r.Method)
		assert.Empty(t, r.URL.RawQuery)
		if r.URL.Path == "/health" {
			assert.Empty(t, r.Header.Get("Authorization"))
			w.Write([]byte("OK"))
			return
		}
		assert.Equal(t, "Bearer test-key", r.Header.Get("Authorization"))
		switch r.URL.Path {
		case "/v1/wechat/status":
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Write([]byte(`{"display_ready":true,"process_running":true,"window_ready":true,
				"login_state":"UNKNOWN","window":{"width":2,"height":3}}`))
		case "/v1/wechat/frame":
			w.Header().Set("Content-Type", "image/png")
			w.Write(buf.Bytes())
		default:
			http.NotFound(w, r)
		}
	})
	c := NewClient(port, "test-key")
	require.NoError(t, c.Health(t.Context()))
	s, err := c.Status(t.Context())
	require.NoError(t, err)
	require.True(t, s.WindowReady)
	require.Equal(t, uint16(2), s.Window.Width)
	require.Equal(t, uint16(3), s.Window.Height)
	frame, err := c.Frame(t.Context())
	require.NoError(t, err)
	require.Equal(t, buf.Bytes(), frame.PNG)
	require.False(t, frame.LoginQR)
}

func TestLoginQRHint(t *testing.T) {
	for payload, expected := range map[string]bool{
		"http://weixin.qq.com/x/test":    true,
		"https://weixin.qq.com/x/test":   true,
		"http://weixin.qq.com/x/":        false,
		"http://weixin.qq.com/other":     false,
		"https://example.invalid/x/test": false,
	} {
		img, err := qrcode.NewQRCodeWriter().EncodeWithoutHint(payload, gozxing.BarcodeFormat_QR_CODE, 200, 200)
		require.NoError(t, err)
		require.Equal(t, expected, hasLoginQR(img))
	}
}

func TestClientRejectsBadResponses(t *testing.T) {
	for _, tc := range []struct {
		name        string
		code        int
		media, body string
		want        error
	}{
		{"unauthorized", 401, "text/plain", "secret", ErrUnauthorized},
		{"busy", 429, "text/plain", "secret", ErrBusy},
		{"no window", 503, "text/plain", "secret", ErrFrameUnavailable},
		{"unexpected", 500, "text/plain", "secret", ErrInvalidResponse},
		{"not png", 200, "image/png", "secret", ErrInvalidResponse},
		{"wrong type", 200, "text/html", "secret", ErrInvalidResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			port := serve(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.media)
				w.WriteHeader(tc.code)
				w.Write([]byte(tc.body))
			})
			frame, err := NewClient(port, "secret").Frame(t.Context())
			require.Nil(t, frame)
			require.ErrorIs(t, err, tc.want)
			require.NotContains(t, err.Error(), "secret")
		})
	}
	const valid = `{"display_ready":true,"process_running":true,"window_ready":false,"login_state":"UNKNOWN"}`
	for _, body := range []string{
		`{}`, `{"login_state":"UNKNOWN"}`,
		strings.Replace(valid, "false", "true", 1),
		strings.Replace(valid, "UNKNOWN", "private detail", 1),
		valid + strings.Repeat(" ", 16<<10),
	} {
		port := serve(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.(http.Flusher).Flush()
			w.Write([]byte(body))
		})
		_, err := NewClient(port, "key").Status(t.Context())
		require.ErrorIs(t, err, ErrInvalidResponse)
	}
}

func TestClientNeverFollowsRedirectsOrSendsMissingKey(t *testing.T) {
	var requests atomic.Int32
	port := serve(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Redirect(w, r, "/other", http.StatusFound)
	})
	_, err := NewClient(port, "  ").Status(t.Context())
	require.ErrorIs(t, err, ErrUnauthorized)
	require.ErrorIs(t, NewClient(0, "key").Health(t.Context()), ErrUnavailable)
	require.Zero(t, requests.Load())
	_, err = NewClient(port, "key").Status(t.Context())
	require.ErrorIs(t, err, ErrInvalidResponse)
	require.EqualValues(t, 1, requests.Load())
}

func TestClientCancellation(t *testing.T) {
	port := serve(t, func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	c := NewClient(port, "test-key")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, c.Health(ctx), context.Canceled)
	ctx, cancel = context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	_, err := c.Frame(ctx)
	require.ErrorIs(t, err, context.DeadlineExceeded)
}
