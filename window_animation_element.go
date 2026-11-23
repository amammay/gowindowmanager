package main

import "math"

// Port of upstream Rectangle/WindowAnimation/WindowAnimationElement.swift and the
// WindowAnimationWorkerElement that the animator uses. The element owns the stored
// animation state (winAnimWindowState), the size-read budget, the resize cadence and
// the readback caches. The raw Accessibility calls are injected through winAnimWindowRaw,
// so the constrained write, the observed-frame path and the budgets are testable without
// a window. Coordinates are AX space; times are seconds on the element's clock.

// winAnimWindowRaw is the Accessibility window the element writes and reads. Each
// AXError is returned as winAnimAXResult, where winAnimAXSuccess is kAXErrorSuccess.
type winAnimWindowRaw interface {
	applyAchieved(Rect) (Rect, error)
	// position and size read one attribute each. geometry reads both.
	position() (winAnimPoint, winAnimAXResult)
	size() (winAnimSize, winAnimAXResult)
	geometry() (Rect, winAnimAXResult)
	writePosition(p winAnimPoint) winAnimAXResult
	writeSize(s winAnimSize) winAnimAXResult
	// fullScreen reports AXFullScreen, with ok false when it cannot be read.
	fullScreen() (value, ok bool)
	// minimumSize is AXMinSize, or AXMinimumSize when that is absent; false when neither is set.
	minimumSize() (winAnimSize, bool)
	// beginAdjustment opens the Enhanced UI bracket of the window's application and returns
	// the function that closes it. It is upstream's beginAnimatedAdjustment.
	beginAdjustment() func()
	// release drops the retained window reference. The raw is not used afterwards.
	release()
}

// winAnimElementOptions holds the identity of a window the element drives.
type winAnimElementOptions struct {
	pid         int32
	hasPID      bool
	bundle      string
	hasBundle   bool
	windowID    uint32
	clock       func() float64
	displayRate float64 // the display's frame interval, which seeds the resize cadence
	// launch is the process launch time read when the motion started, and hasLaunch
	// reports that it was read. launchTime reads the launch time of pid now; nil disables
	// the identity check, as upstream's mayWrite does not apply to a fake.
	launch     float64
	hasLaunch  bool
	launchTime func(pid int32) (float64, bool)
}

// winAnimAXWindow is the window element of the animator: upstream's
// WindowAnimationWorkerElement with its AX handle behind winAnimWindowRaw. It is not safe
// for concurrent use; the listener loop is its only owner.
type winAnimAXWindow struct {
	raw       winAnimWindowRaw
	pidValue  int32
	hasPID    bool
	bundle    string
	hasBundle bool
	id        uint32
	clock     func() float64
	launch    float64
	hasLaunch bool
	// launchTime reads the launch time of pid now; nil disables the identity check.
	launchTime func(pid int32) (float64, bool)

	st         winAnimWindowState
	cadence    winAnimResizeCadence
	budget     winAnimFrameBudget
	resizeCost float64
	resizeWork float64
	hint       *winAnimSize
	readCount  int
	writeCount int
}

// newWinAnimAXWindow returns an element for raw. The cadence starts from the display's
// frame interval, as the animator prepares it for every motion.
func newWinAnimAXWindow(raw winAnimWindowRaw, opts winAnimElementOptions) *winAnimAXWindow {
	clock := opts.clock
	if clock == nil {
		clock = func() float64 { return 0 }
	}
	interval := opts.displayRate
	if interval <= 0 {
		interval = 1.0 / 60
	}
	e := &winAnimAXWindow{
		raw:        raw,
		pidValue:   opts.pid,
		hasPID:     opts.hasPID,
		bundle:     opts.bundle,
		hasBundle:  opts.hasBundle,
		id:         opts.windowID,
		clock:      clock,
		launch:     opts.launch,
		hasLaunch:  opts.hasLaunch,
		launchTime: opts.launchTime,
		st:         newWinAnimWindowState(),
		budget:     newWinAnimFrameBudget(),
		cadence:    newWinAnimResizeCadence(interval, 0),
	}
	e.st.sizeInterval = e.cadence.interval()
	return e
}

