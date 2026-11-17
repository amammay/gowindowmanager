package main

import (
	"errors"
	"testing"
)

// alignBounds is the visible frame of the single display these tests use.
var alignBounds = Rect{0, 0, 1200, 800}

func TestAlignConstrainedFrame(t *testing.T) {
	leftHalf := Rect{0, 0, 600, 800}
	rightHalf := Rect{600, 0, 600, 800}
	cases := []struct {
		name    string
		actual  Rect
		zone    Rect
		initial Rect
		mode    edgeAlignment
		gap     float64
		noClamp bool
		want    Rect
	}{
		{"edges right half aligns right", Rect{600, 0, 400, 800}, rightHalf, rightHalf, edgeAlignmentEdgesAndCorners, 0, false, Rect{800, 0, 400, 800}},
		{"edges left half aligns left", Rect{300, 0, 400, 800}, leftHalf, leftHalf, edgeAlignmentEdgesAndCorners, 0, false, Rect{0, 0, 400, 800}},
		{"edges top half aligns top", Rect{0, 50, 1200, 300}, Rect{0, 0, 1200, 400}, Rect{0, 0, 1200, 400}, edgeAlignmentEdgesAndCorners, 0, false, Rect{0, 0, 1200, 300}},
		{"edges bottom half aligns bottom", Rect{0, 450, 1200, 300}, Rect{0, 400, 1200, 400}, Rect{0, 400, 1200, 400}, edgeAlignmentEdgesAndCorners, 0, false, Rect{0, 500, 1200, 300}},
		{"edges with both sides shared centers width", Rect{0, 0, 900, 400}, Rect{0, 0, 1200, 400}, Rect{0, 0, 1200, 400}, edgeAlignmentEdgesAndCorners, 0, false, Rect{150, 0, 900, 400}},
		{"neither shared centers both axes", Rect{300, 200, 400, 300}, Rect{300, 200, 600, 400}, Rect{300, 200, 600, 400}, edgeAlignmentEdgesAndCorners, 0, false, Rect{400, 250, 400, 300}},
		{"centering rounds half away from zero", Rect{10, 10, 400, 700}, Rect{10, 10, 601, 780}, Rect{10, 10, 601, 780}, edgeAlignmentEdgesAndCorners, 0, false, Rect{111, 50, 400, 700}},
		{"width one point short does not move", Rect{600, 0, 599, 800}, rightHalf, rightHalf, edgeAlignmentEdgesAndCorners, 0, false, Rect{600, 0, 599, 800}},
		{"width two points short moves", Rect{600, 0, 598, 800}, rightHalf, rightHalf, edgeAlignmentEdgesAndCorners, 0, false, Rect{602, 0, 598, 800}},
		{"height one point short does not move", Rect{0, 401, 1200, 399}, Rect{0, 400, 1200, 400}, Rect{0, 400, 1200, 400}, edgeAlignmentEdgesAndCorners, 0, false, Rect{0, 401, 1200, 399}},
		{"corners keeps a top-left corner", Rect{50, 50, 400, 300}, Rect{0, 0, 600, 400}, Rect{0, 0, 600, 400}, edgeAlignmentCorners, 0, false, Rect{0, 0, 400, 300}},
		{"corners keeps a bottom-right corner", Rect{650, 450, 400, 300}, Rect{600, 400, 600, 400}, Rect{600, 400, 600, 400}, edgeAlignmentCorners, 0, false, Rect{800, 500, 400, 300}},
		{"corners centers a left half with three shared edges", Rect{0, 0, 400, 700}, leftHalf, leftHalf, edgeAlignmentCorners, 0, false, Rect{100, 50, 400, 700}},
		{"corners centers a right half, which is not a corner", Rect{600, 0, 400, 800}, rightHalf, rightHalf, edgeAlignmentCorners, 0, false, Rect{700, 0, 400, 800}},
		{"edges keeps a left half's left edge where corners centers", Rect{0, 0, 400, 700}, leftHalf, leftHalf, edgeAlignmentEdgesAndCorners, 0, false, Rect{0, 50, 400, 700}},
		{"centered ignores shared edges", Rect{600, 0, 400, 800}, rightHalf, rightHalf, edgeAlignmentCentered, 0, false, Rect{700, 0, 400, 800}},
		{"leadingCorner takes the zone origin", Rect{650, 30, 400, 300}, rightHalf, rightHalf, edgeAlignmentLeadingCorner, 0, false, Rect{600, 0, 400, 300}},
		{"clamp moves right overflow back with gap", Rect{900, 0, 400, 800}, Rect{900, 0, 300, 800}, Rect{900, 0, 300, 800}, edgeAlignmentLeadingCorner, 10, false, Rect{790, 0, 400, 800}},
		{"clamp moves top overflow down to gap", Rect{100, -5, 400, 300}, Rect{100, -5, 400, 300}, Rect{100, -5, 400, 300}, edgeAlignmentLeadingCorner, 10, false, Rect{100, 10, 400, 300}},
		{"clamp moves bottom overflow up without gap", Rect{0, 700, 400, 300}, Rect{0, 700, 400, 300}, Rect{0, 700, 400, 300}, edgeAlignmentLeadingCorner, 10, false, Rect{0, 500, 400, 300}},
		{"clamp leaves a window that does not fit", Rect{900, 0, 1300, 800}, Rect{900, 0, 600, 800}, Rect{900, 0, 600, 800}, edgeAlignmentLeadingCorner, 10, false, Rect{900, 0, 1300, 800}},
		{"no clamp when constrainToScreen is false", Rect{900, 0, 400, 800}, Rect{900, 0, 300, 800}, Rect{900, 0, 300, 800}, edgeAlignmentLeadingCorner, 10, true, Rect{900, 0, 400, 800}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := alignConstrainedFrame(tc.actual, tc.zone, tc.initial, alignBounds, tc.mode, tc.gap, !tc.noClamp)
			if got != tc.want {
				t.Fatalf("alignConstrainedFrame = %+v; want %+v", got, tc.want)
			}
		})
	}
}

