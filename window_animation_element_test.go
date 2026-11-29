package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// animElement builds an element over a fake window and a clock.
func animElement(frame Rect) (*winAnimAXWindow, *animAXState, *animFakeRaw) {
	st := &animAXState{frame: frame}
	raw := &animFakeRaw{st: st}
	clock := &animClock{}
	e := newWinAnimAXWindow(raw, winAnimElementOptions{pid: 4242, hasPID: true, bundle: "com.example.app", hasBundle: true,
		windowID: 7, clock: clock.read, displayRate: 1.0 / 60})
	return e, st, raw
}

func TestElementConstrainedFinalFrameWritesSizeThenPosition(t *testing.T) {
	e, st, _ := animElement(Rect{100, 100, 200, 200})
	placement := winAnimPlacement{screenFrame: Rect{0, 0, 1000, 800}}
	target := Rect{300, 150, 400, 300}
	got, ok := e.setConstrainedAnimationFrame(target, placement, Rect{100, 100, 200, 200}, 1, nil, 0)
	require.True(t, ok, "final constrained write reported failure")
	if !animSameRect(got, target) || !animSameRect(st.frame, target) {
		require.FailNowf(t, "test failure", "achieved %+v, window %+v; want %+v", got, st.frame, target)
	}
	if st.sizeWrites != 1 || st.positionWrites != 1 {
		require.FailNowf(t, "test failure", "writes size=%d position=%d; want one each", st.sizeWrites, st.positionWrites)
	}
}

func TestElementConstrainedWriteFailsWhenSizeIsRefused(t *testing.T) {
	e, st, _ := animElement(Rect{100, 100, 200, 200})
	st.rejectSize = true
	placement := winAnimPlacement{screenFrame: Rect{0, 0, 1000, 800}}
	{
		_, ok := e.setConstrainedAnimationFrame(Rect{300, 150, 400, 300}, placement, Rect{100, 100, 200, 200}, 1, nil, 0)
		require.False(t, ok, "a refused size reported success")
	}
}

func TestElementRebindReleasesTheOldHandle(t *testing.T) {
	e, _, oldRaw := animElement(Rect{0, 0, 10, 10})
	newState := &animAXState{frame: Rect{0, 0, 10, 10}}
	newRaw := &animFakeRaw{st: newState}
	e.rebind(newRaw)
	if !oldRaw.released || newRaw.released {
		require.FailNowf(t, "test failure", "rebind: old released=%v new released=%v", oldRaw.released, newRaw.released)
	}
	e.release()
	require.False(t, !newRaw.released || e.raw != nil, "release did not drop the live handle")
}

func TestElementFrameIsNullWhenTheWindowCannotBeRead(t *testing.T) {
	e, _, raw := animElement(Rect{0, 0, 10, 10})
	raw.released = true
	{
		f := e.frame()
		require.Falsef(t, winAnimValid(f), "frame of a released window = %+v, want the null frame", f)
	}
}

func TestElementSizeReadIsAllowedWithoutABudgetDeadline(t *testing.T) {
	e, _, _ := animElement(Rect{0, 0, 10, 10})
	require.True(t, e.animationAllowsSizeRead(true), "a size read with no deadline was refused")
}

func TestElementSizeReadIsRefusedPastItsDeadline(t *testing.T) {
	e, _, _ := animElement(Rect{0, 0, 10, 10})
	past := -1.0
	e.budget.deadline = &past
	e.budget.sizeReadCost = 0.5
	require.False(t, e.animationAllowsSizeRead(true), "a 0.5 s size read fit before a deadline already passed")
}

func TestElementWritesCountAndReleaseCleansReads(t *testing.T) {
	e, st, _ := animElement(Rect{0, 0, 10, 10})
	reads := &winAnimReadCache{}
	e.st.reads = reads
	require.True(t, (e.writeAnimationSize(winAnimSize{Width: 20, Height: 20})) == (winAnimAXSuccess), "size write failed")
	require.False(t, reads.size != nil || reads.position != nil, "a size write left its readbacks cached")
	if e.writeCount != 1 || st.sizeWrites != 1 {
		require.FailNowf(t, "test failure", "writeCount=%d sizeWrites=%d", e.writeCount, st.sizeWrites)
	}
}

func TestSettingsDefaultsForWindowAnimation(t *testing.T) {
	s := DefaultSettings()
	require.False(t, s.ExperimentalWindowAnimations, "experimentalWindowAnimations defaults on")
	require.Equalf(t, float64(0), s.FootprintAnimationDurationMultiplier, "footprintAnimationDurationMultiplier = %v, want 0", s.FootprintAnimationDurationMultiplier)
	{
		want := []string{"com.colliderli.iina"}
		require.Equalf(t, want, s.DirectAnimationNativeResizeApps, "directAnimationNativeResizeApps = %v, want %v", s.DirectAnimationNativeResizeApps, want)
	}
}

func TestSettingsWindowAnimationRoundTrip(t *testing.T) {
	s := DefaultSettings()
	s.ExperimentalWindowAnimations = true
	s.FootprintAnimationDurationMultiplier = 1.5
	s.DirectAnimationNativeResizeApps = []string{"com.example.resizer", "com.example.other"}
	data, err := EncodeSettings(s)
	require.NoError(t, err)
	got, err := DecodeSettings(strings.NewReader(string(data)))
	require.NoErrorf(t, err, "decode: %v\n%s", err, data)
	require.Falsef(t, !got.ExperimentalWindowAnimations || got.FootprintAnimationDurationMultiplier != 1.5 ||
		!reflect.DeepEqual(got.DirectAnimationNativeResizeApps, s.DirectAnimationNativeResizeApps), "round trip lost a window animation setting: %+v", got)
}

