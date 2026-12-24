package config

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Port         uint16 `toml:"port"`
	Runtime      string `toml:"runtime"`
	DBPath       string `toml:"db_path"`
	WorkerAPIKey string `toml:"WEBRIDGE_API_KEY" json:"-"`
	MCPToken     string `toml:"MCP_TOKEN" json:"-"`
}

func Load() (*Config, error) {
	cfg := &Config{Port: 3780, Runtime: "docker"}
	if runtime.GOOS == "windows" {
		cfg.Runtime = "wslc"
	}
	meta, err := toml.DecodeFile("config.toml", cfg)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("load config.toml: %w", err)
	}
	if meta.IsDefined("worker_config") {
		return nil, errors.New("config.toml: Worker config mounts are no longer supported, set WEBRIDGE_API_KEY and MCP_TOKEN at the top level or in the environment")
	}
	if cfg.Runtime != "wslc" && cfg.Runtime != "docker" {
		return nil, fmt.Errorf("config.toml: invalid runtime %q", cfg.Runtime)
	}
	if cfg.DBPath == "" {
		cfg.DBPath = ".webridge/instances-" + cfg.Runtime + ".db"
	}
	cfg.WorkerAPIKey = credential("WEBRIDGE_API_KEY", cfg.WorkerAPIKey)
	cfg.MCPToken = credential("MCP_TOKEN", cfg.MCPToken)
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

func credential(name, fileValue string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return strings.TrimSpace(fileValue)
}
