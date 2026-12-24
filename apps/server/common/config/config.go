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
	WorkerAPIKey string `toml:"-" json:"-"`
	MCPToken     string `toml:"-" json:"-"`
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
	if meta.IsDefined("WEBRIDGE_API_KEY") || meta.IsDefined("MCP_TOKEN") || meta.IsDefined("worker_config") {
		return nil, errors.New("config.toml: configure WEBRIDGE_API_KEY and MCP_TOKEN through environment variables; Worker config mounts are no longer supported")
	}
	if cfg.Runtime != "wslc" && cfg.Runtime != "docker" {
		return nil, fmt.Errorf("config.toml: invalid runtime %q", cfg.Runtime)
	}
	if cfg.DBPath == "" {
		cfg.DBPath = ".webridge/instances-" + cfg.Runtime + ".db"
	}
	cfg.WorkerAPIKey = strings.TrimSpace(os.Getenv("WEBRIDGE_API_KEY"))
	cfg.MCPToken = strings.TrimSpace(os.Getenv("MCP_TOKEN"))
	if strings.ContainsAny(cfg.WorkerAPIKey, "\r\n\x00") {
		return nil, errors.New("WEBRIDGE_API_KEY must be a single line")
	}
	if cfg.WorkerAPIKey != "" || cfg.MCPToken != "" {
		if cfg.WorkerAPIKey == "" {
			return nil, errors.New("WEBRIDGE_API_KEY is required when MCP_TOKEN is set")
		}
		if cfg.MCPToken == "" || cfg.MCPToken == "wmpf-local-token" || strings.ContainsAny(cfg.MCPToken, "\r\n\x00") {
			return nil, errors.New("a non-default, single-line MCP_TOKEN is required when WEBRIDGE_API_KEY is set")
		}
	}
	return cfg, nil
}
