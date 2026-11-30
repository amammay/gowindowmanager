package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTileActiveAppUsesFocusedDisplayAndPreservesAXOrder(t *testing.T) {
	bounds := Rect{X: -100, Y: -40, Width: 101, Height: 41}
	firstState := fakeState("ax-first", Rect{X: -80, Y: -30, Width: 10, Height: 10})
	secondState := fakeState("ax-second", Rect{X: -60, Y: -20, Width: 10, Height: 10})
	otherDisplayState := fakeState("other-display", Rect{X: 100, Y: -20, Width: 10, Height: 10})
	first := &fakeWindow{state: firstState, snapshot: firstState.frame}
	second := &fakeWindow{state: secondState, snapshot: secondState.frame}
	other := &fakeWindow{state: otherDisplayState, snapshot: otherDisplayState.frame}
	focusState := fakeState("focus", Rect{X: -90, Y: -30, Width: 20, Height: 20})
	focusState.bundleID, focusState.bundleAvailable = "com.example.editor", true
	focus := &fakeWindow{state: focusState, snapshot: focusState.frame, applicationWindows: []historyWindow{first, other, second}}
	displays := []Display{
		{Frame: Rect{X: -100, Y: -50, Width: 100, Height: 50}, Visible: bounds},
		{Frame: Rect{X: 0, Y: -50, Width: 100, Height: 50}, Visible: Rect{X: 0, Y: -40, Width: 100, Height: 40}},
	}
	settings := DefaultSettings()
	err := performTileActiveApp(settings.DisabledApps, screenEdgeGaps{}, func() (historyWindow, error) { return focus, nil }, func() ([]Display, int, error) { return displays, 0, nil }, nil)
	require.NoError(t, err)
	if firstState.applied[0] != (Rect{X: -100, Y: -40, Width: 50.5, Height: 41}) {
		assert.Failf(t, "test failure", "first AX window target = %+v", firstState.applied)
	}
	if secondState.applied[0] != (Rect{X: -49.5, Y: -40, Width: 50.5, Height: 41}) {
		assert.Failf(t, "test failure", "second AX window target = %+v", secondState.applied)
	}
	if otherDisplayState.applyCalls != 0 || otherDisplayState.closed != 1 {
		assert.Failf(t, "test failure", "other-display window apply=%d close=%d", otherDisplayState.applyCalls, otherDisplayState.closed)
	}
	if firstState.closed != 1 || secondState.closed != 1 || focusState.closed != 1 {
		assert.Failf(t, "test failure", "handle cleanup focus=%d first=%d second=%d", focusState.closed, firstState.closed, secondState.closed)
	}
}

func TestTileActiveAppExclusionStopsBeforeDisplayAndEnumeration(t *testing.T) {
	state := fakeState("focus", Rect{X: 10, Y: 10, Width: 20, Height: 20})
	state.bundleID, state.bundleAvailable = "com.example.blocked", true
	focus := &fakeWindow{state: state, snapshot: state.frame}
	settings := DefaultSettings()
	settings.DisabledApps = []string{"com.example.blocked"}
	displayCalls := 0
	err := performTileActiveApp(settings.DisabledApps, screenEdgeGaps{}, func() (historyWindow, error) { return focus, nil }, func() ([]Display, int, error) {
		displayCalls++
		return singleDisplay, 0, nil
	}, nil)
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "com.example.blocked"), "expected exclusion error, got %v", err)
	if displayCalls != 0 || focus.enumerationCalls != 0 || state.closed != 1 {
		require.FailNowf(t, "test failure", "excluded tile side effects displays=%d enumerate=%d closed=%d", displayCalls, focus.enumerationCalls, state.closed)
	}
}

func TestTileActiveAppContinuesAfterDisappearingWindowAndClosesAllHandles(t *testing.T) {
	states := []*fakeWindowState{
		fakeState("first", Rect{10, 10, 10, 10}),
		fakeState("disappeared", Rect{20, 10, 10, 10}),
		fakeState("third", Rect{30, 10, 10, 10}),
	}
	states[1].applyErr = errors.New("window disappeared")
	windows := make([]historyWindow, len(states))
	for i, state := range states {
		windows[i] = &fakeWindow{state: state, snapshot: state.frame}
	}
	displays := []Display{{Frame: Rect{Width: 90, Height: 60}, Visible: Rect{Width: 90, Height: 60}}}
	err := tileApplicationWindows(windows, displays, 0, 0, displays[0].Visible, nil)
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "window 2") || !strings.Contains(err.Error(), "disappeared"), "expected partial placement error, got %v", err)
	for i, state := range states {
		if state.closed != 1 {
			assert.Failf(t, "test failure", "window %d closed %d times", i, state.closed)
		}
	}
	if states[0].applyCalls != 1 || states[1].applyCalls != 1 || states[2].applyCalls != 1 {
		assert.Failf(t, "test failure", "batch stopped early: applies=%d/%d/%d", states[0].applyCalls, states[1].applyCalls, states[2].applyCalls)
	}
	if states[2].applied[0] != (Rect{X: 0, Y: 30, Width: 45, Height: 30}) {
		assert.Failf(t, "test failure", "third target after partial failure = %+v", states[2].applied)
	}
}

