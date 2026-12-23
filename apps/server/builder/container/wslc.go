package container

import (
	"context"
	"encoding/json"
	"os/exec"
	"strconv"
	"strings"
)

const workerImage = "webridge/wechat:local"

type wslc struct{ apiKey string }

// NewWSLC uses the native WSL container CLI and its image store.
func NewWSLC(apiKey string) Runtime {
	return &wslc{apiKey: apiKey}
}

func runWSLC(ctx context.Context, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, "wslc.exe", args...).Output()
	return strings.TrimSpace(string(out)), err
}

func (*wslc) Inspect(ctx context.Context, spec Spec) (State, error) {
	id, err := runWSLC(ctx, "container", "ls", "--all", "--quiet", "--no-trunc", "--filter", "name=^/webridge-"+spec.InstanceID+"$")
	if err != nil || id == "" {
		return State{}, err
	}
	data, err := runWSLC(ctx, "container", "inspect", id)
	if err != nil {
		return State{}, err
	}
	return parseInspect(data, id, spec)
}

type containerInfo struct {
	ID, Name string
	Config   struct{ Labels map[string]string }
	Mounts   []json.RawMessage
	Ports    map[string][]struct{ HostIP, HostPort string }
	State    struct {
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

// WSLC reports published ports at the top level. Invalid bindings must
// disable Worker access without preventing lifecycle operations such as Stop.
func (ctr containerInfo) workerPort() uint16 {
	internal := ctr.imagePort()
	bindings := ctr.Ports[internal+"/tcp"]
	if internal == "" || !ctr.State.Running || len(bindings) != 1 || bindings[0].HostIP != "127.0.0.1" {
		return 0
	}
	port, err := strconv.ParseUint(bindings[0].HostPort, 10, 16)
	if err != nil {
		return 0
	}
	return uint16(port)
}

func parseInspect(data, id string, spec Spec) (State, error) {
	var entries []containerInfo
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
	var images []containerInfo
	if err != nil || json.Unmarshal([]byte(data), &images) != nil || len(images) != 1 ||
		images[0].ID == "" || images[0].imagePort() == "" {
		return ErrImageUnavailable
	}
	args := []string{"run", "--detach", "--pull", "never",
		"--name", "webridge-" + spec.InstanceID,
		"--label", "webridge.instance=" + spec.InstanceID,
		"--memory", "1g", "--shm-size", "256m", "--cpus", "1",
	}
	if w.apiKey != "" {
		args = append(args, "--env", "WEBRIDGE_API_KEY", "--publish", "127.0.0.1::"+images[0].imagePort())
	}
	// Pin the inspected image in case another build replaces the local tag.
	cmd := exec.CommandContext(ctx, "wslc.exe", append(args, images[0].ID)...)
	// Only the launch subprocess needs the key. Keep it out of command arguments.
	cmd.Env = append(cmd.Environ(), "WEBRIDGE_API_KEY="+w.apiKey)
	return cmd.Run()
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
