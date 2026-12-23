package main

import (
	"fmt"
	"os"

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
	s.Window = d.findWindow(conn)
	s.WindowReady = s.Window != nil
	if !capture || !s.WindowReady {
		return s, nil
	}
	frame := capturePNG(conn, *s.Window)
	// A login transition can replace or resize the window during capture.
	if next := d.findWindow(conn); next == nil || *next != *s.Window || !d.running() {
		s.Window, s.WindowReady = nil, false
		return s, nil
	}
	return s, frame
}

// Xvfb runs without a window manager. Only consider viewable root children
// and ask X-Resource for the owning connection's PID, not a window title.
func (d desktop) findWindow(conn *xgb.Conn) *window {
	root := xproto.Setup(conn).DefaultScreen(conn).Root
	tree, err := xproto.QueryTree(conn, root).Reply()
	if err != nil {
		return nil
	}
	var target *window
	for _, id := range tree.Children {
		attr, err := xproto.GetWindowAttributes(conn, id).Reply()
		if err != nil {
			return nil
		}
		if attr.MapState != xproto.MapStateViewable || attr.Class != xproto.WindowClassInputOutput {
			continue
		}
		class, err := xproto.GetProperty(conn, false, id, xproto.AtomWmClass, xproto.AtomString, 0, 64).Reply()
		if err != nil {
			return nil
		}
		if string(class.Value) != "wechat\x00wechat\x00" {
			continue
		}
		specs := []res.ClientIdSpec{{Client: uint32(id), Mask: res.ClientIdMaskLocalClientPID}}
		owner, err := res.QueryClientIds(conn, 1, specs).Reply()
		if err != nil || len(owner.Ids) != 1 || len(owner.Ids[0].Value) != 1 ||
			owner.Ids[0].Value[0] != uint32(d.pid) {
			return nil
		}
		geo, err := xproto.GetGeometry(conn, xproto.Drawable(id)).Reply()
		if err != nil || target != nil {
			return nil
		}
		target = &window{id: uint32(id), Width: geo.Width, Height: geo.Height}
	}
	return target
}
