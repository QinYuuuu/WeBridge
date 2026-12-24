package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWorkerConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	t.Setenv("WEBRIDGE_API_KEY", "ignored-host-key")
	cfg, err := loadWorkerConfig(path)
	require.NoError(t, err)
	require.Empty(t, cfg.APIKey)
	require.False(t, cfg.WMPFEnabled)
	require.NoError(t, os.WriteFile(path, []byte("WEBRIDGE_API_KEY = '  key  '\nwmpf_enabled = true\n"), 0600))
	cfg, err = loadWorkerConfig(path)
	require.NoError(t, err)
	require.Equal(t, "key", cfg.APIKey)
	require.True(t, cfg.WMPFEnabled)
	_, err = os.Stat(path)
	require.NoError(t, err, "mounted config must not be deleted")

	for _, invalid := range []string{"wmpf_enabled = true", "WEBRIDGE_API_KEY = 123", `WEBRIDGE_API_KEY = "a\nb"`, `WEBRIDGE_API_KEY = "a\u0000b"`, `WEBRIDGE_API_KEY = "secret-value" trailing`} {
		require.NoError(t, os.WriteFile(path, []byte(invalid), 0600))
		_, err := loadWorkerConfig(path)
		require.Error(t, err)
		require.NotContains(t, err.Error(), "secret-value")
	}
}
