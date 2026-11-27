package main

import (
	"strings"
	"testing"
)

// Two side-by-side displays: A on the left, B on the right, both 1000x800.
var cursorTwoDisplays = []Display{
	{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
	{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
}

// cursorThreeDisplays adds C to the right of B.
var cursorThreeDisplays = []Display{
	cursorTwoDisplays[0],
	cursorTwoDisplays[1],
	{Frame: Rect{2000, 0, 1000, 800}, Visible: Rect{2000, 0, 1000, 800}},
}

// fixedCursor reports the mouse at (x, y) on every query.
func fixedCursor(x, y float64) func() (float64, float64, bool) {
	return func() (float64, float64, bool) { return x, y, true }
}

// cursorTestSession builds a fake session with one window "w" on the given
// displays. The cursor query is injected directly; no native call is made.
func cursorTestSession(displays []Display, window Rect, enabled bool, cursor func() (float64, float64, bool), presses int) (*actionSession, *fakeWindowState) {
	w := fakeState("w", window)
	next := make([]string, presses)
	for i := range next {
		next[i] = "w"
	}
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": w}, next: next, displayList: displays}
	s := newFakeSession(b, false)
	s.useCursorScreenDetection = enabled
	s.cursorLocation = cursor
	return s, w
}

func performCursorAction(t *testing.T, s *actionSession, action string) {
	t.Helper()
	if err := s.Perform(action); err != nil {
		t.Fatalf("%s: %v", action, err)
	}
}

func TestCursorDisplayIndexContainment(t *testing.T) {
	negative := []Display{
		{Frame: Rect{-1000, -200, 1000, 800}, Visible: Rect{-1000, -200, 1000, 800}},
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
	}
	for _, tc := range []struct {
		name      string
		x, y      float64
		displays  []Display
		wantIndex int
		wantOK    bool
	}{
		{"inside first", 500, 400, cursorTwoDisplays, 0, true},
		{"inside second", 1500, 400, cursorTwoDisplays, 1, true},
		{"just left of shared edge", 999.5, 400, cursorTwoDisplays, 0, true},
		{"shared edge belongs to the right display", 1000, 400, cursorTwoDisplays, 1, true},
		{"top edge is inside", 1500, 0, cursorTwoDisplays, 1, true},
		{"right edge of last display is outside", 2000, 400, cursorTwoDisplays, 0, false},
		{"bottom edge is outside", 1500, 800, cursorTwoDisplays, 0, false},
		{"outside all displays", -0.5, 400, cursorTwoDisplays, 0, false},
		{"negative origin top-left is inside", -1000, -200, negative, 0, true},
		{"negative origin near bottom-right is inside", -0.001, 599.9, negative, 0, true},
		{"gap between negative and primary display", 0, -1, negative, 0, false},
		{"far outside negative origin", -500, -300, negative, 0, false},
		{"single display is never selected", 500, 400, cursorTwoDisplays[:1], 0, false},
		{"no displays", 500, 400, nil, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := cursorDisplayIndex(tc.x, tc.y, tc.displays)
			if got != tc.wantIndex || ok != tc.wantOK {
				t.Fatalf("cursorDisplayIndex(%v, %v) = (%d, %v); want (%d, %v)", tc.x, tc.y, got, ok, tc.wantIndex, tc.wantOK)
			}
		})
	}
}

func TestCursorScreenDetectionPlacesOnCursorDisplay(t *testing.T) {
	// The window sits on A; the cursor is on B.
	window := Rect{100, 100, 300, 300}
	for _, tc := range []struct {
		action string
		want   Rect
	}{
		{"left-half", Rect{1000, 0, 500, 800}},
		{"right-half", Rect{1500, 0, 500, 800}},
		{"maximize", Rect{1000, 0, 1000, 800}},
		{"center", Rect{1350, 250, 300, 300}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			s, w := cursorTestSession(cursorTwoDisplays, window, true, fixedCursor(1500, 400), 1)
			defer s.Close()
			performCursorAction(t, s, tc.action)
			if w.frame != tc.want {
				t.Fatalf("%s with cursor on B = %+v; want %+v", tc.action, w.frame, tc.want)
			}
		})
	}
}

func TestCursorScreenDetectionGridUsesCursorDisplay(t *testing.T) {
	window := Rect{100, 100, 300, 300}
	s, w := cursorTestSession(cursorTwoDisplays, window, true, fixedCursor(1500, 400), 1)
	defer s.Close()
	s.subsequentExecutionMode = SubsequentResize
	const action = "top-left-ninth"
	want, _ := gridNinthPlacement(action, "", false, window, cursorTwoDisplays[1].Visible)
	performCursorAction(t, s, action)
	if w.frame != want {
		t.Fatalf("%s with cursor on B = %+v; want %+v on B", action, w.frame, want)
	}
	if w.frame.X < 1000 {
		t.Fatalf("%s landed on A: %+v", action, w.frame)
	}
}

