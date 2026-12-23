package container

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
)

// Docker and WSLC share these lifecycle commands. Use plain inspect JSON
// because WSLC does not implement Docker's Go template format.
type cli string

func (c cli) run(ctx context.Context, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, string(c), args...).Output()
	return strings.TrimSpace(string(out)), err
}

type containerInfo struct {
	ID, Name string
	Config   struct{ Labels map[string]string }
	Mounts   []struct {
		Type, Name, Destination string
		RW                      bool // Docker
		ReadWrite               bool // WSLC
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
		if m.Type == "volume" && m.Name == spec.Profile && m.Destination == "/profile" && (m.RW || m.ReadWrite) {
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

func (c cli) inspect(ctx context.Context, spec Spec) (State, error) {
	id, err := c.run(ctx, "container", "ls", "--all", "--quiet", "--no-trunc", "--filter", "name=^/webridge-"+spec.InstanceID+"$")
	if err != nil || id == "" {
		return State{}, err
	}
	data, err := c.run(ctx, "container", "inspect", id)
	if err != nil {
		return State{}, err
	}
	return parseInspect(data, id, spec)
}

func (c cli) start(ctx context.Context, spec Spec, extra ...string) error {
	used, err := c.run(ctx, "container", "ls", "--all", "--quiet", "--filter", "volume="+spec.Profile)
	if err != nil {
		return err
	}
	if used != "" {
		return ErrProfileInUse
	}
	if _, err = c.run(ctx, "image", "inspect", workerImage); err != nil {
		return ErrImageUnavailable
	}
	args := []string{"run", "--detach", "--pull", "never", "--name", "webridge-" + spec.InstanceID,
		"--label", "webridge.instance=" + spec.InstanceID, "--label", "webridge.profile=" + spec.Profile,
		"--network", "none", "--memory", "512m", "--cpus", "1",
		"--mount", "type=volume,source=" + spec.Profile + ",target=/profile"}
	args = append(args, extra...)
	_, err = c.run(ctx, append(args, workerImage)...)
	return err
}

// Remove only the inspected container. The named volume survives a rebuild.
func (c cli) stop(ctx context.Context, spec Spec) error {
	state, err := c.inspect(ctx, spec)
	if err != nil || !state.Exists {
		return err
	}
	id, _, _ := strings.Cut(state.BootID, "@")
	if state.Running {
		if _, err = c.run(ctx, "stop", "--time", "5", id); err != nil {
			return err
		}
	}
	_, err = c.run(ctx, "rm", id)
	return err
}
