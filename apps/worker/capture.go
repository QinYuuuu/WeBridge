package main

import (
	"bytes"
	"image"
	"image/png"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/composite"
	"github.com/jezek/xgb/xproto"
)

// Each request owns a short-lived X connection. Closing it releases both
// the automatic redirect and the named pixmap, including on error.
func capturePNG(conn *xgb.Conn, target window) []byte {
	if target.Width > 4096 || target.Height > 4096 || int(target.Width)*int(target.Height) > 4<<20 {
		return nil
	}
	if composite.Init(conn) != nil {
		return nil
	}
	if _, err := composite.QueryVersion(conn, 0, 4).Reply(); err != nil {
		return nil
	}
	id := xproto.Window(target.id)
	if composite.RedirectWindowChecked(conn, id, composite.RedirectAutomatic).Check() != nil {
		return nil
	}
	pixmap, err := xproto.NewPixmapId(conn)
	if err != nil || composite.NameWindowPixmapChecked(conn, id, pixmap).Check() != nil {
		return nil
	}
	img, err := xproto.GetImage(conn, xproto.ImageFormatZPixmap, xproto.Drawable(pixmap),
		0, 0, target.Width, target.Height, 0xffffffff).Reply()
	if err != nil || (img.Depth != 24 && img.Depth != 32) || xproto.Setup(conn).ImageByteOrder != xproto.ImageOrderLSBFirst {
		return nil
	}
	return encodePNG(int(target.Width), int(target.Height), img.Data)
}

// The image's little-endian TrueColor Xvfb uses 32 bits per pixel.
func encodePNG(width, height int, pixels []byte) []byte {
	if width <= 0 || height <= 0 || len(pixels) != width*height*4 {
		return nil
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for i := 0; i < len(pixels); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = pixels[i+2], pixels[i+1], pixels[i], 255
	}
	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&buf, img); err != nil {
		return nil
	}
	return buf.Bytes()
}
