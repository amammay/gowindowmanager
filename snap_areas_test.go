package main

import (
	"reflect"
	"testing"
)

// snapTestOpts returns the defaults with the given short-edge options ignored.
func snapTestOpts(ignored ...snapAreaOption) snapAreaOptions {
	o := defaultSnapAreaOptions()
	for _, i := range ignored {
		o.Ignored |= i
	}
	return o
}

// snapEdge runs edge detection with the default insets and corner size.
func snapEdge(p snapPoint, frame snapFrame, screens []snapFrame, early float64) (directional, bool) {
	d := defaultSnapAreaOptions()
	return snapEdgeDirection(p, frame, screens, snapInsets{Top: d.MarginTop, Bottom: d.MarginBottom, Left: d.MarginLeft, Right: d.MarginRight}, d.CornerSize, early)
}

func TestSnapEdgeDetectionRegions(t *testing.T) {
	frame := snapFrame{0, 0, 1000, 800}
	tests := []struct {
		name string
		p    snapPoint
		want directional
		ok   bool
	}{
		{"bottom-left corner", snapPoint{10, 10}, dirBottomLeft, true},
		{"top-left corner", snapPoint{10, 790}, dirTopLeft, true},
		{"top-right corner", snapPoint{990, 790}, dirTopRight, true},
		{"bottom-right corner", snapPoint{990, 10}, dirBottomRight, true},
		{"left edge", snapPoint{2, 400}, dirLeft, true},
		{"right edge", snapPoint{998, 400}, dirRight, true},
		{"top edge", snapPoint{500, 798}, dirTop, true},
		{"bottom edge", snapPoint{500, 2}, dirBottom, true},
		{"beside the corner square but not in the edge", snapPoint{30, 790}, 0, false},
		{"max x is inside", snapPoint{1000, 400}, dirRight, true},
		{"max y is inside", snapPoint{500, 800}, dirTop, true},
		{"max corner is inside", snapPoint{1000, 800}, dirTopRight, true},
		{"origin is inside", snapPoint{0, 0}, dirBottomLeft, true},
		{"left of frame", snapPoint{-0.5, 400}, 0, false},
		{"above frame", snapPoint{500, 800.5}, 0, false},
		{"right of frame", snapPoint{1000.5, 400}, 0, false},
		{"center", snapPoint{500, 400}, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := snapEdge(tt.p, frame, []snapFrame{frame}, 0)
			if got != tt.want || ok != tt.ok {
				t.Errorf("snapEdge(%v) = (%v, %v), want (%v, %v)", tt.p, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestSnapEdgeDetectionEarlyDistance(t *testing.T) {
	frame := snapFrame{0, 0, 1000, 800}
	tests := []struct {
		name    string
		screens []snapFrame
		p       snapPoint
		early   float64
		want    directional
		ok      bool
	}{
		{"lone display, inside early distance", []snapFrame{frame}, snapPoint{980, 400}, 30, dirRight, true},
		{"lone display, bottom inside early distance", []snapFrame{frame}, snapPoint{500, 20}, 30, dirBottom, true},
		{"lone display, outside early distance", []snapFrame{frame}, snapPoint{500, 40}, 30, 0, false},
		{"center is never a candidate", []snapFrame{frame}, snapPoint{500, 400}, 30, 0, false},
		{"corner wins over early distance", []snapFrame{frame}, snapPoint{10, 790}, 30, dirTopLeft, true},
		{"shared right edge keeps its margin", []snapFrame{frame, {1000, 0, 1000, 800}}, snapPoint{980, 400}, 30, 0, false},
		{"shared right edge still snaps at the margin", []snapFrame{frame, {1000, 0, 1000, 800}}, snapPoint{998, 400}, 30, dirRight, true},
		{"neighbor one point away still shares", []snapFrame{frame, {1001, 0, 1000, 800}}, snapPoint{980, 400}, 30, 0, false},
		{"shorter neighbor, point beside it is unshared", []snapFrame{frame, {1000, 200, 1000, 400}}, snapPoint{980, 700}, 30, dirRight, true},
		{"shorter neighbor, point beside it shares", []snapFrame{frame, {1000, 200, 1000, 400}}, snapPoint{980, 400}, 30, 0, false},
		{"neighbor above shares the top edge", []snapFrame{frame, {0, 800, 1000, 800}}, snapPoint{500, 780}, 30, 0, false},
		{"neighbor above narrower than point is unshared", []snapFrame{frame, {0, 800, 400, 800}}, snapPoint{800, 780}, 30, dirTop, true},
		{"no neighbor above uses early distance", []snapFrame{frame}, snapPoint{500, 780}, 30, dirTop, true},
		{"neighbor below shares the bottom edge", []snapFrame{frame, {0, -800, 1000, 800}}, snapPoint{500, 20}, 30, 0, false},
		// An unshared edge takes the early distance even when it is below the margin.
		{"early distance below margin replaces it when unshared", []snapFrame{frame}, snapPoint{500, 2}, 1, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := snapEdge(tt.p, frame, tt.screens, tt.early)
			if got != tt.want || ok != tt.ok {
				t.Errorf("snapEdge(%v, early %v) = (%v, %v), want (%v, %v)", tt.p, tt.early, got, ok, tt.want, tt.ok)
			}
		})
	}
}

// resolveCompound runs one calculation for a single screen and returns the
// action name, or "" when the calculation returns nil.
func resolveCompound(c compoundSnapArea, frame snapFrame, loc snapPoint, prior string, opts snapAreaOptions) string {
	var p *snapArea
	if prior != "" {
		p = &snapArea{Action: prior}
	}
	got := c.snapArea(snapCalc{loc: loc, screen: 0, frame: frame, dir: dirTop, prior: p, opts: opts})
	if got == nil {
		return ""
	}
	return got.Action
}

type compoundCase struct {
	name  string
	loc   snapPoint
	prior string
	want  string
}

func runCompoundCases(t *testing.T, c compoundSnapArea, frame snapFrame, opts snapAreaOptions, tests []compoundCase) {
	t.Helper()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveCompound(c, frame, tt.loc, tt.prior, opts); got != tt.want {
				t.Errorf("loc %v prior %q = %q, want %q", tt.loc, tt.prior, got, tt.want)
			}
		})
	}
}

func TestThirdsCompound(t *testing.T) {
	// Width 900: thirds are 300 wide, and the middle third runs from 300 to 600.
	runCompoundCases(t, compoundThirds, snapFrame{0, 0, 900, 600}, snapTestOpts(), []compoundCase{
		{"first third", snapPoint{100, 300}, "", actFirstThird},
		{"first third boundary", snapPoint{300, 300}, "", actFirstThird},
		{"center without prior", snapPoint{301, 300}, "", actCenterThird},
		{"first third grows to two thirds", snapPoint{450, 300}, actFirstThird, actFirstTwoThirds},
		{"two thirds stays two thirds", snapPoint{450, 300}, actFirstTwoThirds, actFirstTwoThirds},
		{"last third grows to last two thirds", snapPoint{450, 300}, actLastThird, actLastTwoThirds},
		{"last two thirds stays", snapPoint{450, 300}, actLastTwoThirds, actLastTwoThirds},
		{"center stays center", snapPoint{450, 300}, actCenterThird, actCenterThird},
		{"other prior is center", snapPoint{450, 300}, actTopLeft, actCenterThird},
		{"middle boundary keeps prior", snapPoint{600, 300}, actFirstThird, actFirstTwoThirds},
		{"past middle is last third", snapPoint{601, 300}, "", actLastThird},
		{"prior ignored outside middle", snapPoint{800, 300}, actFirstThird, actLastThird},
	})
}

func TestPortraitThirdsSideCompound(t *testing.T) {
	// Portrait 600 x 900: thirds are 300 high. Short edges are 145 with 5-point margins,
	// so the bottom half applies at y <= 150 and the top half at y >= 750.
	frame := snapFrame{0, 0, 600, 900}
	runCompoundCases(t, compoundPortraitThirdsSide, frame, snapTestOpts(), []compoundCase{
		{"bottom short edge, left", snapPoint{100, 2}, "", actBottomHalf},
		{"bottom short edge, right", snapPoint{500, 2}, "", actBottomHalf},
		{"bottom short boundary", snapPoint{100, 150}, "", actBottomHalf},
		{"last third", snapPoint{100, 200}, "", actLastThird},
		{"last third boundary", snapPoint{100, 300}, "", actLastThird},
		{"center without prior", snapPoint{100, 301}, "", actCenterThird},
		{"center boundary keeps prior", snapPoint{100, 600}, actFirstThird, actFirstTwoThirds},
		{"center grows last third", snapPoint{100, 450}, actLastThird, actLastTwoThirds},
		{"center stays center", snapPoint{100, 450}, actCenterThird, actCenterThird},
		{"top short edge, left", snapPoint{100, 897}, "", actTopHalf},
		{"top short edge, right", snapPoint{500, 897}, "", actTopHalf},
		{"top short boundary", snapPoint{100, 750}, "", actTopHalf},
		{"first third above middle", snapPoint{100, 700}, "", actFirstThird},
	})
	t.Run("ignored bottom-left short edge falls to last third", func(t *testing.T) {
		runCompoundCases(t, compoundPortraitThirdsSide, frame, snapTestOpts(snapOptBottomLeftShort), []compoundCase{
			{"left side", snapPoint{100, 2}, "", actLastThird},
			{"right side still snaps", snapPoint{500, 2}, "", actBottomHalf},
		})
	})
	t.Run("ignored bottom-right short edge falls to last third", func(t *testing.T) {
		runCompoundCases(t, compoundPortraitThirdsSide, frame, snapTestOpts(snapOptBottomRightShort), []compoundCase{
			{"right side", snapPoint{500, 2}, "", actLastThird},
			{"left side still snaps", snapPoint{100, 2}, "", actBottomHalf},
		})
	})
	t.Run("ignored top-left short edge falls to first third", func(t *testing.T) {
		runCompoundCases(t, compoundPortraitThirdsSide, frame, snapTestOpts(snapOptTopLeftShort), []compoundCase{
			{"left side", snapPoint{100, 897}, "", actFirstThird},
			{"right side still snaps", snapPoint{500, 897}, "", actTopHalf},
		})
	})
	t.Run("ignored top-right short edge falls to first third", func(t *testing.T) {
		runCompoundCases(t, compoundPortraitThirdsSide, frame, snapTestOpts(snapOptTopRightShort), []compoundCase{
			{"right side", snapPoint{500, 897}, "", actFirstThird},
			{"left side still snaps", snapPoint{100, 897}, "", actTopHalf},
		})
	})
}

func TestLeftTopBottomHalfCompound(t *testing.T) {
	// Landscape 1000 x 800: the short edges cover y <= 150 and y >= 650.
	frame := snapFrame{0, 0, 1000, 800}
	runCompoundCases(t, compoundLeftTopBottomHalf, frame, snapTestOpts(), []compoundCase{
		{"side", snapPoint{2, 400}, "", actLeftHalf},
		{"bottom short boundary", snapPoint{500, 150}, "", actBottomHalf},
		{"past bottom short", snapPoint{500, 151}, "", actLeftHalf},
		{"top short boundary", snapPoint{500, 650}, "", actTopHalf},
		{"past top short", snapPoint{500, 649}, "", actLeftHalf},
		{"top short ignores prior", snapPoint{500, 797}, actFirstThird, actTopHalf},
	})
	runCompoundCases(t, compoundLeftTopBottomHalf, frame, snapTestOpts(snapOptBottomLeftShort), []compoundCase{
		{"ignored bottom-left short", snapPoint{500, 2}, "", actLeftHalf},
		{"top-left still snaps", snapPoint{500, 797}, "", actTopHalf},
	})
	runCompoundCases(t, compoundLeftTopBottomHalf, frame, snapTestOpts(snapOptTopLeftShort), []compoundCase{
		{"ignored top-left short", snapPoint{500, 797}, "", actLeftHalf},
		{"bottom-left still snaps", snapPoint{500, 2}, "", actBottomHalf},
	})
	t.Run("short edge size", func(t *testing.T) {
		opts := snapTestOpts()
		opts.ShortEdgeSize = 100
		runCompoundCases(t, compoundLeftTopBottomHalf, frame, opts, []compoundCase{
			{"bottom boundary at 105", snapPoint{500, 105}, "", actBottomHalf},
			{"past bottom boundary", snapPoint{500, 106}, "", actLeftHalf},
		})
	})
}

func TestRightTopBottomHalfCompound(t *testing.T) {
	frame := snapFrame{0, 0, 1000, 800}
	runCompoundCases(t, compoundRightTopBottomHalf, frame, snapTestOpts(), []compoundCase{
		{"side", snapPoint{998, 400}, "", actRightHalf},
		{"bottom short", snapPoint{500, 2}, "", actBottomHalf},
		{"top short", snapPoint{500, 797}, "", actTopHalf},
	})
	// Ignoring the left short edges does not change the right calculation.
	runCompoundCases(t, compoundRightTopBottomHalf, frame, snapTestOpts(snapOptBottomLeftShort, snapOptTopLeftShort), []compoundCase{
		{"bottom short still snaps", snapPoint{500, 2}, "", actBottomHalf},
	})
	runCompoundCases(t, compoundRightTopBottomHalf, frame, snapTestOpts(snapOptBottomRightShort), []compoundCase{
		{"ignored bottom-right short", snapPoint{500, 2}, "", actRightHalf},
		{"top-right still snaps", snapPoint{500, 797}, "", actTopHalf},
	})
	runCompoundCases(t, compoundRightTopBottomHalf, frame, snapTestOpts(snapOptTopRightShort), []compoundCase{
		{"ignored top-right short", snapPoint{500, 797}, "", actRightHalf},
		{"bottom-right still snaps", snapPoint{500, 2}, "", actBottomHalf},
	})
}

func TestHalvesCompound(t *testing.T) {
	// Width 900: the split is at maxX - 450 = 450.
	runCompoundCases(t, compoundHalves, snapFrame{0, 0, 900, 600}, snapTestOpts(), []compoundCase{
		{"left", snapPoint{449, 300}, "", actLeftHalf},
		{"split point is right", snapPoint{450, 300}, "", actRightHalf},
		{"far left", snapPoint{10, 10}, "", actLeftHalf},
		{"far right", snapPoint{890, 590}, "", actRightHalf},
	})
}

func TestTopBottomHalvesCompound(t *testing.T) {
	// Portrait 600 x 900: halves are 450 high, and short edges are at y <= 150 and y >= 750.
	frame := snapFrame{0, 0, 600, 900}
	runCompoundCases(t, compoundPortraitTopBottomHalves, frame, snapTestOpts(), []compoundCase{
		{"bottom short", snapPoint{100, 2}, "", actBottomHalf},
		{"bottom half", snapPoint{100, 400}, "", actBottomHalf},
		{"bottom half boundary", snapPoint{100, 450}, "", actBottomHalf},
		{"top half", snapPoint{100, 451}, "", actTopHalf},
		{"top short", snapPoint{500, 897}, "", actTopHalf},
	})
	runCompoundCases(t, compoundPortraitTopBottomHalves, frame, snapTestOpts(snapOptBottomLeftShort), []compoundCase{
		{"ignored short falls to the middle split", snapPoint{100, 2}, "", actBottomHalf},
	})
	runCompoundCases(t, compoundPortraitTopBottomHalves, frame, snapTestOpts(snapOptTopRightShort), []compoundCase{
		{"ignored top-right short falls to the middle split", snapPoint{500, 897}, "", actTopHalf},
	})
	runCompoundCases(t, compoundPortraitTopBottomHalves, frame, snapTestOpts(snapOptBottomLeftShort, snapOptTopRightShort), []compoundCase{
		{"mid screen, both short edges ignored", snapPoint{100, 300}, "", actBottomHalf},
		{"upper left, top-right ignored", snapPoint{100, 800}, "", actTopHalf},
	})
}

func TestFourthsCompound(t *testing.T) {
	// Width 1000: quarters are 250 wide. Second column is 250 to 500, third is 500 to 750.
	frame := snapFrame{0, 0, 1000, 600}
	runCompoundCases(t, compoundFourths, frame, snapTestOpts(), []compoundCase{
		{"first fourth", snapPoint{100, 300}, "", actFirstFourth},
		{"first fourth boundary", snapPoint{250, 300}, "", actFirstFourth},
		{"second fourth", snapPoint{251, 300}, "", actSecondFourth},
		{"second column boundary is second fourth", snapPoint{500, 300}, "", actSecondFourth},
		{"first fourth grows to three fourths", snapPoint{400, 300}, actFirstFourth, actFirstThreeFourths},
		{"first three fourths stays", snapPoint{400, 300}, actFirstThreeFourths, actFirstThreeFourths},
		{"third fourth grows to center half", snapPoint{400, 300}, actThirdFourth, actCenterHalf},
		{"last three fourths grows to center half", snapPoint{400, 300}, actLastThreeFourths, actCenterHalf},
		{"center half stays center half", snapPoint{400, 300}, actCenterHalf, actCenterHalf},
		{"last fourth gives second fourth", snapPoint{400, 300}, actLastFourth, actSecondFourth},
		{"second fourth stays second fourth", snapPoint{400, 300}, actSecondFourth, actSecondFourth},
		{"third fourth", snapPoint{600, 300}, "", actThirdFourth},
		{"last fourth grows to last three fourths", snapPoint{600, 300}, actLastFourth, actLastThreeFourths},
		{"last three fourths stays", snapPoint{600, 300}, actLastThreeFourths, actLastThreeFourths},
		{"second fourth grows to center half", snapPoint{600, 300}, actSecondFourth, actCenterHalf},
		{"first three fourths grows to center half", snapPoint{600, 300}, actFirstThreeFourths, actCenterHalf},
		{"first fourth stays a third fourth", snapPoint{600, 300}, actFirstFourth, actThirdFourth},
		{"last fourth", snapPoint{751, 300}, "", actLastFourth},
		{"last fourth ignores prior", snapPoint{751, 300}, actThirdFourth, actLastFourth},
		{"right edge", snapPoint{1000, 300}, "", actLastFourth},
	})
}

func TestTopSixthsCompound(t *testing.T) {
	// Width 900: thirds are 300 wide.
	frame := snapFrame{0, 0, 900, 600}
	runCompoundCases(t, compoundTopSixths, frame, snapTestOpts(), []compoundCase{
		{"no prior is maximize", snapPoint{100, 300}, "", actMaximize},
		{"no prior, right", snapPoint{800, 300}, "", actMaximize},
		{"left from top-left", snapPoint{100, 300}, actTopLeft, actTopLeftSixth},
		{"left from top-left sixth", snapPoint{100, 300}, actTopLeftSixth, actTopLeftSixth},
		{"left from top-center sixth", snapPoint{100, 300}, actTopCenterSixth, actTopLeftSixth},
		{"left boundary from top-left", snapPoint{300, 300}, actTopLeft, actTopLeftSixth},
		{"left from top-right is maximize", snapPoint{100, 300}, actTopRight, actMaximize},
		{"right from top-right", snapPoint{800, 300}, actTopRight, actTopRightSixth},
		{"right from top-right sixth", snapPoint{800, 300}, actTopRightSixth, actTopRightSixth},
		{"right from top-center sixth", snapPoint{800, 300}, actTopCenterSixth, actTopRightSixth},
		{"middle from top-left sixth", snapPoint{450, 300}, actTopLeftSixth, actTopCenterSixth},
		{"middle from top-right sixth", snapPoint{450, 300}, actTopRightSixth, actTopCenterSixth},
		{"middle from top-center sixth", snapPoint{450, 300}, actTopCenterSixth, actTopCenterSixth},
		{"middle from top-left is maximize", snapPoint{450, 300}, actTopLeft, actMaximize},
		// Upstream has no right-third check for a left prior, so these fall to center.
		{"right third from top-left sixth stays center", snapPoint{800, 300}, actTopLeftSixth, actTopCenterSixth},
		{"left third from top-right sixth stays center", snapPoint{100, 300}, actTopRightSixth, actTopCenterSixth},
	})
}

func TestBottomSixthsCompound(t *testing.T) {
	frame := snapFrame{0, 0, 900, 600}
	runCompoundCases(t, compoundBottomSixths, frame, snapTestOpts(), []compoundCase{
		{"no prior, left is first third", snapPoint{100, 300}, "", actFirstThird},
		{"no prior, middle is center third", snapPoint{450, 300}, "", actCenterThird},
		{"no prior, right is last third", snapPoint{800, 300}, "", actLastThird},
		{"left from bottom-left", snapPoint{100, 300}, actBottomLeft, actBottomLeftSixth},
		{"left from bottom-left sixth", snapPoint{100, 300}, actBottomLeftSixth, actBottomLeftSixth},
		{"left from bottom-center sixth", snapPoint{100, 300}, actBottomCenterSixth, actBottomLeftSixth},
		{"middle from bottom-left sixth", snapPoint{450, 300}, actBottomLeftSixth, actBottomCenterSixth},
		{"middle from bottom-right sixth", snapPoint{450, 300}, actBottomRightSixth, actBottomCenterSixth},
		{"middle from bottom-center sixth", snapPoint{450, 300}, actBottomCenterSixth, actBottomCenterSixth},
		// The right check has no upper bound, so a middle point with a bottom-right prior is right.
		{"middle from bottom-right is right sixth", snapPoint{450, 300}, actBottomRight, actBottomRightSixth},
		{"right from bottom-right", snapPoint{800, 300}, actBottomRight, actBottomRightSixth},
		{"right from bottom-center sixth", snapPoint{800, 300}, actBottomCenterSixth, actBottomRightSixth},
		{"middle from top-left falls to thirds", snapPoint{450, 300}, actTopLeft, actCenterThird},
		{"right from bottom-left sixth falls to thirds", snapPoint{800, 300}, actBottomLeftSixth, actLastThird},
		{"left from top-left falls to thirds", snapPoint{100, 300}, actTopLeft, actFirstThird},
	})
}

func TestTopEighthsCompound(t *testing.T) {
	// Width 1000: quarters are 250 wide, and the middle is at 500.
	frame := snapFrame{0, 0, 1000, 600}
	runCompoundCases(t, compoundTopEighths, frame, snapTestOpts(), []compoundCase{
		{"no prior is maximize", snapPoint{100, 300}, "", actMaximize},
		{"no prior, right", snapPoint{900, 300}, "", actMaximize},
		{"far left from top-left", snapPoint{100, 300}, actTopLeft, actTopLeftEighth},
		{"far left from top-left eighth", snapPoint{100, 300}, actTopLeftEighth, actTopLeftEighth},
		{"far left from top-center-left eighth", snapPoint{100, 300}, actTopCenterLeftEighth, actTopLeftEighth},
		{"far left from top-right is maximize", snapPoint{100, 300}, actTopRight, actMaximize},
		{"center-left from top-left eighth", snapPoint{400, 300}, actTopLeftEighth, actTopCenterLeftEighth},
		{"center-left from top-center-left", snapPoint{400, 300}, actTopCenterLeftEighth, actTopCenterLeftEighth},
		{"center-left from top-center-right", snapPoint{400, 300}, actTopCenterRightEighth, actTopCenterLeftEighth},
		{"center-left from top-right is maximize", snapPoint{400, 300}, actTopRight, actMaximize},
		{"center-right from top-center-left", snapPoint{600, 300}, actTopCenterLeftEighth, actTopCenterRightEighth},
		{"center-right from top-right eighth", snapPoint{600, 300}, actTopRightEighth, actTopCenterRightEighth},
		{"center-right from top-center-right", snapPoint{600, 300}, actTopCenterRightEighth, actTopCenterRightEighth},
		{"center-right from top-left is maximize", snapPoint{600, 300}, actTopLeft, actMaximize},
		{"far right from top-right", snapPoint{900, 300}, actTopRight, actTopRightEighth},
		{"far right from top-center-right", snapPoint{900, 300}, actTopCenterRightEighth, actTopRightEighth},
		{"far right from top-right eighth", snapPoint{900, 300}, actTopRightEighth, actTopRightEighth},
		{"far right from top-left eighth is maximize", snapPoint{900, 300}, actTopLeftEighth, actMaximize},
		{"midline boundary takes the left center", snapPoint{500, 300}, actTopLeftEighth, actTopCenterLeftEighth},
		{"past midline from left eighth is maximize", snapPoint{800, 300}, actTopLeftEighth, actMaximize},
	})
}

func TestBottomEighthsCompound(t *testing.T) {
	frame := snapFrame{0, 0, 1000, 600}
	runCompoundCases(t, compoundBottomEighths, frame, snapTestOpts(), []compoundCase{
		{"no prior, left is first third", snapPoint{100, 300}, "", actFirstThird},
		{"no prior, middle is center third", snapPoint{600, 300}, "", actCenterThird},
		{"no prior, right is last third", snapPoint{900, 300}, "", actLastThird},
		{"far left from bottom-left", snapPoint{100, 300}, actBottomLeft, actBottomLeftEighth},
		{"far left from bottom-left eighth", snapPoint{100, 300}, actBottomLeftEighth, actBottomLeftEighth},
		{"far left from bottom-center-left eighth", snapPoint{100, 300}, actBottomCenterLeftEighth, actBottomLeftEighth},
		{"center-left from bottom-left eighth", snapPoint{400, 300}, actBottomLeftEighth, actBottomCenterLeftEighth},
		{"center-left from bottom-center-right", snapPoint{400, 300}, actBottomCenterRightEighth, actBottomCenterLeftEighth},
		{"center-right from bottom-center-left", snapPoint{600, 300}, actBottomCenterLeftEighth, actBottomCenterRightEighth},
		{"center-right from bottom-right eighth", snapPoint{600, 300}, actBottomRightEighth, actBottomCenterRightEighth},
		{"far right from bottom-right", snapPoint{900, 300}, actBottomRight, actBottomRightEighth},
		{"far right from bottom-center-right", snapPoint{900, 300}, actBottomCenterRightEighth, actBottomRightEighth},
		{"left from top-left falls to thirds", snapPoint{100, 300}, actTopLeft, actFirstThird},
		{"center from top-left falls to thirds", snapPoint{400, 300}, actTopLeft, actCenterThird},
		{"right from bottom-left eighth falls to thirds", snapPoint{900, 300}, actBottomLeftEighth, actLastThird},
	})
}

// allCompounds lists every CompoundSnapArea raw value.
var allCompounds = []compoundSnapArea{
	compoundLeftTopBottomHalf, compoundRightTopBottomHalf, compoundThirds,
	compoundPortraitThirdsSide, compoundHalves, compoundTopSixths,
	compoundBottomSixths, compoundFourths, compoundPortraitTopBottomHalves,
	compoundTopEighths, compoundBottomEighths,
}

func TestCompoundCalculationsAllRun(t *testing.T) {
	// Each calculation returns an area at the center of a landscape screen with no prior.
	frame := snapFrame{0, 0, 1000, 800}
	opts := snapTestOpts()
	for _, c := range allCompounds {
		if got := resolveCompound(c, frame, snapPoint{500, 400}, "", opts); got == "" {
			t.Errorf("compound %d returned nil at the center", c)
		}
	}
	if got := compoundSnapArea(0).snapArea(snapCalc{frame: frame, opts: opts}); got != nil {
		t.Errorf("zero compound returned %v, want nil", got)
	}
}

func TestCompoundRawValuesAndCompatibility(t *testing.T) {
	wantRaw := []int{-2, -3, -4, -5, -6, -7, -8, -9, -10, -11, -12}
	for i, c := range allCompounds {
		if int(c) != wantRaw[i] {
			t.Errorf("compound %d raw value = %d, want %d", i, int(c), wantRaw[i])
		}
	}
	if got := compoundThirds.compatibleDirectionals(); !reflect.DeepEqual(got, []directional{dirTop, dirBottom}) {
		t.Errorf("thirds directionals = %v", got)
	}
	if got := compoundPortraitTopBottomHalves.compatibleDirectionals(); !reflect.DeepEqual(got, []directional{dirLeft, dirRight}) {
		t.Errorf("portrait halves directionals = %v", got)
	}
	if got := compoundTopEighths.compatibleOrientations(); !reflect.DeepEqual(got, []displayOrientation{orientationLandscape}) {
		t.Errorf("top eighths orientation = %v", got)
	}
	if got := compoundHalves.compatibleOrientations(); !reflect.DeepEqual(got, []displayOrientation{orientationPortrait, orientationLandscape}) {
		t.Errorf("halves orientation = %v", got)
	}
}

func TestDefaultMapsSelectByOrientation(t *testing.T) {
	landscape := snapFrame{0, 0, 1000, 800}
	portrait := snapFrame{0, 0, 600, 900}
	square := snapFrame{0, 0, 800, 800}
	if !landscape.isLandscape() || portrait.isLandscape() || square.isLandscape() {
		t.Fatalf("isLandscape: landscape=%v portrait=%v square=%v", landscape.isLandscape(), portrait.isLandscape(), square.isLandscape())
	}
	if got := defaultSnapLandscape()[dirLeft]; got.compound != compoundLeftTopBottomHalf {
		t.Errorf("default landscape left = %+v", got)
	}
	if got := defaultSnapPortrait()[dirLeft]; got.compound != compoundPortraitThirdsSide {
		t.Errorf("default portrait left = %+v", got)
	}

	tests := []struct {
		name  string
		frame snapFrame
		p     snapPoint
		want  string
	}{
		{"landscape left edge is left half", landscape, snapPoint{2, 400}, actLeftHalf},
		{"landscape right edge is right half", landscape, snapPoint{998, 400}, actRightHalf},
		{"landscape bottom is thirds", landscape, snapPoint{500, 2}, actCenterThird},
		{"landscape top is maximize", landscape, snapPoint{500, 798}, actMaximize},
		{"landscape corner", landscape, snapPoint{10, 10}, actBottomLeft},
		{"portrait left edge is thirds", portrait, snapPoint{2, 400}, actCenterThird},
		{"portrait left edge, low", portrait, snapPoint{2, 200}, actLastThird},
		{"portrait bottom short edge beats the side", portrait, snapPoint{2, 100}, actBottomHalf},
		{"portrait bottom is halves", portrait, snapPoint{500, 2}, actRightHalf},
		{"portrait bottom left is halves", portrait, snapPoint{100, 2}, actLeftHalf},
		{"portrait top is maximize", portrait, snapPoint{500, 897}, actMaximize},
		{"square is portrait", square, snapPoint{2, 400}, actCenterThird},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := snapAreaContainingCursor([]snapFrame{tt.frame}, tt.p, nil, defaultSnapAreaOptions())
			if got == nil || got.Action != tt.want || got.Screen != 0 {
				t.Errorf("snapAreaContainingCursor(%v) = %+v, want action %q on screen 0", tt.p, got, tt.want)
			}
		})
	}
}

