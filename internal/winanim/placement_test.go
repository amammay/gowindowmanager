package winanim

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

// PlacementFor mirrors upstream WindowAnimationPlacementTests.placement(for:screen:),
// which derives the shared edges from the zone and the screen.
func PlacementFor(zone, screen geometry.Rect) Placement {
	edges := SharedEdges(zone, screen, 0)
	return Placement{screenFrame: screen, sharedEdges: &edges, constrainToScreen: true, gap: 0}
}

func Nearly(a, b, tolerance float64) bool { return math.Abs(a-b) <= tolerance }

// TestMinimumSizeKeepsEverySelectedEdgeAndCorner ports upstream
// WindowAnimationPlacementTests.testMinimumSizeKeepsEverySelectedEdgeAndCorner.
func TestMinimumSizeKeepsEverySelectedEdgeAndCorner(t *testing.T) {
	screen := geometry.Rect{X: 0, Y: 29, Width: 1403, Height: 869}
	cases := []struct {
		name   string
		zone   geometry.Rect
		size   Size
		origin Point
	}{
		{"right half", geometry.Rect{X: 702, Y: 29, Width: 701, Height: 869}, Size{913, 869}, Point{490, 29}},
		{"left half", geometry.Rect{X: 0, Y: 29, Width: 701, Height: 869}, Size{913, 869}, Point{0, 29}},
		{"top half", geometry.Rect{X: 0, Y: 29, Width: 1403, Height: 434}, Size{1403, 600}, Point{0, 29}},
		{"bottom half", geometry.Rect{X: 0, Y: 464, Width: 1403, Height: 434}, Size{1403, 600}, Point{0, 298}},
		{"top left quarter", geometry.Rect{X: 0, Y: 29, Width: 701, Height: 434}, Size{913, 600}, Point{0, 29}},
		{"top right quarter", geometry.Rect{X: 702, Y: 29, Width: 701, Height: 434}, Size{913, 600}, Point{490, 29}},
		{"bottom left quarter", geometry.Rect{X: 0, Y: 464, Width: 701, Height: 434}, Size{913, 600}, Point{0, 298}},
		{"bottom right quarter", geometry.Rect{X: 702, Y: 464, Width: 701, Height: 434}, Size{913, 600}, Point{490, 298}},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := PlacementFor(c.zone, screen).frame(c.zone, c.size, screen, 1)
			assert.Falsef(t, got.X != c.origin.X || got.Y != c.origin.Y, "case %d: origin = (%v, %v), want (%v, %v)", i, got.X, got.Y, c.origin.X, c.origin.Y)
			assert.Falsef(t, got.Width != c.size.Width || got.Height != c.size.Height, "case %d: size = (%v, %v), want (%v, %v)", i, got.Width, got.Height, c.size.Width, c.size.Height)
		})
	}
}

// TestWidthLimitDoesNotReverseMotionOrJumpAtTheEnd ports
// testWidthLimitDoesNotReverseMotionOrJumpAtTheEnd.
func TestWidthLimitDoesNotReverseMotionOrJumpAtTheEnd(t *testing.T) {
	screen := geometry.Rect{X: 0, Y: 29, Width: 1403, Height: 869}
	origin := geometry.Rect{X: 100, Y: 100, Width: 1100, Height: 650}
	target := geometry.Rect{X: 702, Y: 29, Width: 701, Height: 869}
	p := PlacementFor(target, screen)
	previous := origin
	for step := 1; step <= 100; step++ {
		tt := float64(step) / 100
		requested := geometry.Rect{
			X:      origin.X + (target.X-origin.X)*tt,
			Y:      origin.Y + (target.Y-origin.Y)*tt,
			Width:  origin.Width + (target.Width-origin.Width)*tt,
			Height: origin.Height + (target.Height-origin.Height)*tt,
		}
		size := Size{Width: math.Max(913, requested.Width), Height: requested.Height}
		got := p.frame(requested, size, origin, tt)
		require.GreaterOrEqualf(t, got.X, previous.X-0.001, "step %d: X went backwards: %v after %v", step, got.X, previous.X)
		require.Lessf(t, math.Abs(got.X-previous.X), 7.0, "step %d: X jumped by %v", step, got.X-previous.X)
		previous = got
	}
	assert.Truef(t, Nearly(previous.X, 490, 0.001), "final X = %v, want 490", previous.X)
}

