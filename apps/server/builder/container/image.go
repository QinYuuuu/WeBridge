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
	"strings"
	"time"

	"webridge/apps/server/common/config"
)

const (
	workerDockerfile = "apps/worker/Dockerfile"
	dockerHubLibrary = "docker.io/library"
)

type workerBuilder struct {
	cli           string
	imageSources  []string
	debianMirrors []string
	goProxy       string
	npmRegistry   string
	fridaSource   string
}

func newWorkerBuilder(cli string, cfg *config.Config) workerBuilder {
	return workerBuilder{
		cli:           cli,
		imageSources:  cfg.Build.ImageSources,
		debianMirrors: cfg.Build.DebianMirrors,
		goProxy:       cfg.Build.GoProxy,
		npmRegistry:   cfg.Build.NPMRegistry,
		fridaSource:   cfg.Build.FridaSource,
	}
}

// Both builders resolve the base stage from the same Dockerfile. A refresh
// must rerun the WeChat download even when its unversioned URL is unchanged.
func (b workerBuilder) buildArgs(dir string, refreshBase bool, source string) []string {
	args := []string{"build", "--progress", "plain", "--target", "runtime"}
	if refreshBase {
		args = append(args, "--pull", "--no-cache")
	}
	if b.cli == "docker" {
		args = append(args, "--platform", "linux/amd64", "--load")
	}
	if len(b.debianMirrors) > 0 {
		args = append(args, "--build-arg", "DEBIAN_MIRRORS="+strings.Join(b.debianMirrors, " "))
	}
	if b.goProxy != "" {
		args = append(args, "--build-arg", "GOPROXY="+b.goProxy)
	}
	if b.npmRegistry != "" {
		args = append(args, "--build-arg", "NPM_REGISTRY="+b.npmRegistry)
	}
	if b.fridaSource != "" {
		args = append(args, "--build-arg", "FRIDA_SOURCE="+b.fridaSource)
	}
	if source != dockerHubLibrary {
		args = append(args, "--build-arg", "IMAGE_SOURCE="+source)
	}
	return append(args, "-f", workerDockerfile, "-t", workerImage, dir)
}

func (b workerBuilder) BuildImage(ctx context.Context, output io.Writer, refreshBase bool) error {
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

	return buildWithSources(ctx, output, b.imageSources, func(source string, log io.Writer) error {
		args := b.buildArgs(dir, refreshBase, source)
		pack := exec.CommandContext(ctx, b.cli, args...)
		pack.Stdout, pack.Stderr = log, log
		pack.WaitDelay = 3 * time.Second
		return pack.Run()
	})
}

func buildWithSources(ctx context.Context, output io.Writer, sources []string, build func(string, io.Writer) error) error {
	if len(sources) == 0 {
		sources = []string{dockerHubLibrary}
	}
	delay := time.Second
	for i, source := range sources {
		if err := ctx.Err(); err != nil {
			return err
		}
		fmt.Fprintf(output, "Worker base images (%d/%d): %s\n", i+1, len(sources), source)
		var tail buildTail
		err := build(source, io.MultiWriter(output, &tail))
		if err == nil || i+1 == len(sources) || !tail.pullFailed(source) {
			return err
		}
		fmt.Fprintf(output, "\nBase image pull failed. Retrying with %s in %s.\n", sources[i+1], delay)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		delay = min(delay*2, 8*time.Second)
	}
	return nil
}

// Keep only the end of each attempt. BuildKit prints the failed operation
// after the progress log, which can also contain successful pulls.
type buildTail []byte

func (t *buildTail) Write(p []byte) (int, error) {
	const limit = 16 << 10
	n := len(p)
	if n >= limit {
		*t = append((*t)[:0], p[n-limit:]...)
	} else {
		*t = append((*t)[max(0, len(*t)+n-limit):], p...)
	}
	return n, nil
}

func (t buildTail) pullFailed(source string) bool {
	log := string(t)
	const marker = "failed to solve: "
	i := strings.LastIndex(log, marker)
	if i < 0 {
		return false
	}
	reason, _, _ := strings.Cut(log[i+len(marker):], "\n")
	// Buildx may include a gRPC status before the failing image reference.
	if status, detail, ok := strings.Cut(reason, ": "); ok {
		switch status {
		case "DeadlineExceeded", "Unavailable", "NotFound", "ResourceExhausted", "Unknown":
			reason = detail
		}
	}
	// BuildKit can report a Docker Hub pull using the short FROM reference.
	if source == dockerHubLibrary {
		if name, _, ok := strings.Cut(reason, ":"); ok && (name == "debian" || name == "node" || name == "golang") {
			return true
		}
	}
	return strings.HasPrefix(reason, source+"/") ||
		strings.HasPrefix(reason, "failed to resolve source metadata for ") ||
		strings.HasPrefix(reason, "failed to resolve reference ") ||
		strings.HasPrefix(reason, "failed to copy: httpReadSeeker:") ||
		strings.HasPrefix(reason, "failed to authorize: failed to fetch ")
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
