package main

import (
	"errors"
	"math"
	"time"
)

// Port of upstream Rectangle/WindowAnimation/WindowAnimator.swift for the listener's
// single-threaded runtime. Upstream runs the core on a serial worker, with a display link
// for the frame loop and a global mouse monitor. Here the listener loop is the only owner:
// it calls Poll once per loop, and waits no longer than NextDeadline. The core runs with
// AutomaticallyAdvances off, as WindowAnimator constructs it, so this type drives it.
//
// The runtime does not observe lifecycle notifications. Screen changes are seen by
// comparing the display frames at Poll, and a left mouse-down reaches MouseDown through the
// shared mouse event tap. Upstream's preference and config-import notifications map to the
// listener's reload, which calls Finish through the session.

// animationWindow is a window the animator can drive. Each element keeps its own retained
// reference through animationRaw, so a history window can be closed while a motion runs.
type animationWindow interface {
	windowID() (uint32, bool)
	AppBundleID() (string, bool)
	ProcessIdentifier() int
	animationRaw() winAnimWindowRaw
}

// windowAnimatorOptions holds the injected parts of the animator.
type windowAnimatorOptions struct {
	// Enabled is WindowAnimator.enabled: the experimentalWindowAnimations setting and the
	// accessibility and cooperative gates. Required.
	Enabled func() bool
	// DisplayFrames returns the display frames in the flipped top-left space. Nil means none.
	DisplayFrames func() []Rect
	Frontmost     func() (int32, bool)
	// ServerFrame reads the WindowServer frame of a CGWindowID.
	ServerFrame func(windowID uint32) (Rect, bool)
	// MissionControlActive reports whether Mission Control is showing. Nil means no.
	MissionControlActive func() bool
	// IsNativeResizeApp reports whether the application applies its own resize. Nil means no.
	IsNativeResizeApp func(bundle string, known bool) bool
	// Clock is the animation clock in seconds. Nil selects the monotonic clock.
	Clock func() float64
	// FrameInterval is the drive interval in seconds. Zero means 1/60.
	FrameInterval float64
	// LaunchTime reads the launch time of a process, which identifies it across PID reuse.
	// A motion starts only when it reads, and each write is refused once the time changes.
	// Nil disables the identity check.
	LaunchTime func(pid int32) (float64, bool)
}

// windowAnimator owns the direct core and the element of the window it drives.
type windowAnimator struct {
	core               *winAnimDirect
	element            *winAnimAXWindow
	enabled            func() bool
	displayFrames      func() []Rect
	frontmost          func() (int32, bool)
	frontmostPID       int32
	hasFrontmost       bool
	serverFrame        func(windowID uint32) (Rect, bool)
	clock              func() float64
	frameInterval      float64
	nextDrive          float64
	motionStarted      float64
	motionGeneration   uint64
	motionCancelled    func()
	heldPreviewCleanup func()
	screens            []Rect
	nextScreenAt       float64
	// nextFrontmostAt throttles the frontmost-application read, which is an Accessibility call.
	nextFrontmostAt float64
	launchTime      func(pid int32) (float64, bool)
}

// animationEpoch anchors the default clock. time.Since reads the monotonic clock.
var animationEpoch = time.Now()

// newWindowAnimator builds the animator with its core. The core never starts a driver.
func newWindowAnimator(opts windowAnimatorOptions) *windowAnimator {
	a := &windowAnimator{
		enabled:       opts.Enabled,
		displayFrames: opts.DisplayFrames,
		frontmost:     opts.Frontmost,
		serverFrame:   opts.ServerFrame,
		clock:         opts.Clock,
		frameInterval: opts.FrameInterval,
		launchTime:    opts.LaunchTime,
	}
	if a.enabled == nil {
		a.enabled = func() bool { return false }
	}
	if a.clock == nil {
		a.clock = func() float64 { return time.Since(animationEpoch).Seconds() }
	}
	if a.frameInterval <= 0 {
		a.frameInterval = 1.0 / 60
	}
	a.core = newWinAnimDirect(winAnimDirectOptions{
		Enabled:               func() bool { return true },
		Clock:                 a.clock,
		AutomaticallyAdvances: false,
		SmoothResize:          true,
		FrameInterval:         a.frameInterval,
		MissionControlActive:  opts.MissionControlActive,
		ReadServerFrame: func(element winAnimElement) (Rect, bool) {
			id := element.windowID()
			if id == 0 || a.serverFrame == nil {
				return Rect{}, false
			}
			return a.serverFrame(id)
		},
		CrossesDisplays: func(from, to Rect) bool {
			return winAnimCrossesDisplays(from, to, a.displayRects())
		},
		IsNativeResizeApp: opts.IsNativeResizeApp,
	})
	return a
}

