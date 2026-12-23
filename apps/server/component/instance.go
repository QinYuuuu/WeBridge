package component

import (
	"context"
	"log"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"webridge/apps/server/builder/container"
	"webridge/apps/server/common/types"
)

type InstanceStore interface {
	List(context.Context) ([]types.Instance, error)
	Get(context.Context, string) (types.Instance, error)
	Create(ctx context.Context, key, name string) (types.Instance, error)
	Enqueue(ctx context.Context, id, kind, key, desired, state string) (types.Operation, error)
	Operation(context.Context, string) (types.Operation, error)
	MarkRunning(context.Context, string) error
	Finish(ctx context.Context, i types.Instance, status, effect string) error
}

type InstanceComponent struct {
	store   InstanceStore
	runtime container.Runtime
	wake    chan struct{}
}

func NewInstanceComponent(store InstanceStore, runtime container.Runtime) *InstanceComponent {
	return &InstanceComponent{store: store, runtime: runtime, wake: make(chan struct{}, 1)}
}

func (c *InstanceComponent) Create(ctx context.Context, key, name string) (types.Instance, error) {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > 64 {
		return types.Instance{}, types.ErrInvalid
	}
	return c.store.Create(ctx, key, name)
}

func (c *InstanceComponent) Get(ctx context.Context, id string) (types.Instance, error) {
	return c.store.Get(ctx, id)
}
func (c *InstanceComponent) List(ctx context.Context) ([]types.Instance, error) {
	return c.store.List(ctx)
}
func (c *InstanceComponent) Operation(ctx context.Context, id string) (types.Operation, error) {
	return c.store.Operation(ctx, id)
}

func (c *InstanceComponent) Submit(ctx context.Context, id, kind, key string) (types.Operation, error) {
	var desired, state string
	switch kind {
	case "start":
		desired, state = "RUNNING", "STARTING"
	case "stop":
		desired, state = "STOPPED", "STOPPING"
	default:
		return types.Operation{}, types.ErrInvalid
	}
	op, err := c.store.Enqueue(ctx, id, kind, key, desired, state)
	if err == nil && op.Status == "QUEUED" {
		select {
		case c.wake <- struct{}{}:
		default:
		}
	}
	return op, err
}

func (c *InstanceComponent) reconcile(ctx context.Context, i types.Instance, recovering bool) error {
	if i.Pending != "" {
		if err := c.store.MarkRunning(ctx, i.Pending); err != nil {
			return err
		}
	}
	bounded, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	result := c.syncContainer(bounded, i, i.Pending != "" || recovering && i.State != "ERROR" && i.State != "UNKNOWN")
	if ctx.Err() != nil {
		return nil
	} // Leave unfinished work for startup reconciliation.
	if i.Pending == "" && i.State == result.State && i.Boot == result.Boot && i.LastError == result.Fault {
		return nil
	}
	if result.Boot != "" && result.Boot != i.Boot {
		i.Generation++
	}
	i.State, i.Boot, i.LastError = result.State, result.Boot, result.Fault
	status, effect := "SUCCEEDED", "confirmed"
	if result.State == "UNKNOWN" {
		status, effect = "UNKNOWN_EFFECT", "unknown"
	} else if result.Fault != "" {
		status, effect = "FAILED", "none"
	}
	return c.store.Finish(ctx, i, status, effect)
}

// One in-flight reconciliation per instance, with independent instances in parallel.
// Notifications are hints. SQLite is the durable queue, including after a crash.
func (c *InstanceComponent) Run(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	active := map[string]bool{}
	pending := map[string]bool{} // value indicates startup recovery
	done := make(chan string, 8)
	collect := func(startup, inspect bool) {
		items, err := c.List(ctx)
		if err != nil {
			log.Printf("list instances: %v", err)
			return
		}
		for _, i := range items {
			if startup || i.Pending != "" || (inspect && i.State != "STOPPED") {
				pending[i.ID] = startup || pending[i.ID]
			}
		}
	}
	collect(true, true)
	for ctx.Err() == nil {
		for id, recovering := range pending {
			if len(active) >= cap(done) {
				break
			}
			if active[id] {
				continue
			}
			delete(pending, id)
			active[id] = true
			wg.Add(1)
			go func() {
				defer wg.Done()
				i, err := c.Get(ctx, id)
				if err == nil {
					err = c.reconcile(ctx, i, recovering)
				}
				if err != nil {
					log.Printf("reconcile %s: %v", id, err)
				}
				done <- id
			}()
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			collect(false, true)
		case <-c.wake:
			collect(false, false)
		case id := <-done:
			delete(active, id)
		}
	}
}