// TestMaximumAndAspectRatioSizesKeepTheRightEdgeAndVerticalCenter ports
// testMaximumAndAspectRatioSizesKeepTheRightEdgeAndVerticalCenter.
func TestMaximumAndAspectRatioSizesKeepTheRightEdgeAndVerticalCenter(t *testing.T) {
	screen := geometry.Rect{X: 0, Y: 29, Width: 1403, Height: 869}
	target := geometry.Rect{X: 702, Y: 29, Width: 701, Height: 869}
	for _, size := range []Size{{600, 400}, {600, 450}} {
		got := PlacementFor(target, screen).frame(target, size, screen, 1)
		if got.EndX() != screen.EndX() {
			assert.Failf(t, "test failure", "size %v: maxX = %v, want %v", size, got.EndX(), screen.EndX())
		}
		assert.Truef(t, Nearly(got.Y+got.Height/2, screen.Y+screen.Height/2, 0.5), "size %v: midY = %v, want about %v", size, got.Y+got.Height/2, screen.Y+screen.Height/2)
		assert.Falsef(t, got.Width != size.Width || got.Height != size.Height, "size %v: got size (%v, %v)", size, got.Width, got.Height)
	}
}

// TestCenteredLayoutCentersBothConstrainedDimensions ports
// testCenteredLayoutCentersBothConstrainedDimensions.
func TestCenteredLayoutCentersBothConstrainedDimensions(t *testing.T) {
	screen := geometry.Rect{X: 0, Y: 29, Width: 1403, Height: 869}
	target := geometry.Rect{X: 351, Y: 129, Width: 702, Height: 669}
	got := PlacementFor(target, screen).frame(target, Size{913, 400}, screen, 1)
	assert.Truef(t, Nearly(got.X+got.Width/2, target.X+target.Width/2, 0.5), "midX = %v, want about %v", got.X+got.Width/2, target.X+target.Width/2)
	assert.Truef(t, Nearly(got.Y+got.Height/2, target.Y+target.Height/2, 0.5), "midY = %v, want about %v", got.Y+got.Height/2, target.Y+target.Height/2)
}

// TestDockInsetsAndNegativeDisplayCoordinatesUseTheProvidedWorkArea ports
// testDockInsetsAndNegativeDisplayCoordinatesUseTheProvidedWorkArea.
func TestDockInsetsAndNegativeDisplayCoordinatesUseTheProvidedWorkArea(t *testing.T) {
	screens := []geometry.Rect{
		{X: 45, Y: 29, Width: 1395, Height: 869},
		{X: 0, Y: 29, Width: 1403, Height: 869},
		{X: 0, Y: 29, Width: 1440, Height: 831},
		{X: -1600, Y: -870, Width: 1600, Height: 900},
	}
	for _, screen := range screens {
		target := geometry.Rect{X: screen.X + screen.Width/2, Y: screen.Y, Width: screen.Width / 2, Height: screen.Height}
		got := PlacementFor(target, screen).frame(target, Size{913, 600}, screen, 1)
		if got.EndX() != screen.EndX() {
			assert.Failf(t, "test failure", "screen %v: maxX = %v, want %v", screen, got.EndX(), screen.EndX())
		}
		assert.Truef(t, Nearly(got.Y+got.Height/2, screen.Y+screen.Height/2, 0.5), "screen %v: midY = %v, want about %v", screen, got.Y+got.Height/2, screen.Y+screen.Height/2)
	}
}

// TestInitiallyOutOfBoundsWindowIsNotClippedOnItsFirstFrame ports
// testInitiallyOutOfBoundsWindowIsNotClippedOnItsFirstFrame.
func TestInitiallyOutOfBoundsWindowIsNotClippedOnItsFirstFrame(t *testing.T) {
	screen := geometry.Rect{X: 0, Y: 29, Width: 1403, Height: 869}
	origin := geometry.Rect{X: 600, Y: 29, Width: 913, Height: 700}
	target := geometry.Rect{X: 702, Y: 29, Width: 701, Height: 869}
	p := PlacementFor(target, screen)
	{
		got := p.frame(origin, Size{origin.Width, origin.Height}, origin, 0)
		assert.Equalf(t, origin, got, "first frame = %v, want %v", got, origin)
	}
	final := p.frame(target, Size{913, 869}, origin, 1)
	if final.EndX() != screen.EndX() {
		assert.Failf(t, "test failure", "final maxX = %v, want %v", final.EndX(), screen.EndX())
	}
}

