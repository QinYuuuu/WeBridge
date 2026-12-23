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

// WSLC reports published ports at the top level. Invalid bindings must
// disable Worker access without preventing lifecycle operations such as Stop.
func (ctr containerInfo) workerPort() uint16 {
	bindings := ctr.Ports["18080/tcp"]
	if !ctr.State.Running || len(bindings) != 1 || bindings[0].HostIP != "127.0.0.1" {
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
	if _, err := runWSLC(ctx, "image", "inspect", workerImage); err != nil {
		return ErrImageUnavailable
	}
	args := []string{"run", "--detach", "--pull", "never",
		"--name", "webridge-" + spec.InstanceID,
		"--label", "webridge.instance=" + spec.InstanceID,
		"--memory", "1g", "--shm-size", "256m", "--cpus", "1",
	}
	if w.apiKey != "" {
		args = append(args, "--env", "WEBRIDGE_API_KEY", "--publish", "127.0.0.1::18080")
	}
	cmd := exec.CommandContext(ctx, "wslc.exe", append(args, workerImage)...)
	// Only the launch subprocess needs the key. Keep it out of command arguments.
	cmd.Env = append(cmd.Environ(), "WEBRIDGE_API_KEY="+w.apiKey)
	return cmd.Run()
}

// Remove only the inspected container.
func (w *wslc) Stop(ctx context.Context, spec Spec) error {
	state, err := w.Inspect(ctx, spec)
	if err != nil || !state.Exists {
		return err
	}
	id, _, _ := strings.Cut(state.BootID, "@")
	if state.Running {
		if _, err = runWSLC(ctx, "stop", "--time", "5", id); err != nil {
			return err
		}
	}
	_, err = runWSLC(ctx, "rm", id)
	return err
}
