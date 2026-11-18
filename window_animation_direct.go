package main

import "math"

// Port of upstream Rectangle/WindowAnimation/DirectWindowAnimator.swift: the core that
// moves a window through Accessibility frame writes. It holds the frame animation, the
// keyboard motion, the released-snap wait, the resize pause and the settlement, and
// the handoffs between them.
//
// Injected rather than ported here:
//   - the window element (winAnimElement): AX reads and writes, and the constrained
//     write, which upstream keeps on WindowAnimationElement, so the element's native
//     implementation is the runtime's job;
//   - the WindowServer frame reader, the clock, the Mission Control check, the display
//     transition check and the native resize application list;
//   - the driver (winAnimDriver), which is the display link or timer, the screen-change
//     and mouse-down observers.
//
// Diagnostics events are not ported. Upstream's serverFrame and minimumHint closures
// are the element's own methods here (serverFrame stays injected, as upstream's init
// parameter is). Elements must be pointers, because the core compares them with ==,
// as upstream compares window identity. Times are seconds on the injected clock. A
// non-finite Rect stands in for CGRect.null, as in the rest of the window animation port.

// winAnimNullFrame stands in for CGRect.null. Use winAnimValid to test a frame.
var winAnimNullFrame = Rect{X: math.Inf(1), Y: math.Inf(1)}

// winAnimAXResult is the result of an Accessibility write, with the raw AXError values.
type winAnimAXResult int32

const (
	winAnimAXSuccess        winAnimAXResult = 0
	winAnimAXFailure        winAnimAXResult = -25200
	winAnimAXCannotComplete winAnimAXResult = -25204
)

// winAnimReadCache holds readbacks reused within one advance. A write clears the reads
// it affects. A nil field is not read. Upstream WindowAnimationReadCache.
type winAnimReadCache struct {
	position *winAnimPoint
	size     *winAnimSize
	server   *Rect
}

// invalidate ports WindowAnimationReadCache.invalidate.
func (c *winAnimReadCache) invalidate() {
	c.position, c.size, c.server = nil, nil, nil
}

// winAnimWindowState is the per-window animation state that upstream keeps as stored
// properties of WindowAnimationElement. The core reads and writes it, and so do the
// element's native writes, so each element embeds one. Use newWinAnimWindowState.
type winAnimWindowState struct {
	reads              *winAnimReadCache
	policy             *winAnimWritePolicy
	sizeInterval       float64
	lastSizeWrite      float64
	sizeDeferred       bool
	needsPositionStep  bool
	verificationTime   *float64
	intermediateStep   bool
	yieldRequested     bool
	needsRecovery      bool
	observedFrame      *Rect
	observedAt         float64
	expectedOrigin     *winAnimPoint
	needsFreshGeometry bool
	resizeNotified     bool
	destination        *Rect
	edgeProbeSent      bool
	resizeResponse     winAnimResizeResponse
	motionApplied      bool
}

// newWinAnimWindowState returns upstream's initial values for the stored properties.
func newWinAnimWindowState() winAnimWindowState {
	return winAnimWindowState{
		lastSizeWrite:  math.Inf(-1),
		observedAt:     math.Inf(-1),
		resizeResponse: newWinAnimResizeResponse(),
		motionApplied:  true,
	}
}

// winAnimElement is the window the core drives. It mirrors the members of
// WindowAnimationElement that DirectWindowAnimator uses. Frame reads are AX reads.
// The writes and the constrained write are native, and their pure policy (the size
// deferral, the observed-frame path and the probes) stays with the element.
type winAnimElement interface {
	// windowID is the CGWindowID, or 0 when none is vended. The core does not read it.
	windowID() uint32
	// pid is the owning process, false when unknown. Upstream's pid_t?.
	pid() (int32, bool)
	// bundleIdentifier is the bundle identifier, false when unknown. Upstream's String?.
	bundleIdentifier() (string, bool)
	// isFullScreen reports the full-screen state. Unknown is false.
	isFullScreen() bool
	// minimumSize is the minimum size hint read before the animation, false when none.
	minimumSize() (winAnimSize, bool)
	// frame is the AX frame, or a non-finite Rect when it cannot be read.
	frame() Rect
	// size is the AX size, false when it cannot be read.
	size() (winAnimSize, bool)
	// state is the element's animation state. It must return the same storage each time.
	state() *winAnimWindowState
	// animationAllowsSizeRead reports whether a size read fits this frame's budget.
	animationAllowsSizeRead(reservingMotion bool) bool
	// writeAnimationPosition and writeAnimationSize clear the element's reads they affect.
	writeAnimationPosition(position winAnimPoint) winAnimAXResult
	writeAnimationSize(size winAnimSize) winAnimAXResult
	// setFrame is AccessibilityElement.setFrame: size first if adjustSizeFirst, position
	// if adjustPosition, then size again.
	setFrame(frame Rect, adjustSizeFirst, adjustPosition bool)
	// setAnimationFrame writes one frame without readback: size, then position unless
	// resizeOnly. It reports whether both writes succeeded.
	setAnimationFrame(frame Rect, resizeOnly bool) bool
	// setConstrainedAnimationFrame is WindowAnimationElement.setConstrainedAnimationFrame.
	// It returns the frame the window achieved, and false when the write did not take.
	setConstrainedAnimationFrame(frame Rect, placement winAnimPlacement, origin Rect, progress float64,
		previousFrame *Rect, maximumCorrection float64) (Rect, bool)
	// beginAnimatedAdjustment keeps the application's Enhanced UI policy for the whole
	// animation, and returns the function that restores it.
	beginAnimatedAdjustment() func()
}

// winAnimDriver runs the frame loop, which upstream's startDriving and stopDriving set up
// with a display link or a timer. start is called when a motion begins, with the
// destination of the active motion (winAnimNullFrame when there is none), and returns
// the display's maximum frame rate, or 0 when it is unknown. The core then drives at
// that rate, capped at 120 and 60 by default. stop ends the loop. The runtime also
// wires the screen-change notification to finish and the left mouse-down to mouseDown,
// and calls drive from its timer.
type winAnimDriver interface {
	start(destination Rect) int
	stop()
}

// winAnimDirectOptions holds the constructor arguments of upstream DirectWindowAnimator.
// Nil function fields take upstream's defaults where the default needs no native code,
// and otherwise the value that does nothing: an enabled core, no Mission Control, no
// display transition and no native resize application.
type winAnimDirectOptions struct {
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
	ReadServerFrame func(element winAnimElement) (Rect, bool)
	// CrossesDisplays reports whether a released snap's origin and destination lie on
	// different displays. Nil means no.
	CrossesDisplays func(from, to Rect) bool
	// IsNativeResizeApp reports whether the application applies its own resize, given
	// the bundle identifier and whether it is known. Nil means no.
	IsNativeResizeApp func(bundle string, known bool) bool
	// Driver runs the frame loop when AutomaticallyAdvances is set. Nil means none.
	Driver winAnimDriver
}

