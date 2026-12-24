package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/BurntSushi/toml"
)

const workerConfigPath = "/etc/webridge/config.toml"

type workerConfig struct {
	APIKey      string `toml:"WEBRIDGE_API_KEY"`
	WMPFEnabled bool   `toml:"wmpf_enabled"`
}

func loadWorkerConfig(path string) (workerConfig, error) {
	var cfg workerConfig
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		// An unconfigured Worker exposes only the internal health check.
		return cfg, nil
	}
	if err != nil {
		return cfg, fmt.Errorf("read Worker config: %w", err)
	}
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return workerConfig{}, errors.New("invalid Worker config.toml")
	}
	cfg.APIKey = strings.TrimSpace(cfg.APIKey)
	if strings.ContainsAny(cfg.APIKey, "\r\n\x00") {
		return workerConfig{}, errors.New("Worker config.toml: WEBRIDGE_API_KEY must be a single line")
	}
	if cfg.WMPFEnabled && cfg.APIKey == "" {
		return workerConfig{}, errors.New("Worker config.toml: wmpf_enabled requires WEBRIDGE_API_KEY")
	}
	return cfg, nil
}
