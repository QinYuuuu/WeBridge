package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoad(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PORT", "4567")
	t.Setenv("WEBRIDGE_API_KEY", "ignored-host-key")
	cfg, err := Load()
	require.NoError(t, err)
	want := "docker"
	if runtime.GOOS == "windows" {
		want = "wslc"
	}
	require.Equal(t, &Config{Port: 3780, Runtime: want, DBPath: ".webridge/instances-" + want + ".db"}, cfg)

	const data = `port = 8080
runtime = "wslc"
db_path = "data/test.db"
[worker_config]
path = "settings/worker.toml"

[wechat.windows]
path = "legacy"
`
	require.NoError(t, os.WriteFile("config.toml", []byte(data), 0600))
	require.NoError(t, os.Mkdir("settings", 0700))
	require.NoError(t, os.WriteFile("settings/worker.toml", []byte("WEBRIDGE_API_KEY = '  test-key  '\n"), 0600))
	cfg, err = Load()
	require.NoError(t, err)
	absolute, err := filepath.Abs("settings/worker.toml")
	require.NoError(t, err)
	require.Equal(t, &Config{Port: 8080, Runtime: "wslc", DBPath: "data/test.db", WorkerConfig: WorkerConfig{Path: absolute}, WorkerAPIKey: "test-key"}, cfg)
	require.NoError(t, os.WriteFile("config.toml", []byte("[worker_config]\npath = '"+absolute+"'\n"), 0600))
	cfg, err = Load()
	require.NoError(t, err)
	require.Equal(t, absolute, cfg.WorkerConfig.Path)
	require.Equal(t, "test-key", cfg.WorkerAPIKey)
}

func TestInvalidConfig(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, data := range []string{"port = -1", "port = 65536", "port = '8080'", "runtime = [", "runtime = 'invalid'", "WEBRIDGE_API_KEY = 123", "wmpf_enabled = true", "worker_config = 'wrong-shape'", "[worker_config]\npath = 123", "[worker_config]\npath = 'missing.toml'"} {
		require.NoError(t, os.WriteFile("config.toml", []byte(data), 0600))
		_, err := Load()
		require.ErrorContains(t, err, "config.toml", data)
	}
}

func TestWMPFConfig(t *testing.T) {
	t.Chdir(t.TempDir())
	data := "runtime = 'wslc'\n[worker_config]\npath = 'worker.toml'\n"
	require.NoError(t, os.WriteFile("config.toml", []byte(data), 0600))
	require.NoError(t, os.WriteFile("worker.toml", []byte("WEBRIDGE_API_KEY = 'key'\nMCP_TOKEN = '  mcp-key  '\nwmpf_enabled = true\n"), 0600))
	cfg, err := Load()
	require.NoError(t, err)
	require.True(t, cfg.WMPFEnabled)
	require.Equal(t, "key", cfg.WorkerAPIKey)
	require.Equal(t, "mcp-key", cfg.MCPToken)
	for _, token := range []string{"", "wmpf-local-token", `a\nb`, `a\u0000b`} {
		require.NoError(t, os.WriteFile("worker.toml", []byte("WEBRIDGE_API_KEY = 'key'\nwmpf_enabled = true\nMCP_TOKEN = \""+token+"\"\n"), 0600))
		_, err := Load()
		require.ErrorContains(t, err, "MCP_TOKEN")
	}

	require.NoError(t, os.WriteFile("config.toml", []byte("runtime = 'docker'\n[worker_config]\npath = 'worker.toml'\n"), 0600))
	_, err = Load()
	require.ErrorContains(t, err, "wmpf_enabled requires runtime")
	for _, invalid := range []string{"wmpf_enabled = true", "WEBRIDGE_API_KEY = 123", `WEBRIDGE_API_KEY = "a\nb"`, `WEBRIDGE_API_KEY = "a\u0000b"`, `WEBRIDGE_API_KEY = "secret-value" trailing`} {
		require.NoError(t, os.WriteFile("worker.toml", []byte(invalid), 0600))
		_, err := Load()
		require.Error(t, err)
		require.NotContains(t, err.Error(), "secret-value")
	}
}
