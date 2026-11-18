package main

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// gapSettings returns the default settings with gapSize set.
func gapSettings(gap float64) SettingsSnapshot {
	s := DefaultSettings()
	s.GapSize = gap
	return s
}

// rectNear reports whether two rectangles agree to within floating-point noise.
func rectNear(a, b Rect) bool {
	const eps = 1e-6
	return math.Abs(a.X-b.X) < eps && math.Abs(a.Y-b.Y) < eps && math.Abs(a.Width-b.Width) < eps && math.Abs(a.Height-b.Height) < eps
}

// twoGapDisplays is a 1000x800 display at the origin with a 1500x900 display to its right.
var twoGapDisplays = []Display{
	{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
	{Frame: Rect{1000, 0, 1500, 900}, Visible: Rect{1000, 0, 1500, 900}},
}

// runGapAction performs one listener action on a fresh window at frame and returns its final frame.
func runGapAction(t *testing.T, settings SettingsSnapshot, displays []Display, frame Rect, action string) Rect {
	t.Helper()
	s, w, _ := gapListenerSession(settings, displays, 0, frame)
	defer s.Close()
	if err := s.Perform(action); err != nil {
		t.Fatalf("%s: %v", action, err)
	}
	return w.frame
}

// --- Pure geometry -------------------------------------------------------

func TestSharedGapEdgesDerivedFromBounds(t *testing.T) {
	bounds := Rect{0, 0, 1000, 800}
	for _, tc := range []struct {
		name   string
		target Rect
		want   gapEdges
	}{
		{"full usable frame shares nothing", Rect{0, 0, 1000, 800}, gapEdges{}},
		{"left half shares only its right edge", Rect{0, 0, 500, 800}, gapEdges{right: true}},
		{"interior cell shares all four", Rect{20, 20, 480, 760}, gapEdges{top: true, bottom: true, left: true, right: true}},
		{"3 points short of the top and left edges is still on the screen edge", Rect{3, 3, 494, 794}, gapEdges{right: true}},
		{"3 points short of the right edge is still on the screen edge", Rect{0, 0, 997, 800}, gapEdges{}},
		{"20 points short of the right edge is shared", Rect{0, 0, 980, 800}, gapEdges{right: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sharedGapEdges(tc.target, bounds); got != tc.want {
				t.Fatalf("sharedGapEdges(%+v) = %+v; want %+v", tc.target, got, tc.want)
			}
		})
	}
}

func TestApplyWindowGapsPureGeometry(t *testing.T) {
	both := gapAxes{horizontal: true, vertical: true}
	horizontal := gapAxes{horizontal: true}
	vertical := gapAxes{vertical: true}
	for _, tc := range []struct {
		name    string
		target  Rect
		axes    gapAxes
		shared  gapEdges
		gap     float64
		skipTop bool
		want    Rect
	}{
		// Maximize-like: no shared edges, so the full gap goes on all four sides.
		{"no shared edges inset all round", Rect{0, 0, 1000, 800}, both, gapEdges{}, 10, false, Rect{10, 10, 980, 780}},
		// Left half of 1000x800: X+10, width 500-10-5, Y+10, height 800-20.
		{"left half with shared right edge", Rect{0, 0, 500, 800}, both, gapEdges{right: true}, 10, false, Rect{10, 10, 485, 780}},
		// Center third of 900x800: both horizontal edges shared.
		{"center third with both horizontal edges shared", Rect{300, 0, 300, 800}, both, gapEdges{left: true, right: true}, 10, false, Rect{305, 10, 290, 780}},
		// Middle grid cell: all four edges shared.
		{"middle grid cell with all edges shared", Rect{300, 200, 300, 200}, both, gapEdges{top: true, bottom: true, left: true, right: true}, 10, false, Rect{305, 205, 290, 190}},
		{"horizontal only leaves the vertical axis", Rect{0, 0, 500, 800}, horizontal, gapEdges{right: true}, 10, false, Rect{10, 0, 485, 800}},
		{"vertical only leaves the horizontal axis", Rect{0, 0, 500, 800}, vertical, gapEdges{}, 10, false, Rect{0, 10, 500, 780}},
		{"skipTop with top not shared returns top flush", Rect{0, 0, 500, 800}, vertical, gapEdges{}, 10, true, Rect{0, 0, 500, 790}},
		{"skipTop with top shared keeps the half gap", Rect{300, 200, 300, 200}, vertical, gapEdges{top: true}, 10, true, Rect{300, 205, 300, 185}},
		{"non-zero origin bounds", Rect{-1000, 50, 500, 800}, both, gapEdges{right: true}, 10, false, Rect{-990, 60, 485, 780}},
		// Guard: a result narrower than 1 point keeps the ungapped target.
		{"guard returns target when width would drop below 1", Rect{0, 0, 15, 15}, both, gapEdges{}, 10, false, Rect{0, 0, 15, 15}},
		{"guard allows exactly 1 point", Rect{0, 0, 21, 500}, both, gapEdges{}, 10, false, Rect{10, 10, 1, 480}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := applyWindowGaps(tc.target, tc.axes, tc.shared, tc.gap, tc.skipTop); got != tc.want {
				t.Fatalf("applyWindowGaps = %+v; want %+v", got, tc.want)
			}
		})
	}
}

