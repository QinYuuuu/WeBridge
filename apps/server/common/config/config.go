package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Port         uint16       `toml:"port"`
	Runtime      string       `toml:"runtime"`
	DBPath       string       `toml:"db_path"`
	WorkerConfig WorkerConfig `toml:"worker_config"`
	WorkerAPIKey string       `toml:"-" json:"-"`
	MCPToken     string       `toml:"-" json:"-"`
	// WMPFEnabled starts each new Worker with Frida, the MCP bridge and a
	// loopback MCP port. Existing containers keep their original settings.
	WMPFEnabled bool `toml:"-"`
}

type WorkerConfig struct {
	Path string `toml:"path"`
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
	if meta.IsDefined("WEBRIDGE_API_KEY") || meta.IsDefined("wmpf_enabled") {
		return nil, errors.New("config.toml: move WEBRIDGE_API_KEY and wmpf_enabled into the file referenced by [worker_config].path")
	}
	if cfg.Runtime != "wslc" && cfg.Runtime != "docker" {
		return nil, fmt.Errorf("config.toml: invalid runtime %q", cfg.Runtime)
	}
	if cfg.DBPath == "" {
		cfg.DBPath = ".webridge/instances-" + cfg.Runtime + ".db"
	}
	if path := strings.TrimSpace(cfg.WorkerConfig.Path); path != "" {
		// config.toml is loaded from the working directory, so relative Worker
		// paths resolve against the same directory, not the Worker image.
		cfg.WorkerConfig.Path, err = filepath.Abs(path)
		if err != nil {
			return nil, fmt.Errorf("config.toml: worker_config.path: %w", err)
		}
		data, err := os.ReadFile(cfg.WorkerConfig.Path)
		if err != nil {
			return nil, fmt.Errorf("config.toml: worker_config.path: %w", err)
		}
		var worker struct {
			APIKey      string `toml:"WEBRIDGE_API_KEY"`
			MCPToken    string `toml:"MCP_TOKEN"`
			WMPFEnabled bool   `toml:"wmpf_enabled"`
		}
		if err := toml.Unmarshal(data, &worker); err != nil {
			// TOML parser errors can include the input, including credentials.
			return nil, errors.New("config.toml: worker_config.path contains invalid TOML")
		}
		cfg.WorkerAPIKey = strings.TrimSpace(worker.APIKey)
		cfg.MCPToken = strings.TrimSpace(worker.MCPToken)
		cfg.WMPFEnabled = worker.WMPFEnabled
	} else {
		cfg.WorkerConfig.Path = ""
	}
	if strings.ContainsAny(cfg.WorkerAPIKey, "\r\n\x00") {
		return nil, errors.New("worker config.toml: WEBRIDGE_API_KEY must be a single line")
	}
	if cfg.WMPFEnabled {
		if cfg.Runtime != "wslc" {
			return nil, errors.New("config.toml: wmpf_enabled requires runtime \"wslc\"")
		}
		if cfg.WorkerAPIKey == "" {
			return nil, errors.New("worker config.toml: wmpf_enabled requires WEBRIDGE_API_KEY")
		}
		if cfg.MCPToken == "" || cfg.MCPToken == "wmpf-local-token" || strings.ContainsAny(cfg.MCPToken, "\r\n\x00") {
			return nil, errors.New("worker config.toml: wmpf_enabled requires a non-default, single-line MCP_TOKEN")
		}
	}
	return cfg, nil
}
