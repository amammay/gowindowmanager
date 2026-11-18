package main

import (
	"math"
	"testing"
)

// winAnimPlacementFor mirrors upstream WindowAnimationPlacementTests.placement(for:screen:),
// which derives the shared edges from the zone and the screen.
func winAnimPlacementFor(zone, screen Rect) winAnimPlacement {
	edges := winAnimSharedEdges(zone, screen, 0)
	return winAnimPlacement{screenFrame: screen, sharedEdges: &edges, constrainToScreen: true, gap: 0}
}

func winAnimNearly(a, b, tolerance float64) bool { return math.Abs(a-b) <= tolerance }

// TestWinAnimMinimumSizeKeepsEverySelectedEdgeAndCorner ports upstream
// WindowAnimationPlacementTests.testMinimumSizeKeepsEverySelectedEdgeAndCorner.
func TestWinAnimMinimumSizeKeepsEverySelectedEdgeAndCorner(t *testing.T) {
	screen := Rect{0, 29, 1403, 869}
	cases := []struct {
		zone   Rect
		size   winAnimSize
		origin winAnimPoint
	}{
		{Rect{702, 29, 701, 869}, winAnimSize{913, 869}, winAnimPoint{490, 29}},
		{Rect{0, 29, 701, 869}, winAnimSize{913, 869}, winAnimPoint{0, 29}},
		{Rect{0, 29, 1403, 434}, winAnimSize{1403, 600}, winAnimPoint{0, 29}},
		{Rect{0, 464, 1403, 434}, winAnimSize{1403, 600}, winAnimPoint{0, 298}},
		{Rect{0, 29, 701, 434}, winAnimSize{913, 600}, winAnimPoint{0, 29}},
		{Rect{702, 29, 701, 434}, winAnimSize{913, 600}, winAnimPoint{490, 29}},
		{Rect{0, 464, 701, 434}, winAnimSize{913, 600}, winAnimPoint{0, 298}},
		{Rect{702, 464, 701, 434}, winAnimSize{913, 600}, winAnimPoint{490, 298}},
	}
	for i, c := range cases {
		got := winAnimPlacementFor(c.zone, screen).frame(c.zone, c.size, screen, 1)
		if got.X != c.origin.X || got.Y != c.origin.Y {
			t.Errorf("case %d: origin = (%v, %v), want (%v, %v)", i, got.X, got.Y, c.origin.X, c.origin.Y)
		}
		if got.Width != c.size.Width || got.Height != c.size.Height {
			t.Errorf("case %d: size = (%v, %v), want (%v, %v)", i, got.Width, got.Height, c.size.Width, c.size.Height)
		}
	}
}

// TestWinAnimWidthLimitDoesNotReverseMotionOrJumpAtTheEnd ports
// testWidthLimitDoesNotReverseMotionOrJumpAtTheEnd.
func TestWinAnimWidthLimitDoesNotReverseMotionOrJumpAtTheEnd(t *testing.T) {
	screen := Rect{0, 29, 1403, 869}
	origin := Rect{100, 100, 1100, 650}
	target := Rect{702, 29, 701, 869}
	p := winAnimPlacementFor(target, screen)
	previous := origin
	for step := 1; step <= 100; step++ {
		tt := float64(step) / 100
		requested := Rect{
			X:      origin.X + (target.X-origin.X)*tt,
			Y:      origin.Y + (target.Y-origin.Y)*tt,
			Width:  origin.Width + (target.Width-origin.Width)*tt,
			Height: origin.Height + (target.Height-origin.Height)*tt,
		}
		size := winAnimSize{Width: math.Max(913, requested.Width), Height: requested.Height}
		got := p.frame(requested, size, origin, tt)
		if got.X < previous.X-0.001 {
			t.Fatalf("step %d: X went backwards: %v after %v", step, got.X, previous.X)
		}
		if math.Abs(got.X-previous.X) >= 7 {
			t.Fatalf("step %d: X jumped by %v", step, got.X-previous.X)
		}
		previous = got
	}
	if !winAnimNearly(previous.X, 490, 0.001) {
		t.Errorf("final X = %v, want 490", previous.X)
	}
}