func TestResolverActionsOverrideAndPrior(t *testing.T) {
	frame := snapFrame{0, 0, 1000, 800}

	t.Run("action wins over compound on the same key", func(t *testing.T) {
		opts := defaultSnapAreaOptions()
		opts.Landscape[dirLeft] = snapAreaConfig{action: actTopHalf, compound: compoundLeftTopBottomHalf}
		got := snapAreaContainingCursor([]snapFrame{frame}, snapPoint{2, 400}, nil, opts)
		if got == nil || got.Action != actTopHalf {
			t.Errorf("got %+v, want top-half", got)
		}
	})
	t.Run("missing config continues to the next screen", func(t *testing.T) {
		// Orientation selects the map, so the second (portrait) frame still has a left config.
		opts := defaultSnapAreaOptions()
		delete(opts.Landscape, dirLeft)
		got := snapAreaContainingCursor([]snapFrame{frame, {0, 0, 500, 800}}, snapPoint{2, 400}, nil, opts)
		if got == nil || got.Action != actCenterThird || got.Screen != 1 {
			t.Errorf("got %+v, want center-third (portrait left) on screen 1", got)
		}
	})
	t.Run("missing config on the only screen is nil", func(t *testing.T) {
		opts := defaultSnapAreaOptions()
		delete(opts.Landscape, dirLeft)
		if got := snapAreaContainingCursor([]snapFrame{frame}, snapPoint{2, 400}, nil, opts); got != nil {
			t.Errorf("got %+v, want nil", got)
		}
	})
	t.Run("point outside every screen", func(t *testing.T) {
		if got := snapAreaContainingCursor([]snapFrame{frame}, snapPoint{500, 400}, nil, defaultSnapAreaOptions()); got != nil {
			t.Errorf("got %+v, want nil", got)
		}
	})
	t.Run("prior area reaches the calculation", func(t *testing.T) {
		prior := &snapArea{Screen: 0, Directional: dirBottom, Action: actFirstThird}
		got := snapAreaContainingCursor([]snapFrame{frame}, snapPoint{450, 2}, prior, defaultSnapAreaOptions())
		if got == nil || got.Action != actFirstTwoThirds || got.Directional != dirBottom {
			t.Errorf("got %+v, want first-two-thirds on bottom", got)
		}
	})
}

