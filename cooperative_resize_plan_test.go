package main

import (
	"math"
	"testing"
)

// Frames in these tests use the planner's space (y grows upward): the top edge
// is maxY and the bottom edge is minY. Expected values were derived by hand from
// CooperativeCornerResize.swift; where the upstream end-to-end suite
// (RectangleTests/CooperativeResizeExecutionTests.swift) pins the same geometry,
// the case says so.

var coopTestScreen = Rect{0, 0, 1200, 900}

var coopTestMinimum = coopSize{100, 100}

const coopTestLayoutTolerance = 2.0

func coopMinSize(width, height float64) *coopSize {
	return &coopSize{Width: width, Height: height}
}

func coopCandidateOf(id uint32, frame Rect) coopCandidate {
	return coopCandidate{ID: id, Frame: frame}
}

func coopRectOK(got, want Rect) bool {
	const eps = 1e-9
	return math.Abs(got.X-want.X) < eps && math.Abs(got.Y-want.Y) < eps &&
		math.Abs(got.Width-want.Width) < eps && math.Abs(got.Height-want.Height) < eps
}

func coopExpectRect(t *testing.T, label string, got, want Rect) {
	t.Helper()
	if !coopRectOK(got, want) {
		t.Errorf("%s = %+v, want %+v", label, got, want)
	}
}

