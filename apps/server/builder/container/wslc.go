package container

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

const workerImage = "webridge/wechat:local"
const workerConfigPath = "/etc/webridge/config.toml"

type wslc struct {
	apiKey     string
	wmpf       bool
	configPath string
}

// NewWSLC uses the native WSL container CLI and its image store.
func NewWSLC(apiKey string, wmpf bool, configPath string) Runtime {
	return &wslc{apiKey: apiKey, wmpf: wmpf, configPath: configPath}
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

type containerInfo struct {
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

func (ctr containerInfo) imagePort() string {
	port := ctr.Config.Labels["webridge.worker.port"]
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return ""
	}
	return strconv.FormatUint(n, 10)
}

func (ctr containerInfo) imageWMPFPort() string {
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
func (ctr containerInfo) publishedLoopbackPort(internal string) uint16 {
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

func (ctr containerInfo) workerPort() uint16 {
	return ctr.publishedLoopbackPort(ctr.imagePort())
}

func (ctr containerInfo) wmpfPort() uint16 {
	return ctr.publishedLoopbackPort(ctr.imageWMPFPort())
}

func (w *wslc) parseInspect(data, id string, spec Spec) (State, error) {
	var entries []containerInfo
	if err := json.Unmarshal([]byte(data), &entries); err != nil {
		return State{}, err
	}
	if len(entries) != 1 {
		return State{}, ErrMismatch
	}
	ctr := entries[0]
	if !w.validMounts(ctr) || ctr.ID != id || ctr.Name != "/webridge-"+spec.InstanceID ||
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

func (w *wslc) validMounts(ctr containerInfo) bool {
	if len(ctr.Mounts) == 0 {
		// Keep lifecycle operations available for old, unmounted containers.
		return ctr.Config.Labels["webridge.worker.config"] == "" || w.configPath == ""
	}
	if len(ctr.Mounts) != 1 || w.configPath == "" {
		return false
	}
	mount := ctr.Mounts[0]
	return mount.Type == "bind" && mount.Destination == workerConfigPath &&
		mount.ReadWrite != nil && !*mount.ReadWrite &&
		filepath.Clean(mount.Source) == filepath.Clean(w.configPath)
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
	var images []containerInfo
	if err != nil || json.Unmarshal([]byte(data), &images) != nil || len(images) != 1 {
		return ErrImageUnavailable
	}
	args, err := w.runArgs(spec, images[0])
	if err != nil {
		return err
	}
	return exec.CommandContext(ctx, "wslc.exe", args...).Run()
}

func (w *wslc) runArgs(spec Spec, image containerInfo) ([]string, error) {
	port := image.imagePort()
	if image.ID == "" || port == "" || len(image.Config.Entrypoint)+len(image.Config.Cmd) == 0 {
		return nil, ErrImageUnavailable
	}
	if w.configPath != "" && image.Config.Labels["webridge.worker.config"] != workerConfigPath {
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
	if w.configPath != "" {
		if !filepath.IsAbs(w.configPath) {
			return nil, fmt.Errorf("worker_config.path must be absolute")
		}
		// WSLC parses --mount as CSV; quote paths containing commas as well as
		// passing the entire mount as one argument for paths containing spaces.
		var mount strings.Builder
		writer := csv.NewWriter(&mount)
		if err := writer.Write([]string{"type=bind", "source=" + w.configPath, "target=" + workerConfigPath, "readonly"}); err != nil {
			return nil, err
		}
		writer.Flush()
		if err := writer.Error(); err != nil {
			return nil, err
		}
		args = append(args, "--mount", strings.TrimSuffix(mount.String(), "\n"))
	}
	memory := "1g"
	wmpfPort := ""
	if w.wmpf {
		wmpfPort = image.imageWMPFPort()
		if wmpfPort == "" {
			return nil, ErrWMPFImageUnavailable
		}
		memory = "2g"
	}
	args = append(args, "--memory", memory, "--shm-size", "256m", "--cpus", "1")
	if !w.wmpf {
		// WSLC gates namespace creation and chroot for the WeChatAppEx
		// sandbox on these capabilities. Keep them in the bounding set
		// only: run as worker and prevent privilege gains across exec.
		args = append(args, "--cap-drop", "ALL", "--cap-add", "SYS_ADMIN", "--cap-add", "SYS_CHROOT",
			"--user", "10001:10001", "--entrypoint", "/usr/bin/setpriv")
	} else {
		// The root boot helper grants only CAP_SYS_PTRACE to the debugger
		// supervisor's ambient set, then drops to worker before WeChat.
		args = append(args, "--cap-drop", "ALL",
			"--cap-add", "SYS_ADMIN", "--cap-add", "SYS_CHROOT",
			"--cap-add", "SYS_PTRACE", "--cap-add", "SETUID", "--cap-add", "SETGID",
			"--user", "0:0", "--entrypoint", "/usr/local/bin/webridge-wmpf-boot")
	}
	if w.apiKey != "" {
		args = append(args, "--publish", "127.0.0.1::"+port)
	}
	if w.wmpf {
		args = append(args, "--publish", "127.0.0.1::"+wmpfPort)
		// The boot helper expects the image command as positional arguments.
		args = append(args, workerImage)
		args = append(args, image.Config.Entrypoint...)
		return append(args, image.Config.Cmd...), nil
	}
	// Overriding the entrypoint clears CMD. Forward both verbatim so the
	// same startup sequence also works with existing local images.
	args = append(args, workerImage, "--no-new-privs", "--")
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
