package container

import "context"

// WSLC uses the native WSL container CLI and its own image and volume store.
type WSLC struct{}

const wslcCLI cli = "wslc.exe"

func (WSLC) Inspect(ctx context.Context, spec Spec) (State, error) {
	return wslcCLI.inspect(ctx, spec)
}

func (WSLC) Start(ctx context.Context, spec Spec) error {
	return wslcCLI.start(ctx, spec)
}

func (WSLC) Stop(ctx context.Context, spec Spec) error {
	return wslcCLI.stop(ctx, spec)
}
