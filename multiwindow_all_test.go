package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// logWindow records placements and bring-to-front calls into a shared log so
// tests can check the order of operations across windows. Bring-to-front
// failures are configurable.
type logWindow struct {
	historyWindow
	name     string
	log      *[]string
	bringErr error
}

func (w *logWindow) Apply(r Rect) error {
	*w.log = append(*w.log, "apply:"+w.name)
	return w.historyWindow.Apply(r)
}

func (w *logWindow) BringToFront() error {
	*w.log = append(*w.log, "bring:"+w.name)
	return w.bringErr
}

// plainWindow hides every method except the historyWindow ones, so it is not an
// allWindowsProvider.
type plainWindow struct{ historyWindow }

type pidItem struct {
	pid  int
	name string
}

func TestSortByPIDDescendingIsStable(t *testing.T) {
	items := []pidItem{{10, "a1"}, {30, "b1"}, {10, "a2"}, {20, "c1"}, {30, "b2"}, {10, "a3"}}
	sortByPIDDescending(items, func(item pidItem) int { return item.pid })
	want := []pidItem{{30, "b1"}, {30, "b2"}, {20, "c1"}, {10, "a1"}, {10, "a2"}, {10, "a3"}}
	require.Equalf(t, want, items, "sorted = %v; want %v", items, want)
	var none []pidItem
	sortByPIDDescending(none, func(item pidItem) int { return item.pid })
	require.Lenf(t, none, 0, "empty sort produced %v", none)
}

// allWindowsFixture is a focused window on the left display of two side by
// side displays, plus windows of several applications in provider order.
func allWindowsFixture(t *testing.T) (*fakeWindow, []Display) {
	t.Helper()
	displays := []Display{
		{Frame: Rect{0, 0, 200, 100}, Visible: Rect{0, 0, 200, 100}},
		{Frame: Rect{200, 0, 200, 100}, Visible: Rect{200, 0, 200, 100}},
	}
	focusState := fakeState("focus", Rect{10, 10, 50, 50})
	focusState.bundleID, focusState.bundleAvailable = "com.example.focus", true
	focus := &fakeWindow{state: focusState, snapshot: focusState.frame}
	return focus, displays
}

func TestTileAllFiltersAllApplicationsToFocusedDisplayInProviderOrder(t *testing.T) {
	focus, displays := allWindowsFixture(t)
	a1 := fakeState("a1", Rect{10, 10, 50, 50})
	b1 := fakeState("b1", Rect{250, 10, 50, 50})
	a2 := fakeState("a2", Rect{100, 20, 50, 50})
	c1 := fakeState("c1", Rect{300, 50, 40, 40})
	b1.bundleID, c1.bundleID = "com.example.other", "com.example.third"
	states := []*fakeWindowState{a1, b1, a2, c1}
	windows := make([]historyWindow, len(states))
	for i, state := range states {
		windows[i] = &fakeWindow{state: state, snapshot: state.frame}
	}
	focus.allWindows = windows
	err := performAllWindowsMultiWindow("tile-all", nil, defaultCascadeDelta, screenEdgeGaps{}, func() (historyWindow, error) { return focus, nil }, func() ([]Display, int, error) {
		return displays, 0, nil
	}, nil)
	require.NoError(t, err)
	if a1.applied[0] != (Rect{0, 0, 100, 100}) || a2.applied[0] != (Rect{100, 0, 100, 100}) {
		require.FailNowf(t, "test failure", "tile-all targets a1=%+v a2=%+v", a1.applied, a2.applied)
	}
	if b1.applyCalls != 0 || c1.applyCalls != 0 {
		require.FailNowf(t, "test failure", "windows on the other display were placed: b1=%d c1=%d", b1.applyCalls, c1.applyCalls)
	}
	if focus.enumerationCalls != 0 || focus.allWindowsCalls != 1 {
		require.FailNowf(t, "test failure", "enumeration calls active=%d all=%d", focus.enumerationCalls, focus.allWindowsCalls)
	}
	for _, state := range append(states, focus.state) {
		if state.closed != 1 {
			assert.Failf(t, "test failure", "%s closed %d times", state.id, state.closed)
		}
	}
}

