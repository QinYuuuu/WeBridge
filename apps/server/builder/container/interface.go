// Package container manages isolated environments. Implementations own their
// resource names, storage layout and readiness probes.
package container

import (
	"context"
	"errors"
)

type Spec struct {
	InstanceID string
}

type State struct {
	Exists   bool
	Running  bool
	Starting bool
	Ready    bool
	BootID   string
	// WorkerPort is zero when there is no unique IPv4 loopback binding.
	WorkerPort uint16
}

var (
	ErrMismatch         = errors.New("container identity mismatch")
	ErrImageUnavailable = errors.New("runtime image unavailable")
)

type Runtime interface {
	Inspect(context.Context, Spec) (State, error)
	Start(context.Context, Spec) error
	// Stop removes the container and its local WeChat data.
	Stop(context.Context, Spec) error
}
