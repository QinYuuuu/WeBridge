package main

import (
	"fmt"
	"image"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/res"
	"github.com/jezek/xgb/xproto"
)

type desktop struct{ pid int }

func (d desktop) running() bool {
	path, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", d.pid))
	return err == nil && path == wechatPath
}

func (d desktop) healthy() bool {
	conn, err := xgb.NewConn()
	if err != nil {
		return false
	}
	defer conn.Close()
	return d.running()
}

func (d desktop) observe(capture bool) (status, []byte) {
	s := status{ProcessRunning: d.running(), LoginState: "UNKNOWN"}
	conn, err := xgb.NewConn()
	if err != nil {
		return s, nil
	}
	defer conn.Close()
	s.DisplayReady = true
	if !s.ProcessRunning || res.Init(conn) != nil {
		return s, nil
	}
	if _, err := res.QueryVersion(conn, 1, 2).Reply(); err != nil {
		return s, nil
	}
	layers := d.windows(conn)
	bounds := previewBounds(layers)
	if bounds.Empty() {
		return s, nil
	}
	s.Window = &window{Width: uint16(bounds.Dx()), Height: uint16(bounds.Dy())}
	s.WindowReady = true
	var frame []byte
	if capture {
		frame = capturePNG(conn, layers, bounds)
	} else {
		s.LoginState = d.loginState(layers, func(l layer) string { return windowLoginState(conn, l) })
	}
	// Discard observations spanning a window switch or process exit.
	if !slices.Equal(layers, d.windows(conn)) || !d.running() {
		s.Window, s.WindowReady, s.LoginState = nil, false, "UNKNOWN"
		return s, nil
	}
	return s, frame
}

type layer struct {
	id     xproto.Window
	pid    int
	rect   image.Rectangle
	border uint16
}

// QueryTree lists root children from bottom to top. Xvfb has no window
// manager, so each top-level client window is a direct root child.
func (d desktop) windows(conn *xgb.Conn) []layer {
	screen := xproto.Setup(conn).DefaultScreen(conn)
	display := image.Rect(0, 0, int(screen.WidthInPixels), int(screen.HeightInPixels))
	tree, err := xproto.QueryTree(conn, screen.Root).Reply()
	if err != nil {
		return nil
	}
	var layers []layer
	for _, id := range tree.Children {
		attr, err := xproto.GetWindowAttributes(conn, id).Reply()
		if err != nil {
			return nil
		}
		if attr.MapState != xproto.MapStateViewable || attr.Class != xproto.WindowClassInputOutput {
			continue
		}
		specs := []res.ClientIdSpec{{Client: uint32(id), Mask: res.ClientIdMaskLocalClientPID}}
		owner, err := res.QueryClientIds(conn, 1, specs).Reply()
		if err != nil || len(owner.Ids) != 1 || len(owner.Ids[0].Value) != 1 {
			return nil
		}
		pid := int(owner.Ids[0].Value[0])
		if !d.owns(pid, processInfo) {
			continue
		}
		geo, err := xproto.GetGeometry(conn, xproto.Drawable(id)).Reply()
		if err != nil {
			return nil
		}
		x, y := int(geo.X)+int(geo.BorderWidth), int(geo.Y)+int(geo.BorderWidth)
		rect := image.Rect(x, y, x+int(geo.Width), y+int(geo.Height))
		if rect.Overlaps(display) {
			layers = append(layers, layer{id: id, pid: pid, rect: rect, border: geo.BorderWidth})
		}
	}
	return layers
}

const appExPath = "/opt/wechat/RadiumWMPF/runtime/WeChatAppEx"

// Mini programs and browser windows may use their own X connection and
// WM_CLASS. Require both a bundled executable and a chain to this client.
func (d desktop) owns(pid int, lookup func(int) (string, int)) bool {
	for depth := 0; pid > 1 && depth < 16; depth++ {
		if pid == d.pid {
			return true
		}
		path, parent := lookup(pid)
		switch path {
		case appExPath, wechatPath, "/opt/wechat/wxutility":
			pid = parent
		default:
			return false
		}
	}
	return false
}

func processInfo(pid int) (string, int) {
	base := fmt.Sprintf("/proc/%d/", pid)
	path, err := os.Readlink(base + "exe")
	if err != nil {
		return "", 0
	}
	data, err := os.ReadFile(base + "status")
	if err != nil {
		return "", 0
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if value, ok := strings.CutPrefix(line, "PPid:"); ok {
			parent, _ := strconv.Atoi(strings.TrimSpace(value))
			return path, parent
		}
	}
	return "", 0
}
