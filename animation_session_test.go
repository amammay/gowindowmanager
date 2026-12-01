package main

import (
	"context"
	"github.com/amammay/gowindowmanager/internal/coop"
	"github.com/amammay/gowindowmanager/internal/geometry"
	"github.com/amammay/gowindowmanager/internal/snapdrag"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/amammay/gowindowmanager/internal/winanim"
)

// animSession builds a session over one window and displays, with an animator on the rig's
// clock. The window is opened fresh on every action, as the listener opens the focused one.
func animSession(t *testing.T, r *animRig, win func() *animTestWindow, displays []Display, animated bool) *actionSession {
	t.Helper()
	s := newActionSession(DefaultSettings())
	s.open = func() (historyWindow, error) { return win(), nil }
	s.displays = func() ([]Display, int, error) { return displays, 0, nil }
	s.experimentalWindowAnimations = animated
	s.animator = r.animator
	return s
}

func TestPlacementIsImmediateWhenAnimationIsOff(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, false)
	var last *animTestWindow
	s := animSession(t, r, func() *animTestWindow { last = r.window(7); return last }, singleDisplay, false)
	defer s.Close()
	mustPerform(t, s, "left-half")
	if last.applyCalls != 1 {
		require.FailNowf(t, "test failure", "applyCalls = %d, want one immediate write", last.applyCalls)
	}
	if want := (Rect{0, 0, 500, 800}); !sameFrame(r.ax.frame, want) {
		require.FailNowf(t, "test failure", "window at %+v, want %+v", r.ax.frame, want)
	}
	require.False(t, r.animator.Busy(), "a placement with animation off started a motion")
}

func TestPlacementGlidesWhenAnimationIsOn(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	var last *animTestWindow
	s := animSession(t, r, func() *animTestWindow { last = r.window(7); return last }, singleDisplay, true)
	defer s.Close()
	mustPerform(t, s, "left-half")
	if last.applyCalls != 0 {
		require.FailNowf(t, "test failure", "animated placement wrote at once: applyCalls=%d", last.applyCalls)
	}
	require.True(t, r.animator.Busy(), "animated placement did not start a motion")
	{
		got, ok := logicalFrame(r.animator, last)
		require.True(t, ok, "logical frame unavailable")
		require.Truef(t, sameFrame(got, Rect{0, 0, 500, 800}), "logical frame = %+v, want the left half", got)
	}
	// History records the destination, not the origin, as the window's frame.
	if len(s.states) != 1 || !sameFrame(s.states[0].lastFrame, Rect{0, 0, 500, 800}) {
		require.FailNowf(t, "test failure", "history lastFrame not the destination: %+v", s.states)
	}
	r.settle(t)
	if !animSameRect(r.ax.frame, Rect{0, 0, 500, 800}) {
		require.FailNowf(t, "test failure", "window ended at %+v", r.ax.frame)
	}
}