func TestResolverScreenOrder(t *testing.T) {
	screens := []snapFrame{{0, 0, 1000, 800}, {1000, 0, 1000, 800}}
	opts := defaultSnapAreaOptions()
	tests := []struct {
		name   string
		p      snapPoint
		want   string
		screen int
	}{
		{"left screen's left edge", snapPoint{2, 400}, actLeftHalf, 0},
		{"right screen's right edge", snapPoint{1998, 400}, actRightHalf, 1},
		{"right screen's left edge is its own left edge", snapPoint{1002, 400}, actLeftHalf, 1},
		{"shared boundary goes to the first screen", snapPoint{1000, 400}, actRightHalf, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := snapAreaContainingCursor(screens, tt.p, nil, opts)
			if got == nil || got.Action != tt.want || got.Screen != tt.screen {
				t.Errorf("got %+v, want %q on screen %d", got, tt.want, tt.screen)
			}
		})
	}
}

func TestResolverTodoException(t *testing.T) {
	landscape := snapFrame{0, 0, 1000, 800}
	portrait := snapFrame{0, 0, 600, 900}
	tests := []struct {
		name   string
		screen snapFrame
		side   todoSide
		active bool
		p      snapPoint
		want   string
	}{
		{"left sidebar takes left edge", landscape, todoSideLeft, true, snapPoint{2, 400}, actLeftTodo},
		{"left sidebar leaves right edge", landscape, todoSideLeft, true, snapPoint{998, 400}, actRightHalf},
		{"left sidebar leaves top-left corner", landscape, todoSideLeft, true, snapPoint{10, 790}, actTopLeft},
		{"right sidebar takes right edge", landscape, todoSideRight, true, snapPoint{998, 400}, actRightTodo},
		{"right sidebar leaves left edge", landscape, todoSideRight, true, snapPoint{2, 400}, actLeftHalf},
		{"right sidebar leaves top-right corner", landscape, todoSideRight, true, snapPoint{990, 790}, actTopRight},
		{"left sidebar on a portrait screen", portrait, todoSideLeft, true, snapPoint{2, 400}, actLeftTodo},
		{"right sidebar on a portrait screen", portrait, todoSideRight, true, snapPoint{598, 400}, actRightTodo},
		{"inactive todo is not special", landscape, todoSideLeft, false, snapPoint{2, 400}, actLeftHalf},
		{"inactive todo on the right is not special", landscape, todoSideRight, false, snapPoint{998, 400}, actRightHalf},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := defaultSnapAreaOptions()
			opts.TodoActive = tt.active
			opts.TodoSide = tt.side
			got := snapAreaContainingCursor([]snapFrame{tt.screen}, tt.p, &snapArea{Action: actTopLeft}, opts)
			if got == nil || got.Action != tt.want {
				t.Errorf("got %+v, want %q", got, tt.want)
			}
		})
	}
}

