package main

import (
	"errors"
	"github.com/amammay/gowindowmanager/internal/coop"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cappedGridWindow accepts at most maxHeight points of height and reports the
// clamp as a constrained placement, as the native backend does.
type cappedGridWindow struct {
	*fakeWindow
	maxHeight float64
}

func (w *cappedGridWindow) Apply(r Rect) error {
	if r.Height > w.maxHeight {
		r.Height = w.maxHeight
		if err := w.fakeWindow.Apply(r); err != nil {
			return err
		}
		return &constrainedPlacementError{Actual: r, msg: "height constrained"}
	}
	return w.fakeWindow.Apply(r)
}

// gridFixture is a focused window on the left display of two displays, and
// three windows of different applications on that display in spatial order
// (rows: top to bottom), plus one window on the other display.
func gridFixture(t *testing.T) (*fakeWindow, []Display, []*fakeWindowState) {
	t.Helper()
	focus, displays := allWindowsFixture(t)
	states := []*fakeWindowState{
		fakeState("a", Rect{10, 10, 50, 50}),
		fakeState("b", Rect{100, 20, 50, 50}),
		fakeState("c", Rect{20, 60, 50, 30}),
	}
	windows := make([]historyWindow, 0, len(states)+1)
	for _, state := range states {
		state.bundleID, state.bundleAvailable = "com.example."+state.id, true
		windows = append(windows, &fakeWindow{state: state, snapshot: state.frame})
	}
	elsewhere := fakeState("elsewhere", Rect{250, 10, 50, 50})
	windows = append(windows, &fakeWindow{state: elsewhere, snapshot: elsewhere.frame})
	focus.allWindows = windows
	return focus, displays, append(states, elsewhere)
}

// syncSnapshots makes each window report the frame it was last placed at, as a
// real window would between two invocations.
func syncSnapshots(t *testing.T, focus *fakeWindow) {
	t.Helper()
	for _, w := range focus.allWindows {
		fw := w.(*fakeWindow)
		fw.snapshot = fw.state.frame
	}
}

func runGrid(action string, focus *fakeWindow, displays []Display, options gridTilingOptions) error {
	return performMultiWindowActionWithGrid(action, nil, defaultCascadeDelta, screenEdgeGaps{},
		func() (historyWindow, error) { return focus, nil },
		func() ([]Display, int, error) { return displays, 0, nil },
		nil, options)
}

func TestTileRowsOneShotPlacesOneWindowPerRow(t *testing.T) {
	focus, displays, states := gridFixture(t)
	noErr(t, runGrid("tile-rows", focus, displays, gridTilingOptions{rowsLimit: 3, columnsLimit: 3}))
	// Ordered by minY: a, b, c. Visible is 200x100, so rows are 34, 33, 33 high.
	want := map[string]Rect{
		"a": {0, 0, 200, 34},
		"b": {0, 34, 200, 33},
		"c": {0, 67, 200, 33},
	}
	for _, state := range states[:3] {
		if state.frame != want[state.id] {
			assert.Failf(t, "test failure", "%s frame %+v; want %+v", state.id, state.frame, want[state.id])
		}
	}
	if states[3].applyCalls != 0 {
		require.FailNowf(t, "test failure", "window on the other display was placed %d times", states[3].applyCalls)
	}
	if focus.allWindowsCalls != 1 || focus.enumerationCalls != 0 {
		require.FailNowf(t, "test failure", "enumeration all=%d active=%d", focus.allWindowsCalls, focus.enumerationCalls)
	}
}

func TestTileColumnsOneShotPlacesOneWindowPerColumnInSpatialOrder(t *testing.T) {
	focus, displays, states := gridFixture(t)
	noErr(t, runGrid("tile-columns", focus, displays, gridTilingOptions{rowsLimit: 3, columnsLimit: 3}))
	// Ordered by minX: a (10), c (20), b (100). Visible is 200x100.
	want := map[string]Rect{
		"a": {0, 0, 67, 100},
		"c": {67, 0, 67, 100},
		"b": {134, 0, 66, 100},
	}
	for _, state := range states[:3] {
		if state.frame != want[state.id] {
			assert.Failf(t, "test failure", "%s frame %+v; want %+v", state.id, state.frame, want[state.id])
		}
	}
}

func TestListenerRepeatCyclesStagesPerDisplay(t *testing.T) {
	focus, displays, states := gridFixture(t)
	options := gridTilingOptions{rowsLimit: 3, columnsLimit: 3, states: map[int]gridState{}}
	wantByCall := [][3]Rect{
		{{0, 0, 200, 34}, {0, 34, 200, 33}, {0, 67, 200, 33}},
		{{0, 0, 100, 50}, {100, 0, 100, 50}, {0, 50, 200, 50}},
		{{0, 0, 67, 100}, {67, 0, 67, 100}, {134, 0, 66, 100}},
		{{0, 0, 200, 34}, {0, 34, 200, 33}, {0, 67, 200, 33}},
	}
	for call, want := range wantByCall {
		{
			err := runGrid("tile-rows", focus, displays, options)
			require.NoErrorf(t, err, "call %d: %v", call+1, err)
		}
		got := [3]Rect{states[0].frame, states[1].frame, states[2].frame}
		require.Equalf(t, want, got, "call %d frames %+v; want %+v", call+1, got, want)
		syncSnapshots(t, focus)
	}
	if options.states[0].subdivision != 1 {
		require.FailNowf(t, "test failure", "retained stage %d after wrap; want 1", options.states[0].subdivision)
	}
}

func TestGridStageStateIsNotSharedAcrossActions(t *testing.T) {
	focus, displays, _ := gridFixture(t)
	options := gridTilingOptions{rowsLimit: 3, columnsLimit: 3, states: map[int]gridState{}}
	noErr(t, runGrid("tile-rows", focus, displays, options))
	syncSnapshots(t, focus)
	// Columns after rows is a new direction, so it starts a fresh layout at stage 1.
	noErr(t, runGrid("tile-columns", focus, displays, options))
	if options.states[0].direction != gridColumns || options.states[0].subdivision != 1 {
		require.FailNowf(t, "test failure", "state after tile-columns = %+v", options.states[0])
	}
}

func TestGridLimitOfOneNeverAdvances(t *testing.T) {
	focus, displays, _ := gridFixture(t)
	options := gridTilingOptions{rowsLimit: 1, columnsLimit: 1, states: map[int]gridState{}}
	for call := 0; call < 3; call++ {
		noErr(t, runGrid("tile-rows", focus, displays, options))
		syncSnapshots(t, focus)
		if options.states[0].subdivision != 1 {
			require.FailNowf(t, "test failure", "call %d stage %d; a limit of 1 has only stage 1", call+1, options.states[0].subdivision)
		}
	}
}

func TestGridConstrainedWindowIsLearnedAndNotAFailure(t *testing.T) {
	focus, displays, states := gridFixture(t)
	capped := &cappedGridWindow{fakeWindow: &fakeWindow{state: states[0], snapshot: states[0].frame}, maxHeight: 20}
	focus.allWindows[0] = capped
	{
		err := runGrid("tile-rows", focus, displays, gridTilingOptions{rowsLimit: 3, columnsLimit: 3})
		require.NoErrorf(t, err, "a constrained placement failed the action: %v", err)
	}
	// The clamped window keeps 20 points; the others share the remaining 100 by balance.
	want := [3]Rect{{0, 0, 200, 20}, {0, 20, 200, 40}, {0, 60, 200, 40}}
	got := [3]Rect{states[0].frame, states[1].frame, states[2].frame}
	require.Equalf(t, want, got, "frames %+v; want %+v", got, want)
	if states[0].closed != 1 || states[1].closed != 1 || states[2].closed != 1 || focus.state.closed != 1 {
		require.FailNowf(t, "test failure", "handles closed a=%d b=%d c=%d focus=%d", states[0].closed, states[1].closed, states[2].closed, focus.state.closed)
	}
}

func TestGridPlacementFailureReportedAfterOthersApplied(t *testing.T) {
	focus, displays, states := gridFixture(t)
	states[1].applyErr = errors.New("window disappeared")
	err := runGrid("tile-rows", focus, displays, gridTilingOptions{rowsLimit: 3, columnsLimit: 3})
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "tile-rows placement failures") || !strings.Contains(err.Error(), "window 2") || !strings.Contains(err.Error(), "disappeared"), "error = %v; want the second window's failure", err)
	for _, state := range states[:3] {
		if state.applyCalls != 1 {
			assert.Failf(t, "test failure", "%s applied %d times; the batch must continue past a failure", state.id, state.applyCalls)
		}
		if state.closed != 1 {
			assert.Failf(t, "test failure", "%s closed %d times", state.id, state.closed)
		}
	}
	if states[0].frame != (Rect{0, 0, 200, 34}) || states[2].frame != (Rect{0, 67, 200, 33}) {
		require.FailNowf(t, "test failure", "other windows not placed: a=%+v c=%+v", states[0].frame, states[2].frame)
	}
}

