package component

import (
	"context"
	"errors"
	"io"
	"log"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"webridge/apps/server/builder/container"
	"webridge/apps/server/builder/store/database"
	"webridge/apps/server/builder/worker"
	"webridge/apps/server/common/config"
	"webridge/apps/server/common/types"
)

type InstanceComponent interface {
	Create(ctx context.Context, key, name string) (types.Instance, error)
	Get(ctx context.Context, id string) (types.Instance, error)
	List(ctx context.Context) ([]types.Instance, error)
	Operation(ctx context.Context, id string) (types.Operation, error)
	Submit(ctx context.Context, id, kind, key string) (types.Operation, error)
	OpenPreview(ctx context.Context, id, token, key string) (types.Preview, error)
	PreviewFrame(ctx context.Context, id, preview, token string) (*types.PreviewFrame, error)
	ClosePreview(id, preview, token string) error
	OpenControl(ctx context.Context, id, preview, token string) (io.ReadWriteCloser, error)
	Run(ctx context.Context)
	Close() error
}

type instanceComponentImpl struct {
	db            *database.DB
	instances     database.InstanceStore
	operations    database.OperationStore
	runtime       container.Runtime
	clientForPort func(uint16) worker.Client
	wake          chan struct{}
	previews      previewStore
}

func NewInstanceComponent(cfg *config.Config) (InstanceComponent, error) {
	key := strings.TrimSpace(cfg.WorkerAPIKey)
	rt, err := newRuntime(cfg.Runtime, key)
	if err != nil {
		return nil, err
	}
	path := cfg.DBPath
	if path == "" {
		path = ".webridge/instances-" + cfg.Runtime + ".db"
	}
	c, err := newInstanceComponent(path, rt)
	if err != nil {
		return nil, err
	}
	if key != "" {
		c.clientForPort = func(port uint16) worker.Client { return worker.NewClient(port, key) }
	}
	return c, nil
}

// NewTestInstanceComponent runs integration tests with an isolated in-memory database.
func NewTestInstanceComponent(rt container.Runtime) (InstanceComponent, error) {
	c, err := newInstanceComponent(":memory:", rt)
	if err != nil {
		return nil, err
	}
	return c, nil
}

func newInstanceComponent(path string, rt container.Runtime) (*instanceComponentImpl, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	db, err := database.NewDB(ctx, database.DBConfig{Dialect: database.DialectSQLite, DSN: path})
	if err != nil {
		return nil, err
	}
	return &instanceComponentImpl{
		db:         db,
		instances:  database.NewInstanceStoreWithDB(db),
		operations: database.NewOperationStoreWithDB(db),
		runtime:    rt,
		wake:       make(chan struct{}, 1),
	}, nil
}

func (c *instanceComponentImpl) Close() error {
	c.previews.closeAll()
	return c.db.Close()
}

func instanceDTO(i database.Instance) types.Instance {
	return types.Instance{
		ID: i.PublicID, Name: i.Name, Desired: i.Desired, State: i.State,
		Boot: i.Boot, Generation: i.Generation, LastError: i.LastError, Pending: i.Pending,
		Created: i.CreatedAt, Updated: i.UpdatedAt, Login: "UNKNOWN", Capabilities: []string{},
	}
}

func operationDTO(op *database.Operation) types.Operation {
	return types.Operation{
		ID: op.PublicID, Instance: op.Instance.PublicID, Kind: op.Kind, Status: op.Status,
		Effect: op.Effect, Error: op.Error, Created: op.CreatedAt, Updated: op.UpdatedAt,
	}
}

func (c *instanceComponentImpl) Create(ctx context.Context, key, name string) (types.Instance, error) {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > 64 || strings.ContainsRune(name, '\x00') {
		return types.Instance{}, types.ErrInvalid
	}
	i, err := c.instances.Create(ctx, &database.Instance{
		PublicID: "inst_" + uuid.NewString(), CreateKey: key, Name: name,
	})
	if err != nil {
		return types.Instance{}, err
	}
	return instanceDTO(*i), nil
}

func (c *instanceComponentImpl) Get(ctx context.Context, id string) (types.Instance, error) {
	i, err := c.instances.FindByPublicID(ctx, id)
	if err != nil {
		return types.Instance{}, err
	}
	item := instanceDTO(*i)
	if c.clientForPort == nil || !workerReady(item) {
		return item, nil
	}
	return c.withWorkerStatus(ctx, item)
}

func (c *instanceComponentImpl) List(ctx context.Context) ([]types.Instance, error) {
	instances, err := c.instances.List(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]types.Instance, len(instances))
	for j, i := range instances {
		items[j] = instanceDTO(i)
	}
	return items, nil
}

func (c *instanceComponentImpl) Operation(ctx context.Context, id string) (types.Operation, error) {
	op, err := c.operations.FindByPublicID(ctx, id)
	if err != nil {
		return types.Operation{}, err
	}
	return operationDTO(op), nil
}

func (c *instanceComponentImpl) Submit(ctx context.Context, id, kind, key string) (types.Operation, error) {
	var desired, state string
	switch kind {
	case "start":
		desired, state = "RUNNING", "STARTING"
	case "stop":
		desired, state = "STOPPED", "STOPPING"
	case "delete":
		desired, state = "STOPPED", "DELETING"
	default:
		return types.Operation{}, types.ErrInvalid
	}
	op, err := c.operations.Enqueue(ctx, id, &database.Operation{
		PublicID: "op_" + uuid.NewString(), Kind: kind, RequestKey: key,
	}, desired, state)
	if err != nil {
		return types.Operation{}, err
	}
	if op.Status == "QUEUED" {
		if kind == "stop" || kind == "delete" {
			c.previews.purge(id)
		}
		select {
		case c.wake <- struct{}{}:
		default:
		}
	}
	return operationDTO(op), nil
}

func (c *instanceComponentImpl) reconcile(ctx context.Context, i *database.Instance, recovering bool) error {
	if i.Pending != "" {
		if err := c.operations.MarkRunning(ctx, i.Pending); err != nil {
			return err
		}
	}
	bounded, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	result := c.syncContainer(bounded, instanceDTO(*i), i.Pending != "" || recovering && i.State != "ERROR" && i.State != "UNKNOWN")
	if ctx.Err() != nil {
		return nil
	} // Leave unfinished work for startup reconciliation.
	if i.Pending == "" && i.State == result.State && i.Boot == result.Boot && i.LastError == result.Fault {
		return nil
	}
	if i.Boot != result.Boot || result.State != "RUNNING" {
		c.previews.purge(i.PublicID)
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
	return c.instances.Finish(ctx, i, status, effect)
}

// One in-flight reconciliation per instance, with independent instances in parallel.
// Notifications are hints. SQLite is the durable queue, including after a crash.
func (c *instanceComponentImpl) Run(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	active := map[int64]bool{}
	pending := map[int64]bool{} // value indicates startup recovery
	done := make(chan int64, 8)
	collect := func(startup, inspect bool) {
		items, err := c.instances.List(ctx)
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
				defer func() { done <- id }()
				i, err := c.instances.FindByID(ctx, id)
				if errors.Is(err, types.ErrNotFound) {
					// A previous pass already deleted this instance.
					return
				}
				if err == nil {
					err = c.reconcile(ctx, i, recovering)
				}
				if err != nil {
					log.Printf("reconcile %d: %v", id, err)
				}
			}()
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			c.previews.purge("")
			collect(false, true)
		case <-c.wake:
			collect(false, false)
		case id := <-done:
			delete(active, id)
		}
	}
}
