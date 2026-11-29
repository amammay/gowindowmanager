package main

import (
	"errors"
	"strings"
	"testing"
)

// matchDisplays are three fake displays of different sizes with non-zero
// origins, ordered left to right by the default yThenMinX ordering.
var matchDisplays = []Display{
	{Frame: Rect{-400, 0, 1000, 800}, Visible: Rect{-400, 0, 1000, 800}},
	{Frame: Rect{600, 0, 1600, 900}, Visible: Rect{600, 0, 1600, 900}},
	{Frame: Rect{2200, 0, 1280, 720}, Visible: Rect{2200, 0, 1280, 720}},
}

// matchStep is one listener press, optionally preceded by an external move of the window.
type matchStep struct {
	action   string
	external *Rect
}

// runMatchSteps drives a fake session through steps and returns the window
// frame after each step. A failed step records the frame it left behind.
func runMatchSteps(t *testing.T, attempt bool, mode SubsequentExecutionMode, ds []Display, window Rect, steps []matchStep) ([]Rect, []error) {
	t.Helper()
	w := fakeState("w", window)
	next := make([]string, len(steps))
	for i := range next {
		next[i] = "w"
	}
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": w}, next: next, displayList: ds}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = mode
	s.screensOrderedByX = screenOrderingYThenMinX
	s.attemptMatchOnNextPrevDisplay = attempt
	s.almostMaximizeWidth, s.almostMaximizeHeight = .8, .8
	defer s.Close()
	frames := make([]Rect, 0, len(steps))
	errs := make([]error, 0, len(steps))
	for _, step := range steps {
		if step.external != nil {
			w.frame = *step.external
		}
		errs = append(errs, s.Perform(step.action))
		frames = append(frames, w.frame)
	}
	return frames, errs
}

func performMatch(t *testing.T, attempt bool, mode SubsequentExecutionMode, ds []Display, window Rect, actions ...string) []Rect {
	t.Helper()
	steps := make([]matchStep, len(actions))
	for i, a := range actions {
		steps[i] = matchStep{action: a}
	}
	frames, errs := runMatchSteps(t, attempt, mode, ds, window, steps)
	for i, err := range errs {
		if err != nil {
			t.Fatalf("%s step %d: %v", actions[i], i+1, err)
		}
	}
	return frames
}

// expectMatchFrames checks each step's frame against want.
func expectMatchFrames(t *testing.T, got, want []Rect) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d frames; want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("step %d frame = %+v; want %+v", i+1, got[i], want[i])
		}
	}
}

// expectSameAsOff runs the steps with the setting off and on and requires identical frames and errors.
func expectSameAsOff(t *testing.T, mode SubsequentExecutionMode, ds []Display, window Rect, steps []matchStep) {
	t.Helper()
	offFrames, offErrs := runMatchSteps(t, false, mode, ds, window, steps)
	onFrames, onErrs := runMatchSteps(t, true, mode, ds, window, steps)
	for i := range steps {
		if (offErrs[i] == nil) != (onErrs[i] == nil) || (offErrs[i] != nil && offErrs[i].Error() != onErrs[i].Error()) {
			t.Fatalf("step %d (%s) error on=%v off=%v", i+1, steps[i].action, onErrs[i], offErrs[i])
		}
		if onFrames[i] != offFrames[i] {
			t.Fatalf("step %d (%s) frame on=%+v off=%+v", i+1, steps[i].action, onFrames[i], offFrames[i])
		}
	}
}

func TestDisplayMatchLeftHalfReplaysAcrossDisplays(t *testing.T) {
	window := Rect{10, 10, 100, 100}
	got := performMatch(t, true, SubsequentNone, matchDisplays, window, "left-half", "next-display", "next-display", "previous-display")
	expectMatchFrames(t, got, []Rect{
		{-400, 0, 500, 800},
		{600, 0, 800, 900},
		{2200, 0, 640, 720},
		{600, 0, 800, 900},
	})
}

func TestDisplayMatchMatchesOrdinaryTransferWhenOff(t *testing.T) {
	window := Rect{10, 10, 100, 100}
	off := performMatch(t, false, SubsequentNone, matchDisplays, window, "left-half", "next-display", "next-display")
	left := Rect{-400, 0, 500, 800}
	if want := mustPlacement(t, left, matchDisplays, "next-display"); off[1] != want {
		t.Fatalf("setting off next-display = %+v; want ordinary transfer %+v", off[1], want)
	}
	if want := mustPlacement(t, off[1], matchDisplays, "next-display"); off[2] != want {
		t.Fatalf("setting off second next-display = %+v; want ordinary transfer %+v", off[2], want)
	}
}

func TestDisplayMatchIndexedActionReplays(t *testing.T) {
	window := Rect{10, 10, 100, 100}
	got := performMatch(t, true, SubsequentNone, matchDisplays, window, "left-half", "display-three", "display-two")
	expectMatchFrames(t, got, []Rect{
		{-400, 0, 500, 800},
		{2200, 0, 640, 720},
		{600, 0, 800, 900},
	})
}

