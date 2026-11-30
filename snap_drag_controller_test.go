package main

import (
	"errors"
	"github.com/amammay/gowindowmanager/internal/snapdrag"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSnapControllerSyncStartsStopsWithoutRestarting(t *testing.T) {
	tap := &fakeSnapTap{}
	c, _ := newSnapTestController(t, tap, singleScreenBackend(), nil)
	on := snapSettings(nil)
	{
		err := c.Sync(on)
		require.NoError(t, err)
	}
	{
		err := c.Sync(on)
		require.NoError(t, err)
	}
	if tap.starts != 1 || !c.started {
		require.FailNowf(t, "test failure", "starts = %d started %v; a repeated sync must not restart the tap", tap.starts, c.started)
	}
	off := snapSettings(func(s *SettingsSnapshot) { s.WindowSnapping = false })
	{
		err := c.Sync(off)
		require.NoError(t, err)
	}
	if tap.stops != 1 || c.started {
		require.FailNowf(t, "test failure", "stops = %d started %v; turning snapping off stops the tap", tap.stops, c.started)
	}
	if err := c.Sync(off); err != nil || tap.stops != 1 {
		require.FailNowf(t, "test failure", "a second stop must not call the tap again, stops = %d err %v", tap.stops, err)
	}
}

func TestSnapControllerDeliversAnimationMouseDownWithSnappingOff(t *testing.T) {
	tap := &fakeSnapTap{}
	c, _ := newSnapTestController(t, tap, singleScreenBackend(), nil)
	downs := 0
	c.onMouseDown = func(float64) { downs++ }
	settings := snapSettings(func(s *SettingsSnapshot) {
		s.WindowSnapping = false
		s.ExperimentalWindowAnimations = true
		s.MissionControlDragging = false
	})
	{
		err := c.Sync(settings)
		require.NoError(t, err)
	}
	tap.events = []snapdrag.Event{{Kind: snapdrag.KindDown}}
	c.Poll()
	if tap.starts != 1 || tap.lastStart.Filter || downs != 1 || tap.hits != 0 {
		require.FailNowf(t, "test failure", "starts=%d filter=%v downs=%d drag lookups=%d", tap.starts, tap.lastStart.Filter, downs, tap.hits)
	}
	settings.ExperimentalWindowAnimations = false
	if err := c.Sync(settings); err != nil || tap.stops != 1 {
		require.FailNowf(t, "test failure", "disabling animation: stops=%d err=%v", tap.stops, err)
	}
}

func TestSnapControllerStartFailureLeavesTapStopped(t *testing.T) {
	tap := &fakeSnapTap{startErr: errors.New("no input monitoring")}
	c, _ := newSnapTestController(t, tap, singleScreenBackend(), nil)
	{
		err := c.Sync(snapSettings(nil))
		require.Error(t, err, "a start failure must be returned")
	}
	require.False(t, c.started, "a failed start must leave the tap stopped")
	c.Poll()
	require.Equal(t, 0, tap.hits, "a stopped controller must not read events")
}

func TestSnapControllerObtainWindowOnClickSyncsLookup(t *testing.T) {
	run := func(obtain bool) int {
		st := &fakeWindowState{id: "w", frame: Rect{100, 100, 400, 300}}
		tap := &fakeSnapTap{ids: map[string]uint32{"w": 1}, hit: &fakeWindow{state: st, snapshot: st.frame}}
		c, s := newSnapTestController(t, tap, singleScreenBackend(st), nil)
		defer s.Close()
		{
			err := c.Sync(snapSettings(func(x *SettingsSnapshot) { x.ObtainWindowOnClick = obtain }))
			require.NoError(t, err)
		}
		tap.events = []snapdrag.Event{dragDown(300, 250, 1)}
		c.Poll()
		return tap.hits
	}
	{
		hits := run(true)
		require.Equalf(t, 1, hits, "with obtainWindowOnClick, the mouse-down looks up the window, hits = %d", hits)
	}
	{
		hits := run(false)
		require.Equalf(t, 0, hits, "without obtainWindowOnClick, the mouse-down makes no lookup, hits = %d", hits)
	}
}

func TestSnapControllerHapticCallsNative(t *testing.T) {
	st := &fakeWindowState{id: "w", frame: Rect{100, 100, 400, 300}}
	tap := &fakeSnapTap{ids: map[string]uint32{"w": 1}, hit: &fakeWindow{state: st, snapshot: st.frame}}
	c, s := newSnapTestController(t, tap, singleScreenBackend(st), nil)
	defer s.Close()
	calls := 0
	c.haptic = func() { calls++ }
	c.Haptic()
	require.Equalf(t, 1, calls, "haptic calls = %d, want 1", calls)
	c.haptic = nil
	c.Haptic() // no native call configured: must not panic
}