func TestClickSourcesRestorePendingAnimation(t *testing.T) {
	sources := []struct {
		name string
		run  func(*actionSession, historyWindow) error
	}{
		{"title bar", func(s *actionSession, w historyWindow) error {
			return s.performTitleBarAction(w, "maximize", true)
		}},
		{"green button", (*actionSession).performGreenButtonAction},
	}
	for _, source := range sources {
		t.Run(source.name, func(t *testing.T) {
			original := Rect{100, 100, 200, 200}
			r := newAnimRig(original, true)
			s := animSession(t, r, func() *animTestWindow { return r.window(7) }, singleDisplay, true)
			defer s.Close()

			tap := &fakeSnapTap{}
			snap := newSnapDragController(tap, s, nil, nil)
			snap.onMouseDown = s.animator.MouseDown
			settings := DefaultSettings()
			settings.ExperimentalWindowAnimations = true
			settings.WindowSnapping = false
			noErr(t, snap.Sync(settings))
			defer snap.Stop()

			click := func() {
				t.Helper()
				tap.events = []snapdrag.Event{{Kind: snapdrag.KindDown, Timestamp: r.clock.now}}
				r.clock.now += 0.01
				noErr(t, source.run(s, r.window(7)))
				// The shared tap is drained after the action source in the listener.
				snap.Poll()
			}

			click()
			r.tick()
			window := r.window(7)
			maximized, ok := logicalFrame(r.animator, window)
			if !ok || sameFrame(window.Frame(), maximized) {
				require.FailNowf(t, "test failure", "expected a window still moving to maximize: actual %+v, destination %+v (%t)", window.Frame(), maximized, ok)
			}
			click()
			{
				got, ok := logicalFrame(r.animator, r.window(7))
				require.True(t, ok, "repeat destination unavailable")
				require.Truef(t, sameFrame(got, original), "repeat destination = %+v, want original %+v", got, original)
			}
			r.settle(t)
			if !sameFrame(r.ax.frame, original) {
				require.FailNowf(t, "test failure", "restored frame = %+v, want %+v", r.ax.frame, original)
			}
		})
	}
}

func TestAnimatedConstrainedPlacementPreservesRestoreFrame(t *testing.T) {
	original := Rect{100, 100, 650, 200}
	r := newAnimRig(original, true)
	r.ax.minimumWidth = 600
	s := animSession(t, r, func() *animTestWindow { return r.window(7) }, singleDisplay, true)
	defer s.Close()
	warning := &sizeWarningFake{}
	s.sizeWarning, s.showSizeWarning = warning, true
	mustPerform(t, s, "left-half")
	if len(warning.shows) != 0 {
		require.FailNowf(t, "test failure", "warning before settlement: %v", warning.shows)
	}
	r.settle(t)
	if len(warning.shows) != 1 || warning.shows[0] != singleDisplay[0].Visible {
		require.FailNowf(t, "test failure", "warning after settlement = %v, want one notice on the destination display", warning.shows)
	}
	if r.ax.frame.Width != 600 || !sameFrame(s.states[0].lastFrame, r.ax.frame) {
		require.FailNowf(t, "test failure", "settled frame = %+v, recorded frame = %+v", r.ax.frame, s.states[0].lastFrame)
	}
	mustPerform(t, s, "maximize")
	{
		got := s.states[0].restoreFrame
		require.Truef(t, sameFrame(got, original), "restore frame = %+v, want %+v", got, original)
	}
}

func TestAnimatedSizeWarningSuppressesObsoleteCompletions(t *testing.T) {
	t.Run("cancelled", func(t *testing.T) {
		r := newAnimRig(Rect{100, 100, 650, 200}, true)
		r.ax.minimumWidth = 600
		s := animSession(t, r, func() *animTestWindow { return r.window(7) }, singleDisplay, true)
		defer s.Close()
		warning := &sizeWarningFake{}
		s.sizeWarning, s.showSizeWarning = warning, true
		mustPerform(t, s, "left-half")
		r.animator.Cancel()
		r.tick()
		if len(warning.shows) != 0 {
			require.FailNowf(t, "test failure", "warning after cancellation: %v", warning.shows)
		}
	})

	t.Run("a newer action on another window", func(t *testing.T) {
		r := newAnimRig(Rect{100, 100, 650, 200}, true)
		r.ax.minimumWidth = 600
		s := animSession(t, r, func() *animTestWindow { return r.window(7) }, singleDisplay, true)
		defer s.Close()
		warning := &sizeWarningFake{}
		s.sizeWarning, s.showSizeWarning = warning, true
		mustPerform(t, s, "left-half")

		other := newAnimRig(Rect{100, 100, 250, 200}, true).window(8)
		other.fixedSize = true
		noErr(t, s.performWindow(other, "center", nil, "", coop.SourceKeyboardShortcut))
		require.True(t, r.animator.Busy(), "the earlier animation must still be running")
		r.settle(t)
		if len(warning.shows) != 0 {
			require.FailNowf(t, "test failure", "warning from an earlier action: %v", warning.shows)
		}
		if r.ax.frame.Width != 600 || !sameFrame(s.states[0].lastFrame, r.ax.frame) {
			require.FailNowf(t, "test failure", "settled frame = %+v, recorded frame = %+v", r.ax.frame, s.states[0].lastFrame)
		}
	})
}