func TestGridPlacementFailureLeavesNoLearnedStateAndRetries(t *testing.T) {
	focus, displays, states := gridFixture(t)
	states[1].applyErr = errors.New("window disappeared")
	options := gridTilingOptions{rowsLimit: 3, columnsLimit: 3, states: map[int]gridState{}}
	_ = runGrid("tile-rows", focus, displays, options)
	if !isUnknownFrame(options.states[0].frames[1]) {
		require.FailNowf(t, "test failure", "failed window recorded as %+v; want unknown", options.states[0].frames[1])
	}
	syncSnapshots(t, focus)
	// The failed window's snapshot is its old frame, so the next run reapplies the stage.
	{
		err := runGrid("tile-rows", focus, displays, options)
		require.NoErrorf(t, err, "retry: %v", err)
	}
	if options.states[0].subdivision != 1 {
		require.FailNowf(t, "test failure", "stage %d after a failed run; a failure must not advance the cycle", options.states[0].subdivision)
	}
}

func TestGridFocusedAppExclusionStopsBeforeEnumeration(t *testing.T) {
	focus, displays, _ := gridFixture(t)
	focus.state.bundleID, focus.state.bundleAvailable = "com.example.focus", true
	displayCalls := 0
	err := performMultiWindowActionWithGrid("tile-columns", []string{"com.example.focus"}, defaultCascadeDelta, screenEdgeGaps{},
		func() (historyWindow, error) { return focus, nil },
		func() ([]Display, int, error) {
			displayCalls++
			return displays, 0, nil
		}, nil, gridTilingOptions{})
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "com.example.focus"), "expected focused-app exclusion, got %v", err)
	if focus.allWindowsCalls != 0 || displayCalls != 0 || focus.state.closed != 1 {
		require.FailNowf(t, "test failure", "exclusion side effects all=%d displays=%d closed=%d", focus.allWindowsCalls, displayCalls, focus.state.closed)
	}
}

