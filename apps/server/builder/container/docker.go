package container

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
)

const workerImage = "webridge/xvfb-test:local"

type Docker struct {
	// WSLDistro optionally runs the Docker CLI inside a specific WSL distribution.
	WSLDistro string
}

func (d Docker) run(ctx context.Context, args ...string) (string, error) {
	cli := "docker"
	if d.WSLDistro != "" {
		cli = "wsl.exe"
		args = append([]string{"--distribution", d.WSLDistro, "--exec", "docker"}, args...)
	}
	out, err := exec.CommandContext(ctx, cli, args...).Output()
	return strings.TrimSpace(string(out)), err
}

type dockerInfo struct {
	ID     string
	Config struct{ Labels map[string]string }
	Mounts []struct {
		Type, Name, Destination string
		RW                      bool
	}
	State struct {
		Running   bool
		StartedAt string
		Health    struct{ Status string }
	}
}

func (d Docker) Inspect(ctx context.Context, i Spec) (State, error) {
	var ctr dockerInfo
	id, err := d.run(ctx, "container", "ls", "-aq", "--no-trunc", "--filter", "name=^/webridge-"+i.InstanceID+"$")
	if err != nil || id == "" {
		return State{}, err
	}
	data, err := d.run(ctx, "container", "inspect", "--format", "{{json .}}", id)
	if err != nil {
		return State{}, err
	}
	if err = json.Unmarshal([]byte(data), &ctr); err != nil {
		return State{}, err
	}
	if ctr.ID == id && ctr.Config.Labels["webridge.instance"] == i.InstanceID && ctr.Config.Labels["webridge.profile"] == i.Profile {
		for _, mount := range ctr.Mounts {
			if mount.Type == "volume" && mount.Name == i.Profile && mount.Destination == "/profile" && mount.RW {
				return State{
					Exists: true, Running: ctr.State.Running,
					BootID:   ctr.ID + "@" + ctr.State.StartedAt,
					Ready:    ctr.State.Health.Status == "healthy",
					Starting: ctr.State.Health.Status == "starting",
				}, nil
			}
		}
	}
	return State{}, ErrMismatch
}

func (d Docker) Start(ctx context.Context, i Spec) error {
	used, err := d.run(ctx, "container", "ls", "-aq", "--filter", "volume="+i.Profile)
	if err != nil {
		return err
	}
	if used != "" {
		return ErrProfileInUse
	}
	if _, err = d.run(ctx, "image", "inspect", workerImage); err != nil {
		return ErrImageUnavailable
	}
	_, err = d.run(ctx, "run", "--detach", "--pull=never", "--name", "webridge-"+i.InstanceID,
		"--label", "webridge.instance="+i.InstanceID, "--label", "webridge.profile="+i.Profile,
		"--network", "none", "--memory", "512m", "--cpus", "1", "--pids-limit", "128",
		"--mount", "type=volume,source="+i.Profile+",target=/profile", workerImage)
	return err
}

// Remove only the inspected container. The named volume survives a rebuild.
func (d Docker) Stop(ctx context.Context, i Spec) error {
	state, err := d.Inspect(ctx, i)
	if err != nil || !state.Exists {
		return err
	}
	id, _, _ := strings.Cut(state.BootID, "@")
	if state.Running {
		if _, err = d.run(ctx, "stop", "--time", "5", id); err != nil {
			return err
		}
	}
	_, err = d.run(ctx, "rm", id)
	return err
}
