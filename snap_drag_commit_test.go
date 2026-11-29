package main

import (
	"errors"
	"testing"
)

func TestSnapPerformSnapUsesAreaScreen(t *testing.T) {
	st := &fakeWindowState{id: "w", frame: Rect{1100, 100, 400, 300}}
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": st}, next: []string{"w"}, displayList: []Display{
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
	}}
	s := newFakeSession(backend, false)
	defer s.Close()
	// The window is on display 1, but the zone is on display 0.
	w, _ := backend.open()
	if err := s.performSnap(w, snapArea{Screen: 0, Action: "left-half"}); err != nil {
		t.Fatal(err)
	}
	if got := st.applied[len(st.applied)-1]; got != (Rect{0, 0, 500, 800}) {
		t.Fatalf("placed at %+v, want the left half of display 0", got)
	}
	if s.forcedDisplaySet {
		t.Fatal("the display override must end with the placement")
	}
}

func TestSnapPerformSnapKeepsTrackedRestoreFrame(t *testing.T) {
	st := &fakeWindowState{id: "w", frame: Rect{100, 100, 400, 300}}
	backend := singleScreenBackend(st)
	s := newFakeSession(backend, false)
	defer s.Close()
	w := &fakeWindow{state: st, snapshot: st.frame}
	saved := Rect{7, 8, 9, 10}
	s.states = append(s.states, &historyState{window: &fakeWindow{state: st, snapshot: st.frame}, restoreFrame: saved})
	// The window's frame at release differs from the saved frame, which is the
	// displacement that would otherwise replace the restore frame.
	st.frame = Rect{300, 300, 400, 300}
	if err := s.performSnap(w, snapArea{Screen: 0, Action: "left-half"}); err != nil {
		t.Fatal(err)
	}
	if len(s.states) != 1 || s.states[0].restoreFrame != saved {
		t.Fatalf("restore frame = %+v, want the saved frame kept", s.states[0].restoreFrame)
	}
}

func TestSnapPerformSnapOverridesCursorDetection(t *testing.T) {
	st := &fakeWindowState{id: "w", frame: Rect{100, 100, 400, 300}}
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": st}, next: []string{"w"}, displayList: []Display{
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
	}}
	s := newFakeSession(backend, false)
	defer s.Close()
	s.useCursorScreenDetection = true
	s.cursorLocation = func() (float64, float64, bool) { return 1500, 100, true }
	w, _ := backend.open()
	if err := s.performSnap(w, snapArea{Screen: 0, Action: "right-half"}); err != nil {
		t.Fatal(err)
	}
	if got := st.applied[len(st.applied)-1]; got != (Rect{500, 0, 500, 800}) {
		t.Fatalf("placed at %+v, want the right half of display 0, not the cursor's display", got)
	}
}

func TestSnapPerformSnapRoutesTodoToReflow(t *testing.T) {
	st := &fakeWindowState{id: "w", frame: Rect{100, 100, 400, 300}}
	backend := singleScreenBackend(st)
	s := newFakeSession(backend, false)
	defer s.Close()
	w := &fakeWindow{state: st, snapshot: st.frame}
	err := s.performSnap(w, snapArea{Screen: 0, Action: "left-todo"})
	if !errors.Is(err, errTodoApplicationUnset) {
		t.Fatalf("err = %v, want the todo reflow's unset error", err)
	}
	if st.closed != 1 {
		t.Fatalf("the reflow owns and closes the window, closed = %d", st.closed)
	}
	if len(st.applied) != 0 {
		t.Fatal("a todo snap must not place the window")
	}
}

func TestSnapControllerCommitsOnlyWhenDragPolicyAllows(t *testing.T) {
	const bundle = "com.example.game"
	for _, tc := range []struct {
		name     string
		ignore   bool
		prefixes []string
		want     int
	}{
		{name: "snapping paused", ignore: true},
		{name: "fully ignored", prefixes: []string{"com.example"}},
		{name: "snapping allowed", want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, s, st, tap := dragEnvironment(t, Rect{200, 200, 400, 300})
			defer s.Close()
			defer c.Stop()
			st.bundleID, st.bundleAvailable = bundle, true
			s.disabledApps = []string{bundle}
			c.frontmost = func() (string, bool) { return bundle, true }
			if err := c.Sync(snapSettings(func(settings *SettingsSnapshot) {
				settings.IgnoreDragSnapToo = tc.ignore
				settings.FullIgnoreBundleIds = tc.prefixes
			})); err != nil {
				t.Fatal(err)
			}
			tap.events = []snapDragEvent{dragDown(300, 250, 1)}
			c.Poll()
			st.frame = Rect{260, 220, 400, 300}
			tap.events = []snapDragEvent{dragDragged(1, 1, 1.1)}
			c.Poll()
			tap.events = []snapDragEvent{dragUp(1, 1, 1.5)}
			c.Poll()

			if got := len(st.applied); got != tc.want {
				t.Fatalf("applied %d frames, want %d", got, tc.want)
			}
			w := &fakeWindow{state: st, snapshot: st.frame}
			if err := s.performWindow(w, "left-half", nil, "", coopSourceKeyboardShortcut); err == nil {
				t.Fatal("keyboard placement accepted the disabled application")
			}
		})
	}
}

