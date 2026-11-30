package main

import (
	"github.com/amammay/gowindowmanager/internal/snapdrag"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSnapDragWindowIDRetryCapAndThrottle(t *testing.T) {
	f := newDragFixture(previewOnly)
	f.native.under = nil
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")

	// Each drag is a lookup attempt, subject to the 0.1 s interval.
	f.send(dragDragged(300, 160, 1.00))
	f.expect(t, "lookup 150,110 eid=0")
	f.send(dragDragged(300, 160, 1.05)) // within 0.1 s of the last attempt
	f.expect(t)
	f.send(dragDragged(300, 160, 1.20))
	f.expect(t, "lookup 150,110 eid=0")
	if f.m.windowIdAttempt != 2 {
		require.FailNowf(t, "test failure", "windowIdAttempt = %d, want 2", f.m.windowIdAttempt)
	}

	// Drags 0.2 s apart use up the remaining attempts, and no more are made.
	for i := 0; i < 30; i++ {
		f.send(dragDragged(300, 160, 2.00+0.2*float64(i)))
	}
	lookups := 0
	for _, c := range f.rec.calls {
		if strings.HasPrefix(c, "lookup") {
			lookups++
		}
	}
	f.rec.calls = nil
	require.Equalf(t, 18, lookups, "lookups in the capped run = %d, want 18", lookups)
	if f.m.windowIdAttempt != snapdrag.WindowIDAttemptLimit {
		require.FailNowf(t, "test failure", "windowIdAttempt = %d, want %d", f.m.windowIdAttempt, snapdrag.WindowIDAttemptLimit)
	}
	f.send(dragDragged(300, 160, 9.00))
	f.expect(t)
}

func TestSnapDragWindowIDRetryFindsLateWindow(t *testing.T) {
	f := newDragFixture(previewOnly)
	f.native.under = nil
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")
	f.send(dragDragged(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")

	// The window is found on the retry. Its frame has not moved yet, so the
	// first drag only starts tracking.
	f.native.under = f.win
	f.send(dragDragged(150, 110, 1.20))
	f.expect(t, "lookup 150,110 eid=0")
	if f.m.windowId == nil || *f.m.windowId != 7 {
		require.FailNowf(t, "test failure", "windowId = %v, want 7", f.m.windowId)
	}

	f.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	f.send(dragDragged(520, 160, 1.40))
	f.expect(t, "resolve 520,160 prior=none", "show rightHalf")
}

func TestSnapDragCanSnapModifiers(t *testing.T) {
	const cmd = uint64(0x100000)
	const opt = uint64(0x80000)
	ev := func(mods uint64) snapdrag.Event { return snapdrag.Event{Modifiers: mods} }

	none := newSnapDragMachine(snapdrag.Config{}, snapDragDeps{})
	require.Falsef(t, !none.canSnap(ev(0)) || !none.canSnap(ev(cmd|opt)), "no required modifiers should allow any event")

	cmdOnly := newSnapDragMachine(snapdrag.Config{SnapModifiers: cmd}, snapDragDeps{})
	require.Falsef(t, !cmdOnly.canSnap(ev(cmd)) || !cmdOnly.canSnap(ev(cmd|0x1)), "bits outside the device-independent mask should be ignored")
	require.Falsef(t, cmdOnly.canSnap(ev(0)) || cmdOnly.canSnap(ev(cmd|opt)), "a missing or extra modifier should prevent snapping")
}

func TestSnapDragConfigFrom(t *testing.T) {
	cfg := snapDragConfigFrom(SettingsSnapshot{SnapModifiers: 0x100000, UnsnapRestore: true, UnsnapRestoreFromSizeChange: false})
	require.Falsef(t, cfg.SnapModifiers != 0x100000 || !cfg.UnsnapRestore || cfg.UnsnapRestoreFromSizeChange, "config = %+v", cfg)
	require.Falsef(t, cfg.ObtainWindowOnClick || cfg.HapticFeedbackOnSnap, "zero settings must leave the lookup and haptic fields false: %+v", cfg)
	def := snapDragConfigFrom(DefaultSettings())
	require.Falsef(t, !def.ObtainWindowOnClick || def.HapticFeedbackOnSnap, "defaults = %+v; obtainWindowOnClick is on and hapticFeedbackOnSnap is off", def)
	on := snapDragConfigFrom(SettingsSnapshot{ObtainWindowOnClick: false, HapticFeedbackOnSnap: true})
	require.Falsef(t, on.ObtainWindowOnClick || !on.HapticFeedbackOnSnap, "config = %+v", on)
	{
		got := snapDragConfigFrom(SettingsSnapshot{SnapModifiers: -5}).SnapModifiers
		require.Equalf(t, uint64(0), got, "negative snap modifiers = %d, want 0", got)
	}
}

func TestSnapDragObtainWindowOnClickOffLooksUpOnFirstDrag(t *testing.T) {
	cfg := previewOnly
	cfg.ObtainWindowOnClick = false
	f := newDragFixture(cfg)
	f.send(dragDown(150, 110, 1.00))
	f.expect(t) // no lookup on mouse-down
	require.Falsef(t, f.m.windowElement != nil || f.m.windowId != nil, "mouse-down with the lookup off must not hold a window")

	// The first drag makes the lookup at the mouse-down location, through the
	// retry path. The window has not moved yet, so the drag is not a move.
	f.send(dragDragged(150, 110, 1.02))
	f.expect(t, "lookup 150,110 eid=0")
	if f.m.windowId == nil || *f.m.windowId != 7 {
		require.FailNowf(t, "test failure", "window ID after the first drag = %v, want 7", f.m.windowId)
	}

	f.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 1.04))
	f.expect(t, "resolve 300,160 prior=none")
}

func TestSnapDragObtainWindowOnClickOnLooksUpOnDown(t *testing.T) {
	f := newDragFixture(previewOnly)
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")
	if f.m.windowId == nil || *f.m.windowId != 7 {
		require.FailNowf(t, "test failure", "window ID after mouse-down = %v, want 7", f.m.windowId)
	}
}

func TestSnapDragHapticOnNewZoneEntryOnly(t *testing.T) {
	cfg := previewOnly
	cfg.HapticFeedbackOnSnap = true
	f := newDragFixture(cfg)
	f.m.sink = hapticDragSink{&fakeDragSink{rec: f.rec}}
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")
	f.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 1.02))
	f.expect(t, "resolve 300,160 prior=none")

	// Entering a zone plays one haptic before the preview is shown.
	f.send(dragDragged(520, 160, 1.04))
	f.expect(t, "resolve 520,160 prior=none", "haptic", "show rightHalf")

	// Moving within the same zone plays nothing.
	f.send(dragDragged(530, 165, 1.06))
	f.send(dragDragged(600, 170, 1.08))
	f.expect(t, "resolve 530,165 prior=rightHalf", "resolve 600,170 prior=rightHalf")

	// Leaving the zone hides the preview without a haptic.
	f.send(dragDragged(300, 170, 1.10))
	f.expect(t, "resolve 300,170 prior=rightHalf", "hide")

	// Re-entering the zone is a new entry, and a switch to another zone is one too.
	f.send(dragDragged(520, 180, 1.12))
	f.expect(t, "resolve 520,180 prior=none", "haptic", "show rightHalf")
	f.send(dragDragged(300, 5, 1.14))
	f.expect(t, "resolve 300,5 prior=rightHalf", "haptic", "show maximize")
}

