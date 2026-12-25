package config

import (
	"os"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoad(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("WEBRIDGE_PROXY_CA", "")
	t.Setenv("WEBRIDGE_PROXY_URL", "")
	t.Setenv("PORT", "4567")
	t.Setenv("WEBRIDGE_API_KEY", "  test-key  ")
	t.Setenv("MCP_TOKEN", "  mcp-token  ")
	cfg, err := Load()
	require.NoError(t, err)
	want := "docker"
	if runtime.GOOS == "windows" {
		want = "wslc"
	}
	require.Equal(t, &Config{Port: 3780, Runtime: want, DBPath: ".webridge/instances-" + want + ".db", WorkerAPIKey: "test-key", MCPToken: "mcp-token", Network: Network{Mode: "host"}}, cfg)

	require.NoError(t, os.WriteFile("config.toml", []byte("port = 8080\nruntime = 'wslc'\ndb_path = 'data/test.db'\n"), 0600))
	cfg, err = Load()
	require.NoError(t, err)
	require.Equal(t, &Config{Port: 8080, Runtime: "wslc", DBPath: "data/test.db", WorkerAPIKey: "test-key", MCPToken: "mcp-token", Network: Network{Mode: "host"}}, cfg)
}

func TestWorkerImageSources(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("WEBRIDGE_API_KEY", "test-key")
	t.Setenv("MCP_TOKEN", "test-token")
	t.Setenv("WEBRIDGE_PROXY_URL", "")
	t.Setenv("WEBRIDGE_PROXY_CA", "")
	require.NoError(t, os.WriteFile("config.toml", []byte("[build]\n[network]\nmode = 'host'"), 0600))
	cfg, err := Load()
	require.NoError(t, err)
	require.Empty(t, cfg.Build.ImageSources)

	const section = "[build]\nimage_sources = "
	require.NoError(t, os.WriteFile("config.toml", []byte(section+`["docker.m.daocloud.io/library", "localhost:5000/docker/library"]`), 0600))
	cfg, err = Load()
	require.NoError(t, err)
	require.Equal(t, []string{"docker.m.daocloud.io/library", "localhost:5000/docker/library"}, cfg.Build.ImageSources)
	for _, data := range []string{`[]`, `[""]`, `["user:secret@mirror.example/library"]`, `["https://mirror.example"]`, `["docker.io/library/"]`} {
		require.NoError(t, os.WriteFile("config.toml", []byte(section+data), 0600))
		_, err := Load()
		require.ErrorContains(t, err, "build.image_sources")
		require.NotContains(t, err.Error(), "secret")
	}
	require.NoError(t, os.WriteFile("config.toml", []byte(`worker_image_sources = ["docker.io/library"]`), 0600))
	_, err = Load()
	require.ErrorContains(t, err, "move worker_image_sources to build.image_sources")
	require.NoError(t, os.WriteFile("config.toml", []byte(`build.image_source = ["docker.io/library"]`), 0600))
	_, err = Load()
	require.ErrorContains(t, err, "unknown build setting")
}

func TestDebianMirrors(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("WEBRIDGE_API_KEY", "test-key")
	t.Setenv("MCP_TOKEN", "test-token")
	t.Setenv("WEBRIDGE_PROXY_URL", "")
	t.Setenv("WEBRIDGE_PROXY_CA", "")
	const section = "[build]\ndebian_mirrors = "
	cfg, err := Load()
	require.NoError(t, err)
	require.Nil(t, cfg.Build.DebianMirrors)

	require.NoError(t, os.WriteFile("config.toml", []byte(section+"[]"), 0600))
	cfg, err = Load()
	require.NoError(t, err)
	require.Equal(t, []string{}, cfg.Build.DebianMirrors)

	require.NoError(t, os.WriteFile("config.toml", []byte(section+`["apt.local:8080", "mirrors.ustc.edu.cn"]`), 0600))
	cfg, err = Load()
	require.NoError(t, err)
	require.Equal(t, []string{"apt.local:8080", "mirrors.ustc.edu.cn"}, cfg.Build.DebianMirrors)

	for _, mirror := range []string{"", "https://mirror.example", "user:secret@mirror.example", "host/debian",
		"host other", "host|other", "host:0", "host:65536", "host:", "host:abc", "bad..example"} {
		require.NoError(t, os.WriteFile("config.toml", []byte(section+`["`+mirror+`"]`), 0600))
		_, err := Load()
		require.ErrorContains(t, err, "build.debian_mirrors[0]")
		require.NotContains(t, err.Error(), "secret")
	}
}

func TestBuildGoProxy(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("WEBRIDGE_API_KEY", "test-key")
	t.Setenv("MCP_TOKEN", "test-token")
	t.Setenv("WEBRIDGE_PROXY_URL", "")
	t.Setenv("WEBRIDGE_PROXY_CA", "")
	for _, proxy := range []string{"", "direct", "off", "https://goproxy.cn|https://proxy.golang.org,direct"} {
		require.NoError(t, os.WriteFile("config.toml", []byte(`build.go_proxy = "`+proxy+`"`), 0600))
		cfg, err := Load()
		require.NoError(t, err)
		require.Equal(t, proxy, cfg.Build.GoProxy)
	}
	for _, proxy := range []string{"https://user:secret@proxy.example", "https://proxy.example?key=secret", "proxy.example", "https://proxy.example|"} {
		require.NoError(t, os.WriteFile("config.toml", []byte(`build.go_proxy = "`+proxy+`"`), 0600))
		_, err := Load()
		require.ErrorContains(t, err, "build.go_proxy")
		require.NotContains(t, err.Error(), "secret")
	}
}

func TestBuildNPMRegistry(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("WEBRIDGE_API_KEY", "test-key")
	t.Setenv("MCP_TOKEN", "test-token")
	t.Setenv("WEBRIDGE_PROXY_URL", "")
	t.Setenv("WEBRIDGE_PROXY_CA", "")
	for registry, want := range map[string]string{
		"":                               "",
		"https://registry.npmmirror.com": "https://registry.npmmirror.com",
		"http://mirror.local:4873/npm/":  "http://mirror.local:4873/npm",
	} {
		require.NoError(t, os.WriteFile("config.toml", []byte(`build.npm_registry = "`+registry+`"`), 0600))
		cfg, err := Load()
		require.NoError(t, err)
		require.Equal(t, want, cfg.Build.NPMRegistry)
	}
	for _, registry := range []string{
		"mirror.example", "file:///mirror", "https://", "http://mirror:", "http://mirror:0",
		"https://mirror:65536", "https://user:secret@mirror", "https://mirror?token=secret",
		"https://mirror/#secret", "https://mirror/a b", "https://mirror|https://other",
	} {
		require.NoError(t, os.WriteFile("config.toml", []byte(`build.npm_registry = "`+registry+`"`), 0600))
		_, err := Load()
		require.ErrorContains(t, err, "build.npm_registry")
		require.NotContains(t, err.Error(), "secret")
	}
}

func TestBuildFridaSource(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("WEBRIDGE_API_KEY", "test-key")
	t.Setenv("MCP_TOKEN", "test-token")
	t.Setenv("WEBRIDGE_PROXY_URL", "")
	t.Setenv("WEBRIDGE_PROXY_CA", "")
	const section = "[build]\nnpm_registry = 'https://mirror.example/npm'\nfrida_source = "
	for _, source := range []string{"", "https://codeload.github.com/frida"} {
		value := source
		if value != "" {
			value += "/"
		}
		require.NoError(t, os.WriteFile("config.toml", []byte(section+"'"+value+"'"), 0600))
		cfg, err := Load()
		require.NoError(t, err)
		require.Equal(t, source, cfg.Build.FridaSource)
		require.Equal(t, "https://mirror.example/npm", cfg.Build.NPMRegistry)
	}
	for _, bad := range []string{"file:///tmp", "https://user:secret@mirror", "https://mirror?key=secret", "https://mirror:65536"} {
		require.NoError(t, os.WriteFile("config.toml", []byte(section+"'"+bad+"'"), 0600))
		_, err := Load()
		require.ErrorContains(t, err, "build.frida_source")
		require.NotContains(t, err.Error(), "secret")
	}
}

func TestWorkerProxy(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("WEBRIDGE_PROXY_CA", "")
	t.Setenv("WEBRIDGE_API_KEY", "test-key")
	t.Setenv("MCP_TOKEN", "test-token")
	t.Setenv("WEBRIDGE_PROXY_URL", "")
	require.NoError(t, os.WriteFile("config.toml", []byte("WEBRIDGE_PROXY_URL = 'http://proxy.local:3128'\n"), 0600))
	cfg, err := Load()
	require.NoError(t, err)
	require.Equal(t, "http://proxy.local:3128", cfg.Network.Proxy)
	const data = "WEBRIDGE_PROXY_URL = 'http://old:3128'\n[network]\nmode = 'host'\nproxy = "
	require.NoError(t, os.WriteFile("config.toml", []byte(data+"''"), 0600))
	cfg, err = Load()
	require.NoError(t, err)
	require.Empty(t, cfg.Network.Proxy)
	require.NoError(t, os.WriteFile("config.toml", []byte(data+"'http://new:8080'"), 0600))
	cfg, err = Load()
	require.NoError(t, err)
	require.Equal(t, Network{Mode: "host", Proxy: "http://new:8080"}, cfg.Network)
	t.Setenv("WEBRIDGE_PROXY_URL", " socks5://192.0.2.1:1080 ")
	cfg, err = Load()
	require.NoError(t, err)
	require.Equal(t, "socks5://192.0.2.1:1080", cfg.Network.Proxy)
	for _, value := range []string{"host:3128", "https://host:443", "http://:3128", "http://host:0", "http://host:65536", "http://host:3128/path", "http://secret@proxy:80", "http://host;foo:1080"} {
		t.Setenv("WEBRIDGE_PROXY_URL", value)
		_, err := Load()
		require.ErrorContains(t, err, "WEBRIDGE_PROXY_URL")
		require.NotContains(t, err.Error(), value)
	}
}

func TestUnsupportedNetwork(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("WEBRIDGE_PROXY_CA", "")
	t.Setenv("WEBRIDGE_API_KEY", "test-key")
	t.Setenv("MCP_TOKEN", "test-token")
	t.Setenv("WEBRIDGE_PROXY_URL", "")
	for _, tc := range []struct{ data, message string }{
		{"runtime='wslc'\n[network]\nmode='internal'", "WSLC only supports"},
		{"network.mode='bridge'", "network.mode"},
		{"network.mode=''", "network.mode"},
		{"network.proyx='http://proxy:3128'", "unknown network setting"},
		{"network.proxy_ca='ca.crt'", "network.proxy_ca requires network.proxy"},
		{"network.proxy='http://secret@proxy:3128'", "network.proxy"},
	} {
		require.NoError(t, os.WriteFile("config.toml", []byte(tc.data), 0600))
		_, err := Load()
		require.ErrorContains(t, err, tc.message)
		require.NotContains(t, err.Error(), "secret")
	}
}

func TestFileCredentials(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("WEBRIDGE_PROXY_CA", "")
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
	t.Setenv("WEBRIDGE_PROXY_CA", "")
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

func TestDockerInternal(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("WEBRIDGE_WORKER_NETWORK", "")
	t.Setenv("WEBRIDGE_API_KEY", "key")
	t.Setenv("MCP_TOKEN", "token")
	t.Setenv("WEBRIDGE_PROXY_CA", "")
	t.Setenv("WEBRIDGE_PROXY_URL", "")
	require.NoError(t, os.WriteFile("config.toml", []byte("runtime='docker'\n[network]\nmode='internal'"), 0600))
	cfg, err := Load()
	require.NoError(t, err)
	require.Equal(t, NetworkInternal, cfg.Network.Mode)
	require.Equal(t, "webridge-workers", cfg.Network.WorkerNetwork())
	require.Error(t, (Network{Mode: NetworkInternal, Proxy: "invalid"}).Validate("docker"))
}

func TestWorkerNetworkName(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("WEBRIDGE_API_KEY", "key")
	t.Setenv("MCP_TOKEN", "token")
	t.Setenv("WEBRIDGE_PROXY_CA", "")
	t.Setenv("WEBRIDGE_PROXY_URL", "")
	t.Setenv("WEBRIDGE_WORKER_NETWORK", "")
	const data = "runtime='docker'\n[network]\nmode='internal'\nname='file-workers'"
	require.NoError(t, os.WriteFile("config.toml", []byte(data), 0600))
	cfg, err := Load()
	require.NoError(t, err)
	require.Equal(t, "file-workers", cfg.Network.WorkerNetwork())

	t.Setenv("WEBRIDGE_WORKER_NETWORK", "myproject_workers")
	cfg, err = Load()
	require.NoError(t, err)
	require.Equal(t, "myproject_workers", cfg.Network.WorkerNetwork())
	for _, name := range []string{"bridge", "host", "none", "--help", "a,b", "a/b", "bad network"} {
		t.Setenv("WEBRIDGE_WORKER_NETWORK", name)
		_, err = Load()
		require.ErrorContains(t, err, "network.name")
	}
	// Host mode does not read the internal network override.
	require.NoError(t, os.WriteFile("config.toml", []byte("runtime='docker'"), 0600))
	cfg, err = Load()
	require.NoError(t, err)
	require.Equal(t, Network{Mode: NetworkHost}, cfg.Network)
}