func TestApplyWindowGapsNonPositiveGapIsIdentity(t *testing.T) {
	target := Rect{0, 0, 500, 800}
	for _, gap := range []float64{0, -10} {
		if got := applyWindowGaps(target, gapAxes{true, true}, gapEdges{right: true}, gap, true); got != target {
			t.Fatalf("gap %v changed target to %+v", gap, got)
		}
	}
}

// --- Catalogue applicability ---------------------------------------------

// gapClassNone and its siblings name the expected gap class of each catalogue
// action. The lists below are written out here, not derived from production
// kinds, so that a new action must be classified deliberately.
type gapClassName string

const (
	gapClassNone        gapClassName = "none"
	gapClassBoth        gapClassName = "both"
	gapClassMaximize    gapClassName = "maximize"
	gapClassMaxHeight   gapClassName = "maximize-height"
	gapClassHorizMove   gapClassName = "horizontal move"
	gapClassVerticalMov gapClassName = "vertical move"
)

func gapClassByName() map[string]gapClassName {
	classes := map[string]gapClassName{}
	add := func(class gapClassName, names ...string) {
		for _, name := range names {
			if _, dup := classes[name]; dup {
				panic(fmt.Sprintf("action %s classified twice", name))
			}
			classes[name] = class
		}
	}
	add(gapClassNone,
		"tile-active-app", "cascade-active-app", "tile-all", "cascade-all", "reverse-all", "tile-rows", "tile-columns",
		"cycle-stacked-windows", "cycle-stacked-windows-backward", "left-todo", "right-todo",
		"almost-maximize", "center", "center-prominently", "specified",
		"larger", "smaller", "larger-width", "smaller-width", "larger-height", "smaller-height",
		"next-display", "previous-display",
		"display-one", "display-two", "display-three", "display-four", "display-five",
		"display-six", "display-seven", "display-eight", "display-nine")
	add(gapClassMaximize, "maximize")
	add(gapClassMaxHeight, "maximize-height")
	add(gapClassHorizMove, "move-left", "move-right")
	add(gapClassVerticalMov, "move-up", "move-down")
	add(gapClassBoth,
		"left-half", "right-half", "top-half", "bottom-half",
		"top-left", "top-right", "bottom-left", "bottom-right",
		"center-half",
		"first-third", "center-third", "last-third",
		"first-two-thirds", "center-two-thirds", "last-two-thirds",
		"first-fourth", "second-fourth", "third-fourth", "last-fourth",
		"first-three-fourths", "center-three-fourths", "last-three-fourths",
		"top-vertical-third", "middle-vertical-third", "bottom-vertical-third",
		"top-vertical-two-thirds", "bottom-vertical-two-thirds",
		"top-left-third", "top-right-third", "bottom-left-third", "bottom-right-third",
		"top-left-sixth", "top-center-sixth", "top-right-sixth",
		"bottom-left-sixth", "bottom-center-sixth", "bottom-right-sixth",
		"top-left-eighth", "top-center-left-eighth", "top-center-right-eighth", "top-right-eighth",
		"bottom-left-eighth", "bottom-center-left-eighth", "bottom-center-right-eighth", "bottom-right-eighth",
		"top-left-ninth", "top-center-ninth", "top-right-ninth",
		"middle-left-ninth", "middle-center-ninth", "middle-right-ninth",
		"bottom-left-ninth", "bottom-center-ninth", "bottom-right-ninth",
		"top-left-twelfth", "top-center-left-twelfth", "top-center-right-twelfth", "top-right-twelfth",
		"middle-left-twelfth", "middle-center-left-twelfth", "middle-center-right-twelfth", "middle-right-twelfth",
		"bottom-left-twelfth", "bottom-center-left-twelfth", "bottom-center-right-twelfth", "bottom-right-twelfth",
		"top-left-sixteenth", "top-center-left-sixteenth", "top-center-right-sixteenth", "top-right-sixteenth",
		"upper-middle-left-sixteenth", "upper-middle-center-left-sixteenth", "upper-middle-center-right-sixteenth", "upper-middle-right-sixteenth",
		"lower-middle-left-sixteenth", "lower-middle-center-left-sixteenth", "lower-middle-center-right-sixteenth", "lower-middle-right-sixteenth",
		"bottom-left-sixteenth", "bottom-center-left-sixteenth", "bottom-center-right-sixteenth", "bottom-right-sixteenth",
		"first-vertical-sixth", "second-vertical-sixth", "third-vertical-sixth",
		"fourth-vertical-sixth", "fifth-vertical-sixth", "last-vertical-sixth",
		"first-vertical-eighth", "second-vertical-eighth", "third-vertical-eighth", "fourth-vertical-eighth",
		"fifth-vertical-eighth", "sixth-vertical-eighth", "seventh-vertical-eighth", "last-vertical-eighth",
		"halve-height-up", "halve-height-down", "halve-width-left", "halve-width-right",
		"double-height-up", "double-height-down", "double-width-left", "double-width-right")
	return classes
}

