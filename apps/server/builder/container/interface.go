// Package container manages isolated environments. Implementations own their
// resource names, storage layout and readiness probes.
package container

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/netip"

	"webridge/apps/server/common/config"
)

type Spec struct {
	InstanceID  string
	Environment map[string]string
}

// Only the boot script needs NET_ADMIN, before dropping to the Worker UID.
// An older image would silently ignore the proxy and allow direct TCP.
func (s Spec) proxyArgs(labels map[string]string) ([]string, error) {
	if s.Environment["WEBRIDGE_PROXY_CA_DER"] != "" {
		if s.Environment["WEBRIDGE_PROXY_URL"] == "" {
			return nil, errors.New("proxy CA requires a proxy URL")
		}
		if labels["webridge.worker.proxy-ca"] != "1" {
			return nil, ErrImageUnavailable
		}
	}
	if s.Environment["WEBRIDGE_PROXY_URL"] == "" {
		return nil, nil
	}
	if labels["webridge.worker.proxy"] != "1" {
		return nil, ErrImageUnavailable
	}
	return []string{"--cap-add", "NET_ADMIN"}, nil
}

type State struct {
	Exists   bool
	Running  bool
	Starting bool
	Ready    bool
	BootID   string
	// InternalIP is set only for a running Worker on the inspected Docker network.
	// Otherwise both ports refer to published loopback bindings.
	InternalIP netip.Addr
	WorkerPort uint16
	WMPFPort   uint16
}

var (
	ErrMismatch             = errors.New("container identity mismatch")
	ErrImageUnavailable     = errors.New("runtime image unavailable")
	ErrWMPFImageUnavailable = errors.New("runtime image lacks the WMPF debugger")
)

type Runtime interface {
	// BuildImage builds the Worker image in this runtime's local image store.
	BuildImage(ctx context.Context, output io.Writer, refreshBase bool) error
	Inspect(context.Context, Spec) (State, error)
	// Start resumes an existing container or creates one if missing.
	Start(context.Context, Spec) error
	// Stop preserves the container and its local WeChat data.
	Stop(context.Context, Spec) error
	// Remove stops and removes the container, including its local data.
	Remove(context.Context, Spec) error
}

// NewRuntime creates the container runtime selected by the server configuration.
func NewRuntime(cfg *config.Config) (Runtime, error) {
	if err := cfg.Network.Validate(cfg.Runtime); err != nil {
		return nil, err
	}
	switch cfg.Runtime {
	case "wslc":
		return NewWSLC(cfg), nil
	case "docker":
		return NewDocker(cfg), nil
	default:
		return nil, fmt.Errorf("invalid runtime %q", cfg.Runtime)
	}
}
