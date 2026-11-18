package main

import (
	"math"
	"testing"
)

// twoScreens is a 1000 by 800 display at the origin, and a second one to its right.
func twoScreens() []snapDragScreen {
	return []snapDragScreen{
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
	}
}

func oneScreen() []snapDragScreen { return twoScreens()[:1] }

var restoreTarget = snapDragSize{Width: 800, Height: 600}

// restoreFixture is a machine after a mouse-down on window 7, which is at
// dragInitialFrame. The screens are the displays the restores see.
func restoreFixture(t *testing.T, cfg snapDragConfig, screens []snapDragScreen) *dragFixture {
	t.Helper()
	f := newDragFixture(cfg)
	f.m.screens = func() []snapDragScreen { return screens }
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")
	return f
}

func setPendingRestore(f *dragFixture, origin snapPoint) {
	f.m.nativeSizeRestore = &snapDragNativeSizeRestore{windowID: 7, size: restoreTarget, lastAttemptOrigin: origin}
}

func TestRetryNativeSizeRestoreRules(t *testing.T) {
	cases := []struct {
		name       string
		screens    []snapDragScreen
		frame      Rect
		origin     snapPoint
		cursor     *snapPoint
		clampWidth float64
		want       []string
		pending    bool
	}{
		{
			name:    "origin moved applies the size and clears when achieved",
			screens: oneScreen(), frame: Rect{X: 200, Y: 150, Width: 400, Height: 300},
			origin: snapPoint{X: 100, Y: 100},
			want:   []string{"setframe 200,150,800,600 pos=false"},
		},
		{
			name: "origin unchanged since the last attempt skips", screens: oneScreen(),
			frame: Rect{X: 200, Y: 150, Width: 400, Height: 300}, origin: snapPoint{X: 200, Y: 150},
			pending: true,
		},
		{
			name: "width growth that cannot fit at the origin skips", screens: oneScreen(),
			frame: Rect{X: 300, Y: 150, Width: 400, Height: 300}, origin: snapPoint{X: 100, Y: 100},
			pending: true,
		},
		{
			name: "height growth that cannot fit at the origin skips", screens: oneScreen(),
			frame: Rect{X: 100, Y: 400, Width: 400, Height: 300}, origin: snapPoint{X: 100, Y: 100},
			pending: true,
		},
		{
			// The width is already past the saved one, so only height is checked,
			// and height fits from y 100.
			name: "an axis already larger than requested is not checked", screens: oneScreen(),
			frame: Rect{X: 100, Y: 100, Width: 900, Height: 300}, origin: snapPoint{X: 0, Y: 0},
			want: []string{"setframe 100,100,800,600 pos=false"},
		},
		{
			name: "a size the window cannot reach stays pending", screens: oneScreen(),
			frame: Rect{X: 200, Y: 150, Width: 400, Height: 300}, origin: snapPoint{X: 100, Y: 100},
			clampWidth: 600, want: []string{"setframe 200,150,800,600 pos=false"}, pending: true,
		},
		{
			name: "the cursor's display decides the fit, which passes", screens: twoScreens(),
			frame: Rect{X: 900, Y: 150, Width: 400, Height: 300}, origin: snapPoint{X: 100, Y: 100},
			cursor: &snapPoint{X: 1500, Y: 400},
			want:   []string{"setframe 900,150,800,600 pos=false"},
		},
		{
			name: "the cursor's display decides the fit, which fails", screens: twoScreens(),
			frame: Rect{X: 900, Y: 150, Width: 400, Height: 300}, origin: snapPoint{X: 100, Y: 100},
			cursor: &snapPoint{X: 500, Y: 400}, pending: true,
		},
		{
			name: "no display holds the point, so the fit is not checked", screens: nil,
			frame: Rect{X: 900, Y: 150, Width: 400, Height: 300}, origin: snapPoint{X: 100, Y: 100},
			want: []string{"setframe 900,150,800,600 pos=false"},
		},
		{
			name: "a size already matching clears the record", screens: oneScreen(),
			frame: Rect{X: 200, Y: 150, Width: 800, Height: 600}, origin: snapPoint{X: 100, Y: 100},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := restoreFixture(t, restoreOn, tc.screens)
			f.win.clampWidth = tc.clampWidth
			f.moveTo(tc.frame)
			setPendingRestore(f, tc.origin)
			f.m.retryNativeSizeRestore(tc.cursor)
			f.expect(t, tc.want...)
			if (f.m.nativeSizeRestore != nil) != tc.pending {
				t.Fatalf("pending = %v, want %v", f.m.nativeSizeRestore != nil, tc.pending)
			}
		})
	}
}

