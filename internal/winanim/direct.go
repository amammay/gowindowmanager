package winanim

import (
	"github.com/amammay/gowindowmanager/internal/geometry"
)

// Port of upstream Rectangle/WindowAnimation/DirectWindowAnimator.swift: the core that
// moves a window through Accessibility frame writes. It holds the frame animation, the
// keyboard motion, the released-snap wait, the resize pause and the settlement, and
// the handoffs between them.
//
// This file holds the core's construction, cancel and finish. Active state and
// handoffs are in transitions.go. The rest of the
// core is split by concern: surface.go (the element and driver
// interfaces), _advance.go and _readback.go (each frame and its window reads),
// _driving.go (the frame loop), _animate.go (request routing and the released snap),
// _keyboard_session.go and _keyboard_drive.go, _frame_drive.go, _pause_drive.go and
// _pending_settlement.go.
//
// Injected rather than ported here:
//   - the window element (element): AX reads and writes, and the constrained
//     write, which upstream keeps on WindowAnimationElement, so the element's native
//     implementation is the runtime's job;
//   - the WindowServer frame reader, the clock, the Mission Control check, the display
//     transition check and the native resize application list;
//   - the driver (Driver), which is the display link or timer, the screen-change
//     and mouse-down observers.
//
// Diagnostics events are not ported. Upstream's serverFrame and minimumHint closures
// are the element's own methods here (serverFrame stays injected, as upstream's init
// parameter is). Elements must be pointers, because the core compares them with ==,
// as upstream compares window identity. Times are seconds on the injected clock. A
// non-finite Rect stands in for CGRect.null, as in the rest of the window animation port.

// directOptions holds the constructor arguments of upstream DirectWindowAnimator.
// Nil function fields take upstream's defaults where the default needs no native code,
// and otherwise the value that does nothing: an enabled core, no Mission Control, no
// display transition and no native resize application.
type directOptions struct {
	// Enabled reports whether animation is on. Nil means on.
	Enabled func() bool
	// Clock is the animation clock. Required.
	Clock func() float64
	// AutomaticallyAdvances, when false, means the core never starts a driver: the owner
	// calls advance. WindowAnimator constructs the core this way.
	AutomaticallyAdvances bool
	// SmoothResize uses the resize curve for motions that change size.
	SmoothResize bool
	// FrameInterval is the initial drive interval in seconds. Zero means 1/60.
	FrameInterval float64
	// MissionControlActive reports whether Mission Control is showing. Nil means no.
	MissionControlActive func() bool
	// ReadServerFrame reads the WindowServer frame, false when the window has no entry.
	ReadServerFrame func(element element) (geometry.Rect, bool)
	// CrossesDisplays reports whether a released snap's origin and destination lie on
	// different displays. Nil means no.
	CrossesDisplays func(from, to geometry.Rect) bool
	// IsNativeResizeApp reports whether the application applies its own resize, given
	// the bundle identifier and whether it is known. Nil means no.
	IsNativeResizeApp func(bundle string, known bool) bool
	// Driver runs the frame loop when AutomaticallyAdvances is set. Nil means none.
	Driver Driver
}

// direct ports DirectWindowAnimator. Use newDirect. It is not safe for
// concurrent use: the owner calls it from one worker.
type direct struct {
	activity             activity
	lastDrivenAt         *float64
	drivingInterval      float64
	advancing            bool
	generation           uint64
	intent               uint64
	lastEnvironmentCheck float64

	enabled               func() bool
	clock                 func() float64
	smoothResize          bool
	automaticallyAdvances bool
	missionControlActive  func() bool
	readServerFrame       func(element element) (geometry.Rect, bool)
	crossesDisplays       func(from, to geometry.Rect) bool
	isNativeResizeApp     func(bundle string, known bool) bool
	driver                Driver
}

