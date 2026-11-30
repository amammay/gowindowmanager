package snaparea

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// resolveCompound runs one calculation for a single screen and returns the
// action name, or "" when the calculation returns nil.
func resolveCompound(c CompoundArea, frame Frame, loc Point, prior string, opts Options) string {
	var p *Area
	if prior != "" {
		p = &Area{Action: prior}
	}
	got := c.Area(calc{loc: loc, screen: 0, frame: frame, dir: DirTop, prior: p, opts: opts})
	if got == nil {
		return ""
	}
	return got.Action
}

type CompoundCase struct {
	name  string
	loc   Point
	prior string
	want  string
}

func runCompoundCases(t *testing.T, c CompoundArea, frame Frame, opts Options, tests []CompoundCase) {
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
	runCompoundCases(t, CompoundThirds, Frame{0, 0, 900, 600}, snapTestOpts(), []CompoundCase{
		{"first third", Point{100, 300}, "", ActFirstThird},
		{"first third boundary", Point{300, 300}, "", ActFirstThird},
		{"center without prior", Point{301, 300}, "", ActCenterThird},
		{"first third grows to two thirds", Point{450, 300}, ActFirstThird, ActFirstTwoThirds},
		{"two thirds stays two thirds", Point{450, 300}, ActFirstTwoThirds, ActFirstTwoThirds},
		{"last third grows to last two thirds", Point{450, 300}, ActLastThird, ActLastTwoThirds},
		{"last two thirds stays", Point{450, 300}, ActLastTwoThirds, ActLastTwoThirds},
		{"center stays center", Point{450, 300}, ActCenterThird, ActCenterThird},
		{"other prior is center", Point{450, 300}, ActTopLeft, ActCenterThird},
		{"middle boundary keeps prior", Point{600, 300}, ActFirstThird, ActFirstTwoThirds},
		{"past middle is last third", Point{601, 300}, "", ActLastThird},
		{"prior ignored outside middle", Point{800, 300}, ActFirstThird, ActLastThird},
	})
}

func TestPortraitThirdsSideCompound(t *testing.T) {
	// Portrait 600 x 900: thirds are 300 high. Short edges are 145 with 5-point margins,
	// so the bottom half applies at y <= 150 and the top half at y >= 750.
	frame := Frame{0, 0, 600, 900}
	runCompoundCases(t, CompoundPortraitThirdsSide, frame, snapTestOpts(), []CompoundCase{
		{"bottom short edge, left", Point{100, 2}, "", ActBottomHalf},
		{"bottom short edge, right", Point{500, 2}, "", ActBottomHalf},
		{"bottom short boundary", Point{100, 150}, "", ActBottomHalf},
		{"last third", Point{100, 200}, "", ActLastThird},
		{"last third boundary", Point{100, 300}, "", ActLastThird},
		{"center without prior", Point{100, 301}, "", ActCenterThird},
		{"center boundary keeps prior", Point{100, 600}, ActFirstThird, ActFirstTwoThirds},
		{"center grows last third", Point{100, 450}, ActLastThird, ActLastTwoThirds},
		{"center stays center", Point{100, 450}, ActCenterThird, ActCenterThird},
		{"top short edge, left", Point{100, 897}, "", ActTopHalf},
		{"top short edge, right", Point{500, 897}, "", ActTopHalf},
		{"top short boundary", Point{100, 750}, "", ActTopHalf},
		{"first third above middle", Point{100, 700}, "", ActFirstThird},
	})
	t.Run("ignored bottom-left short edge falls to last third", func(t *testing.T) {
		runCompoundCases(t, CompoundPortraitThirdsSide, frame, snapTestOpts(OptBottomLeftShort), []CompoundCase{
			{"left side", Point{100, 2}, "", ActLastThird},
			{"right side still snaps", Point{500, 2}, "", ActBottomHalf},
		})
	})
	t.Run("ignored bottom-right short edge falls to last third", func(t *testing.T) {
		runCompoundCases(t, CompoundPortraitThirdsSide, frame, snapTestOpts(OptBottomRightShort), []CompoundCase{
			{"right side", Point{500, 2}, "", ActLastThird},
			{"left side still snaps", Point{100, 2}, "", ActBottomHalf},
		})
	})
	t.Run("ignored top-left short edge falls to first third", func(t *testing.T) {
		runCompoundCases(t, CompoundPortraitThirdsSide, frame, snapTestOpts(OptTopLeftShort), []CompoundCase{
			{"left side", Point{100, 897}, "", ActFirstThird},
			{"right side still snaps", Point{500, 897}, "", ActTopHalf},
		})
	})
	t.Run("ignored top-right short edge falls to first third", func(t *testing.T) {
		runCompoundCases(t, CompoundPortraitThirdsSide, frame, snapTestOpts(OptTopRightShort), []CompoundCase{
			{"right side", Point{500, 897}, "", ActFirstThird},
			{"left side still snaps", Point{100, 897}, "", ActTopHalf},
		})
	})
}

