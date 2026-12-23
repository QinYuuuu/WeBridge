package main

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/composite"
	"github.com/jezek/xgb/xproto"
)

// Bound the output PNG and the work needed for overlapping windows separately.
func previewBounds(layers []layer) image.Rectangle {
	var bounds image.Rectangle
	pixels := 0
	for _, l := range layers {
		bounds = bounds.Union(l.rect)
		if l.rect.Empty() || bounds.Dx() > 4096 || bounds.Dy() > 4096 || bounds.Dx()*bounds.Dy() > 4<<20 {
			return image.Rectangle{}
		}
		pixels += l.rect.Dx() * l.rect.Dy()
		if pixels > 16<<20 {
			return image.Rectangle{}
		}
	}
	return bounds
}

// Each request owns a short-lived X connection. Closing it releases all
// redirects and named pixmaps, including on error. Never read the root image.
func capturePNG(conn *xgb.Conn, layers []layer, bounds image.Rectangle) []byte {
	if xproto.Setup(conn).ImageByteOrder != xproto.ImageOrderLSBFirst || composite.Init(conn) != nil {
		return nil
	}
	if _, err := composite.QueryVersion(conn, 0, 4).Reply(); err != nil {
		return nil
	}
	canvas := image.NewRGBA(bounds)
	for _, l := range layers {
		if composite.RedirectWindowChecked(conn, l.id, composite.RedirectAutomatic).Check() != nil {
			return nil
		}
		pixmap, err := xproto.NewPixmapId(conn)
		if err != nil || composite.NameWindowPixmapChecked(conn, l.id, pixmap).Check() != nil {
			return nil
		}
		offset := int16(l.border)
		img, err := xproto.GetImage(conn, xproto.ImageFormatZPixmap, xproto.Drawable(pixmap),
			offset, offset, uint16(l.rect.Dx()), uint16(l.rect.Dy()), 0xffffffff).Reply()
		if err != nil || !drawWindow(canvas, l.rect, img.Depth, img.Data) {
			return nil
		}
	}
	return encodePNG(canvas)
}

// Xvfb returns little-endian BGRX or premultiplied BGRA, four bytes per pixel.
func drawWindow(canvas *image.RGBA, rect image.Rectangle, depth byte, pixels []byte) bool {
	if (depth != 24 && depth != 32) || len(pixels) != rect.Dx()*rect.Dy()*4 {
		return false
	}
	for i := 0; i < len(pixels); i += 4 {
		pixels[i], pixels[i+2] = pixels[i+2], pixels[i]
		if depth == 24 {
			pixels[i+3] = 255
		}
	}
	src := &image.RGBA{Pix: pixels, Stride: rect.Dx() * 4, Rect: rect}
	draw.Draw(canvas, rect, src, rect.Min, draw.Over)
	return true
}

func encodePNG(img *image.RGBA) []byte {
	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&buf, img); err != nil {
		return nil
	}
	return buf.Bytes()
}
