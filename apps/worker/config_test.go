package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWorkerConfig(t *testing.T) {
	t.Setenv("WEBRIDGE_API_KEY", "")
	cfg, err := loadWorkerConfig()
	require.NoError(t, err)
	require.Empty(t, cfg.APIKey)
	t.Setenv("WEBRIDGE_API_KEY", "  key  ")
	cfg, err = loadWorkerConfig()
	require.NoError(t, err)
	require.Equal(t, "key", cfg.APIKey)
	for _, invalid := range []string{"secret-value\nother", "secret-value\rother"} {
		t.Setenv("WEBRIDGE_API_KEY", invalid)
		_, err := loadWorkerConfig()
		require.ErrorContains(t, err, "WEBRIDGE_API_KEY")
		require.NotContains(t, err.Error(), "secret-value")
	}
}