func TestCascadeAllUsesOwnSizesOffsetsAndBringsEachWindowToFrontInOrder(t *testing.T) {
	bounds := Rect{0, 0, 300, 300}
	focus, _ := allWindowsFixture(t)
	focus.state.frame = Rect{10, 10, 50, 50}
	displays := []Display{{Frame: bounds, Visible: bounds}}
	var log []string
	frames := []Rect{{10, 10, 100, 80}, {20, 20, 50, 60}, {30, 30, 70, 90}}
	var windows []historyWindow
	for i, frame := range frames {
		name := []string{"x", "y", "z"}[i]
		state := fakeState(name, frame)
		state.bundleID, state.bundleAvailable = "com.example.other", true
		windows = append(windows, &logWindow{historyWindow: &fakeWindow{state: state, snapshot: frame}, name: name, log: &log})
	}
	focus.allWindows = windows
	err := performMultiWindowAction("cascade-all", nil, cascadeDelta(0), screenEdgeGaps{}, func() (historyWindow, error) { return focus, nil }, func() ([]Display, int, error) {
		return displays, 0, nil
	}, nil)
	require.NoError(t, err)
	wantFrames := []Rect{{0, 0, 100, 80}, {30, 30, 50, 60}, {60, 60, 70, 90}}
	for i, w := range windows {
		state := w.(*logWindow).historyWindow.(*fakeWindow).state
		if state.applied[0] != wantFrames[i] {
			assert.Failf(t, "test failure", "window %d target %+v; want %+v", i, state.applied[0], wantFrames[i])
		}
	}
	wantLog := []string{"apply:x", "bring:x", "apply:y", "bring:y", "apply:z", "bring:z"}
	require.Equalf(t, wantLog, log, "operation order %v; want %v", log, wantLog)
	if focus.allWindowsCalls != 1 || focus.enumerationCalls != 0 {
		require.FailNowf(t, "test failure", "cascade-all enumeration all=%d active=%d", focus.allWindowsCalls, focus.enumerationCalls)
	}
}

func TestCascadeAllBringToFrontFailureDoesNotFailPlacement(t *testing.T) {
	bounds := Rect{0, 0, 300, 300}
	var log []string
	state := fakeState("solo", Rect{50, 50, 40, 40})
	window := &logWindow{historyWindow: &fakeWindow{state: state, snapshot: state.frame}, name: "solo", log: &log, bringErr: errors.New("bring refused")}
	{
		err := arrangeApplicationWindows(applicationArrangement{action: "cascade-all", windows: []historyWindow{window}, displays: []Display{{Frame: bounds, Visible: bounds}}, bounds: bounds, cascadeDelta: 30})
		require.NoErrorf(t, err, "bring-to-front failure failed the action: %v", err)
	}
	if state.applied[0] != (Rect{0, 0, 40, 40}) || state.closed != 1 {
		require.FailNowf(t, "test failure", "placement applied=%+v closed=%d", state.applied, state.closed)
	}
}

func TestAllWindowsPartialFailureReportedOthersAppliedAndHandlesClosed(t *testing.T) {
	focus, displays := allWindowsFixture(t)
	states := []*fakeWindowState{
		fakeState("one", Rect{10, 10, 20, 20}),
		fakeState("two", Rect{30, 10, 20, 20}),
		fakeState("three", Rect{60, 10, 20, 20}),
	}
	states[1].applyErr = errors.New("window disappeared")
	windows := make([]historyWindow, len(states))
	for i, state := range states {
		windows[i] = &fakeWindow{state: state, snapshot: state.frame}
	}
	focus.allWindows = windows
	err := performAllWindowsMultiWindow("tile-all", nil, defaultCascadeDelta, screenEdgeGaps{}, func() (historyWindow, error) { return focus, nil }, func() ([]Display, int, error) {
		return displays, 0, nil
	}, nil)
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "window 2") || !strings.Contains(err.Error(), "disappeared"), "expected partial failure, got %v", err)
	for i, state := range states {
		if state.applyCalls != 1 {
			assert.Failf(t, "test failure", "window %d applied %d times; batch must continue", i+1, state.applyCalls)
		}
		if state.closed != 1 {
			assert.Failf(t, "test failure", "window %d closed %d times", i+1, state.closed)
		}
	}
	if focus.state.closed != 1 {
		assert.Failf(t, "test failure", "focused handle closed %d times", focus.state.closed)
	}
}

