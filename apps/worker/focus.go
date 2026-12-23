package main

import (
	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

// Xvfb has no window manager to transfer keyboard focus on click. While a
// user controls this display, focus the clicked top-level window and replay
// the original button event so normal clicks and drags still reach the app.
func clickToFocus() (*xgb.Conn, error) {
	conn, err := xgb.NewConn()
	if err != nil {
		return nil, err
	}
	root := xproto.Setup(conn).DefaultScreen(conn).Root
	if err := xproto.GrabButtonChecked(conn, false, root, xproto.EventMaskButtonPress,
		xproto.GrabModeSync, xproto.GrabModeAsync, 0, 0, xproto.ButtonIndex1, xproto.ModMaskAny).Check(); err != nil {
		conn.Close()
		return nil, err
	}
	go func() {
		for {
			event, err := conn.WaitForEvent()
			if event == nil && err == nil {
				return
			}
			if click, ok := event.(xproto.ButtonPressEvent); ok {
				focusWindow(conn, click)
			}
		}
	}()
	return conn, nil
}

func focusWindow(conn *xgb.Conn, click xproto.ButtonPressEvent) {
	defer xproto.AllowEvents(conn, xproto.AllowReplayPointer, click.Time)
	if click.Child == 0 {
		return
	}
	attr, err := xproto.GetWindowAttributes(conn, click.Child).Reply()
	if err != nil || attr.OverrideRedirect || attr.MapState != xproto.MapStateViewable || attr.Class != xproto.WindowClassInputOutput {
		return
	}
	// Menus and other non-focusable windows may explicitly decline input.
	hints, err := xproto.GetProperty(conn, false, click.Child, xproto.AtomWmHints, xproto.AtomWmHints, 0, 2).Reply()
	if err != nil || (hints.Format == 32 && len(hints.Value) >= 8 && xgb.Get32(hints.Value)&1 != 0 && xgb.Get32(hints.Value[4:]) == 0) {
		return
	}
	xproto.SetInputFocus(conn, xproto.InputFocusPointerRoot, click.Child, click.Time)
}