func TestGapCatalogueApplicability(t *testing.T) {
	classes := gapClassByName()
	catalogue := ActionList()
	if len(classes) != len(catalogue) {
		t.Errorf("classified %d actions; catalogue has %d", len(classes), len(catalogue))
	}
	for _, d := range catalogue {
		if _, ok := classes[d.Name]; !ok {
			t.Errorf("catalogue action %q has no expected gap class", d.Name)
		}
	}
	for _, p := range []struct {
		name                                     string
		resize, applyMaximize, applyMaximizeHigh bool
	}{
		{"defaults", false, true, true},
		{"resize on", true, true, true},
		{"maximize off", false, false, true},
		{"maximize-height off", false, true, false},
		{"all toggles on with resize", true, false, false},
	} {
		t.Run(p.name, func(t *testing.T) {
			for _, d := range catalogue {
				class, ok := classes[d.Name]
				if !ok {
					continue
				}
				want := map[gapClassName]gapAxes{
					gapClassNone:        {},
					gapClassBoth:        {horizontal: true, vertical: true},
					gapClassMaximize:    {horizontal: p.applyMaximize, vertical: p.applyMaximize},
					gapClassMaxHeight:   {vertical: p.applyMaximizeHigh},
					gapClassHorizMove:   {horizontal: p.resize},
					gapClassVerticalMov: {vertical: p.resize},
				}[class]
				got := gapAxesFor(d, p.resize, p.applyMaximize, p.applyMaximizeHigh)
				if got != want {
					t.Errorf("%s (%s): gap axes = %+v; want %+v", d.Name, class, got, want)
				}
			}
		})
	}
}

// --- Listener ------------------------------------------------------------

