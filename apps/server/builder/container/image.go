package container

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// BuildWorkerImage runs from the repository root. Only the compiled Worker
// belongs in the build context, never local config or instance data.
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

	fmt.Fprintln(output, "[1/2] 本地编译 Worker (linux/amd64)…")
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

	fmt.Fprintf(output, "[2/2] 从 Debian 重新构建 %s（含微信及运行依赖）…\n", workerImage)
	pack := exec.CommandContext(ctx, "wslc.exe", "build", "--no-cache", "--progress", "plain",
		"-f", dockerfile, "-t", workerImage, dir)
	pack.Stdout, pack.Stderr = output, output
	pack.WaitDelay = 3 * time.Second
	return pack.Run()
}