func TestSnapDragHapticOffOrWithoutSinkMethodIsSilent(t *testing.T) {
	// Off: the sink offers the method, but the setting is off.
	f := newDragFixture(previewOnly)
	f.m.sink = hapticDragSink{&fakeDragSink{rec: f.rec}}
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")
	f.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 1.02))
	f.expect(t, "resolve 300,160 prior=none")
	f.send(dragDragged(520, 160, 1.04))
	f.expect(t, "resolve 520,160 prior=none", "show rightHalf")

	// On, with a sink that has no haptic method: the zone still shows, with no call.
	cfg := previewOnly
	cfg.HapticFeedbackOnSnap = true
	g := newDragFixture(cfg)
	g.send(dragDown(150, 110, 1.00))
	g.expect(t, "lookup 150,110 eid=0")
	g.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	g.send(dragDragged(300, 160, 1.02))
	g.expect(t, "resolve 300,160 prior=none")
	g.send(dragDragged(520, 160, 1.04))
	g.expect(t, "resolve 520,160 prior=none", "show rightHalf")
}

func TestSnapDragReleaseIntoZoneFinishesMotion(t *testing.T) {
	f := newDragFixture(previewOnly)
	finished := 0
	f.m.finishMotion = func() { finished++ }
	f.send(dragDown(150, 110, 1.00))
	f.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 1.02))
	f.send(dragDragged(520, 160, 1.04))
	require.Equalf(t, 0, finished, "finish during the drag = %d, want 0", finished)
	f.send(dragUp(520, 180, 1.16))
	require.Equalf(t, 1, finished, "finish at a release into a zone = %d, want 1", finished)
}

func TestSnapDragReleaseWithoutZoneDoesNotFinishMotion(t *testing.T) {
	f := newDragFixture(previewOnly)
	finished := 0
	f.m.finishMotion = func() { finished++ }
	f.send(dragDown(150, 110, 1.00))
	f.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 1.02))
	f.send(dragUp(300, 160, 1.04))
	require.Equalf(t, 0, finished, "finish without a zone = %d, want 0", finished)
}