// displayRects returns the current display frames, nil when there is no source.
func (a *windowAnimator) displayRects() []Rect {
	if a.displayFrames == nil {
		return nil
	}
	return a.displayFrames()
}

// busy reports whether a motion is running on the element.
func (a *windowAnimator) busy() bool {
	c := a.core
	return a.element != nil && (c.keyboard != nil || c.pendingRelease != nil || c.pendingSettlement != nil || c.animation != nil)
}

// elementFor returns the element for w, keeping one element per window so that the core
// retargets a window it already drives. A different window cancels the previous motion,
// as upstream does, and releases its element.
func (a *windowAnimator) elementFor(w animationWindow, id uint32, launch float64, hasLaunch bool) *winAnimAXWindow {
	pid := w.ProcessIdentifier()
	if el := a.element; el != nil && el.id == id && el.hasPID && el.pidValue == int32(pid) &&
		el.hasLaunch == hasLaunch && el.launch == launch {
		el.rebind(w.animationRaw())
		return el
	}
	a.core.cancel()
	if a.element != nil {
		a.element.release()
		a.element = nil
	}
	bundle, hasBundle := w.AppBundleID()
	a.element = newWinAnimAXWindow(w.animationRaw(), winAnimElementOptions{
		pid:         int32(pid),
		hasPID:      pid > 0,
		bundle:      bundle,
		hasBundle:   hasBundle,
		windowID:    id,
		clock:       a.clock,
		displayRate: a.frameInterval,
		launch:      launch,
		hasLaunch:   hasLaunch,
		launchTime:  a.launchTime,
	})
	return a.element
}

// Animate starts a motion of w to req.To, or retargets the one already running on w. It
// reports false, and does nothing, when animation is off or the window has no CGWindowID,
// which upstream's guard also requires. The caller then places the window directly.
func (a *windowAnimator) Animate(w animationWindow, req winAnimAnimateRequest) bool {
	return a.animate(w, req, nil)
}

func (a *windowAnimator) animate(w animationWindow, req winAnimAnimateRequest, cancelled func()) bool {
	if !a.enabled() {
		return false
	}
	id, ok := w.windowID()
	if !ok || id == 0 {
		return false
	}
	// Upstream's guard completes with .null when the launch time cannot be read. The
	// caller then places the window directly, as it does for a window with no identifier.
	var launch float64
	hasLaunch := false
	if a.launchTime != nil {
		launch, hasLaunch = a.launchTime(int32(w.ProcessIdentifier()))
		if !hasLaunch {
			return false
		}
	}
	if a.frontmost != nil {
		a.frontmostPID, a.hasFrontmost = a.frontmost()
		a.nextFrontmostAt = a.clock() + 0.1
	}
	a.cancelMotionReport()
	el := a.elementFor(w, id, launch, hasLaunch)
	el.prepare(a.frameInterval)
	if !a.busy() {
		a.screens = a.displayRects()
	}
	a.nextDrive = 0
	if req.ReleasedSnap {
		target := req.To
		req.ReleasedSnapFallback = func() Rect {
			achieved, err := el.raw.applyAchieved(target)
			var constrained *constrainedPlacementError
			if err == nil || errors.As(err, &constrained) {
				return achieved
			}
			return winAnimNullFrame
		}
	}
	a.dismissHeldPreview()
	a.motionGeneration++
	a.motionStarted = a.clock()
	if cancelled != nil {
		a.motionCancelled = cancelled
		completion := req.Completion
		generation := a.motionGeneration
		req.Completion = func(actual Rect) {
			if generation == a.motionGeneration {
				a.motionCancelled = nil
			}
			completion(actual)
		}
	}
	a.core.animate(el, req)
	if !a.busy() {
		a.cancelMotionReport()
	}
	return true
}

// Cancellation in the animation core deliberately leaves completion untouched.
func (a *windowAnimator) cancelMotionReport() {
	if cancelled := a.motionCancelled; cancelled != nil {
		a.motionCancelled = nil
		cancelled()
	}
}

// holdPreviewForNewMotion ties preview cleanup to a motion started since generation.
// It returns false for synchronous placements and rejected animation requests.
func (a *windowAnimator) holdPreviewForNewMotion(generation uint64, done func()) bool {
	if a.motionGeneration == generation || !a.busy() {
		return false
	}
	a.heldPreviewCleanup = done
	return true
}

