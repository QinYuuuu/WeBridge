package container

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWorkerBuildArgs(t *testing.T) {
	for _, cli := range []string{"wslc.exe", "docker"} {
		t.Run(cli, func(t *testing.T) {
			for _, refresh := range []bool{false, true} {
				args := workerBuildArgs(cli, "context", refresh)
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
			}
		})
	}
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