func TestGridNoEligibleWindowsIsErrorAndClosesHandles(t *testing.T) {
	focus, displays, states := gridFixture(t)
	focus.allWindows = focus.allWindows[3:]
	err := runGrid("tile-rows", focus, displays, gridTilingOptions{rowsLimit: 3, columnsLimit: 3})
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "tile-rows found no eligible windows"), "error = %v", err)
	if states[3].applyCalls != 0 || states[3].closed != 1 || focus.state.closed != 1 {
		require.FailNowf(t, "test failure", "elsewhere window applies=%d closed=%d focus closed=%d", states[3].applyCalls, states[3].closed, focus.state.closed)
	}
}

func TestGridEnumerationErrorIsPropagated(t *testing.T) {
	focus, displays, _ := gridFixture(t)
	focus.allWindowsErr = errors.New("window server unavailable")
	err := runGrid("tile-columns", focus, displays, gridTilingOptions{rowsLimit: 3, columnsLimit: 3})
	if err == nil || !strings.Contains(err.Error(), "window server unavailable") || focus.state.closed != 1 {
		require.FailNowf(t, "test failure", "enumeration error = %v closed=%d", err, focus.state.closed)
	}
}

func TestGridRequiresAllApplicationProvider(t *testing.T) {
	focus, displays, _ := gridFixture(t)
	err := performMultiWindowActionWithGrid("tile-rows", nil, defaultCascadeDelta, screenEdgeGaps{},
		func() (historyWindow, error) { return plainWindow{focus}, nil },
		func() ([]Display, int, error) { return displays, 0, nil }, nil, gridTilingOptions{})
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "requires all-application window enumeration"), "provider error = %v", err)
}