func TestImmediatePlacementSupersedesActiveAnimation(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	fixed := false
	s := animSession(t, r, func() *animTestWindow {
		w := r.window(7)
		w.fixedSize = fixed
		return w
	}, singleDisplay, true)
	defer s.Close()
	mustPerform(t, s, "left-half")
	r.tick()
	fixed = true
	mustPerform(t, s, "right-half")
	r.tick()
	if r.animator.Busy() || !sameFrame(r.ax.frame, Rect{500, 0, 500, 800}) {
		require.FailNowf(t, "test failure", "obsolete motion survived immediate placement: frame=%+v busy=%v", r.ax.frame, r.animator.Busy())
	}
}

func TestAnimatedPlacementUsesTheGappedTarget(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	var last *animTestWindow
	s := animSession(t, r, func() *animTestWindow { last = r.window(7); return last }, singleDisplay, true)
	defer s.Close()
	s.gapSize = 10
	mustPerform(t, s, "left-half")
	gapped := s.states[0].lastFrame
	require.Equal(t, 10.0, gapped.X)
	require.Equal(t, 10.0, gapped.Y)
	require.Less(t, gapped.Width, 500.0, "animated target %+v is not the gapped left half", gapped)
	{
		got, _ := logicalFrame(r.animator, last)
		require.Truef(t, sameFrame(got, gapped), "animated to %+v, history recorded %+v", got, gapped)
	}
}

func TestFixedSizeWindowIsPlacedAtOnce(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	var last *animTestWindow
	s := animSession(t, r, func() *animTestWindow { last = r.window(7); last.fixedSize = true; return last }, singleDisplay, true)
	defer s.Close()
	mustPerform(t, s, "left-half")
	if last.applyCalls != 1 || r.animator.Busy() {
		require.FailNowf(t, "test failure", "fixed-size window: applyCalls=%d busy=%v", last.applyCalls, r.animator.Busy())
	}
}

func TestCooperativeResizeTurnsAnimationOff(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	var last *animTestWindow
	s := animSession(t, r, func() *animTestWindow { last = r.window(7); return last }, singleDisplay, true)
	defer s.Close()
	s.cooperativeCornerResize = true
	mustPerform(t, s, "left-half")
	if last.applyCalls != 1 || r.animator.Busy() {
		require.FailNowf(t, "test failure", "cooperative resize animated: applyCalls=%d busy=%v", last.applyCalls, r.animator.Busy())
	}
}

func TestAccessibilityGateTurnsAnimationOff(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	var last *animTestWindow
	s := animSession(t, r, func() *animTestWindow { last = r.window(7); return last }, singleDisplay, true)
	defer s.Close()
	s.animationAccessibility = func() bool { return true }
	mustPerform(t, s, "left-half")
	if last.applyCalls != 1 || r.animator.Busy() {
		require.FailNowf(t, "test failure", "reduced motion animated: applyCalls=%d busy=%v", last.applyCalls, r.animator.Busy())
	}
}

func TestCrossDisplayMoveIsPlacedAtOnceExceptForDragToSnap(t *testing.T) {
	twoDisplays := []Display{
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
	}
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	var last *animTestWindow
	s := animSession(t, r, func() *animTestWindow { last = r.window(7); return last }, twoDisplays, true)
	defer s.Close()
	mustPerform(t, s, "next-display")
	if last.applyCalls != 1 || r.animator.Busy() {
		require.FailNowf(t, "test failure", "cross-display move animated: applyCalls=%d busy=%v frame=%+v", last.applyCalls, r.animator.Busy(), r.ax.frame)
	}
	if r.ax.frame.X < 1000 {
		require.FailNowf(t, "test failure", "window did not move to the next display: %+v", r.ax.frame)
	}
}

