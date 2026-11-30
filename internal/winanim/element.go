package winanim

import (
	"math"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

// Port of upstream Rectangle/WindowAnimation/WindowAnimationElement.swift and the
// WindowAnimationWorkerElement that the animator uses. The element owns the stored
// animation state (WindowState), the size-read budget, the resize cadence and
// the readback caches. The raw Accessibility calls are injected through WindowRaw,
// so the constrained write, the observed-frame path and the budgets are testable without
// a window. Coordinates are AX space; times are seconds on the element's clock.

// WindowRaw is the Accessibility window the element writes and reads. Each
// AXError is returned as AXResult, where AXSuccess is kAXErrorSuccess.
type WindowRaw interface {
	ApplyAchieved(geometry.Rect) (geometry.Rect, error)
	// position and size read one attribute each. geometry reads both.
	Position() (Point, AXResult)
	Size() (Size, AXResult)
	Geometry() (geometry.Rect, AXResult)
	WritePosition(p Point) AXResult
	WriteSize(s Size) AXResult
	// fullScreen reports AXFullScreen, with ok false when it cannot be read.
	FullScreen() (value, ok bool)
	// minimumSize is AXMinSize, or AXMinimumSize when that is absent; false when neither is set.
	MinimumSize() (Size, bool)
	// beginAdjustment opens the Enhanced UI bracket of the window's application and returns
	// the function that closes it. It is upstream's beginAnimatedAdjustment.
	BeginAdjustment() func()
	// release drops the retained window reference. The raw is not used afterwards.
	Release()
}

// ElementOptions holds the identity of a window the element drives.
type ElementOptions struct {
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

// AXWindow is the window element of the animator: upstream's
// WindowAnimationWorkerElement with its AX handle behind WindowRaw. It is not safe
// for concurrent use; the listener loop is its only owner.
type AXWindow struct {
	raw       WindowRaw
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

	st         WindowState
	cadence    ResizeCadence
	budget     FrameBudget
	resizeCost float64
	resizeWork float64
	hint       *Size
	readCount  int
	writeCount int
}

// newAXWindow returns an element for raw. The cadence starts from the display's
// frame interval, as the animator prepares it for every motion.
func newAXWindow(raw WindowRaw, opts ElementOptions) *AXWindow {
	clock := opts.clock
	if clock == nil {
		clock = func() float64 { return 0 }
	}
	interval := opts.displayRate
	if interval <= 0 {
		interval = 1.0 / 60
	}
	e := &AXWindow{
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
		st:         newWindowState(),
		budget:     newFrameBudget(),
		cadence:    newResizeCadence(interval, 0),
	}
	e.st.sizeInterval = e.cadence.interval()
	return e
}

// rebind replaces the raw window with one for the same window, and releases the old one.
// The animator calls it when a new action on the same window takes over the element.
func (e *AXWindow) rebind(raw WindowRaw) {
	if e.raw != nil && e.raw != raw {
		e.raw.Release()
	}
	e.raw = raw
}

// release drops the element's window reference.
func (e *AXWindow) release() {
	if e.raw != nil {
		e.raw.Release()
		e.raw = nil
	}
}

// prepare starts a motion on the element, as the animator's worker does before
// core.animate: the size budget, the cadence for the frame interval, the minimum size hint.
func (e *AXWindow) prepare(frameInterval float64) {
	e.budget = newFrameBudget()
	e.cadence = newResizeCadence(frameInterval, e.resizeCost)
	e.st.sizeInterval = e.cadence.interval()
	e.hint = nil
	if e.raw != nil {
		if size, ok := e.raw.MinimumSize(); ok {
			e.hint = &size
		}
	}
}

// measure runs one Accessibility call and records its cost, as the worker's measured does:
// size writes feed the resize cost and cadence, size reads feed the budget, and a slow
// call during an intermediate step asks the motion to yield.
func (e *AXWindow) measure(operation string, body func() AXResult) AXResult {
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

// --- Element ---------------------------------------------------------------

func (e *AXWindow) windowID() uint32 { return e.id }

func (e *AXWindow) pid() (int32, bool) { return e.pidValue, e.hasPID }

func (e *AXWindow) bundleIdentifier() (string, bool) { return e.bundle, e.hasBundle }

func (e *AXWindow) isFullScreen() bool {
	if e.raw == nil {
		return false
	}
	value, ok := e.raw.FullScreen()
	return ok && value
}

func (e *AXWindow) minimumSize() (Size, bool) {
	if e.hint == nil {
		return Size{}, false
	}
	return *e.hint, true
}

func (e *AXWindow) state() *WindowState { return &e.st }

// positionValue reads the origin, through the readback cache when one is active.
func (e *AXWindow) positionValue() (Point, bool) {
	if reads := e.st.reads; reads != nil && reads.position != nil {
		return *reads.position, true
	}
	if e.raw == nil {
		return Point{}, false
	}
	value, result := e.raw.Position()
	if result != AXSuccess {
		return Point{}, false
	}
	if reads := e.st.reads; reads != nil {
		p := value
		reads.position = &p
	}
	return value, true
}

// sizeValue reads the size, through the readback cache when one is active. The read is
// timed for the budget. It is WindowAnimationWorkerElement.size.
func (e *AXWindow) sizeValue() (Size, bool) {
	if reads := e.st.reads; reads != nil && reads.size != nil {
		return *reads.size, true
	}
	if e.raw == nil {
		return Size{}, false
	}
	e.readCount++
	var value Size
	result := e.measure("size-read", func() AXResult {
		v, r := e.raw.Size()
		value = v
		return r
	})
	if result != AXSuccess {
		return Size{}, false
	}
	if reads := e.st.reads; reads != nil {
		s := value
		reads.size = &s
	}
	return value, true
}

func (e *AXWindow) size() (Size, bool) { return e.sizeValue() }

// frame ports WindowAnimationElement.frame. A frame with neither value cached is read
// in one call first. A missing position or size is the null frame.
func (e *AXWindow) frame() geometry.Rect {
	if reads := e.st.reads; reads != nil && reads.position == nil && reads.size == nil {
		e.readAnimationGeometry()
	}
	position, ok := e.positionValue()
	if !ok {
		return NullFrame
	}
	size, ok := e.sizeValue()
	if !ok {
		return NullFrame
	}
	return geometry.Rect{X: position.X, Y: position.Y, Width: size.Width, Height: size.Height}
}

// readAnimationGeometry ports WindowAnimationElement.readAnimationGeometry. It reports
// false, and caches nothing, when no readback is active or the read fails.
func (e *AXWindow) readAnimationGeometry() bool {
	reads := e.st.reads
	if reads == nil || e.raw == nil {
		return false
	}
	e.readCount++
	var frame geometry.Rect
	result := e.measure("geometry-read", func() AXResult {
		r, res := e.raw.Geometry()
		frame = r
		return res
	})
	if result != AXSuccess {
		return false
	}
	position := Point{X: frame.X, Y: frame.Y}
	size := Size{Width: frame.Width, Height: frame.Height}
	reads.position = &position
	reads.size = &size
	return true
}

// animationAllowsSizeRead ports WindowAnimationWorkerElement.animationAllowsSizeRead: a
// size already cached in this advance is free; otherwise the frame budget decides.
func (e *AXWindow) animationAllowsSizeRead(reservingMotion bool) bool {
	if reads := e.st.reads; reads != nil && reads.size != nil {
		return true
	}
	return e.budget.allowsSizeRead(e.clock(), e.cadence.frameInterval, e.resizeCost, reservingMotion)
}

// sizeWriteDue ports animationSizeWriteIsDue.
func (e *AXWindow) sizeWriteDue(at float64) bool {
	tolerance := swiftMin(e.st.sizeInterval, e.st.resizeResponse.frameInterval) * 0.1
	return at-e.st.lastSizeWrite >= e.st.sizeInterval-tolerance
}

// invalidateReads drops the readbacks a size write affects, as animationReads?.invalidate does.
func (e *AXWindow) invalidateReads() {
	if e.st.reads != nil {
		e.st.reads.invalidate()
	}
}

// mayWrite ports the identity half of WindowAnimationElement.mayWrite: the process still
// has the launch time the motion started with, so a reused process ID is never written to.
// The request-current half is the core's cancellation. A nil launchTime disables the check.
func (e *AXWindow) mayWrite() bool {
	if e.launchTime == nil {
		return true
	}
	current, ok := e.launchTime(e.pidValue)
	return e.hasLaunch && ok && current == e.launch
}

// writeAnimationPosition ports WindowAnimationElement.writeAnimationPosition. It clears the
// position and the server frame readback before the write. A write the identity check
// refuses returns AXCannotComplete without writing or counting.
func (e *AXWindow) writeAnimationPosition(p Point) AXResult {
	if !e.mayWrite() {
		return AXCannotComplete
	}
	if reads := e.st.reads; reads != nil {
		reads.position = nil
		reads.server = nil
	}
	e.writeCount++
	return e.measure("position-write", func() AXResult {
		if e.raw == nil {
			return AXCannotComplete
		}
		return e.raw.WritePosition(p)
	})
}

// writeAnimationSize ports WindowAnimationElement.writeAnimationSize. A resize can move
// the origin, so the position readback is cleared too.
func (e *AXWindow) writeAnimationSize(s Size) AXResult {
	if !e.mayWrite() {
		return AXCannotComplete
	}
	if reads := e.st.reads; reads != nil {
		reads.size = nil
		reads.position = nil
		reads.server = nil
	}
	e.writeCount++
	return e.measure("size-write", func() AXResult {
		if e.raw == nil {
			return AXCannotComplete
		}
		return e.raw.WriteSize(s)
	})
}

// setFrame ports AccessibilityElement.setFrame: size first when adjustSizeFirst, then the
// position when adjustPosition, then the size again. A failed first write stops the call.
func (e *AXWindow) setFrame(frame geometry.Rect, adjustSizeFirst, adjustPosition bool) {
	if adjustSizeFirst && e.writeAnimationSize(SizeOf(frame)) != AXSuccess {
		return
	}
	if adjustPosition && e.writeAnimationPosition(Point{X: frame.X, Y: frame.Y}) != AXSuccess {
		return
	}
	_ = e.writeAnimationSize(SizeOf(frame))
}

// setAnimationFrame ports WindowAnimationElement.setAnimationFrame: size, then the position
// unless resizeOnly. It reports whether both writes succeeded.
func (e *AXWindow) setAnimationFrame(frame geometry.Rect, resizeOnly bool) bool {
	if e.writeAnimationSize(SizeOf(frame)) != AXSuccess {
		return false
	}
	if !resizeOnly && e.writeAnimationPosition(Point{X: frame.X, Y: frame.Y}) != AXSuccess {
		return false
	}
	return true
}

// beginAnimatedAdjustment ports WindowAnimationElement.beginAnimatedAdjustment. The
// Enhanced UI policy stays in place for the whole motion; the returned function ends it.
func (e *AXWindow) beginAnimatedAdjustment() func() {
	if e.raw == nil {
		return func() {}
	}
	return e.raw.BeginAdjustment()
}

// setConstrainedAnimationFrame ports WindowAnimationElement.setConstrainedAnimationFrame.
// It writes one intermediate or final frame of a motion and returns the frame the window
// reached, with false when the write did not take and the motion must recover.
func (e *AXWindow) setConstrainedAnimationFrame(frame geometry.Rect, placement Placement, origin geometry.Rect,
	progress float64, previousFrame *geometry.Rect, maximumCorrection float64) (geometry.Rect, bool) {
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
				frame.Width = swiftMin(frame.Width, swiftMax(previousFrame.Width, bounds.EndX()-previousFrame.X))
			}
			if frame.Height > previousFrame.Height {
				frame.Height = swiftMin(frame.Height, swiftMax(previousFrame.Height, bounds.EndY()-previousFrame.Y))
			}
			st.sizeDeferred = true
		}
	}
	predicted := st.policy != nil && st.policy.mayPredict(frame, previousFrame, placement, progress)
	var preparedPosition *Point
	if progress >= 0.9 && previousFrame != nil {
		if position, ok := placement.positionBeforeGrowing(*previousFrame, frame); ok &&
			e.writeAnimationPosition(position) == AXSuccess {
			p := position
			preparedPosition = &p
		}
	}
	if progress < 1 && st.yieldRequested {
		st.needsRecovery = true
		return NullFrame, false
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
		resized = e.writeAnimationSize(SizeOf(frame)) == AXSuccess
	}
	if !sizeUnchanged && !deferred {
		st.lastSizeWrite = now
		e.invalidateReads()
	}
	if progress < 1 && (!resized || st.yieldRequested) {
		st.needsRecovery = true
		e.resetPolicy()
		return NullFrame, false
	}
	// The size the window reports, when it is usable. Shrinking axes are finished at the
	// size the app gave the window, not the one requested.
	var actualSize *Size
	switch {
	case deferred || sizeUnchanged:
		if previousFrame != nil {
			actualSize = validSize(SizeOf(*previousFrame))
		}
	case predicted:
		actualSize = validSize(SizeOf(frame))
	default:
		if size, ok := e.sizeValue(); ok {
			actualSize = validSize(size)
		}
	}
	if progress < 1 && st.yieldRequested {
		st.needsRecovery = true
		return NullFrame, false
	}
	// Finish positioning with the size the app reports. Shrinking axes must not move to the
	// requested origin and then move back after a delayed readback. Motion continues even if
	// the resize failed, so native display settlement does not stall every intermediate position.
	fitSize := SizeOf(frame)
	if actualSize != nil {
		fitSize = *actualSize
	}
	resolved := placement.frame(frame, fitSize, origin, progress)
	if progress < 1 && previousFrame != nil {
		previous := geometry.Rect{X: previousFrame.X, Y: previousFrame.Y, Width: previousFrame.Width, Height: previousFrame.Height}
		if preparedPosition != nil {
			previous.X, previous.Y = preparedPosition.X, preparedPosition.Y
		}
		resolved = placement.intermediateFrame(resolved, frame, previous, maximumCorrection)
	}
	var current *Point
	switch {
	case preparedPosition != nil:
		current = preparedPosition
	case previousFrame != nil:
		p := Point{X: previousFrame.X, Y: previousFrame.Y}
		current = &p
	}
	resolvedOrigin := Point{X: resolved.X, Y: resolved.Y}
	if current == nil || *current != resolvedOrigin {
		if e.writeAnimationPosition(resolvedOrigin) != AXSuccess {
			st.needsRecovery = progress < 1
			e.resetPolicy()
			return NullFrame, false
		}
		if reads := st.reads; reads != nil {
			reads.position = nil
			reads.server = nil
		}
	}
	if progress < 1 && st.yieldRequested {
		st.needsRecovery = true
		return NullFrame, false
	}
	if !resized || actualSize == nil {
		e.resetPolicy()
		return NullFrame, false
	}
	if st.policy != nil {
		if deferred || Near(resolved, frame, 1) {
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
func (e *AXWindow) setObservedAnimationFrame(requested geometry.Rect, observed geometry.Rect, placement Placement,
	origin geometry.Rect, previous geometry.Rect) (geometry.Rect, bool) {
	st := &e.st
	now := e.clock()
	if st.verificationTime != nil {
		now = *st.verificationTime
	}
	st.motionApplied = false
	st.sizeDeferred = true
	currentSize := st.resizeResponse.planningSize(SizeOf(observed), now)
	current := geometry.Rect{X: observed.X, Y: observed.Y, Width: currentSize.Width, Height: currentSize.Height}
	room, hasRoom := placement.positionBeforeGrowing(current, requested)
	size := SizeOf(requested)
	if hasRoom {
		size.Width = swiftMin(size.Width, swiftMax(currentSize.Width, placement.screenFrame.EndX()-observed.X))
		size.Height = swiftMin(size.Height, swiftMax(currentSize.Height, placement.screenFrame.EndY()-observed.Y))
	}
	grows := size.Width > currentSize.Width+0.5 || size.Height > currentSize.Height+0.5
	freshSize := now-st.observedAt <= st.resizeResponse.freshnessInterval() || st.resizeResponse.hasRecentAcceptance(now)
	resizeDue := !st.yieldRequested && (!grows || freshSize) && st.resizeResponse.mayRequest(now) && e.sizeWriteDue(now)
	intermediate := Placement{screenFrame: placement.screenFrame, constrainToScreen: placement.constrainToScreen, gap: placement.gap}
	safeSize := Size{
		Width:  swiftMax(currentSize.Width, size.Width),
		Height: swiftMax(currentSize.Height, size.Height),
	}
	if pending, ok := st.resizeResponse.pendingSize(); ok {
		safeSize.Width = swiftMax(safeSize.Width, pending.Width)
		safeSize.Height = swiftMax(safeSize.Height, pending.Height)
	}
	origin0 := intermediate.frame(requested, safeSize, origin, 0)
	position := Point{X: origin0.X, Y: origin0.Y}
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
		moved := intermediate.frame(geometry.Rect{X: position.X, Y: position.Y, Width: safeSize.Width, Height: safeSize.Height}, safeSize, origin, 0)
		position = Point{X: moved.X, Y: moved.Y}
	}
	probe := false
	if dest := st.destination; dest != nil && placement.constrainToScreen &&
		math.Abs(requested.X-dest.X) <= 2 && math.Abs(requested.Y-dest.Y) <= 2 &&
		requested.Width == dest.Width && requested.Height == dest.Height {
		bounds := Inset(placement.screenFrame, placement.gap, placement.gap)
		if observed.Width > dest.Width+1 && observed.EndX() > bounds.EndX()+1 {
			position.X = dest.X - 1
			probe = !st.edgeProbeSent
		} else if observed.Height > dest.Height+1 && observed.EndY() > bounds.EndY()+1 {
			position.Y = dest.Y - 1
			probe = !st.edgeProbeSent
		}
	}
	// Submit safe motion before a potentially slow resize. Coupled axes advance only as far
	// as the accepted size allows the opposite edge.
	if position != (Point{X: observed.X, Y: observed.Y}) {
		if e.writeAnimationPosition(position) != AXSuccess {
			st.needsRecovery = true
			return NullFrame, false
		}
		expected := position
		st.expectedOrigin = &expected
	}
	st.motionApplied = true
	if probe {
		st.needsFreshGeometry = true
	}
	achieved := geometry.Rect{X: position.X, Y: position.Y, Width: currentSize.Width, Height: currentSize.Height}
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
		if result != AXSuccess {
			st.needsRecovery = true
		}
	}
	return achieved, true
}

// resetPolicy resets the write policy, when the motion has one.
func (e *AXWindow) resetPolicy() {
	if e.st.policy != nil {
		e.st.policy.reset()
	}
}

// validSize returns size when both dimensions are finite and positive, and nil otherwise.
func validSize(size Size) *Size {
	if !Finite(size.Width) || !Finite(size.Height) || size.Width <= 0 || size.Height <= 0 {
		return nil
	}
	return &size
}