func TestGridListenerRoutingRetainsStagesAndSurvivesReload(t *testing.T) {
	focus, displays, states := gridFixture(t)
	s := newActionSession(DefaultSettings())
	s.open = func() (historyWindow, error) { return focus, nil }
	s.displays = func() ([]Display, int, error) { return displays, 0, nil }
	s.activeAppArrangement = s.arrangeMultiWindow
	defer s.Close()
	mustPerform(t, s, "tile-rows")
	syncSnapshots(t, focus)
	s.UpdateSettings(DefaultSettings())
	mustPerform(t, s, "tile-rows")
	wantFrame(t, states[0], Rect{0, 0, 100, 50}, "second listener repeat a")
	if s.gridStates[0].subdivision != 2 {
		require.FailNowf(t, "test failure", "retained subdivision %d; want 2", s.gridStates[0].subdivision)
	}
}

func TestGridListenerLimitsComeFromSettings(t *testing.T) {
	s := newActionSession(DefaultSettings())
	if s.tileRowsMaxWindows != 3 || s.tileColumnsMaxWindows != 3 {
		require.FailNowf(t, "test failure", "default limits rows=%d columns=%d; want 3", s.tileRowsMaxWindows, s.tileColumnsMaxWindows)
	}
	settings := DefaultSettings()
	settings.TileRowsMaxWindows, settings.TileColumnsMaxWindows = 2, 4
	s = newActionSession(settings)
	{
		got := s.gridOptions()
		require.Falsef(t, got.rowsLimit != 2 || got.columnsLimit != 4 || got.states == nil, "gridOptions() = %+v", got)
	}
}

