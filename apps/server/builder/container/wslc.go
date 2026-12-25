package container

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"sort"
	"strconv"
	"strings"

	"webridge/apps/server/common/config"
)

const workerImage = "webridge/wechat:local"

type wslc struct{ imageSources []string }

// NewWSLC uses the native WSL container CLI and its image store.
func NewWSLC(cfg *config.Config) Runtime {
	return &wslc{imageSources: cfg.Build.ImageSources}
}

func (w *wslc) BuildImage(ctx context.Context, output io.Writer, refreshBase bool) error {
	return buildWorkerImage(ctx, output, "wslc.exe", refreshBase, w.imageSources)
}

func runWSLC(ctx context.Context, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, "wslc.exe", args...).Output()
	return strings.TrimSpace(string(out)), err
}

func (w *wslc) Inspect(ctx context.Context, spec Spec) (State, error) {
	id, err := runWSLC(ctx, "container", "ls", "--all", "--quiet", "--no-trunc", "--filter", "name=^/webridge-"+spec.InstanceID+"$")
	if err != nil || id == "" {
		return State{}, err
	}
	data, err := runWSLC(ctx, "container", "inspect", id)
	if err != nil {
		return State{}, err
	}
	return w.parseInspect(data, id, spec)
}

type wslcInfo struct {
	ID, Name string
	Config   struct {
		Labels          map[string]string
		Entrypoint, Cmd []string
	}
	Mounts []struct {
		Type, Source, Destination string
		ReadWrite                 *bool
	}
	Ports map[string][]struct{ HostIP, HostPort string }
	State struct {
		Running   bool
		StartedAt string
		Health    struct{ Status string }
	}
}

func (ctr wslcInfo) imagePort() string {
	port := ctr.Config.Labels["webridge.worker.port"]
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return ""
	}
	return strconv.FormatUint(n, 10)
}

func (ctr wslcInfo) imageWMPFPort() string {
	port := ctr.Config.Labels["webridge.wmpf.port"]
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return ""
	}
	return strconv.FormatUint(n, 10)
}

// publishedLoopbackPort returns the unique IPv4 loopback binding for an
// internal port. Invalid bindings disable access without preventing lifecycle
// operations such as Stop.
func (ctr wslcInfo) publishedLoopbackPort(internal string) uint16 {
	if internal == "" || !ctr.State.Running {
		return 0
	}
	bindings := ctr.Ports[internal+"/tcp"]
	if len(bindings) != 1 || bindings[0].HostIP != "127.0.0.1" {
		return 0
	}
	port, err := strconv.ParseUint(bindings[0].HostPort, 10, 16)
	if err != nil {
		return 0
	}
	return uint16(port)
}

func (ctr wslcInfo) workerPort() uint16 {
	return ctr.publishedLoopbackPort(ctr.imagePort())
}

func (ctr wslcInfo) wmpfPort() uint16 {
	return ctr.publishedLoopbackPort(ctr.imageWMPFPort())
}

func (w *wslc) parseInspect(data, id string, spec Spec) (State, error) {
	var entries []wslcInfo
	if err := json.Unmarshal([]byte(data), &entries); err != nil {
		return State{}, err
	}
	if len(entries) != 1 {
		return State{}, ErrMismatch
	}
	ctr := entries[0]
	if len(ctr.Mounts) != 0 || ctr.ID != id || ctr.Name != "/webridge-"+spec.InstanceID ||
		ctr.Config.Labels["webridge.instance"] != spec.InstanceID {
		return State{}, ErrMismatch
	}
	return State{
		Exists: true, Running: ctr.State.Running,
		BootID:     ctr.ID + "@" + ctr.State.StartedAt,
		WorkerPort: ctr.workerPort(),
		WMPFPort:   ctr.wmpfPort(),
		Ready:      ctr.State.Health.Status == "healthy",
		Starting:   ctr.State.Health.Status == "starting",
	}, nil
}

func (w *wslc) Start(ctx context.Context, spec Spec) error {
	state, err := w.Inspect(ctx, spec)
	if err != nil || state.Running {
		return err
	}
	if state.Exists {
		id, _, _ := strings.Cut(state.BootID, "@")
		_, err := runWSLC(ctx, "start", id)
		return err
	}
	data, err := runWSLC(ctx, "image", "inspect", workerImage)
	var images []wslcInfo
	if err != nil || json.Unmarshal([]byte(data), &images) != nil || len(images) != 1 {
		return ErrImageUnavailable
	}
	args, err := w.runArgs(spec, images[0])
	if err != nil {
		return err
	}
	return exec.CommandContext(ctx, "wslc.exe", args...).Run()
}

func (w *wslc) runArgs(spec Spec, image wslcInfo) ([]string, error) {
	port := image.imagePort()
	if image.ID == "" || port == "" || len(image.Config.Entrypoint)+len(image.Config.Cmd) == 0 {
		return nil, ErrImageUnavailable
	}
	if image.Config.Labels["webridge.worker.environment"] != "1" {
		return nil, ErrImageUnavailable
	}
	args := []string{"run", "--detach", "--pull", "never",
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
	wmpfPort := image.imageWMPFPort()
	if wmpfPort == "" {
		return nil, ErrWMPFImageUnavailable
	}
	args = append(args, "--memory", "2g", "--shm-size", "256m", "--cpus", "1")
	// The root boot helper grants only CAP_SYS_PTRACE to the debugger
	// supervisor's ambient set, then drops to worker before WeChat.
	args = append(args, "--cap-drop", "ALL",
		"--cap-add", "SYS_ADMIN", "--cap-add", "SYS_CHROOT",
		"--cap-add", "SYS_PTRACE", "--cap-add", "SETUID", "--cap-add", "SETGID",
		"--user", "0:0", "--entrypoint", "/usr/local/bin/webridge-wmpf-boot")
	proxy, err := spec.proxyArgs(image.Config.Labels)
	if err != nil {
		return nil, err
	}
	args = append(args, proxy...)
	if strings.TrimSpace(spec.Environment["WEBRIDGE_API_KEY"]) != "" {
		args = append(args, "--publish", "127.0.0.1::"+port)
	}
	args = append(args, "--publish", "127.0.0.1::"+wmpfPort)
	// The boot helper expects the image command as positional arguments.
	args = append(args, workerImage)
	args = append(args, image.Config.Entrypoint...)
	return append(args, image.Config.Cmd...), nil
}

func (w *wslc) Stop(ctx context.Context, spec Spec) error {
	return w.stop(ctx, spec, false)
}

func (w *wslc) Remove(ctx context.Context, spec Spec) error {
	return w.stop(ctx, spec, true)
}

// Use the verified ID throughout so removal cannot target a replacement by name.
func (w *wslc) stop(ctx context.Context, spec Spec, remove bool) error {
	state, err := w.Inspect(ctx, spec)
	if err != nil || !state.Exists {
		return err
	}
	id, _, _ := strings.Cut(state.BootID, "@")
	if state.Running {
		if !remove {
			// Older images leave Xvfb's PID lock behind on SIGTERM. The next
			// Xvfb reuses that PID and refuses to start on display :99.
			if _, err := runWSLC(ctx, "exec", id, "rm", "-f", "/tmp/.X99-lock"); err != nil {
				return err
			}
		}
		_, err = runWSLC(ctx, "stop", "--time", "5", id)
	}
	if remove && err == nil {
		_, err = runWSLC(ctx, "rm", id)
	}
	return err
}
