package types

import (
	"errors"
	"time"
)

type Preview struct {
	ID         string    `json:"preview_id"`
	Generation int       `json:"session_generation"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// PreviewGrant binds a preview to the requesting page and a specific instance boot.
type PreviewGrant struct {
	Preview
	InstanceID string
	Token      string `json:"-"`
	Boot       string `json:"-"`
}

func (p PreviewGrant) Matches(i Instance) bool {
	return p.InstanceID == i.ID && p.Boot == i.Boot && p.Generation == i.Generation
}

type PreviewFrame struct {
	PNG     []byte
	LoginQR bool
}

type Instance struct {
	Environment   map[string]string `json:"-"`
	WMPFDebugMain bool              `json:"wmpf_debug_main"`
	ID            string            `json:"instance_id"`
	Name          string            `json:"name"`
	Desired       string            `json:"desired_state"`
	State         string            `json:"state"`
	Boot          string            `json:"worker_boot_id,omitempty"`
	Generation    int               `json:"session_generation"`
	LastError     string            `json:"last_error,omitempty"`
	Pending       string            `json:"pending_operation_id,omitempty"`
	Created       string            `json:"created_at"`
	Updated       string            `json:"updated_at"`
	Login         string            `json:"login_state"`
	Capabilities  []string          `json:"capabilities"`
	WeChat        *WeChatStatus     `json:"wechat,omitempty"`
	WorkerError   string            `json:"worker_error,omitempty"`
	WMPF          *WMPFInfo         `json:"wmpf,omitempty"`
}

// WMPFInfo is only populated for a running container with a published MCP port in the
// single-instance response. MCPURL includes the instance's authentication token.
type WMPFInfo struct {
	Available bool   `json:"available"`
	MCPURL    string `json:"mcp_url,omitempty"`
}

type WeChatStatus struct {
	DisplayReady   bool          `json:"display_ready"`
	ProcessRunning bool          `json:"process_running"`
	WindowReady    bool          `json:"window_ready"`
	LoginState     string        `json:"login_state"`
	Window         *WeChatWindow `json:"window,omitempty"`
}

type WeChatWindow struct {
	Width  uint16 `json:"width"`
	Height uint16 `json:"height"`
}

type Operation struct {
	ID       string `json:"operation_id"`
	Instance string `json:"instance_id"`
	Kind     string `json:"kind"`
	Status   string `json:"status"`
	Effect   string `json:"effect"`
	Error    string `json:"error,omitempty"`
	Created  string `json:"created_at"`
	Updated  string `json:"updated_at"`
}

var (
	ErrNotFound              = errors.New("RESOURCE_NOT_FOUND")
	ErrInvalid               = errors.New("BAD_INPUT")
	ErrConflict              = errors.New("IDEMPOTENCY_CONFLICT")
	ErrBusy                  = errors.New("INSTANCE_BUSY")
	ErrPreviewDisabled       = errors.New("PREVIEW_DISABLED")
	ErrNotRunning            = errors.New("INSTANCE_NOT_RUNNING")
	ErrWorkerTimeout         = errors.New("WORKER_TIMEOUT")
	ErrWorkerUnavailable     = errors.New("WORKER_UNAVAILABLE")
	ErrWorkerUnauthorized    = errors.New("WORKER_UNAUTHORIZED")
	ErrCaptureBusy           = errors.New("CAPTURE_BUSY")
	ErrFrameUnavailable      = errors.New("FRAME_UNAVAILABLE")
	ErrWorkerInvalidResponse = errors.New("WORKER_INVALID_RESPONSE")
)

type Observation struct {
	State, Boot, Fault string
}