// TestWinAnimMaximumAndAspectRatioSizesKeepTheRightEdgeAndVerticalCenter ports
// testMaximumAndAspectRatioSizesKeepTheRightEdgeAndVerticalCenter.
func TestWinAnimMaximumAndAspectRatioSizesKeepTheRightEdgeAndVerticalCenter(t *testing.T) {
	screen := Rect{0, 29, 1403, 869}
	target := Rect{702, 29, 701, 869}
	for _, size := range []winAnimSize{{600, 400}, {600, 450}} {
		got := winAnimPlacementFor(target, screen).frame(target, size, screen, 1)
		if got.maxX() != screen.maxX() {
			t.Errorf("size %v: maxX = %v, want %v", size, got.maxX(), screen.maxX())
		}
		if !winAnimNearly(got.Y+got.Height/2, screen.Y+screen.Height/2, 0.5) {
			t.Errorf("size %v: midY = %v, want about %v", size, got.Y+got.Height/2, screen.Y+screen.Height/2)
		}
		if got.Width != size.Width || got.Height != size.Height {
			t.Errorf("size %v: got size (%v, %v)", size, got.Width, got.Height)
		}
	}
}

// TestWinAnimCenteredLayoutCentersBothConstrainedDimensions ports
// testCenteredLayoutCentersBothConstrainedDimensions.
func TestWinAnimCenteredLayoutCentersBothConstrainedDimensions(t *testing.T) {
	screen := Rect{0, 29, 1403, 869}
	target := Rect{351, 129, 702, 669}
	got := winAnimPlacementFor(target, screen).frame(target, winAnimSize{913, 400}, screen, 1)
	if !winAnimNearly(got.X+got.Width/2, target.X+target.Width/2, 0.5) {
		t.Errorf("midX = %v, want about %v", got.X+got.Width/2, target.X+target.Width/2)
	}
	if !winAnimNearly(got.Y+got.Height/2, target.Y+target.Height/2, 0.5) {
		t.Errorf("midY = %v, want about %v", got.Y+got.Height/2, target.Y+target.Height/2)
	}
}

// TestWinAnimDockInsetsAndNegativeDisplayCoordinatesUseTheProvidedWorkArea ports
// testDockInsetsAndNegativeDisplayCoordinatesUseTheProvidedWorkArea.
func TestWinAnimDockInsetsAndNegativeDisplayCoordinatesUseTheProvidedWorkArea(t *testing.T) {
	screens := []Rect{
		{45, 29, 1395, 869},
		{0, 29, 1403, 869},
		{0, 29, 1440, 831},
		{-1600, -870, 1600, 900},
	}
	for _, screen := range screens {
		target := Rect{X: screen.X + screen.Width/2, Y: screen.Y, Width: screen.Width / 2, Height: screen.Height}
		got := winAnimPlacementFor(target, screen).frame(target, winAnimSize{913, 600}, screen, 1)
		if got.maxX() != screen.maxX() {
			t.Errorf("screen %v: maxX = %v, want %v", screen, got.maxX(), screen.maxX())
		}
		if !winAnimNearly(got.Y+got.Height/2, screen.Y+screen.Height/2, 0.5) {
			t.Errorf("screen %v: midY = %v, want about %v", screen, got.Y+got.Height/2, screen.Y+screen.Height/2)
		}
	}
}

// TestWinAnimInitiallyOutOfBoundsWindowIsNotClippedOnItsFirstFrame ports
// testInitiallyOutOfBoundsWindowIsNotClippedOnItsFirstFrame.
func TestWinAnimInitiallyOutOfBoundsWindowIsNotClippedOnItsFirstFrame(t *testing.T) {
	screen := Rect{0, 29, 1403, 869}
	origin := Rect{600, 29, 913, 700}
	target := Rect{702, 29, 701, 869}
	p := winAnimPlacementFor(target, screen)
	if got := p.frame(origin, winAnimSize{origin.Width, origin.Height}, origin, 0); got != origin {
		t.Errorf("first frame = %v, want %v", got, origin)
	}
	final := p.frame(target, winAnimSize{913, 869}, origin, 1)
	if final.maxX() != screen.maxX() {
		t.Errorf("final maxX = %v, want %v", final.maxX(), screen.maxX())
	}
}

