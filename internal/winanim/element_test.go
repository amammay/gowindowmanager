package winanim

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

// animElement builds an element over a fake window and a clock.
func animElement(frame geometry.Rect) (*AXWindow, *animAXState, *animFakeRaw) {
	st := &animAXState{frame: frame}
	raw := &animFakeRaw{st: st}
	clock := &animClock{}
	e := newAXWindow(raw, ElementOptions{pid: 4242, hasPID: true, bundle: "com.example.app", hasBundle: true,
		windowID: 7, clock: clock.read, displayRate: 1.0 / 60})
	return e, st, raw
}

func TestElementConstrainedFinalFrameWritesSizeThenPosition(t *testing.T) {
	e, st, _ := animElement(geometry.Rect{X: 100, Y: 100, Width: 200, Height: 200})
	placement := Placement{screenFrame: geometry.Rect{X: 0, Y: 0, Width: 1000, Height: 800}}
	target := geometry.Rect{X: 300, Y: 150, Width: 400, Height: 300}
	got, ok := e.setConstrainedAnimationFrame(target, placement, geometry.Rect{X: 100, Y: 100, Width: 200, Height: 200}, 1, nil, 0)
	require.True(t, ok, "final constrained write reported failure")
	if !animSameRect(got, target) || !animSameRect(st.frame, target) {
		require.FailNowf(t, "test failure", "achieved %+v, window %+v; want %+v", got, st.frame, target)
	}
	if st.sizeWrites != 1 || st.positionWrites != 1 {
		require.FailNowf(t, "test failure", "writes size=%d position=%d; want one each", st.sizeWrites, st.positionWrites)
	}
}

func TestElementConstrainedWriteFailsWhenSizeIsRefused(t *testing.T) {
	e, st, _ := animElement(geometry.Rect{X: 100, Y: 100, Width: 200, Height: 200})
	st.rejectSize = true
	placement := Placement{screenFrame: geometry.Rect{X: 0, Y: 0, Width: 1000, Height: 800}}
	{
		_, ok := e.setConstrainedAnimationFrame(geometry.Rect{X: 300, Y: 150, Width: 400, Height: 300}, placement, geometry.Rect{X: 100, Y: 100, Width: 200, Height: 200}, 1, nil, 0)
		require.False(t, ok, "a refused size reported success")
	}
}

func TestElementRebindReleasesTheOldHandle(t *testing.T) {
	e, _, oldRaw := animElement(geometry.Rect{X: 0, Y: 0, Width: 10, Height: 10})
	newState := &animAXState{frame: geometry.Rect{X: 0, Y: 0, Width: 10, Height: 10}}
	newRaw := &animFakeRaw{st: newState}
	e.rebind(newRaw)
	if !oldRaw.released || newRaw.released {
		require.FailNowf(t, "test failure", "rebind: old released=%v new released=%v", oldRaw.released, newRaw.released)
	}
	e.release()
	require.False(t, !newRaw.released || e.raw != nil, "release did not drop the live handle")
}

func TestElementFrameIsNullWhenTheWindowCannotBeRead(t *testing.T) {
	e, _, raw := animElement(geometry.Rect{X: 0, Y: 0, Width: 10, Height: 10})
	raw.released = true
	{
		f := e.frame()
		require.Falsef(t, Valid(f), "frame of a released window = %+v, want the null frame", f)
	}
}

func TestElementSizeReadIsAllowedWithoutABudgetDeadline(t *testing.T) {
	e, _, _ := animElement(geometry.Rect{X: 0, Y: 0, Width: 10, Height: 10})
	require.True(t, e.animationAllowsSizeRead(true), "a size read with no deadline was refused")
}

func TestElementSizeReadIsRefusedPastItsDeadline(t *testing.T) {
	e, _, _ := animElement(geometry.Rect{X: 0, Y: 0, Width: 10, Height: 10})
	past := -1.0
	e.budget.deadline = &past
	e.budget.sizeReadCost = 0.5
	require.False(t, e.animationAllowsSizeRead(true), "a 0.5 s size read fit before a deadline already passed")
}