func TestAllWindowsNoEligibleWindowsIsError(t *testing.T) {
	for _, action := range []string{"tile-all", "cascade-all"} {
		focus, displays := allWindowsFixture(t)
		state := fakeState("elsewhere", Rect{250, 10, 50, 50})
		focus.allWindows = []historyWindow{&fakeWindow{state: state, snapshot: state.frame}}
		err := performAllWindowsMultiWindow(action, nil, defaultCascadeDelta, screenEdgeGaps{}, func() (historyWindow, error) { return focus, nil }, func() ([]Display, int, error) {
			return displays, 0, nil
		}, nil)
		require.Falsef(t, err == nil || !strings.Contains(err.Error(), action+" found no eligible windows"), "%s error = %v", action, err)
		if state.applyCalls != 0 || state.closed != 1 || focus.state.closed != 1 {
			require.FailNowf(t, "test failure", "%s: ineligible window applies=%d closed=%d focus closed=%d", action, state.applyCalls, state.closed, focus.state.closed)
		}
	}
}

func TestAllWindowsFocusedAppExclusionStopsBeforeEnumeration(t *testing.T) {
	focus, _ := allWindowsFixture(t)
	focus.state.bundleID, focus.state.bundleAvailable = "com.example.focus", true
	displayCalls := 0
	err := performAllWindowsMultiWindow("tile-all", []string{"com.example.focus"}, defaultCascadeDelta, screenEdgeGaps{}, func() (historyWindow, error) { return focus, nil }, func() ([]Display, int, error) {
		displayCalls++
		return nil, 0, nil
	}, nil)
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "com.example.focus"), "expected focused-app exclusion, got %v", err)
	if focus.allWindowsCalls != 0 || displayCalls != 0 || focus.state.closed != 1 {
		require.FailNowf(t, "test failure", "exclusion side effects all=%d displays=%d closed=%d", focus.allWindowsCalls, displayCalls, focus.state.closed)
	}
}

func TestAllWindowsExclusionDoesNotFilterOtherApplications(t *testing.T) {
	focus, displays := allWindowsFixture(t)
	blocked := fakeState("blocked-other", Rect{10, 10, 50, 50})
	blocked.bundleID, blocked.bundleAvailable = "com.example.blocked", true
	focus.allWindows = []historyWindow{&fakeWindow{state: blocked, snapshot: blocked.frame}}
	err := performAllWindowsMultiWindow("tile-all", []string{"com.example.blocked"}, defaultCascadeDelta, screenEdgeGaps{}, func() (historyWindow, error) { return focus, nil }, func() ([]Display, int, error) {
		return displays, 0, nil
	}, nil)
	if err != nil || blocked.applyCalls != 1 {
		require.FailNowf(t, "test failure", "other application's window err=%v applies=%d; disabledApps must only gate the focused app", err, blocked.applyCalls)
	}
}

func TestAllWindowsRequiresProviderAndPropagatesEnumerationError(t *testing.T) {
	focus, displays := allWindowsFixture(t)
	err := performAllWindowsMultiWindow("tile-all", nil, defaultCascadeDelta, screenEdgeGaps{}, func() (historyWindow, error) { return plainWindow{focus}, nil }, func() ([]Display, int, error) {
		return displays, 0, nil
	}, nil)
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "requires all-application window enumeration"), "unsupported provider error = %v", err)
	if focus.state.closed != 1 {
		require.FailNowf(t, "test failure", "focused handle closed %d times", focus.state.closed)
	}

	focus.allWindowsErr = errors.New("window server unavailable")
	err = performAllWindowsMultiWindow("cascade-all", nil, defaultCascadeDelta, screenEdgeGaps{}, func() (historyWindow, error) { return focus, nil }, func() ([]Display, int, error) {
		return displays, 0, nil
	}, nil)
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "window server unavailable"), "enumeration error = %v", err)
}