func TestMigrateSnapAreas(t *testing.T) {
	defLand := defaultSnapLandscape()
	defPort := defaultSnapPortrait()

	withLand := func(d directional, c snapAreaConfig) map[directional]snapAreaConfig {
		m := defaultSnapLandscape()
		m[d] = c
		return m
	}
	sixthsLand := defaultSnapLandscape()
	sixthsLand[dirTop] = snapAreaConfig{compound: compoundTopSixths}
	sixthsLand[dirBottom] = snapAreaConfig{compound: compoundBottomSixths}

	tests := []struct {
		name     string
		sixths   bool
		ignored  snapAreaOption
		wantLand map[directional]snapAreaConfig
		wantPort map[directional]snapAreaConfig
	}{
		{name: "no migration", wantLand: defLand, wantPort: defPort},
		{name: "sixths sets top and bottom compounds", sixths: true, wantLand: sixthsLand, wantPort: defPort},
		{name: "ignored top removes top on both orientations", ignored: snapOptTop,
			wantLand: withoutKeys(defLand, dirTop), wantPort: withoutKeys(defPort, dirTop)},
		{name: "ignored left removes left on both orientations", ignored: snapOptLeft,
			wantLand: withoutKeys(defLand, dirLeft), wantPort: withoutKeys(defPort, dirLeft)},
		{name: "ignored bottom removes bottom on both orientations", ignored: snapOptBottom,
			wantLand: withoutKeys(defLand, dirBottom), wantPort: withoutKeys(defPort, dirBottom)},
		{name: "one left short edge alone leaves left alone", ignored: snapOptBottomLeftShort,
			wantLand: defLand, wantPort: defPort},
		{name: "both left short edges make landscape left a half", ignored: snapOptBottomLeftShort | snapOptTopLeftShort,
			wantLand: withLand(dirLeft, snapAreaConfig{action: actLeftHalf}), wantPort: defPort},
		{name: "both right short edges make landscape right a half", ignored: snapOptBottomRightShort | snapOptTopRightShort,
			wantLand: withLand(dirRight, snapAreaConfig{action: actRightHalf}), wantPort: defPort},
		{name: "sixths then ignored top removes the migrated top", sixths: true, ignored: snapOptTop,
			wantLand: func() map[directional]snapAreaConfig {
				m := withoutKeys(defLand, dirTop)
				m[dirBottom] = snapAreaConfig{compound: compoundBottomSixths}
				return m
			}(),
			wantPort: withoutKeys(defPort, dirTop)},
		{name: "left and both left short edges ignored", ignored: snapOptLeft | snapOptBottomLeftShort | snapOptTopLeftShort,
			wantLand: withLand(dirLeft, snapAreaConfig{action: actLeftHalf}), wantPort: withoutKeys(defPort, dirLeft)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			landBefore := cloneSnapMap(defLand)
			portBefore := cloneSnapMap(defPort)
			gotLand, gotPort := migrateSnapAreas(defLand, defPort, tt.sixths, tt.ignored)
			if !reflect.DeepEqual(gotLand, tt.wantLand) {
				t.Errorf("landscape = %v\nwant %v", gotLand, tt.wantLand)
			}
			if !reflect.DeepEqual(gotPort, tt.wantPort) {
				t.Errorf("portrait = %v\nwant %v", gotPort, tt.wantPort)
			}
			if !reflect.DeepEqual(defLand, landBefore) || !reflect.DeepEqual(defPort, portBefore) {
				t.Errorf("migrate modified its inputs")
			}
		})
	}
}

