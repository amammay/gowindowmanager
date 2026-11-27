package main

import (
	"math"
	"testing"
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
		if !ok {
			t.Fatalf("%s: not an action", name)
		}
		return placeOn(screen, screen, d)
	}
	wholePixels := func(name string, r Rect) {
		t.Helper()
		for _, v := range []float64{r.X, r.Y, r.Width, r.Height} {
			if v != math.Round(v) {
				t.Errorf("%s = %+v has fractional geometry", name, r)
				return
			}
		}
	}
	near := func(what string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 1e-4 {
			t.Errorf("%s = %v, want %v", what, got, want)
		}
	}

	center := rect("center-third")
	wholePixels("center-third", center)
	first, last := rect("first-third"), rect("last-third")
	near("center third left edge", center.X, first.maxX())
	near("center third right edge", center.maxX(), last.X)

	twoThirds := rect("center-two-thirds")
	wholePixels("center-two-thirds", twoThirds)
	near("center two thirds right margin", screen.maxX()-twoThirds.maxX(), twoThirds.X-screen.X)

	middle := rect("middle-vertical-third")
	wholePixels("middle-vertical-third", middle)
	near("middle vertical third bottom margin", screen.maxY()-middle.maxY(), middle.Y-screen.Y)
}
