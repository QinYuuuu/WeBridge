package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWeChatWindowOwners(t *testing.T) {
	d := desktop{pid: 25}
	lookup := func(pid int) (string, int) {
		switch pid {
		case 30:
			return appExPath, 25
		case 31:
			return appExPath, 30
		case 40:
			return appExPath, 1
		case 41:
			return "/usr/bin/browser", 25
		case 42:
			return appExPath, 41
		}
		return "", 0
	}
	for _, pid := range []int{25, 30, 31} {
		require.True(t, d.owns(pid, lookup))
	}
	for _, pid := range []int{0, 1, 40, 41, 42, 99} {
		require.False(t, d.owns(pid, lookup))
	}
}

func TestPreviewBounds(t *testing.T) {
	main := layer{rect: image.Rect(181, 26, 1096, 693)}
	popup := layer{rect: image.Rect(347, 129, 931, 588)}
	require.Equal(t, main.rect, previewBounds([]layer{main, popup}))
	require.Empty(t, previewBounds(nil))
	require.Empty(t, previewBounds([]layer{main, {rect: image.Rect(-3100, 0, 0, 1)}}))
	full := layer{rect: image.Rect(0, 0, 2048, 2048)}
	require.Empty(t, previewBounds([]layer{full, {rect: image.Rect(2048, 0, 2049, 1)}}))
	require.Empty(t, previewBounds([]layer{full, full, full, full, full}))
}

func TestComposeWeChatWindows(t *testing.T) {
	main := image.Rect(-1, 10, 2, 11)
	popup := image.Rect(0, 10, 2, 11)
	browser := image.Rect(3, 10, 4, 11)
	canvas := image.NewRGBA(previewBounds([]layer{{rect: main}, {rect: popup}, {rect: browser}}))
	require.True(t, drawWindow(canvas, main, 24, []byte{1, 2, 3, 0, 4, 5, 6, 0, 7, 8, 9, 0}))
	require.True(t, drawWindow(canvas, popup, 32, []byte{0, 0, 0, 0, 10, 20, 30, 255}))
	require.True(t, drawWindow(canvas, browser, 24, []byte{11, 12, 13, 0}))
	img, err := png.Decode(bytes.NewReader(encodePNG(canvas)))
	require.NoError(t, err)
	require.Equal(t, image.Rect(0, 0, 5, 1), img.Bounds())
	want := []color.NRGBA{{3, 2, 1, 255}, {6, 5, 4, 255}, {30, 20, 10, 255}, {}, {13, 12, 11, 255}}
	for x, c := range want {
		require.Equal(t, c, color.NRGBAModel.Convert(img.At(x, 0)))
	}
	require.False(t, drawWindow(canvas, browser, 24, []byte{1, 2, 3}))
	require.False(t, drawWindow(canvas, browser, 16, []byte{1, 2, 3, 4}))
}