func TestSnapTodoUsesDragApplicationPolicy(t *testing.T) {
	settings := todoTestSettings()
	settings.DisabledApps = []string{"com.focus"}
	todo := newTodoTestWindow("todo", Rect{600, 100, 300, 500})
	r := newTodoTestRig(settings, todoOneDisplay, 0, todo)
	defer r.s.Close()
	if err := r.s.reflowTodo(false); err == nil {
		t.Fatal("ordinary Todo reflow accepted the disabled application")
	}
	w, err := r.s.open()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.s.performSnap(w, snapArea{Screen: 0, Action: "right-todo"}); err != nil {
		t.Fatal(err)
	}
	if len(todo.state.applied) != 1 {
		t.Fatalf("placed %d Todo frames, want one", len(todo.state.applied))
	}
}

func TestSnapControllerReleaseCommitsOnceAndHandsOffWindow(t *testing.T) {
	c, s, st, tap := dragEnvironment(t, Rect{200, 200, 400, 300})
	defer s.Close()
	// Mouse down on the window, then the window moves and the cursor reaches the
	// top-left corner zone.
	tap.events = []snapDragEvent{dragDown(300, 250, 1)}
	c.Poll()
	st.frame = Rect{260, 220, 400, 300}
	tap.events = []snapDragEvent{dragDragged(1, 1, 1.1)}
	c.Poll()
	tap.events = []snapDragEvent{dragUp(1, 1, 1.5)}
	c.Poll()

	if got := st.applied; len(got) != 1 || got[0] != (Rect{0, 0, 500, 400}) {
		t.Fatalf("applied = %+v, want the top-left quarter once", got)
	}
	// The window's first handle went to performWindow, which closes it. The
	// history keeps a second handle, which the session closes.
	if st.closed != 1 {
		t.Fatalf("closed after commit = %d, want 1", st.closed)
	}
	if len(s.states) != 1 {
		t.Fatalf("states = %d, want the committed window tracked", len(s.states))
	}
	if len(c.live) != 0 || c.machine.windowElement != nil {
		t.Fatal("the commit must leave no window held by the controller")
	}
	s.Close()
	if st.closed != 2 {
		t.Fatalf("closed after session close = %d, want exactly one close per handle (2)", st.closed)
	}
}

func TestSnapControllerGestureWithoutCommitClosesWindowOnce(t *testing.T) {
	c, s, st, tap := dragEnvironment(t, Rect{200, 200, 400, 300})
	defer s.Close()
	tap.events = []snapDragEvent{dragDown(300, 250, 1), dragUp(300, 250, 1.2)}
	c.Poll()
	if st.closed != 1 {
		t.Fatalf("closed = %d, want the window closed once after a release with no zone", st.closed)
	}
	if len(st.applied) != 0 || len(s.states) != 0 {
		t.Fatal("a release with no zone and no move must not place or track the window")
	}
	c.Poll()
	if st.closed != 1 {
		t.Fatalf("a later poll must not close the window again, closed = %d", st.closed)
	}
}

func TestSnapControllerStopReleasesHeldWindow(t *testing.T) {
	c, s, st, tap := dragEnvironment(t, Rect{200, 200, 400, 300})
	defer s.Close()
	tap.events = []snapDragEvent{dragDown(300, 250, 1)}
	c.Poll()
	c.Stop()
	if st.closed != 1 {
		t.Fatalf("closed = %d after stop, want the held window closed once", st.closed)
	}
	if tap.stops != 1 || c.started {
		t.Fatalf("stops = %d started %v", tap.stops, c.started)
	}
	c.Stop()
	if st.closed != 1 {
		t.Fatalf("a second stop must not close again, closed = %d", st.closed)
	}
}

