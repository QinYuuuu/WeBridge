package container

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"webridge/apps/server/common/config"
)

type docker struct {
	imageSources []string
	network      string // empty for host mode
}

// InternalIngress binds the unauthenticated console only on Compose's ingress
// network. Never fall back to listening on the Worker network or host wildcard.
func InternalIngress(ctx context.Context, workerNetwork string) (netip.Addr, netip.Addr, error) {
	hostname, err := os.Hostname()
	if err != nil {
		return netip.Addr{}, netip.Addr{}, err
	}
	data, err := runDocker(ctx, "container", "inspect", "--format", "{{json .NetworkSettings.Networks}}", hostname)
	if err != nil {
		return netip.Addr{}, netip.Addr{}, fmt.Errorf("internal mode requires the Compose server and Docker socket: %w", err)
	}
	var networks map[string]dockerNetwork
	if json.Unmarshal([]byte(data), &networks) != nil || len(networks) != 2 || networks[workerNetwork].IPAddress == "" {
		return netip.Addr{}, netip.Addr{}, fmt.Errorf("internal mode requires separate ingress and Worker networks")
	}
	delete(networks, workerNetwork)
	for _, network := range networks {
		ip, _ := netip.ParseAddr(network.IPAddress)
		gateway, _ := netip.ParseAddr(network.Gateway)
		if ip.Is4() && ip.IsGlobalUnicast() && gateway.Is4() && gateway.IsGlobalUnicast() {
			return ip, gateway, nil
		}
	}
	return netip.Addr{}, netip.Addr{}, fmt.Errorf("missing IPv4 ingress address or gateway")
}

type dockerNetwork struct{ IPAddress, Gateway string }

// NewDocker uses the local Docker CLI and its selected daemon. The daemon's
// published loopback ports must be reachable from the control center.
func NewDocker(cfg *config.Config) Runtime {
	return &docker{imageSources: cfg.Build.ImageSources}
}

func (d *docker) BuildImage(ctx context.Context, output io.Writer, refreshBase bool) error {
	return buildWorkerImage(ctx, output, "docker", refreshBase, d.imageSources)
}

func runDocker(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.WaitDelay = 3 * time.Second
	out, err := cmd.Output()
	if err != nil {
		// run arguments contain credentials; never include them in errors.
		return "", fmt.Errorf("docker %s: %w", args[0], err)
	}
	return strings.TrimSpace(string(out)), nil
}

type dockerInfo struct {
	ID, Name string
	Config   struct {
		Labels          map[string]string
		Entrypoint, Cmd []string
	}
	Mounts     []json.RawMessage
	HostConfig struct {
		NetworkMode     string
		PortBindings    map[string]json.RawMessage
		PublishAllPorts bool
	}
	NetworkSettings struct {
		Networks map[string]dockerNetwork
		Ports    map[string][]struct{ HostIP, HostPort string }
	}
	State struct {
		Running   bool
		StartedAt string
		Health    struct{ Status string }
	}
}

func (info dockerInfo) portNumber(label string) uint16 {
	port, err := strconv.ParseUint(info.Config.Labels[label], 10, 16)
	if err != nil {
		return 0
	}
	return uint16(port)
}

func (info dockerInfo) imagePort(label string) string {
	port := info.portNumber(label)
	if port == 0 {
		return ""
	}
	return strconv.Itoa(int(port))
}

func (info dockerInfo) publishedPort(label string) uint16 {
	internal := info.imagePort(label)
	if internal == "" || !info.State.Running {
		return 0
	}
	bindings := info.NetworkSettings.Ports[internal+"/tcp"]
	if len(bindings) != 1 || bindings[0].HostIP != "127.0.0.1" {
		return 0
	}
	port, err := strconv.ParseUint(bindings[0].HostPort, 10, 16)
	if err != nil {
		return 0
	}
	return uint16(port)
}

func (d *docker) Inspect(ctx context.Context, spec Spec) (State, error) {
	id, err := runDocker(ctx, "container", "ls", "--all", "--quiet", "--no-trunc",
		"--filter", "name=^/webridge-"+regexp.QuoteMeta(spec.InstanceID)+"$")
	if err != nil || id == "" {
		return State{}, err
	}
	if len(strings.Fields(id)) != 1 {
		return State{}, ErrMismatch
	}
	data, err := runDocker(ctx, "container", "inspect", id)
	if err != nil {
		return State{}, err
	}
	return d.parseInspect(data, id, spec)
}