// newDirect ports DirectWindowAnimator.init. It panics when the clock is nil,
// because the core cannot run without one.
func newDirect(opts directOptions) *direct {
	if opts.Clock == nil {
		panic("newDirect: a clock is required")
	}
	c := &direct{
		drivingInterval:       1.0 / 60,
		enabled:               opts.Enabled,
		clock:                 opts.Clock,
		smoothResize:          opts.SmoothResize,
		automaticallyAdvances: opts.AutomaticallyAdvances,
		missionControlActive:  opts.MissionControlActive,
		readServerFrame:       opts.ReadServerFrame,
		crossesDisplays:       opts.CrossesDisplays,
		isNativeResizeApp:     opts.IsNativeResizeApp,
		driver:                opts.Driver,
	}
	if c.enabled == nil {
		c.enabled = func() bool { return true }
	}
	if opts.FrameInterval > 0 {
		c.drivingInterval = opts.FrameInterval
	}
	return c
}

// placementEqual reports whether two placements are equal, as the synthesized
// Equatable of upstream WindowAnimationPlacement does.
func placementEqual(a, b Placement) bool {
	if a.screenFrame != b.screenFrame || a.constrainToScreen != b.constrainToScreen || a.gap != b.gap {
		return false
	}
	if (a.sharedEdges == nil) != (b.sharedEdges == nil) {
		return false
	}
	return a.sharedEdges == nil || *a.sharedEdges == *b.sharedEdges
}

// isWindow reports whether element is the window the core is driving. Upstream's window == element.
func (c *direct) isWindow(element element) bool {
	return c.activity.window != nil && c.activity.window == element
}

// environmentIsSafe ports the environment check of upstream: no Mission Control.
func (c *direct) environmentIsSafe() bool {
	return c.missionControlActive == nil || !c.missionControlActive()
}

// isNativeResize reports whether the element's application applies its own resize.
func (c *direct) isNativeResize(element element) bool {
	if c.isNativeResizeApp == nil {
		return false
	}
	bundle, known := element.bundleIdentifier()
	return c.isNativeResizeApp(bundle, known)
}

// minimumHint returns the element's minimum size hint, nil when none.
func (c *direct) minimumHint(element element) *Size {
	size, ok := element.minimumSize()
	if !ok {
		return nil
	}
	return &size
}

// destination ports DirectWindowAnimator.destination(for:).
func (c *direct) destination(element element) (geometry.Rect, bool) {
	if !c.isWindow(element) {
		return geometry.Rect{}, false
	}
	return c.activity.destination()
}

// cancelFor ports DirectWindowAnimator.cancel(for:).
func (c *direct) cancelFor(element element) {
	if c.isWindow(element) {
		c.cancel()
	}
}

// cancel ports DirectWindowAnimator.cancel(). It runs the cleanup of the active motion
// and never calls its completion.
func (c *direct) cancel() {
	c.cancelKeyboard()
	if c.activity.pendingRelease != nil {
		c.clearPendingRelease()
	}
	if c.activity.pendingSettlement != nil {
		c.clearSettlement()
	}
	if c.activity.animation != nil {
		c.activity.animation.cancel()
	}
}

// cancelIfTargetDiffers ports DirectWindowAnimator.cancelIfTargetDiffers(from:). A nil
// pid, or a window whose pid is unknown, never cancels.
func (c *direct) cancelIfTargetDiffers(pid *int32) {
	if pid == nil || c.activity.window == nil {
		return
	}
	if targetPID, ok := c.activity.window.pid(); ok && *pid != targetPID {
		c.cancel()
	}
}

// finish ports DirectWindowAnimator.finish(). It jumps the active motion to its
// destination, or completes the pending settlement without a frame.
func (c *direct) finish() {
	if c.activity.keyboard != nil {
		c.finishKeyboard()
		if c.activity.pendingSettlement != nil {
			c.completeSettlement(nullFrame)
		}
		return
	}
	if pending := c.activity.pendingRelease; pending != nil {
		c.clearPendingRelease()
		pending.fallback()
	} else if c.activity.pendingSettlement != nil {
		c.completeSettlement(nullFrame)
	} else if c.activity.animation != nil {
		c.activity.animation.finish()
		// An explicit finish must not leave a newly created settlement attached to the next window's animation.
		if c.activity.pendingSettlement != nil {
			c.completeSettlement(nullFrame)
		}
	}
}

// mouseDown ports DirectWindowAnimator.mouseDown(). A new grab cancels a motion that
// has not written yet, and finishes a running frame animation.
func (c *direct) mouseDown() {
	if c.activity.keyboard != nil || c.activity.pendingRelease != nil || c.activity.pendingSettlement != nil {
		c.cancel()
	} else {
		c.finish()
	}
}
