package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Upstream Rectangle calculates in bottom-origin coordinates and flips the result,
// so vertical rounding mirrors: a top offset is (leftover - round(leftover/2)).
// The expectations below are hand-derived from upstream's formulas.

func TestCenterOffsetYMirrorsBottomOriginRounding(t *testing.T) {
	for _, tc := range []struct {
		name             string
		span, size, want float64
	}{
		{"even leftover", 800, 300, 250},                     // even leftover: no rounding
		{"odd leftover", 801, 300, 250},                      // 501: bottom offset round(250.5)=251, top 250
		{"odd leftover on a larger span", 1055, 950, 52},     // 105: bottom 53, top 52
		{"window taller than the span", 800, 1050, -125},     // -250
		{"window taller with odd overflow", 800, 1049, -124}, // -249: round(-124.5) = -125, top = -249+125
		{"fractional size", 1055, 527.5, 263.5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := centerOffsetY(tc.span, tc.size)
			assert.Equalf(t, tc.want, got, "centerOffsetY(%v, %v) = %v; want %v", tc.span, tc.size, got, tc.want)
		})
	}
}

func TestResizeOddStepHeightMovesTopByCeilAsUpstream(t *testing.T) {
	bounds := Rect{0, 0, 1000, 800}
	w := Rect{100, 100, 400, 300}
	for _, tc := range []struct {
		name, action string
		want         Rect
	}{
		// Upstream: height +25, bottom-origin y -= floor(25/2) = 12, so the bottom
		// edge moves 12 down and the top edge 13 up.
		{"larger-height 25", "larger-height", Rect{100, 87, 400, 325}},
		// Height -25, y -= floor(-12.5) = -13: bottom edge 13 up, top edge 12 down.
		{"smaller-height 25", "smaller-height", Rect{100, 112, 400, 275}},
		{"larger 25 grows both axes", "larger", Rect{88, 87, 425, 325}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := curtainResize(w, bounds, tc.action, 25, 30, .25, .25, 0, true, false)
			require.Equalf(t, tc.want, got, "%s = %+v; want %+v", tc.action, got, tc.want)
		})
	}
}

func TestCenterBeyondBothAxesIsAMaximizeForGaps(t *testing.T) {
	settings := gapSettings(10)
	big := Rect{-50, -50, 1200, 900}
	for _, action := range []string{"center", "center-prominently"} {
		{
			got, want := runGapAction(t, settings, twoGapDisplays[:1], big, action), (Rect{10, 10, 980, 780})
			assert.Equalf(t, want, got, "%s of an oversized window = %+v; want the gapped maximize %+v", action, got, want)
		}
	}
	// One axis exceeded is not a maximize: no gaps.
	wide := Rect{-50, 100, 1200, 300}
	{
		got, want := runGapAction(t, settings, twoGapDisplays[:1], wide, "center"), (Rect{0, 250, 1000, 300})
		assert.Equalf(t, want, got, "center of a too-wide window = %+v; want %+v", got, want)
	}
	// With applyGapsToMaximize off the oversized window gets no gap.
	settings.ApplyGapsToMaximize = false
	{
		got, want := runGapAction(t, settings, twoGapDisplays[:1], big, "center"), (Rect{0, 0, 1000, 800})
		assert.Equalf(t, want, got, "center with maximize gaps off = %+v; want %+v", got, want)
	}
}

func TestCenterProminentlyOddLeftoverFlipsRounding(t *testing.T) {
	// Visible 1001x801, window 400x300: leftover 601 x 501. Upstream y (bottom
	// origin) = round(250.5) + 0.25*801 - 0.25*300 = 251 + 125.25 = 376.25, so the
	// top edge sits at 801 - 376.25 - 300 = 124.75 from the top.
	d := mustAction("center-prominently")
	got := placeOn(Rect{0, 0, 400, 300}, Rect{0, 0, 1001, 801}, d)
	{
		want := (Rect{301, 124.75, 400, 300})
		require.Equalf(t, want, got, "center-prominently = %+v; want %+v", got, want)
	}
}
