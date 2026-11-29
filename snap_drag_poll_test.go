package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSnapCoalesceKeepsLastDraggedOfEachRun(t *testing.T) {
	events := []snapDragEvent{
		{Kind: snapDragDragged, Timestamp: 1},
		{Kind: snapDragDragged, Timestamp: 2},
		{Kind: snapDragDragged, Timestamp: 3, Modifiers: 0x100000},
		{Kind: snapDragUp, Timestamp: 4},
		{Kind: snapDragDragged, Timestamp: 5},
		{Kind: snapDragKeyDown, Timestamp: 6},
		{Kind: snapDragDragged, Timestamp: 7},
		{Kind: snapDragDragged, Timestamp: 8},
	}
	got := coalesceSnapDragEvents(events)
	want := []struct {
		kind snapDragEventKind
		ts   float64
	}{{snapDragDragged, 3}, {snapDragUp, 4}, {snapDragDragged, 5}, {snapDragKeyDown, 6}, {snapDragDragged, 8}}
	require.Lenf(t, got, len(want), "coalesced to %d events, want %d: %+v", len(got), len(want), got)
	for i, w := range want {
		if got[i].Kind != w.kind || got[i].Timestamp != w.ts {
			require.FailNowf(t, "test failure", "event %d = kind %d at %g, want kind %d at %g", i, got[i].Kind, got[i].Timestamp, w.kind, w.ts)
		}
	}
	if got[0].Modifiers != 0x100000 {
		require.FailNowf(t, "test failure", "the last event of a run must keep its modifiers, got %#x", got[0].Modifiers)
	}
	require.Len(t, coalesceSnapDragEvents(nil), 0, "no events must coalesce to none")
}

func TestSnapControllerDisabledFrontmostDropsEventsAndResets(t *testing.T) {
	run := func(ignore bool) int {
		st := &fakeWindowState{id: "w", frame: Rect{100, 100, 400, 300}}
		tap := &fakeSnapTap{ids: map[string]uint32{"w": 1}, hit: &fakeWindow{state: st, snapshot: st.frame}}
		frontmost := func() (string, bool) { return "com.example.game", true }
		c, s := newSnapTestController(t, tap, singleScreenBackend(st), frontmost)
		defer s.Close()
		s.disabledApps = []string{"com.example.game"}
		{
			err := c.Sync(snapSettings(func(x *SettingsSnapshot) { x.IgnoreDragSnapToo = ignore }))
			require.NoError(t, err)
		}
		tap.events = []snapDragEvent{dragDown(300, 250, 1)}
		c.Poll()
		return tap.hits
	}
	{
		hits := run(true)
		require.Equalf(t, 0, hits, "with ignoreDragSnapToo, a disabled frontmost app must not reach the window lookup, hits = %d", hits)
	}
	{
		hits := run(false)
		require.Equalf(t, 1, hits, "without ignoreDragSnapToo, the event is handled, hits = %d", hits)
	}
}

func TestSnapControllerResetDropsGestureAndIgnoresUntilDown(t *testing.T) {
	st := &fakeWindowState{id: "w", frame: Rect{100, 100, 400, 300}}
	tap := &fakeSnapTap{ids: map[string]uint32{"w": 1}, hit: &fakeWindow{state: st, snapshot: st.frame}}
	apps := "com.example.plain"
	c, s := newSnapTestController(t, tap, singleScreenBackend(st), func() (string, bool) { return apps, true })
	defer s.Close()
	s.disabledApps = []string{"com.example.game"}
	{
		err := c.Sync(snapSettings(func(x *SettingsSnapshot) { x.IgnoreDragSnapToo = true }))
		require.NoError(t, err)
	}
	tap.events = []snapDragEvent{dragDown(300, 250, 1)}
	c.Poll()
	require.True(t, (c.machine.windowElement) != (nil), "the down event must start a gesture")
	apps = "com.example.game"
	tap.events = []snapDragEvent{dragDragged(310, 260, 1.1)}
	c.Poll()
	require.False(t, c.machine.windowElement != nil || len(c.live) != 0, "suspension must reset the gesture and release its window")
	if st.closed != 1 {
		require.FailNowf(t, "test failure", "closed = %d, want the reset window closed once", st.closed)
	}
	apps = "com.example.plain"
	// A drag without a down after the reset does not start a lookup.
	tap.events = []snapDragEvent{dragDragged(320, 270, 1.2)}
	c.Poll()
	if tap.hits != 1 {
		require.FailNowf(t, "test failure", "hits = %d; a drag after a reset must not look up a window", tap.hits)
	}
}

