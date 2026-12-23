package config

import "runtime"

type Config struct {
	Runtime string
	DBPath  string
}

func DefaultRuntime() string {
	if runtime.GOOS == "windows" {
		return "wslc"
	}
	return "docker"
}
