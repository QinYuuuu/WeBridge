package container

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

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
			state, err := parseInspect(data, "abc", spec)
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
			state, err := parseInspect(data, "abc", Spec{InstanceID: "a"})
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