func TestLeftTopBottomHalfCompound(t *testing.T) {
	// Landscape 1000 x 800: the short edges cover y <= 150 and y >= 650.
	frame := Frame{0, 0, 1000, 800}
	runCompoundCases(t, CompoundLeftTopBottomHalf, frame, snapTestOpts(), []CompoundCase{
		{"side", Point{2, 400}, "", ActLeftHalf},
		{"bottom short boundary", Point{500, 150}, "", ActBottomHalf},
		{"past bottom short", Point{500, 151}, "", ActLeftHalf},
		{"top short boundary", Point{500, 650}, "", ActTopHalf},
		{"past top short", Point{500, 649}, "", ActLeftHalf},
		{"top short ignores prior", Point{500, 797}, ActFirstThird, ActTopHalf},
	})
	runCompoundCases(t, CompoundLeftTopBottomHalf, frame, snapTestOpts(OptBottomLeftShort), []CompoundCase{
		{"ignored bottom-left short", Point{500, 2}, "", ActLeftHalf},
		{"top-left still snaps", Point{500, 797}, "", ActTopHalf},
	})
	runCompoundCases(t, CompoundLeftTopBottomHalf, frame, snapTestOpts(OptTopLeftShort), []CompoundCase{
		{"ignored top-left short", Point{500, 797}, "", ActLeftHalf},
		{"bottom-left still snaps", Point{500, 2}, "", ActBottomHalf},
	})
	t.Run("short edge size", func(t *testing.T) {
		opts := snapTestOpts()
		opts.ShortEdgeSize = 100
		runCompoundCases(t, CompoundLeftTopBottomHalf, frame, opts, []CompoundCase{
			{"bottom boundary at 105", Point{500, 105}, "", ActBottomHalf},
			{"past bottom boundary", Point{500, 106}, "", ActLeftHalf},
		})
	})
}

func TestRightTopBottomHalfCompound(t *testing.T) {
	frame := Frame{0, 0, 1000, 800}
	runCompoundCases(t, CompoundRightTopBottomHalf, frame, snapTestOpts(), []CompoundCase{
		{"side", Point{998, 400}, "", ActRightHalf},
		{"bottom short", Point{500, 2}, "", ActBottomHalf},
		{"top short", Point{500, 797}, "", ActTopHalf},
	})
	// Ignoring the left short edges does not change the right calculation.
	runCompoundCases(t, CompoundRightTopBottomHalf, frame, snapTestOpts(OptBottomLeftShort, OptTopLeftShort), []CompoundCase{
		{"bottom short still snaps", Point{500, 2}, "", ActBottomHalf},
	})
	runCompoundCases(t, CompoundRightTopBottomHalf, frame, snapTestOpts(OptBottomRightShort), []CompoundCase{
		{"ignored bottom-right short", Point{500, 2}, "", ActRightHalf},
		{"top-right still snaps", Point{500, 797}, "", ActTopHalf},
	})
	runCompoundCases(t, CompoundRightTopBottomHalf, frame, snapTestOpts(OptTopRightShort), []CompoundCase{
		{"ignored top-right short", Point{500, 797}, "", ActRightHalf},
		{"bottom-right still snaps", Point{500, 2}, "", ActBottomHalf},
	})
}

func TestHalvesCompound(t *testing.T) {
	// Width 900: the split is at MaxX - 450 = 450.
	runCompoundCases(t, CompoundHalves, Frame{0, 0, 900, 600}, snapTestOpts(), []CompoundCase{
		{"left", Point{449, 300}, "", ActLeftHalf},
		{"split point is right", Point{450, 300}, "", ActRightHalf},
		{"far left", Point{10, 10}, "", ActLeftHalf},
		{"far right", Point{890, 590}, "", ActRightHalf},
	})
}

