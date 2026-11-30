package main

import (
	"github.com/amammay/gowindowmanager/internal/coop"
	"math"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// animAXState is the Accessibility state of a fake window, shared by the window handles the
// test hands out, as one window has one state.
type animAXState struct {
	frame          Rect
	positionWrites int
	sizeWrites     int
	rejectSize     bool
	minimumWidth   float64
	releases       int
}

// animFakeRaw is a fake winAnimWindowRaw over an animAXState. It records release.
type animFakeRaw struct {
	st       *animAXState
	released bool
}

func (r *animFakeRaw) applyAchieved(target Rect) (Rect, error) {
	r.writePosition(winAnimPoint{X: target.X, Y: target.Y})
	r.writeSize(winAnimSizeOf(target))
	return r.st.frame, nil
}

func (r *animFakeRaw) position() (winAnimPoint, winAnimAXResult) {
	if r.released {
		return winAnimPoint{}, winAnimAXCannotComplete
	}
	return winAnimPoint{X: r.st.frame.X, Y: r.st.frame.Y}, winAnimAXSuccess
}
func (r *animFakeRaw) size() (winAnimSize, winAnimAXResult) {
	if r.released {
		return winAnimSize{}, winAnimAXCannotComplete
	}
	return winAnimSize{Width: r.st.frame.Width, Height: r.st.frame.Height}, winAnimAXSuccess
}
func (r *animFakeRaw) geometry() (Rect, winAnimAXResult) {
	if r.released {
		return Rect{}, winAnimAXCannotComplete
	}
	return r.st.frame, winAnimAXSuccess
}
func (r *animFakeRaw) writePosition(p winAnimPoint) winAnimAXResult {
	if r.released {
		return winAnimAXCannotComplete
	}
	r.st.frame.X, r.st.frame.Y = p.X, p.Y
	r.st.positionWrites++
	return winAnimAXSuccess
}
func (r *animFakeRaw) writeSize(s winAnimSize) winAnimAXResult {
	if r.released {
		return winAnimAXCannotComplete
	}
	r.st.sizeWrites++
	if r.st.rejectSize {
		return winAnimAXFailure
	}
	r.st.frame.Width, r.st.frame.Height = max(s.Width, r.st.minimumWidth), s.Height
	return winAnimAXSuccess
}
func (r *animFakeRaw) fullScreen() (bool, bool)         { return false, true }
func (r *animFakeRaw) minimumSize() (winAnimSize, bool) { return winAnimSize{}, false }
func (r *animFakeRaw) beginAdjustment() func()          { return func() {} }
func (r *animFakeRaw) release() {
	if !r.released {
		r.released = true
		r.st.releases++
	}
}

// animTestWindow is a window the animator can drive. It has the history window methods,
// so the session can place it, and the animation identity. Frame is the frame read when the
// window was opened, as a focused-window handle caches it.
type animTestWindow struct {
	id         uint32
	pid        int
	bundle     string
	ax         *animAXState
	snapshot   Rect
	fixedSize  bool
	applyCalls int
	closed     int
}

func (w *animTestWindow) Frame() Rect                 { return w.snapshot }
func (w *animTestWindow) AppBundleID() (string, bool) { return w.bundle, w.bundle != "" }
func (w *animTestWindow) ProcessIdentifier() int      { return w.pid }
func (w *animTestWindow) windowID() (uint32, bool)    { return w.id, w.id != 0 }
func (w *animTestWindow) animationRaw() winAnimWindowRaw {
	return &animFakeRaw{st: w.ax}
}
func (w *animTestWindow) traits() coop.WindowTraits {
	return coop.WindowTraits{Resizable: !w.fixedSize}
}
func (w *animTestWindow) WindowTraits() windowTraits {
	return windowTraits{resizable: !w.fixedSize}
}
func (w *animTestWindow) Apply(r Rect) error {
	w.applyCalls++
	w.ax.frame = r
	w.snapshot = r
	return nil
}
func (w *animTestWindow) Same(other historyWindow) bool {
	o, ok := other.(*animTestWindow)
	return ok && o.id == w.id
}
func (w *animTestWindow) Close() { w.closed++ }

// animClock is a manual clock for the animator.
type animClock struct{ now float64 }

func (c *animClock) read() float64 { return c.now }

// animRig is an animator over one fake window, with its clock and window server.
type animRig struct {
	ax       *animAXState
	clock    *animClock
	enabled  bool
	animator *windowAnimator
}

func newAnimRig(frame Rect, enabled bool) *animRig {
	r := &animRig{ax: &animAXState{frame: frame}, clock: &animClock{}, enabled: enabled}
	r.animator = newWindowAnimator(windowAnimatorOptions{
		Enabled: func() bool { return r.enabled },
		Clock:   r.clock.read,
		ServerFrame: func(uint32) (Rect, bool) {
			return r.ax.frame, true
		},
	})
	return r
}

// window returns a window over the rig's AX state, opened now.
func (r *animRig) window(id uint32) *animTestWindow {
	return &animTestWindow{id: id, pid: 4242, bundle: "com.example.app", ax: r.ax, snapshot: r.ax.frame}
}

// tick advances the clock one frame and polls the animator, as the listener loop does.
func (r *animRig) tick() {
	r.clock.now += 1.0 / 60
	r.animator.Poll()
}

// settle ticks until the animator is idle, and fails after too many frames.
func (r *animRig) settle(t *testing.T) {
	t.Helper()
	for i := 0; i < 3000; i++ {
		if !r.animator.busy() {
			return
		}
		r.tick()
	}
	require.FailNowf(t, "test failure", "animation did not finish; frame=%+v", r.ax.frame)
}

func animSameRect(a, b Rect) bool {
	return math.Abs(a.X-b.X) <= 1 && math.Abs(a.Y-b.Y) <= 1 && math.Abs(a.Width-b.Width) <= 1 && math.Abs(a.Height-b.Height) <= 1
}

func TestWindowAnimatorMovesWindowToDestination(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	w := r.window(7)
	dest := Rect{300, 150, 400, 300}
	require.True(t, r.animator.Animate(w, winAnimAnimateRequest{To: dest, Profile: winAnimProfileStandard}), "Animate refused a window with an identity")
	require.True(t, r.animator.busy(), "animator is idle after Animate")
	{
		got, ok := r.animator.LogicalFrame(w)
		require.Falsef(t, !ok || got != dest, "logical frame = %+v (%v), want destination %+v", got, ok, dest)
	}
	r.settle(t)
	if !animSameRect(r.ax.frame, dest) {
		require.FailNowf(t, "test failure", "window ended at %+v, want %+v", r.ax.frame, dest)
	}
	{
		_, ok := r.animator.LogicalFrame(w)
		require.False(t, ok, "logical frame still reported after the motion finished")
	}
	if w.applyCalls != 0 {
		require.FailNowf(t, "test failure", "animated move wrote through Apply %d times", w.applyCalls)
	}
}

func TestWindowAnimatorRetargetsTheSameWindow(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	first := r.window(7)
	r.animator.Animate(first, winAnimAnimateRequest{To: Rect{300, 150, 400, 300}})
	for i := 0; i < 4; i++ {
		r.tick()
	}
	element := r.animator.element
	mid := r.ax.frame

	second := r.window(7)
	second.snapshot = mid
	dest := Rect{0, 0, 500, 800}
	r.animator.Animate(second, winAnimAnimateRequest{To: dest})
	require.True(t, (r.animator.element) == (element), "retargeting the same window made a new element")
	{
		got, ok := r.animator.LogicalFrame(second)
		require.Falsef(t, !ok || got != dest, "after retarget logical frame = %+v (%v), want %+v", got, ok, dest)
	}
	require.False(t, element.raw == nil || element.raw.(*animFakeRaw).released, "the live element's handle was released by the retarget")
	r.settle(t)
	if !animSameRect(r.ax.frame, dest) {
		require.FailNowf(t, "test failure", "window ended at %+v, want retargeted %+v", r.ax.frame, dest)
	}
}

func TestWindowAnimatorAnotherWindowCancelsAndReleasesThePrevious(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	first := r.window(7)
	r.animator.Animate(first, winAnimAnimateRequest{To: Rect{300, 150, 400, 300}})
	old := r.animator.element
	oldRaw := old.raw.(*animFakeRaw)
	other := &animAXState{frame: Rect{10, 10, 100, 100}}
	second := &animTestWindow{id: 8, pid: 4343, bundle: "com.example.other", ax: other, snapshot: other.frame}
	r.animator.Animate(second, winAnimAnimateRequest{To: Rect{0, 0, 50, 50}})
	require.True(t, oldRaw.released, "the previous window's handle was not released")
	require.True(t, (r.animator.element) != (old), "the animator kept the previous window's element")
	r.settle(t)
	if !animSameRect(other.frame, Rect{0, 0, 50, 50}) {
		require.FailNowf(t, "test failure", "second window ended at %+v", other.frame)
	}
}

func TestWindowAnimatorCancelLeavesTheWindowWhereItIs(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	w := r.window(7)
	dest := Rect{600, 300, 400, 300}
	r.animator.Animate(w, winAnimAnimateRequest{To: dest})
	for i := 0; i < 3; i++ {
		r.tick()
	}
	r.animator.MouseDown(r.clock.now)
	require.False(t, r.animator.busy(), "a left mouse-down left the motion running")
	if animSameRect(r.ax.frame, dest) {
		require.FailNowf(t, "test failure", "window jumped to the destination on mouse-down: %+v", r.ax.frame)
	}
	{
		_, ok := r.animator.LogicalFrame(w)
		require.False(t, ok, "logical frame reported after the cancel")
	}
}

func TestWindowAnimatorScreenChangeCancelsAndDisableFinishes(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	displays := []Rect{{0, 0, 1000, 800}}
	r.animator = newWindowAnimator(windowAnimatorOptions{
		Enabled:       func() bool { return r.enabled },
		Clock:         r.clock.read,
		DisplayFrames: func() []Rect { return displays },
		ServerFrame:   func(uint32) (Rect, bool) { return r.ax.frame, true },
	})
	w := r.window(7)
	dest := Rect{300, 300, 200, 200}
	r.animator.Animate(w, winAnimAnimateRequest{To: dest})
	r.tick()
	displays = []Rect{{0, 0, 1000, 800}, {1000, 0, 1000, 800}}
	r.clock.now += 0.25
	r.animator.Poll()
	// Upstream's WindowAnimator cancels on didChangeScreenParameters: the motion
	// stops where it is, short of the destination.
	if r.animator.busy() || animSameRect(r.ax.frame, dest) {
		require.FailNowf(t, "test failure", "screen change did not cancel the motion: busy=%v frame=%+v", r.animator.busy(), r.ax.frame)
	}

	r.animator.Animate(w, winAnimAnimateRequest{To: Rect{0, 0, 100, 100}})
	r.enabled = false
	r.animator.Poll()
	if r.animator.busy() || !animSameRect(r.ax.frame, Rect{0, 0, 100, 100}) {
		require.FailNowf(t, "test failure", "disabling animation did not finish the motion: busy=%v frame=%+v", r.animator.busy(), r.ax.frame)
	}
}

func TestWindowAnimatorRefusesWhenOffOrWithoutIdentity(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, false)
	require.False(t, r.animator.Animate(r.window(7), winAnimAnimateRequest{To: Rect{0, 0, 10, 10}}), "Animate ran while animation is off")
	r.enabled = true
	require.False(t, r.animator.Animate(r.window(0), winAnimAnimateRequest{To: Rect{0, 0, 10, 10}}), "Animate accepted a window with no CGWindowID")
	require.False(t, r.animator.busy(), "a refused Animate left a motion running")
}

