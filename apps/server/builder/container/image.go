package container

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"
)

const workerDockerfile = "apps/worker/Dockerfile"

// Both builders resolve the base stage from the same Dockerfile. A refresh
// must rerun the WeChat download even when its unversioned URL is unchanged.
func workerBuildArgs(cli, dir string, refreshBase bool) []string {
	args := []string{"build", "--progress", "plain", "--target", "runtime"}
	if refreshBase {
		args = append(args, "--pull", "--no-cache")
	}
	if cli == "docker" {
		args = append(args, "--platform", "linux/amd64", "--load")
	}
	return append(args, "-f", workerDockerfile, "-t", workerImage, dir)
}

func buildWorkerImage(ctx context.Context, output io.Writer, cli string, refreshBase bool) error {
	if _, err := os.Stat(workerDockerfile); err != nil {
		return fmt.Errorf("start the control center from the repository root: %w", err)
	}
	dir, err := os.MkdirTemp("", "webridge-worker-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	if err := stageBuildContext("apps/worker/build-context.json", dir); err != nil {
		return fmt.Errorf("prepare Worker image build context: %w", err)
	}

	pack := exec.CommandContext(ctx, cli, workerBuildArgs(cli, dir, refreshBase)...)
	pack.Stdout, pack.Stderr = output, output
	pack.WaitDelay = 3 * time.Second
	return pack.Run()
}

// stageBuildContext copies only declared inputs. Source paths are relative to
// the repository root; targets are relative to the temporary build directory.
func stageBuildContext(manifest, dir string) error {
	data, err := os.ReadFile(manifest)
	if err != nil {
		return err
	}
	var spec struct {
		Inputs []struct {
			Source string `json:"source"`
			Target string `json:"target"`
		} `json:"inputs"`
		Exclude []string `json:"exclude"`
	}
	if err := json.Unmarshal(data, &spec); err != nil {
		return err
	}
	for _, input := range spec.Inputs {
		if !filepath.IsLocal(input.Source) || !filepath.IsLocal(input.Target) {
			return fmt.Errorf("build inputs must use local relative paths")
		}
		if err := copyTree(input.Source, filepath.Join(dir, input.Target), spec.Exclude); err != nil {
			return err
		}
	}
	return nil
}

func copyTree(src, dst string, exclude []string) error {
	return filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel != "." && slices.Contains(exclude, entry.Name()) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
}
