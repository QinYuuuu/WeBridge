package container

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
)

const workerImage = "webridge/xvfb-test:local"

type wslc struct{}

// NewWSLC uses the native WSL container CLI and its own image and volume store.
func NewWSLC() Runtime {
	return &wslc{}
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
	Mounts   []struct {
		Type, Name, Destination string
		ReadWrite               bool
	}
	State struct {
		Running   bool
		StartedAt string
		Health    struct{ Status string }
	}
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
	if ctr.ID != id || ctr.Name != "/webridge-"+spec.InstanceID ||
		ctr.Config.Labels["webridge.instance"] != spec.InstanceID ||
		ctr.Config.Labels["webridge.profile"] != spec.Profile {
		return State{}, ErrMismatch
	}
	for _, m := range ctr.Mounts {
		if m.Type == "volume" && m.Name == spec.Profile && m.Destination == "/profile" && m.ReadWrite {
			return State{
				Exists: true, Running: ctr.State.Running,
				BootID:   ctr.ID + "@" + ctr.State.StartedAt,
				Ready:    ctr.State.Health.Status == "healthy",
				Starting: ctr.State.Health.Status == "starting",
			}, nil
		}
	}
	return State{}, ErrMismatch
}

func (*wslc) Start(ctx context.Context, spec Spec) error {
	used, err := runWSLC(ctx, "container", "ls", "--all", "--quiet", "--filter", "volume="+spec.Profile)
	if err != nil {
		return err
	}
	if used != "" {
		return ErrProfileInUse
	}
	if _, err = runWSLC(ctx, "image", "inspect", workerImage); err != nil {
		return ErrImageUnavailable
	}
	_, err = runWSLC(ctx, "run", "--detach", "--pull", "never",
		"--name", "webridge-"+spec.InstanceID,
		"--label", "webridge.instance="+spec.InstanceID,
		"--label", "webridge.profile="+spec.Profile,
		"--network", "none", "--memory", "512m", "--cpus", "1",
		"--mount", "type=volume,source="+spec.Profile+",target=/profile",
		workerImage)
	return err
}

// Remove only the inspected container. The named volume survives a rebuild.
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