// rebind replaces the raw window with one for the same window, and releases the old one.
// The animator calls it when a new action on the same window takes over the element.
func (e *winAnimAXWindow) rebind(raw winAnimWindowRaw) {
	if e.raw != nil && e.raw != raw {
		e.raw.release()
	}
	e.raw = raw
}

// release drops the element's window reference.
func (e *winAnimAXWindow) release() {
	if e.raw != nil {
		e.raw.release()
		e.raw = nil
	}
}

// prepare starts a motion on the element, as the animator's worker does before
// core.animate: the size budget, the cadence for the frame interval, the minimum size hint.
func (e *winAnimAXWindow) prepare(frameInterval float64) {
	e.budget = newWinAnimFrameBudget()
	e.cadence = newWinAnimResizeCadence(frameInterval, e.resizeCost)
	e.st.sizeInterval = e.cadence.interval()
	e.hint = nil
	if e.raw != nil {
		if size, ok := e.raw.minimumSize(); ok {
			e.hint = &size
		}
	}
}

// measure runs one Accessibility call and records its cost, as the worker's measured does:
// size writes feed the resize cost and cadence, size reads feed the budget, and a slow
// call during an intermediate step asks the motion to yield.
func (e *winAnimAXWindow) measure(operation string, body func() winAnimAXResult) winAnimAXResult {
	start := e.clock()
	result := body()
	cost := e.clock() - start
	if operation == "size-write" || operation == "size-read" {
		e.resizeWork += cost
	}
	if operation == "size-read" {
		e.budget.observeSizeRead(cost, start+cost, e.cadence.frameInterval)
	}
	if operation == "position-write" {
		e.budget.observePositionWrite(cost)
	}
	if e.st.intermediateStep && cost > 0.02 {
		e.st.yieldRequested = true
	}
	if operation == "size-write" {
		if e.resizeCost == 0 {
			e.resizeCost = cost
		} else {
			e.resizeCost = e.resizeCost*0.75 + cost*0.25
		}
		e.cadence.observe(e.resizeCost)
		e.st.sizeInterval = e.cadence.interval()
	}
	return result
}

// --- winAnimElement ---------------------------------------------------------------

func (e *winAnimAXWindow) windowID() uint32 { return e.id }

func (e *winAnimAXWindow) pid() (int32, bool) { return e.pidValue, e.hasPID }

func (e *winAnimAXWindow) bundleIdentifier() (string, bool) { return e.bundle, e.hasBundle }

func (e *winAnimAXWindow) isFullScreen() bool {
	if e.raw == nil {
		return false
	}
	value, ok := e.raw.fullScreen()
	return ok && value
}

func (e *winAnimAXWindow) minimumSize() (winAnimSize, bool) {
	if e.hint == nil {
		return winAnimSize{}, false
	}
	return *e.hint, true
}

func (e *winAnimAXWindow) state() *winAnimWindowState { return &e.st }

// positionValue reads the origin, through the readback cache when one is active.
func (e *winAnimAXWindow) positionValue() (winAnimPoint, bool) {
	if reads := e.st.reads; reads != nil && reads.position != nil {
		return *reads.position, true
	}
	if e.raw == nil {
		return winAnimPoint{}, false
	}
	value, result := e.raw.position()
	if result != winAnimAXSuccess {
		return winAnimPoint{}, false
	}
	if reads := e.st.reads; reads != nil {
		p := value
		reads.position = &p
	}
	return value, true
}

// sizeValue reads the size, through the readback cache when one is active. The read is
// timed for the budget. It is WindowAnimationWorkerElement.size.
func (e *winAnimAXWindow) sizeValue() (winAnimSize, bool) {
	if reads := e.st.reads; reads != nil && reads.size != nil {
		return *reads.size, true
	}
	if e.raw == nil {
		return winAnimSize{}, false
	}
	e.readCount++
	var value winAnimSize
	result := e.measure("size-read", func() winAnimAXResult {
		v, r := e.raw.size()
		value = v
		return r
	})
	if result != winAnimAXSuccess {
		return winAnimSize{}, false
	}
	if reads := e.st.reads; reads != nil {
		s := value
		reads.size = &s
	}
	return value, true
}

func (e *winAnimAXWindow) size() (winAnimSize, bool) { return e.sizeValue() }

