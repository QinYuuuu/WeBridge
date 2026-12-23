package main

import (
	"image"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

// Only consider visible top-level windows owned by the original client.
// During a transition both the login and main windows can be present.
func (d desktop) loginState(layers []layer, inspect func(layer) string) string {
	state := "UNKNOWN"
	for _, l := range layers {
		if l.pid != d.pid {
			continue
		}
		candidate := inspect(l)
		if candidate == "UNKNOWN" {
			continue
		}
		if state != "UNKNOWN" {
			return "UNKNOWN"
		}
		state = candidate
	}
	return state
}

func windowLoginState(conn *xgb.Conn, l layer) string {
	// Both windows use the same class and title. Exclude transient dialogs
	// and bound the property reads. Never return or log window contents.
	parent, err := xproto.GetProperty(conn, false, l.id, xproto.AtomWmTransientFor, xproto.AtomAny, 0, 0).Reply()
	if err != nil || parent.Type != xproto.AtomNone {
		return "UNKNOWN"
	}
	read := func(key, typ xproto.Atom, format byte, words uint32) []byte {
		p, err := xproto.GetProperty(conn, false, l.id, key, typ, 0, words).Reply()
		if err != nil || p.Type != typ || p.Format != format || p.BytesAfter != 0 {
			return nil
		}
		return p.Value
	}
	class := read(xproto.AtomWmClass, xproto.AtomString, 8, 4)
	if string(class) != "wechat\x00wechat\x00" {
		return "UNKNOWN"
	}
	switch string(read(xproto.AtomWmName, xproto.AtomString, 8, 2)) {
	case "Weixin", "WeChat", "微信":
	default:
		return "UNKNOWN"
	}
	hints := read(xproto.AtomWmNormalHints, xproto.AtomWmSizeHints, 32, 18)
	return loginFromHints(l.rect.Size(), hints)
}

func loginFromHints(size image.Point, hints []byte) string {
	// ICCCM WM_SIZE_HINTS fields 5–8 are meaningful only with both flags.
	const minMax = 1<<4 | 1<<5
	if len(hints) < 9*4 || xgb.Get32(hints)&minMax != minMax {
		return "UNKNOWN"
	}
	minW, minH := xgb.Get32(hints[20:]), xgb.Get32(hints[24:])
	maxW, maxH := xgb.Get32(hints[28:]), xgb.Get32(hints[32:])
	// Linux WeChat 4.1.13.29 on our Xvfb display. Match the client's
	// declared constraints, not the current size of the combined preview.
	switch {
	case minW == 292 && minH == 396 && maxW == minW && maxH == minH && size == image.Pt(292, 396):
		return "LOGGED_OUT"
	case minW == 438 && minH == 425 && maxW > minW && maxH > minH &&
		size.X >= int(minW) && size.Y >= int(minH) && size.X <= int(maxW) && size.Y <= int(maxH):
		return "LOGGED_IN"
	default:
		return "UNKNOWN"
	}
}
