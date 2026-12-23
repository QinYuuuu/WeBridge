package component

import (
	"context"
	"errors"
	"time"

	"webridge/apps/server/builder/container"
	"webridge/apps/server/builder/worker"
	"webridge/apps/server/common/types"
)

func workerReady(i types.Instance) bool {
	return i.State == "RUNNING" && i.Desired == "RUNNING" && i.Pending == "" && i.Boot != ""
}

// Never use a port from a previous start or from a caller-supplied address.
func (c *instanceComponentImpl) workerClient(ctx context.Context, i types.Instance) (worker.Client, error) {
	state, err := c.runtime.Inspect(ctx, container.Spec{InstanceID: i.ID})
	if err != nil || !state.Exists || !state.Running || !state.Ready || state.BootID != i.Boot || state.WorkerPort == 0 {
		return nil, worker.ErrUnavailable
	}
	return c.clientForPort(state.WorkerPort), nil
}

// Status is a live observation only. A failed read must not change the
// persisted lifecycle state or the outcome of a start/stop operation.
func (c *instanceComponentImpl) withWorkerStatus(ctx context.Context, item types.Instance) (types.Instance, error) {
	bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	client, err := c.workerClient(bounded, item)
	var status types.WeChatStatus
	if err == nil {
		status, err = client.Status(bounded)
	}
	// A stop or restart may have been accepted while the request was in flight.
	row, dbErr := c.instances.FindByPublicID(ctx, item.ID)
	if dbErr != nil {
		return types.Instance{}, dbErr
	}
	current := instanceDTO(*row)
	if current.Boot != item.Boot || current.Generation != item.Generation || !workerReady(current) {
		return current, nil
	}
	switch {
	case err == nil:
		current.WeChat = &status
		current.Login = status.LoginState
	case errors.Is(err, context.DeadlineExceeded), errors.Is(bounded.Err(), context.DeadlineExceeded):
		current.WorkerError = "WORKER_TIMEOUT"
	case err == worker.ErrUnauthorized, err == worker.ErrInvalidResponse, err == worker.ErrBusy:
		current.WorkerError = err.Error()
	default:
		current.WorkerError = worker.ErrUnavailable.Error()
	}
	return current, nil
}