// TestConstrainFrameMatchesNormalWindowBounds ports testGapCorrectionMatchesNormalWindowBounds.
// Upstream's CGRect.null case has no Go equivalent; a non-finite frame is returned unchanged instead.
func TestConstrainFrameMatchesNormalWindowBounds(t *testing.T) {
	screen := geometry.Rect{X: 0, Y: 29, Width: 1403, Height: 869}
	got := constrainFrame(geometry.Rect{X: 1000, Y: 0, Width: 600, Height: 500}, screen, 10)
	assert.Falsef(t, got.X != 793 || got.Y != 39, "origin = (%v, %v), want (793, 39)", got.X, got.Y)
	nonFinite := geometry.Rect{X: math.Inf(1), Y: math.Inf(1)}
	{
		got := constrainFrame(nonFinite, screen, 10)
		assert.Equalf(t, nonFinite, got, "non-finite frame changed to %v", got)
	}
}

func TestSharedEdgesUseUpstreamNames(t *testing.T) {
	screen := geometry.Rect{X: 0, Y: 29, Width: 1403, Height: 869}
	// Minimum Y is the visual top (AX minY), which upstream names .bottom.
	got := SharedEdges(geometry.Rect{X: 0, Y: 29, Width: 1403, Height: 434}, screen, 0)
	want := Edges{Left: true, Right: true, Bottom: true}
	assert.Equalf(t, want, got, "sharedEdges = %+v, want %+v", got, want)
	assert.Equalf(t, Edges{}, SharedEdges(geometry.Rect{X: 10, Y: 40, Width: 100, Height: 100}, screen, 0), "an interior rectangle should share no edges")
}

func TestAlignedInZoneTolerancePinsAndCenters(t *testing.T) {
	zone := geometry.Rect{X: 1000, Y: 0, Width: 1000, Height: 1200}
	// A window a point narrow keeps its X (within alignmentTolerance).
	narrow := alignedInZone(geometry.Rect{X: 1000, Y: 0, Width: 999, Height: 1200}, zone, Edges{Left: true, Right: true, Top: true, Bottom: true})
	assert.Equalf(t, float64(1000), narrow.X, "narrow window X = %v, want 1000", narrow.X)
	// A right-shared edge pins the window to the zone's maximum X.
	pinned := alignedInZone(geometry.Rect{X: 1000, Y: 0, Width: 600, Height: 800}, zone, Edges{Right: true, Top: true})
	assert.Equalf(t, float64(1400), pinned.X, "right-pinned X = %v, want 1400", pinned.X)
	// Top (maxY in AX space) pins the window to the bottom of the zone.
	bottom := alignedInZone(geometry.Rect{X: 1000, Y: 0, Width: 1000, Height: 800}, zone, Edges{Top: true})
	assert.Equalf(t, float64(400), bottom.Y, "top-shared Y = %v, want 400", bottom.Y)
	// No shared edges centers both axes with the rounding of upstream round().
	centered := alignedInZone(geometry.Rect{X: 1000, Y: 0, Width: 600, Height: 801}, zone, Edges{})
	assert.Falsef(t, centered.X != 1200 || centered.Y != 200, "centered origin = (%v, %v), want (1200, 200)", centered.X, centered.Y)
}

func TestPositionBeforeGrowing(t *testing.T) {
	p := Placement{screenFrame: geometry.Rect{X: 0, Y: 0, Width: 1000, Height: 800}, constrainToScreen: true}
	previous := geometry.Rect{X: 700, Y: 100, Width: 200, Height: 200}
	{
		_, moves := p.positionBeforeGrowing(previous, geometry.Rect{X: 700, Y: 100, Width: 400, Height: 200})
		assert.Falsef(t, moves, "growing to the right without moving the origin should not move")
	}
	pos, moves := p.positionBeforeGrowing(previous, geometry.Rect{X: 600, Y: 100, Width: 500, Height: 200})
	assert.Falsef(t, !moves || pos != (Point{600, 100}), "positionBeforeGrowing = %v, %v; want (600,100), true", pos, moves)
	unconstrained := Placement{screenFrame: geometry.Rect{X: 0, Y: 0, Width: 1000, Height: 800}}
	{
		_, moves := unconstrained.positionBeforeGrowing(previous, geometry.Rect{X: 600, Y: 100, Width: 500, Height: 200})
		assert.Falsef(t, moves, "unconstrained placement should never move before growing")
	}
}

