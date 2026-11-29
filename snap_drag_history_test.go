package main

import (
	"testing"
)

func TestSnapHistoryLastActionAndSizeCategory(t *testing.T) {
	st := &fakeWindowState{id: "a", frame: Rect{1, 2, 3, 4}}
	backend := singleScreenBackend(st)
	tap := &fakeSnapTap{ids: map[string]uint32{"a": 7}}
	c, s := newSnapTestController(t, tap, backend, nil)
	defer s.Close()
	w := &fakeWindow{state: st, snapshot: st.frame}
	s.states = append(s.states, &historyState{window: w, restoreFrame: Rect{9, 9, 9, 9}, lastAction: "larger", lastFrame: Rect{5, 6, 7, 8}})
	h := snapDragHistoryEnv{c: c}

	rect, size, ok := h.LastAction(7)
	if !ok || !size || rect != (Rect{5, 6, 7, 8}) {
		t.Fatalf("LastAction = %+v size %v ok %v; want the larger frame, size category", rect, size, ok)
	}
	if _, _, ok := h.LastAction(8); ok {
		t.Fatal("an untracked id must have no last action")
	}

	h.ForgetLastAction(7)
	if _, _, ok := h.LastAction(7); ok {
		t.Fatal("ForgetLastAction must clear the last action")
	}
	if s.states[0].lastFrame != (Rect{}) {
		t.Fatal("ForgetLastAction must clear the last frame")
	}
	if r, ok := h.RestoreRect(7); !ok || r != (Rect{9, 9, 9, 9}) {
		t.Fatalf("RestoreRect after forget = %+v %v; the saved frame must survive", r, ok)
	}

	h.ClearRestoreRect(7)
	if _, ok := h.RestoreRect(7); ok {
		t.Fatal("ClearRestoreRect must leave no saved frame")
	}
	h.SetRestoreRect(7, Rect{1, 1, 2, 2})
	if r, ok := h.RestoreRect(7); !ok || r != (Rect{1, 1, 2, 2}) {
		t.Fatalf("SetRestoreRect on a tracked window = %+v %v", r, ok)
	}
	if len(s.states) != 1 {
		t.Fatalf("a tracked window must not gain a state, have %d", len(s.states))
	}
}

func TestSnapHistorySizeCategoryList(t *testing.T) {
	size := []string{"almost-maximize", "maximize-height", "larger", "smaller", "larger-width", "smaller-width", "larger-height", "smaller-height"}
	for _, name := range size {
		if !snapSizeAction(name) {
			t.Fatalf("%s must be a size action", name)
		}
	}
	for _, name := range []string{"left-half", "maximize", "first-third", "center", "move-left", "tile-rows", "restore", "left-todo"} {
		if snapSizeAction(name) {
			t.Fatalf("%s must not be a size action", name)
		}
	}
}

func TestSnapHistoryAddsUntrackedWindowWithItsOwnHandle(t *testing.T) {
	st := &fakeWindowState{id: "w", frame: Rect{100, 100, 400, 300}}
	backend := singleScreenBackend(st)
	tap := &fakeSnapTap{ids: map[string]uint32{"w": 42}}
	c, s := newSnapTestController(t, tap, backend, nil)
	dragged := &snapDragWindowAdapter{native: tap, w: &fakeWindow{state: st, snapshot: st.frame}, owned: true}
	c.machine.windowElement = dragged
	h := snapDragHistoryEnv{c: c}

	h.SetRestoreRect(42, Rect{10, 20, 30, 40})
	if len(s.states) != 1 {
		t.Fatalf("an untracked dragged window needs one state, have %d", len(s.states))
	}
	state := s.states[0]
	if state.restoreFrame != (Rect{10, 20, 30, 40}) || state.lastAction != "" {
		t.Fatalf("state = %+v, want the restore frame and no last action", state)
	}
	if state.window == dragged.w {
		t.Fatal("the session must hold its own handle, not the controller's")
	}
	if tap.retains != 1 {
		t.Fatalf("retains = %d, want 1", tap.retains)
	}
	if _, _, ok := h.LastAction(42); ok {
		t.Fatal("the new state has no last action")
	}

	// Another window that is not the dragged one gets nothing.
	h.SetRestoreRect(43, Rect{1, 1, 1, 1})
	if len(s.states) != 1 {
		t.Fatal("a window that is not being dragged must not gain a state")
	}
	s.Close()
	if st.closed != 1 {
		t.Fatalf("closed = %d; the session's handle closes once, the controller's is not closed here", st.closed)
	}
}
