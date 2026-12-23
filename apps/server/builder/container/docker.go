package container

import "context"

type Docker struct{}

const dockerCLI cli = "docker"

func (Docker) Inspect(ctx context.Context, spec Spec) (State, error) {
	return dockerCLI.inspect(ctx, spec)
}

func (Docker) Start(ctx context.Context, spec Spec) error {
	return dockerCLI.start(ctx, spec, "--pids-limit", "128")
}

func (Docker) Stop(ctx context.Context, spec Spec) error {
	return dockerCLI.stop(ctx, spec)
}
