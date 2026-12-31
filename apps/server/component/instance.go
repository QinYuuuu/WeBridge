package component

import (
	"context"
	"errors"
	"io"
	"log"
	"maps"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"webridge/apps/server/builder/container"
	"webridge/apps/server/builder/store/database"
	"webridge/apps/server/builder/store/preview"
	"webridge/apps/server/builder/worker"
	"webridge/apps/server/common/config"
	"webridge/apps/server/common/types"
)

type Instance interface {
	Create(ctx context.Context, key, name string, debugMain bool) (types.Instance, error)
	Get(ctx context.Context, id string) (types.Instance, error)
	List(ctx context.Context) ([]types.Instance, error)
	Operation(ctx context.Context, id string) (types.Operation, error)
	Submit(ctx context.Context, id, kind, key string) (types.Operation, error)
	OpenPreview(ctx context.Context, id, token, key string) (types.Preview, error)
	PreviewFrame(ctx context.Context, id, preview, token string) (*types.PreviewFrame, error)
	ClosePreview(id, preview, token string) error
	OpenControl(ctx context.Context, id, preview, token string) (io.ReadWriteCloser, error)
	Run(ctx context.Context)
	// Close shuts down all preview and control sessions in this process.
	Close() error
}

type instanceComponentImpl struct {
	instances     database.InstanceStore
	operations    database.OperationStore
	runtime       container.Runtime
	workerClients worker.ClientFactory
	wake          chan struct{}
	previews      preview.Store
	environment   map[string]string
}

// NewWorkerComponents shares one runtime between instance management and image builds.
// Call database.InitDB before constructing the components.
func NewWorkerComponents(cfg *config.Config) (Instance, ImageBuild, error) {
	rt, err := container.NewRuntime(cfg)
	if err != nil {
		return nil, nil, err
	}
	proxyCA, err := cfg.Network.ReadProxyCA()
	if err != nil {
		return nil, nil, err
	}
	c := newInstanceComponent(rt, cfg.WorkerAPIKey)
	c.environment = map[string]string{
		"WEBRIDGE_API_KEY": cfg.WorkerAPIKey,
		"MCP_TOKEN":        cfg.MCPToken,
		"MCP_HOST":         "0.0.0.0",
		"MCP_PORT":         "43827",
		"NODE_ENV":         "production",
	}
	if cfg.Network.Proxy != "" {
		c.environment["WEBRIDGE_PROXY_URL"] = cfg.Network.Proxy
	}
	if proxyCA != "" {
		c.environment["WEBRIDGE_PROXY_CA_DER"] = proxyCA
	}
	return c, newImageBuild(rt), nil
}

// NewInstanceComponentWithRuntime uses the caller's runtime and the shared database.
func NewInstanceComponentWithRuntime(rt container.Runtime, key string) Instance {
	return newInstanceComponent(rt, key)
}

func newInstanceComponent(rt container.Runtime, key string) *instanceComponentImpl {
	return &instanceComponentImpl{
		instances:     database.NewInstanceStore(),
		operations:    database.NewOperationStore(),
		runtime:       rt,
		workerClients: worker.NewClientFactory(),
		previews:      preview.GetStore(),
		wake:          make(chan struct{}, 1),
		environment:   map[string]string{"WEBRIDGE_API_KEY": strings.TrimSpace(key)},
	}
}

func (c *instanceComponentImpl) Close() error {
	c.previews.CloseAll()
	return nil
}

func instanceDTO(i database.Instance) types.Instance {
	return types.Instance{
		Environment:   maps.Clone(i.Environment),
		WMPFDebugMain: i.Environment["WMPF_DEBUG_MAIN"] == "true",
		ID:            i.PublicID, Name: i.Name, Desired: i.Desired, State: i.State,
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

func (c *instanceComponentImpl) Create(ctx context.Context, key, name string, debugMain bool) (types.Instance, error) {
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > 64 || strings.ContainsRune(name, '\x00') {
		return types.Instance{}, types.ErrInvalid
	}
	environment := maps.Clone(c.environment)
	if environment == nil {
		environment = make(map[string]string)
	}
	environment["WMPF_DEBUG_MAIN"] = strconv.FormatBool(debugMain)
	i, err := c.instances.Create(ctx, &database.Instance{
		PublicID: "inst_" + uuid.NewString(), CreateKey: key, Name: name,
		Environment: environment,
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
	if !c.workerEnabled(item) || !workerReady(item) {
		return item, nil
	}
	item, err = c.withWorkerStatus(ctx, item)
	if err != nil {
		return types.Instance{}, err
	}
	return c.withWMPF(ctx, item), nil
}

// Resolve the MCP endpoint for the current boot only.
func (c *instanceComponentImpl) withWMPF(ctx context.Context, item types.Instance) types.Instance {
	token := item.Environment["MCP_TOKEN"]
	if token == "" || !workerReady(item) {
		return item
	}
	bounded, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	state, err := c.runtime.Inspect(bounded, container.Spec{InstanceID: item.ID})
	if err != nil || !state.Exists || !state.Running || state.WMPFPort == 0 || state.BootID != item.Boot {
		return item
	}
	if state.InternalIP.IsValid() {
		item.WMPF = &types.WMPFInfo{Available: true, InternalEndpoint: netip.AddrPortFrom(state.InternalIP, state.WMPFPort)}
		return item
	}
	item.WMPF = &types.WMPFInfo{
		Available: true,
		MCPURL:    "http://127.0.0.1:" + strconv.Itoa(int(state.WMPFPort)) + "/mcp?token=" + url.QueryEscape(token),
	}
	return item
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
			c.previews.Purge(id)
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
		c.previews.Purge(i.PublicID)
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
			c.previews.Purge("")
			collect(false, true)
		case <-c.wake:
			collect(false, false)
		case id := <-done:
			delete(active, id)
		}
	}
}