// TestWinAnimConstrainFrameMatchesNormalWindowBounds ports testGapCorrectionMatchesNormalWindowBounds.
// Upstream's CGRect.null case has no Go equivalent; a non-finite frame is returned unchanged instead.
func TestWinAnimConstrainFrameMatchesNormalWindowBounds(t *testing.T) {
	screen := Rect{0, 29, 1403, 869}
	got := winAnimConstrainFrame(Rect{1000, 0, 600, 500}, screen, 10)
	if got.X != 793 || got.Y != 39 {
		t.Errorf("origin = (%v, %v), want (793, 39)", got.X, got.Y)
	}
	nonFinite := Rect{X: math.Inf(1), Y: math.Inf(1)}
	if got := winAnimConstrainFrame(nonFinite, screen, 10); got != nonFinite {
		t.Errorf("non-finite frame changed to %v", got)
	}
}

func TestWinAnimSharedEdgesUseUpstreamNames(t *testing.T) {
	screen := Rect{0, 29, 1403, 869}
	// Minimum Y is the visual top (AX minY), which upstream names .bottom.
	got := winAnimSharedEdges(Rect{0, 29, 1403, 434}, screen, 0)
	want := winAnimEdges{Left: true, Right: true, Bottom: true}
	if got != want {
		t.Errorf("sharedEdges = %+v, want %+v", got, want)
	}
	if winAnimSharedEdges(Rect{10, 40, 100, 100}, screen, 0) != (winAnimEdges{}) {
		t.Errorf("an interior rectangle should share no edges")
	}
}

func TestWinAnimAlignedInZoneTolerancePinsAndCenters(t *testing.T) {
	zone := Rect{1000, 0, 1000, 1200}
	// A window a point narrow keeps its X (within alignmentTolerance).
	narrow := winAnimAlignedInZone(Rect{1000, 0, 999, 1200}, zone, winAnimEdges{Left: true, Right: true, Top: true, Bottom: true})
	if narrow.X != 1000 {
		t.Errorf("narrow window X = %v, want 1000", narrow.X)
	}
	// A right-shared edge pins the window to the zone's maximum X.
	pinned := winAnimAlignedInZone(Rect{1000, 0, 600, 800}, zone, winAnimEdges{Right: true, Top: true})
	if pinned.X != 1400 {
		t.Errorf("right-pinned X = %v, want 1400", pinned.X)
	}
	// Top (maxY in AX space) pins the window to the bottom of the zone.
	bottom := winAnimAlignedInZone(Rect{1000, 0, 1000, 800}, zone, winAnimEdges{Top: true})
	if bottom.Y != 400 {
		t.Errorf("top-shared Y = %v, want 400", bottom.Y)
	}
	// No shared edges centers both axes with the rounding of upstream round().
	centered := winAnimAlignedInZone(Rect{1000, 0, 600, 801}, zone, winAnimEdges{})
	if centered.X != 1200 || centered.Y != 200 {
		t.Errorf("centered origin = (%v, %v), want (1200, 200)", centered.X, centered.Y)
	}
}

func TestWinAnimPositionBeforeGrowing(t *testing.T) {
	p := winAnimPlacement{screenFrame: Rect{0, 0, 1000, 800}, constrainToScreen: true}
	previous := Rect{700, 100, 200, 200}
	if _, moves := p.positionBeforeGrowing(previous, Rect{700, 100, 400, 200}); moves {
		t.Errorf("growing to the right without moving the origin should not move")
	}
	pos, moves := p.positionBeforeGrowing(previous, Rect{600, 100, 500, 200})
	if !moves || pos != (winAnimPoint{600, 100}) {
		t.Errorf("positionBeforeGrowing = %v, %v; want (600,100), true", pos, moves)
	}
	unconstrained := winAnimPlacement{screenFrame: Rect{0, 0, 1000, 800}}
	if _, moves := unconstrained.positionBeforeGrowing(previous, Rect{600, 100, 500, 200}); moves {
		t.Errorf("unconstrained placement should never move before growing")
	}
}