func TestSharedAlignmentEdgesAreExact(t *testing.T) {
	// One point inside the screen edge is not shared: the comparison has no tolerance.
	got := sharedAlignmentEdges(Rect{0, 1, 600, 799}, alignBounds)
	want := alignmentEdges{top: false, bottom: true, left: true, right: false}
	if got != want {
		t.Fatalf("sharedAlignmentEdges = %+v; want %+v", got, want)
	}
}

func TestActionResizes(t *testing.T) {
	cases := []struct {
		action string
		resize bool // resizeOnDirectionalMove
		want   bool
	}{
		{"right-half", false, true},
		{"maximize", false, true},
		{"larger", false, true},
		{"double-width-left", false, true},
		{"specified", false, true},
		{"center", false, false},
		{"center-prominently", false, false},
		{"next-display", false, false},
		{"previous-display", false, false},
		{"display-1", false, false},
		{"move-left", false, false},
		{"move-left", true, true},
		{"move-up", true, true},
		{"restore", false, false},
		{"not-an-action", false, false},
	}
	for _, tc := range cases {
		if got := actionResizes(tc.action, tc.resize); got != tc.want {
			t.Errorf("actionResizes(%q, resizeOnDirectionalMove=%v) = %v; want %v", tc.action, tc.resize, got, tc.want)
		}
	}
	for _, action := range []string{"double-height-up", "double-height-down", "double-width-left", "double-width-right"} {
		if !actionAllowedToExtendOutsideScreen(action) {
			t.Errorf("%s not allowed to extend outside the screen", action)
		}
	}
	if actionAllowedToExtendOutsideScreen("right-half") {
		t.Error("right-half allowed to extend outside the screen")
	}
}

func TestEdgeAlignmentFromSettingMapsUnknownToDefault(t *testing.T) {
	for v, want := range map[int]edgeAlignment{0: edgeAlignmentEdgesAndCorners, 1: edgeAlignmentEdgesAndCorners, 2: edgeAlignmentCorners, 3: edgeAlignmentCentered, 4: edgeAlignmentLeadingCorner, 9: edgeAlignmentEdgesAndCorners} {
		if got := edgeAlignmentFromSetting(v); got != want {
			t.Errorf("edgeAlignmentFromSetting(%d) = %d; want %d", v, got, want)
		}
	}
}

// Listener tests drive a fake app that caps the width of a write, as the
// native application does, and check the realignment second write.

func TestRealignRightHalfCappedWidthAlignsRightAndSucceeds(t *testing.T) {
	a := ffWin("a", Rect{100, 100, 300, 200})
	b := newFFBackend(a)
	b.queue("a")
	s := ffSession(b, false, SubsequentNone)
	a.script = []ffApply{{kind: ffConstrain, frame: Rect{600, 0, 400, 800}}}
	if err := s.Perform("right-half"); err != nil {
		t.Fatalf("right-half err=%v; want realigned success", err)
	}
	if want := (Rect{800, 0, 400, 800}); a.frame != want {
		t.Fatalf("frame=%+v want %+v", a.frame, want)
	}
	if got := s.states[0].lastFrame; got != a.frame {
		t.Fatalf("lastFrame=%+v want the realigned frame %+v", got, a.frame)
	}
	if s.states[0].constrainedValid {
		t.Fatal("constrained marker still set after a realigned success")
	}
	s.Close()
}

func TestRealignCenteredModeCentersCappedWidth(t *testing.T) {
	a := ffWin("a", Rect{100, 100, 300, 200})
	b := newFFBackend(a)
	b.queue("a")
	s := ffSession(b, false, SubsequentNone)
	s.moveFixedSizeToEdge = edgeAlignmentCentered
	a.script = []ffApply{{kind: ffConstrain, frame: Rect{600, 0, 400, 800}}}
	if err := s.Perform("right-half"); err != nil {
		t.Fatalf("right-half err=%v; want realigned success", err)
	}
	if want := (Rect{700, 0, 400, 800}); a.frame != want {
		t.Fatalf("frame=%+v want %+v", a.frame, want)
	}
	s.Close()
}

