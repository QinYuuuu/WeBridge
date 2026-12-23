package main

import (
	"image"
	"testing"

	"github.com/jezek/xgb"
	"github.com/stretchr/testify/require"
)

func TestLoginFromHints(t *testing.T) {
	hints := func(minW, minH, maxW, maxH uint32) []byte {
		data := make([]byte, 18*4)
		xgb.Put32(data, 0x373)
		for i, n := range []uint32{minW, minH, maxW, maxH} {
			xgb.Put32(data[(5+i)*4:], n)
		}
		return data
	}
	main := hints(438, 425, 1280, 720)
	login := hints(292, 396, 292, 396)
	missingMax := hints(438, 425, 1280, 720)
	xgb.Put32(missingMax, 1<<4)
	for _, tc := range []struct {
		name  string
		size  image.Point
		hints []byte
		want  string
	}{
		{"login window", image.Pt(292, 396), login, "LOGGED_OUT"},
		{"main window", image.Pt(917, 667), main, "LOGGED_IN"},
		{"resized main", image.Pt(438, 425), main, "LOGGED_IN"},
		{"utility", image.Pt(375, 38), hints(375, 38, 375, 38), "UNKNOWN"},
		{"other resizable window", image.Pt(917, 667), hints(320, 240, 1280, 720), "UNKNOWN"},
		{"stale geometry", image.Pt(292, 396), main, "UNKNOWN"},
		{"missing flag", image.Pt(917, 667), missingMax, "UNKNOWN"},
		{"truncated", image.Pt(917, 667), main[:35], "UNKNOWN"},
		{"missing", image.Pt(917, 667), nil, "UNKNOWN"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, loginFromHints(tc.size, tc.hints))
		})
	}
}

func TestLoginState(t *testing.T) {
	d := desktop{pid: 25}
	main := layer{id: 1, pid: d.pid}
	login := layer{id: 2, pid: d.pid}
	dialog := layer{id: 3, pid: d.pid}
	miniProgram := layer{id: 4, pid: 30}
	inspect := func(l layer) string {
		require.Equal(t, d.pid, l.pid)
		switch l {
		case main:
			return "LOGGED_IN"
		case login:
			return "LOGGED_OUT"
		}
		return "UNKNOWN"
	}
	require.Equal(t, "UNKNOWN", d.loginState(nil, inspect))
	require.Equal(t, "UNKNOWN", d.loginState([]layer{dialog, miniProgram}, inspect))
	require.Equal(t, "LOGGED_OUT", d.loginState([]layer{login, dialog}, inspect))
	require.Equal(t, "LOGGED_IN", d.loginState([]layer{main, dialog, miniProgram}, inspect))
	require.Equal(t, "UNKNOWN", d.loginState([]layer{login, main}, inspect))
	require.Equal(t, "UNKNOWN", d.loginState([]layer{main, login}, inspect))
}
