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