func (d *docker) parseInspect(data, id string, spec Spec) (State, error) {
	var entries []dockerInfo
	if err := json.Unmarshal([]byte(data), &entries); err != nil {
		return State{}, err
	}
	if len(entries) != 1 {
		return State{}, ErrMismatch
	}
	ctr := entries[0]
	if ctr.ID != id || ctr.Name != "/webridge-"+spec.InstanceID ||
		ctr.Config.Labels["webridge.instance"] != spec.InstanceID || len(ctr.Mounts) != 0 {
		return State{}, ErrMismatch
	}
	state := State{
		Exists: true, Running: ctr.State.Running,
		BootID:   ctr.ID + "@" + ctr.State.StartedAt,
		Ready:    ctr.State.Running && ctr.State.Health.Status == "healthy",
		Starting: ctr.State.Running && ctr.State.Health.Status == "starting",
	}
	if d.network == "" {
		if ctr.Config.Labels["webridge.network"] != "" {
			return State{}, ErrMismatch
		}
		state.WorkerPort = ctr.publishedPort("webridge.worker.port")
		state.WMPFPort = ctr.publishedPort("webridge.wmpf.port")
		return state, nil
	}
	// Reject old published containers even while stopped. Starting them would
	// re-expose their saved bindings before a running-state check could catch it.
	if ctr.Config.Labels["webridge.network"] != d.network || ctr.HostConfig.NetworkMode != d.network ||
		ctr.HostConfig.PublishAllPorts || len(ctr.HostConfig.PortBindings) != 0 {
		return State{}, ErrMismatch
	}
	network, ok := ctr.NetworkSettings.Networks[d.network]
	if !ok || len(ctr.NetworkSettings.Networks) != 1 {
		return State{}, ErrMismatch
	}
	if !state.Running {
		return state, nil
	}
	for _, bindings := range ctr.NetworkSettings.Ports {
		if len(bindings) != 0 {
			return State{}, ErrMismatch
		}
	}
	ip, err := netip.ParseAddr(network.IPAddress)
	if err != nil || !ip.Is4() || !ip.IsGlobalUnicast() {
		return State{}, ErrMismatch
	}
	state.InternalIP = ip
	state.WorkerPort = ctr.portNumber("webridge.worker.port")
	state.WMPFPort = ctr.portNumber("webridge.wmpf.port")
	if state.WorkerPort == 0 || state.WMPFPort == 0 {
		return State{}, ErrMismatch
	}
	return state, nil
}

func (d *docker) Start(ctx context.Context, spec Spec) error {
	state, err := d.Inspect(ctx, spec)
	if err != nil || state.Running {
		return err
	}
	if state.Exists {
		id, _, _ := strings.Cut(state.BootID, "@")
		if d.network != "" {
			// Compose down/up can replace the bridge while a stopped Worker
			// retains the old network ID. Refresh its attachment by name.
			if _, err := runDocker(ctx, "network", "connect", d.network, id); err != nil {
				return err
			}
		}
		_, err := runDocker(ctx, "start", id)
		return err
	}
	data, err := runDocker(ctx, "image", "inspect", workerImage)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrImageUnavailable, err)
	}
	var images []dockerInfo
	if json.Unmarshal([]byte(data), &images) != nil || len(images) != 1 {
		return ErrImageUnavailable
	}
	args, err := d.runArgs(spec, images[0])
	if err != nil {
		return err
	}
	_, err = runDocker(ctx, args...)
	return err
}

func (d *docker) runArgs(spec Spec, image dockerInfo) ([]string, error) {
	port := image.imagePort("webridge.worker.port")
	if image.ID == "" || port == "" || image.Config.Labels["webridge.worker.environment"] != "1" ||
		len(image.Config.Entrypoint)+len(image.Config.Cmd) == 0 {
		return nil, ErrImageUnavailable
	}
	wmpfPort := image.imagePort("webridge.wmpf.port")
	if wmpfPort == "" {
		return nil, ErrWMPFImageUnavailable
	}
	// The official WeChat package and the compiled Worker are Linux amd64.
	args := []string{"run", "--detach", "--pull", "never", "--platform", "linux/amd64",
		"--name", "webridge-" + spec.InstanceID,
		"--label", "webridge.instance=" + spec.InstanceID,
	}
	keys := make([]string, 0, len(spec.Environment))
	for key, value := range spec.Environment {
		if key == "" || strings.ContainsAny(key, "=\x00\r\n") || strings.ContainsRune(value, '\x00') {
			return nil, fmt.Errorf("invalid container environment")
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		args = append(args, "--env", key+"="+spec.Environment[key])
	}
	args = append(args, "--memory", "2g", "--shm-size", "256m", "--cpus", "1",
		"--cap-drop", "ALL", "--cap-add", "SYS_ADMIN", "--cap-add", "SYS_CHROOT",
		"--cap-add", "SYS_PTRACE", "--cap-add", "SETUID", "--cap-add", "SETGID",
		"--user", "0:0", "--entrypoint", "/usr/local/bin/webridge-wmpf-boot")
	proxy, err := spec.proxyArgs(image.Config.Labels)
	if err != nil {
		return nil, err
	}
	args = append(args, proxy...)
	if d.network != "" {
		args = append(args, "--network", d.network, "--label", "webridge.network="+d.network)
	} else {
		if strings.TrimSpace(spec.Environment["WEBRIDGE_API_KEY"]) != "" {
			args = append(args, "--publish", "127.0.0.1::"+port)
		}
		args = append(args, "--publish", "127.0.0.1::"+wmpfPort)
	}
	args = append(args, workerImage)
	// Preserve the image command while the boot helper drops to the worker UID.
	args = append(args, image.Config.Entrypoint...)
	return append(args, image.Config.Cmd...), nil
}

func (d *docker) Stop(ctx context.Context, spec Spec) error {
	return d.stop(ctx, spec, false)
}

func (d *docker) Remove(ctx context.Context, spec Spec) error {
	return d.stop(ctx, spec, true)
}

func (d *docker) stop(ctx context.Context, spec Spec, remove bool) error {
	state, err := d.Inspect(ctx, spec)
	if err != nil || !state.Exists {
		return err
	}
	// Use the verified ID so a replacement by name cannot be stopped or removed.
	id, _, _ := strings.Cut(state.BootID, "@")
	if state.Running {
		if !remove {
			if _, err := runDocker(ctx, "exec", id, "rm", "-f", "/tmp/.X99-lock"); err != nil {
				return err
			}
		}
		if _, err := runDocker(ctx, "stop", "--time", "5", id); err != nil {
			return err
		}
	}
	if remove {
		_, err = runDocker(ctx, "rm", id)
	}
	return err
}