func (a *windowAnimator) dismissHeldPreview() {
	if done := a.heldPreviewCleanup; done != nil {
		a.heldPreviewCleanup = nil
		done()
	}
}

// LogicalFrame returns the frame that w is moving to while the animator drives it. It is
// the destination of the running motion, so history reads the window's destination, not an
// intermediate frame. It reports false when no motion runs on w.
func (a *windowAnimator) LogicalFrame(w animationWindow) (Rect, bool) {
	id, ok := w.windowID()
	if !ok || a.element == nil || a.element.id != id || a.element.pidValue != int32(w.ProcessIdentifier()) {
		return Rect{}, false
	}
	return a.core.destination(a.element)
}

// Poll advances the running motion when a frame is due, and checks the environment. A
// disabled setting finishes the motion. A changed display layout cancels it, as
// upstream's WindowAnimator does on didChangeScreenParameters. Activation of another
// application cancels the motion, including when the target started in the background.
func (a *windowAnimator) Poll() {
	defer func() {
		if !a.busy() {
			a.cancelMotionReport()
			a.dismissHeldPreview()
		}
	}()
	if !a.busy() {
		return
	}
	now := a.clock()
	if !a.enabled() {
		a.Finish()
		return
	}
	if a.displayFrames != nil && now >= a.nextScreenAt {
		a.nextScreenAt = now + 0.25
		rects := a.displayRects()
		if rects != nil && a.screens != nil && !sameRects(rects, a.screens) {
			a.screens = rects
			a.Cancel()
			return
		}
		if rects != nil {
			a.screens = rects
		}
	}
	if a.frontmost != nil && now >= a.nextFrontmostAt {
		a.nextFrontmostAt = now + 0.1
		if pid, ok := a.frontmost(); ok {
			if a.hasFrontmost && pid != a.frontmostPID {
				a.core.cancelIfTargetDiffers(&pid)
			}
			a.frontmostPID, a.hasFrontmost = pid, true
		}
	}
	if !a.busy() || now < a.nextDrive {
		return
	}
	a.nextDrive = now + a.frameInterval
	// Per tick, as upstream's tick: the budget deadline is one frame away and the
	// verification time is now. The core reads both through the element.
	if el := a.element; el != nil {
		deadline := now + a.frameInterval
		el.budget.deadline = &deadline
		verification := now
		el.st.verificationTime = &verification
		el.st.yieldRequested = false
		el.resizeWork = 0
	}
	a.core.drive(nil)
}

// NextDeadline returns how long the listener may wait before the next frame is due. It
// reports false when no motion is running, so the loop keeps its normal wait.
func (a *windowAnimator) NextDeadline() (time.Duration, bool) {
	if !a.busy() {
		return 0, false
	}
	wait := a.nextDrive - a.clock()
	if wait < 0 {
		wait = 0
	}
	return time.Duration(wait * float64(time.Second)), true
}

// MouseDown cancels a motion that was already running when the click occurred.
// The event timestamp and animation clock use the same system uptime in the listener.
func (a *windowAnimator) MouseDown(timestamp float64) {
	if timestamp >= a.motionStarted {
		a.Cancel()
	}
}

// Cancel stops the running motion and leaves the window where it is. Upstream's cancel().
func (a *windowAnimator) Cancel() {
	a.core.cancel()
	a.cancelMotionReport()
	a.dismissHeldPreview()
}

// CancelFor cancels the motion when it is on w, as upstream's cancel(for:) does.
func (a *windowAnimator) CancelFor(w animationWindow) {
	if id, ok := w.windowID(); ok && a.element != nil && a.element.id == id && a.element.pidValue == int32(w.ProcessIdentifier()) {
		a.Cancel()
	}
}

// Finish jumps the running motion to its destination. Upstream's finish().
func (a *windowAnimator) Finish() {
	a.core.finish()
	a.cancelMotionReport()
	a.dismissHeldPreview()
}

// Close cancels any motion and releases the element's window reference.
func (a *windowAnimator) Close() {
	a.Cancel()
	if a.element != nil {
		a.element.release()
		a.element = nil
	}
}

// sameRects reports whether two display lists hold the same frames in order.
func sameRects(a, b []Rect) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if math.Abs(a[i].X-b[i].X) > 0.5 || math.Abs(a[i].Y-b[i].Y) > 0.5 ||
			math.Abs(a[i].Width-b[i].Width) > 0.5 || math.Abs(a[i].Height-b[i].Height) > 0.5 {
			return false
		}
	}
	return true
}
