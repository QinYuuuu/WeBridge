// Package container manages isolated environments. Implementations own their
// resource names, storage layout and readiness probes.
package container

import (
	"context"
	"errors"
)

const workerImage = "webridge/xvfb-test:local"

type Spec struct {
	InstanceID string
	Profile    string
}

type State struct {
	Exists   bool
	Running  bool
	Starting bool
	Ready    bool
	BootID   string
}

var (
	ErrMismatch         = errors.New("container identity mismatch")
	ErrProfileInUse     = errors.New("profile already in use")
	ErrImageUnavailable = errors.New("runtime image unavailable")
)

type Runtime interface {
	Inspect(context.Context, Spec) (State, error)
	Start(context.Context, Spec) error
	// Stop releases the environment but retains the profile.
	Stop(context.Context, Spec) error
}
