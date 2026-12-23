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

const workerBase = "localhost/webridge/wechat:runtime"

// BuildWorkerImage runs from the repository root. Keep the base tag stable
// so successive updates do not stack layers on top of earlier Worker builds.
func BuildWorkerImage(ctx context.Context, output io.Writer, port uint16) error {
	const dockerfile = "apps/worker/Dockerfile"
	if _, err := os.Stat(dockerfile); err != nil {
		return fmt.Errorf("请在仓库根目录启动控制中心: %w", err)
	}
	fmt.Fprintln(output, "检查本地微信基础镜像…")
	if _, err := runWSLC(ctx, "image", "inspect", workerBase); err != nil {
		return fmt.Errorf("请检查 WSLC 并导入本地镜像 %s: %w", workerBase, err)
	}
	dir, err := os.MkdirTemp("", "webridge-worker-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	fmt.Fprintln(output, "本地编译 Worker (linux/amd64)…")
	build := exec.CommandContext(ctx, "go", "build", "-mod=readonly", "-trimpath",
		"-buildvcs=false", "-o", filepath.Join(dir, "webridge-worker"), ".")
	build.Dir = "apps/worker"
	build.Env = append(build.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0",
		"GOWORK=off", "GOTOOLCHAIN=local", "GOPROXY=off", "GONOPROXY=none")
	build.Stdout, build.Stderr = output, output
	build.WaitDelay = 3 * time.Second
	if err := build.Run(); err != nil {
		return fmt.Errorf("请检查本机 Go 工具链和 Worker 依赖缓存: %w", err)
	}

	fmt.Fprintf(output, "使用本地基础镜像打包 %s，容器端口 %d/tcp…\n", workerImage, port)
	pack := exec.CommandContext(ctx, "wslc.exe", "build", "--progress", "plain",
		"--build-arg", fmt.Sprintf("WORKER_PORT=%d", port), "-f", dockerfile, "-t", workerImage, dir)
	pack.Stdout, pack.Stderr = output, output
	pack.WaitDelay = 3 * time.Second
	return pack.Run()
}