func TestRetryNativeSizeRestoreGuards(t *testing.T) {
	t.Run("unsnap restore off", func(t *testing.T) {
		f := restoreFixture(t, previewOnly, oneScreen())
		f.moveTo(Rect{X: 200, Y: 150, Width: 400, Height: 300})
		setPendingRestore(f, snapPoint{X: 100, Y: 100})
		f.m.retryNativeSizeRestore(nil)
		f.expect(t)
		if f.m.nativeSizeRestore == nil {
			t.Fatal("the record must stay pending when unsnap restore is off")
		}
	})
	t.Run("another window", func(t *testing.T) {
		f := restoreFixture(t, restoreOn, oneScreen())
		f.moveTo(Rect{X: 200, Y: 150, Width: 400, Height: 300})
		f.m.nativeSizeRestore = &snapDragNativeSizeRestore{windowID: 8, size: restoreTarget, lastAttemptOrigin: snapPoint{X: 100, Y: 100}}
		f.m.retryNativeSizeRestore(nil)
		f.expect(t)
	})
	t.Run("no pending record", func(t *testing.T) {
		f := restoreFixture(t, restoreOn, oneScreen())
		f.moveTo(Rect{X: 200, Y: 150, Width: 400, Height: 300})
		f.m.retryNativeSizeRestore(nil)
		f.expect(t)
	})
}

// releasedFixture runs a mouse-down and a mouse-up on window 7 with a pending
// size, so mouse-up records the released restore. The window is left where
// the drag put it. Its frame is changed by the test before it runs the restore.
func releasedFixture(t *testing.T, screens []snapDragScreen) *dragFixture {
	t.Helper()
	f := restoreFixture(t, restoreOn, screens)
	setPendingRestore(f, snapPoint{X: 100, Y: 100})
	f.send(dragUp(150, 110, 1.10))
	f.expect(t)
	if f.m.nativeSizeRestore != nil || f.m.releasedRestore == nil {
		t.Fatalf("mouse-up: nativeSizeRestore=%+v releasedRestore=%+v", f.m.nativeSizeRestore, f.m.releasedRestore)
	}
	return f
}

func TestRunDeferredAppliesSizeConstrainedToDisplay(t *testing.T) {
	f := releasedFixture(t, oneScreen())
	rr := f.m.releasedRestore
	if rr.windowID != 7 || rr.size != restoreTarget || rr.element == nil {
		t.Fatalf("releasedRestore = %+v", rr)
	}
	// The window sits at x 600, so the 800 wide target is pulled back to the
	// right edge of the display at x 200.
	f.moveTo(Rect{X: 600, Y: 100, Width: 400, Height: 300})
	f.m.RunDeferred()
	f.expect(t, "setframe 200,100,800,600 pos=true")
	if f.m.releasedRestore != nil {
		t.Fatal("the released restore must be consumed")
	}
	f.m.RunDeferred()
	f.expect(t)
}

func TestRunDeferredSkipsWhenGuardsFail(t *testing.T) {
	cases := []struct {
		name  string
		setup func(f *dragFixture, t *testing.T)
	}{
		{"a new drag began", func(f *dragFixture, t *testing.T) {
			f.send(dragDown(150, 110, 1.20))
			f.expect(t, "lookup 150,110 eid=0")
		}},
		{"history has a last action", func(f *dragFixture, t *testing.T) {
			f.history.last[7] = fakeLastAction{rect: dragInitialFrame}
		}},
		{"unsnap restore turned off", func(f *dragFixture, t *testing.T) {
			f.m.SetConfig(previewOnly)
		}},
		{"size already matches", func(f *dragFixture, t *testing.T) {
			f.moveTo(Rect{X: 600, Y: 100, Width: 800, Height: 600})
		}},
		{"the gesture is held", func(f *dragFixture, t *testing.T) {
			f.m.nativeGesture.begin()
		}},
		{"listening was reset", func(f *dragFixture, t *testing.T) {
			f.m.Reset()
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := releasedFixture(t, oneScreen())
			f.moveTo(Rect{X: 600, Y: 100, Width: 400, Height: 300})
			tc.setup(f, t)
			f.m.RunDeferred()
			for _, call := range f.rec.calls {
				if len(call) >= 8 && call[:8] == "setframe" {
					t.Fatalf("released restore ran: %v", f.rec.calls)
				}
			}
			f.rec.calls = nil
			if f.m.releasedRestore != nil {
				t.Fatal("a skipped restore must still be consumed")
			}
		})
	}
}

