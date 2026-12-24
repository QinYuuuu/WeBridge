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

// BuildWorkerImage runs from the repository root, forwarding command output.
// The Worker owns its build inputs through its context manifest.
func BuildWorkerImage(ctx context.Context, output io.Writer) error {
	const dockerfile = "apps/worker/Dockerfile"
	if _, err := os.Stat(dockerfile); err != nil {
		return fmt.Errorf("请在仓库根目录启动控制中心: %w", err)
	}
	dir, err := os.MkdirTemp("", "webridge-worker-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	build := exec.CommandContext(ctx, "go", "build", "-mod=readonly", "-trimpath",
		"-buildvcs=false", "-o", filepath.Join(dir, "webridge-worker"), ".")
	build.Dir = "apps/worker"
	build.Env = append(build.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0",
		"GOWORK=off", "GOTOOLCHAIN=local")
	build.Stdout, build.Stderr = output, output
	build.WaitDelay = 3 * time.Second
	if err := build.Run(); err != nil {
		return fmt.Errorf("Worker 编译失败，请检查本机 Go 工具链和模块依赖: %w", err)
	}

	if err := stageBuildContext("apps/worker/build-context.json", dir); err != nil {
		return fmt.Errorf("准备 Worker 镜像构建文件失败: %w", err)
	}

	pack := exec.CommandContext(ctx, "wslc.exe", "build", "--no-cache", "--progress", "plain",
		"-f", dockerfile, "-t", workerImage, dir)
	pack.Stdout, pack.Stderr = output, output
	pack.WaitDelay = 3 * time.Second
	return pack.Run()
}

// BuildDockerWorkerImage loads the Linux amd64 image into the selected daemon.
func BuildDockerWorkerImage(ctx context.Context, output io.Writer) error {
	const dockerfile = "apps/worker/Dockerfile"
	if _, err := os.Stat(dockerfile); err != nil {
		return fmt.Errorf("请在仓库根目录启动控制中心: %w", err)
	}
	dir, err := os.MkdirTemp("", "webridge-worker-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	build := exec.CommandContext(ctx, "go", "build", "-mod=readonly", "-trimpath",
		"-buildvcs=false", "-o", filepath.Join(dir, "webridge-worker"), ".")
	build.Dir = "apps/worker"
	build.Env = append(build.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0",
		"GOWORK=off", "GOTOOLCHAIN=local")
	build.Stdout, build.Stderr = output, output
	build.WaitDelay = 3 * time.Second
	if err := build.Run(); err != nil {
		return fmt.Errorf("Worker 编译失败，请检查本机 Go 工具链和模块依赖: %w", err)
	}

	if err := stageBuildContext("apps/worker/build-context.json", dir); err != nil {
		return fmt.Errorf("准备 Worker 镜像构建文件失败: %w", err)
	}

	pack := exec.CommandContext(ctx, "docker", "build", "--no-cache", "--progress", "plain",
		"--platform", "linux/amd64", "--load", "-f", dockerfile, "-t", workerImage, dir)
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