func TestRealignGappedTargetKeepsGapInsideBounds(t *testing.T) {
	a := ffWin("a", Rect{100, 100, 300, 200})
	b := newFFBackend(a)
	b.queue("a")
	s := ffSession(b, false, SubsequentNone)
	s.gapSize = 10
	// The gapped right half is {605 10 585 780}; the app caps its width to 400.
	a.script = []ffApply{{kind: ffConstrain, frame: Rect{605, 10, 400, 780}}}
	if err := s.Perform("right-half"); err != nil {
		t.Fatalf("right-half err=%v; want realigned success", err)
	}
	if want := (Rect{790, 10, 400, 780}); a.frame != want {
		t.Fatalf("frame=%+v want %+v", a.frame, want)
	}
	s.Close()
}

func TestRealignSkipsNonResizingCenter(t *testing.T) {
	a := ffWin("a", Rect{100, 100, 300, 200})
	b := newFFBackend(a)
	b.queue("a")
	s := ffSession(b, false, SubsequentNone)
	constrained := Rect{450, 300, 200, 200}
	a.script = []ffApply{{kind: ffConstrain, frame: constrained}}
	if err := s.Perform("center"); !ffIsConstrained(err, constrained) {
		t.Fatalf("center err=%v; want constrained error at %+v", err, constrained)
	}
	if a.frame != constrained {
		t.Fatalf("center moved the constrained window to %+v; want no realignment", a.frame)
	}
	if len(s.states) != 0 {
		t.Fatalf("untracked center tracked %d windows", len(s.states))
	}
	s.Close()
}

func TestRealignSecondConstrainedWriteIsReported(t *testing.T) {
	a := ffWin("a", Rect{100, 100, 300, 200})
	b := newFFBackend(a)
	b.queue("a", "a")
	s := ffSession(b, false, SubsequentNone)
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	before := ffSnapshot(s)
	first, second := Rect{600, 0, 400, 800}, Rect{600, 0, 350, 800}
	a.script = []ffApply{{kind: ffConstrain, frame: first}, {kind: ffConstrain, frame: second}}
	if err := s.Perform("right-half"); !ffIsConstrained(err, second) {
		t.Fatalf("err=%v; want the second constrained error at %+v", err, second)
	}
	if a.frame != second {
		t.Fatalf("frame=%+v want %+v", a.frame, second)
	}
	ffAssertStatesExceptMarker(t, s, before, second)
	s.Close()
}

func TestRealignRefusedSecondWriteReportsFirstConstrainedError(t *testing.T) {
	a := ffWin("a", Rect{100, 100, 300, 200})
	b := newFFBackend(a)
	b.queue("a", "a")
	s := ffSession(b, false, SubsequentNone)
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	before := ffSnapshot(s)
	first := Rect{600, 0, 400, 800}
	a.script = ffConstrainRefusedRealign(first)
	if err := s.Perform("right-half"); !ffIsConstrained(err, first) {
		t.Fatalf("err=%v; want the constrained error at %+v", err, first)
	}
	if a.frame != first {
		t.Fatalf("frame=%+v want the constrained frame %+v", a.frame, first)
	}
	ffAssertStatesExceptMarker(t, s, before, first)
	s.Close()
}

func TestOneShotRealignsConstrainedRightHalf(t *testing.T) {
	a := ffWin("a", Rect{100, 100, 300, 200})
	b := newFFBackend(a)
	b.queue("a")
	a.script = []ffApply{{kind: ffConstrain, frame: Rect{600, 0, 400, 800}}}
	if err := performOneShotActionWithWarp("right-half", DefaultSettings(), b.open, b.displays, nil, nil); err != nil {
		t.Fatalf("one-shot right-half err=%v; want realigned success", err)
	}
	if want := (Rect{800, 0, 400, 800}); a.frame != want {
		t.Fatalf("frame=%+v want %+v", a.frame, want)
	}
}

func TestOneShotConstrainedWriteWithoutRealignReturnsError(t *testing.T) {
	a := ffWin("a", Rect{100, 100, 300, 200})
	b := newFFBackend(a)
	b.queue("a")
	constrained := Rect{450, 300, 200, 200}
	a.script = []ffApply{{kind: ffConstrain, frame: constrained}}
	err := performOneShotActionWithWarp("center", DefaultSettings(), b.open, b.displays, nil, nil)
	var ce *constrainedPlacementError
	if !errors.As(err, &ce) || ce.Actual != constrained {
		t.Fatalf("one-shot center err=%v; want constrained error at %+v", err, constrained)
	}
	if a.frame != constrained {
		t.Fatalf("frame=%+v want %+v", a.frame, constrained)
	}
}