// withoutKeys returns a copy of m without the given keys.
func withoutKeys(m map[directional]snapAreaConfig, keys ...directional) map[directional]snapAreaConfig {
	out := cloneSnapMap(m)
	for _, k := range keys {
		delete(out, k)
	}
	return out
}

// allSnapActions lists every project action name the resolver can return.
var allSnapActions = []string{
	actTopLeft, actTopRight, actBottomLeft, actBottomRight, actMaximize,
	actLeftHalf, actRightHalf, actTopHalf, actBottomHalf,
	actFirstThird, actCenterThird, actLastThird, actFirstTwoThirds, actLastTwoThirds,
	actFirstFourth, actSecondFourth, actThirdFourth, actLastFourth,
	actFirstThreeFourths, actCenterHalf, actLastThreeFourths,
	actTopLeftSixth, actTopCenterSixth, actTopRightSixth,
	actBottomLeftSixth, actBottomCenterSixth, actBottomRightSixth,
	actTopLeftEighth, actTopCenterLeftEighth, actTopCenterRightEighth, actTopRightEighth,
	actBottomLeftEighth, actBottomCenterLeftEighth, actBottomCenterRightEighth, actBottomRightEighth,
	actLeftTodo, actRightTodo,
}

func TestSnapActionNamesAreCatalogued(t *testing.T) {
	seen := map[string]bool{}
	for _, name := range allSnapActions {
		if seen[name] {
			t.Errorf("duplicate action name %q", name)
		}
		seen[name] = true
		if _, ok := LookupAction(name); !ok {
			t.Errorf("LookupAction(%q) is not accepted", name)
		}
	}
	if len(allSnapActions) != 37 {
		t.Errorf("got %d snap action names, want 37", len(allSnapActions))
	}
}