func TestConstrainFrameToBounds(t *testing.T) {
	// The bounds run from y 25 to y 800, as a visible frame below a menu bar.
	bounds := Rect{X: 0, Y: 25, Width: 1000, Height: 775}
	cases := []struct {
		name  string
		frame Rect
		gap   float64
		want  Rect
	}{
		{"inside is unchanged", Rect{X: 100, Y: 100, Width: 200, Height: 200}, 0, Rect{X: 100, Y: 100, Width: 200, Height: 200}},
		{"left overflow moves to the left edge", Rect{X: -50, Y: 100, Width: 200, Height: 200}, 0, Rect{X: 0, Y: 100, Width: 200, Height: 200}},
		{"left overflow ignores the gap", Rect{X: -50, Y: 100, Width: 200, Height: 200}, 10, Rect{X: 0, Y: 100, Width: 200, Height: 200}},
		{"right overflow moves inside", Rect{X: 900, Y: 100, Width: 200, Height: 200}, 0, Rect{X: 800, Y: 100, Width: 200, Height: 200}},
		{"right overflow keeps the gap", Rect{X: 900, Y: 100, Width: 200, Height: 200}, 10, Rect{X: 790, Y: 100, Width: 200, Height: 200}},
		{"bottom overflow moves up and ignores the gap", Rect{X: 100, Y: 700, Width: 200, Height: 200}, 10, Rect{X: 100, Y: 600, Width: 200, Height: 200}},
		{"top overflow uses the gap", Rect{X: 100, Y: 0, Width: 200, Height: 200}, 10, Rect{X: 100, Y: 35, Width: 200, Height: 200}},
		{"top overflow without a gap", Rect{X: 100, Y: 0, Width: 200, Height: 200}, 0, Rect{X: 100, Y: 25, Width: 200, Height: 200}},
		{"both edges overflow", Rect{X: 950, Y: 760, Width: 200, Height: 200}, 5, Rect{X: 795, Y: 600, Width: 200, Height: 200}},
		{"a window wider than the bounds favours the far right edge", Rect{X: 50, Y: 100, Width: 1200, Height: 100}, 0, Rect{X: -200, Y: 100, Width: 1200, Height: 100}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := constrainFrameToBounds(tc.frame, bounds, tc.gap); got != tc.want {
				t.Fatalf("constrained = %+v, want %+v", got, tc.want)
			}
		})
	}
	nonFinite := Rect{X: math.Inf(1), Y: 1, Width: 100, Height: 100}
	if got := constrainFrameToBounds(nonFinite, bounds, 0); got != nonFinite {
		t.Fatalf("a non-finite frame must be returned unchanged, got %+v", got)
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
	if err := c.Sync(snapSettings(nil)); err != nil {
		t.Fatal(err)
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
		t.Fatalf("hits = %d, window held = %v: the batch must be dropped", tap.hits, c.machine.windowElement != nil)
	}
	if tap.fullReads != 1 {
		t.Fatalf("fullscreen reads = %d, want one for the batch with a mouse-down", tap.fullReads)
	}
	// A later gesture is dropped the same way while the window stays fullscreen.
	tap.events = gesture
	c.Poll()
	if tap.hits != 0 || tap.fullReads != 2 {
		t.Fatalf("hits = %d, reads = %d; the next press must be refreshed and dropped", tap.hits, tap.fullReads)
	}
}

func TestSnapControllerFullScreenOnOneOfTwoDisplaysIgnoresOnlyItsDisplay(t *testing.T) {
	displays := twoScreenDisplays()
	c, s, tap := gateController(t, displays, true, Rect{X: 1100, Y: 100, Width: 300, Height: 300})
	defer s.Close()
	tap.events = []snapDragEvent{dragDown(1500, 400, 1)}
	c.Poll()
	if tap.hits != 0 {
		t.Fatalf("a press on the fullscreen display must be ignored, hits = %d", tap.hits)
	}
	tap.events = []snapDragEvent{dragDown(500, 400, 2)}
	c.Poll()
	if tap.hits != 1 || c.machine.windowElement == nil {
		t.Fatalf("a press on the other display must be tracked, hits = %d", tap.hits)
	}
	if c.machine.fullScreenGate.suspendsListening {
		t.Fatal("two displays must not suspend listening")
	}
}

