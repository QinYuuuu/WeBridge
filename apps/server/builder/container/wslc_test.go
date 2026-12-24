package container

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWSLCAppExSandbox(t *testing.T) {
	image := containerInfo{ID: "test"}
	image.Config.Labels = map[string]string{"webridge.worker.port": "23100"}
	w := wslc{apiKey: "private-key", configPath: filepath.Join(t.TempDir(), "config.toml")}
	image.Config.Labels["webridge.worker.config"] = workerConfigPath
	spec := Spec{InstanceID: "a"}
	_, err := w.runArgs(spec, image)
	require.ErrorIs(t, err, ErrImageUnavailable)

	image.Config.Cmd = []string{"sh", "-ec", `exec xvfb-run -f "$XAUTHORITY" worker`}
	for _, entrypoint := range [][]string{nil, {"tini", "-g", "--"}} {
		image.Config.Entrypoint = entrypoint
		args, err := w.runArgs(spec, image)
		require.NoError(t, err)
		require.NotContains(t, args, w.apiKey)
		require.NotContains(t, args, "--no-sandbox")
		start := slices.Index(args, "--cap-drop")
		require.GreaterOrEqual(t, start, 0)
		require.Equal(t, slices.Concat([]string{
			"--cap-drop", "ALL", "--cap-add", "SYS_ADMIN", "--cap-add", "SYS_CHROOT",
			"--user", "10001:10001", "--entrypoint", "/usr/bin/setpriv",
			"--publish", "127.0.0.1::23100",
			workerImage, "--no-new-privs", "--",
		}, entrypoint, image.Config.Cmd), args[start:])
	}
}

