package main

import (
	"context"
	"testing"
	"time"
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
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if last.applyCalls != 1 {
		t.Fatalf("applyCalls = %d, want one immediate write", last.applyCalls)
	}
	if want := (Rect{0, 0, 500, 800}); !sameFrame(r.ax.frame, want) {
		t.Fatalf("window at %+v, want %+v", r.ax.frame, want)
	}
	if r.animator.busy() {
		t.Fatal("a placement with animation off started a motion")
	}
}

func TestPlacementGlidesWhenAnimationIsOn(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	var last *animTestWindow
	s := animSession(t, r, func() *animTestWindow { last = r.window(7); return last }, singleDisplay, true)
	defer s.Close()
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if last.applyCalls != 0 {
		t.Fatalf("animated placement wrote at once: applyCalls=%d", last.applyCalls)
	}
	if !r.animator.busy() {
		t.Fatal("animated placement did not start a motion")
	}
	if got, ok := r.animator.LogicalFrame(last); !ok || !sameFrame(got, Rect{0, 0, 500, 800}) {
		t.Fatalf("logical frame = %+v (%v), want the left half", got, ok)
	}
	// History records the destination, not the origin, as the window's frame.
	if len(s.states) != 1 || !sameFrame(s.states[0].lastFrame, Rect{0, 0, 500, 800}) {
		t.Fatalf("history lastFrame not the destination: %+v", s.states)
	}
	r.settle(t)
	if !animSameRect(r.ax.frame, Rect{0, 0, 500, 800}) {
		t.Fatalf("window ended at %+v", r.ax.frame)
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
			if err := snap.Sync(settings); err != nil {
				t.Fatal(err)
			}
			defer snap.Stop()

			click := func() {
				t.Helper()
				tap.events = []snapDragEvent{{Kind: snapDragDown, Timestamp: r.clock.now}}
				r.clock.now += 0.01
				if err := source.run(s, r.window(7)); err != nil {
					t.Fatal(err)
				}
				// The shared tap is drained after the action source in the listener.
				snap.Poll()
			}

			click()
			r.tick()
			window := r.window(7)
			maximized, ok := r.animator.LogicalFrame(window)
			if !ok || sameFrame(window.Frame(), maximized) {
				t.Fatalf("expected a window still moving to maximize: actual %+v, destination %+v (%t)", window.Frame(), maximized, ok)
			}
			click()
			if got, ok := r.animator.LogicalFrame(r.window(7)); !ok || !sameFrame(got, original) {
				t.Fatalf("repeat destination = %+v (%t), want original %+v", got, ok, original)
			}
			r.settle(t)
			if !sameFrame(r.ax.frame, original) {
				t.Fatalf("restored frame = %+v, want %+v", r.ax.frame, original)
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
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if len(warning.shows) != 0 {
		t.Fatalf("warning before settlement: %v", warning.shows)
	}
	r.settle(t)
	if len(warning.shows) != 1 || warning.shows[0] != singleDisplay[0].Visible {
		t.Fatalf("warning after settlement = %v, want one notice on the destination display", warning.shows)
	}
	if r.ax.frame.Width != 600 || !sameFrame(s.states[0].lastFrame, r.ax.frame) {
		t.Fatalf("settled frame = %+v, recorded frame = %+v", r.ax.frame, s.states[0].lastFrame)
	}
	if err := s.Perform("maximize"); err != nil {
		t.Fatal(err)
	}
	if got := s.states[0].restoreFrame; !sameFrame(got, original) {
		t.Fatalf("restore frame = %+v, want %+v", got, original)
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
		if err := s.Perform("left-half"); err != nil {
			t.Fatal(err)
		}
		r.animator.Cancel()
		r.tick()
		if len(warning.shows) != 0 {
			t.Fatalf("warning after cancellation: %v", warning.shows)
		}
	})

	t.Run("a newer action on another window", func(t *testing.T) {
		r := newAnimRig(Rect{100, 100, 650, 200}, true)
		r.ax.minimumWidth = 600
		s := animSession(t, r, func() *animTestWindow { return r.window(7) }, singleDisplay, true)
		defer s.Close()
		warning := &sizeWarningFake{}
		s.sizeWarning, s.showSizeWarning = warning, true
		if err := s.Perform("left-half"); err != nil {
			t.Fatal(err)
		}

		other := newAnimRig(Rect{100, 100, 250, 200}, true).window(8)
		other.fixedSize = true
		if err := s.performWindow(other, "center", nil, "", coopSourceKeyboardShortcut); err != nil {
			t.Fatal(err)
		}
		if !r.animator.busy() {
			t.Fatal("the earlier animation must still be running")
		}
		r.settle(t)
		if len(warning.shows) != 0 {
			t.Fatalf("warning from an earlier action: %v", warning.shows)
		}
		if r.ax.frame.Width != 600 || !sameFrame(s.states[0].lastFrame, r.ax.frame) {
			t.Fatalf("settled frame = %+v, recorded frame = %+v", r.ax.frame, s.states[0].lastFrame)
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
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	r.tick()
	fixed = true
	if err := s.Perform("right-half"); err != nil {
		t.Fatal(err)
	}
	r.tick()
	if r.animator.busy() || !sameFrame(r.ax.frame, Rect{500, 0, 500, 800}) {
		t.Fatalf("obsolete motion survived immediate placement: frame=%+v busy=%v", r.ax.frame, r.animator.busy())
	}
}

func TestAnimatedPlacementUsesTheGappedTarget(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	var last *animTestWindow
	s := animSession(t, r, func() *animTestWindow { last = r.window(7); return last }, singleDisplay, true)
	defer s.Close()
	s.gapSize = 10
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	gapped := s.states[0].lastFrame
	if gapped.X != 10 || gapped.Y != 10 || gapped.Width >= 500 {
		t.Fatalf("animated target %+v is not the gapped left half", gapped)
	}
	if got, _ := r.animator.LogicalFrame(last); !sameFrame(got, gapped) {
		t.Fatalf("animated to %+v, history recorded %+v", got, gapped)
	}
}

func TestFixedSizeWindowIsPlacedAtOnce(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	var last *animTestWindow
	s := animSession(t, r, func() *animTestWindow { last = r.window(7); last.fixedSize = true; return last }, singleDisplay, true)
	defer s.Close()
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if last.applyCalls != 1 || r.animator.busy() {
		t.Fatalf("fixed-size window: applyCalls=%d busy=%v", last.applyCalls, r.animator.busy())
	}
}

func TestCooperativeResizeTurnsAnimationOff(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	var last *animTestWindow
	s := animSession(t, r, func() *animTestWindow { last = r.window(7); return last }, singleDisplay, true)
	defer s.Close()
	s.cooperativeCornerResize = true
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if last.applyCalls != 1 || r.animator.busy() {
		t.Fatalf("cooperative resize animated: applyCalls=%d busy=%v", last.applyCalls, r.animator.busy())
	}
}

func TestAccessibilityGateTurnsAnimationOff(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	var last *animTestWindow
	s := animSession(t, r, func() *animTestWindow { last = r.window(7); return last }, singleDisplay, true)
	defer s.Close()
	s.animationAccessibility = func() bool { return true }
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if last.applyCalls != 1 || r.animator.busy() {
		t.Fatalf("reduced motion animated: applyCalls=%d busy=%v", last.applyCalls, r.animator.busy())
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
	if err := s.Perform("next-display"); err != nil {
		t.Fatal(err)
	}
	if last.applyCalls != 1 || r.animator.busy() {
		t.Fatalf("cross-display move animated: applyCalls=%d busy=%v frame=%+v", last.applyCalls, r.animator.busy(), r.ax.frame)
	}
	if r.ax.frame.X < 1000 {
		t.Fatalf("window did not move to the next display: %+v", r.ax.frame)
	}
}

func TestSecondActionRetargetsUsingTheLogicalFrame(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	var last *animTestWindow
	s := animSession(t, r, func() *animTestWindow { last = r.window(7); return last }, singleDisplay, true)
	defer s.Close()
	original := r.ax.frame
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	element := r.animator.element
	for i := 0; i < 3; i++ {
		r.tick()
	}
	// The window is still in flight. The second action reads the destination, not the
	// intermediate frame, so it is not taken for a move the user made.
	if err := s.Perform("right-half"); err != nil {
		t.Fatal(err)
	}
	if r.animator.element != element {
		t.Fatal("the second action did not retarget the running motion")
	}
	if got, ok := r.animator.LogicalFrame(last); !ok || !sameFrame(got, Rect{500, 0, 500, 800}) {
		t.Fatalf("retargeted destination = %+v (%v), want the right half", got, ok)
	}
	if len(s.states) != 1 {
		t.Fatalf("states = %d, want one tracked window", len(s.states))
	}
	if !sameFrame(s.states[0].restoreFrame, original) {
		t.Fatalf("restore frame = %+v, want the frame before the first action %+v", s.states[0].restoreFrame, original)
	}
	r.settle(t)
	if !animSameRect(r.ax.frame, Rect{500, 0, 500, 800}) {
		t.Fatalf("window ended at %+v, want the right half", r.ax.frame)
	}
}

func TestFrameOfReadsTheDestinationWhileMoving(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	s := animSession(t, r, func() *animTestWindow { return r.window(7) }, singleDisplay, true)
	defer s.Close()
	w := r.window(7)
	if got := s.frameOf(w); !sameFrame(got, Rect{100, 100, 200, 200}) {
		t.Fatalf("idle frameOf = %+v", got)
	}
	r.animator.Animate(w, winAnimAnimateRequest{To: Rect{300, 300, 100, 100}})
	r.tick()
	if got := s.frameOf(r.window(7)); !sameFrame(got, Rect{300, 300, 100, 100}) {
		t.Fatalf("frameOf while moving = %+v, want the destination", got)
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
	if s.animator != r.animator || s.animationAccessibility == nil {
		t.Fatal("UpdateSettings dropped the animator or its accessibility gate")
	}
	if s.experimentalWindowAnimations || s.animationEnabled() {
		t.Fatal("UpdateSettings did not apply the disabled setting")
	}
	if len(s.directAnimationNativeResizeApps) != 1 || s.directAnimationNativeResizeApps[0] != "com.example.resizer" {
		t.Fatalf("native resize apps = %v", s.directAnimationNativeResizeApps)
	}
}

func TestListenerWaitShortensOnlyWhileAnimating(t *testing.T) {
	if got := listenerWait(nil); got != 100*time.Millisecond {
		t.Fatalf("no wake: wait %v, want 100ms", got)
	}
	if got := listenerWait(func() (time.Duration, bool) { return 0, false }); got != 100*time.Millisecond {
		t.Fatalf("idle wake: wait %v, want 100ms", got)
	}
	frame := time.Second / 60
	if got := listenerWait(func() (time.Duration, bool) { return frame, true }); got != frame {
		t.Fatalf("animating wake: wait %v, want one frame %v", got, frame)
	}
	if got := listenerWait(func() (time.Duration, bool) { return 500 * time.Millisecond, true }); got != 100*time.Millisecond {
		t.Fatalf("long wake: wait %v, want the 100ms cap", got)
	}
	if got := listenerWait(func() (time.Duration, bool) { return 0, true }); got != time.Millisecond {
		t.Fatalf("due wake: wait %v, want 1ms", got)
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
	if err := runListenerWithWake(ctx, source, func(Shortcut) error { return nil }, func(error) {}, nil, wake); err != nil {
		t.Fatal(err)
	}
	if len(source.waits) != 3 || source.waits[0] != frame || source.waits[1] != frame || source.waits[2] != 100*time.Millisecond {
		t.Fatalf("waits = %v, want a frame while animating and 100ms once idle", source.waits)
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
			r.animator.displayFrames = func() []Rect { return displayFrames(displays) }
			if tc.serverUnread {
				r.animator.serverFrame = nil
			}
			s := animSession(t, r, func() *animTestWindow { return r.window(7) }, displays, true)
			defer s.Close()
			action, target := "next-display", Rect{1100, 100, 200, 200}
			if tc.serverUnread {
				action, target = "left-half", Rect{0, 0, 500, 800}
			}
			if err := s.performWindow(r.window(7), action, nil, "", coopSourceDragToSnap); err != nil {
				t.Fatal(err)
			}
			if !r.animator.busy() {
				t.Fatal("released snap did not wait for the window frame")
			}
			if tc.cancel {
				r.animator.MouseDown(r.clock.now)
				target = original
			}
			r.settle(t)
			if !sameFrame(r.ax.frame, target) {
				t.Fatalf("window settled at %+v, want %+v", r.ax.frame, target)
			}
		})
	}
}
