package main

import (
	"errors"
	"math"
	"slices"
	"testing"
)

// A half or top half carried between a landscape and a portrait display keeps
// its size and is centered along the edge it was against, as upstream
// DisplayTransfer does; a window too long for the destination still spans it.
func TestTransferRectOrientationChange(t *testing.T) {
	landscape := Rect{0, 0, 2000, 1000}
	portrait := Rect{2000, 0, 1000, 2000}
	for _, tc := range []struct {
		name                string
		window, source, dst Rect
		want                Rect
	}{
		{"top half to landscape is centered", Rect{2000, 0, 1000, 1000}, portrait, landscape, Rect{500, 0, 1000, 1000}},
		{"top half too wide spans", Rect{0, 0, 2000, 500}, landscape, portrait, Rect{2000, 0, 1000, 500}},
		{"left half to portrait", Rect{0, 0, 1000, 1000}, landscape, portrait, Rect{2000, 500, 1000, 1000}},
		{"left half to landscape", Rect{2000, 0, 500, 2000}, portrait, landscape, Rect{0, 0, 500, 1000}},
		{"maximized still spans", landscape, landscape, portrait, portrait},
		{"square destination keeps spanning", Rect{0, 0, 1000, 1000}, landscape, Rect{0, 0, 900, 900}, Rect{0, 0, 900, 900}},
		{"empty source", Rect{1, 2, 3, 4}, Rect{}, landscape, Rect{1, 2, 3, 4}},
		{"empty destination", Rect{1, 2, 3, 4}, landscape, Rect{}, Rect{1, 2, 3, 4}},
	} {
		if got := transferRect(tc.window, tc.source, tc.dst, 4); got != tc.want {
			t.Errorf("%s: got %+v; want %+v", tc.name, got, tc.want)
		}
	}
}

func TestDisplayLookupBoundaries(t *testing.T) {
	left := Display{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}
	right := Display{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}}
	displays := []Display{right, left}
	offscreen := Rect{9000, 9000, 10, 10}
	if got := BestDisplayOrdered(offscreen, nil, 0, screenOrderingMinX); got != -1 {
		t.Errorf("no displays = %d", got)
	}
	for primary, want := range map[int]int{-1: 0, 0: 0, 1: 1, 2: 0} {
		if got := BestDisplayOrdered(offscreen, displays, primary, screenOrderingMinX); got != want {
			t.Errorf("offscreen window with primary %d = %d; want %d", primary, got, want)
		}
	}
	ordered := OrderedDisplaysByX(displays, screenOrderingMinX)
	for index, want := range map[int]int{-1: 0, 0: 1, 1: 0, 2: 0} {
		if got := orderedDisplayIndex(displays, ordered, index); got != want {
			t.Errorf("orderedDisplayIndex(%d) = %d; want %d", index, got, want)
		}
	}
	next, _ := LookupAction("next-display")
	for _, current := range []int{-1, 2} {
		if _, err := transferPlacementWithTolerance(offscreen, displays, current, next, 4); !errors.Is(err, errNoDisplays) {
			t.Errorf("current %d: error = %v", current, err)
		}
	}
	for action, want := range map[string]string{"move-left": "move-right", "move-right": "move-left"} {
		if index, got := planAcrossMove(nil, 0, action, screenOrderingMinX); index != 0 || got != want {
			t.Errorf("%s with no displays = %d, %s; want 0, %s", action, index, got, want)
		}
	}
}

func TestCycleSizeBoundaries(t *testing.T) {
	for _, bits := range []int{-1, validCycleSizeBits + 1} {
		if got := cycleSizeFractions(bits); got != nil {
			t.Errorf("cycleSizeFractions(%d) = %v", bits, got)
		}
	}
	fractions := []float64{.5, .75}
	for _, tc := range []struct {
		current, index int
		fraction       float64
	}{
		{-1, 0, .5}, {0, 1, .75}, {1, 0, .5}, {2, 0, .5},
	} {
		fraction, index, ok := nextCycleSize(fractions, tc.current)
		if !ok || index != tc.index || fraction != tc.fraction {
			t.Errorf("nextCycleSize(%d) = %v, %d, %v", tc.current, fraction, index, ok)
		}
	}
	if fraction, index, ok := nextCycleSize(nil, 0); ok || index != -1 || fraction != .5 {
		t.Errorf("empty list = %v, %d, %v", fraction, index, ok)
	}
}