func TestDisplayMatchIndexedCurrentDisplayMatchesToday(t *testing.T) {
	window := Rect{10, 10, 100, 100}
	expectSameAsOff(t, SubsequentNone, matchDisplays, window, []matchStep{
		{action: "left-half"},
		{action: "display-one"},
		{action: "display-four"},
	})
}

func TestDisplayMatchReplayRecordsBaseSubPosition(t *testing.T) {
	window := Rect{10, 10, 100, 100}
	onB := Rect{600, 0, 1600, 900}
	got := performMatch(t, true, SubsequentResize, matchDisplays, window, "first-third", "next-display", "first-third")
	first := placeOn(Rect{}, matchDisplays[0].Visible, mustAction("first-third"))
	center := placeOn(Rect{}, onB, mustAction("center-third"))
	firstB := placeOn(Rect{}, onB, mustAction("first-third"))
	expectMatchFrames(t, got, []Rect{first, firstB, center})
}

func TestDisplayMatchReplayRecordsGridSubPosition(t *testing.T) {
	onB := Rect{600, 0, 1600, 900}
	window := Rect{10, 10, 100, 100}
	// A fresh session on display B: the first press places the base cell and the second is the first repeat.
	base := placeOn(Rect{}, onB, mustAction("top-left-sixth"))
	fresh, errs := runMatchSteps(t, false, SubsequentResize, matchDisplays, base, []matchStep{{action: "top-left-sixth"}, {action: "top-left-sixth"}})
	for i, err := range errs {
		if err != nil {
			t.Fatalf("fresh step %d: %v", i+1, err)
		}
	}
	// On display A the same action is placed, then replayed on B, then repeated: the repeat must match the fresh first repeat.
	got := performMatch(t, true, SubsequentResize, matchDisplays, window, "top-left-sixth", "next-display", "top-left-sixth")
	expectMatchFrames(t, got, []Rect{
		placeOn(Rect{}, matchDisplays[0].Visible, mustAction("top-left-sixth")),
		base,
		fresh[1],
	})
	if fresh[1] == base {
		t.Fatal("fresh repeat did not advance from the base cell; test would not prove sub-position recording")
	}
}

func TestDisplayMatchMaximizeReplaysOntoVisibleFrame(t *testing.T) {
	window := Rect{10, 10, 100, 100}
	got := performMatch(t, true, SubsequentNone, matchDisplays, window, "maximize", "next-display", "display-three")
	expectMatchFrames(t, got, []Rect{
		{-400, 0, 1000, 800},
		{600, 0, 1600, 900},
		{2200, 0, 1280, 720},
	})
}

func TestDisplayMatchAlmostMaximizeReplaysOntoVisibleFrame(t *testing.T) {
	window := Rect{10, 10, 100, 100}
	got := performMatch(t, true, SubsequentNone, matchDisplays, window, "almost-maximize", "next-display")
	expectMatchFrames(t, got, []Rect{
		almostMaximizeRect(matchDisplays[0].Visible, .8, .8),
		almostMaximizeRect(matchDisplays[1].Visible, .8, .8),
	})
}

func TestDisplayMatchFallsBackToOrdinaryTransfer(t *testing.T) {
	window := Rect{10, 10, 100, 100}
	moved := Rect{50, 60, 120, 130}
	restoreAfter := []matchStep{{action: "left-half"}, {action: "restore"}, {action: "next-display"}}
	cases := []struct {
		name  string
		steps []matchStep
	}{
		{"untracked window", []matchStep{{action: "next-display"}}},
		{"moved externally after last action", []matchStep{{action: "left-half"}, {action: "next-display", external: &moved}}},
		{"last action restore is not replayed", restoreAfter},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectSameAsOff(t, SubsequentNone, matchDisplays, window, tc.steps)
		})
	}
}

func TestDisplayMatchResizeReplaysOnTheDestination(t *testing.T) {
	window := Rect{10, 10, 100, 100}
	got := performMatch(t, true, SubsequentNone, matchDisplays, window, "larger", "next-display")
	// `larger` runs again from the window's current size on the destination, as
	// upstream replays the calculation rather than the resulting frame, and the
	// curtain keeps the grown window inside the visible frame.
	expectMatchFrames(t, got, []Rect{
		{-5, 0, 130, 130},
		{600, 0, 160, 160},
	})
}

func TestDisplayMatchMoveReplaysOnTheDestination(t *testing.T) {
	window := Rect{10, 10, 100, 100}
	got := performMatch(t, true, SubsequentNone, matchDisplays, window, "move-left", "next-display", "move-up", "display-three")
	expectMatchFrames(t, got, []Rect{
		// move-left centers vertically on the source display.
		{-400, 350, 100, 100},
		// The replay centers on the destination's height.
		{600, 400, 100, 100},
		// move-up centers horizontally on this display.
		{1350, 0, 100, 100},
		// The indexed move replays it on the third display.
		{2200 + (1280-100)/2, 0, 100, 100},
	})
}