func TestElementWritesCountAndReleaseCleansReads(t *testing.T) {
	e, st, _ := animElement(geometry.Rect{X: 0, Y: 0, Width: 10, Height: 10})
	reads := &ReadCache{}
	e.st.reads = reads
	require.True(t, (e.writeAnimationSize(Size{Width: 20, Height: 20})) == (AXSuccess), "size write failed")
	require.False(t, reads.size != nil || reads.position != nil, "a size write left its readbacks cached")
	if e.writeCount != 1 || st.sizeWrites != 1 {
		require.FailNowf(t, "test failure", "writeCount=%d sizeWrites=%d", e.writeCount, st.sizeWrites)
	}
}

func launchElement(frame geometry.Rect, launch float64, launchTime func(pid int32) (float64, bool)) (*AXWindow, *animAXState) {
	st := &animAXState{frame: frame}
	raw := &animFakeRaw{st: st}
	clock := &animClock{}
	e := newAXWindow(raw, ElementOptions{pid: 4242, hasPID: true, windowID: 7,
		clock: clock.read, displayRate: 1.0 / 60, launch: launch, hasLaunch: true, launchTime: launchTime})
	return e, st
}

func TestElementWritesProceedWhileTheLaunchTimeIsStable(t *testing.T) {
	e, st := launchElement(geometry.Rect{X: 0, Y: 0, Width: 100, Height: 100}, 500, func(int32) (float64, bool) { return 500, true })
	require.False(t, e.writeAnimationPosition(Point{X: 10, Y: 20}) != AXSuccess ||
		e.writeAnimationSize(Size{Width: 200, Height: 200}) != AXSuccess, "writes were refused while the launch time matched")
	if st.positionWrites != 1 || st.sizeWrites != 1 || e.writeCount != 2 {
		require.FailNowf(t, "test failure", "writes position=%d size=%d count=%d; want one each and two counted", st.positionWrites, st.sizeWrites, e.writeCount)
	}
}

func TestElementRefusesWritesAfterThePIDIsReused(t *testing.T) {
	launch := 500.0
	e, st := launchElement(geometry.Rect{X: 0, Y: 0, Width: 100, Height: 100}, 500, func(int32) (float64, bool) { return launch, true })
	launch = 900 // the process ID now belongs to another process
	before := geometry.Rect{X: 0, Y: 0, Width: 100, Height: 100}
	{
		got := e.writeAnimationPosition(Point{X: 50, Y: 50})
		require.Equalf(t, AXResult(AXCannotComplete), got, "position write result %v; want cannot-complete", got)
	}
	{
		got := e.writeAnimationSize(Size{Width: 300, Height: 300})
		require.Equalf(t, AXResult(AXCannotComplete), got, "size write result %v; want cannot-complete", got)
	}
	if st.positionWrites != 0 || st.sizeWrites != 0 || st.frame != before || e.writeCount != 0 {
		require.FailNowf(t, "test failure", "a refused write reached the window: position=%d size=%d frame=%+v count=%d", st.positionWrites, st.sizeWrites, st.frame, e.writeCount)
	}
	require.False(t, e.setAnimationFrame(geometry.Rect{X: 1, Y: 1, Width: 10, Height: 10}, false), "setAnimationFrame reported success after the PID was reused")
}

func TestElementRefusesWritesWhenTheLaunchTimeIsUnreadable(t *testing.T) {
	e, st := launchElement(geometry.Rect{X: 0, Y: 0, Width: 100, Height: 100}, 500, func(int32) (float64, bool) { return 0, false })
	require.False(t, e.writeAnimationPosition(Point{X: 5, Y: 5}) != AXCannotComplete || st.positionWrites != 0, "a position write went through with an unreadable launch time")
}

func TestElementWithoutALaunchTimeKeepsTheOldWrites(t *testing.T) {
	st := &animAXState{frame: geometry.Rect{X: 0, Y: 0, Width: 100, Height: 100}}
	e := newAXWindow(&animFakeRaw{st: st}, ElementOptions{pid: 4242, hasPID: true, windowID: 7})
	require.False(t, e.writeAnimationPosition(Point{X: 5, Y: 5}) != AXSuccess ||
		e.writeAnimationSize(Size{Width: 60, Height: 60}) != AXSuccess, "a nil launch time refused writes")
	if st.positionWrites != 1 || st.sizeWrites != 1 {
		require.FailNowf(t, "test failure", "writes position=%d size=%d; want one each", st.positionWrites, st.sizeWrites)
	}
}
