// Package worker implements the control center's local Worker HTTP protocol.
package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"

	"webridge/apps/server/common/types"
)

type Client interface {
	Health(context.Context) error
	Status(context.Context) (types.WeChatStatus, error)
	Frame(context.Context) (*types.PreviewFrame, error)
	Control(context.Context) (io.ReadWriteCloser, error)
}

var (
	ErrUnavailable      = types.ErrWorkerUnavailable
	ErrUnauthorized     = types.ErrWorkerUnauthorized
	ErrBusy             = types.ErrCaptureBusy
	ErrFrameUnavailable = types.ErrFrameUnavailable
	ErrInvalidResponse  = types.ErrWorkerInvalidResponse
)

// Never send the shared key through an environment proxy or to a redirect.
var localHTTP = &http.Client{
	Timeout: 5 * time.Second,
	Transport: &http.Transport{
		DisableCompression:     true,
		IdleConnTimeout:        30 * time.Second,
		MaxResponseHeaderBytes: 16 << 10,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type client struct {
	endpoint netip.AddrPort
	apiKey   string
}

// NewClient targets one inspected loopback binding. Resolve it again when
// the instance changes generation, even if the instance ID stays the same.
func NewClient(port uint16, apiKey string) Client {
	return newClient(netip.AddrPortFrom(netip.MustParseAddr("127.0.0.1"), port), apiKey)
}

func newClient(endpoint netip.AddrPort, apiKey string) Client {
	return &client{endpoint: endpoint, apiKey: strings.TrimSpace(apiKey)}
}

func (c *client) Health(ctx context.Context) error {
	body, err := c.get(ctx, "/health", "text/plain", 64)
	if err != nil {
		return err
	}
	if string(body) != "OK" {
		return ErrInvalidResponse
	}
	return nil
}

func (c *client) Status(ctx context.Context) (types.WeChatStatus, error) {
	body, err := c.get(ctx, "/v1/wechat/status", "application/json", 16<<10)
	if err != nil {
		return types.WeChatStatus{}, err
	}
	// Distinguish an explicit false observation from an incomplete response.
	var s struct {
		DisplayReady   *bool               `json:"display_ready"`
		ProcessRunning *bool               `json:"process_running"`
		WindowReady    *bool               `json:"window_ready"`
		LoginState     string              `json:"login_state"`
		Window         *types.WeChatWindow `json:"window"`
	}
	if json.Unmarshal(body, &s) != nil || s.DisplayReady == nil || s.ProcessRunning == nil || s.WindowReady == nil {
		return types.WeChatStatus{}, ErrInvalidResponse
	}
	if *s.WindowReady != (s.Window != nil) ||
		(s.Window != nil && (!*s.DisplayReady || !*s.ProcessRunning || s.Window.Width == 0 || s.Window.Height == 0)) {
		return types.WeChatStatus{}, ErrInvalidResponse
	}
	switch s.LoginState {
	case "UNKNOWN", "LOGGED_OUT", "QR_READY", "WAITING_PHONE_CONFIRMATION", "LOGGED_IN", "EXPIRED", "ACTION_REQUIRED":
		return types.WeChatStatus{
			DisplayReady: *s.DisplayReady, ProcessRunning: *s.ProcessRunning, WindowReady: *s.WindowReady,
			LoginState: s.LoginState, Window: s.Window,
		}, nil
	default:
		return types.WeChatStatus{}, ErrInvalidResponse
	}
}

func (c *client) Frame(ctx context.Context) (*types.PreviewFrame, error) {
	data, err := c.get(ctx, "/v1/wechat/frame", "image/png", 17<<20)
	if err != nil {
		return nil, err
	}
	// Bound decoded memory using the same pixel limits as the X11 capture.
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > 4096 || cfg.Height > 4096 || cfg.Width*cfg.Height > 4<<20 {
		return nil, ErrInvalidResponse
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrInvalidResponse
	}
	return &types.PreviewFrame{PNG: data, LoginQR: hasLoginQR(img)}, nil
}

// Only report a visual hint. Never navigate to, log or return the QR payload.
func hasLoginQR(img image.Image) bool {
	// Skip large chat windows. A missed code still remains visible in the PNG.
	if img.Bounds().Dx() > 640 || img.Bounds().Dy() > 800 {
		return false
	}
	bitmap, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return false
	}
	result, err := qrcode.NewQRCodeReader().Decode(bitmap, nil)
	if err != nil {
		return false
	}
	for _, prefix := range []string{"http://weixin.qq.com/x/", "https://weixin.qq.com/x/"} {
		if code, ok := strings.CutPrefix(result.GetText(), prefix); ok && code != "" {
			return true
		}
	}
	return false
}

func (c *client) get(ctx context.Context, path, media string, limit int64) ([]byte, error) {
	if !c.endpoint.IsValid() || c.endpoint.Port() == 0 {
		return nil, ErrUnavailable
	}
	url := "http://" + c.endpoint.String() + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, ErrUnavailable
	}
	req.Header.Set("Accept", media)
	if path != "/health" {
		if c.apiKey == "" {
			return nil, ErrUnauthorized
		}
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	resp, err := localHTTP.Do(req)
	if err != nil {
		return nil, requestError(err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, ErrUnauthorized
	case http.StatusTooManyRequests:
		return nil, ErrBusy
	case http.StatusServiceUnavailable:
		if path == "/v1/wechat/frame" {
			return nil, ErrFrameUnavailable
		}
		return nil, ErrUnavailable
	default:
		return nil, ErrInvalidResponse
	}
	contentType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || contentType != media || resp.ContentLength > limit {
		return nil, ErrInvalidResponse
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, requestError(err)
	}
	if int64(len(body)) > limit {
		return nil, ErrInvalidResponse
	}
	return body, nil
}

func requestError(err error) error {
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		return context.DeadlineExceeded
	default:
		return ErrUnavailable
	}
}