func TestSecondActionRetargetsUsingTheLogicalFrame(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	var last *animTestWindow
	s := animSession(t, r, func() *animTestWindow { last = r.window(7); return last }, singleDisplay, true)
	defer s.Close()
	original := r.ax.frame
	mustPerform(t, s, "left-half")
	for i := 0; i < 3; i++ {
		r.tick()
	}
	// The window is still in flight. The second action reads the destination, not the
	// intermediate frame, so it is not taken for a move the user made.
	mustPerform(t, s, "right-half")
	{
		got, ok := logicalFrame(r.animator, last)
		require.True(t, ok, "retargeted destination unavailable")
		require.Truef(t, sameFrame(got, Rect{500, 0, 500, 800}), "retargeted destination = %+v, want the right half", got)
	}
	if len(s.states) != 1 {
		require.FailNowf(t, "test failure", "states = %d, want one tracked window", len(s.states))
	}
	if !sameFrame(s.states[0].restoreFrame, original) {
		require.FailNowf(t, "test failure", "restore frame = %+v, want the frame before the first action %+v", s.states[0].restoreFrame, original)
	}
	r.settle(t)
	if !animSameRect(r.ax.frame, Rect{500, 0, 500, 800}) {
		require.FailNowf(t, "test failure", "window ended at %+v, want the right half", r.ax.frame)
	}
}

func TestFrameOfReadsTheDestinationWhileMoving(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	s := animSession(t, r, func() *animTestWindow { return r.window(7) }, singleDisplay, true)
	defer s.Close()
	w := r.window(7)
	{
		got := s.frameOf(w)
		require.Truef(t, sameFrame(got, Rect{100, 100, 200, 200}), "idle frameOf = %+v", got)
	}
	r.animator.Animate(w, winanim.AnimateRequest{To: geometry.Rect{X: 300, Y: 300, Width: 100, Height: 100}})
	r.tick()
	{
		got := s.frameOf(r.window(7))
		require.Truef(t, sameFrame(got, Rect{300, 300, 100, 100}), "frameOf while moving = %+v, want the destination", got)
	}
}

func TestUpdateSettingsKeepsTheAnimatorAndItsSources(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	s := animSession(t, r, func() *animTestWindow { return r.window(7) }, singleDisplay, true)
	defer s.Close()
	s.animationAccessibility = func() bool { return false }
	settings := DefaultSettings()
	settings.ExperimentalWindowAnimations = false
	settings.DirectAnimationNativeResizeApps = []string{"com.example.resizer"}
	s.UpdateSettings(settings)
	require.False(t, s.animator != r.animator || s.animationAccessibility == nil, "UpdateSettings dropped the animator or its accessibility gate")
	require.False(t, s.experimentalWindowAnimations || s.animationEnabled(), "UpdateSettings did not apply the disabled setting")
	if len(s.directAnimationNativeResizeApps) != 1 || s.directAnimationNativeResizeApps[0] != "com.example.resizer" {
		require.FailNowf(t, "test failure", "native resize apps = %v", s.directAnimationNativeResizeApps)
	}
}