// directionalResizeSession is a session with resizeOnDirectionalMove, which the
// performMatch helpers do not set.
func directionalResizeSession(t *testing.T, window Rect) (*actionSession, *fakeWindowState) {
	t.Helper()
	w := fakeState("w", window)
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": w}, next: []string{"w", "w"}, displayList: matchDisplays}
	s := newFakeSession(b, false)
	s.attemptMatchOnNextPrevDisplay = true
	s.screensOrderedByX = screenOrderingYThenMinX
	s.resizeOnDirectionalMove = true
	t.Cleanup(s.Close)
	return s, w
}

func TestDisplayMatchResizingMoveReplaysOnTheDestination(t *testing.T) {
	s, w := directionalResizeSession(t, Rect{10, 10, 100, 100})
	if err := s.Perform("move-left"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{-400, 350, 500, 100}); w.frame != want {
		t.Fatalf("move-left with resize = %+v; want %+v", w.frame, want)
	}
	if err := s.Perform("next-display"); err != nil {
		t.Fatal(err)
	}
	// The replay resizes to the first half of the destination as a fresh press would.
	if want := (Rect{600, 400, 800, 100}); w.frame != want {
		t.Fatalf("replayed move-left with resize = %+v; want %+v", w.frame, want)
	}
}

func TestDisplayMatchSpecifiedReplaysWithConfiguredSize(t *testing.T) {
	w := fakeState("w", Rect{10, 10, 100, 100})
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": w}, next: []string{"w", "w"}, displayList: matchDisplays}
	s := newFakeSession(b, false)
	s.attemptMatchOnNextPrevDisplay = true
	s.screensOrderedByX = screenOrderingYThenMinX
	s.specifiedWidth, s.specifiedHeight = 900, 700
	defer s.Close()
	if err := s.Perform("specified"); err != nil {
		t.Fatal(err)
	}
	if err := s.Perform("next-display"); err != nil {
		t.Fatal(err)
	}
	if want := specifiedRect(matchDisplays[1].Visible, 900, 700); w.frame != want {
		t.Fatalf("replayed specified = %+v; want the configured size centered on the destination %+v", w.frame, want)
	}
}

func TestDisplayMatchFailedReplayLeavesHistoryUnchanged(t *testing.T) {
	window := Rect{10, 10, 100, 100}
	w := fakeState("w", window)
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": w}, next: []string{"w", "w", "w"}, displayList: matchDisplays}
	s := newFakeSession(b, false)
	s.attemptMatchOnNextPrevDisplay = true
	s.screensOrderedByX = screenOrderingYThenMinX
	defer s.Close()
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	before := w.frame
	w.applyErr = errors.New("simulated apply failure")
	if err := s.Perform("next-display"); err == nil {
		t.Fatal("next-display succeeded; want apply error")
	}
	if w.frame != before {
		t.Fatalf("failed replay moved window to %+v", w.frame)
	}
	if err := s.Perform("next-display"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{600, 0, 800, 900}); w.frame != want {
		t.Fatalf("after failed replay next-display = %+v; want left half of the next display %+v", w.frame, want)
	}
}

func TestDisplayMatchSingleDisplayMatchesToday(t *testing.T) {
	single := matchDisplays[:1]
	window := Rect{10, 10, 100, 100}
	expectSameAsOff(t, SubsequentNone, single, window, []matchStep{{action: "left-half"}, {action: "next-display"}})
	frames, errs := runMatchSteps(t, true, SubsequentNone, single, window, []matchStep{{action: "left-half"}, {action: "next-display"}})
	if errs[1] == nil || !strings.Contains(errs[1].Error(), "at least two displays") {
		t.Fatalf("next-display error = %v; want the single-display transfer error", errs[1])
	}
	if frames[1] != (Rect{-400, 0, 500, 800}) {
		t.Fatalf("single-display frame changed to %+v", frames[1])
	}
}