func TestGapListenerHalvesLeaveOneGapBetween(t *testing.T) {
	left := runGapAction(t, gapSettings(10), singleDisplay, Rect{100, 100, 200, 200}, "left-half")
	right := runGapAction(t, gapSettings(10), singleDisplay, Rect{100, 100, 200, 200}, "right-half")
	if left != (Rect{10, 10, 485, 780}) {
		t.Fatalf("left-half = %+v; want {10 10 485 780}", left)
	}
	if right != (Rect{505, 10, 485, 780}) {
		t.Fatalf("right-half = %+v; want {505 10 485 780}", right)
	}
	if gutter := right.X - (left.X + left.Width); gutter != 10 {
		t.Errorf("gap between halves = %v; want 10", gutter)
	}
	if edge := 1000 - (right.X + right.Width); edge != 10 {
		t.Errorf("right margin = %v; want 10", edge)
	}
}

func TestGapListenerMaximizeInsetAllRound(t *testing.T) {
	if got := runGapAction(t, gapSettings(10), singleDisplay, Rect{100, 100, 200, 200}, "maximize"); got != (Rect{10, 10, 980, 780}) {
		t.Fatalf("maximize with gap 10 = %+v; want {10 10 980 780}", got)
	}
}

func TestGapListenerMaximizeFullFrameWhenDisabled(t *testing.T) {
	s := gapSettings(10)
	s.ApplyGapsToMaximize = false
	if got := runGapAction(t, s, singleDisplay, Rect{100, 100, 200, 200}, "maximize"); got != (Rect{0, 0, 1000, 800}) {
		t.Fatalf("maximize with applyGapsToMaximize=false = %+v; want full frame", got)
	}
}

func TestGapListenerMaximizeHeightIsVerticalOnly(t *testing.T) {
	// maximize-height keeps X and width (100, 200) and fills the height; only the vertical gap applies.
	if got := runGapAction(t, gapSettings(10), singleDisplay, Rect{100, 100, 200, 200}, "maximize-height"); got != (Rect{100, 10, 200, 780}) {
		t.Fatalf("maximize-height with gap 10 = %+v; want {100 10 200 780}", got)
	}
	s := gapSettings(10)
	s.ApplyGapsToMaximizeHeight = false
	if got := runGapAction(t, s, singleDisplay, Rect{100, 100, 200, 200}, "maximize-height"); got != (Rect{100, 0, 200, 800}) {
		t.Fatalf("maximize-height with applyGapsToMaximizeHeight=false = %+v; want {100 0 200 800}", got)
	}
}

func TestGapListenerSkipGapTopEdgeOnMaximizeHeight(t *testing.T) {
	s := gapSettings(10)
	s.SkipGapTopEdge = true
	if got := runGapAction(t, s, singleDisplay, Rect{100, 100, 200, 200}, "maximize-height"); got != (Rect{100, 0, 200, 790}) {
		t.Fatalf("maximize-height with skipGapTopEdge = %+v; want {100 0 200 790}", got)
	}
}

func TestGapListenerUngappedActionsUnchanged(t *testing.T) {
	frame := Rect{100, 100, 200, 200}
	for _, action := range []string{"almost-maximize", "center", "center-prominently", "larger", "smaller", "next-display", "previous-display", "display-two"} {
		t.Run(action, func(t *testing.T) {
			off := runGapAction(t, gapSettings(0), twoGapDisplays, frame, action)
			on := runGapAction(t, gapSettings(10), twoGapDisplays, frame, action)
			if on != off {
				t.Fatalf("%s with gap 10 = %+v; gap off = %+v; want identical", action, on, off)
			}
		})
	}
}

func TestGapListenerHalveWidthGetsFullGapsOnBothSides(t *testing.T) {
	// halve-width-left on {100,100,600,400} gives {100,100,300,400}; halve-* shares no edges, so gaps are full on every side.
	if got := runGapAction(t, gapSettings(10), singleDisplay, Rect{100, 100, 600, 400}, "halve-width-left"); got != (Rect{110, 110, 280, 380}) {
		t.Fatalf("halve-width-left with gap 10 = %+v; want {110 110 280 380}", got)
	}
}

