package main

import (
	"math"
	"testing"

	"github.com/amammay/gowindowmanager/internal/coop"
)

// TestCooperativeConfiguredFramesMatchRepoPlacement checks that the configured
// frames of the cooperative planner, flipped into this repo's top-left space,
// equal the placements that the repo already makes for the same visible frame and
// split. The gap is zero, because the repo's placements have no gaps. The split is
// 30 percent on the left and top and 60 percent on the top, to test both axes.
// It lives here, not in internal/coop, because the repo placements are main's.
func TestCooperativeConfiguredFramesMatchRepoPlacement(t *testing.T) {
	const primaryTop = 900.0
	split := sideSplit{horizontal: 0.3, vertical: 0.6}
	cfg := coop.GeometryConfig{Split: split.coopSplit(), CornerAxis: coop.ExpansionHorizontal, SubsequentResizes: true}
	// The visible frames are in the repo's top-left space. A menu bar takes the
	// top 25 points of the first, and the second is a display offset from the origin.
	visibles := []Rect{
		{0, 25, 1440, 875},
		{100, 50, 1000, 700},
	}
	actions := []string{"left-half", "right-half", "top-half", "bottom-half",
		"top-left", "top-right", "bottom-left", "bottom-right"}
	window := Rect{10, 10, 100, 100}
	for _, visible := range visibles {
		yUp := coop.Flip(coop.Rect(visible), primaryTop)
		for _, action := range actions {
			got, ok := coop.ConfiguredActionFrame(cfg, action, yUp)
			if !ok {
				t.Fatalf("%s: no configured frame", action)
			}
			var want Rect
			if coop.IsCornerAction(action) {
				want = cornerSplitPlacement(window, visible, action, split)
			} else {
				want = halfSplitPlacement(window, visible, action, split)
			}
			flipped := Rect(coop.Flip(got, primaryTop))
			if math.Abs(flipped.X-want.X) > 1e-9 || math.Abs(flipped.Y-want.Y) > 1e-9 ||
				math.Abs(flipped.Width-want.Width) > 1e-9 || math.Abs(flipped.Height-want.Height) > 1e-9 {
				t.Errorf("repo cross-check %s = %+v, want %+v", action, flipped, want)
			}
		}
	}
}