func TestDisplayMatchSettingDecoding(t *testing.T) {
	t.Run("versioned true and false", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1,"attemptMatchOnNextPrevDisplay":true}`))
		if err != nil {
			t.Fatal(err)
		}
		if !got.AttemptMatchOnNextPrevDisplay {
			t.Fatal("attemptMatchOnNextPrevDisplay = false; want true")
		}
		got, err = DecodeSettings(strings.NewReader(`{"version":1,"attemptMatchOnNextPrevDisplay":false}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.AttemptMatchOnNextPrevDisplay {
			t.Fatal("attemptMatchOnNextPrevDisplay = true; want false")
		}
	})
	t.Run("omitted uses default false", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.AttemptMatchOnNextPrevDisplay || DefaultSettings().AttemptMatchOnNextPrevDisplay {
			t.Fatal("attemptMatchOnNextPrevDisplay defaulted to true; want false")
		}
	})
	t.Run("null and non-boolean values are rejected", func(t *testing.T) {
		for _, input := range []string{`{"version":1,"attemptMatchOnNextPrevDisplay":null}`, `{"version":1,"attemptMatchOnNextPrevDisplay":"yes"}`, `{"version":1,"attemptMatchOnNextPrevDisplay":1}`} {
			_, err := DecodeSettings(strings.NewReader(input))
			if err == nil || !strings.Contains(err.Error(), "attemptMatchOnNextPrevDisplay") {
				t.Fatalf("DecodeSettings(%s) error = %v; want error mentioning attemptMatchOnNextPrevDisplay", input, err)
			}
		}
	})
	t.Run("legacy document containing the key is rejected", func(t *testing.T) {
		if _, err := DecodeSettings(strings.NewReader(`{"attemptMatchOnNextPrevDisplay":true}`)); err == nil {
			t.Fatal("legacy attemptMatchOnNextPrevDisplay succeeded; want legacy rejection")
		}
	})
	t.Run("encode round-trip preserves true", func(t *testing.T) {
		settings := DefaultSettings()
		settings.AttemptMatchOnNextPrevDisplay = true
		data, err := EncodeSettings(settings)
		if err != nil {
			t.Fatal(err)
		}
		got, err := DecodeSettings(strings.NewReader(string(data)))
		if err != nil {
			t.Fatal(err)
		}
		if !got.AttemptMatchOnNextPrevDisplay {
			t.Fatalf("round-trip lost attemptMatchOnNextPrevDisplay: %s", data)
		}
	})
	t.Run("session reload applies the setting", func(t *testing.T) {
		settings := DefaultSettings()
		session := newActionSession(settings)
		if session.attemptMatchOnNextPrevDisplay {
			t.Fatal("default session attemptMatchOnNextPrevDisplay = true; want false")
		}
		settings.AttemptMatchOnNextPrevDisplay = true
		session.UpdateSettings(settings)
		if !session.attemptMatchOnNextPrevDisplay {
			t.Fatal("UpdateSettings did not apply attemptMatchOnNextPrevDisplay")
		}
		if !newActionSession(settings).attemptMatchOnNextPrevDisplay {
			t.Fatal("newActionSession did not apply attemptMatchOnNextPrevDisplay")
		}
	})
}

// moveConfig selects the display-move settings for a fake session.
type moveConfig struct {
	centerAcross, attemptMatch, noAutoMaximize bool
}

// moveSession builds a fake listener session with one window on ds.
func moveSession(cfg moveConfig, ds []Display, window Rect, presses int) (*actionSession, *fakeWindowState) {
	w := fakeState("w", window)
	next := make([]string, presses)
	for i := range next {
		next[i] = "w"
	}
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": w}, next: next, displayList: ds}
	s := newFakeSession(b, false)
	s.screensOrderedByX = screenOrderingYThenMinX
	s.centerAcrossDisplays = cfg.centerAcross
	s.attemptMatchOnNextPrevDisplay = cfg.attemptMatch
	s.disableAutoMaximize = cfg.noAutoMaximize
	s.almostMaximizeWidth, s.almostMaximizeHeight = .8, .8
	return s, w
}

// movePress runs actions on a fresh session and returns the frame after each, failing on any error.
func movePress(t *testing.T, cfg moveConfig, ds []Display, window Rect, actions ...string) []Rect {
	t.Helper()
	s, w := moveSession(cfg, ds, window, len(actions))
	defer s.Close()
	frames := make([]Rect, 0, len(actions))
	for i, a := range actions {
		if err := s.Perform(a); err != nil {
			t.Fatalf("%s step %d: %v", a, i+1, err)
		}
		frames = append(frames, w.frame)
	}
	return frames
}

func TestCenterOnFitsExceedsAndRounds(t *testing.T) {
	dest := Rect{0, 0, 300, 200}
	cases := []struct {
		name   string
		window Rect
		dest   Rect
		want   Rect
	}{
		{"fits", Rect{0, 0, 100, 100}, dest, Rect{100, 50, 100, 100}},
		{"exceeds one axis", Rect{0, 0, 400, 100}, dest, Rect{0, 50, 300, 100}},
		{"exceeds both is destination", Rect{0, 0, 500, 500}, Rect{10, 20, 300, 200}, Rect{10, 20, 300, 200}},
		{"odd vertical difference rounds toward the bottom edge as upstream", Rect{0, 0, 101, 101}, dest, Rect{100, 49, 101, 101}},
		{"odd difference rounds up on x, down on y", Rect{0, 0, 100, 100}, Rect{0, 0, 301, 301}, Rect{101, 100, 100, 100}},
		{"non-zero origins", Rect{5, 5, 100, 100}, Rect{1000, -200, 300, 200}, Rect{1100, -150, 100, 100}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := centerOn(tc.window, tc.dest); got != tc.want {
				t.Fatalf("centerOn(%+v, %+v) = %+v; want %+v", tc.window, tc.dest, got, tc.want)
			}
		})
	}
}

