package component

import (
	"context"
	"errors"
	"strings"
	"time"

	"webridge/apps/server/builder/container"
	"webridge/apps/server/builder/worker"
	"webridge/apps/server/common/types"
)

func workerReady(i types.Instance) bool {
	return i.State == "RUNNING" && i.Desired == "RUNNING" && i.Pending == "" && i.Boot != ""
}

// Credentials belong to the saved instance environment, not the current
// server defaults. Restarting the server must not change existing credentials.
func (c *instanceComponentImpl) workerEnabled(i types.Instance) bool {
	return c.workerClients != nil && strings.TrimSpace(i.Environment["WEBRIDGE_API_KEY"]) != ""
}

// Never use a port from a previous start or from a caller-supplied address.
func (c *instanceComponentImpl) workerClient(ctx context.Context, i types.Instance) (worker.Client, uint16, error) {
	port, err := c.workerPort(ctx, i)
	if err != nil {
		return nil, 0, err
	}
	return c.workerClients.ForPort(port, i.Environment["WEBRIDGE_API_KEY"]), port, nil
}

func (c *instanceComponentImpl) workerPort(ctx context.Context, i types.Instance) (uint16, error) {
	state, err := c.runtime.Inspect(ctx, container.Spec{InstanceID: i.ID})
	if err != nil || !state.Exists || !state.Running || !state.Ready || state.BootID != i.Boot || state.WorkerPort == 0 {
		return 0, worker.ErrUnavailable
	}
	return state.WorkerPort, nil
}

// Status is a live observation only. A failed read must not change the
// persisted lifecycle state or the outcome of a start/stop operation.
func (c *instanceComponentImpl) withWorkerStatus(ctx context.Context, item types.Instance) (types.Instance, error) {
	bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	client, _, err := c.workerClient(bounded, item)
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
	if err == nil {
		current.WeChat = &status
		current.Login = status.LoginState
	} else {
		current.WorkerError = workerFailure(bounded, err).Error()
	}
	return current, nil
}

func workerFailure(bounded context.Context, err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.Is(bounded.Err(), context.DeadlineExceeded):
		return types.ErrWorkerTimeout
	case err == worker.ErrUnauthorized, err == worker.ErrInvalidResponse, err == worker.ErrBusy, err == worker.ErrFrameUnavailable:
		return err
	default:
		return worker.ErrUnavailable
	}
}