func TestTopBottomHalvesCompound(t *testing.T) {
	// Portrait 600 x 900: halves are 450 high, and short edges are at y <= 150 and y >= 750.
	frame := Frame{0, 0, 600, 900}
	runCompoundCases(t, CompoundPortraitTopBottomHalves, frame, snapTestOpts(), []CompoundCase{
		{"bottom short", Point{100, 2}, "", ActBottomHalf},
		{"bottom half", Point{100, 400}, "", ActBottomHalf},
		{"bottom half boundary", Point{100, 450}, "", ActBottomHalf},
		{"top half", Point{100, 451}, "", ActTopHalf},
		{"top short", Point{500, 897}, "", ActTopHalf},
	})
	runCompoundCases(t, CompoundPortraitTopBottomHalves, frame, snapTestOpts(OptBottomLeftShort), []CompoundCase{
		{"ignored short falls to the middle split", Point{100, 2}, "", ActBottomHalf},
	})
	runCompoundCases(t, CompoundPortraitTopBottomHalves, frame, snapTestOpts(OptTopRightShort), []CompoundCase{
		{"ignored top-right short falls to the middle split", Point{500, 897}, "", ActTopHalf},
	})
	runCompoundCases(t, CompoundPortraitTopBottomHalves, frame, snapTestOpts(OptBottomLeftShort, OptTopRightShort), []CompoundCase{
		{"mid screen, both short edges ignored", Point{100, 300}, "", ActBottomHalf},
		{"upper left, top-right ignored", Point{100, 800}, "", ActTopHalf},
	})
}

func TestFourthsCompound(t *testing.T) {
	// Width 1000: quarters are 250 wide. Second column is 250 to 500, third is 500 to 750.
	frame := Frame{0, 0, 1000, 600}
	runCompoundCases(t, CompoundFourths, frame, snapTestOpts(), []CompoundCase{
		{"first fourth", Point{100, 300}, "", ActFirstFourth},
		{"first fourth boundary", Point{250, 300}, "", ActFirstFourth},
		{"second fourth", Point{251, 300}, "", ActSecondFourth},
		{"second column boundary is second fourth", Point{500, 300}, "", ActSecondFourth},
		{"first fourth grows to three fourths", Point{400, 300}, ActFirstFourth, ActFirstThreeFourths},
		{"first three fourths stays", Point{400, 300}, ActFirstThreeFourths, ActFirstThreeFourths},
		{"third fourth grows to center half", Point{400, 300}, ActThirdFourth, ActCenterHalf},
		{"last three fourths grows to center half", Point{400, 300}, ActLastThreeFourths, ActCenterHalf},
		{"center half stays center half", Point{400, 300}, ActCenterHalf, ActCenterHalf},
		{"last fourth gives second fourth", Point{400, 300}, ActLastFourth, ActSecondFourth},
		{"second fourth stays second fourth", Point{400, 300}, ActSecondFourth, ActSecondFourth},
		{"third fourth", Point{600, 300}, "", ActThirdFourth},
		{"last fourth grows to last three fourths", Point{600, 300}, ActLastFourth, ActLastThreeFourths},
		{"last three fourths stays", Point{600, 300}, ActLastThreeFourths, ActLastThreeFourths},
		{"second fourth grows to center half", Point{600, 300}, ActSecondFourth, ActCenterHalf},
		{"first three fourths grows to center half", Point{600, 300}, ActFirstThreeFourths, ActCenterHalf},
		{"first fourth stays a third fourth", Point{600, 300}, ActFirstFourth, ActThirdFourth},
		{"last fourth", Point{751, 300}, "", ActLastFourth},
		{"last fourth ignores prior", Point{751, 300}, ActThirdFourth, ActLastFourth},
		{"right edge", Point{1000, 300}, "", ActLastFourth},
	})
}

func TestTopSixthsCompound(t *testing.T) {
	// Width 900: thirds are 300 wide.
	frame := Frame{0, 0, 900, 600}
	runCompoundCases(t, CompoundTopSixths, frame, snapTestOpts(), []CompoundCase{
		{"no prior is maximize", Point{100, 300}, "", ActMaximize},
		{"no prior, right", Point{800, 300}, "", ActMaximize},
		{"left from top-left", Point{100, 300}, ActTopLeft, ActTopLeftSixth},
		{"left from top-left sixth", Point{100, 300}, ActTopLeftSixth, ActTopLeftSixth},
		{"left from top-center sixth", Point{100, 300}, ActTopCenterSixth, ActTopLeftSixth},
		{"left boundary from top-left", Point{300, 300}, ActTopLeft, ActTopLeftSixth},
		{"left from top-right is maximize", Point{100, 300}, ActTopRight, ActMaximize},
		{"right from top-right", Point{800, 300}, ActTopRight, ActTopRightSixth},
		{"right from top-right sixth", Point{800, 300}, ActTopRightSixth, ActTopRightSixth},
		{"right from top-center sixth", Point{800, 300}, ActTopCenterSixth, ActTopRightSixth},
		{"middle from top-left sixth", Point{450, 300}, ActTopLeftSixth, ActTopCenterSixth},
		{"middle from top-right sixth", Point{450, 300}, ActTopRightSixth, ActTopCenterSixth},
		{"middle from top-center sixth", Point{450, 300}, ActTopCenterSixth, ActTopCenterSixth},
		{"middle from top-left is maximize", Point{450, 300}, ActTopLeft, ActMaximize},
		// Upstream has no right-third check for a left prior, so these fall to center.
		{"right third from top-left sixth stays center", Point{800, 300}, ActTopLeftSixth, ActTopCenterSixth},
		{"left third from top-right sixth stays center", Point{100, 300}, ActTopRightSixth, ActTopCenterSixth},
	})
}

