package main

import (
	"errors"
	"os"
	"strings"
)

type workerConfig struct {
	APIKey string
}

func loadWorkerConfig() (workerConfig, error) {
	cfg := workerConfig{APIKey: strings.TrimSpace(os.Getenv("WEBRIDGE_API_KEY"))}
	if strings.ContainsAny(cfg.APIKey, "\r\n\x00") {
		return workerConfig{}, errors.New("WEBRIDGE_API_KEY must be a single line")
	}
	return cfg, nil
}
