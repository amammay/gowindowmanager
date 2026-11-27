package main

import (
	"math"
	"os"
	"testing"
	"time"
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
func (w *animTestWindow) traits() coopWindowTraits {
	return coopWindowTraits{resizable: !w.fixedSize}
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
	t.Fatalf("animation did not finish; frame=%+v", r.ax.frame)
}

func animSameRect(a, b Rect) bool {
	return math.Abs(a.X-b.X) <= 1 && math.Abs(a.Y-b.Y) <= 1 && math.Abs(a.Width-b.Width) <= 1 && math.Abs(a.Height-b.Height) <= 1
}

func TestWindowAnimatorMovesWindowToDestination(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	w := r.window(7)
	dest := Rect{300, 150, 400, 300}
	if !r.animator.Animate(w, winAnimAnimateRequest{To: dest, Profile: winAnimProfileStandard}) {
		t.Fatal("Animate refused a window with an identity")
	}
	if !r.animator.busy() {
		t.Fatal("animator is idle after Animate")
	}
	if got, ok := r.animator.LogicalFrame(w); !ok || got != dest {
		t.Fatalf("logical frame = %+v (%v), want destination %+v", got, ok, dest)
	}
	r.settle(t)
	if !animSameRect(r.ax.frame, dest) {
		t.Fatalf("window ended at %+v, want %+v", r.ax.frame, dest)
	}
	if _, ok := r.animator.LogicalFrame(w); ok {
		t.Fatal("logical frame still reported after the motion finished")
	}
	if w.applyCalls != 0 {
		t.Fatalf("animated move wrote through Apply %d times", w.applyCalls)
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
	if r.animator.element != element {
		t.Fatal("retargeting the same window made a new element")
	}
	if got, ok := r.animator.LogicalFrame(second); !ok || got != dest {
		t.Fatalf("after retarget logical frame = %+v (%v), want %+v", got, ok, dest)
	}
	if element.raw == nil || element.raw.(*animFakeRaw).released {
		t.Fatal("the live element's handle was released by the retarget")
	}
	r.settle(t)
	if !animSameRect(r.ax.frame, dest) {
		t.Fatalf("window ended at %+v, want retargeted %+v", r.ax.frame, dest)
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
	if !oldRaw.released {
		t.Fatal("the previous window's handle was not released")
	}
	if r.animator.element == old {
		t.Fatal("the animator kept the previous window's element")
	}
	r.settle(t)
	if !animSameRect(other.frame, Rect{0, 0, 50, 50}) {
		t.Fatalf("second window ended at %+v", other.frame)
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
	if r.animator.busy() {
		t.Fatal("a left mouse-down left the motion running")
	}
	if animSameRect(r.ax.frame, dest) {
		t.Fatalf("window jumped to the destination on mouse-down: %+v", r.ax.frame)
	}
	if _, ok := r.animator.LogicalFrame(w); ok {
		t.Fatal("logical frame reported after the cancel")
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
		t.Fatalf("screen change did not cancel the motion: busy=%v frame=%+v", r.animator.busy(), r.ax.frame)
	}

	r.animator.Animate(w, winAnimAnimateRequest{To: Rect{0, 0, 100, 100}})
	r.enabled = false
	r.animator.Poll()
	if r.animator.busy() || !animSameRect(r.ax.frame, Rect{0, 0, 100, 100}) {
		t.Fatalf("disabling animation did not finish the motion: busy=%v frame=%+v", r.animator.busy(), r.ax.frame)
	}
}

func TestWindowAnimatorRefusesWhenOffOrWithoutIdentity(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, false)
	if r.animator.Animate(r.window(7), winAnimAnimateRequest{To: Rect{0, 0, 10, 10}}) {
		t.Fatal("Animate ran while animation is off")
	}
	r.enabled = true
	if r.animator.Animate(r.window(0), winAnimAnimateRequest{To: Rect{0, 0, 10, 10}}) {
		t.Fatal("Animate accepted a window with no CGWindowID")
	}
	if r.animator.busy() {
		t.Fatal("a refused Animate left a motion running")
	}
}

func TestWindowAnimatorCancelsOnActivationOutsideBackgroundTarget(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	frontmost := int32(9999)
	r.animator.frontmost = func() (int32, bool) { return frontmost, true }
	r.animator.Animate(r.window(7), winAnimAnimateRequest{To: Rect{300, 150, 400, 300}})

	r.clock.now = 0.11
	r.animator.Poll()
	if !r.animator.busy() {
		t.Fatal("the existing foreground application cancelled the background motion")
	}

	frontmost = 4242
	r.clock.now = 0.22
	r.animator.Poll()
	if !r.animator.busy() {
		t.Fatal("activating the target application cancelled its motion")
	}

	frontmost = 8888
	r.clock.now = 0.33
	r.animator.Poll()
	if r.animator.busy() {
		t.Fatal("the motion kept running after a different application activated")
	}
}

func TestWindowAnimatorNextDeadlineFollowsTheFrameLoop(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	if _, ok := r.animator.NextDeadline(); ok {
		t.Fatal("NextDeadline reported a deadline while idle")
	}
	r.animator.Animate(r.window(7), winAnimAnimateRequest{To: Rect{300, 150, 400, 300}})
	wait, ok := r.animator.NextDeadline()
	if !ok || wait < 0 || wait > time.Second/60 {
		t.Fatalf("NextDeadline = %v, %v; want a wait within one frame", wait, ok)
	}
	r.tick()
	wait, ok = r.animator.NextDeadline()
	if !ok || wait <= 0 || wait > time.Second/60 {
		t.Fatalf("after a frame NextDeadline = %v, %v; want a wait within one frame", wait, ok)
	}
}

func TestWindowAnimatorLogicalFrameIsNotReadForAnotherWindow(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	r.animator.Animate(r.window(7), winAnimAnimateRequest{To: Rect{300, 150, 400, 300}})
	if _, ok := r.animator.LogicalFrame(r.window(8)); ok {
		t.Fatal("LogicalFrame answered for a different window")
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
	if r.animator.Animate(r.window(7), winAnimAnimateRequest{To: Rect{300, 300, 200, 200}}) {
		t.Fatal("Animate ran with an unreadable launch time")
	}
	if r.animator.busy() || r.ax.positionWrites != 0 || r.ax.sizeWrites != 0 {
		t.Fatalf("a refused Animate touched the window: busy=%v position=%d size=%d",
			r.animator.busy(), r.ax.positionWrites, r.ax.sizeWrites)
	}
}

func TestWindowAnimatorStopsWritingWhenThePIDIsReusedMidMotion(t *testing.T) {
	launch, readable := 500.0, true
	r := launchRig(t, &launch, &readable)
	w := r.window(7)
	if !r.animator.Animate(w, winAnimAnimateRequest{To: Rect{300, 300, 200, 200}}) {
		t.Fatal("Animate refused a window whose launch time is readable")
	}
	r.tick()
	if r.ax.positionWrites+r.ax.sizeWrites == 0 {
		t.Fatal("the motion made no writes while the launch time matched")
	}
	launch = 900 // the process ID now belongs to another process
	positions, sizes := r.ax.positionWrites, r.ax.sizeWrites
	frame := r.ax.frame
	for i := 0; i < 30; i++ {
		r.tick()
	}
	if r.ax.positionWrites != positions || r.ax.sizeWrites != sizes || r.ax.frame != frame {
		t.Fatalf("writes continued after PID reuse: position %d->%d size %d->%d frame %+v->%+v",
			positions, r.ax.positionWrites, sizes, r.ax.sizeWrites, frame, r.ax.frame)
	}
	r.animator.Cancel()
}

// TestAnimatableWindowSkipsOwnProcess ports upstream 2.0.5 canAnimate (d3cded5): a
// window of this process is placed immediately, never animated.
func TestAnimatableWindowSkipsOwnProcess(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	s := &actionSession{animator: r.animator, experimentalWindowAnimations: true}
	other := r.window(7)
	if _, ok := s.animatableWindow(other); !ok {
		t.Fatal("another process's window is not animatable")
	}
	own := r.window(8)
	own.pid = os.Getpid()
	if _, ok := s.animatableWindow(own); ok {
		t.Fatal("this process's window is animatable")
	}
}