func TestMultiWindowRoutingSelectsEnumerationByAction(t *testing.T) {
	focus, displays := allWindowsFixture(t)
	state := fakeState("all", Rect{10, 10, 50, 50})
	focus.allWindows = []historyWindow{&fakeWindow{state: state, snapshot: state.frame}}
	get := func() ([]Display, int, error) { return displays, 0, nil }
	open := func() (historyWindow, error) { return focus, nil }
	noErr(t, performMultiWindowAction("tile-all", nil, defaultCascadeDelta, screenEdgeGaps{}, open, get, nil))
	if focus.allWindowsCalls != 1 || focus.enumerationCalls != 0 {
		require.FailNowf(t, "test failure", "tile-all routed all=%d active=%d", focus.allWindowsCalls, focus.enumerationCalls)
	}
	// An empty active-app enumeration still fails, showing the focused path was used.
	if err := performMultiWindowAction("tile-active-app", nil, defaultCascadeDelta, screenEdgeGaps{}, open, get, nil); err == nil || focus.enumerationCalls != 1 {
		require.FailNowf(t, "test failure", "tile-active-app routing err=%v active=%d", err, focus.enumerationCalls)
	}
}

func TestTileAllAndCascadeAllAreCatalogueMultiWindowActions(t *testing.T) {
	for _, action := range []string{"tile-all", "cascade-all"} {
		require.Truef(t, IsAction(action), "%s missing from action catalogue", action)
		{
			_, err := Placement(Rect{Width: 10, Height: 10}, singleDisplay, 0, action)
			require.Errorf(t, err, "single-window placement accepted %s", action)
		}
		{
			_, err := validateShortcuts([]Shortcut{{Key: "A", Modifiers: []string{"Control"}, Actions: []string{action, "left-half"}}})
			require.Falsef(t, err == nil || !strings.Contains(err.Error(), "cannot be used in an action cycle"), "%s cycle err=%v", action, err)
		}
	}
}

func TestTileAllAndCascadeAllDispatchFromListenerSession(t *testing.T) {
	s := newActionSession(DefaultSettings())
	var got []string
	s.activeAppArrangement = func(action string, _ []string, _ float64, _ screenEdgeGaps) error {
		got = append(got, action)
		return nil
	}
	for _, action := range []string{"tile-all", "cascade-all"} {
		{
			err := s.Perform(action)
			require.NoErrorf(t, err, "%s: %v", action, err)
		}
	}
	require.Equalf(t, []string{"tile-all", "cascade-all"}, got, "listener routed %v", got)
}