func TestCursorScreenDetectionNextDisplayCountsFromWindowDisplay(t *testing.T) {
	// Upstream 2.0.5 testNextDisplayCountsFromWindowDisplay: the window overlaps A
	// and the cursor is on B. Display actions count from the window's display, so
	// next-display moves from A to B whether the setting is on or off.
	window := Rect{100, 100, 300, 300}
	for _, enabled := range []bool{true, false} {
		s, w := cursorTestSession(cursorThreeDisplays, window, enabled, fixedCursor(1500, 400), 1)
		performCursorAction(t, s, "next-display")
		s.Close()
		if w.frame.X < 1000 || w.frame.X >= 2000 {
			t.Fatalf("next-display (setting %v) with cursor on B = %+v; want a frame on B", enabled, w.frame)
		}
	}
	// A one-shot display action ignores the cursor too.
	settings := DefaultSettings()
	settings.UseCursorScreenDetection = true
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": fakeState("w", window)}, next: []string{"w"}, displayList: cursorThreeDisplays}
	if err := performOneShotActionWithCursor("next-display", settings, b.open, b.displays, fixedCursor(1500, 400)); err != nil {
		t.Fatal(err)
	}
	if got := b.states["w"].frame; got.X < 1000 || got.X >= 2000 {
		t.Fatalf("one-shot next-display with cursor on B = %+v; want a frame on B", got)
	}
}

func TestCursorScreenDetectionPointingElsewhereIsNotARepeatAcrossMonitor(t *testing.T) {
	// Upstream 2.0.5 testPointingAtAnotherDisplayIsNotARepeatWhenRepeatsCrossDisplays.
	cursor := [2]float64{100, 400} // A first, then B
	current := func() (float64, float64, bool) { return cursor[0], cursor[1], true }
	s, w := cursorTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, true, current, 2)
	defer s.Close()
	s.subsequentExecutionMode = SubsequentAcrossMonitor

	performCursorAction(t, s, "left-half")
	if w.frame != (Rect{0, 0, 500, 800}) {
		t.Fatalf("first left-half with cursor on A = %+v; want A's left half", w.frame)
	}
	cursor = [2]float64{1500, 400}
	performCursorAction(t, s, "left-half")
	// Treated as a repeat, this used to bounce the window to the right half of A.
	if want := (Rect{1000, 0, 500, 800}); w.frame != want {
		t.Fatalf("left-half with cursor moved to B = %+v; want B's left half %+v", w.frame, want)
	}
}

func TestCursorScreenDetectionPointingElsewhereIsNotARepeatCycleMonitor(t *testing.T) {
	cursor := [2]float64{100, 400}
	current := func() (float64, float64, bool) { return cursor[0], cursor[1], true }
	s, w := cursorTestSession(cursorThreeDisplays, Rect{100, 100, 300, 300}, true, current, 2)
	defer s.Close()
	s.subsequentExecutionMode = SubsequentCycleMonitor

	performCursorAction(t, s, "left-half")
	cursor = [2]float64{1500, 400}
	performCursorAction(t, s, "left-half")
	if want := (Rect{1000, 0, 500, 800}); w.frame != want {
		t.Fatalf("left-half with cursor moved to B = %+v; want B's left half %+v", w.frame, want)
	}
}

func TestCursorScreenDetectionPointingElsewhereIsNotARepeatResize(t *testing.T) {
	// Upstream 2.0.5 testPointingAtAnotherDisplayIsNotARepeatWhenRepeatsCycleSizes.
	cursor := [2]float64{100, 400}
	current := func() (float64, float64, bool) { return cursor[0], cursor[1], true }
	s, w := cursorTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, true, current, 2)
	defer s.Close()
	s.subsequentExecutionMode = SubsequentResize

	performCursorAction(t, s, "left-half")
	cursor = [2]float64{1500, 400}
	performCursorAction(t, s, "left-half")
	if want := (Rect{1000, 0, 500, 800}); w.frame != want {
		t.Fatalf("left-half with cursor moved to B = %+v; want B's left half %+v", w.frame, want)
	}
	if len(s.states) != 1 || s.states[0].actionCount != 1 {
		t.Fatalf("states = %+v; want one window with count 1", s.states)
	}
}

