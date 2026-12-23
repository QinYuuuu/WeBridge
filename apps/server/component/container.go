package component

import (
	"context"
	"errors"
	"fmt"
	"time"

	"webridge/apps/server/builder/container"
	"webridge/apps/server/common/types"
)

func newRuntime(mode, workerAPIKey string) (container.Runtime, error) {
	switch mode {
	case "wslc":
		return container.NewWSLC(workerAPIKey), nil
	case "docker":
		return container.NewDocker(), nil
	default:
		return nil, fmt.Errorf("invalid runtime %q", mode)
	}
}

// Periodic inspection is read-only. A pending operation or startup recovery
// may change the environment after checking its current state.
func (c *instanceComponentImpl) syncContainer(ctx context.Context, i types.Instance, apply bool) types.Observation {
	spec := container.Spec{InstanceID: i.ID}
	if apply && i.Pending != "" && i.State == "DELETING" {
		if err := c.runtime.Remove(ctx, spec); err != nil {
			return runtimeFailure(i, err)
		}
		return types.Observation{State: "DELETED"}
	}
	state, err := c.runtime.Inspect(ctx, spec)
	if err != nil {
		return runtimeFailure(i, err)
	}
	if i.Desired == "STOPPED" {
		if state.Running {
			if !apply {
				return types.Observation{State: "ERROR", Fault: "WORKER_STILL_PRESENT"}
			}
			if err := c.runtime.Stop(ctx, spec); err != nil {
				return runtimeFailure(i, err)
			}
		}
		return types.Observation{State: "STOPPED"}
	}
	if !state.Running && apply {
		if err = c.runtime.Start(ctx, spec); err != nil {
			return runtimeFailure(i, err)
		}
		state, err = c.runtime.Inspect(ctx, spec)
	}
	for err == nil && state.Running && state.Starting && apply {
		select {
		case <-ctx.Done():
			return types.Observation{State: "UNKNOWN", Boot: state.BootID, Fault: "START_TIMEOUT"}
		case <-time.After(500 * time.Millisecond):
			state, err = c.runtime.Inspect(ctx, spec)
		}
	}
	switch {
	case err != nil:
		return runtimeFailure(i, err)
	case !state.Running:
		return types.Observation{State: "ERROR", Fault: "WORKER_MISSING"}
	case state.Ready:
		return types.Observation{State: "RUNNING", Boot: state.BootID}
	case state.Starting:
		return types.Observation{State: "STARTING", Boot: state.BootID}
	default:
		return types.Observation{State: "ERROR", Boot: state.BootID, Fault: "DISPLAY_UNAVAILABLE"}
	}
}

func runtimeFailure(i types.Instance, err error) types.Observation {
	switch {
	case errors.Is(err, container.ErrMismatch):
		return types.Observation{State: "ERROR", Fault: "CONTAINER_MISMATCH"}
	case errors.Is(err, container.ErrImageUnavailable):
		return types.Observation{State: "ERROR", Fault: "IMAGE_UNAVAILABLE"}
	default:
		return types.Observation{State: "UNKNOWN", Boot: i.Boot, Fault: "RUNTIME_UNAVAILABLE"}
	}
}
