package container

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"webridge/apps/server/common/config"
)

func TestDockerNetworkArgs(t *testing.T) {
	image := dockerInfo{ID: "test"}
	image.Config.Cmd = []string{"worker"}
	image.Config.Labels = map[string]string{
		"webridge.worker.environment": "1",
		"webridge.worker.port":        "23100",
		"webridge.wmpf.port":          "43827",
	}
	spec := Spec{InstanceID: "a", Environment: map[string]string{"WEBRIDGE_API_KEY": "saved-key"}}
	for _, mode := range []string{"", "host", "internal"} {
		t.Run("mode="+mode, func(t *testing.T) {
			rt, err := NewRuntime(&config.Config{Runtime: "docker", Network: config.Network{Mode: mode, Name: "test_workers"}})
			require.NoError(t, err)
			args, err := rt.(*docker).runArgs(spec, image)
			require.NoError(t, err)
			if mode == "internal" {
				require.Contains(t, strings.Join(args, " "), "--network test_workers --label webridge.network=test_workers")
				require.NotContains(t, args, "--publish")
				require.NotContains(t, args, "--publish-all")
			} else {
				require.NotContains(t, args, "--network")
				require.Contains(t, strings.Join(args, " "), "--publish 127.0.0.1::23100 --publish 127.0.0.1::43827")
			}
		})
	}
}

func TestDockerInspectNetworks(t *testing.T) {
	const internal = `[{"Id":"abc","Name":"/webridge-a",
		"Config":{"Labels":{"webridge.instance":"a","webridge.network":"workers","webridge.worker.port":"23100","webridge.wmpf.port":"43827"}},
		"HostConfig":{"NetworkMode":"workers","PortBindings":{}},
		"NetworkSettings":{"Networks":{"workers":{"IPAddress":"172.20.0.3"}},"Ports":{"43827/tcp":null}},
		"State":{"Running":true,"StartedAt":"now","Health":{"Status":"healthy"}}}]`
	const host = `[{"Id":"abc","Name":"/webridge-a",
		"Config":{"Labels":{"webridge.instance":"a","webridge.worker.port":"23100","webridge.wmpf.port":"43827"}},
		"NetworkSettings":{"Networks":{"bridge":{"IPAddress":"172.17.0.3"}},"Ports":{
			"23100/tcp":[{"HostIp":"127.0.0.1","HostPort":"62151"}],
			"43827/tcp":[{"HostIp":"127.0.0.1","HostPort":"62152"}]}},
		"State":{"Running":true,"StartedAt":"now","Health":{"Status":"healthy"}}}]`
	spec := Spec{InstanceID: "a"}
	d := docker{network: "workers"}
	state, err := d.parseInspect(internal, "abc", spec)
	require.NoError(t, err)
	require.Equal(t, State{Exists: true, Running: true, Ready: true, BootID: "abc@now", InternalIP: netip.MustParseAddr("172.20.0.3"), WorkerPort: 23100, WMPFPort: 43827}, state)
	local := docker{}
	state, err = local.parseInspect(host, "abc", spec)
	require.NoError(t, err)
	require.Equal(t, State{Exists: true, Running: true, Ready: true, BootID: "abc@now", WorkerPort: 62151, WMPFPort: 62152}, state)
	_, err = local.parseInspect(internal, "abc", spec)
	require.ErrorIs(t, err, ErrMismatch)
	stopped := strings.Replace(internal, `"Running":true`, `"Running":false`, 1)
	state, err = d.parseInspect(stopped, "abc", spec)
	require.NoError(t, err)
	require.False(t, state.InternalIP.IsValid())
	require.Zero(t, state.WorkerPort)
	for _, data := range []string{
		host,
		strings.Replace(internal, "172.20.0.3", "127.0.0.1", 1),
		strings.Replace(internal, "172.20.0.3", "", 1),
		strings.Replace(internal, `"workers":{`, `"other":{`, 1),
		strings.Replace(internal, `"workers":{`, `"bridge":{},"workers":{`, 1),
		strings.Replace(internal, `"43827/tcp":null`, `"43827/tcp":[{"HostIp":"127.0.0.1","HostPort":"62152"}]`, 1),
		strings.Replace(stopped, `"PortBindings":{}`, `"PortBindings":{"23100/tcp":[{}]}`, 1),
	} {
		_, err := d.parseInspect(data, "abc", spec)
		require.ErrorIs(t, err, ErrMismatch)
	}
}