// suppressedFor reports the controller's suppression for a frontmost application
// with the given identifier, the disabledApps list above and the settings.
func suppressedFor(t *testing.T, ignore bool, ids []string, bundleID string, available bool) bool {
	t.Helper()
	st := &fakeWindowState{id: "w", frame: Rect{100, 100, 400, 300}}
	tap := &fakeSnapTap{ids: map[string]uint32{"w": 1}, hit: &fakeWindow{state: st, snapshot: st.frame}}
	c, s := newSnapTestController(t, tap, singleScreenBackend(st), func() (string, bool) { return bundleID, available })
	defer s.Close()
	s.disabledApps = []string{"com.example.game", "com.install4j.installer"}
	{
		err := c.Sync(snapSettings(func(x *SettingsSnapshot) {
			x.IgnoreDragSnapToo = ignore
			x.FullIgnoreBundleIds = ids
		}))
		require.NoError(t, err)
	}
	return c.suppressed()
}

func TestSnapControllerFullIgnoreBundleIdsMatrix(t *testing.T) {
	defaults := defaultFullIgnoreBundleIds()
	cases := []struct {
		name      string
		ignore    bool
		ids       []string
		bundleID  string
		available bool
		want      bool
	}{
		{"ignore on, disabled app", true, defaults, "com.example.game", true, true},
		{"ignore on, enabled app", true, defaults, "com.example.editor", true, false},
		{"ignore on, unavailable identity", true, defaults, "", false, false},
		{"ignore off, disabled app on the full list", false, defaults, "com.install4j.installer", true, true},
		{"ignore off, disabled app not on the full list", false, defaults, "com.example.game", true, false},
		{"ignore off, full-list app not in disabledApps", false, defaults, "com.adobe.illustrator", true, false},
		{"ignore off, empty full list", false, []string{}, "com.install4j.installer", true, false},
		{"ignore off, shorter prefix", false, []string{"com.install"}, "com.install4j.installer", true, true},
		{"ignore off, other prefix", false, []string{"com.other"}, "com.install4j.installer", true, false},
		{"ignore off, prefix is not a substring", false, []string{"install4j"}, "com.install4j.installer", true, false},
		{"ignore off, unavailable identity", false, defaults, "com.install4j.installer", false, false},
		{"ignore off, prefix of a disabled app", false, []string{"com.example"}, "com.example.game", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			{
				got := suppressedFor(t, tc.ignore, tc.ids, tc.bundleID, tc.available)
				require.Equalf(t, tc.want, got, "suppressed = %v, want %v", got, tc.want)
			}
		})
	}
}

// gateController is a controller on the displays, with the focused window
// reported as fullScreen at frame. The window is the one under the cursor.
func gateController(t *testing.T, displays []Display, fullScreen bool, frame Rect) (*snapDragController, *actionSession, *fakeSnapTap) {
	t.Helper()
	st := &fakeWindowState{id: "w", frame: dragInitialFrame}
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": st}, displayList: displays}
	tap := &fakeSnapTap{ids: map[string]uint32{"w": 101}, hit: &fakeWindow{state: st, snapshot: st.frame},
		fullScreen: fullScreen, fullFrame: frame}
	c, s := newSnapTestController(t, tap, backend, nil)
	{
		err := c.Sync(snapSettings(nil))
		require.NoError(t, err)
	}
	return c, s, tap
}