// frame ports WindowAnimationElement.frame. A frame with neither value cached is read
// in one call first. A missing position or size is the null frame.
func (e *winAnimAXWindow) frame() Rect {
	if reads := e.st.reads; reads != nil && reads.position == nil && reads.size == nil {
		e.readAnimationGeometry()
	}
	position, ok := e.positionValue()
	if !ok {
		return winAnimNullFrame
	}
	size, ok := e.sizeValue()
	if !ok {
		return winAnimNullFrame
	}
	return Rect{X: position.X, Y: position.Y, Width: size.Width, Height: size.Height}
}

// readAnimationGeometry ports WindowAnimationElement.readAnimationGeometry. It reports
// false, and caches nothing, when no readback is active or the read fails.
func (e *winAnimAXWindow) readAnimationGeometry() bool {
	reads := e.st.reads
	if reads == nil || e.raw == nil {
		return false
	}
	e.readCount++
	var frame Rect
	result := e.measure("geometry-read", func() winAnimAXResult {
		r, res := e.raw.geometry()
		frame = r
		return res
	})
	if result != winAnimAXSuccess {
		return false
	}
	position := winAnimPoint{X: frame.X, Y: frame.Y}
	size := winAnimSize{Width: frame.Width, Height: frame.Height}
	reads.position = &position
	reads.size = &size
	return true
}

// animationAllowsSizeRead ports WindowAnimationWorkerElement.animationAllowsSizeRead: a
// size already cached in this advance is free; otherwise the frame budget decides.
func (e *winAnimAXWindow) animationAllowsSizeRead(reservingMotion bool) bool {
	if reads := e.st.reads; reads != nil && reads.size != nil {
		return true
	}
	return e.budget.allowsSizeRead(e.clock(), e.cadence.frameInterval, e.resizeCost, reservingMotion)
}

// sizeWriteDue ports animationSizeWriteIsDue.
func (e *winAnimAXWindow) sizeWriteDue(at float64) bool {
	tolerance := winAnimMin(e.st.sizeInterval, e.st.resizeResponse.frameInterval) * 0.1
	return at-e.st.lastSizeWrite >= e.st.sizeInterval-tolerance
}

// invalidateReads drops the readbacks a size write affects, as animationReads?.invalidate does.
func (e *winAnimAXWindow) invalidateReads() {
	if e.st.reads != nil {
		e.st.reads.invalidate()
	}
}

// mayWrite ports the identity half of WindowAnimationElement.mayWrite: the process still
// has the launch time the motion started with, so a reused process ID is never written to.
// The request-current half is the core's cancellation. A nil launchTime disables the check.
func (e *winAnimAXWindow) mayWrite() bool {
	if e.launchTime == nil {
		return true
	}
	current, ok := e.launchTime(e.pidValue)
	return e.hasLaunch && ok && current == e.launch
}

// writeAnimationPosition ports WindowAnimationElement.writeAnimationPosition. It clears the
// position and the server frame readback before the write. A write the identity check
// refuses returns winAnimAXCannotComplete without writing or counting.
func (e *winAnimAXWindow) writeAnimationPosition(p winAnimPoint) winAnimAXResult {
	if !e.mayWrite() {
		return winAnimAXCannotComplete
	}
	if reads := e.st.reads; reads != nil {
		reads.position = nil
		reads.server = nil
	}
	e.writeCount++
	return e.measure("position-write", func() winAnimAXResult {
		if e.raw == nil {
			return winAnimAXCannotComplete
		}
		return e.raw.writePosition(p)
	})
}

// writeAnimationSize ports WindowAnimationElement.writeAnimationSize. A resize can move
// the origin, so the position readback is cleared too.
func (e *winAnimAXWindow) writeAnimationSize(s winAnimSize) winAnimAXResult {
	if !e.mayWrite() {
		return winAnimAXCannotComplete
	}
	if reads := e.st.reads; reads != nil {
		reads.size = nil
		reads.position = nil
		reads.server = nil
	}
	e.writeCount++
	return e.measure("size-write", func() winAnimAXResult {
		if e.raw == nil {
			return winAnimAXCannotComplete
		}
		return e.raw.writeSize(s)
	})
}