func TestWinAnimIntermediateFrameDoesNotOvershootTrajectory(t *testing.T) {
	p := winAnimPlacement{}
	previous := Rect{100, 0, 300, 300}
	requested := Rect{200, 0, 300, 300}
	// Without correction, a resolved X behind the trajectory is pulled onto it.
	if got := p.intermediateFrame(Rect{90, 0, 300, 300}, requested, previous, 0); got.X != 100 {
		t.Errorf("uncorrected X = %v, want 100", got.X)
	}
	// With a correction limit, the remaining difference is consumed gradually.
	if got := p.intermediateFrame(Rect{90, 0, 300, 300}, requested, previous, 50); got.X != 90 {
		t.Errorf("corrected X = %v, want 90", got.X)
	}
}

func TestWinAnimCoordinatedPositionHoldsOppositeEdge(t *testing.T) {
	p := winAnimPlacement{}
	previous := Rect{100, 0, 400, 300}
	origin := Rect{100, 0, 400, 300}
	destination := Rect{50, 0, 500, 300}
	// The left edge moves left as the width grows, so the position may not run past the right edge.
	if got := p.coordinatedPosition(winAnimPoint{60, 0}, winAnimSize{500, 300}, previous, origin, destination); got.X != 60 {
		t.Errorf("X = %v, want 60", got.X)
	}
	if got := p.coordinatedPosition(winAnimPoint{120, 0}, winAnimSize{500, 300}, previous, origin, destination); got.X != 100 {
		t.Errorf("X = %v, want 100", got.X)
	}
}

func TestWinAnimAnimationSizeUsesMinimumHint(t *testing.T) {
	requested := winAnimSize{300, 200}
	origin := winAnimSize{500, 400}
	if got := winAnimAnimationSize(requested, origin, nil); got != requested {
		t.Errorf("no hint: %v, want %v", got, requested)
	}
	hint := winAnimSize{400, 100}
	if got := winAnimAnimationSize(requested, origin, &hint); got != (winAnimSize{400, 200}) {
		t.Errorf("hint: %v, want {400 200}", got)
	}
	far := winAnimSize{600, 100}
	if got := winAnimAnimationSize(requested, origin, &far); got.Width != 300 {
		t.Errorf("hint above origin+2 must be ignored, got width %v", got.Width)
	}
}

func TestWinAnimSizeFeedbackFixedWidthAndHeight(t *testing.T) {
	var f winAnimSizeFeedback
	// The application keeps 600 x 300 whatever is requested, so both axes become fixed.
	steps := []struct {
		requested winAnimSize
		at        float64
	}{
		{winAnimSize{640, 400}, 0},
		{winAnimSize{620, 380}, 0.02},
		{winAnimSize{610, 360}, 0.04},
	}
	for _, s := range steps {
		actual := Rect{0, 0, 600, 300}
		f.observe(s.requested, actual, &actual, s.at)
	}
	if got := f.size(winAnimSize{610, 360}); got != (winAnimSize{600, 300}) {
		t.Errorf("size = %v, want {600 300}", got)
	}
}

func TestWinAnimSizeFeedbackAspectRatio(t *testing.T) {
	var f winAnimSizeFeedback
	steps := []struct {
		requested, actual winAnimSize
		at                float64
	}{
		{winAnimSize{800, 600}, winAnimSize{600, 450}, 0},
		{winAnimSize{700, 525}, winAnimSize{525, 393.75}, 0.02},
		{winAnimSize{650, 490}, winAnimSize{487.5, 365.625}, 0.04},
	}
	for _, s := range steps {
		actual := Rect{0, 0, s.actual.Width, s.actual.Height}
		f.observe(s.requested, actual, &actual, s.at)
	}
	got := f.size(winAnimSize{700, 500})
	// The 4:3 ratio caps the width at 500 * 4 / 3 and the height follows the width.
	if !winAnimNearly(got.Width, 500*4.0/3, 1e-9) || !winAnimNearly(got.Height, 500, 1e-9) {
		t.Errorf("size = %v, want about {666.667 500}", got)
	}
}

func TestWinAnimSizeFeedbackResetsWithoutServerAgreement(t *testing.T) {
	var f winAnimSizeFeedback
	actual := Rect{0, 0, 600, 300}
	f.observe(winAnimSize{640, 400}, actual, &actual, 0)
	f.observe(winAnimSize{620, 380}, actual, nil, 0.02)
	if len(f.observations) != 0 {
		t.Errorf("observations survived a missing server frame: %d", len(f.observations))
	}
}
