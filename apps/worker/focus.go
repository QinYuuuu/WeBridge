package main

import (
	"image"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

// Xvfb has no window manager. The control session owns this passive grab
// so closing its connection also cancels any in-progress window drag.
func clickToFocus() (*xgb.Conn, error) {
	conn, err := xgb.NewConn()
	if err != nil {
		return nil, err
	}
	root := xproto.Setup(conn).DefaultScreen(conn).Root
	const events = xproto.EventMaskButtonPress | xproto.EventMaskButton1Motion | xproto.EventMaskButtonRelease
	if err := xproto.GrabButtonChecked(conn, false, root, events,
		xproto.GrabModeSync, xproto.GrabModeAsync, 0, 0, xproto.ButtonIndex1, xproto.ModMaskAny).Check(); err != nil {
		conn.Close()
		return nil, err
	}
	go func() {
		var drag *windowDrag
		for {
			event, err := conn.WaitForEvent()
			if event == nil && err == nil {
				return
			}
			switch e := event.(type) {
			case xproto.ButtonPressEvent:
				if e.Detail == xproto.ButtonIndex1 {
					drag = focusWindow(conn, e)
				}
			case xproto.MotionNotifyEvent:
				if drag != nil {
					drag.move(conn, e.RootX, e.RootY)
				}
			case xproto.ButtonReleaseEvent:
				if drag != nil && e.Detail == xproto.ButtonIndex1 {
					drag.move(conn, e.RootX, e.RootY)
					drag = nil
				}
			}
		}
	}()
	return conn, nil
}

func focusWindow(conn *xgb.Conn, click xproto.ButtonPressEvent) *windowDrag {
	// Replay normal clicks and drags to the application. For Alt+drag,
	// thaw the pointer but retain the grab until button release.
	mode := byte(xproto.AllowReplayPointer)
	defer func() { xproto.AllowEvents(conn, mode, click.Time) }()
	if click.Child == 0 {
		return nil
	}
	attr, err := xproto.GetWindowAttributes(conn, click.Child).Reply()
	if err != nil || attr.OverrideRedirect || attr.MapState != xproto.MapStateViewable || attr.Class != xproto.WindowClassInputOutput {
		return nil
	}
	// Menus and other non-focusable windows may explicitly decline input.
	hints, err := xproto.GetProperty(conn, false, click.Child, xproto.AtomWmHints, xproto.AtomWmHints, 0, 2).Reply()
	if err != nil || (hints.Format == 32 && len(hints.Value) >= 8 && xgb.Get32(hints.Value)&1 != 0 && xgb.Get32(hints.Value[4:]) == 0) {
		return nil
	}
	xproto.ConfigureWindow(conn, click.Child, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeAbove})
	xproto.SetInputFocus(conn, xproto.InputFocusPointerRoot, click.Child, click.Time)
	// Ignore Caps Lock and Num Lock, but preserve other app shortcuts.
	if click.State&^(xproto.ModMaskLock|xproto.ModMask2) != xproto.ModMask1 {
		return nil
	}
	mode = xproto.AllowAsyncPointer
	geo, err := xproto.GetGeometry(conn, xproto.Drawable(click.Child)).Reply()
	if err != nil {
		return nil
	}
	screen := xproto.Setup(conn).DefaultScreen(conn)
	border := 2 * int(geo.BorderWidth)
	return &windowDrag{
		window: click.Child,
		offset: image.Pt(int(click.RootX)-int(geo.X), int(click.RootY)-int(geo.Y)),
		// Canonicalize the limits so an oversized window can pan between its edges.
		bounds: image.Rect(0, 0, int(screen.WidthInPixels)-int(geo.Width)-border,
			int(screen.HeightInPixels)-int(geo.Height)-border),
	}
}

type windowDrag struct {
	window xproto.Window
	offset image.Point
	bounds image.Rectangle // Inclusive limits for the top-left corner.
}

func (d windowDrag) position(x, y int16) image.Point {
	p := image.Pt(int(x), int(y)).Sub(d.offset)
	return image.Pt(
		max(d.bounds.Min.X, min(p.X, d.bounds.Max.X)),
		max(d.bounds.Min.Y, min(p.Y, d.bounds.Max.Y)),
	)
}

func (d windowDrag) move(conn *xgb.Conn, x, y int16) {
	p := d.position(x, y)
	xproto.ConfigureWindow(conn, d.window, xproto.ConfigWindowX|xproto.ConfigWindowY,
		[]uint32{uint32(p.X), uint32(p.Y)})
}