// sweepCoords returns sample coordinates across [lo, lo+size], including values
// within the edge margins and just past each end.
func sweepCoords(lo, size float64) []float64 {
	xs := []float64{lo - 10, lo, lo + 2, lo + 4, lo + size - 4, lo + size - 2, lo + size, lo + size + 10}
	for k := 0; k <= 20; k++ {
		xs = append(xs, lo+float64(k)*size/20)
	}
	return xs
}

// TestResolverOutputsAreCatalogued sweeps the resolver over every calculation on
// each axis, orientation, Todo side, short-edge ignore pattern and prior area. It
// checks that every returned action is catalogued and that every name is reached.
func TestResolverOutputsAreCatalogued(t *testing.T) {
	frames := []snapFrame{{0, 0, 1000, 800}, {0, 0, 600, 900}, {0, 0, 800, 800}}

	var configs []snapAreaOptions
	for _, c := range allCompounds {
		o := defaultSnapAreaOptions()
		for _, d := range []directional{dirTop, dirBottom, dirLeft, dirRight} {
			o.Landscape[d] = snapAreaConfig{compound: c}
			o.Portrait[d] = snapAreaConfig{compound: c}
		}
		configs = append(configs, o)
	}
	ignores := []snapAreaOption{0, snapOptAll(), snapOptBottomLeftShort | snapOptTopLeftShort, snapOptBottomRightShort | snapOptTopRightShort}
	for _, ign := range ignores {
		for _, side := range []todoSide{todoSideLeft, todoSideRight} {
			for _, active := range []bool{false, true} {
				o := defaultSnapAreaOptions()
				o.Ignored = ign
				o.TodoSide = side
				o.TodoActive = active
				configs = append(configs, o)
			}
		}
	}

	priors := []*snapArea{nil}
	for _, a := range allSnapActions {
		priors = append(priors, &snapArea{Action: a})
	}

	reached := map[string]bool{}
	for _, o := range configs {
		for _, f := range frames {
			screens := []snapFrame{f}
			for _, x := range sweepCoords(f.X, f.W) {
				for _, y := range sweepCoords(f.Y, f.H) {
					for _, p := range priors {
						got := snapAreaContainingCursor(screens, snapPoint{x, y}, p, o)
						if got == nil {
							continue
						}
						if _, ok := LookupAction(got.Action); !ok {
							t.Fatalf("resolver returned %q, which LookupAction rejects", got.Action)
						}
						reached[got.Action] = true
					}
				}
			}
		}
	}
	for _, a := range allSnapActions {
		if !reached[a] {
			t.Errorf("sweep never reached %q", a)
		}
	}
}

