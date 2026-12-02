package main

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Hand-computed from Rectangle commit adbc8a0. Upstream works in bottom-origin
// coordinates; the expectations below are converted to this package's top-origin.

func TestVerticalBandsMatchUpstreamFormulas(t *testing.T) {
	// VerticalSixth/VerticalEighthCalculation: landscape bands split the width
	// at floor(width*k/n), portrait bands split the height at floor(height*k/n)
	// counted from the top.
	names := map[int][]string{
		6: {"first-vertical-sixth", "second-vertical-sixth", "third-vertical-sixth", "fourth-vertical-sixth", "fifth-vertical-sixth", "last-vertical-sixth"},
		8: {"first-vertical-eighth", "second-vertical-eighth", "third-vertical-eighth", "fourth-vertical-eighth", "fifth-vertical-eighth", "sixth-vertical-eighth", "seventh-vertical-eighth", "last-vertical-eighth"},
	}
	frames := []Rect{{0, 0, 1920, 1055}, {-11, 4, 1001, 1000}, {13, 9, 1366.5, 727.25}, {0, 0, 1055, 1920}, {7, 33, 1409, 2559}, {0, 0, 1000, 1000}}
	for n, list := range names {
		for k, name := range list {
			d, ok := LookupAction(name)
			require.Truef(t, ok, "%s missing", name)
			for _, f := range frames {
				var want Rect
				if f.Width > f.Height {
					l := math.Floor(f.Width * float64(k) / float64(n))
					r := math.Floor(f.Width * float64(k+1) / float64(n))
					want = Rect{f.X + l, f.Y, r - l, f.Height}
				} else {
					top := math.Floor(f.Height * float64(k) / float64(n))
					bot := math.Floor(f.Height * float64(k+1) / float64(n))
					want = Rect{f.X, f.Y + top, f.Width, bot - top}
				}
				{
					got := placeOn(Rect{}, f, d)
					assert.Equalf(t, want, got, "%s on %v = %v; want %v", name, f, got, want)
				}
			}
		}
	}
}

func TestCenterHalfMatchesUpstreamRounding(t *testing.T) {
	d, _ := LookupAction("center-half")
	for _, tc := range []struct {
		name        string
		frame, want Rect
	}{
		// landscape: width round(1001/2)=501 (half away from zero), x = round(500/2)+minX.
		{"landscape odd width", Rect{-11, 4, 1001, 1000}, Rect{239, 4, 501, 1000}},
		// 1366.5/2 = 683.25 -> 683; (1366.5-683)/2 = 341.75 -> 342; +13.
		{"landscape fractional width", Rect{13, 9, 1366.5, 727.25}, Rect{355, 9, 683, 727.25}},
		// portrait: height round(1003/2)=502; bottom offset round(501/2=250.5)=251, so top offset 1003-251-502=250.
		{"portrait odd height", Rect{0, 0, 1001, 1003}, Rect{0, 250, 1001, 502}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := placeOn(Rect{}, tc.frame, d)
			assert.Equalf(t, tc.want, got, "center-half on %v = %v; want %v", tc.frame, got, tc.want)
		})
	}
}

func TestMaximizeHeightKeepsWindowXAndWidth(t *testing.T) {
	d, _ := LookupAction("maximize-height")
	frame := Rect{0, 25, 1000, 775}
	for _, w := range []Rect{{100, 100, 400, 300}, {0, 50, 1000, 300}} {
		want := Rect{w.X, 25, w.Width, 775}
		{
			got := placeOn(w, frame, d)
			assert.Equalf(t, want, got, "maximize-height of %v = %v; want %v", w, got, want)
		}
	}
}

