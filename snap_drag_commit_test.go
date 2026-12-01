package main

import (
	"github.com/amammay/gowindowmanager/internal/coop"
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"github.com/amammay/gowindowmanager/internal/snapdrag"
	"testing"

	"github.com/stretchr/testify/require"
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
	{
		err := s.performSnap(w, snaparea.Area{Screen: 0, Action: "left-half"})
		require.NoError(t, err)
	}
	{
		got := st.applied[len(st.applied)-1]
		require.Equalf(t, Rect{0, 0, 500, 800}, got, "placed at %+v, want the left half of display 0", got)
	}
	require.False(t, s.forcedDisplaySet, "the display override must end with the placement")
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
	{
		err := s.performSnap(w, snaparea.Area{Screen: 0, Action: "left-half"})
		require.NoError(t, err)
	}
	if len(s.states) != 1 || s.states[0].restoreFrame != saved {
		require.FailNowf(t, "test failure", "restore frame = %+v, want the saved frame kept", s.states[0].restoreFrame)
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
	{
		err := s.performSnap(w, snaparea.Area{Screen: 0, Action: "right-half"})
		require.NoError(t, err)
	}
	{
		got := st.applied[len(st.applied)-1]
		require.Equalf(t, Rect{500, 0, 500, 800}, got, "placed at %+v, want the right half of display 0, not the cursor's display", got)
	}
}

func TestSnapPerformSnapRoutesTodoToReflow(t *testing.T) {
	st := &fakeWindowState{id: "w", frame: Rect{100, 100, 400, 300}}
	backend := singleScreenBackend(st)
	s := newFakeSession(backend, false)
	defer s.Close()
	w := &fakeWindow{state: st, snapshot: st.frame}
	err := s.performSnap(w, snaparea.Area{Screen: 0, Action: "left-todo"})
	require.ErrorIsf(t, err, errTodoApplicationUnset, "err = %v, want the todo reflow's unset error", err)
	if st.closed != 1 {
		require.FailNowf(t, "test failure", "the reflow owns and closes the window, closed = %d", st.closed)
	}
	require.Len(t, st.applied, 0, "a todo snap must not place the window")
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
			{
				err := c.Sync(snapSettings(func(settings *SettingsSnapshot) {
					settings.IgnoreDragSnapToo = tc.ignore
					settings.FullIgnoreBundleIDs = tc.prefixes
				}))
				require.NoError(t, err)
			}
			tap.events = []snapdrag.Event{dragDown(300, 250, 1)}
			c.Poll()
			st.frame = Rect{260, 220, 400, 300}
			tap.events = []snapdrag.Event{dragDragged(1, 1, 1.1)}
			c.Poll()
			tap.events = []snapdrag.Event{dragUp(1, 1, 1.5)}
			c.Poll()

			{
				got := len(st.applied)
				require.Equalf(t, tc.want, got, "applied %d frames, want %d", got, tc.want)
			}
			w := &fakeWindow{state: st, snapshot: st.frame}
			{
				err := s.performWindow(w, "left-half", nil, "", coop.SourceKeyboardShortcut)
				require.Error(t, err, "keyboard placement accepted the disabled application")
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
	{
		err := r.s.reflowTodo(false)
		require.Error(t, err, "ordinary Todo reflow accepted the disabled application")
	}
	w, err := r.s.open()
	require.NoError(t, err)
	{
		err := r.s.performSnap(w, snaparea.Area{Screen: 0, Action: "right-todo"})
		require.NoError(t, err)
	}
	if len(todo.state.applied) != 1 {
		require.FailNowf(t, "test failure", "placed %d Todo frames, want one", len(todo.state.applied))
	}
}

func TestSnapControllerReleaseCommitsOnceAndHandsOffWindow(t *testing.T) {
	c, s, st, tap := dragEnvironment(t, Rect{200, 200, 400, 300})
	defer s.Close()
	// Mouse down on the window, then the window moves and the cursor reaches the
	// top-left corner zone.
	tap.events = []snapdrag.Event{dragDown(300, 250, 1)}
	c.Poll()
	st.frame = Rect{260, 220, 400, 300}
	tap.events = []snapdrag.Event{dragDragged(1, 1, 1.1)}
	c.Poll()
	tap.events = []snapdrag.Event{dragUp(1, 1, 1.5)}
	c.Poll()

	{
		got := st.applied
		require.Falsef(t, len(got) != 1 || got[0] != (Rect{0, 0, 500, 400}), "applied = %+v, want the top-left quarter once", got)
	}
	// The window's first handle went to performWindow, which closes it. The
	// history keeps a second handle, which the session closes.
	if st.closed != 1 {
		require.FailNowf(t, "test failure", "closed after commit = %d, want 1", st.closed)
	}
	if len(s.states) != 1 {
		require.FailNowf(t, "test failure", "states = %d, want the committed window tracked", len(s.states))
	}
	require.False(t, len(c.live) != 0 || c.machine.windowElement != nil, "the commit must leave no window held by the controller")
	s.Close()
	if st.closed != 2 {
		require.FailNowf(t, "test failure", "closed after session close = %d, want exactly one close per handle (2)", st.closed)
	}
}

func TestSnapControllerGestureWithoutCommitClosesWindowOnce(t *testing.T) {
	c, s, st, tap := dragEnvironment(t, Rect{200, 200, 400, 300})
	defer s.Close()
	tap.events = []snapdrag.Event{dragDown(300, 250, 1), dragUp(300, 250, 1.2)}
	c.Poll()
	if st.closed != 1 {
		require.FailNowf(t, "test failure", "closed = %d, want the window closed once after a release with no zone", st.closed)
	}
	require.False(t, len(st.applied) != 0 || len(s.states) != 0, "a release with no zone and no move must not place or track the window")
	c.Poll()
	if st.closed != 1 {
		require.FailNowf(t, "test failure", "a later poll must not close the window again, closed = %d", st.closed)
	}
}

func TestSnapControllerStopReleasesHeldWindow(t *testing.T) {
	c, s, st, tap := dragEnvironment(t, Rect{200, 200, 400, 300})
	defer s.Close()
	tap.events = []snapdrag.Event{dragDown(300, 250, 1)}
	c.Poll()
	c.Stop()
	if st.closed != 1 {
		require.FailNowf(t, "test failure", "closed = %d after stop, want the held window closed once", st.closed)
	}
	if tap.stops != 1 || c.started {
		require.FailNowf(t, "test failure", "stops = %d started %v", tap.stops, c.started)
	}
	c.Stop()
	if st.closed != 1 {
		require.FailNowf(t, "test failure", "a second stop must not close again, closed = %d", st.closed)
	}
}

// releasedController runs a down and an up on window 101 with a pending size,
// so the released restore holds the handle after mouse-up.
func releasedController(t *testing.T) (*snapDragController, *actionSession, *fakeWindowState, *fakeSnapTap) {
	t.Helper()
	c, s, st, tap := dragEnvironment(t, Rect{200, 200, 400, 300})
	tap.events = []snapdrag.Event{dragDown(300, 250, 1)}
	c.Poll()
	c.machine.nativeSizeRestore = &snapDragNativeSizeRestore{windowID: 101, size: restoreTarget, lastAttemptOrigin: snaparea.Point{X: 0, Y: 0}}
	tap.events = []snapdrag.Event{dragUp(300, 250, 1.5)}
	c.Poll()
	if c.machine.releasedRestore == nil || len(c.live) != 1 || st.closed != 0 {
		require.FailNowf(t, "test failure", "after mouse-up: released=%v live=%d closed=%d; the handle must stay open", c.machine.releasedRestore != nil, len(c.live), st.closed)
	}
	return c, s, st, tap
}

func TestSnapControllerReleasedRestoreKeepsHandleUntilRunThenClosesOnce(t *testing.T) {
	c, s, st, tap := releasedController(t)
	defer s.Close()
	st.frame = Rect{X: 200, Y: 200, Width: 400, Height: 300}
	c.Poll()
	{
		got := st.frame
		require.Equalf(t, Rect{X: 200, Y: 200, Width: 800, Height: 600}, got, "frame = %+v, want the released size applied", got)
	}
	if len(tap.sets) != 1 {
		require.FailNowf(t, "test failure", "sets = %d, want one released write", len(tap.sets))
	}
	if st.closed != 1 || len(c.live) != 0 {
		require.FailNowf(t, "test failure", "closed = %d live = %d after the restore ran, want the handle closed once", st.closed, len(c.live))
	}
	c.Poll()
	c.Stop()
	s.Close()
	if st.closed != 1 {
		require.FailNowf(t, "test failure", "closed = %d after later polls, stop and session close, want 1", st.closed)
	}
}

func TestSnapControllerStopClosesReleasedHandleOnce(t *testing.T) {
	c, s, st, _ := releasedController(t)
	defer s.Close()
	c.Stop()
	if st.closed != 1 {
		require.FailNowf(t, "test failure", "closed = %d after stop, want the released handle closed once", st.closed)
	}
	require.Nil(t, c.machine.releasedRestore, "stop must clear the released restore")
	c.Stop()
	if st.closed != 1 {
		require.FailNowf(t, "test failure", "second stop closed again, closed = %d", st.closed)
	}
}

func TestSnapControllerCommitClearsSizeRestoreAndTransfersHandle(t *testing.T) {
	c, s, st, tap := dragEnvironment(t, Rect{200, 200, 400, 300})
	defer s.Close()
	{
		err := c.Sync(snapSettings(func(x *SettingsSnapshot) { x.UnsnapRestore = false }))
		require.NoError(t, err)
	}
	tap.events = []snapdrag.Event{dragDown(300, 250, 1)}
	c.Poll()
	c.machine.nativeSizeRestore = &snapDragNativeSizeRestore{windowID: 101, size: restoreTarget, lastAttemptOrigin: snaparea.Point{X: 0, Y: 0}}
	// The window moved without a drag event showing it, so the release commits
	// through the zone at the release point.
	st.frame = Rect{X: 260, Y: 220, Width: 400, Height: 300}
	tap.events = []snapdrag.Event{dragUp(1, 1, 1.5)}
	c.Poll()
	if len(st.applied) != 1 || st.applied[0] != (Rect{X: 0, Y: 0, Width: 500, Height: 400}) {
		require.FailNowf(t, "test failure", "applied = %+v, want the top-left quarter once", st.applied)
	}
	require.False(t, c.machine.nativeSizeRestore != nil || c.machine.releasedRestore != nil, "a commit must leave no size restore for after release")
	// The handle now belongs to the session's history, so the controller does
	// not close it, and the session closes it once when it closes.
	if len(s.states) != 1 || len(c.live) != 0 || st.closed != 0 {
		require.FailNowf(t, "test failure", "states = %d live = %d closed = %d after commit, want the handle held by history", len(s.states), len(c.live), st.closed)
	}
	c.Poll()
	if st.closed != 0 {
		require.FailNowf(t, "test failure", "a later poll closed the transferred handle, closed = %d", st.closed)
	}
	s.Close()
	if st.closed != 1 {
		require.FailNowf(t, "test failure", "closed = %d after session close, want the handle closed once", st.closed)
	}
}
