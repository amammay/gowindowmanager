package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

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
			{
				got := resolveCompound(c, frame, tt.loc, tt.prior, opts)
				assert.Equalf(t, tt.want, got, "loc %v prior %q = %q, want %q", tt.loc, tt.prior, got, tt.want)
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
		{
			got := resolveCompound(c, frame, snapPoint{500, 400}, "", opts)
			assert.NotEqualf(t, string(""), got, "compound %d returned nil at the center", c)
		}
	}
	{
		got := compoundSnapArea(0).snapArea(snapCalc{frame: frame, opts: opts})
		assert.Nilf(t, got, "zero compound returned %v, want nil", got)
	}
}

func TestCompoundRawValuesAndCompatibility(t *testing.T) {
	wantRaw := []int{-2, -3, -4, -5, -6, -7, -8, -9, -10, -11, -12}
	for i, c := range allCompounds {
		if int(c) != wantRaw[i] {
			assert.Failf(t, "test failure", "compound %d raw value = %d, want %d", i, int(c), wantRaw[i])
		}
	}
	{
		got := compoundThirds.compatibleDirectionals()
		assert.Equalf(t, []directional{dirTop, dirBottom}, got, "thirds directionals = %v", got)
	}
	{
		got := compoundPortraitTopBottomHalves.compatibleDirectionals()
		assert.Equalf(t, []directional{dirLeft, dirRight}, got, "portrait halves directionals = %v", got)
	}
	{
		got := compoundTopEighths.compatibleOrientations()
		assert.Equalf(t, []displayOrientation{orientationLandscape}, got, "top eighths orientation = %v", got)
	}
	{
		got := compoundHalves.compatibleOrientations()
		assert.Equalf(t, []displayOrientation{orientationPortrait, orientationLandscape}, got, "halves orientation = %v", got)
	}
}