func TestIntermediateFrameDoesNotOvershootTrajectory(t *testing.T) {
	p := Placement{}
	previous := geometry.Rect{X: 100, Y: 0, Width: 300, Height: 300}
	requested := geometry.Rect{X: 200, Y: 0, Width: 300, Height: 300}
	// Without correction, a resolved X behind the trajectory is pulled onto it.
	{
		got := p.intermediateFrame(geometry.Rect{X: 90, Y: 0, Width: 300, Height: 300}, requested, previous, 0)
		assert.Equalf(t, float64(100), got.X, "uncorrected X = %v, want 100", got.X)
	}
	// With a correction limit, the remaining difference is consumed gradually.
	{
		got := p.intermediateFrame(geometry.Rect{X: 90, Y: 0, Width: 300, Height: 300}, requested, previous, 50)
		assert.Equalf(t, float64(90), got.X, "corrected X = %v, want 90", got.X)
	}
}

func TestCoordinatedPositionHoldsOppositeEdge(t *testing.T) {
	p := Placement{}
	previous := geometry.Rect{X: 100, Y: 0, Width: 400, Height: 300}
	origin := geometry.Rect{X: 100, Y: 0, Width: 400, Height: 300}
	destination := geometry.Rect{X: 50, Y: 0, Width: 500, Height: 300}
	// The left edge moves left as the width grows, so the position may not run past the right edge.
	{
		got := p.coordinatedPosition(Point{60, 0}, Size{500, 300}, previous, origin, destination)
		assert.Equalf(t, float64(60), got.X, "X = %v, want 60", got.X)
	}
	{
		got := p.coordinatedPosition(Point{120, 0}, Size{500, 300}, previous, origin, destination)
		assert.Equalf(t, float64(100), got.X, "X = %v, want 100", got.X)
	}
}

func TestAnimationSizeUsesMinimumHint(t *testing.T) {
	requested := Size{300, 200}
	origin := Size{500, 400}
	{
		got := animationSize(requested, origin, nil)
		assert.Equalf(t, requested, got, "no hint: %v, want %v", got, requested)
	}
	hint := Size{400, 100}
	{
		got := animationSize(requested, origin, &hint)
		assert.Equalf(t, Size{400, 200}, got, "hint: %v, want {400 200}", got)
	}
	far := Size{600, 100}
	{
		got := animationSize(requested, origin, &far)
		assert.Equalf(t, float64(300), got.Width, "hint above origin+2 must be ignored, got width %v", got.Width)
	}
}

func TestSizeFeedbackFixedWidthAndHeight(t *testing.T) {
	var f sizeFeedback
	// The application keeps 600 x 300 whatever is requested, so both axes become fixed.
	steps := []struct {
		requested Size
		at        float64
	}{
		{Size{640, 400}, 0},
		{Size{620, 380}, 0.02},
		{Size{610, 360}, 0.04},
	}
	for _, s := range steps {
		actual := geometry.Rect{X: 0, Y: 0, Width: 600, Height: 300}
		f.observe(s.requested, actual, &actual, s.at)
	}
	{
		got := f.size(Size{610, 360})
		assert.Equalf(t, Size{600, 300}, got, "size = %v, want {600 300}", got)
	}
}

func TestSizeFeedbackAspectRatio(t *testing.T) {
	var f sizeFeedback
	steps := []struct {
		requested, actual Size
		at                float64
	}{
		{Size{800, 600}, Size{600, 450}, 0},
		{Size{700, 525}, Size{525, 393.75}, 0.02},
		{Size{650, 490}, Size{487.5, 365.625}, 0.04},
	}
	for _, s := range steps {
		actual := geometry.Rect{X: 0, Y: 0, Width: s.actual.Width, Height: s.actual.Height}
		f.observe(s.requested, actual, &actual, s.at)
	}
	got := f.size(Size{700, 500})
	// The 4:3 ratio caps the width at 500 * 4 / 3 and the height follows the width.
	assert.Falsef(t, !Nearly(got.Width, 500*4.0/3, 1e-9) || !Nearly(got.Height, 500, 1e-9), "size = %v, want about {666.667 500}", got)
}

func TestSizeFeedbackResetsWithoutServerAgreement(t *testing.T) {
	var f sizeFeedback
	actual := geometry.Rect{X: 0, Y: 0, Width: 600, Height: 300}
	f.observe(Size{640, 400}, actual, &actual, 0)
	f.observe(Size{620, 380}, actual, nil, 0.02)
	assert.Emptyf(t, f.observations, "observations survived a missing server frame: %d", len(f.observations))
}