func TestListenerWaitShortensOnlyWhileAnimating(t *testing.T) {
	{
		got := listenerWait(nil)
		require.Equalf(t, time.Duration(100*time.Millisecond), got, "no wake: wait %v, want 100ms", got)
	}
	{
		got := listenerWait(func() (time.Duration, bool) { return 0, false })
		require.Equalf(t, time.Duration(100*time.Millisecond), got, "idle wake: wait %v, want 100ms", got)
	}
	frame := time.Second / 60
	{
		got := listenerWait(func() (time.Duration, bool) { return frame, true })
		require.Equalf(t, frame, got, "animating wake: wait %v, want one frame %v", got, frame)
	}
	{
		got := listenerWait(func() (time.Duration, bool) { return 500 * time.Millisecond, true })
		require.Equalf(t, time.Duration(100*time.Millisecond), got, "long wake: wait %v, want the 100ms cap", got)
	}
	{
		got := listenerWait(func() (time.Duration, bool) { return 0, true })
		require.Equalf(t, time.Duration(time.Millisecond), got, "due wake: wait %v, want 1ms", got)
	}
}

// wakeSource records the wait of each loop and stops the loop after stopAfter waits.
type wakeSource struct {
	waits     []time.Duration
	stopAfter int
	cancel    context.CancelFunc
}

func (s *wakeSource) Start() error { return nil }
func (s *wakeSource) Stop() error  { return nil }
func (s *wakeSource) Next(d time.Duration) (Shortcut, error) {
	s.waits = append(s.waits, d)
	if len(s.waits) >= s.stopAfter {
		s.cancel()
	}
	return Shortcut{}, nil
}

func TestListenerLoopUsesTheNextWakeWhileAnimating(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	source := &wakeSource{stopAfter: 3, cancel: cancel}
	calls := 0
	frame := time.Second / 60
	wake := func() (time.Duration, bool) {
		calls++
		if calls <= 2 {
			return frame, true
		}
		return 0, false
	}
	noErr(t, runListener(ctx, source, listenerLoop{action: func(Shortcut) error { return nil }, report: func(error) {}, nextWake: wake}))
	if len(source.waits) != 3 || source.waits[0] != frame || source.waits[1] != frame || source.waits[2] != 100*time.Millisecond {
		require.FailNowf(t, "test failure", "waits = %v, want a frame while animating and 100ms once idle", source.waits)
	}
}

func TestReleasedSnapFallsBackToImmediatePlacement(t *testing.T) {
	displays := []Display{
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
	}
	for _, tc := range []struct {
		name         string
		serverUnread bool
		cancel       bool
	}{
		{name: "cross-display"},
		{name: "unavailable WindowServer frame", serverUnread: true},
		{name: "cancelled release", serverUnread: true, cancel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			original := Rect{100, 100, 200, 200}
			r := newAnimRig(original, true)
			r.displays = func() []geometry.Rect { return displayFrames(displays) }
			r.serverUnread = tc.serverUnread
			s := animSession(t, r, func() *animTestWindow { return r.window(7) }, displays, true)
			defer s.Close()
			action, target := "next-display", Rect{1100, 100, 200, 200}
			if tc.serverUnread {
				action, target = "left-half", Rect{0, 0, 500, 800}
			}
			noErr(t, s.performWindow(r.window(7), action, nil, "", coop.SourceDragToSnap))
			require.True(t, r.animator.Busy(), "released snap did not wait for the window frame")
			if tc.cancel {
				r.animator.MouseDown(r.clock.now)
				target = original
			}
			r.settle(t)
			if !sameFrame(r.ax.frame, target) {
				require.FailNowf(t, "test failure", "window settled at %+v, want %+v", r.ax.frame, target)
			}
		})
	}
}

// TestAnimatableWindowSkipsOwnProcess ports upstream 2.0.5 canAnimate (d3cded5): a
// window of this process is placed immediately, never animated.
func TestAnimatableWindowSkipsOwnProcess(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	s := &actionSession{animator: r.animator, experimentalWindowAnimations: true}
	other := r.window(7)
	{
		_, ok := s.animatableWindow(other)
		require.True(t, ok, "another process's window is not animatable")
	}
	own := r.window(8)
	own.pid = os.Getpid()
	{
		_, ok := s.animatableWindow(own)
		require.False(t, ok, "this process's window is animatable")
	}
}
