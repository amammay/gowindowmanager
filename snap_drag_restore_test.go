package main

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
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
				require.FailNowf(t, "test failure", "pending = %v, want %v", f.m.nativeSizeRestore != nil, tc.pending)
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
		require.NotNil(t, f.m.nativeSizeRestore, "the record must stay pending when unsnap restore is off")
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
		require.FailNowf(t, "test failure", "mouse-up: nativeSizeRestore=%+v releasedRestore=%+v", f.m.nativeSizeRestore, f.m.releasedRestore)
	}
	return f
}

func TestRunDeferredAppliesSizeConstrainedToDisplay(t *testing.T) {
	f := releasedFixture(t, oneScreen())
	rr := f.m.releasedRestore
	require.Falsef(t, rr.windowID != 7 || rr.size != restoreTarget || rr.element == nil, "releasedRestore = %+v", rr)
	// The window sits at x 600, so the 800 wide target is pulled back to the
	// right edge of the display at x 200.
	f.moveTo(Rect{X: 600, Y: 100, Width: 400, Height: 300})
	f.m.RunDeferred()
	f.expect(t, "setframe 200,100,800,600 pos=true")
	require.Nil(t, f.m.releasedRestore, "the released restore must be consumed")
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
					require.FailNowf(t, "test failure", "released restore ran: %v", f.rec.calls)
				}
			}
			f.rec.calls = nil
			require.Nil(t, f.m.releasedRestore, "a skipped restore must still be consumed")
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
			{
				got := constrainFrameToBounds(tc.frame, bounds, tc.gap)
				require.Equalf(t, tc.want, got, "constrained = %+v, want %+v", got, tc.want)
			}
		})
	}
	nonFinite := Rect{X: math.Inf(1), Y: 1, Width: 100, Height: 100}
	{
		got := constrainFrameToBounds(nonFinite, bounds, 0)
		require.Equalf(t, nonFinite, got, "a non-finite frame must be returned unchanged, got %+v", got)
	}
}