// setFrame ports AccessibilityElement.setFrame: size first when adjustSizeFirst, then the
// position when adjustPosition, then the size again. A failed first write stops the call.
func (e *winAnimAXWindow) setFrame(frame Rect, adjustSizeFirst, adjustPosition bool) {
	if adjustSizeFirst && e.writeAnimationSize(winAnimSizeOf(frame)) != winAnimAXSuccess {
		return
	}
	if adjustPosition && e.writeAnimationPosition(winAnimPoint{X: frame.X, Y: frame.Y}) != winAnimAXSuccess {
		return
	}
	_ = e.writeAnimationSize(winAnimSizeOf(frame))
}

// setAnimationFrame ports WindowAnimationElement.setAnimationFrame: size, then the position
// unless resizeOnly. It reports whether both writes succeeded.
func (e *winAnimAXWindow) setAnimationFrame(frame Rect, resizeOnly bool) bool {
	if e.writeAnimationSize(winAnimSizeOf(frame)) != winAnimAXSuccess {
		return false
	}
	if !resizeOnly && e.writeAnimationPosition(winAnimPoint{X: frame.X, Y: frame.Y}) != winAnimAXSuccess {
		return false
	}
	return true
}

// beginAnimatedAdjustment ports WindowAnimationElement.beginAnimatedAdjustment. The
// Enhanced UI policy stays in place for the whole motion; the returned function ends it.
func (e *winAnimAXWindow) beginAnimatedAdjustment() func() {
	if e.raw == nil {
		return func() {}
	}
	return e.raw.beginAdjustment()
}

// setConstrainedAnimationFrame ports WindowAnimationElement.setConstrainedAnimationFrame.
// It writes one intermediate or final frame of a motion and returns the frame the window
// reached, with false when the write did not take and the motion must recover.
func (e *winAnimAXWindow) setConstrainedAnimationFrame(frame Rect, placement winAnimPlacement, origin Rect,
	progress float64, previousFrame *Rect, maximumCorrection float64) (Rect, bool) {
	st := &e.st
	if progress < 1 && st.observedFrame != nil {
		observed := *st.observedFrame
		previous := observed
		if previousFrame != nil {
			previous = *previousFrame
		}
		return e.setObservedAnimationFrame(frame, observed, placement, origin, previous)
	}
	st.sizeDeferred = false
	// Grow only into space already available at the current origin. Moving creates room
	// for the next step without exposing a second position write.
	if progress < 0.9 && previousFrame != nil {
		if _, ok := placement.positionBeforeGrowing(*previousFrame, frame); ok {
			bounds := placement.screenFrame
			if frame.Width > previousFrame.Width {
				frame.Width = winAnimMin(frame.Width, winAnimMax(previousFrame.Width, bounds.maxX()-previousFrame.X))
			}
			if frame.Height > previousFrame.Height {
				frame.Height = winAnimMin(frame.Height, winAnimMax(previousFrame.Height, bounds.maxY()-previousFrame.Y))
			}
			st.sizeDeferred = true
		}
	}
	predicted := st.policy != nil && st.policy.mayPredict(frame, previousFrame, placement, progress)
	var preparedPosition *winAnimPoint
	if progress >= 0.9 && previousFrame != nil {
		if position, ok := placement.positionBeforeGrowing(*previousFrame, frame); ok &&
			e.writeAnimationPosition(position) == winAnimAXSuccess {
			p := position
			preparedPosition = &p
		}
	}
	if progress < 1 && st.yieldRequested {
		st.needsRecovery = true
		return winAnimNullFrame, false
	}
	// Resize before moving on shrinking axes: a refused shrink must not carry the wider
	// window to the narrower frame's origin and leave it behind the Dock until completion.
	sizeUnchanged := progress < 1 && previousFrame != nil && previousFrame.Width == frame.Width && previousFrame.Height == frame.Height
	now := e.clock()
	deferred := progress < 0.85 && previousFrame != nil && preparedPosition == nil && st.sizeInterval > 0 &&
		(!e.sizeWriteDue(now) || (st.needsPositionStep && (frame.X != previousFrame.X || frame.Y != previousFrame.Y)))
	st.sizeDeferred = st.sizeDeferred || (deferred && !sizeUnchanged)
	st.needsPositionStep = !sizeUnchanged && !deferred
	resized := sizeUnchanged || deferred
	if !resized {
		resized = e.writeAnimationSize(winAnimSizeOf(frame)) == winAnimAXSuccess
	}
	if !sizeUnchanged && !deferred {
		st.lastSizeWrite = now
		e.invalidateReads()
	}
	if progress < 1 && (!resized || st.yieldRequested) {
		st.needsRecovery = true
		e.resetPolicy()
		return winAnimNullFrame, false
	}
	// The size the window reports, when it is usable. Shrinking axes are finished at the
	// size the app gave the window, not the one requested.
	var actualSize *winAnimSize
	switch {
	case deferred || sizeUnchanged:
		if previousFrame != nil {
			actualSize = validSize(winAnimSizeOf(*previousFrame))
		}
	case predicted:
		actualSize = validSize(winAnimSizeOf(frame))
	default:
		if size, ok := e.sizeValue(); ok {
			actualSize = validSize(size)
		}
	}
	if progress < 1 && st.yieldRequested {
		st.needsRecovery = true
		return winAnimNullFrame, false
	}
	// Finish positioning with the size the app reports. Shrinking axes must not move to the
	// requested origin and then move back after a delayed readback. Motion continues even if
	// the resize failed, so native display settlement does not stall every intermediate position.
	fitSize := winAnimSizeOf(frame)
	if actualSize != nil {
		fitSize = *actualSize
	}
	resolved := placement.frame(frame, fitSize, origin, progress)
	if progress < 1 && previousFrame != nil {
		previous := Rect{X: previousFrame.X, Y: previousFrame.Y, Width: previousFrame.Width, Height: previousFrame.Height}
		if preparedPosition != nil {
			previous.X, previous.Y = preparedPosition.X, preparedPosition.Y
		}
		resolved = placement.intermediateFrame(resolved, frame, previous, maximumCorrection)
	}
	var current *winAnimPoint
	switch {
	case preparedPosition != nil:
		current = preparedPosition
	case previousFrame != nil:
		p := winAnimPoint{X: previousFrame.X, Y: previousFrame.Y}
		current = &p
	}
	resolvedOrigin := winAnimPoint{X: resolved.X, Y: resolved.Y}
	if current == nil || *current != resolvedOrigin {
		if e.writeAnimationPosition(resolvedOrigin) != winAnimAXSuccess {
			st.needsRecovery = progress < 1
			e.resetPolicy()
			return winAnimNullFrame, false
		}
		if reads := st.reads; reads != nil {
			reads.position = nil
			reads.server = nil
		}
	}
	if progress < 1 && st.yieldRequested {
		st.needsRecovery = true
		return winAnimNullFrame, false
	}
	if !resized || actualSize == nil {
		e.resetPolicy()
		return winAnimNullFrame, false
	}
	if st.policy != nil {
		if deferred || winAnimNear(resolved, frame, 1) {
			st.policy.requested(resolved)
		} else {
			st.policy.reset()
		}
	}
	return resolved, true
}