func TestRelativeOnMapsProportionallyAcrossSizes(t *testing.T) {
	source, dest := matchDisplays[0].Visible, matchDisplays[2].Visible
	got := relativeOn(Rect{-150, 100, 250, 200}, source, dest)
	if want := (Rect{2520, 90, 320, 180}); got != want {
		t.Fatalf("relativeOn = %+v; want %+v", got, want)
	}
}

func TestRelativeOnClampsEachEdge(t *testing.T) {
	source, dest := matchDisplays[0].Visible, matchDisplays[1].Visible
	cases := []struct {
		name   string
		window Rect
		want   Rect
	}{
		{"right edge shifts left", Rect{350, 100, 500, 200}, Rect{1400, 112.5, 800, 225}},
		{"left edge sets dest origin", Rect{-650, 100, 250, 200}, Rect{600, 112.5, 400, 225}},
		{"bottom edge shifts up", Rect{-150, 600, 250, 300}, Rect{1000, 562.5, 400, 337.5}},
		{"top edge sets dest origin", Rect{-150, -100, 250, 200}, Rect{1000, 0, 400, 225}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := relativeOn(tc.window, source, dest); got != tc.want {
				t.Fatalf("relativeOn(%+v) = %+v; want %+v", tc.window, got, tc.want)
			}
		})
	}
}

func TestRelativeOnZeroSourceReturnsWindow(t *testing.T) {
	window := Rect{10, 10, 100, 100}
	for _, source := range []Rect{{0, 0, 0, 800}, {0, 0, 1000, 0}} {
		if got := relativeOn(window, source, matchDisplays[1].Visible); got != window {
			t.Fatalf("relativeOn with source %+v = %+v; want window unchanged", source, got)
		}
	}
}

func TestDisplayMoveRectDecisions(t *testing.T) {
	source, dest := matchDisplays[0].Visible, matchDisplays[1].Visible
	maximized := source
	ordinary := Rect{10, 10, 100, 100}
	cases := []struct {
		name                                    string
		window                                  Rect
		centerAcross, attempt, autoMax, lastMax bool
		wantTarget                              Rect
		wantMaximized, wantChanged              bool
	}{
		{"defaults leave ordinary transfer", ordinary, false, false, true, false, Rect{}, false, false},
		{"defaults maximize a maximized transfer", maximized, false, false, true, false, dest, true, true},
		{"no auto-maximize centers maximized", maximized, false, false, false, false, Rect{900, 50, 1000, 800}, false, true},
		{"no auto-maximize leaves ordinary", ordinary, false, false, false, false, Rect{}, false, false},
		{"center across centers", ordinary, true, false, true, false, Rect{1350, 400, 100, 100}, false, true},
		{"center across maximize chain", ordinary, true, false, true, true, dest, true, true},
		{"center across chain without auto-maximize", ordinary, true, false, false, true, Rect{1350, 400, 100, 100}, false, true},
		{"center across relative when attempt", Rect{-150, 100, 250, 200}, true, true, true, false, Rect{1000, 112.5, 400, 225}, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			target, maxed, changed := displayMoveRect(tc.window, source, dest, tc.centerAcross, tc.attempt, tc.autoMax, tc.lastMax)
			if changed != tc.wantChanged || maxed != tc.wantMaximized {
				t.Fatalf("changed=%v maximized=%v; want changed=%v maximized=%v", changed, maxed, tc.wantChanged, tc.wantMaximized)
			}
			if changed && target != tc.wantTarget {
				t.Fatalf("target = %+v; want %+v", target, tc.wantTarget)
			}
		})
	}
}

func TestDisplayMoveDefaultsUnchanged(t *testing.T) {
	ordinary := Rect{10, 10, 100, 100}
	edgeDocked := Rect{-400, 100, 500, 400}
	for _, window := range []Rect{ordinary, edgeDocked} {
		got := movePress(t, moveConfig{}, matchDisplays, window, "next-display")
		if want := mustPlacement(t, window, matchDisplays, "next-display"); got[0] != want {
			t.Fatalf("defaults next-display from %+v = %+v; want %+v", window, got[0], want)
		}
	}
	maxed := movePress(t, moveConfig{}, matchDisplays, ordinary, "maximize")
	got := movePress(t, moveConfig{}, matchDisplays, ordinary, "maximize", "next-display")
	if want := mustPlacement(t, maxed[0], matchDisplays, "next-display"); got[1] != want {
		t.Fatalf("defaults maximized next-display = %+v; want %+v", got[1], want)
	}
	s, _ := moveSession(moveConfig{}, matchDisplays, ordinary, 1)
	defer s.Close()
	if err := s.Perform("next-display"); err != nil {
		t.Fatal(err)
	}
	if last := s.states[0].lastAction; last != "next-display" {
		t.Fatalf("defaults recorded last action %q; want next-display", last)
	}
}