func TestTileMixedResultsUpdateOnlySuccessfulTrackedHistory(t *testing.T) {
	a := fakeState("a", Rect{10, 10, 20, 20})
	b := fakeState("b", Rect{40, 10, 20, 20})
	b.applyErr = errors.New("write failed")
	wa := &fakeWindow{state: a, snapshot: a.frame}
	wb := &fakeWindow{state: b, snapshot: b.frame}
	s := newActionSession(DefaultSettings())
	s.states = []*historyState{
		{window: &fakeWindow{state: a}, restoreFrame: Rect{1, 2, 3, 4}, lastAction: "maximize", lastFrame: a.frame, preMaxValid: true},
		{window: &fakeWindow{state: b}, restoreFrame: Rect{5, 6, 7, 8}, lastAction: "left-half", lastFrame: b.frame},
	}
	beforeFailure := *s.states[1]
	ds := []Display{{Frame: Rect{Width: 100, Height: 100}, Visible: Rect{Width: 100, Height: 100}}}
	err := tileApplicationWindows([]historyWindow{wa, wb}, ds, 0, 0, ds[0].Visible, s.recordBatchPlacement)
	require.Error(t, err, "expected partial failure")
	if s.states[0].lastAction != "" || s.states[0].preMaxValid || s.states[0].lastFrame != a.frame || s.states[0].restoreFrame != (Rect{1, 2, 3, 4}) {
		require.FailNowf(t, "test failure", "successful history = %+v", s.states[0])
	}
	if *s.states[1] != beforeFailure {
		require.FailNowf(t, "test failure", "failed write changed history: %+v", s.states[1])
	}
}

func TestTileActiveAppActionLeavesListenerHistoryAvailable(t *testing.T) {
	state := fakeState("focused", Rect{10, 10, 20, 20})
	backend := windowBackend(state, 2, singleDisplay)
	session := newFakeSession(backend, false)
	called := 0
	session.activeAppArrangement = func(_ string, _ []string, _ float64, _ screenEdgeGaps) error {
		called++
		state.frame = Rect{X: 40, Y: 50, Width: 30, Height: 40}
		return nil
	}
	mustPerform(t, session, "left-half")
	if len(session.states) != 1 {
		require.FailNowf(t, "test failure", "initial history states=%d", len(session.states))
	}
	mustPerform(t, session, "tile-active-app")
	if called != 1 || len(session.states) != 1 {
		require.FailNowf(t, "test failure", "tile call=%d history states=%d", called, len(session.states))
	}
	mustPerform(t, session, "restore")
	wantFrame(t, state, Rect{10, 10, 20, 20}, "restore after tile")
}

func TestTileActiveAppShortcutDispatchesBatch(t *testing.T) {
	s := newActionSession(DefaultSettings())
	calls := 0
	s.activeAppArrangement = func(_ string, _ []string, _ float64, _ screenEdgeGaps) error { calls++; return nil }
	{
		err := s.PerformShortcut(Shortcut{Key: "A", Modifiers: []string{"Command"}, Action: "tile-active-app"})
		require.Falsef(t, err != nil || calls != 1, "shortcut: calls=%d err=%v", calls, err)
	}
	{
		_, err := Placement(Rect{Width: 10, Height: 10}, singleDisplay, 0, "tile-active-app")
		require.Error(t, err, "single-window placement accepted a multi-window action")
	}
}

func TestTileActiveAppCleansPartialEnumerationOnError(t *testing.T) {
	childState := fakeState("child", Rect{10, 10, 10, 10})
	child := &fakeWindow{state: childState, snapshot: childState.frame}
	focusState := fakeState("focus", Rect{10, 10, 20, 20})
	focusState.bundleID, focusState.bundleAvailable = "com.example.editor", true
	focus := &fakeWindow{state: focusState, snapshot: focusState.frame, applicationWindows: []historyWindow{child}, enumerationErr: errors.New("application stopped responding")}
	displayCalls := 0
	err := performTileActiveApp(DefaultSettings().DisabledApps, screenEdgeGaps{}, func() (historyWindow, error) { return focus, nil }, func() ([]Display, int, error) {
		displayCalls++
		return singleDisplay, 0, nil
	}, nil)
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "stopped responding"), "expected enumeration error, got %v", err)
	if focusState.closed != 1 || childState.closed != 1 || displayCalls != 1 {
		require.FailNowf(t, "test failure", "partial enumeration cleanup focus=%d child=%d displays=%d", focusState.closed, childState.closed, displayCalls)
	}
}