// setObservedAnimationFrame ports the private WindowAnimationElement.setObservedAnimationFrame.
// It is used while the window's last observed frame is known and the motion has not
// finished: it moves to safe positions first, and sizes only when the readback allows it.
func (e *winAnimAXWindow) setObservedAnimationFrame(requested Rect, observed Rect, placement winAnimPlacement,
	origin Rect, previous Rect) (Rect, bool) {
	st := &e.st
	now := e.clock()
	if st.verificationTime != nil {
		now = *st.verificationTime
	}
	st.motionApplied = false
	st.sizeDeferred = true
	currentSize := st.resizeResponse.planningSize(winAnimSizeOf(observed), now)
	current := Rect{X: observed.X, Y: observed.Y, Width: currentSize.Width, Height: currentSize.Height}
	room, hasRoom := placement.positionBeforeGrowing(current, requested)
	size := winAnimSizeOf(requested)
	if hasRoom {
		size.Width = winAnimMin(size.Width, winAnimMax(currentSize.Width, placement.screenFrame.maxX()-observed.X))
		size.Height = winAnimMin(size.Height, winAnimMax(currentSize.Height, placement.screenFrame.maxY()-observed.Y))
	}
	grows := size.Width > currentSize.Width+0.5 || size.Height > currentSize.Height+0.5
	freshSize := now-st.observedAt <= st.resizeResponse.freshnessInterval() || st.resizeResponse.hasRecentAcceptance(now)
	resizeDue := !st.yieldRequested && (!grows || freshSize) && st.resizeResponse.mayRequest(now) && e.sizeWriteDue(now)
	intermediate := winAnimPlacement{screenFrame: placement.screenFrame, constrainToScreen: placement.constrainToScreen, gap: placement.gap}
	safeSize := winAnimSize{
		Width:  winAnimMax(currentSize.Width, size.Width),
		Height: winAnimMax(currentSize.Height, size.Height),
	}
	if pending, ok := st.resizeResponse.pendingSize(); ok {
		safeSize.Width = winAnimMax(safeSize.Width, pending.Width)
		safeSize.Height = winAnimMax(safeSize.Height, pending.Height)
	}
	origin0 := intermediate.frame(requested, safeSize, origin, 0)
	position := winAnimPoint{X: origin0.X, Y: origin0.Y}
	if st.destination != nil {
		// A responsive resize can accompany this position write. Only hold motion for a
		// size update that actually has to wait.
		coupledSize := currentSize
		if resizeDue && st.sizeInterval <= st.resizeResponse.frameInterval {
			coupledSize = size
		}
		coordinated := placement.coordinatedPosition(position, coupledSize, previous, origin, *st.destination)
		// At a screen edge, movement may be necessary before growth can fit.
		if !hasRoom || room.X == observed.X || size.Width > current.Width {
			position.X = coordinated.X
		}
		if !hasRoom || room.Y == observed.Y || size.Height > current.Height {
			position.Y = coordinated.Y
		}
		moved := intermediate.frame(Rect{X: position.X, Y: position.Y, Width: safeSize.Width, Height: safeSize.Height}, safeSize, origin, 0)
		position = winAnimPoint{X: moved.X, Y: moved.Y}
	}
	probe := false
	if dest := st.destination; dest != nil && placement.constrainToScreen &&
		math.Abs(requested.X-dest.X) <= 2 && math.Abs(requested.Y-dest.Y) <= 2 &&
		requested.Width == dest.Width && requested.Height == dest.Height {
		bounds := winAnimInset(placement.screenFrame, placement.gap, placement.gap)
		if observed.Width > dest.Width+1 && observed.maxX() > bounds.maxX()+1 {
			position.X = dest.X - 1
			probe = !st.edgeProbeSent
		} else if observed.Height > dest.Height+1 && observed.maxY() > bounds.maxY()+1 {
			position.Y = dest.Y - 1
			probe = !st.edgeProbeSent
		}
	}
	// Submit safe motion before a potentially slow resize. Coupled axes advance only as far
	// as the accepted size allows the opposite edge.
	if position != (winAnimPoint{X: observed.X, Y: observed.Y}) {
		if e.writeAnimationPosition(position) != winAnimAXSuccess {
			st.needsRecovery = true
			return winAnimNullFrame, false
		}
		expected := position
		st.expectedOrigin = &expected
	}
	st.motionApplied = true
	if probe {
		st.needsFreshGeometry = true
	}
	achieved := Rect{X: position.X, Y: position.Y, Width: currentSize.Width, Height: currentSize.Height}
	if st.yieldRequested {
		return achieved, true
	}
	if grows && !freshSize {
		st.needsFreshGeometry = true
		return achieved, true
	}
	needsSize := math.Abs(size.Width-currentSize.Width) > 0.5 || math.Abs(size.Height-currentSize.Height) > 0.5
	if needsSize && (probe || st.resizeResponse.mayRequest(now)) && e.sizeWriteDue(now) {
		result := e.writeAnimationSize(size)
		if probe {
			st.edgeProbeSent = true
		}
		st.resizeResponse.requested(size, currentSize, now)
		st.lastSizeWrite = now
		if result != winAnimAXSuccess {
			st.needsRecovery = true
		}
	}
	return achieved, true
}

// resetPolicy resets the write policy, when the motion has one.
func (e *winAnimAXWindow) resetPolicy() {
	if e.st.policy != nil {
		e.st.policy.reset()
	}
}

// validSize returns size when both dimensions are finite and positive, and nil otherwise.
func validSize(size winAnimSize) *winAnimSize {
	if !winAnimFinite(size.Width) || !winAnimFinite(size.Height) || size.Width <= 0 || size.Height <= 0 {
		return nil
	}
	return &size
}