func TestSnapControllerNotFullScreenOrReadFailureTracksPress(t *testing.T) {
	displays := oneScreenDisplays()
	t.Run("not fullscreen", func(t *testing.T) {
		c, s, tap := gateController(t, displays, false, Rect{})
		defer s.Close()
		tap.events = []snapDragEvent{dragDown(500, 400, 1)}
		c.Poll()
		if tap.hits != 1 {
			t.Fatalf("hits = %d, want the press tracked", tap.hits)
		}
	})
	t.Run("read failure counts as not fullscreen", func(t *testing.T) {
		c, s, tap := gateController(t, displays, true, displays[0].Frame)
		defer s.Close()
		tap.fullFail = true
		tap.events = []snapDragEvent{dragDown(500, 400, 1)}
		c.Poll()
		if tap.hits != 1 {
			t.Fatalf("hits = %d, want the press tracked after a failed read", tap.hits)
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
		t.Fatalf("reads = %d for batches without a mouse-down, want 0", tap.fullReads)
	}
	tap.events = []snapDragEvent{dragDown(500, 400, 4)}
	c.Poll()
	if tap.fullReads != 1 {
		t.Fatalf("reads = %d after a mouse-down, want 1", tap.fullReads)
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

// releasedController runs a down and an up on window 101 with a pending size,
// so the released restore holds the handle after mouse-up.
func releasedController(t *testing.T) (*snapDragController, *actionSession, *fakeWindowState, *fakeSnapTap) {
	t.Helper()
	c, s, st, tap := dragEnvironment(t, Rect{200, 200, 400, 300})
	tap.events = []snapDragEvent{dragDown(300, 250, 1)}
	c.Poll()
	c.machine.nativeSizeRestore = &snapDragNativeSizeRestore{windowID: 101, size: restoreTarget, lastAttemptOrigin: snapPoint{X: 0, Y: 0}}
	tap.events = []snapDragEvent{dragUp(300, 250, 1.5)}
	c.Poll()
	if c.machine.releasedRestore == nil || len(c.live) != 1 || st.closed != 0 {
		t.Fatalf("after mouse-up: released=%v live=%d closed=%d; the handle must stay open",
			c.machine.releasedRestore != nil, len(c.live), st.closed)
	}
	return c, s, st, tap
}

func TestSnapControllerReleasedRestoreKeepsHandleUntilRunThenClosesOnce(t *testing.T) {
	c, s, st, tap := releasedController(t)
	defer s.Close()
	st.frame = Rect{X: 200, Y: 200, Width: 400, Height: 300}
	c.Poll()
	if got := st.frame; got != (Rect{X: 200, Y: 200, Width: 800, Height: 600}) {
		t.Fatalf("frame = %+v, want the released size applied", got)
	}
	if len(tap.sets) != 1 {
		t.Fatalf("sets = %d, want one released write", len(tap.sets))
	}
	if st.closed != 1 || len(c.live) != 0 {
		t.Fatalf("closed = %d live = %d after the restore ran, want the handle closed once", st.closed, len(c.live))
	}
	c.Poll()
	c.Stop()
	s.Close()
	if st.closed != 1 {
		t.Fatalf("closed = %d after later polls, stop and session close, want 1", st.closed)
	}
}

func TestSnapControllerStopClosesReleasedHandleOnce(t *testing.T) {
	c, s, st, _ := releasedController(t)
	defer s.Close()
	c.Stop()
	if st.closed != 1 {
		t.Fatalf("closed = %d after stop, want the released handle closed once", st.closed)
	}
	if c.machine.releasedRestore != nil {
		t.Fatal("stop must clear the released restore")
	}
	c.Stop()
	if st.closed != 1 {
		t.Fatalf("second stop closed again, closed = %d", st.closed)
	}
}

func TestSnapControllerCommitClearsSizeRestoreAndTransfersHandle(t *testing.T) {
	c, s, st, tap := dragEnvironment(t, Rect{200, 200, 400, 300})
	defer s.Close()
	if err := c.Sync(snapSettings(func(x *SettingsSnapshot) { x.UnsnapRestore = false })); err != nil {
		t.Fatal(err)
	}
	tap.events = []snapDragEvent{dragDown(300, 250, 1)}
	c.Poll()
	c.machine.nativeSizeRestore = &snapDragNativeSizeRestore{windowID: 101, size: restoreTarget, lastAttemptOrigin: snapPoint{X: 0, Y: 0}}
	// The window moved without a drag event showing it, so the release commits
	// through the zone at the release point.
	st.frame = Rect{X: 260, Y: 220, Width: 400, Height: 300}
	tap.events = []snapDragEvent{dragUp(1, 1, 1.5)}
	c.Poll()
	if len(st.applied) != 1 || st.applied[0] != (Rect{X: 0, Y: 0, Width: 500, Height: 400}) {
		t.Fatalf("applied = %+v, want the top-left quarter once", st.applied)
	}
	if c.machine.nativeSizeRestore != nil || c.machine.releasedRestore != nil {
		t.Fatal("a commit must leave no size restore for after release")
	}
	// The handle now belongs to the session's history, so the controller does
	// not close it, and the session closes it once when it closes.
	if len(s.states) != 1 || len(c.live) != 0 || st.closed != 0 {
		t.Fatalf("states = %d live = %d closed = %d after commit, want the handle held by history", len(s.states), len(c.live), st.closed)
	}
	c.Poll()
	if st.closed != 0 {
		t.Fatalf("a later poll closed the transferred handle, closed = %d", st.closed)
	}
	s.Close()
	if st.closed != 1 {
		t.Fatalf("closed = %d after session close, want the handle closed once", st.closed)
	}
}