func TestParseInspect(t *testing.T) {
	spec := Spec{InstanceID: "a"}
	for _, tc := range []struct {
		name, instance, mounts string
		valid                  bool
	}{
		{"unmounted", "a", "[]", true},
		{"other instance", "b", "[]", false},
		{"unexpected volume", "a", `[{"Type":"volume"}]`, false},
		{"unexpected bind", "a", `[{"Type":"bind"}]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := fmt.Sprintf(`[{"Id":"abc","Name":"/webridge-a",
				"Config":{"Labels":{"webridge.instance":%q}},
				"Mounts":%s,
				"State":{"Running":true,"StartedAt":"now","Health":{"Status":"healthy"}}}]`, tc.instance, tc.mounts)
			state, err := (&wslc{}).parseInspect(data, "abc", spec)
			if !tc.valid {
				require.ErrorIs(t, err, ErrMismatch)
				return
			}
			require.NoError(t, err)
			require.Equal(t, State{Exists: true, Running: true, Ready: true, BootID: "abc@now"}, state)
		})
	}
}

func TestWorkerPort(t *testing.T) {
	const binding = `{"HostIp":"127.0.0.1","HostPort":"62151"}`
	for _, tc := range []struct {
		name, bindings string
		running        bool
		want           uint16
	}{
		{"loopback", binding, true, 62151},
		{"stopped", binding, false, 0},
		{"missing", "", true, 0},
		{"ambiguous", binding + "," + binding, true, 0},
		{"wildcard", `{"HostIp":"0.0.0.0","HostPort":"62151"}`, true, 0},
		{"remote", `{"HostIp":"192.168.1.2","HostPort":"62151"}`, true, 0},
		{"bad port", `{"HostIp":"127.0.0.1","HostPort":"8080/path"}`, true, 0},
		{"overflow", `{"HostIp":"127.0.0.1","HostPort":"65536"}`, true, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := fmt.Sprintf(`[{"Id":"abc","Name":"/webridge-a",
				"Config":{"Labels":{"webridge.instance":"a","webridge.worker.port":"23100"}},
				"State":{"Running":%t,"StartedAt":"now"},
				"Ports":{"23100/tcp":[%s],"80/tcp":[%s]}}]`, tc.running, tc.bindings, binding)
			state, err := (&wslc{}).parseInspect(data, "abc", Spec{InstanceID: "a"})
			require.NoError(t, err)
			require.Equal(t, tc.want, state.WorkerPort)
		})
	}
}

func TestInvalidImagePort(t *testing.T) {
	for _, port := range []string{"", "0", "-1", "65536", "8080/tcp"} {
		var info containerInfo
		info.Config.Labels = map[string]string{"webridge.worker.port": port}
		require.Empty(t, info.imagePort())
	}
}

func TestWSLCWMPF(t *testing.T) {
	image := containerInfo{ID: "test"}
	image.Config.Labels = map[string]string{
		"webridge.worker.port":   "23100",
		"webridge.wmpf.port":     "43827",
		"webridge.worker.config": workerConfigPath,
	}
	image.Config.Cmd = []string{"tini", "-g", "--", "sh", "-ec", `exec xvfb-run -f "$XAUTHORITY" worker`}
	w := wslc{apiKey: "private-key", wmpf: true, configPath: filepath.Join(t.TempDir(), "config.toml")}
	args, err := w.runArgs(Spec{InstanceID: "a", Environment: map[string]string{"MCP_TOKEN": "private token&=value", "MCP_HOST": "0.0.0.0"}}, image)
	require.NoError(t, err)
	require.NotContains(t, args, w.apiKey)
	require.NotContains(t, args, "--no-new-privs")
	for _, want := range []string{
		"SYS_PTRACE", "SETUID", "SETGID", "0:0",
		"/usr/local/bin/webridge-wmpf-boot", "2g",
		"127.0.0.1::43827",
	} {
		require.Contains(t, args, want)
	}
	require.NotContains(t, args, "WEBRIDGE_API_KEY")
	envIndex := slices.Index(args, "--env")
	require.GreaterOrEqual(t, envIndex, 0)
	require.Equal(t, []string{"--env", "MCP_HOST=0.0.0.0", "--env", "MCP_TOKEN=private token&=value"}, args[envIndex:envIndex+4])
	start := slices.Index(args, workerImage)
	require.GreaterOrEqual(t, start, 0)
	require.Equal(t, slices.Concat([]string{workerImage}, image.Config.Entrypoint, image.Config.Cmd), args[start:])
}

func TestWSLCWMPFImageRequired(t *testing.T) {
	image := containerInfo{ID: "test"}
	image.Config.Labels = map[string]string{"webridge.worker.port": "23100"}
	image.Config.Cmd = []string{"tini", "-g", "--", "worker"}
	w := wslc{apiKey: "private-key", wmpf: true}
	_, err := w.runArgs(Spec{InstanceID: "a"}, image)
	require.ErrorIs(t, err, ErrWMPFImageUnavailable)
}

func TestWMPFPort(t *testing.T) {
	data := `[{"Id":"abc","Name":"/webridge-a",
		"Config":{"Labels":{"webridge.instance":"a","webridge.wmpf.port":"43827"}},
		"State":{"Running":true,"StartedAt":"now"},
		"Ports":{"43827/tcp":[{"HostIp":"127.0.0.1","HostPort":"61234"}]}}]`
	state, err := (&wslc{}).parseInspect(data, "abc", Spec{InstanceID: "a"})
	require.NoError(t, err)
	require.Equal(t, uint16(61234), state.WMPFPort)
}

func TestWorkerConfigMount(t *testing.T) {
	w := wslc{configPath: filepath.Join(t.TempDir(), "with spaces,逗号", "config.toml")}
	image := containerInfo{ID: "test"}
	image.Config.Cmd = []string{"worker"}
	image.Config.Labels = map[string]string{"webridge.worker.port": "23100", "webridge.worker.config": workerConfigPath}
	args, err := w.runArgs(Spec{InstanceID: "a"}, image)
	require.NoError(t, err)
	i := slices.Index(args, "--mount")
	require.GreaterOrEqual(t, i, 0)
	fields, err := csv.NewReader(strings.NewReader(args[i+1])).Read()
	require.NoError(t, err)
	require.Equal(t, []string{"type=bind", "source=" + w.configPath, "target=" + workerConfigPath, "readonly"}, fields)
	delete(image.Config.Labels, "webridge.worker.config")
	_, err = w.runArgs(Spec{InstanceID: "a"}, image)
	require.ErrorIs(t, err, ErrImageUnavailable, "old images do not read mounted configuration")
}

func TestInspectWorkerConfigMount(t *testing.T) {
	w := wslc{configPath: filepath.Join(t.TempDir(), "config.toml")}
	for _, tc := range []struct {
		name, source, destination, kind string
		readWrite                       any
		valid                           bool
	}{
		{"read-only config", w.configPath, workerConfigPath, "bind", false, true},
		{"writable", w.configPath, workerConfigPath, "bind", true, false},
		{"unspecified permissions", w.configPath, workerConfigPath, "bind", nil, false},
		{"wrong source", filepath.Join(t.TempDir(), "config.toml"), workerConfigPath, "bind", false, false},
		{"wrong destination", w.configPath, "/etc/other.toml", "bind", false, false},
		{"volume", w.configPath, workerConfigPath, "volume", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mount := map[string]any{"Type": tc.kind, "Source": tc.source, "Destination": tc.destination, "ReadWrite": tc.readWrite}
			mounts, err := json.Marshal([]any{mount})
			require.NoError(t, err)
			data := fmt.Sprintf(`[{"Id":"abc","Name":"/webridge-a","Config":{"Labels":{"webridge.instance":"a","webridge.worker.config":"%s"}},"Mounts":%s}]`, workerConfigPath, mounts)
			_, err = w.parseInspect(data, "abc", Spec{InstanceID: "a"})
			if tc.valid {
				require.NoError(t, err)
				mounts, err = json.Marshal([]any{mount, mount})
				require.NoError(t, err)
				_, err = w.parseInspect(fmt.Sprintf(`[{"Id":"abc","Name":"/webridge-a","Config":{"Labels":{"webridge.instance":"a"}},"Mounts":%s}]`, mounts), "abc", Spec{InstanceID: "a"})
			}
			require.ErrorIs(t, err, ErrMismatch)
		})
	}
}
