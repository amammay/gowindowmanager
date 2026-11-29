package main

import (
	"fmt"
	"testing"
)

func TestGridRepeatSequences(t *testing.T) {
	negative := [2]Rect{{-1200, -900, 1200, 900}, {-900, -1200, 900, 1200}}
	for _, family := range []struct {
		name   string
		order  []string
		mode   SubsequentExecutionMode // for the per-request toggles
		start  Rect
		bounds [2]Rect // landscape, portrait
		wrap   bool
	}{
		{"eighth", []string{
			"top-left-eighth", "top-center-left-eighth", "top-center-right-eighth", "top-right-eighth",
			"bottom-left-eighth", "bottom-center-left-eighth", "bottom-center-right-eighth", "bottom-right-eighth",
		}, SubsequentResize, Rect{30, 30, 100, 100}, [2]Rect{{0, 0, 1200, 800}, {0, 0, 800, 1200}}, false},
		{"ninth", []string{
			"top-left-ninth", "top-center-ninth", "top-right-ninth",
			"middle-left-ninth", "middle-center-ninth", "middle-right-ninth",
			"bottom-left-ninth", "bottom-center-ninth", "bottom-right-ninth",
		}, SubsequentSwitchSides, Rect{-800, -700, 100, 100}, negative, true},
		{"twelfth", gridTwelfthRepeatOrder, SubsequentSwitchSides, Rect{-800, -700, 100, 100}, negative, true},
		{"sixteenth", gridSixteenthRepeatOrder, SubsequentSwitchSides, Rect{-800, -700, 100, 100}, negative, true},
	} {
		for orientation, bounds := range family.bounds {
			displays := screens(bounds)
			if family.wrap {
				t.Run(fmt.Sprintf("%s/full-wrap-orientation-%d", family.name, orientation), func(t *testing.T) {
					presses := len(family.order) + 1
					s, w := modeSession(t, SubsequentResize, family.start, presses, displays)
					layouts := make([]string, presses)
					for i := range layouts {
						layouts[i] = family.order[i%len(family.order)]
					}
					runLayouts(t, s, w, displays, repeatAction(family.order[0], presses), layouts)
				})
			}
			for i, requested := range family.order {
				t.Run(fmt.Sprintf("%s/orientation-%d/request-%s", family.name, orientation, requested), func(t *testing.T) {
					s, w := modeSession(t, family.mode, family.start, 2, displays)
					runLayouts(t, s, w, displays, []string{requested, requested}, []string{requested, family.order[(i+1)%len(family.order)]})
				})
			}
		}
	}
}

// gridCells lists count cells of a row-major grid, wrapping after cols*rows.
func gridCells(origin Rect, cols, rows, count int) []Rect {
	out := make([]Rect, count)
	for i := range out {
		cell := i % (cols * rows)
		out[i] = Rect{origin.X + float64(cell%cols)*origin.Width, origin.Y + float64(cell/cols)*origin.Height, origin.Width, origin.Height}
	}
	return out
}

func TestGridRepeatCoordinates(t *testing.T) {
	for _, tc := range []struct {
		name   string
		bounds Rect
		action string
		start  Rect
		want   []Rect
	}{
		{"eighth wraps through all cells", grid800, "top-left-eighth", Rect{30, 30, 100, 100}, gridCells(Rect{0, 0, 300, 400}, 4, 2, 9)},
		{"ninth portrait", Rect{-900, -1200, 900, 1200}, "top-left-ninth", Rect{-800, -700, 100, 100}, gridCells(Rect{-900, -1200, 300, 400}, 3, 3, 10)},
		{"twelfth portrait", Rect{-900, -1200, 900, 1200}, "top-left-twelfth", Rect{-800, -700, 100, 100}, gridCells(Rect{-900, -1200, 300, 300}, 3, 4, len(gridTwelfthRepeatOrder))},
		{"sixteenth portrait", Rect{-900, -1200, 900, 1200}, "top-left-sixteenth", Rect{-800, -700, 100, 100}, gridCells(Rect{-900, -1200, 225, 300}, 4, 4, len(gridSixteenthRepeatOrder))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, w := modeSession(t, SubsequentResize, tc.start, len(tc.want), screens(tc.bounds))
			runSequence(t, s, w, repeatAction(tc.action, len(tc.want)), tc.want)
		})
	}
}

// Only the final cell of each uneven-display walk is pinned.
func TestGridRepeatUnevenDisplayCoordinates(t *testing.T) {
	for _, tc := range []struct {
		name    string
		bounds  Rect
		action  string
		presses int
		want    Rect
	}{
		{"twelfth landscape right", Rect{0, 0, 1201, 902}, "top-left-twelfth", 4, Rect{900, 0, 300, 300}},
		{"twelfth landscape middle", Rect{0, 0, 1201, 902}, "top-left-twelfth", 5, Rect{0, 302, 300, 300}},
		{"twelfth portrait right", Rect{0, 0, 901, 1202}, "top-left-twelfth", 3, Rect{600, 0, 300, 300}},
		{"sixteenth lower right", Rect{0, 0, 1203, 902}, "top-left-sixteenth", 12, Rect{900, 452, 300, 225}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, w := modeSession(t, SubsequentResize, Rect{10, 10, 100, 100}, tc.presses, screens(tc.bounds))
			mustPerform(t, s, repeatAction(tc.action, tc.presses)...)
			wantFrame(t, w, tc.want)
		})
	}
}