func TestDisplayMoveNoAutoMaximizeCentersMaximizedWindow(t *testing.T) {
	cfg := moveConfig{noAutoMaximize: true}
	ordinary := Rect{10, 10, 100, 100}
	got := movePress(t, cfg, matchDisplays, ordinary, "maximize", "next-display", "maximize", "next-display")
	expectMatchFrames(t, got, []Rect{
		{-400, 0, 1000, 800},
		{900, 50, 1000, 800},
		{600, 0, 1600, 900},
		{2200, 0, 1280, 720},
	})
	// An ordinary window keeps the edge-preserving transfer.
	want := mustPlacement(t, ordinary, matchDisplays, "next-display")
	if got := movePress(t, cfg, matchDisplays, ordinary, "next-display"); got[0] != want {
		t.Fatalf("no auto-maximize ordinary next-display = %+v; want %+v", got[0], want)
	}
}

func TestDisplayMoveCenterAcrossCentersOrdinaryWindow(t *testing.T) {
	cfg := moveConfig{centerAcross: true}
	ordinary := Rect{10, 10, 100, 100}
	expectMatchFrames(t, movePress(t, cfg, matchDisplays, ordinary, "next-display"), []Rect{{1350, 400, 100, 100}})
	expectMatchFrames(t, movePress(t, cfg, matchDisplays, ordinary, "display-two"), []Rect{{1350, 400, 100, 100}})
	expectMatchFrames(t, movePress(t, cfg, matchDisplays, ordinary, "display-three"), []Rect{{2790, 310, 100, 100}})
}

func TestDisplayMoveCenterAcrossMaximizeChains(t *testing.T) {
	cfg := moveConfig{centerAcross: true}
	s, w := moveSession(cfg, matchDisplays, Rect{10, 10, 100, 100}, 3)
	defer s.Close()
	for _, a := range []string{"maximize", "next-display"} {
		if err := s.Perform(a); err != nil {
			t.Fatal(err)
		}
	}
	if w.frame != (Rect{600, 0, 1600, 900}) {
		t.Fatalf("after maximize and next-display frame = %+v; want destination visible frame", w.frame)
	}
	if last := s.states[0].lastAction; last != "maximize" {
		t.Fatalf("recorded last action = %q; want maximize", last)
	}
	if err := s.Perform("next-display"); err != nil {
		t.Fatal(err)
	}
	if w.frame != (Rect{2200, 0, 1280, 720}) {
		t.Fatalf("second next-display frame = %+v; want third display visible frame", w.frame)
	}
	if last := s.states[0].lastAction; last != "maximize" {
		t.Fatalf("recorded last action after second move = %q; want maximize", last)
	}
	expectMatchFrames(t, movePress(t, cfg, matchDisplays, Rect{10, 10, 100, 100}, "maximize", "display-three"), []Rect{
		{-400, 0, 1000, 800},
		{2200, 0, 1280, 720},
	})
}

func TestDisplayMoveCenterAcrossWithoutAutoMaximizeCenters(t *testing.T) {
	cfg := moveConfig{centerAcross: true, noAutoMaximize: true}
	got := movePress(t, cfg, matchDisplays, Rect{10, 10, 100, 100}, "maximize", "next-display", "next-display")
	expectMatchFrames(t, got, []Rect{
		{-400, 0, 1000, 800},
		{900, 50, 1000, 800},
		{2340, 0, 1000, 720},
	})
}

func TestDisplayMoveCenterAcrossUntrackedMaximizedLookingWindowCenters(t *testing.T) {
	cfg := moveConfig{centerAcross: true}
	got := movePress(t, cfg, matchDisplays, Rect{-400, 0, 1000, 800}, "next-display")
	expectMatchFrames(t, got, []Rect{{900, 50, 1000, 800}})
}

func TestDisplayMoveCenterAcrossIndexedChainsMaximize(t *testing.T) {
	cfg := moveConfig{centerAcross: true}
	got := movePress(t, cfg, matchDisplays, Rect{10, 10, 100, 100}, "maximize", "display-two", "display-three")
	expectMatchFrames(t, got, []Rect{
		{-400, 0, 1000, 800},
		{600, 0, 1600, 900},
		{2200, 0, 1280, 720},
	})
}