// gapCycleFrames performs action repeatedly on one window and records each frame.
func gapCycleFrames(t *testing.T, settings SettingsSnapshot, action string, presses int) []Rect {
	t.Helper()
	s, w, _ := gapListenerSession(settings, singleDisplay, 0, Rect{100, 100, 200, 200})
	defer s.Close()
	var frames []Rect
	for i := 0; i < presses; i++ {
		if err := s.Perform(action); err != nil {
			t.Fatalf("%s press %d: %v", action, i+1, err)
		}
		frames = append(frames, w.frame)
	}
	return frames
}

func TestGapLeftHalfCycleAdvancesWithGaps(t *testing.T) {
	settings := gapSettings(10)
	settings.SubsequentExecutionMode = SubsequentResize
	got := gapCycleFrames(t, settings, "left-half", 4)
	// Cycle order is 1/2, 2/3, 1/3, then back to 1/2. The cycle floors each width to
	// whole points (500, 666, 333, 500). Each right edge is interior, so it keeps a
	// half gap (-5) and the total width loss is 15 (-10 left, -5 right).
	want := []Rect{
		{10, 10, 485, 780},
		{10, 10, 666 - 15, 780},
		{10, 10, 333 - 15, 780},
		{10, 10, 485, 780},
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("left-half press %d = %+v; want %+v", i+1, got[i], want[i])
		}
	}
}

// TestGapRepeatsAdvanceLikeUngapped checks that repeated presses under gaps
// produce the same sequence of distinct frames as ungapped presses.
func TestGapRepeatsAdvanceLikeUngapped(t *testing.T) {
	mode := func(s SettingsSnapshot) SettingsSnapshot {
		s.SubsequentExecutionMode = SubsequentResize
		return s
	}
	for _, action := range []string{"first-third", "top-vertical-third", "top-left-sixth", "top-left-sixteenth"} {
		t.Run(action, func(t *testing.T) {
			plain := gapCycleFrames(t, mode(gapSettings(0)), action, 5)
			gapped := gapCycleFrames(t, mode(gapSettings(10)), action, 5)
			distinct := 0
			for i := range plain {
				if i == 0 || !rectNear(plain[i], plain[i-1]) {
					distinct++
				}
			}
			if distinct < 2 {
				t.Fatalf("ungapped presses did not cycle: %+v", plain)
			}
			for i := range plain {
				for j := range plain {
					if rectNear(plain[i], plain[j]) != rectNear(gapped[i], gapped[j]) {
						t.Fatalf("press %d and %d: ungapped repeat=%v, gapped repeat=%v\nungapped %+v\ngapped %+v",
							i+1, j+1, rectNear(plain[i], plain[j]), rectNear(gapped[i], gapped[j]), plain, gapped)
					}
				}
			}
		})
	}
}

func TestGapListenerCombinesWithScreenEdgeGaps(t *testing.T) {
	settings := gapTestSettings()
	settings.GapSize = 10
	// The usable frame is {30,10,930,770}; left-half is {30,10,465,770} before gaps.
	if got := runGapAction(t, settings, singleDisplay, Rect{100, 100, 200, 200}, "left-half"); got != (Rect{40, 20, 450, 750}) {
		t.Fatalf("left-half with screen edge gaps and gap 10 = %+v; want {40 20 450 750}", got)
	}
}

func TestGapSettingsReloadAppliesToLaterPlacements(t *testing.T) {
	s, w, _ := gapListenerSession(DefaultSettings(), singleDisplay, 0, Rect{100, 100, 200, 200})
	defer s.Close()
	if err := s.Perform("maximize"); err != nil {
		t.Fatal(err)
	}
	if w.frame != (Rect{0, 0, 1000, 800}) {
		t.Fatalf("maximize before reload = %+v", w.frame)
	}
	s.UpdateSettings(gapSettings(10))
	if err := s.Perform("maximize"); err != nil {
		t.Fatal(err)
	}
	if w.frame != (Rect{10, 10, 980, 780}) {
		t.Fatalf("maximize after reload to gap 10 = %+v", w.frame)
	}
}