// coopExpectAdjustments checks that exactly the wanted windows were adjusted,
// each to its wanted frame.
func coopExpectAdjustments(t *testing.T, got []coopAdjustment, want map[uint32]Rect) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d adjustments %+v, want %d %+v", len(got), got, len(want), want)
	}
	for _, adj := range got {
		wantFrame, ok := want[adj.ID]
		if !ok {
			t.Errorf("window %d adjusted unexpectedly to %+v", adj.ID, adj.NewFrame)
			continue
		}
		coopExpectRect(t, "adjustment for window", adj.NewFrame, wantFrame)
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
		{"1200 by 900 is 1.5 percent of the short side", Rect{0, 0, 1200, 900}, 0, 13.5},
		{"small screen floors at 8", Rect{0, 0, 400, 300}, 0, 8},
		{"large screen caps at 24", Rect{0, 0, 3000, 2000}, 0, 24},
		// Upstream ignores configuredGap; the tolerance is the same with a gap.
		{"configured gap does not change it", Rect{0, 0, 1200, 900}, 40, 13.5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := coopDetectionTolerance(tt.screen, tt.gap); math.Abs(got-tt.want) > 1e-9 {
				t.Errorf("coopDetectionTolerance = %v, want %v", got, tt.want)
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
		{"horizontal uses width, 96 cap", Rect{0, 0, 1200, 900}, cornerCycleExpansionHorizontal, 96},
		{"vertical uses height, 72", Rect{0, 0, 1200, 900}, cornerCycleExpansionVertical, 72},
		{"narrow screen floors at 8", Rect{0, 0, 100, 900}, cornerCycleExpansionHorizontal, 8},
		{"tall screen caps at 96", Rect{0, 0, 1200, 3000}, cornerCycleExpansionVertical, 96},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := coopCaptureTolerance(tt.screen, tt.axis); math.Abs(got-tt.want) > 1e-9 {
				t.Errorf("coopCaptureTolerance = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCoopFramesDiffer(t *testing.T) {
	base := Rect{100, 100, 400, 300}
	tests := []struct {
		name     string
		lhs, rhs Rect
		want     bool
	}{
		{"identical", base, base, false},
		{"origin moved beyond tolerance", base, Rect{120, 100, 400, 300}, true},
		{"origin moved within tolerance", base, Rect{105, 100, 400, 300}, false},
		{"width moved beyond tolerance", base, Rect{100, 100, 415, 300}, true},
		// Exactly at the tolerance is not beyond it (strict >).
		{"width moved exactly to tolerance", base, Rect{100, 100, 410, 300}, false},
		{"height moved within tolerance", base, Rect{100, 100, 400, 305}, false},
		{"null and null are equal", coopNullRect(), coopNullRect(), false},
		{"null and frame differ", coopNullRect(), base, true},
		{"frame and null differ", base, coopNullRect(), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := coopFramesDiffer(tt.lhs, tt.rhs, 10); got != tt.want {
				t.Errorf("coopFramesDiffer = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCoopFrameNeedsApplication(t *testing.T) {
	solved := Rect{0, 0, 600, 900}
	tests := []struct {
		name    string
		current Rect
		want    bool
	}{
		{"matches the solved frame", Rect{0, 0, 600, 900}, false},
		// -10 is outside the screen but within the detection tolerance of 13.5.
		{"outside the screen only within tolerance", Rect{-10, 0, 600, 900}, false},
		{"outside the screen beyond tolerance", Rect{-20, 0, 600, 900}, true},
		{"width off by 50", Rect{0, 0, 650, 900}, true},
		{"width off by 5", Rect{0, 0, 605, 900}, false},
		{"null current frame is never applied", coopNullRect(), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := coopFrameNeedsApplication(tt.current, solved, coopTestScreen, coopDetectionTolerance(coopTestScreen, 0))
			if got != tt.want {
				t.Errorf("coopFrameNeedsApplication = %v, want %v", got, tt.want)
			}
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
		want     coopMovedEdge
		ok       bool
	}{
		{"right edge grows", Rect{0, 0, 600, 900}, Rect{0, 0, 800, 900}, cornerCycleExpansionHorizontal, coopEdgeRight, true},
		{"left edge grows", Rect{600, 0, 600, 900}, Rect{400, 0, 800, 900}, cornerCycleExpansionHorizontal, coopEdgeLeft, true},
		{"top edge grows", Rect{0, 0, 600, 450}, Rect{0, 0, 600, 600}, cornerCycleExpansionVertical, coopEdgeTop, true},
		{"bottom edge grows", Rect{0, 450, 600, 450}, Rect{0, 250, 600, 650}, cornerCycleExpansionVertical, coopEdgeBottom, true},
		{"both horizontal edges move", Rect{0, 0, 600, 900}, Rect{100, 0, 700, 900}, cornerCycleExpansionHorizontal, 0, false},
		{"no horizontal edge moves", Rect{0, 0, 600, 900}, Rect{0, 0, 600, 900}, cornerCycleExpansionHorizontal, 0, false},
		// 5 points is within tolerance; exactly 13.5 is not beyond it (strict >).
		{"move within tolerance", Rect{0, 0, 600, 900}, Rect{5, 0, 595, 900}, cornerCycleExpansionHorizontal, 0, false},
		{"move exactly at tolerance", Rect{0, 0, 600, 900}, Rect{13.5, 0, 586.5, 900}, cornerCycleExpansionHorizontal, 0, false},
		// The vertical axis ignores horizontal moves.
		{"horizontal move on vertical axis", Rect{0, 0, 600, 900}, Rect{0, 0, 800, 900}, cornerCycleExpansionVertical, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := coopMovedEdgeFrom(tt.old, tt.new, tt.axis, tol)
			if ok != tt.ok || (ok && got != tt.want) {
				t.Errorf("coopMovedEdgeFrom = (%v, %v), want (%v, %v)", got, ok, tt.want, tt.ok)
			}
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
		{"left half to right half", Rect{0, 0, 600, 900}, Rect{600, 0, 600, 900}, cornerCycleExpansionHorizontal, true},
		{"bottom half to top half", Rect{0, 0, 1200, 450}, Rect{0, 450, 1200, 450}, cornerCycleExpansionVertical, true},
		{"grow right is a resize", Rect{0, 0, 600, 900}, Rect{0, 0, 800, 900}, cornerCycleExpansionHorizontal, false},
		// Only the left edge moved; the right edge is in place, so no side switch.
		{"left edge only", Rect{0, 0, 600, 900}, Rect{20, 0, 580, 900}, cornerCycleExpansionHorizontal, false},
		{"grow up is a resize", Rect{0, 0, 1200, 450}, Rect{0, 0, 1200, 600}, cornerCycleExpansionVertical, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := coopIsSideSwitch(tt.old, tt.new, tt.axis, tol); got != tt.want {
				t.Errorf("coopIsSideSwitch = %v, want %v", got, tt.want)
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
		{"width grows horizontally", Rect{0, 0, 600, 900}, Rect{0, 0, 800, 900}, cornerCycleExpansionHorizontal, true},
		{"width shrinks horizontally", Rect{0, 0, 800, 900}, Rect{0, 0, 600, 900}, cornerCycleExpansionHorizontal, false},
		{"width unchanged horizontally", Rect{0, 0, 600, 900}, Rect{0, 0, 600, 900}, cornerCycleExpansionHorizontal, false},
		{"height alone does not count horizontally", Rect{0, 0, 600, 900}, Rect{0, 0, 600, 1000}, cornerCycleExpansionHorizontal, false},
		{"height grows vertically", Rect{0, 0, 1200, 450}, Rect{0, 0, 1200, 600}, cornerCycleExpansionVertical, true},
		{"height shrinks vertically", Rect{0, 0, 1200, 600}, Rect{0, 0, 1200, 450}, cornerCycleExpansionVertical, false},
		{"width alone does not count vertically", Rect{0, 0, 600, 450}, Rect{0, 0, 800, 450}, cornerCycleExpansionVertical, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := coopFocusedWindowIsExpanding(tt.old, tt.new, tt.axis); got != tt.want {
				t.Errorf("coopFocusedWindowIsExpanding = %v, want %v", got, tt.want)
			}
		})
	}
}

// --- CGRect helpers --------------------------------------------------------

func TestCoopRectHelpers(t *testing.T) {
	a := Rect{0, 0, 10, 10}
	t.Run("intersection of overlapping rects", func(t *testing.T) {
		coopExpectRect(t, "intersection", a.intersection(Rect{5, 5, 10, 10}), Rect{5, 5, 5, 5})
		if !a.intersects(Rect{5, 5, 10, 10}) {
			t.Error("overlapping rects should intersect")
		}
	})
	t.Run("edge-touching rects share no area", func(t *testing.T) {
		// CoreGraphics returns the zero-width shared edge, not null.
		coopExpectRect(t, "edge-touching intersection", a.intersection(Rect{10, 0, 10, 10}), Rect{10, 0, 0, 10})
		coopExpectRect(t, "corner-touching intersection", a.intersection(Rect{10, 10, 10, 10}), Rect{10, 10, 0, 0})
		if !a.intersects(Rect{5, 2, 0, 5}) {
			t.Error("a zero-width rect inside should intersect, as CGRect.intersects does")
		}
		if a.intersects(Rect{10, 0, 10, 10}) {
			t.Error("edge-touching rects should not intersect")
		}
	})
	t.Run("corner-touching rects share no area", func(t *testing.T) {
		if a.intersects(Rect{10, 10, 10, 10}) {
			t.Error("corner-touching rects should not intersect")
		}
	})
	t.Run("disjoint rects give null", func(t *testing.T) {
		if got := a.intersection(Rect{20, 20, 5, 5}); !got.isNull() {
			t.Errorf("disjoint intersection = %+v, want null", got)
		}
	})
	t.Run("null rect intersects nothing", func(t *testing.T) {
		if !coopNullRect().intersection(a).isNull() || coopNullRect().intersects(a) || a.intersects(coopNullRect()) {
			t.Error("null rect should intersect nothing")
		}
	})
	t.Run("negative width standardizes", func(t *testing.T) {
		neg := Rect{10, 0, -5, 10}
		if neg.stdMinX() != 5 || neg.stdMaxX() != 10 {
			t.Errorf("stdMinX/stdMaxX = %v/%v, want 5/10", neg.stdMinX(), neg.stdMaxX())
		}
		coopExpectRect(t, "standardized", neg.standardized(), Rect{5, 0, 5, 10})
		coopExpectRect(t, "intersection uses standardized rect", neg.intersection(Rect{0, 0, 7, 10}), Rect{5, 0, 2, 10})
	})
	t.Run("insetBy shrinks and grows", func(t *testing.T) {
		r := Rect{0, 0, 100, 50}
		coopExpectRect(t, "inset 10", r.insetBy(10, 10), Rect{10, 10, 80, 30})
		coopExpectRect(t, "grow 10", r.insetBy(-10, -10), Rect{-10, -10, 120, 70})
		if got := coopNullRect().insetBy(-10, -10); !got.isNull() {
			t.Errorf("insetBy of null = %+v, want null", got)
		}
	})
	t.Run("contains includes edges", func(t *testing.T) {
		outer := Rect{0, 0, 100, 100}
		if !outer.contains(Rect{10, 10, 20, 20}) || !outer.contains(outer) {
			t.Error("rect inside and rect equal to the container should be contained")
		}
		if outer.contains(Rect{90, 0, 20, 10}) {
			t.Error("rect crossing the right edge should not be contained")
		}
		if outer.contains(coopNullRect()) || coopNullRect().contains(outer) {
			t.Error("null rects should not contain or be contained")
		}
	})
	t.Run("stdMin and stdMax are the same for positive sizes", func(t *testing.T) {
		r := Rect{3, 4, 5, 6}
		if r.stdMinX() != 3 || r.stdMaxX() != 8 || r.stdMinY() != 4 || r.stdMaxY() != 10 {
			t.Errorf("std edges of %+v = %v %v %v %v", r, r.stdMinX(), r.stdMaxX(), r.stdMinY(), r.stdMaxY())
		}
	})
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
			if got := coopClamp(tt.value, tt.lo, tt.hi); got != tt.want {
				t.Errorf("coopClamp(%v, %v, %v) = %v, want %v", tt.value, tt.lo, tt.hi, got, tt.want)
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
			if got := coopRoundedEdge(tt.edge, tt.legalMin, tt.legalMax); got != tt.want {
				t.Errorf("coopRoundedEdge = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCoopRoundedFrameInsideVisibleFrame(t *testing.T) {
	// Values round first: (-3.4, 0.6, 1210.2, 899.6) becomes (-3, 1, 1210, 900).
	// The left edge is cropped by 3 to 0 (width 1207), the right edge is cropped
	// to 1200 (width 1200), and the top edge at 901 is cropped to 900 (height 899).
	got := roundedFrameInsideVisibleFrame(Rect{-3.4, 0.6, 1210.2, 899.6}, coopTestScreen)
	coopExpectRect(t, "rounded and cropped", got, Rect{0, 1, 1200, 899})
}

func TestCoopFrameWithMinimumSizeGrowsPerpendicularDimension(t *testing.T) {
	// Horizontal resize axis enforces the minimum height. A 10-point frame at
	// y 850 grows to 100, and because its top would reach 950 it moves down to 800.
	got := coopFrameWithMinimumSize(Rect{0, 850, 600, 10}, coopSize{100, 100}, cornerCycleExpansionHorizontal, coopTestScreen)
	coopExpectRect(t, "grown frame", got, Rect{0, 800, 600, 100})
	// A frame already at least the minimum is unchanged.
	coopExpectRect(t, "unchanged", coopFrameWithMinimumSize(Rect{0, 0, 600, 300}, coopSize{100, 100}, cornerCycleExpansionHorizontal, coopTestScreen), Rect{0, 0, 600, 300})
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
			if got := coopOuterMin(tt.candidate, 0, 1200, tt.gap); got != tt.want {
				t.Errorf("coopOuterMin(%v, gap %v) = %v, want %v", tt.candidate, tt.gap, got, tt.want)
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
			if got := coopOuterMax(tt.candidate, 0, 1200, tt.gap); got != tt.want {
				t.Errorf("coopOuterMax(%v, gap %v) = %v, want %v", tt.candidate, tt.gap, got, tt.want)
			}
		})
	}

	// The gap clamps to half the visible span: 500 becomes 50 on a 100-point screen.
	if got := coopOuterMin(10, 0, 100, 500); got != 0 {
		t.Errorf("coopOuterMin with oversized gap, near the visible edge = %v, want 0", got)
	}
	if got := coopOuterMin(40, 0, 100, 500); got != 50 {
		t.Errorf("coopOuterMin with oversized gap, near the clamped gap line = %v, want 50", got)
	}
}

func TestCoopEffectiveMinimumSize(t *testing.T) {
	planned := Rect{800, 0, 400, 900}
	tests := []struct {
		name   string
		base   coopSize
		actual Rect
		want   coopSize
	}{
		{"actual matches plan keeps base", coopSize{100, 100}, Rect{800, 0, 400, 900}, coopSize{100, 100}},
		{"larger width raises the minimum", coopSize{100, 100}, Rect{800, 0, 500, 900}, coopSize{500, 100}},
		// Within the layout tolerance of 2 points, the difference is not a refusal.
		{"width within layout tolerance keeps base", coopSize{100, 100}, Rect{800, 0, 401, 900}, coopSize{100, 100}},
		{"larger base wins over a smaller refusal", coopSize{600, 100}, Rect{800, 0, 500, 900}, coopSize{600, 100}},
		{"null actual keeps base", coopSize{100, 100}, coopNullRect(), coopSize{100, 100}},
		{"base is normalized to at least one point", coopSize{0.5, -3}, Rect{800, 0, 400, 900}, coopSize{1, 1}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := coopEffectiveMinimumSize(tt.base, planned, tt.actual, coopTestLayoutTolerance); got != tt.want {
				t.Errorf("coopEffectiveMinimumSize = %+v, want %+v", got, tt.want)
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
			old:          Rect{0, 0, 600, 900},
			new:          Rect{0, 0, 800, 900},
			neighbor:     Rect{600, 0, 600, 900},
			wantFocused:  Rect{0, 0, 800, 900},
			wantNeighbor: Rect{800, 0, 400, 900},
		},
		{
			name:         "focused shrinks, neighbor takes the room back",
			old:          Rect{0, 0, 800, 900},
			new:          Rect{0, 0, 400, 900},
			neighbor:     Rect{800, 0, 400, 900},
			wantFocused:  Rect{0, 0, 400, 900},
			wantNeighbor: Rect{400, 0, 800, 900},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plan := coopPlan(tt.old, tt.new, coopTestScreen,
				[]coopCandidate{coopCandidateOf(1, tt.neighbor)}, cornerCycleExpansionHorizontal, tol,
				coopTestMinimum, coopPlanOptions{})
			if plan == nil {
				t.Fatal("plan = nil, want a plan")
			}
			coopExpectRect(t, "focused", plan.FocusedFrame, tt.wantFocused)
			coopExpectAdjustments(t, plan.Adjustments, map[uint32]Rect{1: tt.wantNeighbor})
			if plan.Adjustments[0].Kind != coopKindAdjacent {
				t.Errorf("neighbor kind = %v, want adjacent", plan.Adjustments[0].Kind)
			}
		})
	}
}

func TestCoopPlanBottomLeftCornerGrowsUpIntoNeighbor(t *testing.T) {
	// Upstream e2e testRepeatedCornerActionResizesNeighborBeforeExpandingFocusedWindow:
	// the bottom-left window (0,0,600,450) grows its top edge to 600, and the
	// window above (0,450,600,450) shrinks to (0,600,600,300).
	plan := coopPlan(Rect{0, 0, 600, 450}, Rect{0, 0, 600, 600}, coopTestScreen,
		[]coopCandidate{coopCandidateOf(1, Rect{0, 450, 600, 450})}, cornerCycleExpansionVertical,
		coopDetectionTolerance(coopTestScreen, 0), coopTestMinimum, coopPlanOptions{})
	if plan == nil {
		t.Fatal("plan = nil, want a plan")
	}
	coopExpectRect(t, "focused", plan.FocusedFrame, Rect{0, 0, 600, 600})
	coopExpectAdjustments(t, plan.Adjustments, map[uint32]Rect{1: {0, 600, 600, 300}})
}

func TestCoopPlanMatchingWindowAndAdjacentNeighborOrder(t *testing.T) {
	// A window matching the focused frame (stacked) and an adjacent neighbor. The
	// adjustments list matching windows first, then adjacent ones.
	old := Rect{0, 0, 600, 900}
	stacked := Rect{0, 0, 600, 900}
	neighbor := Rect{600, 0, 600, 900}
	plan := coopPlan(old, Rect{0, 0, 800, 900}, coopTestScreen,
		[]coopCandidate{coopCandidateOf(2, neighbor), coopCandidateOf(3, stacked)}, cornerCycleExpansionHorizontal,
		coopDetectionTolerance(coopTestScreen, 0), coopTestMinimum, coopPlanOptions{})
	if plan == nil {
		t.Fatal("plan = nil, want a plan")
	}
	coopExpectRect(t, "focused", plan.FocusedFrame, Rect{0, 0, 800, 900})
	if len(plan.Adjustments) != 2 {
		t.Fatalf("got %d adjustments, want 2", len(plan.Adjustments))
	}
	if plan.Adjustments[0].ID != 3 || plan.Adjustments[0].Kind != coopKindMatchingFocusedFrame {
		t.Errorf("first adjustment = %+v, want matching window 3", plan.Adjustments[0])
	}
	if plan.Adjustments[1].ID != 2 || plan.Adjustments[1].Kind != coopKindAdjacent {
		t.Errorf("second adjustment = %+v, want adjacent window 2", plan.Adjustments[1])
	}
	coopExpectRect(t, "matching window", plan.Adjustments[0].NewFrame, Rect{0, 0, 800, 900})
	coopExpectRect(t, "adjacent window", plan.Adjustments[1].NewFrame, Rect{800, 0, 400, 900})
}

func TestCoopPlanNeighborMinimumClampsGrowth(t *testing.T) {
	// The neighbor's minimum width is 300, so the shared edge stops at 900 even
	// though the request is 1000. Neighbor: (900,0,300,900).
	plan := coopPlan(Rect{0, 0, 600, 900}, Rect{0, 0, 1000, 900}, coopTestScreen,
		[]coopCandidate{{ID: 1, Frame: Rect{600, 0, 600, 900}, MinimumSize: coopMinSize(300, 100)}},
		cornerCycleExpansionHorizontal, coopDetectionTolerance(coopTestScreen, 0), coopTestMinimum, coopPlanOptions{})
	if plan == nil {
		t.Fatal("plan = nil, want a plan")
	}
	coopExpectRect(t, "focused", plan.FocusedFrame, Rect{0, 0, 900, 900})
	coopExpectAdjustments(t, plan.Adjustments, map[uint32]Rect{1: {900, 0, 300, 900}})
}

func TestCoopPlanNeighborMinimumBlocksMoveAtLeftEdge(t *testing.T) {
	// The focused window (right half) grows left to the screen edge, but the
	// neighbor on the left needs at least 300 points, so the shared edge stops at 300.
	plan := coopPlan(Rect{600, 0, 600, 900}, Rect{0, 0, 1200, 900}, coopTestScreen,
		[]coopCandidate{{ID: 1, Frame: Rect{0, 0, 600, 900}, MinimumSize: coopMinSize(300, 100)}},
		cornerCycleExpansionHorizontal, coopDetectionTolerance(coopTestScreen, 0), coopTestMinimum, coopPlanOptions{})
	if plan == nil {
		t.Fatal("plan = nil, want a plan")
	}
	coopExpectRect(t, "focused", plan.FocusedFrame, Rect{300, 0, 900, 900})
	coopExpectAdjustments(t, plan.Adjustments, map[uint32]Rect{1: {0, 0, 300, 900}})
}

func TestCoopPlanFocusedMinimumClampsRequestedTarget(t *testing.T) {
	// Upstream e2e testReportedFocusedMinimumRevisesTheRequestedTarget: the focused
	// window cannot be narrower than 700, so a request for 400 is held at 700 and
	// the neighbor takes (700,0,500,900).
	plan := coopPlan(Rect{0, 0, 800, 900}, Rect{0, 0, 400, 900}, coopTestScreen,
		[]coopCandidate{coopCandidateOf(1, Rect{800, 0, 400, 900})}, cornerCycleExpansionHorizontal,
		coopDetectionTolerance(coopTestScreen, 0), coopTestMinimum,
		coopPlanOptions{FocusedMinimumSize: coopMinSize(700, 100)})
	if plan == nil {
		t.Fatal("plan = nil, want a plan")
	}
	coopExpectRect(t, "focused", plan.FocusedFrame, Rect{0, 0, 700, 900})
	coopExpectAdjustments(t, plan.Adjustments, map[uint32]Rect{1: {700, 0, 500, 900}})
}

func TestCoopPlanGapDecidesWhetherNeighborTouchesTheEdge(t *testing.T) {
	const tol = 13.5
	// Focused window (0,0,570,900) with a 30-point gap to the neighbor at x 600.
	old := Rect{0, 0, 570, 900}
	grown := Rect{0, 0, 790, 900}
	neighbor := Rect{600, 0, 600, 900}

	t.Run("gap 30 touches the neighbor and keeps the gap", func(t *testing.T) {
		// Touch: |(600-570)-30| = 0. The neighbor's edge moves to 790+30 = 820 and
		// its maximum stays at the screen edge.
		plan := coopPlan(old, grown, coopTestScreen, []coopCandidate{coopCandidateOf(1, neighbor)},
			cornerCycleExpansionHorizontal, tol, coopTestMinimum, coopPlanOptions{GapSize: 30})
		if plan == nil {
			t.Fatal("plan = nil, want a plan")
		}
		coopExpectRect(t, "focused", plan.FocusedFrame, Rect{0, 0, 790, 900})
		coopExpectAdjustments(t, plan.Adjustments, map[uint32]Rect{1: {820, 0, 380, 900}})
	})

	t.Run("gap 0 does not touch, so the neighbor is captured by boundary crossing", func(t *testing.T) {
		// Touch: |(600-570)-0| = 30 > 13.5, so no. The neighbor crosses the target
		// boundary at 790 and is captured as adjacent, with no gap: (790,0,410,900).
		// That shows the gap changes which path captures the neighbor and where it lands.
		plan := coopPlan(old, grown, coopTestScreen, []coopCandidate{coopCandidateOf(1, neighbor)},
			cornerCycleExpansionHorizontal, tol, coopTestMinimum, coopPlanOptions{GapSize: 0})
		if plan == nil {
			t.Fatal("plan = nil, want a plan")
		}
		coopExpectRect(t, "focused", plan.FocusedFrame, Rect{0, 0, 790, 900})
		coopExpectAdjustments(t, plan.Adjustments, map[uint32]Rect{1: {790, 0, 410, 900}})
	})
}

func TestCoopPlanNilWhenNothingIsAffected(t *testing.T) {
	const tol = 13.5
	old := Rect{0, 0, 600, 900}
	grown := Rect{0, 0, 800, 900}
	horizontal := cornerCycleExpansionHorizontal
	tests := []struct {
		name       string
		old, new   Rect
		candidates []coopCandidate
	}{
		{"no candidates", old, grown, nil},
		{"far window neither touches nor is captured", old, grown,
			[]coopCandidate{coopCandidateOf(7, Rect{1000, 0, 200, 900})}},
		{"null candidate frame is excluded", old, grown,
			[]coopCandidate{coopCandidateOf(7, coopNullRect())}},
		{"candidate off the visible frame is excluded", old, grown,
			[]coopCandidate{coopCandidateOf(7, Rect{1300, 0, 100, 900})}},
		{"no edge moved", old, old, []coopCandidate{coopCandidateOf(1, Rect{600, 0, 600, 900})}},
		{"null focused frame", coopNullRect(), grown, []coopCandidate{coopCandidateOf(1, Rect{600, 0, 600, 900})}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if plan := coopPlan(tt.old, tt.new, coopTestScreen, tt.candidates, horizontal, tol,
				coopTestMinimum, coopPlanOptions{}); plan != nil {
				t.Errorf("plan = %+v, want nil", plan)
			}
		})
	}
}

func TestCoopPlanQuadrantsAffectHorizontalAndVerticalNeighbors(t *testing.T) {
	const tol = 13.5
	// Four windows, each 600 by 450. The top-left window is focused. Its right
	// edge touches the top-right window, and its bottom edge touches the
	// bottom-left window. The bottom-right window touches neither.
	topLeftOld := Rect{0, 450, 600, 450}
	bottomLeft := coopCandidateOf(2, Rect{0, 0, 600, 450})
	bottomRight := coopCandidateOf(4, Rect{600, 0, 600, 450})
	topRight := coopCandidateOf(3, Rect{600, 450, 600, 450})
	candidates := []coopCandidate{bottomLeft, bottomRight, topRight}

	t.Run("bottom edge resize affects only the bottom-left window", func(t *testing.T) {
		// Bottom edge moves 450 to 250. The bottom-left window shrinks to (0,0,600,250).
		plan := coopPlan(topLeftOld, Rect{0, 250, 600, 650}, coopTestScreen, candidates,
			cornerCycleExpansionVertical, tol, coopTestMinimum, coopPlanOptions{})
		if plan == nil {
			t.Fatal("plan = nil, want a plan")
		}
		coopExpectRect(t, "focused", plan.FocusedFrame, Rect{0, 250, 600, 650})
		coopExpectAdjustments(t, plan.Adjustments, map[uint32]Rect{2: {0, 0, 600, 250}})
	})

	t.Run("right edge resize affects only the top-right window", func(t *testing.T) {
		// Right edge moves 600 to 800. The top-right window takes (800,450,400,450).
		plan := coopPlan(topLeftOld, Rect{0, 450, 800, 450}, coopTestScreen, candidates,
			cornerCycleExpansionHorizontal, tol, coopTestMinimum, coopPlanOptions{})
		if plan == nil {
			t.Fatal("plan = nil, want a plan")
		}
		coopExpectRect(t, "focused", plan.FocusedFrame, Rect{0, 450, 800, 450})
		coopExpectAdjustments(t, plan.Adjustments, map[uint32]Rect{3: {800, 450, 400, 450}})
	})
}

func TestCoopAdjustmentsMatchPlanAdjustments(t *testing.T) {
	candidates := []coopCandidate{coopCandidateOf(1, Rect{600, 0, 600, 900})}
	got := coopAdjustments(Rect{0, 0, 600, 900}, Rect{0, 0, 800, 900}, coopTestScreen, candidates,
		cornerCycleExpansionHorizontal, coopDetectionTolerance(coopTestScreen, 0), coopTestMinimum, coopPlanOptions{})
	coopExpectAdjustments(t, got, map[uint32]Rect{1: {800, 0, 400, 900}})

	if none := coopAdjustments(Rect{0, 0, 600, 900}, Rect{0, 0, 800, 900}, coopTestScreen, nil,
		cornerCycleExpansionHorizontal, coopDetectionTolerance(coopTestScreen, 0), coopTestMinimum, coopPlanOptions{}); len(none) != 0 {
		t.Errorf("adjustments with no candidates = %+v, want none", none)
	}
}

func TestCoopPlanShrinkMovesMatchingWindowAndNeighbor(t *testing.T) {
	// Shrinking: the stacked window matching the focused frame gives the room back.
	plan := coopPlan(Rect{0, 0, 800, 900}, Rect{0, 0, 400, 900}, coopTestScreen,
		[]coopCandidate{coopCandidateOf(2, Rect{800, 0, 400, 900}), coopCandidateOf(3, Rect{0, 0, 800, 900})},
		cornerCycleExpansionHorizontal, coopDetectionTolerance(coopTestScreen, 0), coopTestMinimum, coopPlanOptions{})
	if plan == nil {
		t.Fatal("plan = nil, want a plan")
	}
	coopExpectAdjustments(t, plan.Adjustments, map[uint32]Rect{2: {400, 0, 800, 900}, 3: {0, 0, 400, 900}})
	coopExpectRect(t, "focused", plan.FocusedFrame, Rect{0, 0, 400, 900})
}

// --- Correction pass ------------------------------------------------------

func TestCoopCorrectionPlanNilWhenFramesMatchPlan(t *testing.T) {
	const tol = 13.5
	candidates := []coopCandidate{coopCandidateOf(1, Rect{600, 0, 600, 900})}
	planned := coopPlan(Rect{0, 0, 600, 900}, Rect{0, 0, 800, 900}, coopTestScreen, candidates,
		cornerCycleExpansionHorizontal, tol, coopTestMinimum, coopPlanOptions{})
	if planned == nil {
		t.Fatal("planned = nil")
	}
	got := coopCorrectionPlan(Rect{0, 0, 600, 900}, Rect{0, 0, 800, 900}, planned, coopTestScreen, candidates,
		planned.FocusedFrame, map[uint32]Rect{1: {800, 0, 400, 900}}, cornerCycleExpansionHorizontal, tol,
		coopTestLayoutTolerance, coopTestMinimum, coopPlanOptions{})
	if got != nil {
		t.Errorf("correction plan = %+v, want nil", got)
	}
}

func TestCoopCorrectionPlanNeighborRefusesWidth(t *testing.T) {
	// Upstream e2e testNeighborMinimumTriggersCorrectionPassThatPreservesHistoryCounts:
	// the neighbor accepted width 500, not the planned 400. The settling pass moves
	// the focused window to 700, so the neighbor is (700,0,500,900).
	const tol = 13.5
	candidates := []coopCandidate{coopCandidateOf(1, Rect{600, 0, 600, 900})}
	planned := coopPlan(Rect{0, 0, 600, 900}, Rect{0, 0, 800, 900}, coopTestScreen, candidates,
		cornerCycleExpansionHorizontal, tol, coopTestMinimum, coopPlanOptions{})
	if planned == nil {
		t.Fatal("planned = nil")
	}
	got := coopCorrectionPlan(Rect{0, 0, 600, 900}, Rect{0, 0, 800, 900}, planned, coopTestScreen, candidates,
		Rect{0, 0, 800, 900}, map[uint32]Rect{1: {800, 0, 500, 900}}, cornerCycleExpansionHorizontal, tol,
		coopTestLayoutTolerance, coopTestMinimum, coopPlanOptions{})
	if got == nil {
		t.Fatal("correction plan = nil, want a plan")
	}
	coopExpectRect(t, "focused", got.FocusedFrame, Rect{0, 0, 700, 900})
	coopExpectAdjustments(t, got.Adjustments, map[uint32]Rect{1: {700, 0, 500, 900}})
}

func TestCoopCorrectionPlanFocusedRefusesWidth(t *testing.T) {
	// Upstream e2e testFocusedMinimumTriggersSettlingPassThatPreservesHistoryCounts:
	// the focused window refuses anything under 500. The planned 400 becomes 500,
	// and the neighbor follows to (500,0,700,900).
	const tol = 13.5
	candidates := []coopCandidate{coopCandidateOf(1, Rect{800, 0, 400, 900})}
	planned := coopPlan(Rect{0, 0, 800, 900}, Rect{0, 0, 400, 900}, coopTestScreen, candidates,
		cornerCycleExpansionHorizontal, tol, coopTestMinimum, coopPlanOptions{})
	if planned == nil {
		t.Fatal("planned = nil")
	}
	actualCandidates := map[uint32]Rect{1: {400, 0, 800, 900}}
	got := coopCorrectionPlan(Rect{0, 0, 800, 900}, Rect{0, 0, 400, 900}, planned, coopTestScreen, candidates,
		Rect{0, 0, 500, 900}, actualCandidates, cornerCycleExpansionHorizontal, tol,
		coopTestLayoutTolerance, coopTestMinimum, coopPlanOptions{})
	if got == nil {
		t.Fatal("correction plan = nil, want a plan")
	}
	coopExpectRect(t, "focused", got.FocusedFrame, Rect{0, 0, 500, 900})
	coopExpectAdjustments(t, got.Adjustments, map[uint32]Rect{1: {500, 0, 700, 900}})
}

// --- Occupied-cell resolution ------------------------------------------------

func TestCoopFocusedFramePreservingOccupiedCell(t *testing.T) {
	const tol = 13.5
	requested := Rect{0, 0, 800, 900}
	tests := []struct {
		name       string
		candidates []coopCandidate
		want       Rect
	}{
		{"neighbor occupies the requested edge", []coopCandidate{coopCandidateOf(1, Rect{600, 0, 600, 900})}, Rect{0, 0, 600, 900}},
		// The neighbor's edge at 805 is within 13.5 of the requested 800, so nothing changes.
		{"neighbor within tolerance of the requested edge", []coopCandidate{coopCandidateOf(1, Rect{805, 0, 395, 900})}, requested},
		// A window sharing the fixed left edge (priority 0) at 700 outranks an
		// adjacent neighbor (priority 1) at 600.
		{"same-side window outranks an adjacent neighbor", []coopCandidate{
			coopCandidateOf(1, Rect{600, 0, 600, 900}),
			coopCandidateOf(5, Rect{0, 0, 700, 900}),
		}, Rect{0, 0, 700, 900}},
		// Among same-priority boundaries, upstream's comparator picks the one
		// farthest from the requested edge (the most restrictive): 300, not 600.
		{"farthest boundary wins among adjacent neighbors", []coopCandidate{
			coopCandidateOf(1, Rect{600, 0, 600, 900}),
			coopCandidateOf(2, Rect{300, 0, 900, 900}),
		}, Rect{0, 0, 300, 900}},
		{"no candidates leave the request", nil, requested},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := coopFocusedFramePreservingOccupiedCell(requested, coopTestScreen, tt.candidates,
				cornerCycleExpansionHorizontal, coopEdgeRight, tol)
			coopExpectRect(t, "resolved frame", got, tt.want)
		})
	}
}

func TestCoopFocusedFrameResolvingRealizedCornerBoundaryUsesGap(t *testing.T) {
	const tol = 13.5
	requested := Rect{0, 0, 800, 900}
	neighbor := []coopCandidate{coopCandidateOf(1, Rect{630, 0, 570, 900})}
	// With gap 30 the neighbor's boundary is 630 - 30 = 600.
	coopExpectRect(t, "gap 30",
		coopFocusedFrameResolvingRealizedCornerBoundary(requested, coopTestScreen, neighbor,
			cornerCycleExpansionHorizontal, coopEdgeRight, tol, 30), Rect{0, 0, 600, 900})
	// With gap 0 the boundary is 630.
	coopExpectRect(t, "gap 0",
		coopFocusedFrameResolvingRealizedCornerBoundary(requested, coopTestScreen, neighbor,
			cornerCycleExpansionHorizontal, coopEdgeRight, tol, 0), Rect{0, 0, 630, 900})
	// A null request is returned as is.
	if got := coopFocusedFrameResolvingRealizedCornerBoundary(coopNullRect(), coopTestScreen, neighbor,
		cornerCycleExpansionHorizontal, coopEdgeRight, tol, 0); !got.isNull() {
		t.Errorf("null request resolved to %+v, want null", got)
	}
}

func TestCoopObservedCornerBoundaryTieBreaksByLowestID(t *testing.T) {
	// Two windows with the same boundary and priority: the smaller ID wins,
	// whatever the input order.
	boundaryFrame := Rect{600, 0, 600, 900}
	for _, order := range [][]coopCandidate{
		{coopCandidateOf(9, boundaryFrame), coopCandidateOf(4, boundaryFrame)},
		{coopCandidateOf(4, boundaryFrame), coopCandidateOf(9, boundaryFrame)},
	} {
		got, ok := coopObservedCornerBoundary(Rect{0, 0, 800, 900}, coopTestScreen, order,
			cornerCycleExpansionHorizontal, coopEdgeRight, 800, 13.5, 0)
		if !ok || got.edge != 600 || got.id != 4 {
			t.Errorf("observed boundary = %+v, ok %v; want edge 600 from window 4", got, ok)
		}
	}
}