func TestChangeSizeMatchesUpstreamArithmetic(t *testing.T) {
	bounds := Rect{0, 0, 1000, 800}
	mid := Rect{100, 100, 400, 300}
	for _, tc := range []struct {
		name, action string
		w, want      Rect
	}{
		{"larger-width", "larger-width", mid, Rect{85, 100, 430, 300}},
		{"smaller-width", "smaller-width", mid, Rect{115, 100, 370, 300}},
		{"larger", "larger", mid, Rect{85, 85, 430, 330}},
		{"smaller", "smaller", mid, Rect{115, 115, 370, 270}},
		{"larger-height", "larger-height", mid, Rect{100, 85, 400, 330}},
		{"smaller-height", "smaller-height", mid, Rect{100, 115, 400, 270}},
		// Left-flush window keeps its left edge when widened (curtain).
		{"larger-width at left edge", "larger-width", Rect{0, 100, 400, 300}, Rect{0, 100, 430, 300}},
		// Top-flush window keeps its top edge when made taller; smaller-height skips the curtain.
		{"larger-height at top edge", "larger-height", Rect{100, 0, 400, 300}, Rect{100, 0, 400, 330}},
		{"smaller-height at top edge", "smaller-height", Rect{100, 0, 400, 300}, Rect{100, 15, 400, 270}},
		// A window against all four edges shrinks from the centre.
		{"smaller-width maximized", "smaller-width", bounds, Rect{15, 0, 970, 800}},
		{"smaller-height maximized", "smaller-height", bounds, Rect{0, 15, 1000, 770}},
		// Growing past the display clamps to its width.
		{"larger-width clamp", "larger-width", Rect{10, 100, 990, 300}, Rect{0, 100, 1000, 300}},
		// Result below the 25% minimum (250 wide) leaves the window as is.
		{"smaller-width too small", "smaller-width", Rect{100, 100, 260, 300}, Rect{100, 100, 260, 300}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := resizePlacement(tc.w, bounds, tc.action)
			require.Equalf(t, tc.want, got, "got %+v; want %+v", got, tc.want)
		})
	}
}

func TestHalveAndDoubleMatchUpstreamOffsets(t *testing.T) {
	bounds := Rect{0, 0, 1000, 800}
	// Upstream offsets the resized rect so the named edge stays put (top-origin here).
	big := Rect{300, 200, 600, 400}
	for action, want := range map[string]Rect{
		"halve-height-up":   {300, 200, 600, 200},
		"halve-height-down": {300, 400, 600, 200},
		"halve-width-left":  {300, 200, 300, 400},
		"halve-width-right": {600, 200, 300, 400},
	} {
		{
			got := halfDoublePlacement(big, bounds, action)
			assert.Equalf(t, want, got, "%s = %+v; want %+v", action, got, want)
		}
	}
	small := Rect{300, 300, 200, 200}
	for action, want := range map[string]Rect{
		"double-height-up":   {300, 100, 200, 400},
		"double-height-down": {300, 300, 200, 400},
		"double-width-left":  {100, 300, 400, 200},
		"double-width-right": {300, 300, 400, 200},
	} {
		{
			got := halfDoublePlacement(small, bounds, action)
			assert.Equalf(t, want, got, "%s = %+v; want %+v", action, got, want)
		}
	}
	// Halving below 25% of the display (250 wide) is rejected.
	tiny := Rect{100, 100, 400, 210}
	{
		got := halfDoublePlacement(tiny, bounds, "halve-width-left")
		assert.Equalf(t, tiny, got, "too-small halve = %+v; want unchanged", got)
	}
}

func TestDirectionalMovesMatchUpstreamCentering(t *testing.T) {
	frame := Rect{0, 0, 1000, 801}
	w := Rect{100, 100, 400, 300}
	// MoveLeftRight/MoveUpDownCalculation: pin to the named edge, centre on the
	// other axis. 801-300 = 501: bottom offset round(250.5)=251, top offset 250.
	for action, want := range map[string]Rect{
		"move-left":  {0, 250, 400, 300},
		"move-right": {600, 250, 400, 300},
		"move-up":    {300, 0, 400, 300},
		"move-down":  {300, 501, 400, 300},
	} {
		d, _ := LookupAction(action)
		{
			got := placeOn(w, frame, d)
			assert.Equalf(t, want, got, "%s = %+v; want %+v", action, got, want)
		}
	}
	// A window as tall as the display fills it (params.window.rect.height >= height).
	d, _ := LookupAction("move-left")
	tall := Rect{100, 0, 400, 801}
	{
		got, want := placeOn(tall, frame, d), (Rect{0, 0, 400, 801})
		assert.Equalf(t, want, got, "full-height move-left = %+v; want %+v", got, want)
	}
}
