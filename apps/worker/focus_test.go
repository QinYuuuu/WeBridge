package main

import (
	"image"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWindowDragPosition(t *testing.T) {
	// A 376x716 mini program on the 1280x720 virtual desktop.
	d := windowDrag{offset: image.Pt(120, 30), bounds: image.Rect(0, 0, 904, 4)}
	require.Equal(t, image.Pt(452, 2), d.position(572, 32))
	require.Equal(t, image.Pt(0, 0), d.position(0, 0))
	require.Equal(t, image.Pt(904, 4), d.position(1279, 719))
	require.Equal(t, image.Pt(10, 2), d.position(130, 32))

	// A wider-than-screen window can expose either side without leaving a gap.
	d.bounds = image.Rect(0, 0, -80, 0)
	require.Equal(t, image.Pt(-80, 0), d.position(0, 0))
	require.Equal(t, image.Pt(0, 0), d.position(1279, 719))
}