func TestSettingsWindowAnimationValidation(t *testing.T) {
	cases := map[string]string{
		`{"version":1,"footprintAnimationDurationMultiplier":-1}`:            "footprintAnimationDurationMultiplier must not be negative",
		`{"version":1,"directAnimationNativeResizeApps":[" com.example.x"]}`: "directAnimationNativeResizeApps entries",
		`{"version":1,"directAnimationNativeResizeApps":["a.b","a.b"]}`:      "duplicate bundle identifier",
		`{"version":1,"experimentalWindowAnimations":"yes"}`:                 "invalid experimentalWindowAnimations",
	}
	for doc, want := range cases {
		_, err := DecodeSettings(strings.NewReader(doc))
		assert.Falsef(t, err == nil || !strings.Contains(err.Error(), want), "%s: error %v, want it to mention %q", doc, err, want)
	}
}

func TestSnapMouseDownForwardsToTheAnimator(t *testing.T) {
	tap := &fakeSnapTap{}
	backend := singleScreenBackend()
	c, _ := newSnapTestController(t, tap, backend, func() (string, bool) { return "", false })
	noErr(t, c.Sync(DefaultSettings()))
	downs := 0
	c.onMouseDown = func(float64) { downs++ }
	tap.events = []snapDragEvent{{Kind: snapDragDown, Location: snapPoint{X: 5, Y: 5}, HasLocation: true}}
	c.Poll()
	require.Equalf(t, 1, downs, "mouse-down forwarded %d times, want 1", downs)
	tap.events = []snapDragEvent{{Kind: snapDragDragged, Location: snapPoint{X: 6, Y: 6}, HasLocation: true}}
	c.Poll()
	require.Equalf(t, 1, downs, "a drag was forwarded as a mouse-down: %d", downs)
}

// launchElement builds an element that carries launch and reads it through launchTime.
func launchElement(frame Rect, launch float64, launchTime func(pid int32) (float64, bool)) (*winAnimAXWindow, *animAXState) {
	st := &animAXState{frame: frame}
	raw := &animFakeRaw{st: st}
	clock := &animClock{}
	e := newWinAnimAXWindow(raw, winAnimElementOptions{pid: 4242, hasPID: true, windowID: 7,
		clock: clock.read, displayRate: 1.0 / 60, launch: launch, hasLaunch: true, launchTime: launchTime})
	return e, st
}

func TestElementWritesProceedWhileTheLaunchTimeIsStable(t *testing.T) {
	e, st := launchElement(Rect{0, 0, 100, 100}, 500, func(int32) (float64, bool) { return 500, true })
	require.False(t, e.writeAnimationPosition(winAnimPoint{X: 10, Y: 20}) != winAnimAXSuccess ||
		e.writeAnimationSize(winAnimSize{Width: 200, Height: 200}) != winAnimAXSuccess, "writes were refused while the launch time matched")
	if st.positionWrites != 1 || st.sizeWrites != 1 || e.writeCount != 2 {
		require.FailNowf(t, "test failure", "writes position=%d size=%d count=%d; want one each and two counted", st.positionWrites, st.sizeWrites, e.writeCount)
	}
}

func TestElementRefusesWritesAfterThePIDIsReused(t *testing.T) {
	launch := 500.0
	e, st := launchElement(Rect{0, 0, 100, 100}, 500, func(int32) (float64, bool) { return launch, true })
	launch = 900 // the process ID now belongs to another process
	before := Rect{0, 0, 100, 100}
	{
		got := e.writeAnimationPosition(winAnimPoint{X: 50, Y: 50})
		require.Equalf(t, winAnimAXResult(winAnimAXCannotComplete), got, "position write result %v; want cannot-complete", got)
	}
	{
		got := e.writeAnimationSize(winAnimSize{Width: 300, Height: 300})
		require.Equalf(t, winAnimAXResult(winAnimAXCannotComplete), got, "size write result %v; want cannot-complete", got)
	}
	if st.positionWrites != 0 || st.sizeWrites != 0 || st.frame != before || e.writeCount != 0 {
		require.FailNowf(t, "test failure", "a refused write reached the window: position=%d size=%d frame=%+v count=%d", st.positionWrites, st.sizeWrites, st.frame, e.writeCount)
	}
	require.False(t, e.setAnimationFrame(Rect{1, 1, 10, 10}, false), "setAnimationFrame reported success after the PID was reused")
}

func TestElementRefusesWritesWhenTheLaunchTimeIsUnreadable(t *testing.T) {
	e, st := launchElement(Rect{0, 0, 100, 100}, 500, func(int32) (float64, bool) { return 0, false })
	require.False(t, e.writeAnimationPosition(winAnimPoint{X: 5, Y: 5}) != winAnimAXCannotComplete || st.positionWrites != 0, "a position write went through with an unreadable launch time")
}

func TestElementWithoutALaunchTimeKeepsTheOldWrites(t *testing.T) {
	st := &animAXState{frame: Rect{0, 0, 100, 100}}
	e := newWinAnimAXWindow(&animFakeRaw{st: st}, winAnimElementOptions{pid: 4242, hasPID: true, windowID: 7})
	require.False(t, e.writeAnimationPosition(winAnimPoint{X: 5, Y: 5}) != winAnimAXSuccess ||
		e.writeAnimationSize(winAnimSize{Width: 60, Height: 60}) != winAnimAXSuccess, "a nil launch time refused writes")
	if st.positionWrites != 1 || st.sizeWrites != 1 {
		require.FailNowf(t, "test failure", "writes position=%d size=%d; want one each", st.positionWrites, st.sizeWrites)
	}
}
