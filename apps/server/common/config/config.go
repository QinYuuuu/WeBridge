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
}

func Load() (*Config, error) {
	cfg := &Config{Port: 3780, Runtime: "docker"}
	if runtime.GOOS == "windows" {
		cfg.Runtime = "wslc"
	}
	if _, err := toml.DecodeFile("config.toml", cfg); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("load config.toml: %w", err)
	}
	if cfg.Runtime != "wslc" && cfg.Runtime != "docker" {
		return nil, fmt.Errorf("config.toml: invalid runtime %q", cfg.Runtime)
	}
	if cfg.DBPath == "" {
		cfg.DBPath = ".webridge/instances-" + cfg.Runtime + ".db"
	}
	cfg.WorkerAPIKey = strings.TrimSpace(cfg.WorkerAPIKey)
	if strings.ContainsAny(cfg.WorkerAPIKey, "\r\n\x00") {
		return nil, errors.New("config.toml: WEBRIDGE_API_KEY must be a single line")
	}
	return cfg, nil
}
