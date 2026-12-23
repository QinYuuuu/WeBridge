package config

import (
	"errors"
	"fmt"
	"os"
	"runtime"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Port    uint16 `toml:"port"`
	Runtime string `toml:"runtime"`
	DBPath  string `toml:"db_path"`
}

func Load() (*Config, error) {
	cfg := &Config{Port: 3780, Runtime: "docker"}
	if runtime.GOOS == "windows" {
		cfg.Runtime = "wslc"
	}
	if _, err := toml.DecodeFile("config.toml", cfg); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("load config.toml: %w", err)
	}
	return cfg, nil
}