func TestGapNonPositiveSizeMatchesUnset(t *testing.T) {
	actions := []string{"maximize", "left-half", "top-left-sixth", "maximize-height", "halve-width-left", "center", "almost-maximize", "next-display"}
	for _, action := range actions {
		t.Run(action, func(t *testing.T) {
			frame := Rect{100, 100, 600, 400}
			want := runGapAction(t, DefaultSettings(), twoGapDisplays, frame, action)
			for _, gap := range []float64{0, -5} {
				if got := runGapAction(t, gapSettings(gap), twoGapDisplays, frame, action); got != want {
					t.Fatalf("gapSize %v: %s = %+v; unset = %+v", gap, action, got, want)
				}
			}
		})
	}
}

// --- Display-transfer tolerance -----------------------------------------

func TestGapTransferKeepsInsetAcrossDisplays(t *testing.T) {
	s, w, _ := gapListenerSession(gapSettings(10), twoGapDisplays, 0, Rect{100, 100, 200, 200})
	defer s.Close()
	if err := s.Perform("maximize"); err != nil {
		t.Fatal(err)
	}
	if w.frame != (Rect{10, 10, 980, 780}) {
		t.Fatalf("maximize = %+v; want {10 10 980 780}", w.frame)
	}
	if err := s.Perform("next-display"); err != nil {
		t.Fatal(err)
	}
	// Tolerance 4+10 = 14 treats the 10-point inset as touching, so the window spans the
	// destination with the same 10-point inset on every side of {1000,0,1500,900}.
	if w.frame != (Rect{1010, 10, 1480, 880}) {
		t.Fatalf("next-display with gap 10 = %+v; want {1010 10 1480 880}", w.frame)
	}
}

func TestGapTransferToleranceStaysFourWithoutGap(t *testing.T) {
	// The same 10-point inset is not touching at tolerance 4, so the window is re-centred proportionally.
	s, w, _ := gapListenerSession(gapSettings(0), twoGapDisplays, 0, Rect{10, 10, 980, 780})
	defer s.Close()
	if err := s.Perform("next-display"); err != nil {
		t.Fatal(err)
	}
	if w.frame != (Rect{1260, 60, 980, 780}) {
		t.Fatalf("next-display without gap = %+v; want {1260 60 980 780}", w.frame)
	}
}

// --- One-shot ------------------------------------------------------------

func TestGapOneShotAppliesGaps(t *testing.T) {
	run := func(action string, settings SettingsSnapshot) Rect {
		t.Helper()
		state := fakeState("w", Rect{100, 100, 200, 200})
		window := &fakeWindow{state: state, snapshot: state.frame}
		if err := performOneShotAction(action, settings, func() (historyWindow, error) { return window, nil }, func() ([]Display, int, error) {
			return singleDisplay, 0, nil
		}); err != nil {
			t.Fatal(err)
		}
		return state.frame
	}
	if got := run("maximize", gapSettings(10)); got != (Rect{10, 10, 980, 780}) {
		t.Fatalf("one-shot maximize with gap 10 = %+v", got)
	}
	if got := run("left-half", gapSettings(10)); got != (Rect{10, 10, 485, 780}) {
		t.Fatalf("one-shot left-half with gap 10 = %+v", got)
	}
	if got := run("maximize", DefaultSettings()); got != (Rect{0, 0, 1000, 800}) {
		t.Fatalf("one-shot maximize with defaults = %+v", got)
	}
}

// --- Settings ------------------------------------------------------------