// releasedController runs a down and an up on window 101 with a pending size,
// so the released restore holds the handle after mouse-up.
func releasedController(t *testing.T) (*snapDragController, *actionSession, *fakeWindowState, *fakeSnapTap) {
	t.Helper()
	c, s, st, tap := dragEnvironment(t, Rect{200, 200, 400, 300})
	tap.events = []snapDragEvent{dragDown(300, 250, 1)}
	c.Poll()
	c.machine.nativeSizeRestore = &snapDragNativeSizeRestore{windowID: 101, size: restoreTarget, lastAttemptOrigin: snapPoint{X: 0, Y: 0}}
	tap.events = []snapDragEvent{dragUp(300, 250, 1.5)}
	c.Poll()
	if c.machine.releasedRestore == nil || len(c.live) != 1 || st.closed != 0 {
		t.Fatalf("after mouse-up: released=%v live=%d closed=%d; the handle must stay open",
			c.machine.releasedRestore != nil, len(c.live), st.closed)
	}
	return c, s, st, tap
}

func TestSnapControllerReleasedRestoreKeepsHandleUntilRunThenClosesOnce(t *testing.T) {
	c, s, st, tap := releasedController(t)
	defer s.Close()
	st.frame = Rect{X: 200, Y: 200, Width: 400, Height: 300}
	c.Poll()
	if got := st.frame; got != (Rect{X: 200, Y: 200, Width: 800, Height: 600}) {
		t.Fatalf("frame = %+v, want the released size applied", got)
	}
	if len(tap.sets) != 1 {
		t.Fatalf("sets = %d, want one released write", len(tap.sets))
	}
	if st.closed != 1 || len(c.live) != 0 {
		t.Fatalf("closed = %d live = %d after the restore ran, want the handle closed once", st.closed, len(c.live))
	}
	c.Poll()
	c.Stop()
	s.Close()
	if st.closed != 1 {
		t.Fatalf("closed = %d after later polls, stop and session close, want 1", st.closed)
	}
}

func TestSnapControllerStopClosesReleasedHandleOnce(t *testing.T) {
	c, s, st, _ := releasedController(t)
	defer s.Close()
	c.Stop()
	if st.closed != 1 {
		t.Fatalf("closed = %d after stop, want the released handle closed once", st.closed)
	}
	if c.machine.releasedRestore != nil {
		t.Fatal("stop must clear the released restore")
	}
	c.Stop()
	if st.closed != 1 {
		t.Fatalf("second stop closed again, closed = %d", st.closed)
	}
}

func TestSnapControllerCommitClearsSizeRestoreAndTransfersHandle(t *testing.T) {
	c, s, st, tap := dragEnvironment(t, Rect{200, 200, 400, 300})
	defer s.Close()
	if err := c.Sync(snapSettings(func(x *SettingsSnapshot) { x.UnsnapRestore = false })); err != nil {
		t.Fatal(err)
	}
	tap.events = []snapDragEvent{dragDown(300, 250, 1)}
	c.Poll()
	c.machine.nativeSizeRestore = &snapDragNativeSizeRestore{windowID: 101, size: restoreTarget, lastAttemptOrigin: snapPoint{X: 0, Y: 0}}
	// The window moved without a drag event showing it, so the release commits
	// through the zone at the release point.
	st.frame = Rect{X: 260, Y: 220, Width: 400, Height: 300}
	tap.events = []snapDragEvent{dragUp(1, 1, 1.5)}
	c.Poll()
	if len(st.applied) != 1 || st.applied[0] != (Rect{X: 0, Y: 0, Width: 500, Height: 400}) {
		t.Fatalf("applied = %+v, want the top-left quarter once", st.applied)
	}
	if c.machine.nativeSizeRestore != nil || c.machine.releasedRestore != nil {
		t.Fatal("a commit must leave no size restore for after release")
	}
	// The handle now belongs to the session's history, so the controller does
	// not close it, and the session closes it once when it closes.
	if len(s.states) != 1 || len(c.live) != 0 || st.closed != 0 {
		t.Fatalf("states = %d live = %d closed = %d after commit, want the handle held by history", len(s.states), len(c.live), st.closed)
	}
	c.Poll()
	if st.closed != 0 {
		t.Fatalf("a later poll closed the transferred handle, closed = %d", st.closed)
	}
	s.Close()
	if st.closed != 1 {
		t.Fatalf("closed = %d after session close, want the handle closed once", st.closed)
	}
}