func TestWindowAnimatorCancelsOnActivationOutsideBackgroundTarget(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	frontmost := int32(9999)
	r.animator.frontmost = func() (int32, bool) { return frontmost, true }
	r.animator.Animate(r.window(7), winAnimAnimateRequest{To: Rect{300, 150, 400, 300}})

	r.clock.now = 0.11
	r.animator.Poll()
	require.True(t, r.animator.busy(), "the existing foreground application cancelled the background motion")

	frontmost = 4242
	r.clock.now = 0.22
	r.animator.Poll()
	require.True(t, r.animator.busy(), "activating the target application cancelled its motion")

	frontmost = 8888
	r.clock.now = 0.33
	r.animator.Poll()
	require.False(t, r.animator.busy(), "the motion kept running after a different application activated")
}

func TestWindowAnimatorNextDeadlineFollowsTheFrameLoop(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	{
		_, ok := r.animator.NextDeadline()
		require.False(t, ok, "NextDeadline reported a deadline while idle")
	}
	r.animator.Animate(r.window(7), winAnimAnimateRequest{To: Rect{300, 150, 400, 300}})
	wait, ok := r.animator.NextDeadline()
	require.Falsef(t, !ok || wait < 0 || wait > time.Second/60, "NextDeadline = %v, %v; want a wait within one frame", wait, ok)
	r.tick()
	wait, ok = r.animator.NextDeadline()
	require.Falsef(t, !ok || wait <= 0 || wait > time.Second/60, "after a frame NextDeadline = %v, %v; want a wait within one frame", wait, ok)
}