func TestBottomSixthsCompound(t *testing.T) {
	frame := Frame{0, 0, 900, 600}
	runCompoundCases(t, CompoundBottomSixths, frame, snapTestOpts(), []CompoundCase{
		{"no prior, left is first third", Point{100, 300}, "", ActFirstThird},
		{"no prior, middle is center third", Point{450, 300}, "", ActCenterThird},
		{"no prior, right is last third", Point{800, 300}, "", ActLastThird},
		{"left from bottom-left", Point{100, 300}, ActBottomLeft, ActBottomLeftSixth},
		{"left from bottom-left sixth", Point{100, 300}, ActBottomLeftSixth, ActBottomLeftSixth},
		{"left from bottom-center sixth", Point{100, 300}, ActBottomCenterSixth, ActBottomLeftSixth},
		{"middle from bottom-left sixth", Point{450, 300}, ActBottomLeftSixth, ActBottomCenterSixth},
		{"middle from bottom-right sixth", Point{450, 300}, ActBottomRightSixth, ActBottomCenterSixth},
		{"middle from bottom-center sixth", Point{450, 300}, ActBottomCenterSixth, ActBottomCenterSixth},
		// The right check has no upper bound, so a middle point with a bottom-right prior is right.
		{"middle from bottom-right is right sixth", Point{450, 300}, ActBottomRight, ActBottomRightSixth},
		{"right from bottom-right", Point{800, 300}, ActBottomRight, ActBottomRightSixth},
		{"right from bottom-center sixth", Point{800, 300}, ActBottomCenterSixth, ActBottomRightSixth},
		{"middle from top-left falls to thirds", Point{450, 300}, ActTopLeft, ActCenterThird},
		{"right from bottom-left sixth falls to thirds", Point{800, 300}, ActBottomLeftSixth, ActLastThird},
		{"left from top-left falls to thirds", Point{100, 300}, ActTopLeft, ActFirstThird},
	})
}

func TestTopEighthsCompound(t *testing.T) {
	// Width 1000: quarters are 250 wide, and the middle is at 500.
	frame := Frame{0, 0, 1000, 600}
	runCompoundCases(t, CompoundTopEighths, frame, snapTestOpts(), []CompoundCase{
		{"no prior is maximize", Point{100, 300}, "", ActMaximize},
		{"no prior, right", Point{900, 300}, "", ActMaximize},
		{"far left from top-left", Point{100, 300}, ActTopLeft, ActTopLeftEighth},
		{"far left from top-left eighth", Point{100, 300}, ActTopLeftEighth, ActTopLeftEighth},
		{"far left from top-center-left eighth", Point{100, 300}, ActTopCenterLeftEighth, ActTopLeftEighth},
		{"far left from top-right is maximize", Point{100, 300}, ActTopRight, ActMaximize},
		{"center-left from top-left eighth", Point{400, 300}, ActTopLeftEighth, ActTopCenterLeftEighth},
		{"center-left from top-center-left", Point{400, 300}, ActTopCenterLeftEighth, ActTopCenterLeftEighth},
		{"center-left from top-center-right", Point{400, 300}, ActTopCenterRightEighth, ActTopCenterLeftEighth},
		{"center-left from top-right is maximize", Point{400, 300}, ActTopRight, ActMaximize},
		{"center-right from top-center-left", Point{600, 300}, ActTopCenterLeftEighth, ActTopCenterRightEighth},
		{"center-right from top-right eighth", Point{600, 300}, ActTopRightEighth, ActTopCenterRightEighth},
		{"center-right from top-center-right", Point{600, 300}, ActTopCenterRightEighth, ActTopCenterRightEighth},
		{"center-right from top-left is maximize", Point{600, 300}, ActTopLeft, ActMaximize},
		{"far right from top-right", Point{900, 300}, ActTopRight, ActTopRightEighth},
		{"far right from top-center-right", Point{900, 300}, ActTopCenterRightEighth, ActTopRightEighth},
		{"far right from top-right eighth", Point{900, 300}, ActTopRightEighth, ActTopRightEighth},
		{"far right from top-left eighth is maximize", Point{900, 300}, ActTopLeftEighth, ActMaximize},
		{"midline boundary takes the left center", Point{500, 300}, ActTopLeftEighth, ActTopCenterLeftEighth},
		{"past midline from left eighth is maximize", Point{800, 300}, ActTopLeftEighth, ActMaximize},
	})
}