func TestDisplayMoveCenterAcrossReplayStillWins(t *testing.T) {
	cfg := moveConfig{centerAcross: true, attemptMatch: true}
	window := Rect{10, 10, 100, 100}
	expectMatchFrames(t, movePress(t, cfg, matchDisplays, window, "left-half", "next-display"), []Rect{
		{-400, 0, 500, 800},
		{600, 0, 800, 900},
	})
	expectMatchFrames(t, movePress(t, cfg, matchDisplays, window, "maximize", "next-display", "display-three"), []Rect{
		{-400, 0, 1000, 800},
		{600, 0, 1600, 900},
		{2200, 0, 1280, 720},
	})
}

func TestDisplayMoveCenterAcrossAttemptFallsBackToRelative(t *testing.T) {
	cfg := moveConfig{centerAcross: true, attemptMatch: true}
	moved := Rect{-150, 100, 250, 200}
	expectMatchFrames(t, movePress(t, cfg, matchDisplays, moved, "next-display"), []Rect{{1000, 112.5, 400, 225}})
	got := performMatchWithConfig(t, cfg, matchDisplays, Rect{10, 10, 100, 100}, []matchStep{
		{action: "left-half"},
		{action: "next-display", external: &moved},
	})
	expectMatchFrames(t, got, []Rect{{-400, 0, 500, 800}, {1000, 112.5, 400, 225}})
}

func performMatchWithConfig(t *testing.T, cfg moveConfig, ds []Display, window Rect, steps []matchStep) []Rect {
	t.Helper()
	s, w := moveSession(cfg, ds, window, len(steps))
	defer s.Close()
	frames := make([]Rect, 0, len(steps))
	for i, step := range steps {
		if step.external != nil {
			w.frame = *step.external
		}
		if err := s.Perform(step.action); err != nil {
			t.Fatalf("%s step %d: %v", step.action, i+1, err)
		}
		frames = append(frames, w.frame)
	}
	return frames
}

func TestDisplayMoveCenterAcrossFailedApplyLeavesHistory(t *testing.T) {
	cfg := moveConfig{centerAcross: true}
	s, w := moveSession(cfg, matchDisplays, Rect{10, 10, 100, 100}, 4)
	defer s.Close()
	if err := s.Perform("maximize"); err != nil {
		t.Fatal(err)
	}
	before := w.frame
	w.applyErr = errors.New("simulated apply failure")
	if err := s.Perform("next-display"); err == nil {
		t.Fatal("next-display succeeded; want apply error")
	}
	if w.frame != before {
		t.Fatalf("failed centered move changed window to %+v", w.frame)
	}
	if last := s.states[0].lastAction; last != "maximize" {
		t.Fatalf("failed move recorded last action %q; want maximize", last)
	}
	w.applyErr = nil
	if err := s.Perform("next-display"); err != nil {
		t.Fatal(err)
	}
	if w.frame != (Rect{600, 0, 1600, 900}) {
		t.Fatalf("retried next-display frame = %+v; want destination visible frame", w.frame)
	}
}

func TestDisplayMoveCenterAcrossSingleAndSameDisplayMatchToday(t *testing.T) {
	cfg := moveConfig{centerAcross: true}
	window := Rect{10, 10, 100, 100}
	single := matchDisplays[:1]
	s, w := moveSession(cfg, single, window, 2)
	defer s.Close()
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	err := s.Perform("next-display")
	if err == nil || !strings.Contains(err.Error(), "at least two displays") {
		t.Fatalf("single-display next-display error = %v; want transfer error", err)
	}
	if w.frame != (Rect{-400, 0, 500, 800}) {
		t.Fatalf("single-display frame changed to %+v", w.frame)
	}

	today, todayErrs := runMatchSteps(t, false, SubsequentNone, matchDisplays, window, []matchStep{{action: "left-half"}, {action: "display-one"}})
	s2, w2 := moveSession(cfg, matchDisplays, window, 2)
	defer s2.Close()
	if err := s2.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if err := s2.Perform("display-one"); err != nil || todayErrs[1] != nil {
		t.Fatalf("same-display display-one errors: got %v, today %v", err, todayErrs[1])
	}
	if w2.frame != today[1] {
		t.Fatalf("same-display display-one = %+v; want today's %+v", w2.frame, today[1])
	}
}