func TestCursorScreenDetectionRepeatWithoutMovingCursorCrossesDisplays(t *testing.T) {
	// Upstream 2.0.5 testRepeatWithoutMovingCursorStillCrossesDisplays.
	s, w := cursorTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, true, fixedCursor(100, 400), 3)
	defer s.Close()
	s.subsequentExecutionMode = SubsequentAcrossMonitor
	performCursorAction(t, s, "left-half")
	performCursorAction(t, s, "left-half")
	if want := (Rect{1500, 0, 500, 800}); w.frame != want {
		t.Fatalf("second left-half = %+v; want B's right half %+v", w.frame, want)
	}
	// The window has left the cursor's display, but the walk continues from where it is.
	performCursorAction(t, s, "left-half")
	if want := (Rect{1000, 0, 500, 800}); w.frame != want {
		t.Fatalf("third left-half = %+v; want B's left half %+v", w.frame, want)
	}
}

func TestCursorScreenDetectionRepeatWithoutMovingCursorCyclesSizes(t *testing.T) {
	// Upstream 2.0.5 testRepeatWithoutMovingCursorStillCyclesSizes.
	s, w := cursorTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, true, fixedCursor(1500, 400), 2)
	defer s.Close()
	s.subsequentExecutionMode = SubsequentResize
	performCursorAction(t, s, "left-half")
	performCursorAction(t, s, "left-half")
	if w.frame.X != 1000 || w.frame.Width == 500 {
		t.Fatalf("repeated left-half = %+v; want a cycled size on B", w.frame)
	}
	if s.states[0].actionCount != 2 {
		t.Fatalf("count = %d; want 2", s.states[0].actionCount)
	}
}

func TestCursorScreenDetectionAnotherCommandAfterCyclingGoesToCursorDisplay(t *testing.T) {
	// Upstream 2.0.5 testAnotherCommandAfterCyclingDisplaysGoesToCursorDisplay.
	s, w := cursorTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, true, fixedCursor(100, 400), 3)
	defer s.Close()
	s.subsequentExecutionMode = SubsequentCycleMonitor
	performCursorAction(t, s, "top-left")
	performCursorAction(t, s, "top-left")
	if w.frame.X < 1000 {
		t.Fatalf("repeated top-left = %+v; want it cycled onto B", w.frame)
	}
	performCursorAction(t, s, "top-right")
	if want := (Rect{500, 0, 500, 400}); w.frame != want {
		t.Fatalf("top-right after cycling = %+v; want A's top right %+v", w.frame, want)
	}
}

func TestCursorScreenDetectionRepeatedMaximizeOnAnotherDisplayMaximizes(t *testing.T) {
	// Pointing at another display makes maximize a first press there, so it does not
	// restore the frame the window had before the first maximize.
	cursor := [2]float64{100, 400}
	current := func() (float64, float64, bool) { return cursor[0], cursor[1], true }
	s, w := cursorTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, true, current, 2)
	defer s.Close()
	s.repeatedMaximizeRestoresPrevious = true
	performCursorAction(t, s, "maximize")
	cursor = [2]float64{1500, 400}
	performCursorAction(t, s, "maximize")
	if want := (Rect{1000, 0, 1000, 800}); w.frame != want {
		t.Fatalf("maximize with cursor on B = %+v; want B maximized %+v", w.frame, want)
	}
}

func TestCursorScreenDetectionWarpSkippedOntoCursorDisplay(t *testing.T) {
	// Upstream 2.0.5 testCursorStaysPutWhenWindowMovesToItsDisplay.
	s, w := cursorTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, true, fixedCursor(1500, 400), 1)
	defer s.Close()
	s.moveCursorAcrossDisplays = true
	warps := 0
	s.warpCursor = func(x, y float64) bool { warps++; return true }
	performCursorAction(t, s, "left-half")
	if w.frame != (Rect{1000, 0, 500, 800}) {
		t.Fatalf("left-half = %+v; want B's left half", w.frame)
	}
	if warps != 0 {
		t.Fatalf("warps = %d; want 0 with the cursor already on B", warps)
	}
}