func TestCascadeActiveAppPreservesAXOrderPolicyAndTracksOnlySuccessfulWrites(t *testing.T) {
	bounds := Rect{X: -300, Y: -100, Width: 300, Height: 200}
	states := []*fakeWindowState{
		fakeState("first", Rect{X: -100, Y: 50, Width: 120, Height: 100}),
		fakeState("second", Rect{X: -250, Y: -80, Width: 30, Height: 30}),
		fakeState("third", Rect{X: -200, Y: -80, Width: 30, Height: 30}),
	}
	states[2].applyErr = errors.New("window disappeared")
	windows := make([]historyWindow, len(states))
	for i, state := range states {
		windows[i] = &fakeWindow{state: state, snapshot: state.frame}
	}
	tracked := []*historyState{
		{window: &fakeWindow{state: states[0]}, restoreFrame: Rect{1, 2, 3, 4}, lastAction: "maximize", lastFrame: states[0].frame, preMaxValid: true},
		{window: &fakeWindow{state: states[1]}, restoreFrame: Rect{5, 6, 7, 8}, lastAction: "left-half", lastFrame: states[1].frame},
		{window: &fakeWindow{state: states[2]}, restoreFrame: Rect{9, 10, 11, 12}, lastAction: "right-half", lastFrame: states[2].frame},
	}
	session := newActionSession(DefaultSettings())
	session.states = tracked
	err := arrangeApplicationWindows(applicationArrangement{action: "cascade-active-app", windows: windows, displays: []Display{{Frame: bounds, Visible: bounds}}, bounds: bounds, cascadeDelta: 30, applied: session.recordBatchPlacement})
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "window 2") || !strings.Contains(err.Error(), "disappeared"), "expected second cascade write failure, got %v", err)
	// The first AX window is placed last. The middle entry fails, while the
	// final planned entry still runs; all targets use first AX window's size.
	if states[1].applied[0] != (Rect{X: -120, Y: -60, Width: 120, Height: 100}) || len(states[2].applied) != 1 || states[0].applied[0] != (Rect{X: -180, Y: 0, Width: 120, Height: 100}) {
		require.FailNowf(t, "test failure", "cascade targets first=%+v second=%+v third=%+v", states[0].applied, states[1].applied, states[2].applied)
	}
	for i, state := range states {
		if state.closed != 1 {
			assert.Failf(t, "test failure", "window %d closed %d times", i, state.closed)
		}
	}
	if tracked[1].restoreFrame != (Rect{5, 6, 7, 8}) || tracked[1].lastAction != "" || tracked[1].lastFrame != states[1].frame {
		assert.Failf(t, "test failure", "successful cascade history did not preserve restore or reset repeat: %+v", tracked[1])
	}
	if tracked[0].restoreFrame != (Rect{1, 2, 3, 4}) || tracked[0].lastAction != "" || tracked[2].lastAction != "right-half" {
		assert.Failf(t, "test failure", "history update on successful and failed targets: first=%+v third=%+v", tracked[0], tracked[2])
	}
	original := tracked[0].restoreFrame
	session.open = func() (historyWindow, error) { return &fakeWindow{state: states[0], snapshot: states[0].frame}, nil }
	session.displays = func() ([]Display, int, error) { return []Display{{Frame: bounds, Visible: bounds}}, 0, nil }
	if err := session.Perform("restore"); err != nil || states[0].frame != original {
		require.FailNowf(t, "test failure", "restore after cascade frame=%+v err=%v want=%+v", states[0].frame, err, original)
	}
}

func TestCascadeActiveAppUsesFocusedIdentityAndIsCatalogueAction(t *testing.T) {
	var gotAction string
	s := newActionSession(DefaultSettings())
	s.activeAppArrangement = func(action string, _ []string, _ float64, _ screenEdgeGaps) error { gotAction = action; return nil }
	{
		err := s.Perform("cascade-active-app")
		require.Falsef(t, err != nil || gotAction != "cascade-active-app", "dispatch action=%q err=%v", gotAction, err)
	}
	require.True(t, IsAction("cascade-active-app"), "cascade-active-app is missing from action catalogue")
	{
		_, err := Placement(Rect{Width: 10, Height: 10}, singleDisplay, 0, "cascade-active-app")
		require.Error(t, err, "single-window placement accepted multi-window cascade")
	}
}