func TestWindowAnimatorLogicalFrameIsNotReadForAnotherWindow(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	r.animator.Animate(r.window(7), winAnimAnimateRequest{To: Rect{300, 150, 400, 300}})
	{
		_, ok := r.animator.LogicalFrame(r.window(8))
		require.False(t, ok, "LogicalFrame answered for a different window")
	}
}

// launchRig is an animator over one fake window whose process launch time the test controls.
func launchRig(t *testing.T, launch *float64, readable *bool) *animRig {
	t.Helper()
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	r.animator = newWindowAnimator(windowAnimatorOptions{
		Enabled: func() bool { return r.enabled },
		Clock:   r.clock.read,
		ServerFrame: func(uint32) (Rect, bool) {
			return r.ax.frame, true
		},
		LaunchTime: func(int32) (float64, bool) { return *launch, *readable },
	})
	return r
}

func TestWindowAnimatorFallsBackWhenTheLaunchTimeIsUnreadable(t *testing.T) {
	launch, readable := 500.0, false
	r := launchRig(t, &launch, &readable)
	require.False(t, r.animator.Animate(r.window(7), winAnimAnimateRequest{To: Rect{300, 300, 200, 200}}), "Animate ran with an unreadable launch time")
	if r.animator.busy() || r.ax.positionWrites != 0 || r.ax.sizeWrites != 0 {
		require.FailNowf(t, "test failure", "a refused Animate touched the window: busy=%v position=%d size=%d", r.animator.busy(), r.ax.positionWrites, r.ax.sizeWrites)
	}
}

func TestWindowAnimatorStopsWritingWhenThePIDIsReusedMidMotion(t *testing.T) {
	launch, readable := 500.0, true
	r := launchRig(t, &launch, &readable)
	w := r.window(7)
	require.True(t, r.animator.Animate(w, winAnimAnimateRequest{To: Rect{300, 300, 200, 200}}), "Animate refused a window whose launch time is readable")
	r.tick()
	require.NotEqual(t, 0, r.ax.positionWrites+r.ax.sizeWrites, "the motion made no writes while the launch time matched")
	launch = 900 // the process ID now belongs to another process
	positions, sizes := r.ax.positionWrites, r.ax.sizeWrites
	frame := r.ax.frame
	for i := 0; i < 30; i++ {
		r.tick()
	}
	if r.ax.positionWrites != positions || r.ax.sizeWrites != sizes || r.ax.frame != frame {
		require.FailNowf(t, "test failure", "writes continued after PID reuse: position %d->%d size %d->%d frame %+v->%+v", positions, r.ax.positionWrites, sizes, r.ax.sizeWrites, frame, r.ax.frame)
	}
	r.animator.Cancel()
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