func TestGapSettingsDefaults(t *testing.T) {
	for _, input := range []string{`{"version":1}`, `{}`} {
		s, err := DecodeSettings(strings.NewReader(input))
		if err != nil {
			t.Fatalf("DecodeSettings(%s): %v", input, err)
		}
		if s.GapSize != 0 || s.SkipGapTopEdge || !s.ApplyGapsToMaximize || !s.ApplyGapsToMaximizeHeight {
			t.Fatalf("DecodeSettings(%s) gaps = size %v skip %v max %v maxH %v; want 0 false true true",
				input, s.GapSize, s.SkipGapTopEdge, s.ApplyGapsToMaximize, s.ApplyGapsToMaximizeHeight)
		}
	}
}

func TestGapSettingsExplicitValues(t *testing.T) {
	s, err := DecodeSettings(strings.NewReader(`{"version":1,"gapSize":12.5,"skipGapTopEdge":true,"applyGapsToMaximize":false,"applyGapsToMaximizeHeight":false}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.GapSize != 12.5 || !s.SkipGapTopEdge || s.ApplyGapsToMaximize || s.ApplyGapsToMaximizeHeight {
		t.Fatalf("explicit gap settings decoded as %+v", s)
	}
}

func TestGapSettingsNegativeGapSizeAccepted(t *testing.T) {
	s, err := DecodeSettings(strings.NewReader(`{"version":1,"gapSize":-4}`))
	if err != nil {
		t.Fatalf("negative gapSize rejected: %v", err)
	}
	if s.GapSize != -4 {
		t.Fatalf("gapSize = %v; want -4", s.GapSize)
	}
}

func TestGapSettingsRejectsInvalidValues(t *testing.T) {
	for _, input := range []string{`{"version":1,"gapSize":1e400}`, `{"version":1,"gapSize":null}`, `{"version":1,"gapSize":"10"}`, `{"version":1,"gapSize":true}`} {
		if _, err := DecodeSettings(strings.NewReader(input)); err == nil || !strings.Contains(err.Error(), "gapSize") {
			t.Errorf("DecodeSettings(%s) error = %v; want error naming gapSize", input, err)
		}
	}
	for _, key := range []string{"skipGapTopEdge", "applyGapsToMaximize", "applyGapsToMaximizeHeight"} {
		for _, value := range []string{"null", `"yes"`, "1"} {
			input := fmt.Sprintf(`{"version":1,"%s":%s}`, key, value)
			if _, err := DecodeSettings(strings.NewReader(input)); err == nil || !strings.Contains(err.Error(), key) {
				t.Errorf("DecodeSettings(%s) error = %v; want error naming %s", input, err, key)
			}
		}
	}
}

func TestGapSettingsNonFiniteRejectedNamingKey(t *testing.T) {
	for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		s := DefaultSettings()
		s.GapSize = v
		if _, err := validateSettings(s); err == nil || !strings.Contains(err.Error(), "gapSize") {
			t.Errorf("validateSettings(gapSize=%v) error = %v; want error naming gapSize", v, err)
		}
	}
}

func TestGapSettingsLegacyDocumentRejected(t *testing.T) {
	for _, input := range []string{`{"gapSize":10}`, `{"skipGapTopEdge":true}`, `{"applyGapsToMaximize":false}`} {
		if _, err := DecodeSettings(strings.NewReader(input)); err == nil {
			t.Errorf("legacy document %s succeeded; want rejection", input)
		}
	}
}

func TestGapSettingsEncodeRoundTrip(t *testing.T) {
	want := DefaultSettings()
	want.GapSize = 12.5
	want.SkipGapTopEdge = true
	want.ApplyGapsToMaximize = false
	want.ApplyGapsToMaximizeHeight = false
	data := mustEncode(t, want)
	got, err := DecodeSettings(strings.NewReader(string(data)))
	if err != nil {
		t.Fatalf("decode encoded settings: %v\n%s", err, data)
	}
	if got.GapSize != want.GapSize || got.SkipGapTopEdge != want.SkipGapTopEdge ||
		got.ApplyGapsToMaximize != want.ApplyGapsToMaximize || got.ApplyGapsToMaximizeHeight != want.ApplyGapsToMaximizeHeight {
		t.Fatalf("round trip = %+v; want gap fields from %+v\n%s", got, want, data)
	}
}