func TestCascadeActiveAppExclusionBeforeEnumeration(t *testing.T) {
	state := fakeState("blocked", Rect{10, 10, 20, 20})
	state.bundleID, state.bundleAvailable = "com.example.blocked", true
	focus := &fakeWindow{state: state, snapshot: state.frame}
	displayCalls := 0
	err := performActiveAppMultiWindow("cascade-active-app", []string{"com.example.blocked"}, 30, screenEdgeGaps{}, func() (historyWindow, error) { return focus, nil }, func() ([]Display, int, error) {
		displayCalls++
		return singleDisplay, 0, nil
	}, nil)
	if err == nil || focus.enumerationCalls != 0 || displayCalls != 0 || state.closed != 1 {
		require.FailNowf(t, "test failure", "err=%v enumerations=%d displays=%d closes=%d", err, focus.enumerationCalls, displayCalls, state.closed)
	}
}

// cascadeTestWindows returns three windows in native AX order, all on one
// generous display. The first window sits in the top-left quadrant, so the
// planner places targets at increasing offsets from the origin.
func cascadeTestWindows() ([]*fakeWindowState, []historyWindow) {
	frames := []Rect{{100, 100, 200, 200}, {400, 300, 150, 120}, {600, 500, 100, 100}}
	states := make([]*fakeWindowState, len(frames))
	windows := make([]historyWindow, len(frames))
	for i, frame := range frames {
		states[i] = fakeState("cascade", frame)
		windows[i] = &fakeWindow{state: states[i], snapshot: frame}
	}
	return states, windows
}

// assertCascadeOffset checks the rotated targets: the second AX window takes
// the origin, the third the first step, and the first AX window the last step.
func assertCascadeOffset(t *testing.T, states []*fakeWindowState, delta float64) {
	t.Helper()
	want := []Rect{{0, 0, 200, 200}, {delta, delta, 200, 200}, {2 * delta, 2 * delta, 200, 200}}
	got := []Rect{}
	if len(states[1].applied) == 1 {
		got = append(got, states[1].applied[0])
	}
	if len(states[2].applied) == 1 {
		got = append(got, states[2].applied[0])
	}
	if len(states[0].applied) == 1 {
		got = append(got, states[0].applied[0])
	}
	require.Lenf(t, got, 3, "cascade applied %d targets; want 3", len(got))
	for i := range want {
		if got[i] != want[i] {
			assert.Failf(t, "test failure", "cascade target %d = %+v; want %+v (delta %v)", i, got[i], want[i], delta)
		}
	}
}

func TestCascadeActiveAppDeltaOffsets(t *testing.T) {
	bounds := Rect{0, 0, 1000, 1000}
	displays := []Display{{Frame: bounds, Visible: bounds}}
	for _, tc := range []struct {
		name  string
		delta float64
	}{
		{"configured 50", cascadeDelta(50)},
		{"default 30 from zero", cascadeDelta(0)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			states, windows := cascadeTestWindows()
			noErr(t, arrangeApplicationWindows(applicationArrangement{action: "cascade-active-app", windows: windows, displays: displays, bounds: bounds, cascadeDelta: tc.delta}))
			assertCascadeOffset(t, states, tc.delta)
		})
	}
}

func TestCascadeActiveAppConfiguredDeltaReachesPlanner(t *testing.T) {
	bounds := Rect{0, 0, 1000, 1000}
	displays := []Display{{Frame: bounds, Visible: bounds}}
	states, windows := cascadeTestWindows()
	focus := &fakeWindow{state: states[0], snapshot: states[0].frame, applicationWindows: windows}
	err := performActiveAppMultiWindow("cascade-active-app", nil, cascadeDelta(50), screenEdgeGaps{}, func() (historyWindow, error) { return focus, nil }, func() ([]Display, int, error) {
		return displays, 0, nil
	}, nil)
	require.NoError(t, err)
	assertCascadeOffset(t, states, 50)

	// The listener path forwards the session's delta; a reload must replace it.
	settings := DefaultSettings()
	settings.CascadeAllDeltaSize = 50
	session := newActionSession(settings)
	var gotDelta float64
	session.activeAppArrangement = func(_ string, _ []string, delta float64, _ screenEdgeGaps) error { gotDelta = delta; return nil }
	{
		err := session.Perform("cascade-active-app")
		require.Falsef(t, err != nil || gotDelta != 50, "configured delta = %v, err=%v; want 50", gotDelta, err)
	}
	session.UpdateSettings(DefaultSettings())
	{
		err := session.Perform("cascade-active-app")
		require.Falsef(t, err != nil || gotDelta != 30, "reloaded delta = %v, err=%v; want 30", gotDelta, err)
	}
}
