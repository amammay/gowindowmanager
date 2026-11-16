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
		{"last action larger is not replayed", []matchStep{{action: "larger"}, {action: "next-display"}}},
		{"last action restore is not replayed", restoreAfter},
		{"last action move-left is not replayed", []matchStep{{action: "move-left"}, {action: "next-display"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			expectSameAsOff(t, SubsequentNone, matchDisplays, window, tc.steps)
		})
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
