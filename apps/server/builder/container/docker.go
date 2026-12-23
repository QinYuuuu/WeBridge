package container

import (
	"context"
	"errors"
)

type docker struct{}

// NewDocker returns a placeholder until the Docker backend is implemented.
func NewDocker() Runtime {
	return &docker{}
}

func (*docker) Inspect(context.Context, Spec) (State, error) {
	return State{}, errors.ErrUnsupported
}

func (*docker) Start(context.Context, Spec) error {
	return errors.ErrUnsupported
}

func (*docker) Stop(context.Context, Spec) error {
	return errors.ErrUnsupported
}

func (*docker) Remove(context.Context, Spec) error {
	return errors.ErrUnsupported
}
