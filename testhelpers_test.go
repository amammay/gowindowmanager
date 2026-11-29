package main

import (
	"errors"
	"testing"
)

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
func wantFrame(t testing.TB, w *fakeWindowState, want Rect, context ...string) {
	t.Helper()
	if w.frame != want {
		t.Fatalf("%v frame = %+v; want %+v", context, w.frame, want)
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
