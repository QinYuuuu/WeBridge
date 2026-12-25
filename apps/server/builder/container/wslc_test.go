package container

import (
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"webridge/apps/server/common/config"
)

func TestWSLCHostProxy(t *testing.T) {
	rt, err := NewRuntime(&config.Config{Runtime: "wslc", Network: config.Network{Mode: "internal"}})
	require.ErrorContains(t, err, "WSLC only supports")
	require.Nil(t, rt)

	image := wslcInfo{ID: "test"}
	image.Config.Cmd = []string{"worker"}
	image.Config.Labels = map[string]string{
		"webridge.worker.environment": "1",
		"webridge.worker.port":        "23100",
		"webridge.wmpf.port":          "43827",
	}
	spec := Spec{InstanceID: "a", Environment: map[string]string{"WEBRIDGE_API_KEY": "key"}}
	w := wslc{}
	args, err := w.runArgs(spec, image)
	require.NoError(t, err)
	require.NotContains(t, args, "NET_ADMIN")
	spec.Environment["WEBRIDGE_PROXY_URL"] = "socks5://proxy:1080"
	_, err = w.runArgs(spec, image)
	require.ErrorIs(t, err, ErrImageUnavailable)
	image.Config.Labels["webridge.worker.proxy"] = "1"
	args, err = w.runArgs(spec, image)
	require.NoError(t, err)
	require.Contains(t, args, "NET_ADMIN")
	require.Contains(t, args, "WEBRIDGE_PROXY_URL=socks5://proxy:1080")
	require.NotContains(t, args, "--network")
	require.Contains(t, args, "127.0.0.1::23100")
	require.Contains(t, args, "127.0.0.1::43827")

	spec.Environment["WEBRIDGE_PROXY_CA_DER"] = "YWJj"
	dockerImage := dockerInfo{ID: "test"}
	dockerImage.Config.Cmd = image.Config.Cmd
	dockerImage.Config.Labels = image.Config.Labels
	for _, run := range []func() ([]string, error){
		func() ([]string, error) { return w.runArgs(spec, image) },
		func() ([]string, error) { return (&docker{}).runArgs(spec, dockerImage) },
	} {
		delete(image.Config.Labels, "webridge.worker.proxy-ca")
		_, err = run()
		require.ErrorIs(t, err, ErrImageUnavailable)
		image.Config.Labels["webridge.worker.proxy-ca"] = "1"
		args, err = run()
		require.NoError(t, err)
		require.Contains(t, args, "WEBRIDGE_PROXY_CA_DER=YWJj")
	}
}

func TestWSLCAppExSandbox(t *testing.T) {
	image := wslcInfo{ID: "test"}
	image.Config.Labels = map[string]string{"webridge.worker.port": "23100", "webridge.worker.environment": "1"}
	w := wslc{}
	image.Config.Labels["webridge.worker.environment"] = "1"
	image.Config.Labels["webridge.wmpf.port"] = "43827"
	spec := Spec{InstanceID: "a", Environment: map[string]string{"WEBRIDGE_API_KEY": "saved-key"}}
	_, err := w.runArgs(spec, image)
	require.ErrorIs(t, err, ErrImageUnavailable)

	image.Config.Cmd = []string{"sh", "-ec", `exec xvfb-run -f "$XAUTHORITY" worker`}
	for _, entrypoint := range [][]string{nil, {"tini", "-g", "--"}} {
		image.Config.Entrypoint = entrypoint
		args, err := w.runArgs(spec, image)
		require.NoError(t, err)
		require.NotContains(t, args, "--mount")
		require.NotContains(t, args, "--no-sandbox")
		start := slices.Index(args, "--cap-drop")
		require.GreaterOrEqual(t, start, 0)
		require.Equal(t, slices.Concat([]string{
			"--cap-drop", "ALL", "--cap-add", "SYS_ADMIN", "--cap-add", "SYS_CHROOT",
			"--cap-add", "SYS_PTRACE", "--cap-add", "SETUID", "--cap-add", "SETGID",
			"--user", "0:0", "--entrypoint", "/usr/local/bin/webridge-wmpf-boot",
			"--publish", "127.0.0.1::23100",
			"--publish", "127.0.0.1::43827", workerImage,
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
		var info wslcInfo
		info.Config.Labels = map[string]string{"webridge.worker.port": port}
		require.Empty(t, info.imagePort())
	}
}

func TestWSLCWMPF(t *testing.T) {
	image := wslcInfo{ID: "test"}
	image.Config.Labels = map[string]string{
		"webridge.worker.port":        "23100",
		"webridge.wmpf.port":          "43827",
		"webridge.worker.environment": "1",
	}
	image.Config.Cmd = []string{"tini", "-g", "--", "sh", "-ec", `exec xvfb-run -f "$XAUTHORITY" worker`}
	w := wslc{}
	args, err := w.runArgs(Spec{InstanceID: "a", Environment: map[string]string{"MCP_TOKEN": "private token&=value", "MCP_HOST": "0.0.0.0", "WEBRIDGE_API_KEY": "saved-api-key"}}, image)
	require.NoError(t, err)
	require.NotContains(t, args, "--mount")
	require.NotContains(t, args, "--no-new-privs")
	for _, want := range []string{
		"SYS_PTRACE", "SETUID", "SETGID", "0:0",
		"/usr/local/bin/webridge-wmpf-boot", "2g",
		"127.0.0.1::43827",
	} {
		require.Contains(t, args, want)
	}
	require.Contains(t, args, "WEBRIDGE_API_KEY=saved-api-key")
	require.Contains(t, args, "127.0.0.1::23100")
	envIndex := slices.Index(args, "--env")
	require.GreaterOrEqual(t, envIndex, 0)
	require.Equal(t, []string{"--env", "MCP_HOST=0.0.0.0", "--env", "MCP_TOKEN=private token&=value"}, args[envIndex:envIndex+4])
	start := slices.Index(args, workerImage)
	require.GreaterOrEqual(t, start, 0)
	require.Equal(t, slices.Concat([]string{workerImage}, image.Config.Entrypoint, image.Config.Cmd), args[start:])
	delete(image.Config.Labels, "webridge.worker.environment")
	_, err = w.runArgs(Spec{InstanceID: "a"}, image)
	require.ErrorIs(t, err, ErrImageUnavailable)
}

func TestWSLCWMPFImageRequired(t *testing.T) {
	image := wslcInfo{ID: "test"}
	image.Config.Labels = map[string]string{"webridge.worker.port": "23100", "webridge.worker.environment": "1"}
	image.Config.Cmd = []string{"tini", "-g", "--", "worker"}
	w := wslc{}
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
