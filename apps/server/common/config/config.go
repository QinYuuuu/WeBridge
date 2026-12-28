package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Port         uint16 `toml:"port"`
	Runtime      string `toml:"runtime"`
	DBPath       string `toml:"db_path"`
	WorkerAPIKey string `toml:"WEBRIDGE_API_KEY" json:"-"`
	MCPToken     string `toml:"MCP_TOKEN" json:"-"`
	Build        struct {
		ImageSources  []string `toml:"image_sources"`
		DebianMirrors []string `toml:"debian_mirrors"`
		GoProxy       string   `toml:"go_proxy"`
		NPMRegistry   string   `toml:"npm_registry"`
		FridaSource   string   `toml:"frida_source"`
	} `toml:"build"`
	Network Network `toml:"network"`
}

// Mode describes how the control center reaches Workers. Host keeps the
// runtime's default network and loopback port mappings.
type Network struct {
	Mode    string `toml:"mode"`
	Name    string `toml:"name"`
	Proxy   string `toml:"proxy" json:"-"`
	ProxyCA string `toml:"proxy_ca" json:"-"`
}

const (
	NetworkHost     = "host"
	NetworkInternal = "internal"
)

var networkName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]*$`)
var proxyAddress = regexp.MustCompile(`^(http|socks5)://[a-zA-Z0-9][a-zA-Z0-9_.-]*:([1-9][0-9]{0,4})$`)
var imageSource = regexp.MustCompile(`^((localhost|[a-z0-9-]+(\.[a-z0-9-]+)+)(:[0-9]+)?|[a-z0-9-]+:[0-9]+)(/[a-z0-9]+([._-]+[a-z0-9]+)*)*$`)
var mirrorHost = regexp.MustCompile(`(?i)^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)

// WorkerNetwork keeps the original fallback for deployments without Compose.
func (n Network) WorkerNetwork() string {
	if n.Name == "" {
		return "webridge-workers"
	}
	return n.Name
}

func (n Network) Validate(runtimeName string) error {
	switch n.Mode {
	case "", NetworkHost: // A zero-value programmatic Config also uses host.
	case NetworkInternal:
		if runtimeName == "wslc" {
			return errors.New("WSLC only supports network.mode = \"host\"")
		}
		name := n.WorkerNetwork()
		if !networkName.MatchString(name) || name == "host" || name == "none" || name == "bridge" {
			return errors.New("network.name (WEBRIDGE_WORKER_NETWORK) must be a user-defined Docker network name")
		}
	default:
		return errors.New("network.mode must be host or internal")
	}
	if n.Proxy == "" {
		if n.ProxyCA != "" {
			return errors.New("network.proxy_ca requires network.proxy")
		}
		return nil
	}
	matches := proxyAddress.FindStringSubmatch(n.Proxy)
	if matches == nil {
		return errors.New("network.proxy (WEBRIDGE_PROXY_URL) must be http://host:port or socks5://host:port")
	}
	if _, err := strconv.ParseUint(matches[2], 10, 16); err != nil {
		return errors.New("network.proxy (WEBRIDGE_PROXY_URL) port must be between 1 and 65535")
	}
	return nil
}

// Build arguments are visible in logs. Only accept public base URLs.
func buildSourceURL(key, raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" ||
		u.User != nil || strings.ContainsAny(raw, "?#\\ \"|") || strings.HasSuffix(u.Host, ":") {
		return "", fmt.Errorf("config.toml: build.%s must be an HTTP(S) URL without credentials, query or fragment", key)
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return "", fmt.Errorf("config.toml: build.%s port must be between 1 and 65535", key)
		}
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func Load() (*Config, error) {
	var file struct {
		Config
		LegacyProxy string `toml:"WEBRIDGE_PROXY_URL"`
	}
	cfg := &file.Config
	cfg.Port, cfg.Runtime = 3780, "docker"
	cfg.Network.Mode = NetworkHost
	if runtime.GOOS == "windows" {
		cfg.Runtime = "wslc"
	}
	meta, err := toml.DecodeFile("config.toml", &file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("load config.toml: %w", err)
	}
	if meta.IsDefined("worker_config") {
		return nil, errors.New("config.toml: Worker config mounts are no longer supported, set WEBRIDGE_API_KEY and MCP_TOKEN at the top level or in the environment")
	}
	if cfg.Runtime != "wslc" && cfg.Runtime != "docker" {
		return nil, fmt.Errorf("config.toml: invalid runtime %q", cfg.Runtime)
	}
	if meta.IsDefined("worker_image_sources") {
		return nil, errors.New("config.toml: move worker_image_sources to build.image_sources")
	}
	if meta.IsDefined("build", "image_sources") && len(cfg.Build.ImageSources) == 0 {
		return nil, errors.New("config.toml: build.image_sources cannot be empty")
	}
	for i, source := range cfg.Build.ImageSources {
		if !imageSource.MatchString(source) {
			return nil, fmt.Errorf("config.toml: build.image_sources[%d] must be a registry host with optional port and namespace, without scheme or credentials", i)
		}
	}
	for i, mirror := range cfg.Build.DebianMirrors {
		host, port, hasPort := strings.Cut(mirror, ":")
		if !mirrorHost.MatchString(host) {
			return nil, fmt.Errorf("config.toml: build.debian_mirrors[%d] must be a host with optional port, without scheme, path or credentials", i)
		}
		if hasPort {
			if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
				return nil, fmt.Errorf("config.toml: build.debian_mirrors[%d] port must be between 1 and 65535", i)
			}
		}
	}
	if cfg.Build.GoProxy != "" {
		// Build arguments are visible in build logs. Reject embedded credentials.
		for _, proxy := range strings.Split(strings.ReplaceAll(cfg.Build.GoProxy, "|", ","), ",") {
			if proxy == "direct" || proxy == "off" {
				continue
			}
			u, err := url.Parse(proxy)
			if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" ||
				u.User != nil || u.RawQuery != "" || u.Fragment != "" {
				return nil, errors.New("config.toml: build.go_proxy must contain HTTP(S) proxy URLs without credentials, queries or fragments, direct or off")
			}
		}
	}
	cfg.Build.NPMRegistry, err = buildSourceURL("npm_registry", cfg.Build.NPMRegistry)
	if err != nil {
		return nil, err
	}
	cfg.Build.FridaSource, err = buildSourceURL("frida_source", cfg.Build.FridaSource)
	if err != nil {
		return nil, err
	}
	if cfg.DBPath == "" {
		cfg.DBPath = ".webridge/instances-" + cfg.Runtime + ".db"
	}
	for _, key := range meta.Undecoded() {
		if len(key) > 0 && (strings.EqualFold(key[0], "network") || strings.EqualFold(key[0], "build")) {
			return nil, fmt.Errorf("config.toml: unknown %s setting %q", key[0], key.String())
		}
	}
	if cfg.Network.Mode == "" {
		return nil, errors.New("config.toml: network.mode cannot be empty")
	}
	if cfg.Network.Mode == NetworkInternal {
		cfg.Network.Name = setting("WEBRIDGE_WORKER_NETWORK", cfg.Network.Name)
	}
	if !meta.IsDefined("network", "proxy") {
		cfg.Network.Proxy = file.LegacyProxy
	}
	cfg.Network.Proxy = setting("WEBRIDGE_PROXY_URL", cfg.Network.Proxy)
	cfg.Network.ProxyCA = setting("WEBRIDGE_PROXY_CA", cfg.Network.ProxyCA)
	if err := cfg.Network.Validate(cfg.Runtime); err != nil {
		return nil, fmt.Errorf("config.toml: %w", err)
	}
	if cfg.Network.Proxy != "" && cfg.Network.ProxyCA == "" && !meta.IsDefined("network", "proxy_ca") {
		cfg.Network.ProxyCA, err = defaultProxyCA()
		if err != nil {
			return nil, err
		}
	}
	cfg.WorkerAPIKey = setting("WEBRIDGE_API_KEY", cfg.WorkerAPIKey)
	cfg.MCPToken = setting("MCP_TOKEN", cfg.MCPToken)
	if cfg.WorkerAPIKey == "" || cfg.MCPToken == "" {
		return nil, errors.New("WEBRIDGE_API_KEY and MCP_TOKEN are both required in config.toml or the environment")
	}
	if strings.ContainsAny(cfg.WorkerAPIKey, "\r\n\x00") {
		return nil, errors.New("WEBRIDGE_API_KEY must be a single line")
	}
	if cfg.MCPToken == "wmpf-local-token" || strings.ContainsAny(cfg.MCPToken, "\r\n\x00") {
		return nil, errors.New("MCP_TOKEN must be a non-default, single-line value")
	}
	return cfg, nil
}

func setting(name, fileValue string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return strings.TrimSpace(fileValue)
}