func TestSnapControllerFullScreenOnOnlyDisplaySuspendsListening(t *testing.T) {
	displays := oneScreenDisplays()
	c, s, tap := gateController(t, displays, true, displays[0].Frame)
	defer s.Close()
	gesture := []snapDragEvent{dragDown(500, 400, 1), dragDragged(520, 410, 1.02), dragUp(520, 410, 1.04)}
	tap.events = gesture
	c.Poll()
	if tap.hits != 0 || c.machine.windowElement != nil {
		require.FailNowf(t, "test failure", "hits = %d, window held = %v: the batch must be dropped", tap.hits, c.machine.windowElement != nil)
	}
	if tap.fullReads != 1 {
		require.FailNowf(t, "test failure", "fullscreen reads = %d, want one for the batch with a mouse-down", tap.fullReads)
	}
	// A later gesture is dropped the same way while the window stays fullscreen.
	tap.events = gesture
	c.Poll()
	if tap.hits != 0 || tap.fullReads != 2 {
		require.FailNowf(t, "test failure", "hits = %d, reads = %d; the next press must be refreshed and dropped", tap.hits, tap.fullReads)
	}
}

func TestSnapControllerFullScreenOnOneOfTwoDisplaysIgnoresOnlyItsDisplay(t *testing.T) {
	displays := twoScreenDisplays()
	c, s, tap := gateController(t, displays, true, Rect{X: 1100, Y: 100, Width: 300, Height: 300})
	defer s.Close()
	tap.events = []snapDragEvent{dragDown(1500, 400, 1)}
	c.Poll()
	if tap.hits != 0 {
		require.FailNowf(t, "test failure", "a press on the fullscreen display must be ignored, hits = %d", tap.hits)
	}
	tap.events = []snapDragEvent{dragDown(500, 400, 2)}
	c.Poll()
	if tap.hits != 1 || c.machine.windowElement == nil {
		require.FailNowf(t, "test failure", "a press on the other display must be tracked, hits = %d", tap.hits)
	}
	require.False(t, c.machine.fullScreenGate.suspendsListening, "two displays must not suspend listening")
}

func TestSnapControllerNotFullScreenOrReadFailureTracksPress(t *testing.T) {
	displays := oneScreenDisplays()
	t.Run("not fullscreen", func(t *testing.T) {
		c, s, tap := gateController(t, displays, false, Rect{})
		defer s.Close()
		tap.events = []snapDragEvent{dragDown(500, 400, 1)}
		c.Poll()
		if tap.hits != 1 {
			require.FailNowf(t, "test failure", "hits = %d, want the press tracked", tap.hits)
		}
	})
	t.Run("read failure counts as not fullscreen", func(t *testing.T) {
		c, s, tap := gateController(t, displays, true, displays[0].Frame)
		defer s.Close()
		tap.fullFail = true
		tap.events = []snapDragEvent{dragDown(500, 400, 1)}
		c.Poll()
		if tap.hits != 1 {
			require.FailNowf(t, "test failure", "hits = %d, want the press tracked after a failed read", tap.hits)
		}
	})
}

func TestSnapControllerGateReadOnlyForBatchesWithMouseDown(t *testing.T) {
	c, s, tap := gateController(t, oneScreenDisplays(), false, Rect{})
	defer s.Close()
	tap.events = []snapDragEvent{dragKey(10, 1)}
	c.Poll()
	tap.events = []snapDragEvent{dragDragged(10, 10, 2), dragUp(10, 10, 3)}
	c.Poll()
	if tap.fullReads != 0 {
		require.FailNowf(t, "test failure", "reads = %d for batches without a mouse-down, want 0", tap.fullReads)
	}
	tap.events = []snapDragEvent{dragDown(500, 400, 4)}
	c.Poll()
	if tap.fullReads != 1 {
		require.FailNowf(t, "test failure", "reads = %d after a mouse-down, want 1", tap.fullReads)
	}
}

func oneScreenDisplays() []Display {
	return []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}}
}

func twoScreenDisplays() []Display {
	return []Display{
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
	}
}