// snapOptAll is every option bit, as upstream's SnapAreaOption.all.
func snapOptAll() snapAreaOption {
	return snapOptTop | snapOptBottom | snapOptLeft | snapOptRight |
		snapOptTopLeft | snapOptTopRight | snapOptBottomLeft | snapOptBottomRight |
		snapOptTopLeftShort | snapOptTopRightShort | snapOptBottomLeftShort | snapOptBottomRightShort
}

func TestSnapAreaOptionBits(t *testing.T) {
	want := []snapAreaOption{1, 2, 4, 8, 16, 32, 64, 128, 256, 512, 1024, 2048}
	got := []snapAreaOption{
		snapOptTop, snapOptBottom, snapOptLeft, snapOptRight,
		snapOptTopLeft, snapOptTopRight, snapOptBottomLeft, snapOptBottomRight,
		snapOptTopLeftShort, snapOptTopRightShort, snapOptBottomLeftShort, snapOptBottomRightShort,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("option bits = %v, want %v", got, want)
	}
	if snapOptAll() != 4095 {
		t.Errorf("all = %d, want 4095", snapOptAll())
	}
	if !snapOptAll().contains(snapOptBottomRightShort) || snapOptTop.contains(snapOptBottom) {
		t.Errorf("contains misbehaves")
	}
}

func TestDefaultSnapAreaOptions(t *testing.T) {
	o := defaultSnapAreaOptions()
	if o.MarginTop != 5 || o.MarginBottom != 5 || o.MarginLeft != 5 || o.MarginRight != 5 {
		t.Errorf("margins = %+v", o)
	}
	if o.CornerSize != 20 || o.ShortEdgeSize != 145 || o.EarlyDistance != 0 || o.Ignored != 0 {
		t.Errorf("sizes = %+v", o)
	}
	if o.TodoActive || o.TodoSide != todoSideRight {
		t.Errorf("todo = %v side %v", o.TodoActive, o.TodoSide)
	}
	if !reflect.DeepEqual(o.Landscape, defaultSnapLandscape()) || !reflect.DeepEqual(o.Portrait, defaultSnapPortrait()) {
		t.Errorf("default maps differ")
	}
	// Each call returns fresh maps, so changing one set of options leaves the next unchanged.
	o.Landscape[dirTop] = snapAreaConfig{action: actTopHalf}
	if defaultSnapAreaOptions().Landscape[dirTop].action != actMaximize {
		t.Errorf("defaults share a map between calls")
	}
}

func TestSnapAreaOptionsForDefaults(t *testing.T) {
	got := snapAreaOptionsFor(DefaultSettings())
	want := defaultSnapAreaOptions()
	if got.MarginTop != want.MarginTop || got.MarginBottom != want.MarginBottom ||
		got.MarginLeft != want.MarginLeft || got.MarginRight != want.MarginRight ||
		got.CornerSize != want.CornerSize || got.ShortEdgeSize != want.ShortEdgeSize ||
		got.EarlyDistance != want.EarlyDistance || got.Ignored != want.Ignored {
		t.Fatalf("defaults = %+v, want %+v", got, want)
	}
	if !reflect.DeepEqual(got.Landscape, want.Landscape) || !reflect.DeepEqual(got.Portrait, want.Portrait) {
		t.Fatalf("default maps differ: landscape %+v portrait %+v", got.Landscape, got.Portrait)
	}
	if got.TodoActive || got.TodoSide != 0 {
		t.Fatalf("Todo fields belong to the caller and must stay unset: active=%v side=%d", got.TodoActive, got.TodoSide)
	}
}

