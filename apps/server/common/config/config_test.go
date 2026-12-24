package config

import (
	"os"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoad(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PORT", "4567")
	t.Setenv("WEBRIDGE_API_KEY", "  test-key  ")
	t.Setenv("MCP_TOKEN", "  mcp-token  ")
	cfg, err := Load()
	require.NoError(t, err)
	want := "docker"
	if runtime.GOOS == "windows" {
		want = "wslc"
	}
	require.Equal(t, &Config{Port: 3780, Runtime: want, DBPath: ".webridge/instances-" + want + ".db", WorkerAPIKey: "test-key", MCPToken: "mcp-token"}, cfg)

	require.NoError(t, os.WriteFile("config.toml", []byte("port = 8080\nruntime = 'wslc'\ndb_path = 'data/test.db'\n"), 0600))
	cfg, err = Load()
	require.NoError(t, err)
	require.Equal(t, &Config{Port: 8080, Runtime: "wslc", DBPath: "data/test.db", WorkerAPIKey: "test-key", MCPToken: "mcp-token"}, cfg)
}

func TestFileCredentials(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("WEBRIDGE_API_KEY", "")
	t.Setenv("MCP_TOKEN", "")
	data := "WEBRIDGE_API_KEY = ' file-key '\nMCP_TOKEN = ' file-token '\n"
	require.NoError(t, os.WriteFile("config.toml", []byte(data), 0600))
	cfg, err := Load()
	require.NoError(t, err)
	require.Equal(t, "file-key", cfg.WorkerAPIKey)
	require.Equal(t, "file-token", cfg.MCPToken)

	t.Setenv("WEBRIDGE_API_KEY", " env-key ")
	cfg, err = Load()
	require.NoError(t, err)
	require.Equal(t, "env-key", cfg.WorkerAPIKey)
	require.Equal(t, "file-token", cfg.MCPToken)
}

func TestInvalidConfig(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("WEBRIDGE_API_KEY", "test-key")
	t.Setenv("MCP_TOKEN", "mcp-token")
	for _, data := range []string{"port = -1", "port = 65536", "port = '8080'", "runtime = [", "runtime = 'invalid'", "WEBRIDGE_API_KEY = 123", "MCP_TOKEN = 123", "[worker_config]\npath = 'old.toml'"} {
		require.NoError(t, os.WriteFile("config.toml", []byte(data), 0600))
		_, err := Load()
		require.ErrorContains(t, err, "config.toml", data)
	}
}

func TestWorkerEnvironmentValidation(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, tc := range []struct{ key, token, field string }{
		{"", "", "WEBRIDGE_API_KEY and MCP_TOKEN"},
		{" ", " ", "WEBRIDGE_API_KEY and MCP_TOKEN"},
		{"", "token", "WEBRIDGE_API_KEY"},
		{"key", "", "MCP_TOKEN"},
		{"key", "wmpf-local-token", "MCP_TOKEN"},
		{"secret-value\nother", "token", "WEBRIDGE_API_KEY"},
		{"key", "secret-value\nother", "MCP_TOKEN"},
	} {
		t.Setenv("WEBRIDGE_API_KEY", tc.key)
		t.Setenv("MCP_TOKEN", tc.token)
		_, err := Load()
		require.ErrorContains(t, err, tc.field)
		require.NotContains(t, err.Error(), "secret-value")
	}
}