func TestDisplayMoveCenterAcrossOneShot(t *testing.T) {
	window := Rect{10, 10, 100, 100}
	centered := DefaultSettings()
	centered.CenterAcrossDisplays = true
	for _, tc := range []struct {
		name     string
		settings SettingsSnapshot
		window   Rect
		want     Rect
	}{
		{"center across centers on destination", centered, window, Rect{1350, 400, 100, 100}},
		{"defaults keep ordinary transfer", DefaultSettings(), window, mustPlacement(t, window, matchDisplays, "next-display")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": fakeState("w", tc.window)}, next: []string{"w"}, displayList: matchDisplays}
			if err := performOneShotAction("next-display", tc.settings, b.open, b.displays); err != nil {
				t.Fatal(err)
			}
			if got := b.states["w"].frame; got != tc.want {
				t.Fatalf("one-shot next-display = %+v; want %+v", got, tc.want)
			}
		})
	}
	noAuto := DefaultSettings()
	noAuto.AutoMaximize = false
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": fakeState("w", Rect{-400, 0, 1000, 800})}, next: []string{"w"}, displayList: matchDisplays}
	if err := performOneShotAction("next-display", noAuto, b.open, b.displays); err != nil {
		t.Fatal(err)
	}
	if got := b.states["w"].frame; got != (Rect{900, 50, 1000, 800}) {
		t.Fatalf("one-shot maximized next-display with autoMaximize off = %+v; want centered", got)
	}
}

func TestDisplayMoveSettingDecoding(t *testing.T) {
	t.Run("centerAcrossDisplays omitted defaults to false", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.CenterAcrossDisplays || DefaultSettings().CenterAcrossDisplays {
			t.Fatal("centerAcrossDisplays defaulted to true; want false")
		}
	})
	t.Run("autoMaximize omitted defaults to true", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
		if err != nil {
			t.Fatal(err)
		}
		if !got.AutoMaximize || !DefaultSettings().AutoMaximize {
			t.Fatal("autoMaximize defaulted to false; want true")
		}
	})
	t.Run("explicit values accepted", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1,"centerAcrossDisplays":true,"autoMaximize":false}`))
		if err != nil {
			t.Fatal(err)
		}
		if !got.CenterAcrossDisplays || got.AutoMaximize {
			t.Fatalf("decoded centerAcrossDisplays=%v autoMaximize=%v; want true and false", got.CenterAcrossDisplays, got.AutoMaximize)
		}
		got, err = DecodeSettings(strings.NewReader(`{"version":1,"centerAcrossDisplays":false,"autoMaximize":true}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.CenterAcrossDisplays || !got.AutoMaximize {
			t.Fatalf("decoded centerAcrossDisplays=%v autoMaximize=%v; want false and true", got.CenterAcrossDisplays, got.AutoMaximize)
		}
	})
	t.Run("null and non-boolean values are rejected", func(t *testing.T) {
		for _, key := range []string{"centerAcrossDisplays", "autoMaximize"} {
			for _, value := range []string{`null`, `"yes"`, `1`} {
				input := `{"version":1,"` + key + `":` + value + `}`
				_, err := DecodeSettings(strings.NewReader(input))
				if err == nil || !strings.Contains(err.Error(), key) {
					t.Fatalf("DecodeSettings(%s) error = %v; want error mentioning %s", input, err, key)
				}
			}
		}
	})
	t.Run("legacy documents containing the keys are rejected", func(t *testing.T) {
		for _, key := range []string{"centerAcrossDisplays", "autoMaximize"} {
			if _, err := DecodeSettings(strings.NewReader(`{"` + key + `":true}`)); err == nil {
				t.Fatalf("legacy %s succeeded; want legacy rejection", key)
			}
		}
	})
	t.Run("encode round-trip preserves non-default values", func(t *testing.T) {
		settings := DefaultSettings()
		settings.CenterAcrossDisplays = true
		settings.AutoMaximize = false
		data, err := EncodeSettings(settings)
		if err != nil {
			t.Fatal(err)
		}
		got, err := DecodeSettings(strings.NewReader(string(data)))
		if err != nil {
			t.Fatal(err)
		}
		if !got.CenterAcrossDisplays || got.AutoMaximize {
			t.Fatalf("round-trip centerAcrossDisplays=%v autoMaximize=%v; want true and false: %s", got.CenterAcrossDisplays, got.AutoMaximize, data)
		}
	})
	t.Run("session reload applies both settings", func(t *testing.T) {
		settings := DefaultSettings()
		session := newActionSession(settings)
		if session.centerAcrossDisplays || session.disableAutoMaximize {
			t.Fatal("default session has centerAcrossDisplays or disabled autoMaximize")
		}
		settings.CenterAcrossDisplays = true
		settings.AutoMaximize = false
		session.UpdateSettings(settings)
		if !session.centerAcrossDisplays || !session.disableAutoMaximize {
			t.Fatal("UpdateSettings did not apply both settings")
		}
		if zero := (&actionSession{}); zero.centerAcrossDisplays || zero.disableAutoMaximize {
			t.Fatal("zero-value session should keep centering off and auto-maximize on")
		}
	})
}

// displayMoveRect is displayMoveRectWithTolerance at the default edge tolerance.
func displayMoveRect(window, source, dest Rect, centerAcross, attemptMatch, autoMaximize, lastWasMaximize bool) (target Rect, maximized bool, changed bool) {
	return displayMoveRectWithTolerance(window, source, dest, centerAcross, attemptMatch, autoMaximize, lastWasMaximize, displayMoveTolerance)
}