func TestCursorScreenDetectionWarpedCursorCountsAsSameDisplay(t *testing.T) {
	// Upstream 2.0.5 testCursorMovedAlongWithWindowStillCountsAsTheSameDisplay.
	cursor := [2]float64{100, 400}
	current := func() (float64, float64, bool) { return cursor[0], cursor[1], true }
	s, w := cursorTestSession(cursorThreeDisplays, Rect{100, 100, 300, 300}, true, current, 3)
	defer s.Close()
	s.subsequentExecutionMode = SubsequentCycleMonitor
	s.moveCursorAcrossDisplays = true
	warps := 0
	s.warpCursor = func(x, y float64) bool { warps++; cursor = [2]float64{x, y}; return true }
	performCursorAction(t, s, "top-left")
	performCursorAction(t, s, "top-left")
	if warps != 1 || w.frame.X < 1000 || w.frame.X >= 2000 {
		t.Fatalf("after the cycle: warps = %d, frame = %+v; want one warp and the window on B", warps, w.frame)
	}
	if !s.states[0].cursorScreenSet || s.states[0].cursorScreenFrame != cursorThreeDisplays[1].Frame {
		t.Fatalf("recorded cursor display = %+v; want B", s.states[0].cursorScreenFrame)
	}
	// The cursor followed the window, so the next press still cycles on to C.
	performCursorAction(t, s, "top-left")
	if w.frame.X < 2000 {
		t.Fatalf("third top-left = %+v; want it cycled onto C", w.frame)
	}
}

func TestCursorScreenDetectionOffRecordsNothing(t *testing.T) {
	// Upstream 2.0.5 testCursorDisplayIsIgnoredWhenSettingIsOff.
	s, w := cursorTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, false, fixedCursor(1500, 400), 1)
	defer s.Close()
	performCursorAction(t, s, "left-half")
	if w.frame != (Rect{0, 0, 500, 800}) {
		t.Fatalf("left-half = %+v; want A's left half", w.frame)
	}
	if s.states[0].cursorScreenSet {
		t.Fatal("cursor display recorded with the setting off")
	}
}

func TestCursorScreenDetectionFallsBackToWindowDisplay(t *testing.T) {
	window := Rect{100, 100, 300, 300}
	want := Rect{0, 0, 500, 800} // the window's display A, left half
	for _, tc := range []struct {
		name     string
		displays []Display
		cursor   func() (float64, float64, bool)
	}{
		{"cursor outside every display", cursorTwoDisplays, fixedCursor(5000, 5000)},
		{"cursor query unavailable", cursorTwoDisplays, func() (float64, float64, bool) { return 0, 0, false }},
		{"single display", cursorTwoDisplays[:1], fixedCursor(500, 400)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			on, onWindow := cursorTestSession(tc.displays, window, true, tc.cursor, 1)
			defer on.Close()
			performCursorAction(t, on, "left-half")

			off, offWindow := cursorTestSession(tc.displays, window, false, tc.cursor, 1)
			defer off.Close()
			performCursorAction(t, off, "left-half")

			if onWindow.frame != offWindow.frame {
				t.Fatalf("setting on = %+v; setting off = %+v; want identical", onWindow.frame, offWindow.frame)
			}
			if onWindow.frame != want {
				t.Fatalf("fallback left-half = %+v; want %+v", onWindow.frame, want)
			}
		})
	}
}

func TestCursorScreenDetectionOffKeepsWindowDisplay(t *testing.T) {
	calls := 0
	cursor := func() (float64, float64, bool) {
		calls++
		return 1500, 400, true
	}
	s, w := cursorTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, false, cursor, 1)
	defer s.Close()
	performCursorAction(t, s, "left-half")
	if want := (Rect{0, 0, 500, 800}); w.frame != want {
		t.Fatalf("setting off with cursor on B = %+v; want window display %+v", w.frame, want)
	}
	if calls != 0 {
		t.Fatalf("cursor queried %d times with the setting off; want 0", calls)
	}
}

func TestCursorScreenDetectionUsesInsetCursorDisplay(t *testing.T) {
	s, w := cursorTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, true, fixedCursor(1500, 400), 1)
	defer s.Close()
	s.edgeGaps = screenEdgeGaps{Top: 20, Left: 50}
	inset := Rect{1050, 20, 950, 780}
	want := placeOn(Rect{}, inset, mustAction("left-half"))
	performCursorAction(t, s, "left-half")
	if w.frame != want {
		t.Fatalf("left-half on inset B = %+v; want %+v", w.frame, want)
	}
	if w.frame.X < 1050 || w.frame.Y < 20 {
		t.Fatalf("left-half ignored B's edge gaps: %+v", w.frame)
	}
}