func TestBottomEighthsCompound(t *testing.T) {
	frame := Frame{0, 0, 1000, 600}
	runCompoundCases(t, CompoundBottomEighths, frame, snapTestOpts(), []CompoundCase{
		{"no prior, left is first third", Point{100, 300}, "", ActFirstThird},
		{"no prior, middle is center third", Point{600, 300}, "", ActCenterThird},
		{"no prior, right is last third", Point{900, 300}, "", ActLastThird},
		{"far left from bottom-left", Point{100, 300}, ActBottomLeft, ActBottomLeftEighth},
		{"far left from bottom-left eighth", Point{100, 300}, ActBottomLeftEighth, ActBottomLeftEighth},
		{"far left from bottom-center-left eighth", Point{100, 300}, ActBottomCenterLeftEighth, ActBottomLeftEighth},
		{"center-left from bottom-left eighth", Point{400, 300}, ActBottomLeftEighth, ActBottomCenterLeftEighth},
		{"center-left from bottom-center-right", Point{400, 300}, ActBottomCenterRightEighth, ActBottomCenterLeftEighth},
		{"center-right from bottom-center-left", Point{600, 300}, ActBottomCenterLeftEighth, ActBottomCenterRightEighth},
		{"center-right from bottom-right eighth", Point{600, 300}, ActBottomRightEighth, ActBottomCenterRightEighth},
		{"far right from bottom-right", Point{900, 300}, ActBottomRight, ActBottomRightEighth},
		{"far right from bottom-center-right", Point{900, 300}, ActBottomCenterRightEighth, ActBottomRightEighth},
		{"left from top-left falls to thirds", Point{100, 300}, ActTopLeft, ActFirstThird},
		{"center from top-left falls to thirds", Point{400, 300}, ActTopLeft, ActCenterThird},
		{"right from bottom-left eighth falls to thirds", Point{900, 300}, ActBottomLeftEighth, ActLastThird},
	})
}

// allCompounds lists every CompoundSnapArea raw value.
var allCompounds = []CompoundArea{
	CompoundLeftTopBottomHalf, CompoundRightTopBottomHalf, CompoundThirds,
	CompoundPortraitThirdsSide, CompoundHalves, CompoundTopSixths,
	CompoundBottomSixths, CompoundFourths, CompoundPortraitTopBottomHalves,
	CompoundTopEighths, CompoundBottomEighths,
}

func TestCompoundCalculationsAllRun(t *testing.T) {
	// Each calculation returns an area at the center of a landscape screen with no prior.
	frame := Frame{0, 0, 1000, 800}
	opts := snapTestOpts()
	for _, c := range allCompounds {
		{
			got := resolveCompound(c, frame, Point{500, 400}, "", opts)
			assert.NotEqualf(t, string(""), got, "compound %d returned nil at the center", c)
		}
	}
	{
		got := CompoundArea(0).Area(calc{frame: frame, opts: opts})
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
		got := CompoundThirds.CompatibleDirectionals()
		assert.Equalf(t, []Directional{DirTop, DirBottom}, got, "thirds directionals = %v", got)
	}
	{
		got := CompoundPortraitTopBottomHalves.CompatibleDirectionals()
		assert.Equalf(t, []Directional{DirLeft, DirRight}, got, "portrait halves directionals = %v", got)
	}
	{
		got := CompoundTopEighths.CompatibleOrientations()
		assert.Equalf(t, []Orientation{OrientationLandscape}, got, "top eighths orientation = %v", got)
	}
	{
		got := CompoundHalves.CompatibleOrientations()
		assert.Equalf(t, []Orientation{OrientationPortrait, OrientationLandscape}, got, "halves orientation = %v", got)
	}
}
