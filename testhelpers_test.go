package main

import (
	"errors"
	"testing"
)

// framedWindow is a fake window whose current frame can be read.
type framedWindow interface{ at() Rect }

type performer interface{ Perform(action string) error }

type shortcutPerformer interface{ PerformShortcut(Shortcut) error }

// noErr stops the test when a call that must succeed failed.
func noErr(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// mustPerform runs the actions in order, stopping at the first failure.
func mustPerform(t testing.TB, s performer, actions ...string) {
	t.Helper()
	for _, action := range actions {
		if err := s.Perform(action); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
	}
}

// mustShortcut presses the shortcuts in order, stopping at the first failure.
func mustShortcut(t testing.TB, s shortcutPerformer, shortcuts ...Shortcut) {
	t.Helper()
	for _, shortcut := range shortcuts {
		if err := s.PerformShortcut(shortcut); err != nil {
			t.Fatalf("%+v: %v", shortcut, err)
		}
	}
}

// mustFail makes the window reject its next write and expects the action to
// report it.
func mustFail(t testing.TB, s performer, w *fakeWindowState, action string) {
	t.Helper()
	w.applyErr = errors.New("fake apply failure")
	if err := s.Perform(action); err == nil {
		t.Fatalf("%s succeeded; want a failed apply", action)
	}
}

// wantFrame stops the test unless the fake window sits exactly at want.
func wantFrame(t testing.TB, w framedWindow, want Rect, context ...string) {
	t.Helper()
	if got := w.at(); got != want {
		t.Fatalf("%v frame = %+v; want %+v", context, got, want)
	}
}

// wantErrIs stops the test unless err wraps want.
func wantErrIs(t testing.TB, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("err = %v; want %v", err, want)
	}
}

// windowBackend focuses one window for the given number of presses. A nil
// display list selects the fake backend's 100x100 default.
func windowBackend(w *fakeWindowState, presses int, displays []Display) *fakeHistoryBackend {
	next := make([]string, presses)
	for i := range next {
		next[i] = w.id
	}
	return &fakeHistoryBackend{states: map[string]*fakeWindowState{w.id: w}, next: next, displayList: displays}
}

// nonNoneModes lists every repeat mode that reacts to a repeated action.
var nonNoneModes = []SubsequentExecutionMode{SubsequentResize, SubsequentSwitchSides, SubsequentCycleMonitor, SubsequentResizeAndCycleQuadrants, SubsequentAcrossMonitor, SubsequentAcrossAndResize}

// screen is a display whose visible area is its whole frame.
func screen(frame Rect) Display { return Display{Frame: frame, Visible: frame} }

func screens(frames ...Rect) []Display {
	out := make([]Display, len(frames))
	for i, frame := range frames {
		out[i] = screen(frame)
	}
	return out
}

// modeSession drives one window "a" in the given repeat mode for exactly the
// given number of presses, closing the session when the test ends.
func modeSession(t *testing.T, mode SubsequentExecutionMode, start Rect, presses int, displays []Display) (*actionSession, *fakeWindowState) {
	t.Helper()
	w := fakeState("a", start)
	s := newFakeSession(windowBackend(w, presses, displays), false)
	s.subsequentExecutionMode = mode
	t.Cleanup(s.Close)
	return s, w
}

// placements returns the static placement of each named action from frame.
func placements(t *testing.T, frame Rect, displays []Display, names ...string) []Rect {
	t.Helper()
	out := make([]Rect, len(names))
	for i, name := range names {
		out[i] = mustPlacement(t, frame, displays, name)
	}
	return out
}

// runSequence presses each action and checks the frame it leaves behind.
func runSequence(t *testing.T, s *actionSession, w *fakeWindowState, actions []string, want []Rect) {
	t.Helper()
	for i, action := range actions {
		if err := s.Perform(action); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		if w.frame != want[i] {
			t.Fatalf("%s step %d got %+v want %+v", action, i, w.frame, want[i])
		}
	}
}

// runLayouts is runSequence with each wanted frame named by the static layout
// it should equal, computed from the window's starting frame.
func runLayouts(t *testing.T, s *actionSession, w *fakeWindowState, displays []Display, actions, layouts []string) {
	t.Helper()
	runSequence(t, s, w, actions, placements(t, w.frame, displays, layouts...))
}