func TestReverseAllMirrorsOnlyFocusedDisplayKeepsSizesAndDoesNotRaise(t *testing.T) {
	focus, displays := allWindowsFixture(t)
	var log []string
	mk := func(name, bundle string, frame Rect) (*logWindow, *fakeWindowState) {
		state := fakeState(name, frame)
		state.bundleID, state.bundleAvailable = bundle, true
		return &logWindow{historyWindow: &fakeWindow{state: state, snapshot: frame}, name: name, log: &log}, state
	}
	a1, sa1 := mk("a1", "com.example.focus", Rect{0, 10, 50, 40})
	a2, sa2 := mk("a2", "com.example.other", Rect{100, 20, 50, 50})
	b1, sb1 := mk("b1", "com.example.third", Rect{250, 10, 50, 50})
	focus.allWindows = []historyWindow{a1, b1, a2}
	err := performMultiWindowAction("reverse-all", nil, defaultCascadeDelta, screenEdgeGaps{}, func() (historyWindow, error) { return focus, nil }, func() ([]Display, int, error) {
		return displays, 0, nil
	}, nil)
	require.NoError(t, err)
	if sa1.applied[0] != (Rect{150, 10, 50, 40}) {
		assert.Failf(t, "test failure", "a1 target %+v; want mirrored to right edge with size kept", sa1.applied[0])
	}
	if sa2.applied[0] != (Rect{50, 20, 50, 50}) {
		assert.Failf(t, "test failure", "a2 target %+v; want {50 20 50 50}", sa2.applied[0])
	}
	if sb1.applyCalls != 0 || sb1.closed != 1 {
		assert.Failf(t, "test failure", "window on other display: applies=%d closed=%d", sb1.applyCalls, sb1.closed)
	}
	if focus.unfilteredCalls != 1 || focus.allWindowsCalls != 0 || focus.enumerationCalls != 0 {
		assert.Failf(t, "test failure", "enumeration unfiltered=%d all=%d active=%d", focus.unfilteredCalls, focus.allWindowsCalls, focus.enumerationCalls)
	}
	for _, entry := range log {
		require.Falsef(t, strings.HasPrefix(entry, "bring:"), "reverse-all brought a window to front: %v", log)
	}
	{
		want := []string{"apply:a1", "apply:a2"}
		require.Equalf(t, want, log, "operation log %v; want %v", log, want)
	}
}

func TestCascadeActiveAppBringsEachWindowToFrontInRotatedOrder(t *testing.T) {
	bounds := Rect{0, 0, 1000, 1000}
	var log []string
	var windows []historyWindow
	for _, name := range []string{"first", "second", "third"} {
		state := fakeState(name, Rect{10, 10, 100, 100})
		windows = append(windows, &logWindow{historyWindow: &fakeWindow{state: state, snapshot: state.frame}, name: name, log: &log})
	}
	noErr(t, arrangeApplicationWindows(applicationArrangement{action: "cascade-active-app", windows: windows, displays: []Display{{Frame: bounds, Visible: bounds}}, bounds: bounds, cascadeDelta: 30}))
	// The first AX window is rotated to the end of the plan, so it is brought to
	// the front last and ends up frontmost.
	want := []string{"apply:second", "bring:second", "apply:third", "bring:third", "apply:first", "bring:first"}
	require.Equalf(t, want, log, "operation order %v; want %v", log, want)
}

func TestCascadeBringsWindowToFrontWhenPlacementFails(t *testing.T) {
	bounds := Rect{0, 0, 300, 300}
	for _, tc := range []struct {
		action  string
		failing string
		wantErr string
		wantLog []string
	}{
		{"cascade-all", "one", "window 1", []string{"apply:one", "bring:one", "apply:two", "bring:two"}},
		{"cascade-active-app", "one", "window 2", []string{"apply:two", "bring:two", "apply:one", "bring:one"}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			var log []string
			var applied []string
			var windows []historyWindow
			var failingState *fakeWindowState
			for _, name := range []string{"one", "two"} {
				state := fakeState(name, Rect{10, 10, 40, 40})
				if name == tc.failing {
					state.applyErr = errors.New("window disappeared")
					failingState = state
				}
				windows = append(windows, &logWindow{historyWindow: &fakeWindow{state: state, snapshot: state.frame}, name: name, log: &log})
			}
			record := func(w historyWindow, _ Rect) { applied = append(applied, w.(*logWindow).name) }
			err := arrangeApplicationWindows(applicationArrangement{action: tc.action, windows: windows, displays: []Display{{Frame: bounds, Visible: bounds}}, bounds: bounds, cascadeDelta: 30, applied: record})
			require.Falsef(t, err == nil || !strings.Contains(err.Error(), tc.wantErr) || !strings.Contains(err.Error(), "disappeared"), "expected placement failure naming %s, got %v", tc.wantErr, err)
			require.Equalf(t, tc.wantLog, log, "operation order %v; want %v", log, tc.wantLog)
			{
				want := []string{"two"}
				require.Equalf(t, want, applied, "applied callback saw %v; want only the successful placement %v", applied, want)
			}
			if failingState.closed != 1 {
				require.FailNowf(t, "test failure", "failing window closed %d times", failingState.closed)
			}
		})
	}
}

