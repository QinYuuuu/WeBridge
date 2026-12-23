package container

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseInspect(t *testing.T) {
	spec := Spec{InstanceID: "a", Profile: "vol-a"}
	const data = `[{
 "Id":"ctr","Name":"/webridge-a",
 "Config":{"Labels":{"webridge.instance":"a","webridge.profile":"vol-a"}},
 "Mounts":[{"Name":"vol-a","Type":"volume","Destination":"/profile","ReadWrite":true}],
 "State":{"Running":true,"StartedAt":"boot","Health":{"Status":"healthy"}}
 }]`
	for _, tc := range []struct {
		name, from, to string
		wantErr        bool
	}{
		{"wslc", "ReadWrite", "ReadWrite", false},
		{"docker", "ReadWrite", "RW", false},
		{"different id", "ctr", "another", true},
		{"different name", "/webridge-a", "/webridge-b", true},
		{"different label", "webridge.instance", "other", true},
		{"different volume", `"Name":"vol-a"`, `"Name":"vol-b"`, true},
		{"read-only", "ReadWrite\":true", "ReadWrite\":false", true},
		{"invalid mount", "/profile", "/tmp", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, err := parseInspect(strings.Replace(data, tc.from, tc.to, 1), "ctr", spec)
			if tc.wantErr {
				require.ErrorIs(t, err, ErrMismatch)
				return
			}
			require.NoError(t, err)
			require.Equal(t, State{Exists: true, Running: true, Ready: true, BootID: "ctr@boot"}, state)
		})
	}
	pending, err := parseInspect(strings.Replace(data, "healthy", "starting", 1), "ctr", spec)
	require.NoError(t, err)
	require.True(t, pending.Starting)
	require.False(t, pending.Ready)
}