func TestCursorDisplayOneShot(t *testing.T) {
	window := Rect{100, 100, 300, 300}
	enabled := DefaultSettings()
	enabled.UseCursorScreenDetection = true
	for _, tc := range []struct {
		name     string
		settings SettingsSnapshot
		cursor   func() (float64, float64, bool)
		want     Rect
	}{
		{"enabled uses cursor display", enabled, fixedCursor(1500, 400), Rect{1000, 0, 500, 800}},
		{"enabled with no cursor falls back", enabled, func() (float64, float64, bool) { return 0, 0, false }, Rect{0, 0, 500, 800}},
		{"defaults keep window display", DefaultSettings(), fixedCursor(1500, 400), Rect{0, 0, 500, 800}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": fakeState("w", window)}, next: []string{"w"}, displayList: cursorTwoDisplays}
			if err := performOneShotActionWithCursor("left-half", tc.settings, b.open, b.displays, tc.cursor); err != nil {
				t.Fatal(err)
			}
			if got := b.states["w"].frame; got != tc.want {
				t.Fatalf("one-shot left-half = %+v; want %+v", got, tc.want)
			}
		})
	}
}

func TestCursorScreenDetectionSurvivesSettingsReload(t *testing.T) {
	at := [2]float64{1500, 400}
	cursor := func() (float64, float64, bool) { return at[0], at[1], true }
	s, w := cursorTestSession(cursorTwoDisplays, Rect{100, 100, 300, 300}, false, cursor, 2)
	defer s.Close()

	on := DefaultSettings()
	on.UseCursorScreenDetection = true
	s.UpdateSettings(on)
	if s.cursorLocation == nil {
		t.Fatal("UpdateSettings dropped the cursor query")
	}
	performCursorAction(t, s, "left-half")
	if want := (Rect{1000, 0, 500, 800}); w.frame != want {
		t.Fatalf("after enabling reload left-half = %+v; want %+v", w.frame, want)
	}

	// The window is now on B. Moving the cursor to A and disabling the setting
	// must leave the window on B, which shows the disabled setting ignores the cursor.
	at = [2]float64{100, 400}
	s.UpdateSettings(DefaultSettings())
	if s.cursorLocation == nil {
		t.Fatal("UpdateSettings dropped the cursor query on disable")
	}
	performCursorAction(t, s, "right-half")
	if want := (Rect{1500, 0, 500, 800}); w.frame != want {
		t.Fatalf("after disabling reload right-half = %+v; want window display B %+v", w.frame, want)
	}
}

func TestCursorScreenDetectionSettingDecoding(t *testing.T) {
	t.Run("omitted defaults to false", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
		if err != nil || got.UseCursorScreenDetection {
			t.Fatalf("omitted useCursorScreenDetection = %v, err %v; want false", got.UseCursorScreenDetection, err)
		}
		if DefaultSettings().UseCursorScreenDetection {
			t.Fatal("DefaultSettings useCursorScreenDetection = true; want false")
		}
	})
	t.Run("booleans accepted", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1,"useCursorScreenDetection":true}`))
		if err != nil || !got.UseCursorScreenDetection {
			t.Fatalf("true decoded as %v, err %v", got.UseCursorScreenDetection, err)
		}
		got, err = DecodeSettings(strings.NewReader(`{"version":1,"useCursorScreenDetection":false}`))
		if err != nil || got.UseCursorScreenDetection {
			t.Fatalf("false decoded as %v, err %v", got.UseCursorScreenDetection, err)
		}
	})
	t.Run("null and non-boolean rejected", func(t *testing.T) {
		for _, input := range []string{`{"version":1,"useCursorScreenDetection":null}`, `{"version":1,"useCursorScreenDetection":"yes"}`, `{"version":1,"useCursorScreenDetection":1}`} {
			_, err := DecodeSettings(strings.NewReader(input))
			if err == nil || !strings.Contains(err.Error(), "useCursorScreenDetection") {
				t.Fatalf("DecodeSettings(%s) error = %v; want error mentioning useCursorScreenDetection", input, err)
			}
		}
	})
	t.Run("legacy document rejected", func(t *testing.T) {
		if _, err := DecodeSettings(strings.NewReader(`{"useCursorScreenDetection":true}`)); err == nil {
			t.Fatal("legacy useCursorScreenDetection succeeded; want legacy rejection")
		}
	})
	t.Run("encode round trip", func(t *testing.T) {
		on := DefaultSettings()
		on.UseCursorScreenDetection = true
		data := mustEncode(t, on)
		if !strings.Contains(string(data), `"useCursorScreenDetection": true`) {
			t.Fatalf("encoded settings omit the enabled key: %s", data)
		}
		got, err := DecodeSettings(strings.NewReader(string(data)))
		if err != nil || !got.UseCursorScreenDetection {
			t.Fatalf("round trip = %v, err %v; want true", got.UseCursorScreenDetection, err)
		}
		if !newActionSession(got).useCursorScreenDetection {
			t.Fatal("newActionSession did not apply useCursorScreenDetection")
		}
	})
}
