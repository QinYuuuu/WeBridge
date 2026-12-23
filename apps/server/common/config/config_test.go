package config

import (
	"os"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoad(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PORT", "4567")
	cfg, err := Load()
	require.NoError(t, err)
	want := "docker"
	if runtime.GOOS == "windows" {
		want = "wslc"
	}
	require.Equal(t, &Config{Port: 3780, Runtime: want}, cfg)

	const data = `port = 8080
runtime = "wslc"
db_path = "data/test.db"

[wechat.windows]
path = "legacy"
`
	require.NoError(t, os.WriteFile("config.toml", []byte(data), 0600))
	cfg, err = Load()
	require.NoError(t, err)
	require.Equal(t, &Config{Port: 8080, Runtime: "wslc", DBPath: "data/test.db"}, cfg)
}

func TestInvalidConfig(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, data := range []string{"port = -1", "port = 65536", "port = '8080'", "runtime = ["} {
		require.NoError(t, os.WriteFile("config.toml", []byte(data), 0600))
		_, err := Load()
		require.ErrorContains(t, err, "config.toml", data)
	}
}