func TestTileAndReverseNeverBringWindowsToFront(t *testing.T) {
	bounds := Rect{0, 0, 300, 300}
	for _, action := range []string{"tile-active-app", "tile-all", "reverse-all"} {
		var log []string
		var windows []historyWindow
		for _, name := range []string{"one", "two"} {
			state := fakeState(name, Rect{10, 10, 40, 40})
			windows = append(windows, &logWindow{historyWindow: &fakeWindow{state: state, snapshot: state.frame}, name: name, log: &log})
		}
		{
			err := arrangeApplicationWindows(applicationArrangement{action: action, windows: windows, displays: []Display{{Frame: bounds, Visible: bounds}}, bounds: bounds, cascadeDelta: 30})
			require.NoErrorf(t, err, "%s: %v", action, err)
		}
		for _, entry := range log {
			assert.Falsef(t, strings.HasPrefix(entry, "bring:"), "%s brought a window to front: %v", action, log)
		}
		assert.Lenf(t, log, 2, "%s operation log %v; want two applies only", action, log)
	}
}

// Upstream's reverse-all applies no eligibility filter, so it mirrors windows
// the eligible set leaves out (minimized, hidden application, system dialog). It
// still obeys the display filter and the candidate exclusion.
func TestReverseAllUsesUnfilteredEnumerationButTileAllDoesNot(t *testing.T) {
	focus, displays := allWindowsFixture(t)
	eligible := fakeState("eligible", Rect{0, 0, 50, 50})
	minimized := fakeState("minimized", Rect{20, 10, 50, 50})
	todo := fakeState("todo", Rect{30, 10, 50, 50})
	elsewhere := fakeState("elsewhere", Rect{250, 10, 50, 50})
	wrap := func(s *fakeWindowState) historyWindow { return &fakeWindow{state: s, snapshot: s.frame} }
	focus.allWindows = []historyWindow{wrap(eligible)}
	focus.unfilteredWindows = []historyWindow{wrap(eligible), wrap(minimized), wrap(todo), wrap(elsewhere)}
	exclude := func(w historyWindow) bool { return w.(*fakeWindow).state == todo }
	get := func() ([]Display, int, error) { return displays, 0, nil }
	open := func() (historyWindow, error) { return focus, nil }
	err := performMultiWindowActionExcluding(multiWindowRequest{action: "reverse-all", cascadeDelta: defaultCascadeDelta, open: open, getDisplays: get, exclude: exclude})
	require.NoError(t, err)
	if focus.unfilteredCalls != 1 || focus.allWindowsCalls != 0 {
		require.FailNowf(t, "test failure", "reverse-all enumeration unfiltered=%d all=%d", focus.unfilteredCalls, focus.allWindowsCalls)
	}
	{
		got := minimized.applied
		assert.Falsef(t, len(got) != 1 || got[0] != (Rect{130, 10, 50, 50}), "minimized window applied %+v; want one mirrored frame", got)
	}
	if eligible.applyCalls != 1 || todo.applyCalls != 0 || elsewhere.applyCalls != 0 {
		assert.Failf(t, "test failure", "applies eligible=%d todo=%d elsewhere=%d", eligible.applyCalls, todo.applyCalls, elsewhere.applyCalls)
	}
	if todo.closed != 1 {
		assert.Failf(t, "test failure", "excluded window closed %d times; want 1", todo.closed)
	}
	noErr(t, performMultiWindowActionExcluding(multiWindowRequest{action: "tile-all", cascadeDelta: defaultCascadeDelta, open: open, getDisplays: get}))
	if focus.unfilteredCalls != 1 || focus.allWindowsCalls != 1 || minimized.applyCalls != 1 {
		assert.Failf(t, "test failure", "tile-all must use the eligible set: unfiltered=%d all=%d minimizedApplies=%d", focus.unfilteredCalls, focus.allWindowsCalls, minimized.applyCalls)
	}
}
