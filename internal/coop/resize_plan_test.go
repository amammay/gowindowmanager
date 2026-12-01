package coop

import (
	"github.com/amammay/gowindowmanager/internal/geometry"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Frames in these tests use the planner's space (y grows upward): the top edge
// is maxY and the bottom edge is minY. Expected values were derived by hand from
// CooperativeCornerResize.swift; where the upstream end-to-end suite
// (RectangleTests/CooperativeResizeExecutionTests.swift) pins the same geometry,
// the case says so.

var testScreen = Rect{X: 0, Y: 0, Width: 1200, Height: 900}

var testMinimum = Size{100, 100}

const testLayoutTolerance = 2.0

func minSize(width, height float64) *Size {
	return &Size{Width: width, Height: height}
}

func candidateOf(id uint32, frame Rect) Candidate {
	return Candidate{ID: id, Frame: frame}
}

func rectOK(got, want Rect) bool {
	const eps = 1e-9
	return math.Abs(got.X-want.X) < eps && math.Abs(got.Y-want.Y) < eps &&
		math.Abs(got.Width-want.Width) < eps && math.Abs(got.Height-want.Height) < eps
}

func expectRect(t *testing.T, label string, got, want Rect) {
	t.Helper()
	assert.Truef(t, rectOK(got, want), "%s = %+v, want %+v", label, got, want)
}

// expectAdjustments checks that exactly the wanted windows were adjusted,
// each to its wanted frame.
func expectAdjustments(t *testing.T, got []Adjustment, want map[uint32]Rect) {
	t.Helper()
	require.Lenf(t, got, len(want), "got %d adjustments %+v, want %d %+v", len(got), got, len(want), want)
	for _, adj := range got {
		wantFrame, ok := want[adj.ID]
		if !ok {
			assert.Failf(t, "test failure", "window %d adjusted unexpectedly to %+v", adj.ID, adj.NewFrame)
			continue
		}
		expectRect(t, "adjustment for window", adj.NewFrame, wantFrame)
	}
}

// --- Tolerances and frame predicates --------------------------------------

func TestCoopDetectionTolerance(t *testing.T) {
	tests := []struct {
		name   string
		screen Rect
		gap    float64
		want   float64
	}{
		{"1200 by 900 is 1.5 percent of the short side", Rect{X: 0, Y: 0, Width: 1200, Height: 900}, 0, 13.5},
		{"small screen floors at 8", Rect{X: 0, Y: 0, Width: 400, Height: 300}, 0, 8},
		{"large screen caps at 24", Rect{X: 0, Y: 0, Width: 3000, Height: 2000}, 0, 24},
		// Upstream ignores configuredGap; the tolerance is the same with a gap.
		{"configured gap does not change it", Rect{X: 0, Y: 0, Width: 1200, Height: 900}, 40, 13.5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			{
				got := DetectionTolerance(tt.screen, tt.gap)
				assert.LessOrEqualf(t, math.Abs(got-tt.want), 1e-9, "DetectionTolerance = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCoopCaptureTolerance(t *testing.T) {
	tests := []struct {
		name   string
		screen Rect
		axis   int
		want   float64
	}{
		// 8 percent of the width (horizontal) or height (vertical), clamped to [8, 96].
		{"horizontal uses width, 96 cap", Rect{X: 0, Y: 0, Width: 1200, Height: 900}, ExpansionHorizontal, 96},
		{"vertical uses height, 72", Rect{X: 0, Y: 0, Width: 1200, Height: 900}, ExpansionVertical, 72},
		{"narrow screen floors at 8", Rect{X: 0, Y: 0, Width: 100, Height: 900}, ExpansionHorizontal, 8},
		{"tall screen caps at 96", Rect{X: 0, Y: 0, Width: 1200, Height: 3000}, ExpansionVertical, 96},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			{
				got := CaptureTolerance(tt.screen, tt.axis)
				assert.LessOrEqualf(t, math.Abs(got-tt.want), 1e-9, "CaptureTolerance = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCoopFramesDiffer(t *testing.T) {
	base := Rect{X: 100, Y: 100, Width: 400, Height: 300}
	tests := []struct {
		name     string
		lhs, rhs Rect
		want     bool
	}{
		{"identical", base, base, false},
		{"origin moved beyond tolerance", base, Rect{X: 120, Y: 100, Width: 400, Height: 300}, true},
		{"origin moved within tolerance", base, Rect{X: 105, Y: 100, Width: 400, Height: 300}, false},
		{"width moved beyond tolerance", base, Rect{X: 100, Y: 100, Width: 415, Height: 300}, true},
		// Exactly at the tolerance is not beyond it (strict >).
		{"width moved exactly to tolerance", base, Rect{X: 100, Y: 100, Width: 410, Height: 300}, false},
		{"height moved within tolerance", base, Rect{X: 100, Y: 100, Width: 400, Height: 305}, false},
		{"null and null are equal", geometry.NullRect(), geometry.NullRect(), false},
		{"null and frame differ", geometry.NullRect(), base, true},
		{"frame and null differ", base, geometry.NullRect(), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			{
				got := framesDiffer(tt.lhs, tt.rhs, 10)
				assert.Equalf(t, tt.want, got, "framesDiffer = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCoopFrameNeedsApplication(t *testing.T) {
	solved := Rect{X: 0, Y: 0, Width: 600, Height: 900}
	tests := []struct {
		name    string
		current Rect
		want    bool
	}{
		{"matches the solved frame", Rect{X: 0, Y: 0, Width: 600, Height: 900}, false},
		// -10 is outside the screen but within the detection tolerance of 13.5.
		{"outside the screen only within tolerance", Rect{X: -10, Y: 0, Width: 600, Height: 900}, false},
		{"outside the screen beyond tolerance", Rect{X: -20, Y: 0, Width: 600, Height: 900}, true},
		{"width off by 50", Rect{X: 0, Y: 0, Width: 650, Height: 900}, true},
		{"width off by 5", Rect{X: 0, Y: 0, Width: 605, Height: 900}, false},
		{"null current frame is never applied", geometry.NullRect(), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FrameNeedsApplication(tt.current, solved, testScreen, DetectionTolerance(testScreen, 0))
			assert.Equalf(t, tt.want, got, "FrameNeedsApplication = %v, want %v", got, tt.want)
		})
	}
}

// --- Edge and side detection ----------------------------------------------

func TestCoopMovedEdgeFrom(t *testing.T) {
	const tol = 13.5
	tests := []struct {
		name     string
		old, new Rect
		axis     int
		want     MovedEdge
		ok       bool
	}{
		{"right edge grows", Rect{X: 0, Y: 0, Width: 600, Height: 900}, Rect{X: 0, Y: 0, Width: 800, Height: 900}, ExpansionHorizontal, edgeRight, true},
		{"left edge grows", Rect{X: 600, Y: 0, Width: 600, Height: 900}, Rect{X: 400, Y: 0, Width: 800, Height: 900}, ExpansionHorizontal, edgeLeft, true},
		{"top edge grows", Rect{X: 0, Y: 0, Width: 600, Height: 450}, Rect{X: 0, Y: 0, Width: 600, Height: 600}, ExpansionVertical, edgeTop, true},
		{"bottom edge grows", Rect{X: 0, Y: 450, Width: 600, Height: 450}, Rect{X: 0, Y: 250, Width: 600, Height: 650}, ExpansionVertical, edgeBottom, true},
		{"both horizontal edges move", Rect{X: 0, Y: 0, Width: 600, Height: 900}, Rect{X: 100, Y: 0, Width: 700, Height: 900}, ExpansionHorizontal, 0, false},
		{"no horizontal edge moves", Rect{X: 0, Y: 0, Width: 600, Height: 900}, Rect{X: 0, Y: 0, Width: 600, Height: 900}, ExpansionHorizontal, 0, false},
		// 5 points is within tolerance; exactly 13.5 is not beyond it (strict >).
		{"move within tolerance", Rect{X: 0, Y: 0, Width: 600, Height: 900}, Rect{X: 5, Y: 0, Width: 595, Height: 900}, ExpansionHorizontal, 0, false},
		{"move exactly at tolerance", Rect{X: 0, Y: 0, Width: 600, Height: 900}, Rect{X: 13.5, Y: 0, Width: 586.5, Height: 900}, ExpansionHorizontal, 0, false},
		// The vertical axis ignores horizontal moves.
		{"horizontal move on vertical axis", Rect{X: 0, Y: 0, Width: 600, Height: 900}, Rect{X: 0, Y: 0, Width: 800, Height: 900}, ExpansionVertical, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := movedEdgeFrom(tt.old, tt.new, tt.axis, tol)
			assert.Falsef(t, ok != tt.ok || (ok && got != tt.want), "movedEdgeFrom = (%v, %v), want (%v, %v)", got, ok, tt.want, tt.ok)
		})
	}
}

func TestCoopIsSideSwitch(t *testing.T) {
	const tol = 13.5
	tests := []struct {
		name     string
		old, new Rect
		axis     int
		want     bool
	}{
		{"left half to right half", Rect{X: 0, Y: 0, Width: 600, Height: 900}, Rect{X: 600, Y: 0, Width: 600, Height: 900}, ExpansionHorizontal, true},
		{"bottom half to top half", Rect{X: 0, Y: 0, Width: 1200, Height: 450}, Rect{X: 0, Y: 450, Width: 1200, Height: 450}, ExpansionVertical, true},
		{"grow right is a resize", Rect{X: 0, Y: 0, Width: 600, Height: 900}, Rect{X: 0, Y: 0, Width: 800, Height: 900}, ExpansionHorizontal, false},
		// Only the left edge moved; the right edge is in place, so no side switch.
		{"left edge only", Rect{X: 0, Y: 0, Width: 600, Height: 900}, Rect{X: 20, Y: 0, Width: 580, Height: 900}, ExpansionHorizontal, false},
		{"grow up is a resize", Rect{X: 0, Y: 0, Width: 1200, Height: 450}, Rect{X: 0, Y: 0, Width: 1200, Height: 600}, ExpansionVertical, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			{
				got := IsSideSwitch(tt.old, tt.new, tt.axis, tol)
				assert.Equalf(t, tt.want, got, "IsSideSwitch = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCoopFocusedWindowIsExpanding(t *testing.T) {
	tests := []struct {
		name     string
		old, new Rect
		axis     int
		want     bool
	}{
		{"width grows horizontally", Rect{X: 0, Y: 0, Width: 600, Height: 900}, Rect{X: 0, Y: 0, Width: 800, Height: 900}, ExpansionHorizontal, true},
		{"width shrinks horizontally", Rect{X: 0, Y: 0, Width: 800, Height: 900}, Rect{X: 0, Y: 0, Width: 600, Height: 900}, ExpansionHorizontal, false},
		{"width unchanged horizontally", Rect{X: 0, Y: 0, Width: 600, Height: 900}, Rect{X: 0, Y: 0, Width: 600, Height: 900}, ExpansionHorizontal, false},
		{"height alone does not count horizontally", Rect{X: 0, Y: 0, Width: 600, Height: 900}, Rect{X: 0, Y: 0, Width: 600, Height: 1000}, ExpansionHorizontal, false},
		{"height grows vertically", Rect{X: 0, Y: 0, Width: 1200, Height: 450}, Rect{X: 0, Y: 0, Width: 1200, Height: 600}, ExpansionVertical, true},
		{"height shrinks vertically", Rect{X: 0, Y: 0, Width: 1200, Height: 600}, Rect{X: 0, Y: 0, Width: 1200, Height: 450}, ExpansionVertical, false},
		{"width alone does not count vertically", Rect{X: 0, Y: 0, Width: 600, Height: 450}, Rect{X: 0, Y: 0, Width: 800, Height: 450}, ExpansionVertical, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			{
				got := FocusedWindowIsExpanding(tt.old, tt.new, tt.axis)
				assert.Equalf(t, tt.want, got, "FocusedWindowIsExpanding = %v, want %v", got, tt.want)
			}
		})
	}
}

// --- Clamp, rounding and gap helpers ---------------------------------------

func TestCoopClampFollowsUpstreamForInvertedRange(t *testing.T) {
	tests := []struct {
		name          string
		value, lo, hi float64
		want          float64
	}{
		{"inside", 5, 0, 10, 5},
		{"below", -1, 0, 10, 0},
		{"above", 11, 0, 10, 10},
		// Inverted range: below lo gives lo, anything else gives hi.
		{"inverted, value below lo", 5, 10, 3, 10},
		{"inverted, value above lo", 20, 10, 3, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			{
				got := clamp(tt.value, tt.lo, tt.hi)
				assert.Equalf(t, tt.want, got, "clamp(%v, %v, %v) = %v, want %v", tt.value, tt.lo, tt.hi, got, tt.want)
			}
		})
	}
}

func TestCoopRoundedEdgeUsesWholePoints(t *testing.T) {
	tests := []struct {
		name                     string
		edge, legalMin, legalMax float64
		want                     float64
	}{
		{"rounds to nearest", 100.4, 0, 1000, 100},
		{"rounds half away from zero", 100.5, 0, 1000, 101},
		// 90.4 rounds to 90, which is below the first whole point of [100.2, 200], 101.
		{"clamps a rounded edge up to the whole-point range", 90.4, 100.2, 200, 101},
		{"clamps a rounded edge down to the whole-point range", 300.4, 100.2, 200.8, 200},
		// No whole point lies in [100.2, 100.8]: ceil 101 > floor 100, so the rounded edge is returned.
		{"empty whole-point range returns the rounded edge", 100.4, 100.2, 100.8, 100},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			{
				got := roundedEdge(tt.edge, tt.legalMin, tt.legalMax)
				assert.Equalf(t, tt.want, got, "roundedEdge = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCoopRoundedFrameInsideVisibleFrame(t *testing.T) {
	// Values round first: (-3.4, 0.6, 1210.2, 899.6) becomes (-3, 1, 1210, 900).
	// The left edge is cropped by 3 to 0 (width 1207), the right edge is cropped
	// to 1200 (width 1200), and the top edge at 901 is cropped to 900 (height 899).
	got := roundedFrameInsideVisibleFrame(Rect{X: -3.4, Y: 0.6, Width: 1210.2, Height: 899.6}, testScreen)
	expectRect(t, "rounded and cropped", got, Rect{X: 0, Y: 1, Width: 1200, Height: 899})
}

func TestCoopFrameWithMinimumSizeGrowsPerpendicularDimension(t *testing.T) {
	// Horizontal resize axis enforces the minimum height. A 10-point frame at
	// y 850 grows to 100, and because its top would reach 950 it moves down to 800.
	got := frameWithMinimumSize(Rect{X: 0, Y: 850, Width: 600, Height: 10}, Size{100, 100}, ExpansionHorizontal, testScreen)
	expectRect(t, "grown frame", got, Rect{X: 0, Y: 800, Width: 600, Height: 100})
	// A frame already at least the minimum is unchanged.
	expectRect(t, "unchanged", frameWithMinimumSize(Rect{X: 0, Y: 0, Width: 600, Height: 300}, Size{100, 100}, ExpansionHorizontal, testScreen), Rect{X: 0, Y: 0, Width: 600, Height: 300})
}

func TestCoopOuterEdgesRespectGap(t *testing.T) {
	// Visible span 0...1200.
	minTests := []struct {
		name      string
		candidate float64
		gap       float64
		want      float64
	}{
		{"nearer the visible edge snaps to it", 10, 30, 0},
		{"nearer the gap line snaps to the gap", 25, 30, 30},
		{"exactly between snaps to the gap line", 15, 30, 30},
		{"zero gap always uses the visible edge", 25, 0, 0},
	}
	for _, tt := range minTests {
		t.Run("outerMin "+tt.name, func(t *testing.T) {
			{
				got := outerMin(tt.candidate, 0, 1200, tt.gap)
				assert.Equalf(t, tt.want, got, "outerMin(%v, gap %v) = %v, want %v", tt.candidate, tt.gap, got, tt.want)
			}
		})
	}

	maxTests := []struct {
		name      string
		candidate float64
		gap       float64
		want      float64
	}{
		{"nearer the visible edge snaps to it", 1190, 30, 1200},
		{"nearer the gap line snaps to the gap", 1180, 30, 1170},
		{"zero gap always uses the visible edge", 1180, 0, 1200},
	}
	for _, tt := range maxTests {
		t.Run("outerMax "+tt.name, func(t *testing.T) {
			{
				got := outerMax(tt.candidate, 0, 1200, tt.gap)
				assert.Equalf(t, tt.want, got, "outerMax(%v, gap %v) = %v, want %v", tt.candidate, tt.gap, got, tt.want)
			}
		})
	}

	// The gap clamps to half the visible span: 500 becomes 50 on a 100-point screen.
	{
		got := outerMin(10, 0, 100, 500)
		assert.Equalf(t, float64(0), got, "outerMin with oversized gap, near the visible edge = %v, want 0", got)
	}
	{
		got := outerMin(40, 0, 100, 500)
		assert.Equalf(t, float64(50), got, "outerMin with oversized gap, near the clamped gap line = %v, want 50", got)
	}
}

func TestCoopEffectiveMinimumSize(t *testing.T) {
	planned := Rect{X: 800, Y: 0, Width: 400, Height: 900}
	tests := []struct {
		name   string
		base   Size
		actual Rect
		want   Size
	}{
		{"actual matches plan keeps base", Size{100, 100}, Rect{X: 800, Y: 0, Width: 400, Height: 900}, Size{100, 100}},
		{"larger width raises the minimum", Size{100, 100}, Rect{X: 800, Y: 0, Width: 500, Height: 900}, Size{500, 100}},
		// Within the layout tolerance of 2 points, the difference is not a refusal.
		{"width within layout tolerance keeps base", Size{100, 100}, Rect{X: 800, Y: 0, Width: 401, Height: 900}, Size{100, 100}},
		{"larger base wins over a smaller refusal", Size{600, 100}, Rect{X: 800, Y: 0, Width: 500, Height: 900}, Size{600, 100}},
		{"null actual keeps base", Size{100, 100}, geometry.NullRect(), Size{100, 100}},
		{"base is normalized to at least one point", Size{0.5, -3}, Rect{X: 800, Y: 0, Width: 400, Height: 900}, Size{1, 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			{
				got := effectiveMinimumSize(tt.base, planned, tt.actual, testLayoutTolerance)
				assert.Equalf(t, tt.want, got, "effectiveMinimumSize = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// --- Planning -----------------------------------------------------------------

func TestCoopPlanSideBySideNeighborGivesWayAndTakesRoom(t *testing.T) {
	const tol = 13.5
	// Upstream e2e testRepeatedSideActionCyclesAndOrdersWritesByDirection (expanding and shrinking).
	tests := []struct {
		name         string
		old, new     Rect
		neighbor     Rect
		wantFocused  Rect
		wantNeighbor Rect
	}{
		{
			name:         "focused grows right, neighbor shrinks from the left",
			old:          Rect{X: 0, Y: 0, Width: 600, Height: 900},
			new:          Rect{X: 0, Y: 0, Width: 800, Height: 900},
			neighbor:     Rect{X: 600, Y: 0, Width: 600, Height: 900},
			wantFocused:  Rect{X: 0, Y: 0, Width: 800, Height: 900},
			wantNeighbor: Rect{X: 800, Y: 0, Width: 400, Height: 900},
		},
		{
			name:         "focused shrinks, neighbor takes the room back",
			old:          Rect{X: 0, Y: 0, Width: 800, Height: 900},
			new:          Rect{X: 0, Y: 0, Width: 400, Height: 900},
			neighbor:     Rect{X: 800, Y: 0, Width: 400, Height: 900},
			wantFocused:  Rect{X: 0, Y: 0, Width: 400, Height: 900},
			wantNeighbor: Rect{X: 400, Y: 0, Width: 800, Height: 900},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := Plan(tt.old, tt.new, testScreen,
				[]Candidate{candidateOf(1, tt.neighbor)}, ExpansionHorizontal, tol,
				testMinimum, PlanOptions{})
			require.NotNil(t, plan, "plan = nil, want a plan")
			expectRect(t, "focused", plan.FocusedFrame, tt.wantFocused)
			expectAdjustments(t, plan.Adjustments, map[uint32]Rect{1: tt.wantNeighbor})
			if plan.Adjustments[0].Kind != KindAdjacent {
				assert.Failf(t, "test failure", "neighbor kind = %v, want adjacent", plan.Adjustments[0].Kind)
			}
		})
	}
}

func TestCoopPlanBottomLeftCornerGrowsUpIntoNeighbor(t *testing.T) {
	// Upstream e2e testRepeatedCornerActionResizesNeighborBeforeExpandingFocusedWindow:
	// the bottom-left window (0,0,600,450) grows its top edge to 600, and the
	// window above (0,450,600,450) shrinks to (0,600,600,300).
	plan := Plan(Rect{X: 0, Y: 0, Width: 600, Height: 450}, Rect{X: 0, Y: 0, Width: 600, Height: 600}, testScreen,
		[]Candidate{candidateOf(1, Rect{X: 0, Y: 450, Width: 600, Height: 450})}, ExpansionVertical,
		DetectionTolerance(testScreen, 0), testMinimum, PlanOptions{})
	require.NotNil(t, plan, "plan = nil, want a plan")
	expectRect(t, "focused", plan.FocusedFrame, Rect{X: 0, Y: 0, Width: 600, Height: 600})
	expectAdjustments(t, plan.Adjustments, map[uint32]Rect{1: {X: 0, Y: 600, Width: 600, Height: 300}})
}

func TestCoopPlanMatchingWindowAndAdjacentNeighborOrder(t *testing.T) {
	// A window matching the focused frame (stacked) and an adjacent neighbor. The
	// adjustments list matching windows first, then adjacent ones.
	old := Rect{X: 0, Y: 0, Width: 600, Height: 900}
	stacked := Rect{X: 0, Y: 0, Width: 600, Height: 900}
	neighbor := Rect{X: 600, Y: 0, Width: 600, Height: 900}
	plan := Plan(old, Rect{X: 0, Y: 0, Width: 800, Height: 900}, testScreen,
		[]Candidate{candidateOf(2, neighbor), candidateOf(3, stacked)}, ExpansionHorizontal,
		DetectionTolerance(testScreen, 0), testMinimum, PlanOptions{})
	require.NotNil(t, plan, "plan = nil, want a plan")
	expectRect(t, "focused", plan.FocusedFrame, Rect{X: 0, Y: 0, Width: 800, Height: 900})
	if len(plan.Adjustments) != 2 {
		require.FailNowf(t, "test failure", "got %d adjustments, want 2", len(plan.Adjustments))
	}
	if plan.Adjustments[0].ID != 3 || plan.Adjustments[0].Kind != KindMatchingFocusedFrame {
		assert.Failf(t, "test failure", "first adjustment = %+v, want matching window 3", plan.Adjustments[0])
	}
	if plan.Adjustments[1].ID != 2 || plan.Adjustments[1].Kind != KindAdjacent {
		assert.Failf(t, "test failure", "second adjustment = %+v, want adjacent window 2", plan.Adjustments[1])
	}
	expectRect(t, "matching window", plan.Adjustments[0].NewFrame, Rect{X: 0, Y: 0, Width: 800, Height: 900})
	expectRect(t, "adjacent window", plan.Adjustments[1].NewFrame, Rect{X: 800, Y: 0, Width: 400, Height: 900})
}

func TestCoopPlanNeighborMinimumClampsGrowth(t *testing.T) {
	// The neighbor's minimum width is 300, so the shared edge stops at 900 even
	// though the request is 1000. Neighbor: (900,0,300,900).
	plan := Plan(Rect{X: 0, Y: 0, Width: 600, Height: 900}, Rect{X: 0, Y: 0, Width: 1000, Height: 900}, testScreen,
		[]Candidate{{ID: 1, Frame: Rect{X: 600, Y: 0, Width: 600, Height: 900}, MinimumSize: minSize(300, 100)}},
		ExpansionHorizontal, DetectionTolerance(testScreen, 0), testMinimum, PlanOptions{})
	require.NotNil(t, plan, "plan = nil, want a plan")
	expectRect(t, "focused", plan.FocusedFrame, Rect{X: 0, Y: 0, Width: 900, Height: 900})
	expectAdjustments(t, plan.Adjustments, map[uint32]Rect{1: {X: 900, Y: 0, Width: 300, Height: 900}})
}

func TestCoopPlanNeighborMinimumBlocksMoveAtLeftEdge(t *testing.T) {
	// The focused window (right half) grows left to the screen edge, but the
	// neighbor on the left needs at least 300 points, so the shared edge stops at 300.
	plan := Plan(Rect{X: 600, Y: 0, Width: 600, Height: 900}, Rect{X: 0, Y: 0, Width: 1200, Height: 900}, testScreen,
		[]Candidate{{ID: 1, Frame: Rect{X: 0, Y: 0, Width: 600, Height: 900}, MinimumSize: minSize(300, 100)}},
		ExpansionHorizontal, DetectionTolerance(testScreen, 0), testMinimum, PlanOptions{})
	require.NotNil(t, plan, "plan = nil, want a plan")
	expectRect(t, "focused", plan.FocusedFrame, Rect{X: 300, Y: 0, Width: 900, Height: 900})
	expectAdjustments(t, plan.Adjustments, map[uint32]Rect{1: {X: 0, Y: 0, Width: 300, Height: 900}})
}

func TestCoopPlanFocusedMinimumClampsRequestedTarget(t *testing.T) {
	// Upstream e2e testReportedFocusedMinimumRevisesTheRequestedTarget: the focused
	// window cannot be narrower than 700, so a request for 400 is held at 700 and
	// the neighbor takes (700,0,500,900).
	plan := Plan(Rect{X: 0, Y: 0, Width: 800, Height: 900}, Rect{X: 0, Y: 0, Width: 400, Height: 900}, testScreen,
		[]Candidate{candidateOf(1, Rect{X: 800, Y: 0, Width: 400, Height: 900})}, ExpansionHorizontal,
		DetectionTolerance(testScreen, 0), testMinimum,
		PlanOptions{FocusedMinimumSize: minSize(700, 100)})
	require.NotNil(t, plan, "plan = nil, want a plan")
	expectRect(t, "focused", plan.FocusedFrame, Rect{X: 0, Y: 0, Width: 700, Height: 900})
	expectAdjustments(t, plan.Adjustments, map[uint32]Rect{1: {X: 700, Y: 0, Width: 500, Height: 900}})
}

func TestCoopPlanGapDecidesWhetherNeighborTouchesTheEdge(t *testing.T) {
	const tol = 13.5
	// Focused window (0,0,570,900) with a 30-point gap to the neighbor at x 600.
	old := Rect{X: 0, Y: 0, Width: 570, Height: 900}
	grown := Rect{X: 0, Y: 0, Width: 790, Height: 900}
	neighbor := Rect{X: 600, Y: 0, Width: 600, Height: 900}

	t.Run("gap 30 touches the neighbor and keeps the gap", func(t *testing.T) {
		// Touch: |(600-570)-30| = 0. The neighbor's edge moves to 790+30 = 820 and
		// its maximum stays at the screen edge.
		plan := Plan(old, grown, testScreen, []Candidate{candidateOf(1, neighbor)},
			ExpansionHorizontal, tol, testMinimum, PlanOptions{GapSize: 30})
		require.NotNil(t, plan, "plan = nil, want a plan")
		expectRect(t, "focused", plan.FocusedFrame, Rect{X: 0, Y: 0, Width: 790, Height: 900})
		expectAdjustments(t, plan.Adjustments, map[uint32]Rect{1: {X: 820, Y: 0, Width: 380, Height: 900}})
	})

	t.Run("gap 0 does not touch, so the neighbor is captured by boundary crossing", func(t *testing.T) {
		// Touch: |(600-570)-0| = 30 > 13.5, so no. The neighbor crosses the target
		// boundary at 790 and is captured as adjacent, with no gap: (790,0,410,900).
		// That shows the gap changes which path captures the neighbor and where it lands.
		plan := Plan(old, grown, testScreen, []Candidate{candidateOf(1, neighbor)},
			ExpansionHorizontal, tol, testMinimum, PlanOptions{GapSize: 0})
		require.NotNil(t, plan, "plan = nil, want a plan")
		expectRect(t, "focused", plan.FocusedFrame, Rect{X: 0, Y: 0, Width: 790, Height: 900})
		expectAdjustments(t, plan.Adjustments, map[uint32]Rect{1: {X: 790, Y: 0, Width: 410, Height: 900}})
	})
}

func TestCoopPlanNilWhenNothingIsAffected(t *testing.T) {
	const tol = 13.5
	old := Rect{X: 0, Y: 0, Width: 600, Height: 900}
	grown := Rect{X: 0, Y: 0, Width: 800, Height: 900}
	horizontal := ExpansionHorizontal
	tests := []struct {
		name       string
		old, new   Rect
		candidates []Candidate
	}{
		{"no candidates", old, grown, nil},
		{"far window neither touches nor is captured", old, grown,
			[]Candidate{candidateOf(7, Rect{X: 1000, Y: 0, Width: 200, Height: 900})}},
		{"null candidate frame is excluded", old, grown,
			[]Candidate{candidateOf(7, geometry.NullRect())}},
		{"candidate off the visible frame is excluded", old, grown,
			[]Candidate{candidateOf(7, Rect{X: 1300, Y: 0, Width: 100, Height: 900})}},
		{"no edge moved", old, old, []Candidate{candidateOf(1, Rect{X: 600, Y: 0, Width: 600, Height: 900})}},
		{"null focused frame", geometry.NullRect(), grown, []Candidate{candidateOf(1, Rect{X: 600, Y: 0, Width: 600, Height: 900})}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			{
				plan := Plan(tt.old, tt.new, testScreen, tt.candidates, horizontal, tol,
					testMinimum, PlanOptions{})
				assert.Nilf(t, plan, "plan = %+v, want nil", plan)
			}
		})
	}
}

func TestCoopPlanQuadrantsAffectHorizontalAndVerticalNeighbors(t *testing.T) {
	const tol = 13.5
	// Four windows, each 600 by 450. The top-left window is focused. Its right
	// edge touches the top-right window, and its bottom edge touches the
	// bottom-left window. The bottom-right window touches neither.
	topLeftOld := Rect{X: 0, Y: 450, Width: 600, Height: 450}
	bottomLeft := candidateOf(2, Rect{X: 0, Y: 0, Width: 600, Height: 450})
	bottomRight := candidateOf(4, Rect{X: 600, Y: 0, Width: 600, Height: 450})
	topRight := candidateOf(3, Rect{X: 600, Y: 450, Width: 600, Height: 450})
	candidates := []Candidate{bottomLeft, bottomRight, topRight}

	t.Run("bottom edge resize affects only the bottom-left window", func(t *testing.T) {
		// Bottom edge moves 450 to 250. The bottom-left window shrinks to (0,0,600,250).
		plan := Plan(topLeftOld, Rect{X: 0, Y: 250, Width: 600, Height: 650}, testScreen, candidates,
			ExpansionVertical, tol, testMinimum, PlanOptions{})
		require.NotNil(t, plan, "plan = nil, want a plan")
		expectRect(t, "focused", plan.FocusedFrame, Rect{X: 0, Y: 250, Width: 600, Height: 650})
		expectAdjustments(t, plan.Adjustments, map[uint32]Rect{2: {X: 0, Y: 0, Width: 600, Height: 250}})
	})

	t.Run("right edge resize affects only the top-right window", func(t *testing.T) {
		// Right edge moves 600 to 800. The top-right window takes (800,450,400,450).
		plan := Plan(topLeftOld, Rect{X: 0, Y: 450, Width: 800, Height: 450}, testScreen, candidates,
			ExpansionHorizontal, tol, testMinimum, PlanOptions{})
		require.NotNil(t, plan, "plan = nil, want a plan")
		expectRect(t, "focused", plan.FocusedFrame, Rect{X: 0, Y: 450, Width: 800, Height: 450})
		expectAdjustments(t, plan.Adjustments, map[uint32]Rect{3: {X: 800, Y: 450, Width: 400, Height: 450}})
	})
}

func TestCoopPlanShrinkMovesMatchingWindowAndNeighbor(t *testing.T) {
	// Shrinking: the stacked window matching the focused frame gives the room back.
	plan := Plan(Rect{X: 0, Y: 0, Width: 800, Height: 900}, Rect{X: 0, Y: 0, Width: 400, Height: 900}, testScreen,
		[]Candidate{candidateOf(2, Rect{X: 800, Y: 0, Width: 400, Height: 900}), candidateOf(3, Rect{X: 0, Y: 0, Width: 800, Height: 900})},
		ExpansionHorizontal, DetectionTolerance(testScreen, 0), testMinimum, PlanOptions{})
	require.NotNil(t, plan, "plan = nil, want a plan")
	expectAdjustments(t, plan.Adjustments, map[uint32]Rect{2: {X: 400, Y: 0, Width: 800, Height: 900}, 3: {X: 0, Y: 0, Width: 400, Height: 900}})
	expectRect(t, "focused", plan.FocusedFrame, Rect{X: 0, Y: 0, Width: 400, Height: 900})
}

// --- Correction pass ------------------------------------------------------

func TestCoopCorrectionPlanNilWhenFramesMatchPlan(t *testing.T) {
	const tol = 13.5
	candidates := []Candidate{candidateOf(1, Rect{X: 600, Y: 0, Width: 600, Height: 900})}
	planned := Plan(Rect{X: 0, Y: 0, Width: 600, Height: 900}, Rect{X: 0, Y: 0, Width: 800, Height: 900}, testScreen, candidates,
		ExpansionHorizontal, tol, testMinimum, PlanOptions{})
	require.NotNil(t, planned, "planned = nil")
	got := CorrectionPlan(CorrectionRequest{
		OldFocusedFrame: Rect{X: 0, Y: 0, Width: 600, Height: 900}, RequestedFocusedFrame: Rect{X: 0, Y: 0, Width: 800, Height: 900},
		PlannedPlan: planned, ScreenFrame: testScreen, Candidates: candidates,
		ActualFocusedFrame: planned.FocusedFrame, ActualCandidateFramesByID: map[uint32]Rect{1: {X: 800, Y: 0, Width: 400, Height: 900}},
		Axis: ExpansionHorizontal, Tolerance: tol, LayoutTolerance: testLayoutTolerance, MinimumSize: testMinimum, Options: PlanOptions{},
	})
	assert.Nilf(t, got, "correction plan = %+v, want nil", got)
}

func TestCoopCorrectionPlanNeighborRefusesWidth(t *testing.T) {
	// Upstream e2e testNeighborMinimumTriggersCorrectionPassThatPreservesHistoryCounts:
	// the neighbor accepted width 500, not the planned 400. The settling pass moves
	// the focused window to 700, so the neighbor is (700,0,500,900).
	const tol = 13.5
	candidates := []Candidate{candidateOf(1, Rect{X: 600, Y: 0, Width: 600, Height: 900})}
	planned := Plan(Rect{X: 0, Y: 0, Width: 600, Height: 900}, Rect{X: 0, Y: 0, Width: 800, Height: 900}, testScreen, candidates,
		ExpansionHorizontal, tol, testMinimum, PlanOptions{})
	require.NotNil(t, planned, "planned = nil")
	got := CorrectionPlan(CorrectionRequest{
		OldFocusedFrame: Rect{X: 0, Y: 0, Width: 600, Height: 900}, RequestedFocusedFrame: Rect{X: 0, Y: 0, Width: 800, Height: 900},
		PlannedPlan: planned, ScreenFrame: testScreen, Candidates: candidates,
		ActualFocusedFrame:        Rect{X: 0, Y: 0, Width: 800, Height: 900},
		ActualCandidateFramesByID: map[uint32]Rect{1: {X: 800, Y: 0, Width: 500, Height: 900}},
		Axis:                      ExpansionHorizontal, Tolerance: tol, LayoutTolerance: testLayoutTolerance, MinimumSize: testMinimum, Options: PlanOptions{},
	})
	require.NotNil(t, got, "correction plan = nil, want a plan")
	expectRect(t, "focused", got.FocusedFrame, Rect{X: 0, Y: 0, Width: 700, Height: 900})
	expectAdjustments(t, got.Adjustments, map[uint32]Rect{1: {X: 700, Y: 0, Width: 500, Height: 900}})
}

func TestCoopCorrectionPlanFocusedRefusesWidth(t *testing.T) {
	// Upstream e2e testFocusedMinimumTriggersSettlingPassThatPreservesHistoryCounts:
	// the focused window refuses anything under 500. The planned 400 becomes 500,
	// and the neighbor follows to (500,0,700,900).
	const tol = 13.5
	candidates := []Candidate{candidateOf(1, Rect{X: 800, Y: 0, Width: 400, Height: 900})}
	planned := Plan(Rect{X: 0, Y: 0, Width: 800, Height: 900}, Rect{X: 0, Y: 0, Width: 400, Height: 900}, testScreen, candidates,
		ExpansionHorizontal, tol, testMinimum, PlanOptions{})
	require.NotNil(t, planned, "planned = nil")
	actualCandidates := map[uint32]Rect{1: {X: 400, Y: 0, Width: 800, Height: 900}}
	got := CorrectionPlan(CorrectionRequest{
		OldFocusedFrame: Rect{X: 0, Y: 0, Width: 800, Height: 900}, RequestedFocusedFrame: Rect{X: 0, Y: 0, Width: 400, Height: 900},
		PlannedPlan: planned, ScreenFrame: testScreen, Candidates: candidates,
		ActualFocusedFrame:        Rect{X: 0, Y: 0, Width: 500, Height: 900},
		ActualCandidateFramesByID: actualCandidates,
		Axis:                      ExpansionHorizontal, Tolerance: tol, LayoutTolerance: testLayoutTolerance, MinimumSize: testMinimum, Options: PlanOptions{},
	})
	require.NotNil(t, got, "correction plan = nil, want a plan")
	expectRect(t, "focused", got.FocusedFrame, Rect{X: 0, Y: 0, Width: 500, Height: 900})
	expectAdjustments(t, got.Adjustments, map[uint32]Rect{1: {X: 500, Y: 0, Width: 700, Height: 900}})
}

// --- Occupied-cell resolution ------------------------------------------------

func TestCoopFocusedFramePreservingOccupiedCell(t *testing.T) {
	const tol = 13.5
	requested := Rect{X: 0, Y: 0, Width: 800, Height: 900}
	tests := []struct {
		name       string
		candidates []Candidate
		want       Rect
	}{
		{"neighbor occupies the requested edge", []Candidate{candidateOf(1, Rect{X: 600, Y: 0, Width: 600, Height: 900})}, Rect{X: 0, Y: 0, Width: 600, Height: 900}},
		// The neighbor's edge at 805 is within 13.5 of the requested 800, so nothing changes.
		{"neighbor within tolerance of the requested edge", []Candidate{candidateOf(1, Rect{X: 805, Y: 0, Width: 395, Height: 900})}, requested},
		// A window sharing the fixed left edge (priority 0) at 700 outranks an
		// adjacent neighbor (priority 1) at 600.
		{"same-side window outranks an adjacent neighbor", []Candidate{
			candidateOf(1, Rect{X: 600, Y: 0, Width: 600, Height: 900}),
			candidateOf(5, Rect{X: 0, Y: 0, Width: 700, Height: 900}),
		}, Rect{X: 0, Y: 0, Width: 700, Height: 900}},
		// Among same-priority boundaries, upstream's comparator picks the one
		// farthest from the requested edge (the most restrictive): 300, not 600.
		{"farthest boundary wins among adjacent neighbors", []Candidate{
			candidateOf(1, Rect{X: 600, Y: 0, Width: 600, Height: 900}),
			candidateOf(2, Rect{X: 300, Y: 0, Width: 900, Height: 900}),
		}, Rect{X: 0, Y: 0, Width: 300, Height: 900}},
		{"no candidates leave the request", nil, requested},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FocusedFrameResolvingRealizedCornerBoundary(requested, testScreen, tt.candidates,
				ExpansionHorizontal, edgeRight, tol, 0)
			expectRect(t, "resolved frame", got, tt.want)
		})
	}
}

func TestCoopFocusedFrameResolvingRealizedCornerBoundaryUsesGap(t *testing.T) {
	const tol = 13.5
	requested := Rect{X: 0, Y: 0, Width: 800, Height: 900}
	neighbor := []Candidate{candidateOf(1, Rect{X: 630, Y: 0, Width: 570, Height: 900})}
	// With gap 30 the neighbor's boundary is 630 - 30 = 600.
	expectRect(t, "gap 30",
		FocusedFrameResolvingRealizedCornerBoundary(requested, testScreen, neighbor,
			ExpansionHorizontal, edgeRight, tol, 30), Rect{X: 0, Y: 0, Width: 600, Height: 900})
	// With gap 0 the boundary is 630.
	expectRect(t, "gap 0",
		FocusedFrameResolvingRealizedCornerBoundary(requested, testScreen, neighbor,
			ExpansionHorizontal, edgeRight, tol, 0), Rect{X: 0, Y: 0, Width: 630, Height: 900})
	// A null request is returned as is.
	{
		got := FocusedFrameResolvingRealizedCornerBoundary(geometry.NullRect(), testScreen, neighbor,
			ExpansionHorizontal, edgeRight, tol, 0)
		assert.Truef(t, got.IsNull(), "null request resolved to %+v, want null", got)
	}
}

func TestCoopObservedCornerBoundaryTieBreaksByLowestID(t *testing.T) {
	// Two windows with the same boundary and priority: the smaller ID wins,
	// whatever the input order.
	boundaryFrame := Rect{X: 600, Y: 0, Width: 600, Height: 900}
	for _, order := range [][]Candidate{
		{candidateOf(9, boundaryFrame), candidateOf(4, boundaryFrame)},
		{candidateOf(4, boundaryFrame), candidateOf(9, boundaryFrame)},
	} {
		got, ok := observedCornerBoundary(Rect{X: 0, Y: 0, Width: 800, Height: 900}, testScreen, order,
			ExpansionHorizontal, edgeRight, 800, 13.5, 0)
		assert.Falsef(t, !ok || got.edge != 600 || got.id != 4, "observed boundary = %+v, ok %v; want edge 600 from window 4", got, ok)
	}
}