// winAnimAnimateRequest holds the arguments of upstream DirectWindowAnimator.animate.
type winAnimAnimateRequest struct {
	// From is the starting frame. Nil reads the element's frame.
	From *Rect
	// To is the destination frame.
	To Rect
	// Duration is in seconds. Zero selects winAnimCurveDuration.
	Duration float64
	// ResizeOnly animates the size and leaves the position alone.
	ResizeOnly bool
	// ReleasedSnap waits for WindowServer to settle, then animates from the frame it reports.
	ReleasedSnap bool
	// ReleasedSnapFallback places the window immediately when a released snap cannot animate.
	// Nil completes with a null frame.
	ReleasedSnapFallback func() Rect
	// Placement places the window at the end of the motion. Nil moves it directly.
	Placement *winAnimPlacement
	// Profile is the standard or keyboard profile.
	Profile winAnimProfile
	// Offset is added to every frame. Nil is zero.
	Offset func() winAnimPoint
	// Curve maps progress to eased progress. Nil is winAnimCurveValue.
	Curve func(progress float64) float64
	// Completion receives the placed frame, or a null frame when the window was not
	// placed. It is not called when the animation is cancelled or replaced.
	Completion func(Rect)
}

// winAnimPendingRelease is the released-snap wait, upstream's PendingRelease.
type winAnimPendingRelease struct {
	destination Rect
	stability   *winAnimReleasedSnapStability
	start       func(origin Rect)
	fallback    func()
}

// winAnimPendingSettlement is the settlement after a motion, upstream's PendingSettlement.
type winAnimPendingSettlement struct {
	destination Rect
	origin      Rect
	placement   winAnimPlacement
	stability   *winAnimSettlement
	cleanup     func()
	completion  func(Rect)
}

// winAnimTimedWrite is one recent keyboard write, with its velocity.
type winAnimTimedWrite struct {
	time     float64
	values   [4]float64
	velocity [4]float64
}

// winAnimKeyboardSession is one keyboard motion, upstream's KeyboardSession.
type winAnimKeyboardSession struct {
	minimumHint      *winAnimSize
	motion           winAnimKeyboardMotion
	placement        winAnimPlacement
	completion       func(Rect)
	cleanup          func()
	previousFrame    Rect
	lastSampledFrame *Rect
	lastWriteTime    float64
	visualTime       float64
	lastTick         float64
	sizeFeedback     winAnimSizeFeedback
	resizePause      winAnimResizePause
	handoff          winAnimHandoff
	recentWrites     []winAnimTimedWrite
}

// newWinAnimKeyboardSession ports KeyboardSession.init.
func newWinAnimKeyboardSession(origin, destination Rect, placement winAnimPlacement, at float64,
	cleanup func(), completion func(Rect)) *winAnimKeyboardSession {
	return &winAnimKeyboardSession{
		motion:        newWinAnimKeyboardMotion(origin, destination, [4]float64{}, at, [4]float64{2, 2, 2, 2}),
		placement:     placement,
		cleanup:       cleanup,
		completion:    completion,
		previousFrame: origin,
		lastWriteTime: at,
		visualTime:    at,
		lastTick:      at,
	}
}

// winAnimDirect ports DirectWindowAnimator. Use newWinAnimDirect. It is not safe for
// concurrent use: the owner calls it from one worker.
type winAnimDirect struct {
	window               winAnimElement
	keyboard             *winAnimKeyboardSession
	settlementIsKeyboard bool
	animation            *winAnimFrameAnimation
	pendingRelease       *winAnimPendingRelease
	pendingSettlement    *winAnimPendingSettlement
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
	readServerFrame       func(element winAnimElement) (Rect, bool)
	crossesDisplays       func(from, to Rect) bool
	isNativeResizeApp     func(bundle string, known bool) bool
	driver                winAnimDriver
}