func TestSnapAreaOptionsForSettings(t *testing.T) {
	s := DefaultSettings()
	s.SnapEdgeMarginTop, s.SnapEdgeMarginBottom, s.SnapEdgeMarginLeft, s.SnapEdgeMarginRight = 1, 2, 3, 4
	s.CornerSnapAreaSize = 30
	s.ShortEdgeSnapAreaSize = 99
	s.SnapBeforeReachingEdges = 7.5
	got := snapAreaOptionsFor(s)
	if got.MarginTop != 1 || got.MarginBottom != 2 || got.MarginLeft != 3 || got.MarginRight != 4 {
		t.Errorf("margins = %v %v %v %v", got.MarginTop, got.MarginBottom, got.MarginLeft, got.MarginRight)
	}
	if got.CornerSize != 30 || got.ShortEdgeSize != 99 || got.EarlyDistance != 7.5 {
		t.Errorf("sizes = corner %v short %v early %v", got.CornerSize, got.ShortEdgeSize, got.EarlyDistance)
	}
}

func TestSnapAreaOptionsForSixthsAndIgnored(t *testing.T) {
	defLand, defPort := defaultSnapLandscape(), defaultSnapPortrait()

	sixths := DefaultSettings()
	sixths.SixthsSnapArea = true
	got := snapAreaOptionsFor(sixths)
	if got.Landscape[dirTop].compound != compoundTopSixths || got.Landscape[dirBottom].compound != compoundBottomSixths {
		t.Errorf("sixths did not replace the landscape top and bottom: %+v", got.Landscape)
	}
	if !reflect.DeepEqual(got.Portrait, defPort) {
		t.Errorf("sixths must not change the portrait map: %+v", got.Portrait)
	}

	ignored := DefaultSettings()
	ignored.IgnoredSnapAreas = int(snapOptTop)
	got = snapAreaOptionsFor(ignored)
	if got.Ignored != snapOptTop {
		t.Errorf("Ignored = %b, want top only", got.Ignored)
	}
	if _, ok := got.Landscape[dirTop]; ok {
		t.Error("ignored top must remove the landscape top area")
	}
	if _, ok := got.Portrait[dirTop]; ok {
		t.Error("ignored top must remove the portrait top area")
	}
	if got.Landscape[dirLeft].compound != defLand[dirLeft].compound {
		t.Error("an unrelated area must keep its default")
	}

	// The short-edge pair replaces the left and right compounds with halves, as migrate does.
	pair := DefaultSettings()
	pair.IgnoredSnapAreas = int(snapOptTopLeftShort | snapOptBottomLeftShort)
	got = snapAreaOptionsFor(pair)
	if got.Landscape[dirLeft].action != actLeftHalf {
		t.Errorf("short-edge pair left = %+v, want left-half", got.Landscape[dirLeft])
	}

	// The resolver reads the migrated maps: with top ignored, the top middle no longer snaps.
	frame := snapFrame{0, 0, 1000, 800}
	if area := snapAreaContainingCursor([]snapFrame{frame}, snapPoint{500, 798}, nil, snapAreaOptionsFor(DefaultSettings())); area == nil || area.Action != actMaximize {
		t.Fatalf("default top middle = %+v, want maximize", area)
	}
	if area := snapAreaContainingCursor([]snapFrame{frame}, snapPoint{500, 798}, nil, snapAreaOptionsFor(ignored)); area != nil {
		t.Fatalf("ignored top middle = %+v, want nil", area)
	}
}

// A configured map is used as it is: migrate() does not run for it, so sixths
// and ignored areas do not change it. An unconfigured map still migrates.
func TestSnapAreaOptionsForConfiguredMapsSkipMigration(t *testing.T) {
	s := DefaultSettings()
	s.SixthsSnapArea = true
	s.IgnoredSnapAreas = int(snapOptTop)
	s.LandscapeSnapAreas = map[directional]snapAreaConfig{
		dirTop:  {action: actMaximize},
		dirLeft: {compound: compoundLeftTopBottomHalf},
	}
	got := snapAreaOptionsFor(s)
	if !reflect.DeepEqual(got.Landscape, map[directional]snapAreaConfig{
		dirTop:  {action: actMaximize},
		dirLeft: {compound: compoundLeftTopBottomHalf},
	}) {
		t.Fatalf("configured landscape was migrated: %+v", got.Landscape)
	}
	// The portrait map is unconfigured, so the ignored top still removes its area.
	if _, ok := got.Portrait[dirTop]; ok {
		t.Fatal("unconfigured portrait must still migrate the ignored top")
	}
	if got.Portrait[dirLeft].compound != compoundPortraitThirdsSide {
		t.Fatalf("unconfigured portrait left changed: %+v", got.Portrait[dirLeft])
	}
	if got.Ignored != snapOptTop {
		t.Fatalf("Ignored = %b", got.Ignored)
	}
}

func TestSnapAreaOptionsForConfiguredEmptyMapsSnapNothing(t *testing.T) {
	s := DefaultSettings()
	s.LandscapeSnapAreas = map[directional]snapAreaConfig{}
	got := snapAreaOptionsFor(s)
	if got.Landscape == nil || len(got.Landscape) != 0 {
		t.Fatalf("configured empty landscape = %+v; want an empty, non-nil map", got.Landscape)
	}
	if !reflect.DeepEqual(got.Portrait, defaultSnapPortrait()) {
		t.Fatalf("unconfigured portrait must keep the default: %+v", got.Portrait)
	}
	// Mutating the returned map must not reach the settings.
	got.Landscape[dirTop] = snapAreaConfig{action: actMaximize}
	if len(s.LandscapeSnapAreas) != 0 {
		t.Fatal("snapAreaOptionsFor must copy the configured map")
	}
}

// A configured {} edge does not snap: the cursor at that edge finds no area on
// this screen, while the default map does find one there.
func TestSnapAreaConfiguredEmptyEdgeDoesNotSnap(t *testing.T) {
	frame := snapFrame{0, 0, 1000, 800}
	bottomMiddle := snapPoint{500, 2}

	def := DefaultSettings()
	if area := snapAreaContainingCursor([]snapFrame{frame}, bottomMiddle, nil, snapAreaOptionsFor(def)); area == nil {
		t.Fatal("default bottom middle must snap (thirds)")
	}

	s := DefaultSettings()
	landscape := defaultSnapLandscape()
	landscape[dirBottom] = snapAreaConfig{}
	s.LandscapeSnapAreas = landscape
	if area := snapAreaContainingCursor([]snapFrame{frame}, bottomMiddle, nil, snapAreaOptionsFor(s)); area != nil {
		t.Fatalf("configured {} bottom snapped to %+v", area)
	}
	// The other edges of the same configured map still snap.
	if area := snapAreaContainingCursor([]snapFrame{frame}, snapPoint{500, 798}, nil, snapAreaOptionsFor(s)); area == nil || area.Action != actMaximize {
		t.Fatalf("configured top middle = %+v, want maximize", area)
	}
}
