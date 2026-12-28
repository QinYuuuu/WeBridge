package container

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"webridge/apps/server/common/config"
)

func TestWorkerBuildArgs(t *testing.T) {
	for _, cli := range []string{"wslc.exe", "docker"} {
		t.Run(cli, func(t *testing.T) {
			for _, refresh := range []bool{false, true} {
				cfg := &config.Config{}
				args := newWorkerBuilder(cli, cfg).buildArgs("context", refresh, "docker.io/library")
				require.Equal(t, []string{"build", "--progress", "plain", "--target", "runtime"}, args[:5])
				require.Equal(t, []string{"-f", "apps/worker/Dockerfile", "-t", "webridge/wechat:local", "context"}, args[len(args)-5:])
				flags := args[5 : len(args)-5]
				var want []string
				if refresh {
					want = append(want, "--pull", "--no-cache")
				}
				if cli == "docker" {
					want = append(want, "--platform", "linux/amd64", "--load")
				}
				require.ElementsMatch(t, want, flags)

				cfg.Build.DebianMirrors = []string{}
				require.Equal(t, args, newWorkerBuilder(cli, cfg).buildArgs("context", refresh, "docker.io/library"))
				cfg.Build.DebianMirrors = []string{"mirror.example:8080", "mirror2.example"}
				cfg.Build.GoProxy = "https://proxy.example|direct"
				cfg.Build.NPMRegistry = "https://mirror.example/npm"
				cfg.Build.FridaSource = "https://mirror.example/frida"
				args = newWorkerBuilder(cli, cfg).buildArgs("context", refresh, "docker.m.daocloud.io/library")
				want = append(want, "--build-arg", "IMAGE_SOURCE=docker.m.daocloud.io/library",
					"--build-arg", "DEBIAN_MIRRORS=mirror.example:8080 mirror2.example",
					"--build-arg", "GOPROXY=https://proxy.example|direct",
					"--build-arg", "NPM_REGISTRY=https://mirror.example/npm",
					"--build-arg", "FRIDA_SOURCE=https://mirror.example/frida")
				require.ElementsMatch(t, want, args[5:len(args)-5])
			}
		})
	}
}

func TestWorkerImageDefaultDoesNotSwitchRegistries(t *testing.T) {
	failure := errors.New("pull failed")
	var tried []string
	err := buildWithSources(t.Context(), io.Discard, nil, func(source string, w io.Writer) error {
		tried = append(tried, source)
		io.WriteString(w, "ERROR: failed to solve: debian:bookworm-slim: failed to do request: i/o timeout")
		return failure
	})
	require.ErrorIs(t, err, failure)
	require.Equal(t, []string{"docker.io/library"}, tried)
}

func TestWorkerImageFallback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		var sources []string
		var log strings.Builder
		configured := []string{"docker.io/library", "docker.m.daocloud.io/library", "docker.1ms.run/library"}
		err := buildWithSources(t.Context(), &log, configured, func(source string, w io.Writer) error {
			sources = append(sources, source)
			switch len(sources) {
			case 1:
				io.WriteString(w, strings.Repeat("x", 20000)+"\nERROR: failed to solve: ")
				io.WriteString(w, "debian:bookworm-slim: failed to do request: connection refused\n")
			case 2:
				require.Equal(t, time.Second, time.Since(start))
				io.WriteString(w, "ERROR: failed to build: failed to solve: DeadlineExceeded: failed to resolve source metadata for "+source+"/node:24-bookworm-slim: i/o timeout")
			default:
				return nil
			}
			return errors.New("pull failed")
		})
		require.NoError(t, err)
		require.Equal(t, configured, sources)
		require.Equal(t, 3*time.Second, time.Since(start))
		require.Contains(t, log.String(), "Retrying with docker.1ms.run/library in 2s")
	})
}

func TestWorkerImageFallbackStops(t *testing.T) {
	failure := errors.New("build failed")
	for _, reason := range []string{
		`process "/bin/sh -c go build" did not complete successfully: exit code: 1`,
		"failed to load cache key: failed to fetch https://codeload.github.com/example",
		"failed to read dockerfile",
	} {
		calls := 0
		err := buildWithSources(t.Context(), io.Discard, []string{"docker.io/library", "mirror.local/library"}, func(source string, w io.Writer) error {
			calls++
			io.WriteString(w, "load metadata for "+source+"/debian:bookworm-slim\nERROR: failed to solve: "+reason)
			return failure
		})
		require.ErrorIs(t, err, failure)
		require.Equal(t, 1, calls)
	}
	synctest.Test(t, func(t *testing.T) {
		sources := []string{"mirror.local/library", "docker.io/library"}
		var tried []string
		build := func(source string, w io.Writer) error {
			tried = append(tried, source)
			io.WriteString(w, "ERROR: failed to solve: failed to copy: httpReadSeeker: failed open: timeout")
			return failure
		}
		require.ErrorIs(t, buildWithSources(t.Context(), io.Discard, sources, build), failure)
		require.Equal(t, sources, tried)

		tried = nil
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(50*time.Millisecond, cancel)
		require.ErrorIs(t, buildWithSources(ctx, io.Discard, sources, build), context.Canceled)
		require.Equal(t, sources[:1], tried)
	})
}

func TestStageBuildContext(t *testing.T) {
	t.Chdir(t.TempDir())
	for name, content := range map[string]string{
		"source/src/main.ts":                   "source",
		"source/.local/settings.json":          "private",
		"source/node_modules/package/index.js": "generated",
		"source/dist/main.js":                  "generated",
		"boot.sh":                              "#!/bin/sh\n",
		"config.toml":                          "private",
	} {
		require.NoError(t, os.MkdirAll(filepath.Dir(name), 0755))
		require.NoError(t, os.WriteFile(name, []byte(content), 0644))
	}
	require.NoError(t, os.WriteFile("build-context.json", []byte(`{
		"inputs": [{"source":"source","target":"dependency"},{"source":"boot.sh","target":"boot.sh"}],
		"exclude": [".local","node_modules","dist"]
	}`), 0644))
	dir := t.TempDir()
	require.NoError(t, stageBuildContext("build-context.json", dir))
	for name, want := range map[string]string{"dependency/src/main.ts": "source", "boot.sh": "#!/bin/sh\n"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		require.NoError(t, err)
		require.Equal(t, want, string(data))
	}
	for _, name := range []string{"dependency/.local", "dependency/node_modules", "dependency/dist", "config.toml"} {
		require.NoFileExists(t, filepath.Join(dir, name))
		require.NoDirExists(t, filepath.Join(dir, name))
	}
}

func TestStageBuildContextRejectsOutsidePaths(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, input := range []map[string]string{
		{"source": "../outside", "target": "input"},
		{"source": "input", "target": "../outside"},
		{"source": "input", "target": t.TempDir()},
	} {
		data, err := json.Marshal(map[string]any{"inputs": []map[string]string{input}})
		require.NoError(t, err)
		require.NoError(t, os.WriteFile("build-context.json", data, 0644))
		require.ErrorContains(t, stageBuildContext("build-context.json", t.TempDir()), "local relative paths")
	}
}
