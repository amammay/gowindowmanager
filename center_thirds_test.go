package main

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCenterThirdsRect ports upstream's CenterThirdsRectTests (#1961): on a
// frame whose sides are not multiples of 3, the center third, center two
// thirds and middle vertical third land on whole pixels, the center third
// tiles with the first and last thirds, and the centered ones are centered.
func TestCenterThirdsRect(t *testing.T) {
	screen := Rect{Width: 1000, Height: 800}
	rect := func(name string) Rect {
		t.Helper()
		d, ok := LookupAction(name)
		require.Truef(t, ok, "%s: not an action", name)
		return placeOn(screen, screen, d)
	}
	wholePixels := func(name string, r Rect) {
		t.Helper()
		for _, v := range []float64{r.X, r.Y, r.Width, r.Height} {
			if v != math.Round(v) {
				assert.Failf(t, "test failure", "%s = %+v has fractional geometry", name, r)
				return
			}
		}
	}
	near := func(what string, got, want float64) {
		t.Helper()
		assert.LessOrEqualf(t, math.Abs(got-want), 1e-4, "%s = %v, want %v", what, got, want)
	}

	center := rect("center-third")
	wholePixels("center-third", center)
	first, last := rect("first-third"), rect("last-third")
	near("center third left edge", center.X, first.EndX())
	near("center third right edge", center.EndX(), last.X)

	twoThirds := rect("center-two-thirds")
	wholePixels("center-two-thirds", twoThirds)
	near("center two thirds right margin", screen.EndX()-twoThirds.EndX(), twoThirds.X-screen.X)

	middle := rect("middle-vertical-third")
	wholePixels("middle-vertical-third", middle)
	near("middle vertical third bottom margin", screen.EndY()-middle.EndY(), middle.Y-screen.Y)
}