// newWinAnimDirect ports DirectWindowAnimator.init. It panics when the clock is nil,
// because the core cannot run without one.
func newWinAnimDirect(opts winAnimDirectOptions) *winAnimDirect {
	if opts.Clock == nil {
		panic("newWinAnimDirect: a clock is required")
	}
	c := &winAnimDirect{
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

// winAnimPlacementEqual reports whether two placements are equal, as the synthesized
// Equatable of upstream WindowAnimationPlacement does.
func winAnimPlacementEqual(a, b winAnimPlacement) bool {
	if a.screenFrame != b.screenFrame || a.constrainToScreen != b.constrainToScreen || a.gap != b.gap {
		return false
	}
	if (a.sharedEdges == nil) != (b.sharedEdges == nil) {
		return false
	}
	return a.sharedEdges == nil || *a.sharedEdges == *b.sharedEdges
}

// winAnimDriverFrameRate returns the rate the driver runs at: the display's maximum
// frame rate capped at 120, or 60 when it is unknown. Upstream startDriving.
func winAnimDriverFrameRate(maximum int) int {
	if maximum <= 0 {
		return 60
	}
	return min(120, maximum)
}

// isWindow reports whether element is the window the core is driving. Upstream's window == element.
func (c *winAnimDirect) isWindow(element winAnimElement) bool {
	return c.window != nil && c.window == element
}

// environmentIsSafe ports the environment check of upstream: no Mission Control.
func (c *winAnimDirect) environmentIsSafe() bool {
	return c.missionControlActive == nil || !c.missionControlActive()
}

// isNativeResize reports whether the element's application applies its own resize.
func (c *winAnimDirect) isNativeResize(element winAnimElement) bool {
	if c.isNativeResizeApp == nil {
		return false
	}
	bundle, known := element.bundleIdentifier()
	return c.isNativeResizeApp(bundle, known)
}

// minimumHint returns the element's minimum size hint, nil when none.
func (c *winAnimDirect) minimumHint(element winAnimElement) *winAnimSize {
	size, ok := element.minimumSize()
	if !ok {
		return nil
	}
	return &size
}

// serverFrame ports the private DirectWindowAnimator.serverFrame. It reuses a reading
// from the current advance, and returns nil when the window has no WindowServer entry.
func (c *winAnimDirect) serverFrame(element winAnimElement) *Rect {
	st := element.state()
	if st.reads != nil && st.reads.server != nil {
		return st.reads.server
	}
	if c.readServerFrame == nil {
		return nil
	}
	frame, ok := c.readServerFrame(element)
	if !ok {
		return nil
	}
	if st.reads != nil {
		st.reads.server = &frame
	}
	return &frame
}

// destination ports DirectWindowAnimator.destination(for:).
func (c *winAnimDirect) destination(element winAnimElement) (Rect, bool) {
	if !c.isWindow(element) {
		return Rect{}, false
	}
	if c.pendingRelease != nil {
		return c.pendingRelease.destination, true
	}
	if c.pendingSettlement != nil {
		return c.pendingSettlement.destination, true
	}
	if c.keyboard != nil {
		return c.keyboard.motion.destination, true
	}
	if c.animation != nil {
		return c.animation.destination, true
	}
	return Rect{}, false
}

// cancelFor ports DirectWindowAnimator.cancel(for:).
func (c *winAnimDirect) cancelFor(element winAnimElement) {
	if c.isWindow(element) {
		c.cancel()
	}
}

// cancel ports DirectWindowAnimator.cancel(). It runs the cleanup of the active motion
// and never calls its completion.
func (c *winAnimDirect) cancel() {
	if s := c.keyboard; s != nil {
		c.keyboard = nil
		c.window = nil
		c.stopDriving()
		s.cleanup()
	}
	if c.pendingRelease != nil {
		c.clearPendingRelease()
	}
	if c.pendingSettlement != nil {
		c.clearSettlement()
	}
	if c.animation != nil {
		c.animation.cancel()
	}
}

// cancelIfTargetDiffers ports DirectWindowAnimator.cancelIfTargetDiffers(from:). A nil
// pid, or a window whose pid is unknown, never cancels.
func (c *winAnimDirect) cancelIfTargetDiffers(pid *int32) {
	if pid == nil || c.window == nil {
		return
	}
	if targetPID, ok := c.window.pid(); ok && *pid != targetPID {
		c.cancel()
	}
}

// finish ports DirectWindowAnimator.finish(). It jumps the active motion to its
// destination, or completes the pending settlement without a frame.
func (c *winAnimDirect) finish() {
	if c.keyboard != nil {
		c.finishKeyboard()
		if c.pendingSettlement != nil {
			c.completeSettlement(winAnimNullFrame)
		}
		return
	}
	if pending := c.pendingRelease; pending != nil {
		c.clearPendingRelease()
		pending.fallback()
	} else if c.pendingSettlement != nil {
		c.completeSettlement(winAnimNullFrame)
	} else if c.animation != nil {
		c.animation.finish()
		// An explicit finish must not leave a newly created settlement attached to the next window's animation.
		if c.pendingSettlement != nil {
			c.completeSettlement(winAnimNullFrame)
		}
	}
}

// mouseDown ports DirectWindowAnimator.mouseDown(). A new grab cancels a motion that
// has not written yet, and finishes a running frame animation.
func (c *winAnimDirect) mouseDown() {
	if c.keyboard != nil || c.pendingRelease != nil || c.pendingSettlement != nil {
		c.cancel()
	} else {
		c.finish()
	}
}

// drive ports DirectWindowAnimator.drive(targetTimestamp:). The runtime's timer calls it
// with the deadline already converted to this clock, or nil. It skips a call within
// 90% of the drive interval.
func (c *winAnimDirect) drive(deadline *float64) {
	now := c.clock()
	if c.lastDrivenAt != nil && now-*c.lastDrivenAt < c.drivingInterval*0.9 {
		return
	}
	last := now
	c.lastDrivenAt = &last
	if c.window != nil {
		c.window.state().resizeResponse.frameInterval = c.drivingInterval
	}
	presentation := winAnimSampleTime(now, deadline, c.drivingInterval)
	c.advance(now, &presentation)
}

// advance ports DirectWindowAnimator.advance(at:presentationTime:). It reads the window,
// then moves the active motion one step, or waits for the released snap. The owner calls
// it; it is not reentrant, and a nested call returns at once.
func (c *winAnimDirect) advance(at float64, presentationTime *float64) {
	if c.advancing {
		return
	}
	c.advancing = true
	observed := c.window
	var st *winAnimWindowState
	var deferredResize *winAnimSize
	if observed != nil {
		st = observed.state()
		st.reads = &winAnimReadCache{}
		st.intermediateStep = c.animation != nil || c.keyboard != nil
	}
	defer func() {
		if observed != nil && c.isWindow(observed) && deferredResize != nil {
			if pending, ok := st.resizeResponse.pendingSize(); ok && pending == *deferredResize &&
				st.resizeNotified && !st.needsRecovery && observed.animationAllowsSizeRead(false) {
				c.acknowledgeResize(observed, at)
			}
		}
		if observed != nil {
			st.reads = nil
			st.intermediateStep = false
		}
		c.advancing = false
	}()

	if observed != nil && st.intermediateStep {
		now := at
		if st.verificationTime != nil {
			now = *st.verificationTime
		}
		if _, ok := st.resizeResponse.pendingSize(); !ok {
			st.resizeNotified = false
		}
		response := st.resizeResponse
		age := now - st.observedAt
		needsGrowth := false
		if st.observedFrame != nil {
			size := response.planningSize(winAnimSizeOf(*st.observedFrame), now)
			if st.destination != nil {
				needsGrowth = st.destination.Width > size.Width+0.5 || st.destination.Height > size.Height+0.5
			}
		}
		growthReadbackDue := needsGrowth && age > response.freshnessInterval() && !response.hasRecentAcceptance(now)
		_, hasPending := response.pendingSize()
		resizeResponseDue := st.resizeNotified && hasPending && age >= response.frameInterval
		if !st.yieldRequested && (st.observedFrame == nil || st.needsRecovery || st.needsFreshGeometry ||
			resizeResponseDue || growthReadbackDue || age >= response.readbackInterval()) {
			if actual := c.serverFrame(observed); actual != nil && winAnimValid(*actual) {
				frame := *actual
				st.observedFrame = &frame
				st.observedAt = now
				st.expectedOrigin = nil
				progressed := st.resizeResponse.observe(winAnimSizeOf(frame), now)
				st.needsRecovery = false
				st.needsFreshGeometry = false
				// An unchanged readback must not consume a resize notification.
				if _, stillPending := st.resizeResponse.pendingSize(); progressed || !stillPending {
					st.resizeNotified = false
				}
			} else {
				st.observedFrame = nil
			}
		} else if st.expectedOrigin != nil {
			// Successful position writes are usable between bounded samples. An
			// unacknowledged size is never substituted for the observed size.
			if st.observedFrame != nil {
				st.observedFrame.X = st.expectedOrigin.X
				st.observedFrame.Y = st.expectedOrigin.Y
			}
		}
		if pending, ok := st.resizeResponse.pendingSize(); ok && st.resizeNotified &&
			st.observedFrame != nil && !st.needsRecovery {
			// Server geometry can satisfy the notification without an AX round trip. A
			// slower fallback must leave enough time for the window to move.
			if observed.animationAllowsSizeRead(true) {
				c.acknowledgeResize(observed, now)
			} else {
				deferredResize = &pending
			}
		}
	} else if observed != nil && st.policy != nil {
		policy := *st.policy
		st.observedFrame = nil
		verificationTime := at
		if st.verificationTime != nil {
			verificationTime = *st.verificationTime
		}
		policy.now = verificationTime
		if policy.needsVerification() {
			actual := observed.frame()
			if st.yieldRequested {
				return
			}
			policy.observe(actual, c.serverFrame(observed), verificationTime)
		}
		st.policy = &policy
	}

	if at-c.lastEnvironmentCheck >= 0.1 {
		c.lastEnvironmentCheck = at
		if !c.environmentIsSafe() {
			c.cancel()
			return
		}
	}
	if !c.enabled() {
		c.finish()
		return
	}

	presentation := at
	if presentationTime != nil {
		presentation = *presentationTime
	}

	if pending := c.pendingSettlement; pending != nil && c.window != nil {
		window := c.window
		actual := window.frame()
		server := c.serverFrame(window)
		decision := pending.stability.observe(actual, server, pending.destination, pending.placement,
			pending.origin, c.clock())
		switch decision.kind {
		case winAnimSettlementWaiting:
		case winAnimSettlementRetrySize:
			if window.writeAnimationSize(winAnimSizeOf(pending.destination)) != winAnimAXSuccess {
				c.completeSettlement(winAnimNullFrame)
			}
		case winAnimSettlementRetrySizeAt:
			// Retry the size at this small offset only. Aligning the achieved size here
			// would bypass the settlement trajectory.
			if window.writeAnimationPosition(decision.position) != winAnimAXSuccess ||
				window.writeAnimationSize(winAnimSizeOf(pending.destination)) != winAnimAXSuccess {
				c.completeSettlement(winAnimNullFrame)
				return
			}
		case winAnimSettlementAlign:
			if window.writeAnimationPosition(winAnimPoint{X: decision.frame.X, Y: decision.frame.Y}) != winAnimAXSuccess {
				c.completeSettlement(winAnimNullFrame)
			}
		case winAnimSettlementComplete:
			c.completeSettlement(decision.frame)
		case winAnimSettlementFailed:
			c.completeSettlement(winAnimNullFrame)
		}
		return
	}
	if pending := c.pendingRelease; pending != nil && c.window != nil {
		ax := c.window.frame()
		server := c.serverFrame(c.window)
		decision := pending.stability.observe(ax, server, at)
		if decision == winAnimReleasedSnapWaiting {
			return
		}
		c.clearPendingRelease()
		if decision == winAnimReleasedSnapReady {
			pending.start(ax)
		} else {
			pending.fallback()
		}
		return
	}
	if c.keyboard != nil {
		c.advanceKeyboard(at, presentation)
	} else if c.animation != nil {
		c.animation.tick(presentation)
	}
}

// acknowledgeResize ports DirectWindowAnimator.acknowledgeResize. The resize stays
// pending until WindowServer confirms it, even after AX accepts the write.
func (c *winAnimDirect) acknowledgeResize(element winAnimElement, at float64) {
	size, ok := element.size()
	if !ok {
		return
	}
	st := element.state()
	if !st.resizeResponse.acknowledge(size, at) {
		return
	}
	st.resizeNotified = false
}

// animate ports DirectWindowAnimator.animate. It replaces the active motion of any
// window, starting from the frame it has now, and it makes the requested window the
// active one.
func (c *winAnimDirect) animate(element winAnimElement, req winAnimAnimateRequest) {
	completion := req.Completion
	if completion == nil {
		completion = func(Rect) {}
	}
	duration := req.Duration
	if duration == 0 {
		duration = winAnimCurveDuration
	}
	offset := req.Offset
	if offset == nil {
		offset = func() winAnimPoint { return winAnimPoint{} }
	}
	curve := req.Curve
	if curve == nil {
		curve = winAnimCurveValue
	}

	c.generation++
	generation := c.generation
	c.intent = generation
	st := element.state()
	policy := newWinAnimWritePolicy()
	st.policy = &policy
	st.resizeResponse = newWinAnimResizeResponse()
	st.observedFrame = nil
	st.observedAt = math.Inf(-1)
	st.expectedOrigin = nil
	st.needsFreshGeometry = false
	st.resizeNotified = false
	destination := req.To
	st.destination = &destination
	st.edgeProbeSent = false
	st.needsPositionStep = false
	st.needsRecovery = false
	st.motionApplied = true

	if req.Profile == winAnimProfileKeyboard && !req.ReleasedSnap && !req.ResizeOnly && !c.isNativeResize(element) {
		c.animateKeyboard(element, req.To, req.Placement, generation, completion)
		return
	}
	if c.isWindow(element) {
		c.cancel()
	} else {
		c.finish()
	}
	// Finishing the previous window can synchronously submit a newer request.
	if c.intent != generation {
		return
	}

	if req.ReleasedSnap && !req.ResizeOnly {
		fallback := func() {
			frame := winAnimNullFrame
			if req.ReleasedSnapFallback != nil {
				frame = req.ReleasedSnapFallback()
			}
			completion(frame)
		}
		c.window = element
		c.lastEnvironmentCheck = c.clock()
		c.pendingRelease = &winAnimPendingRelease{
			destination: req.To,
			stability:   newWinAnimReleasedSnapStability(c.clock()),
			start: func(origin Rect) {
				if c.intent != generation {
					return
				}
				// Native display adjustments can replay old geometry during direct
				// motion. Let the caller place a cross-display snap normally.
				if c.crossesDisplays != nil && c.crossesDisplays(origin, req.To) {
					fallback()
					return
				}
				c.startAnimation(element, &origin, req.To, duration, req.ResizeOnly, req.Placement,
					req.Profile, offset, curve, completion)
			},
			fallback: fallback,
		}
		c.startDriving()
		c.advance(c.clock(), nil)
		return
	}
	c.startAnimation(element, req.From, req.To, duration, req.ResizeOnly, req.Placement, req.Profile,
		offset, curve, completion)
}

// animateKeyboard ports the private DirectWindowAnimator.animateKeyboard. A keyboard
// request on the active window retargets its session, and a request during the keyboard
// settlement keeps it when the destination and placement are unchanged.
func (c *winAnimDirect) animateKeyboard(element winAnimElement, destination Rect, placement *winAnimPlacement,
	generation uint64, completion func(Rect)) {
	if !c.enabled() || !c.environmentIsSafe() || element.isFullScreen() || !winAnimValid(destination) {
		completion(winAnimNullFrame)
		return
	}
	p := winAnimPlacement{}
	if placement != nil {
		p = *placement
	}
	now := c.clock()

	if c.isWindow(element) && c.keyboard != nil {
		session := c.keyboard
		session.completion = completion
		if session.motion.destination == destination && winAnimPlacementEqual(session.placement, p) {
			return
		}
		ax := element.frame()
		var visible *Rect
		if server := c.serverFrame(element); server != nil && winAnimValid(*server) {
			visible = server
		}
		// Continue after the latest acknowledged write. Replaying a delayed compositor
		// frame would move the window back along the old path.
		actual := ax
		if !winAnimValid(ax) && visible != nil {
			actual = *visible
		}
		if !winAnimValid(actual) {
			c.cancel()
			completion(winAnimNullFrame)
			return
		}
		observed := [4]float64{actual.X, actual.Y, actual.Width, actual.Height}
		corroborating := actual
		if visible != nil {
			corroborating = *visible
		}
		accessible := [4]float64{corroborating.X, corroborating.Y, corroborating.Width, corroborating.Height}
		// WindowServer may still show an earlier successful AX write. Match recent
		// geometry before treating that delay as an external change.
		var recent []winAnimTimedWrite
		for _, w := range session.recentWrites {
			if now-w.time <= 0.06 {
				recent = append(recent, w)
			}
		}
		var velocity [4]float64
		for index := range velocity {
			matchesAccessible := false
			for _, w := range recent {
				if math.Abs(w.values[index]-accessible[index]) <= 2 {
					matchesAccessible = true
					break
				}
			}
			if !matchesAccessible {
				continue
			}
			for i := len(recent) - 1; i >= 0; i-- {
				if math.Abs(recent[i].values[index]-observed[index]) <= 2 {
					velocity[index] = recent[i].velocity[index]
					break
				}
			}
		}
		driftLimits := [4]float64{2, 2, 2, 2}
		if p.constrainToScreen {
			bounds := winAnimInset(p.screenFrame, p.gap, p.gap)
			if velocity[0] > 0 {
				driftLimits[0] = winAnimMin(2, winAnimMax(0, bounds.maxX()-actual.maxX()))
			} else {
				driftLimits[0] = winAnimMin(2, winAnimMax(0, actual.X-bounds.X))
			}
			if velocity[1] > 0 {
				driftLimits[1] = winAnimMin(2, winAnimMax(0, bounds.maxY()-actual.maxY()))
			} else {
				driftLimits[1] = winAnimMin(2, winAnimMax(0, actual.Y-bounds.Y))
			}
			if velocity[2] > 0 {
				driftLimits[2] = winAnimMin(2, winAnimMax(0, bounds.maxX()-actual.maxX()))
			}
			if velocity[3] > 0 {
				driftLimits[3] = winAnimMin(2, winAnimMax(0, bounds.maxY()-actual.maxY()))
			}
		}
		screenChanged := session.placement.screenFrame != p.screenFrame
		session.motion = newWinAnimKeyboardMotion(actual, destination, velocity, now, driftLimits)
		session.minimumHint = c.minimumHint(element)
		session.placement = p
		session.previousFrame = actual
		session.lastSampledFrame = nil
		session.lastWriteTime = now
		session.sizeFeedback.reset()
		session.resizePause = winAnimResizePause{}
		session.recentWrites = session.recentWrites[:0]
		session.handoff = winAnimHandoff{}
		if screenChanged {
			c.startDriving()
		}
		return
	}

	var restoreAccessibility func()
	rebindDriver := true
	if c.isWindow(element) && c.settlementIsKeyboard && c.pendingSettlement != nil {
		pending := c.pendingSettlement
		if pending.destination == destination && winAnimPlacementEqual(pending.placement, p) {
			pending.completion = completion
			return
		}
		restoreAccessibility = pending.cleanup
		rebindDriver = pending.placement.screenFrame != p.screenFrame
		c.pendingSettlement = nil
		c.settlementIsKeyboard = false
	} else if c.isWindow(element) {
		c.cancel()
	} else {
		c.finish()
	}
	// Finishing the previous window can synchronously submit a newer request.
	if c.intent != generation {
		if restoreAccessibility != nil {
			restoreAccessibility()
		}
		return
	}
	ax := element.frame()
	origin := ax
	if server := c.serverFrame(element); server != nil && winAnimValid(*server) {
		origin = *server
	}
	if !winAnimValid(origin) {
		if restoreAccessibility != nil {
			restoreAccessibility()
		}
		c.window = nil
		c.stopDriving()
		completion(winAnimNullFrame)
		return
	}
	cleanup := restoreAccessibility
	if cleanup == nil {
		cleanup = element.beginAnimatedAdjustment()
	}
	c.keyboard = newWinAnimKeyboardSession(origin, destination, p, now, cleanup, completion)
	c.keyboard.minimumHint = c.minimumHint(element)
	c.window = element
	c.lastEnvironmentCheck = now
	if rebindDriver {
		c.startDriving()
	}
}

// advanceKeyboard ports the private DirectWindowAnimator.advanceKeyboard. It samples
// the keyboard motion at the visual time, writes the rounded frame when it changed, and
// finishes when the motion ends or the window reaches the destination.
func (c *winAnimDirect) advanceKeyboard(at, presentationTime float64) {
	session := c.keyboard
	window := c.window
	if session == nil || window == nil {
		return
	}
	window.state().motionApplied = true
	priorTime := winAnimMax(session.visualTime, session.motion.startedAt)
	delta := winAnimMax(0, at-session.lastTick)
	debt := winAnimMax(0, session.lastTick-priorTime)
	catchUp := 0.0
	if delta <= 0.025 {
		catchUp = winAnimMin(0.004, debt*0.25)
	}
	session.visualTime = priorTime + winAnimMin(1.0/30, delta+catchUp)
	session.lastTick = at

	sample := session.motion.sample(session.visualTime + winAnimMax(0, presentationTime-at))
	sampled := Rect{
		X:      math.Round(sample.Frame.X),
		Y:      math.Round(sample.Frame.Y),
		Width:  math.Round(sample.Frame.Width),
		Height: math.Round(sample.Frame.Height),
	}
	// Read the preceding frame before issuing another write, so the two window APIs
	// have time to acknowledge the same geometry.
	endingAt := session.motion.startedAt + winAnimKeyboardMotionDuration
	st := window.state()
	if st.observedFrame == nil && session.handoff.shouldSample(at, endingAt) {
		session.handoff.observe(window.frame(), c.serverFrame(window), at)
	}

	if session.lastSampledFrame == nil || *session.lastSampledFrame != sampled ||
		winAnimSizeOf(session.previousFrame) != winAnimSizeOf(sampled) {
		requested := sampled
		planned := winAnimAnimationSize(winAnimSizeOf(sampled), winAnimSizeOf(session.motion.origin), session.minimumHint)
		predicted := session.sizeFeedback.size(planned)
		if predicted != winAnimSizeOf(sampled) {
			requested = session.placement.frame(sampled, predicted, session.motion.origin, sample.Progress)
		}
		correction := winAnimMin(1, winAnimMax(0, at-session.lastWriteTime)*60)
		effective := requested
		var pausedVelocity *[4]*float64
		if motion := session.resizePause.motion; motion != nil {
			pausedFrame, velocity := motion.sample(requested, at)
			effective = pausedFrame
			pausedVelocity = &velocity
		}
		previous := session.previousFrame
		achieved, ok := window.setConstrainedAnimationFrame(effective, session.placement, session.motion.origin,
			sample.Progress, &previous, correction)
		if ok {
			values := [4]float64{achieved.X, achieved.Y, achieved.Width, achieved.Height}
			requestedValues := [4]float64{effective.X, effective.Y, effective.Width, effective.Height}
			var velocity [4]float64
			for index, value := range sample.Velocity {
				if math.Abs(values[index]-requestedValues[index]) <= 2 {
					if pausedVelocity != nil && pausedVelocity[index] != nil {
						value = *pausedVelocity[index]
					}
					velocity[index] = value
				}
			}
			c.observeResizePause(&session.resizePause, window, winAnimSizeOf(sampled), achieved,
				session.previousFrame, session.lastWriteTime, session.motion.destination, session.placement,
				session.motion.origin, at, endingAt)
			kept := session.recentWrites[:0]
			for _, w := range session.recentWrites {
				if !(at-w.time > 0.06) {
					kept = append(kept, w)
				}
			}
			session.recentWrites = append(kept, winAnimTimedWrite{time: at, values: values, velocity: velocity})
			session.previousFrame = achieved
			last := sampled
			session.lastSampledFrame = &last
			session.lastWriteTime = at
			if st.sizeDeferred {
				session.sizeFeedback.reset()
			} else if achieved.Width < sampled.Width-1 || achieved.Height < sampled.Height-1 {
				session.sizeFeedback.observe(winAnimSizeOf(sampled), window.frame(), c.serverFrame(window), at)
			} else {
				session.sizeFeedback.reset()
			}
		}
	}
	if !st.motionApplied {
		session.visualTime = priorTime
	}

	motionEndsAt := 0.0
	if session.resizePause.motion != nil {
		motionEndsAt = session.resizePause.motion.endsAt()
	}
	if at-session.motion.startedAt >= 0.6 ||
		(sample.Progress >= 1 && at >= motionEndsAt) ||
		(sampled == session.motion.destination && winAnimNear(window.frame(), sampled, 0.001) &&
			c.serverFrameNear(window, sampled, 0.001)) {
		c.finishKeyboard()
	}
}

// serverFrameNear reports whether the WindowServer frame is near target.
func (c *winAnimDirect) serverFrameNear(element winAnimElement, target Rect, tolerance float64) bool {
	server := c.serverFrame(element)
	return server != nil && winAnimNear(*server, target, tolerance)
}

// finishKeyboard ports the private DirectWindowAnimator.finishKeyboard. It writes the
// destination size and position once, then hands the motion to the settlement.
func (c *winAnimDirect) finishKeyboard() {
	session := c.keyboard
	window := c.window
	if session == nil || window == nil {
		return
	}
	c.keyboard = nil
	destination := session.motion.destination
	st := window.state()
	if observed := st.observedFrame; observed != nil {
		result := winAnimAXSuccess
		if winAnimSizeOf(*observed) != winAnimSizeOf(destination) {
			result = window.writeAnimationSize(winAnimSizeOf(destination))
		}
		if result != winAnimAXSuccess && result != winAnimAXCannotComplete {
			c.window = nil
			c.stopDriving()
			session.cleanup()
			session.completion(winAnimNullFrame)
			return
		}
		c.pendingSettlement = &winAnimPendingSettlement{
			destination: destination,
			origin:      session.motion.origin,
			placement:   session.placement,
			stability: newWinAnimSettlement(c.clock(), winAnimSettlementOptions{
				AlignmentTolerance:       0.001,
				ProbeConstrainedPosition: true,
				InitialSizeRetry:         st.edgeProbeSent,
			}),
			cleanup:    session.cleanup,
			completion: session.completion,
		}
		c.settlementIsKeyboard = true
		return
	}
	if motion := session.resizePause.motion; motion != nil {
		if _, ok := c.writePausedPosition(window, motion.destination, session.previousFrame, true); !ok {
			c.window = nil
			c.stopDriving()
			session.cleanup()
			session.completion(winAnimNullFrame)
			return
		}
	}
	actual := window.frame()
	sizeAlreadyMatches := winAnimValid(actual) && winAnimSizeOf(actual) == winAnimSizeOf(destination)
	if !sizeAlreadyMatches && window.writeAnimationSize(winAnimSizeOf(destination)) != winAnimAXSuccess {
		c.window = nil
		c.stopDriving()
		session.cleanup()
		session.completion(winAnimNullFrame)
		return
	}
	resized := window.frame()
	if winAnimValid(resized) && winAnimSizeOf(resized) == winAnimSizeOf(destination) &&
		(resized.X != destination.X || resized.Y != destination.Y) {
		if window.writeAnimationPosition(winAnimPoint{X: destination.X, Y: destination.Y}) != winAnimAXSuccess {
			c.window = nil
			c.stopDriving()
			session.cleanup()
			session.completion(winAnimNullFrame)
			return
		}
	}
	placed := window.frame()
	confirmed := c.serverFrame(window)
	now := c.clock()
	session.handoff.observe(placed, confirmed, now)
	verified := winAnimNear(placed, destination, 0.001) && confirmed != nil && winAnimNear(*confirmed, destination, 0.001)
	var verifiedFrame *Rect
	if verified {
		frame := placed
		verifiedFrame = &frame
	}
	c.pendingSettlement = &winAnimPendingSettlement{
		destination: destination,
		origin:      session.motion.origin,
		placement:   session.placement,
		stability: newWinAnimSettlement(now, winAnimSettlementOptions{
			VerifiedFrame:            verifiedFrame,
			AlignmentTolerance:       0.001,
			Handoff:                  session.handoff.evidence(destination, now),
			ProbeConstrainedPosition: session.resizePause.motion != nil,
		}),
		cleanup:    session.cleanup,
		completion: session.completion,
	}
	c.settlementIsKeyboard = true
}

// startAnimation ports the private DirectWindowAnimator.startAnimation. It starts the
// frame animation, which writes each frame through the element, and then the settlement
// when the motion has a placement.
func (c *winAnimDirect) startAnimation(element winAnimElement, from *Rect, destination Rect, duration float64,
	resizeOnly bool, placement *winAnimPlacement, profile winAnimProfile, offset func() winAnimPoint,
	curve func(float64) float64, completion func(Rect)) {
	origin := element.frame()
	if from != nil {
		origin = *from
	}
	if !c.enabled() || !c.environmentIsSafe() || element.isFullScreen() ||
		!winAnimValid(origin) || !winAnimValid(destination) || origin == destination {
		completion(winAnimNullFrame)
		return
	}
	// Certain apps (such as IINA) apply their aspect ratio asynchronously. Resize once,
	// then align the settled size at completion without triggering another size change.
	nativeResize := winAnimSizeOf(origin) != winAnimSizeOf(destination) && c.isNativeResize(element)
	nativeResizeAccepted := false
	restoreAccessibility := element.beginAnimatedAdjustment()
	var finalFrame *Rect
	previousFrame := origin
	var lastSampledFrame *Rect
	sizeFeedback := winAnimSizeFeedback{}
	resizePause := winAnimResizePause{}
	handoff := winAnimHandoff{}
	startedAt := c.clock()
	lastWriteTime := c.clock()
	reachedDestination := false
	var verifiedFinalFrame *Rect
	hint := c.minimumHint(element)
	finalized := false
	needsSettlement := placement != nil && !nativeResize
	finalResizeAccepted := false
	st := element.state()
	c.lastEnvironmentCheck = c.clock()
	c.window = element

	frameCurve := curve
	if c.smoothResize && winAnimSizeOf(origin) != winAnimSizeOf(destination) {
		frameCurve = winAnimResizeValue
	}
	maximumDuration := winAnimMax(0.6, duration*2.5)
	frameInterval := func() float64 { return 1.0 / 30 }
	cfg := winAnimFrameAnimationConfig{
		offset:               offset,
		curve:                frameCurve,
		maximumFrameInterval: frameInterval,
		maximumDuration:      &maximumDuration,
		didApplyFrame:        func() bool { return st.motionApplied },
		catchesUp:            true,
	}
	cfg.write = func(frame Rect, progress float64) bool {
		st.motionApplied = true
		st.intermediateStep = progress < 1
		defer func() { st.intermediateStep = false }()
		if st.needsRecovery {
			actual := element.frame()
			if st.observedFrame != nil {
				actual = *st.observedFrame
			}
			if !winAnimValid(actual) || st.yieldRequested {
				return true
			}
			previousFrame = actual
			st.needsRecovery = false
			sizeFeedback.reset()
		}
		if nativeResize {
			return true
		}
		if placement == nil {
			return element.setAnimationFrame(frame, resizeOnly)
		}
		p := *placement
		// Intermediate AX frames use whole points. Once motion rounds to the same frame,
		// leave it alone until the next distinct sample. Final placement uses the exact
		// destination in the settlement.
		sampledFrame := Rect{
			X:      math.Round(frame.X),
			Y:      math.Round(frame.Y),
			Width:  math.Round(frame.Width),
			Height: math.Round(frame.Height),
		}
		now := c.clock()
		endingAt := now
		if c.animation != nil {
			endingAt += c.animation.remainingDuration()
		}
		if st.observedFrame == nil && handoff.shouldSample(now, endingAt) {
			actual := element.frame()
			if st.yieldRequested {
				return true
			}
			handoff.observe(actual, c.serverFrame(element), now)
		}
		if lastSampledFrame == nil || *lastSampledFrame != sampledFrame ||
			winAnimSizeOf(previousFrame) != winAnimSizeOf(sampledFrame) {
			requested := sampledFrame
			planned := winAnimAnimationSize(winAnimSizeOf(sampledFrame), winAnimSizeOf(origin), hint)
			predicted := sizeFeedback.size(planned)
			if predicted != winAnimSizeOf(sampledFrame) {
				requested = p.frame(sampledFrame, predicted, origin, progress)
			}
			correction := profile.constraintCorrection(now - lastWriteTime)
			effective := requested
			if motion := resizePause.motion; motion != nil {
				effective, _ = motion.sample(requested, now)
			}
			previous := previousFrame
			if achieved, ok := element.setConstrainedAnimationFrame(effective, p, origin, progress, &previous, correction); ok {
				if profile == winAnimProfileStandard && !resizeOnly {
					c.observeResizePause(&resizePause, element, winAnimSizeOf(sampledFrame), achieved,
						previousFrame, lastWriteTime, destination, p, origin, now, endingAt)
				}
				previousFrame = achieved
				last := sampledFrame
				lastSampledFrame = &last
				lastWriteTime = now
				if st.yieldRequested {
					return true
				}
				if st.sizeDeferred {
					sizeFeedback.reset()
				} else if achieved.Width < sampledFrame.Width-1 || achieved.Height < sampledFrame.Height-1 {
					actual := element.frame()
					if st.yieldRequested {
						return true
					}
					sizeFeedback.observe(winAnimSizeOf(sampledFrame), actual, c.serverFrame(element), now)
				} else {
					sizeFeedback.observe(winAnimSizeOf(sampledFrame), achieved, &achieved, now)
				}
			}
		}
		if st.yieldRequested || st.needsRecovery {
			return true
		}
		if st.observedFrame == nil && sampledFrame == destination {
			reachedDestination = winAnimNear(element.frame(), destination, 0.001) &&
				c.serverFrameNear(element, destination, 0.001)
		}
		return true
	}
	cfg.finishNotBefore = func() float64 {
		if resizePause.motion != nil {
			return resizePause.motion.endsAt()
		}
		return math.Inf(-1)
	}
	cfg.finishedEarly = func() bool { return reachedDestination }
	cfg.finalize = func(frame Rect) {
		finalized = true
		if motion := resizePause.motion; motion != nil {
			if _, ok := c.writePausedPosition(element, motion.destination, previousFrame, true); !ok {
				return
			}
		}
		if nativeResize {
			if !nativeResizeAccepted {
				return
			}
			actual := element.frame()
			if !winAnimValid(actual) {
				return
			}
			// Restore requests carry a previously achieved size. If the native resize app
			// rejected that growth, let the ordinary mover retry it.
			sharedEdgesUnset := placement == nil || placement.sharedEdges == nil
			if sharedEdgesUnset && (math.Abs(actual.Width-frame.Width) > 1 || math.Abs(actual.Height-frame.Height) > 1) {
				return
			}
			aligned := Rect{X: frame.X, Y: frame.Y, Width: actual.Width, Height: actual.Height}
			if resizeOnly {
				aligned.X, aligned.Y = actual.X, actual.Y
			}
			if placement != nil {
				aligned = placement.frame(frame, winAnimSizeOf(actual), origin, 1)
			}
			if aligned.X != actual.X || aligned.Y != actual.Y {
				if element.writeAnimationPosition(winAnimPoint{X: aligned.X, Y: aligned.Y}) != winAnimAXSuccess {
					return
				}
			}
			achieved := element.frame()
			if winAnimValid(achieved) && math.Abs(achieved.X-aligned.X) <= 1 && math.Abs(achieved.Y-aligned.Y) <= 1 &&
				math.Abs(achieved.Width-aligned.Width) <= 1 && math.Abs(achieved.Height-aligned.Height) <= 1 {
				finalFrame = &achieved
			}
		} else if placement != nil {
			if observed := st.observedFrame; observed != nil {
				actual := *observed
				if winAnimNear(actual, frame, 0.5) {
					finalResizeAccepted = true
				} else if winAnimSizeOf(actual) == winAnimSizeOf(frame) {
					finalResizeAccepted = true
				} else {
					result := element.writeAnimationSize(winAnimSizeOf(frame))
					// A timeout may already have applied the resize. The next settlement
					// tick verifies it before any retry.
					finalResizeAccepted = result == winAnimAXSuccess || result == winAnimAXCannotComplete
				}
				return
			}
			// Do not align a possibly stale size and immediately report success. The
			// settlement verifies the achieved frame on later ticks.
			actual := element.frame()
			finalResizeAccepted = (winAnimValid(actual) && winAnimSizeOf(actual) == winAnimSizeOf(frame)) ||
				element.writeAnimationSize(winAnimSizeOf(frame)) == winAnimAXSuccess
			if finalResizeAccepted {
				placed := element.frame()
				confirmed := c.serverFrame(element)
				handoff.observe(placed, confirmed, c.clock())
				if winAnimNear(placed, frame, 0.001) && confirmed != nil && winAnimNear(*confirmed, frame, 0.001) {
					verified := placed
					verifiedFinalFrame = &verified
				}
			}
		}
	}
	cfg.cleanup = func() {
		c.stopDriving()
		c.animation = nil
		c.window = nil
		if !finalized || !needsSettlement {
			restoreAccessibility()
		}
	}
	cfg.completion = func(requested Rect) {
		if needsSettlement {
			if !finalResizeAccepted {
				restoreAccessibility()
				completion(winAnimNullFrame)
				return
			}
			c.window = element
			now := c.clock()
			tolerance := 1.0
			probe := false
			if resizePause.motion != nil || st.observedFrame != nil {
				tolerance = 0.001
				probe = true
			}
			c.pendingSettlement = &winAnimPendingSettlement{
				destination: requested,
				origin:      origin,
				placement:   *placement,
				stability: newWinAnimSettlement(now, winAnimSettlementOptions{
					VerifiedFrame:            verifiedFinalFrame,
					AlignmentTolerance:       tolerance,
					Handoff:                  handoff.evidence(requested, now),
					ProbeConstrainedPosition: probe,
					InitialSizeRetry:         st.edgeProbeSent,
				}),
				cleanup:    restoreAccessibility,
				completion: completion,
			}
			c.startDriving()
			return
		}
		if placement == nil && !nativeResize {
			// Restore the normal AX timeout before settling native display adjustments.
			element.setFrame(requested, false, !resizeOnly)
			achieved := element.frame()
			sizeMatches := math.Abs(achieved.Width-requested.Width) <= 1 && math.Abs(achieved.Height-requested.Height) <= 1
			positionMatches := resizeOnly || (math.Abs(achieved.X-requested.X) <= 1 && math.Abs(achieved.Y-requested.Y) <= 1)
			if winAnimFiniteRect(achieved) && sizeMatches && positionMatches {
				finalFrame = &achieved
			}
		}
		frame := winAnimNullFrame
		if finalFrame != nil {
			frame = *finalFrame
		}
		completion(frame)
	}
	c.animation = newWinAnimFrameAnimation(origin, destination, startedAt, duration, cfg)

	if nativeResize {
		if placement != nil {
			_, nativeResizeAccepted = element.setConstrainedAnimationFrame(destination, *placement, origin, 1, &origin, 0)
		} else {
			nativeResizeAccepted = element.setAnimationFrame(destination, resizeOnly)
		}
	}
	c.startDriving()
}

// observeResizePause ports the private DirectWindowAnimator.observeResizePause. It notes
// a size the application refused to shrink, while the motion is running, and holds that
// dimension once the refusal repeats.
func (c *winAnimDirect) observeResizePause(pause *winAnimResizePause, window winAnimElement, requested winAnimSize,
	achieved, previous Rect, previousTime float64, destination Rect, placement winAnimPlacement, origin Rect,
	now, endingAt float64) {
	st := window.state()
	if st.observedFrame != nil || st.sizeDeferred {
		return
	}
	if !(achieved.Width > requested.Width+1 || achieved.Height > requested.Height+1) {
		*pause = winAnimResizePause{}
		return
	}
	if motion := pause.motion; motion != nil {
		widthHeld := motion.width == nil || (math.Abs(achieved.Width-*motion.width) <= 1 && requested.Width < *motion.width-1)
		heightHeld := motion.height == nil || (math.Abs(achieved.Height-*motion.height) <= 1 && requested.Height < *motion.height-1)
		if widthHeld && heightHeld {
			// The size read already confirms held axes. Do not add another AX or
			// WindowServer round trip while the other axis keeps resizing.
			widthStillFree := motion.width == nil && achieved.Width > requested.Width+1
			heightStillFree := motion.height == nil && achieved.Height > requested.Height+1
			if !widthStillFree && !heightStillFree {
				return
			}
		}
	}
	elapsed := winAnimMax(1.0/120, now-previousTime)
	velocity := winAnimPoint{
		X: (achieved.X - previous.X) / elapsed,
		Y: (achieved.Y - previous.Y) / elapsed,
	}
	actual := window.frame()
	if st.yieldRequested {
		return
	}
	server := c.serverFrame(window)
	pause.observe(requested, actual, server, destination, placement, origin, velocity, c.clock(), endingAt)
}

// writePausedPosition ports the private DirectWindowAnimator.writePausedPosition. It
// writes the origin of a held motion, rounded unless exact, and reports the frame it
// wrote, or false when the write failed.
func (c *winAnimDirect) writePausedPosition(window winAnimElement, frame Rect, previous Rect, exact bool) (Rect, bool) {
	if !exact {
		frame.X = math.Round(frame.X)
		frame.Y = math.Round(frame.Y)
	}
	if frame.X == previous.X && frame.Y == previous.Y {
		return frame, true
	}
	if window.writeAnimationPosition(winAnimPoint{X: frame.X, Y: frame.Y}) != winAnimAXSuccess {
		return frame, false
	}
	return frame, true
}

// clearPendingRelease ports the private DirectWindowAnimator.clearPendingRelease.
func (c *winAnimDirect) clearPendingRelease() {
	c.pendingRelease = nil
	c.window = nil
	c.stopDriving()
}

// clearSettlement ports the private DirectWindowAnimator.clearSettlement. It runs the
// cleanup of the settlement, and never its completion.
func (c *winAnimDirect) clearSettlement() {
	pending := c.pendingSettlement
	c.pendingSettlement = nil
	c.settlementIsKeyboard = false
	c.window = nil
	c.stopDriving()
	if pending != nil {
		pending.cleanup()
	}
}

// completeSettlement ports the private DirectWindowAnimator.completeSettlement. It
// clears the settlement, then runs its completion with frame.
func (c *winAnimDirect) completeSettlement(frame Rect) {
	pending := c.pendingSettlement
	if pending == nil {
		return
	}
	c.clearSettlement()
	pending.completion(frame)
}

// stopDriving ports the private DirectWindowAnimator.stopDriving. It does nothing when
// the core does not advance itself.
func (c *winAnimDirect) stopDriving() {
	if !c.automaticallyAdvances {
		return
	}
	c.lastDrivenAt = nil
	if c.driver != nil {
		c.driver.stop()
	}
}

// startDriving ports the private DirectWindowAnimator.startDriving. It stops the loop,
// then starts it for the destination of the active motion, and drives at the rate the
// driver reports. It does nothing when the core does not advance itself.
func (c *winAnimDirect) startDriving() {
	if !c.automaticallyAdvances {
		return
	}
	c.stopDriving()
	if c.driver == nil {
		return
	}
	destination := winAnimNullFrame
	switch {
	case c.pendingRelease != nil:
		destination = c.pendingRelease.destination
	case c.pendingSettlement != nil:
		destination = c.pendingSettlement.destination
	case c.keyboard != nil:
		destination = c.keyboard.motion.destination
	case c.animation != nil:
		destination = c.animation.destination
	}
	c.drivingInterval = 1.0 / float64(winAnimDriverFrameRate(c.driver.start(destination)))
}
