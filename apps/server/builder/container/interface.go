// Package container manages isolated environments. Implementations own their
// resource names, storage layout and readiness probes.
package container

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"webridge/apps/server/common/config"
)

type Spec struct {
	InstanceID  string
	Environment map[string]string
}

type State struct {
	Exists   bool
	Running  bool
	Starting bool
	Ready    bool
	BootID   string
	// WorkerPort is zero when there is no unique IPv4 loopback binding.
	WorkerPort uint16
	// WMPFPort is the loopback MCP binding for debug-enabled containers.
	WMPFPort uint16
}

var (
	ErrMismatch             = errors.New("container identity mismatch")
	ErrImageUnavailable     = errors.New("runtime image unavailable")
	ErrWMPFImageUnavailable = errors.New("runtime image lacks the WMPF debugger")
)

type Runtime interface {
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
	switch cfg.Runtime {
	case "wslc":
		return NewWSLC(strings.TrimSpace(cfg.WorkerAPIKey), cfg.WMPFEnabled, cfg.WorkerConfig.Path), nil
	case "docker":
		return NewDocker(), nil
	default:
		return nil, fmt.Errorf("invalid runtime %q", cfg.Runtime)
	}
}