func TestSplitPlacementsIgnoreOtherActions(t *testing.T) {
	window, bounds := Rect{1, 2, 3, 4}, Rect{0, 0, 100, 100}
	if got := halfSplitPlacement(window, bounds, "top-left", defaultSideSplit); got != window {
		t.Errorf("half placement of a corner = %+v", got)
	}
	if got := cornerSplitPlacement(window, bounds, "left-half", defaultSideSplit); got != window {
		t.Errorf("corner placement of a half = %+v", got)
	}
	if got := halfCyclePlacement(window, bounds, "maximize", .5); got != window {
		t.Errorf("half cycle of maximize = %+v", got)
	}
	for _, action := range []string{"top-left", "top-right", "bottom-left", "bottom-right"} {
		if got := cornerAction(cornerPosition(action)); got != action {
			t.Errorf("corner round trip %s = %s", action, got)
		}
	}
	if got := cornerPosition("left-half"); got != -1 {
		t.Errorf("cornerPosition of a half = %d", got)
	}
}

func TestPlanCascadeActiveAppFramesBoundaries(t *testing.T) {
	bounds, window := Rect{0, 0, 100, 100}, Rect{0, 0, 50, 50}
	if got, err := PlanCascadeActiveAppFrames(Rect{}, nil, 30); err != nil || len(got) != 0 || got == nil {
		t.Errorf("no windows = %v, %v; want an empty plan", got, err)
	}
	for name, tc := range map[string]struct {
		bounds, first Rect
		delta         float64
	}{
		"empty bounds":    {Rect{}, window, 30},
		"NaN bounds":      {Rect{math.NaN(), 0, 100, 100}, window, 30},
		"negative offset": {bounds, window, -1},
		"infinite offset": {bounds, window, math.Inf(1)},
		"empty window":    {bounds, Rect{}, 30},
		"NaN window":      {bounds, Rect{0, math.NaN(), 50, 50}, 30},
	} {
		if got, err := PlanCascadeActiveAppFrames(tc.bounds, []Rect{tc.first}, tc.delta); err == nil {
			t.Errorf("%s: planned %v", name, got)
		}
	}
	// More windows than points of room: the offset shrinks and every frame fits.
	input := slices.Repeat([]Rect{window}, 200)
	frames, err := PlanCascadeActiveAppFrames(bounds, input, 30)
	if err != nil {
		t.Fatal(err)
	}
	for i, f := range frames {
		if f.Width <= 0 || f.Height <= 0 || f.X < -1e-9 || f.Y < -1e-9 || f.maxX() > 100+1e-9 || f.maxY() > 100+1e-9 {
			t.Fatalf("frame %d = %+v leaves the bounds", i, f)
		}
	}
}

// A range narrows toward what the application accepted and is left alone when
// that would empty it.
func TestGridConstraintObserving(t *testing.T) {
	ranged := resizableGridConstraint(100, 500)
	for _, tc := range []struct {
		name                string
		from                gridConstraint
		achieved, requested int
		want                gridConstraint
	}{
		{"larger than asked raises the minimum", ranged, 300, 200, resizableGridConstraint(300, 500)},
		{"smaller than asked lowers the maximum", ranged, 150, 200, resizableGridConstraint(100, 150)},
		{"exact changes nothing", ranged, 200, 200, ranged},
		{"minimum past the maximum is ignored", ranged, 600, 200, ranged},
		{"maximum under the minimum is ignored", ranged, 50, 200, ranged},
		{"fixed never changes", fixedGridConstraint(250), 300, 200, fixedGridConstraint(250)},
	} {
		if got := tc.from.observing(tc.achieved, tc.requested); got != tc.want {
			t.Errorf("%s: got %+v; want %+v", tc.name, got, tc.want)
		}
	}
}

func TestStackHelperBoundaries(t *testing.T) {
	frames := []Rect{{0, 0, 100, 100}}
	for _, member := range []int{-1, 1} {
		if _, ok := stackAnchor(member, frames, 30, 2, nil); ok {
			t.Errorf("stackAnchor(%d) found an anchor", member)
		}
	}
	if got := stackBadgeSameSizeIndices(nil, 30, 2, 2); got != nil {
		t.Errorf("no frames = %v", got)
	}
	for _, tc := range []struct {
		a, b []stackWindowID
		want bool
	}{
		{nil, nil, true},
		{[]stackWindowID{1, 2}, []stackWindowID{2, 1}, true},
		{[]stackWindowID{1}, []stackWindowID{1, 2}, false},
		{[]stackWindowID{1, 2}, []stackWindowID{1}, false},
	} {
		if got := sameStackIDSet(tc.a, tc.b); got != tc.want {
			t.Errorf("sameStackIDSet(%v, %v) = %v", tc.a, tc.b, got)
		}
	}
}