func TestTileRowsAndColumnsAreCatalogueMultiWindowActions(t *testing.T) {
	for _, action := range []string{"tile-rows", "tile-columns"} {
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
	s := newActionSession(DefaultSettings())
	var got []string
	s.activeAppArrangement = func(action string, _ []string, _ float64, _ screenEdgeGaps) error {
		got = append(got, action)
		return nil
	}
	for _, action := range []string{"tile-rows", "tile-columns"} {
		{
			err := s.Perform(action)
			require.NoErrorf(t, err, "%s: %v", action, err)
		}
	}
	require.Equalf(t, []string{"tile-rows", "tile-columns"}, got, "listener routed %v", got)
}

// traitGridWindow is a grid window that reports fixed traits, as the native
// backend reads them from Accessibility.
type traitGridWindow struct {
	*fakeWindow
	reading coop.WindowTraits
}

func (w *traitGridWindow) traits() coop.WindowTraits { return w.reading }

// withTraits replaces the window at index with one that reports reading.
func withTraits(focus *fakeWindow, index int, reading coop.WindowTraits) {
	state := focus.allWindows[index].(*fakeWindow).state
	focus.allWindows[index] = &traitGridWindow{fakeWindow: &fakeWindow{state: state, snapshot: state.frame}, reading: reading}
}

func TestGridSeedsMinimumWidthFromTraitsOnFirstWrite(t *testing.T) {
	focus, displays, states := gridFixture(t)
	// Window c is the third in column order; it may not go below 120 points.
	withTraits(focus, 2, coop.WindowTraits{Resizable: true, MinimumSize: &coop.Size{Width: 120, Height: 0}})
	noErr(t, runGrid("tile-columns", focus, displays, gridTilingOptions{rowsLimit: 3, columnsLimit: 3}))
	require.True(t, (len(states[2].applied)) != (0), "window c was not placed")
	{
		first := states[2].applied[0]
		require.Falsef(t, first.Width < 120, "first request for c has width %v; want at least its 120-point minimum", first.Width)
	}
}

func TestGridSeedsFixedWindowFromTraitsOnFirstWrite(t *testing.T) {
	focus, displays, states := gridFixture(t)
	// Window b is the middle row and cannot be resized; its 50-point height is kept.
	withTraits(focus, 1, coop.WindowTraits{Resizable: false})
	noErr(t, runGrid("tile-rows", focus, displays, gridTilingOptions{rowsLimit: 3, columnsLimit: 3}))
	require.True(t, (len(states[1].applied)) != (0), "window b was not placed")
	{
		first := states[1].applied[0]
		require.Equalf(t, float64(50), first.Height, "first request for fixed b has height %v; want its 50-point height", first.Height)
	}
}

func TestGridMinimumAboveDisplayPlacesEveryWindow(t *testing.T) {
	focus, displays, states := gridFixture(t)
	withTraits(focus, 0, coop.WindowTraits{Resizable: true, MinimumSize: &coop.Size{Width: 500, Height: 500}})
	{
		err := runGrid("tile-columns", focus, displays, gridTilingOptions{rowsLimit: 3, columnsLimit: 3})
		require.NoErrorf(t, err, "an impossible minimum failed the action: %v", err)
	}
	for _, state := range states[:3] {
		if state.applyCalls != 1 {
			assert.Failf(t, "test failure", "%s applied %d times; want once", state.id, state.applyCalls)
		}
	}
}

// spaceFakeWindow is a fake window that reports a window ID and process ID and,
// when listable, the on-screen records. Same compares state IDs, as the native
// handles compare window identity, so the focused handle matches its entry.
type spaceFakeWindow struct {
	*fakeWindow
	id       uint32
	pid      int
	visible  []spaceWindowRecord
	listable bool
}

func (w *spaceFakeWindow) windowID() (uint32, bool) { return w.id, true }
func (w *spaceFakeWindow) ProcessIdentifier() int   { return w.pid }
func (w *spaceFakeWindow) VisibleWindowRecords() ([]spaceWindowRecord, bool) {
	return w.visible, w.listable
}
func (w *spaceFakeWindow) Same(other historyWindow) bool {
	o, ok := other.(*spaceFakeWindow)
	return ok && w.state.id == o.state.id
}

// spaceFixture is the focused window on the left display and three windows on
// it, each with an ID and PID. The focused window's enumerated entry comes first
// and shares a frame with "a", so the stable spatial order keeps it on top.
// "c" lies on another Space. visible is the CG list the focused handle reports.
// The focused handle is separate from its enumerated entry, as on macOS.
func spaceFixture(t *testing.T, visible []spaceWindowRecord, listable bool) (*spaceFakeWindow, []Display, map[string]*fakeWindowState) {
	t.Helper()
	_, displays := allWindowsFixture(t)
	entries := []struct {
		key, stateID string
		wid          uint32
		pid          int
		frame        Rect
	}{
		{"focus-entry", "focus", 900, 1, Rect{10, 10, 50, 50}},
		{"a", "a", 101, 2, Rect{10, 10, 50, 50}},
		{"b", "b", 102, 3, Rect{100, 20, 50, 50}},
		{"c", "c", 103, 4, Rect{20, 60, 50, 30}},
	}
	focusState := fakeState("focus", entries[0].frame)
	focusState.bundleID, focusState.bundleAvailable = "com.example.focus", true
	focus := &spaceFakeWindow{fakeWindow: &fakeWindow{state: focusState, snapshot: focusState.frame}, id: 900, pid: 1, visible: visible, listable: listable}

	states := map[string]*fakeWindowState{}
	var windows []historyWindow
	for _, e := range entries {
		state := fakeState(e.stateID, e.frame)
		state.bundleID, state.bundleAvailable = "com.example."+e.stateID, true
		states[e.key] = state
		windows = append(windows, &spaceFakeWindow{fakeWindow: &fakeWindow{state: state, snapshot: state.frame}, id: e.wid, pid: e.pid, visible: visible, listable: listable})
	}
	focus.allWindows = windows
	return focus, displays, states
}

func runSpaceGrid(action string, focus historyWindow, displays []Display) error {
	return performMultiWindowActionWithGrid(action, nil, defaultCascadeDelta, screenEdgeGaps{},
		func() (historyWindow, error) { return focus, nil },
		func() ([]Display, int, error) { return displays, 0, nil },
		nil, gridTilingOptions{rowsLimit: 3, columnsLimit: 3})
}

// spaceFocusedVisible is the CG list when the focused window is on screen.
var spaceFocusedVisible = []spaceWindowRecord{
	spaceRec(900, 1, Rect{10, 10, 50, 50}),
	spaceRec(101, 2, Rect{10, 10, 50, 50}),
	spaceRec(102, 3, Rect{100, 20, 50, 50}),
}

func TestTileRowsAndColumnsSkipWindowsOnAnotherSpace(t *testing.T) {
	focus, displays, states := spaceFixture(t, spaceFocusedVisible, true)
	noErr(t, runSpaceGrid("tile-rows", focus, displays))
	// Ordered by minY: the focused entry, a, b. Visible is 200x100.
	want := map[string]Rect{
		"focus-entry": {0, 0, 200, 34},
		"a":           {0, 34, 200, 33},
		"b":           {0, 67, 200, 33},
	}
	for key, frame := range want {
		if states[key].frame != frame {
			assert.Failf(t, "test failure", "%s frame %+v; want %+v", key, states[key].frame, frame)
		}
	}
	if states["c"].applyCalls != 0 || states["c"].frame != (Rect{20, 60, 50, 30}) {
		require.FailNowf(t, "test failure", "window on another Space was placed: calls %d frame %+v", states["c"].applyCalls, states["c"].frame)
	}
	for key, state := range states {
		if state.closed != 1 {
			assert.Failf(t, "test failure", "%s closed %d times; want once", key, state.closed)
		}
	}
	if focus.state.closed != 1 {
		assert.Failf(t, "test failure", "focused handle closed %d times; want once", focus.state.closed)
	}

	focus, displays, states = spaceFixture(t, spaceFocusedVisible, true)
	noErr(t, runSpaceGrid("tile-columns", focus, displays))
	if states["c"].applyCalls != 0 {
		require.FailNowf(t, "test failure", "tile-columns placed the window on another Space %d times", states["c"].applyCalls)
	}
}

func TestTileRowsKeepsFocusedWindowAbsentFromTheList(t *testing.T) {
	// The focused window's own ID is not in the list, yet it is tiled.
	visible := []spaceWindowRecord{spaceRec(101, 2, Rect{10, 10, 50, 50}), spaceRec(102, 3, Rect{100, 20, 50, 50})}
	focus, displays, states := spaceFixture(t, visible, true)
	noErr(t, runSpaceGrid("tile-rows", focus, displays))
	want := map[string]Rect{
		"focus-entry": {0, 0, 200, 34},
		"a":           {0, 34, 200, 33},
		"b":           {0, 67, 200, 33},
	}
	for key, frame := range want {
		if states[key].frame != frame {
			assert.Failf(t, "test failure", "%s frame %+v; want %+v", key, states[key].frame, frame)
		}
	}
	if states["c"].applyCalls != 0 {
		require.FailNowf(t, "test failure", "window on another Space was placed %d times", states["c"].applyCalls)
	}
}

func TestTileRowsWithoutAvailableListKeepsEveryWindow(t *testing.T) {
	// A list that cannot be read filters nothing, as before the Space check.
	focus, displays, states := spaceFixture(t, nil, false)
	noErr(t, runSpaceGrid("tile-rows", focus, displays))
	require.NotEqual(t, 0, states["c"].applyCalls, "window was not placed although no Space filter applies")
}

func TestTileAllIsNotFilteredToTheCurrentSpace(t *testing.T) {
	focus, displays, states := spaceFixture(t, spaceFocusedVisible, true)
	noErr(t, runSpaceGrid("tile-all", focus, displays))
	require.NotEqual(t, 0, states["c"].applyCalls, "tile-all skipped a window; only tile-rows and tile-columns filter by Space")
}

func TestTileRowsSpaceFilterLeavingNoWindowsIsTheNoEligibleError(t *testing.T) {
	focus, displays, states := spaceFixture(t, nil, true)
	// Drop the focused entry so that nothing enumerated is on screen.
	focus.allWindows = focus.allWindows[1:]
	err := runSpaceGrid("tile-rows", focus, displays)
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "found no eligible windows"), "error %v; want the no-eligible-windows error", err)
	for _, key := range []string{"a", "b", "c"} {
		assert.Equalf(t, 0, states[key].applyCalls, "%s placed although the Space filter dropped it", key)
		if states[key].closed != 1 {
			assert.Failf(t, "test failure", "%s closed %d times; want once", key, states[key].closed)
		}
	}
}
