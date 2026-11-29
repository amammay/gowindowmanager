package main

import (
	"testing"

	"github.com/stretchr/testify/require"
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
	require.Falsef(t, !ok || !size || rect != (Rect{5, 6, 7, 8}), "LastAction = %+v size %v ok %v; want the larger frame, size category", rect, size, ok)
	{
		_, _, ok := h.LastAction(8)
		require.False(t, ok, "an untracked id must have no last action")
	}

	h.ForgetLastAction(7)
	{
		_, _, ok := h.LastAction(7)
		require.False(t, ok, "ForgetLastAction must clear the last action")
	}
	require.Equal(t, Rect{}, s.states[0].lastFrame, "ForgetLastAction must clear the last frame")
	{
		r, ok := h.RestoreRect(7)
		require.Falsef(t, !ok || r != (Rect{9, 9, 9, 9}), "RestoreRect after forget = %+v %v; the saved frame must survive", r, ok)
	}

	h.ClearRestoreRect(7)
	{
		_, ok := h.RestoreRect(7)
		require.False(t, ok, "ClearRestoreRect must leave no saved frame")
	}
	h.SetRestoreRect(7, Rect{1, 1, 2, 2})
	{
		r, ok := h.RestoreRect(7)
		require.Falsef(t, !ok || r != (Rect{1, 1, 2, 2}), "SetRestoreRect on a tracked window = %+v %v", r, ok)
	}
	if len(s.states) != 1 {
		require.FailNowf(t, "test failure", "a tracked window must not gain a state, have %d", len(s.states))
	}
}

func TestSnapHistorySizeCategoryList(t *testing.T) {
	size := []string{"almost-maximize", "maximize-height", "larger", "smaller", "larger-width", "smaller-width", "larger-height", "smaller-height"}
	for _, name := range size {
		require.Truef(t, snapSizeAction(name), "%s must be a size action", name)
	}
	for _, name := range []string{"left-half", "maximize", "first-third", "center", "move-left", "tile-rows", "restore", "left-todo"} {
		require.Falsef(t, snapSizeAction(name), "%s must not be a size action", name)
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
		require.FailNowf(t, "test failure", "an untracked dragged window needs one state, have %d", len(s.states))
	}
	state := s.states[0]
	require.Falsef(t, state.restoreFrame != (Rect{10, 20, 30, 40}) || state.lastAction != "", "state = %+v, want the restore frame and no last action", state)
	require.True(t, (state.window) != (dragged.w), "the session must hold its own handle, not the controller's")
	if tap.retains != 1 {
		require.FailNowf(t, "test failure", "retains = %d, want 1", tap.retains)
	}
	{
		_, _, ok := h.LastAction(42)
		require.False(t, ok, "the new state has no last action")
	}

	// Another window that is not the dragged one gets nothing.
	h.SetRestoreRect(43, Rect{1, 1, 1, 1})
	require.Len(t, s.states, 1, "a window that is not being dragged must not gain a state")
	s.Close()
	if st.closed != 1 {
		require.FailNowf(t, "test failure", "closed = %d; the session's handle closes once, the controller's is not closed here", st.closed)
	}
}
