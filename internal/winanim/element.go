package winanim

import (
	"math"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

// Thresholds of the constrained and observed frame writes. Each keeps the value the
// write policy was tuned with; the shared point tolerances are SizeTolerance and ProbeNudge.
const (
	// finalProgress is the motion progress of the last frame.
	finalProgress = 1
	// growthPhaseProgress splits the motion: before it, growth is limited to the room the
	// window has; from it on, the origin moves before the window grows.
	growthPhaseProgress = 0.9
	// sizeDeferProgress is the progress before which a size write may wait for a later frame.
	sizeDeferProgress = 0.85
	// resizeTolerance is the change, in points, below which a size counts as unchanged.
	resizeTolerance = 0.5
	// destinationMatchTolerance is how far, in points, a requested origin may sit from the
	// destination and still be probed as that destination.
	destinationMatchTolerance = 2
)

// Port of upstream Rectangle/WindowAnimation/WindowAnimationElement.swift and the
// WindowAnimationWorkerElement that the animator uses. The element owns the stored
// animation state (windowState), the size-read budget, the resize cadence and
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

// elementOptions holds the identity of a window the element drives. pid is the
// window's process ID; one that is not positive is unknown.
type elementOptions struct {
	pid         int32
	bundle      optional[string]
	windowID    uint32
	clock       func() float64
	displayRate float64 // the display's frame interval, which seeds the resize cadence
	// launch is the process launch time read when the motion started, absent when it
	// was not read. launchTime reads the launch time of pid now; nil disables the
	// identity check, as upstream's mayWrite does not apply to a fake.
	launch     optional[float64]
	launchTime func(pid int32) (float64, bool)
}

// axWindow is the window element of the animator: upstream's
// WindowAnimationWorkerElement with its AX handle behind WindowRaw. It is not safe
// for concurrent use; the listener loop is its only owner.
type axWindow struct {
	raw WindowRaw
	// pidValue is the window's process ID; one that is not positive is unknown.
	pidValue int32
	bundle   optional[string]
	id       uint32
	clock    func() float64
	launch   optional[float64]
	// launchTime reads the launch time of pid now; nil disables the identity check.
	launchTime func(pid int32) (float64, bool)

	st         windowState
	cadence    resizeCadence
	budget     frameBudget
	resizeCost float64
	resizeWork float64
	hint       *Size
	readCount  int
	writeCount int
}

// newAXWindow returns an element for raw. The cadence starts from the display's
// frame interval, as the animator prepares it for every motion.
func newAXWindow(raw WindowRaw, opts elementOptions) *axWindow {
	clock := opts.clock
	if clock == nil {
		clock = func() float64 { return 0 }
	}
	interval := opts.displayRate
	if interval <= 0 {
		interval = 1.0 / 60
	}
	e := &axWindow{
		raw:        raw,
		pidValue:   opts.pid,
		bundle:     opts.bundle,
		id:         opts.windowID,
		clock:      clock,
		launch:     opts.launch,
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
func (e *axWindow) rebind(raw WindowRaw) {
	if e.raw != nil && e.raw != raw {
		e.raw.Release()
	}
	e.raw = raw
}

// release drops the element's window reference.
func (e *axWindow) release() {
	if e.raw != nil {
		e.raw.Release()
		e.raw = nil
	}
}

// prepare starts a motion on the element, as the animator's worker does before
// core.animate: the size budget, the cadence for the frame interval, the minimum size hint.
func (e *axWindow) prepare(frameInterval float64) {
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
func (e *axWindow) measure(operation string, body func() AXResult) AXResult {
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

// --- element ---------------------------------------------------------------

func (e *axWindow) windowID() uint32 { return e.id }

func (e *axWindow) pid() (int32, bool) { return e.pidValue, e.pidValue > 0 }

func (e *axWindow) bundleIdentifier() (string, bool) { return e.bundle.get() }

func (e *axWindow) isFullScreen() bool {
	if e.raw == nil {
		return false
	}
	value, ok := e.raw.FullScreen()
	return ok && value
}

func (e *axWindow) minimumSize() (Size, bool) {
	if e.hint == nil {
		return Size{}, false
	}
	return *e.hint, true
}

func (e *axWindow) state() *windowState { return &e.st }

// positionValue reads the origin, through the readback cache when one is active.
func (e *axWindow) positionValue() (Point, bool) {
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
func (e *axWindow) sizeValue() (Size, bool) {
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

func (e *axWindow) size() (Size, bool) { return e.sizeValue() }

// frame ports WindowAnimationElement.frame. A frame with neither value cached is read
// in one call first. A missing position or size is the null frame.
func (e *axWindow) frame() geometry.Rect {
	if reads := e.st.reads; reads != nil && reads.position == nil && reads.size == nil {
		e.readAnimationGeometry()
	}
	position, ok := e.positionValue()
	if !ok {
		return nullFrame
	}
	size, ok := e.sizeValue()
	if !ok {
		return nullFrame
	}
	return geometry.Rect{X: position.X, Y: position.Y, Width: size.Width, Height: size.Height}
}

// readAnimationGeometry ports WindowAnimationElement.readAnimationGeometry. It reports
// false, and caches nothing, when no readback is active or the read fails.
func (e *axWindow) readAnimationGeometry() bool {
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
func (e *axWindow) animationAllowsSizeRead(reservingMotion bool) bool {
	if reads := e.st.reads; reads != nil && reads.size != nil {
		return true
	}
	return e.budget.allowsSizeRead(e.clock(), e.cadence.frameInterval, e.resizeCost, reservingMotion)
}

// sizeWriteDue ports animationSizeWriteIsDue.
func (e *axWindow) sizeWriteDue(at float64) bool {
	tolerance := swiftMin(e.st.sizeInterval, e.st.resizeResponse.frameInterval) * 0.1
	return at-e.st.lastSizeWrite >= e.st.sizeInterval-tolerance
}

// invalidateReads drops the readbacks a size write affects, as animationReads?.invalidate does.
func (e *axWindow) invalidateReads() {
	if e.st.reads != nil {
		e.st.reads.invalidate()
	}
}

// mayWrite ports the identity half of WindowAnimationElement.mayWrite: the process still
// has the launch time the motion started with, so a reused process ID is never written to.
// The request-current half is the core's cancellation. A nil launchTime disables the check.
func (e *axWindow) mayWrite() bool {
	if e.launchTime == nil {
		return true
	}
	current, ok := e.launchTime(e.pidValue)
	launch, read := e.launch.get()
	return read && ok && current == launch
}

// writeAnimationPosition ports WindowAnimationElement.writeAnimationPosition. It clears the
// position and the server frame readback before the write. A write the identity check
// refuses returns AXCannotComplete without writing or counting.
func (e *axWindow) writeAnimationPosition(p Point) AXResult {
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
func (e *axWindow) writeAnimationSize(s Size) AXResult {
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
func (e *axWindow) setFrame(frame geometry.Rect, adjustSizeFirst, adjustPosition bool) {
	if adjustSizeFirst && e.writeAnimationSize(sizeOf(frame)) != AXSuccess {
		return
	}
	if adjustPosition && e.writeAnimationPosition(Point{X: frame.X, Y: frame.Y}) != AXSuccess {
		return
	}
	_ = e.writeAnimationSize(sizeOf(frame))
}

// setAnimationFrame ports WindowAnimationElement.setAnimationFrame: size, then the position
// unless resizeOnly. It reports whether both writes succeeded.
func (e *axWindow) setAnimationFrame(frame geometry.Rect, resizeOnly bool) bool {
	if e.writeAnimationSize(sizeOf(frame)) != AXSuccess {
		return false
	}
	if !resizeOnly && e.writeAnimationPosition(Point{X: frame.X, Y: frame.Y}) != AXSuccess {
		return false
	}
	return true
}

// beginAnimatedAdjustment ports WindowAnimationElement.beginAnimatedAdjustment. The
// Enhanced UI policy stays in place for the whole motion; the returned function ends it.
func (e *axWindow) beginAnimatedAdjustment() func() {
	if e.raw == nil {
		return func() {}
	}
	return e.raw.BeginAdjustment()
}

// constrainedFrame is one constrained frame write as its stages see it. The requested
// fields are set by setConstrainedAnimationFrame; the stages fill in the decisions they make.
type constrainedFrame struct {
	frame             geometry.Rect // the requested frame, trimmed while growth is limited to room
	placement         Placement
	origin            geometry.Rect
	progress          float64
	previous          *geometry.Rect
	maximumCorrection float64

	predicted        bool   // the write policy trusts the frame without a size readback
	preparedPosition *Point // the origin written before growing, which the motion resumes from
	now              float64
	deferred         bool  // the size write waits for a later frame
	sizeUnchanged    bool  // the window already has the requested size
	resized          bool  // the size is settled: unchanged, deferred, or written
	actualSize       *Size // the size the window reports, when it is usable
	resolved         geometry.Rect
}

// setConstrainedAnimationFrame ports WindowAnimationElement.setConstrainedAnimationFrame.
// It writes one intermediate or final frame of a motion and returns the frame the window
// reached, with false when the write did not take and the motion must recover.
func (e *axWindow) setConstrainedAnimationFrame(frame geometry.Rect, placement Placement, origin geometry.Rect,
	progress float64, previousFrame *geometry.Rect, maximumCorrection float64) (geometry.Rect, bool) {
	st := &e.st
	if progress < finalProgress && st.observedFrame != nil {
		observed := *st.observedFrame
		previous := observed
		if previousFrame != nil {
			previous = *previousFrame
		}
		return e.setObservedAnimationFrame(frame, observed, placement, origin, previous)
	}
	st.sizeDeferred = false
	w := &constrainedFrame{frame: frame, placement: placement, origin: origin, progress: progress,
		previous: previousFrame, maximumCorrection: maximumCorrection}
	e.limitGrowthToRoom(w)
	w.predicted = st.policy != nil && st.policy.mayPredict(w.frame, previousFrame, placement, progress)
	e.writeLeadingPosition(w)
	if e.abortOnYield(progress) {
		return nullFrame, false
	}
	if !e.resizeBeforeMove(w) {
		return nullFrame, false
	}
	e.measureActualSize(w)
	if e.abortOnYield(progress) {
		return nullFrame, false
	}
	if !e.moveToResolvedOrigin(w) {
		return nullFrame, false
	}
	if e.abortOnYield(progress) {
		return nullFrame, false
	}
	if !w.resized || w.actualSize == nil {
		e.resetPolicy()
		return nullFrame, false
	}
	e.recordWritePolicy(w)
	return w.resolved, true
}

// limitGrowthToRoom trims growth, early in the motion, to the room the window already has
// at its origin. Growing into that room does not expose a second position write, and the
// size is deferred so the next step can move first.
func (e *axWindow) limitGrowthToRoom(w *constrainedFrame) {
	if !(w.progress < growthPhaseProgress) || w.previous == nil {
		return
	}
	if _, ok := w.placement.positionBeforeGrowing(*w.previous, w.frame); !ok {
		return
	}
	bounds := w.placement.screenFrame
	if w.frame.Width > w.previous.Width {
		w.frame.Width = swiftMin(w.frame.Width, swiftMax(w.previous.Width, bounds.EndX()-w.previous.X))
	}
	if w.frame.Height > w.previous.Height {
		w.frame.Height = swiftMin(w.frame.Height, swiftMax(w.previous.Height, bounds.EndY()-w.previous.Y))
	}
	e.st.sizeDeferred = true
}

// writeLeadingPosition moves the origin before the window grows, once the motion is near
// its end. The origin written is the one the rest of the frame is planned from.
func (e *axWindow) writeLeadingPosition(w *constrainedFrame) {
	if w.progress >= growthPhaseProgress && w.previous != nil {
		if position, ok := w.placement.positionBeforeGrowing(*w.previous, w.frame); ok &&
			e.writeAnimationPosition(position) == AXSuccess {
			p := position
			w.preparedPosition = &p
		}
	}
}

// abortOnYield reports whether an intermediate frame must stop because the app asked the
// motion to yield. The motion then recovers. A final frame never yields.
func (e *axWindow) abortOnYield(progress float64) bool {
	if progress < finalProgress && e.st.yieldRequested {
		e.st.needsRecovery = true
		return true
	}
	return false
}

// resizeBeforeMove writes the size before the origin moves on the shrinking axes, so a
// refused shrink does not leave the wider window at the narrower frame's origin. It reports
// false when the size did not settle, or the motion yielded, and the motion must recover.
func (e *axWindow) resizeBeforeMove(w *constrainedFrame) bool {
	st := &e.st
	w.sizeUnchanged = w.progress < finalProgress && w.previous != nil &&
		w.previous.Width == w.frame.Width && w.previous.Height == w.frame.Height
	w.now = e.clock()
	w.deferred = w.progress < sizeDeferProgress && w.previous != nil && w.preparedPosition == nil && st.sizeInterval > 0 &&
		(!e.sizeWriteDue(w.now) || (st.needsPositionStep && (w.frame.X != w.previous.X || w.frame.Y != w.previous.Y)))
	st.sizeDeferred = st.sizeDeferred || (w.deferred && !w.sizeUnchanged)
	st.needsPositionStep = !w.sizeUnchanged && !w.deferred
	w.resized = w.sizeUnchanged || w.deferred
	if !w.resized {
		w.resized = e.writeAnimationSize(sizeOf(w.frame)) == AXSuccess
	}
	if !w.sizeUnchanged && !w.deferred {
		st.lastSizeWrite = w.now
		e.invalidateReads()
	}
	if w.progress < finalProgress && (!w.resized || st.yieldRequested) {
		st.needsRecovery = true
		e.resetPolicy()
		return false
	}
	return true
}

// measureActualSize chooses the size to finish positioning with. Shrinking axes are
// finished at the size the app gave the window, not the one requested. Otherwise the
// window is read back, unless the write policy predicted the size.
func (e *axWindow) measureActualSize(w *constrainedFrame) {
	switch {
	case w.deferred || w.sizeUnchanged:
		if w.previous != nil {
			w.actualSize = validSize(sizeOf(*w.previous))
		}
	case w.predicted:
		w.actualSize = validSize(sizeOf(w.frame))
	default:
		if size, ok := e.sizeValue(); ok {
			w.actualSize = validSize(size)
		}
	}
}

// moveToResolvedOrigin writes the origin the placement resolves for the size the window
// reports, and records the resolved frame. It reports false when the origin write fails.
// Motion continues even when the resize failed, so native display settlement does not
// stall every intermediate position.
func (e *axWindow) moveToResolvedOrigin(w *constrainedFrame) bool {
	st := &e.st
	fitSize := sizeOf(w.frame)
	if w.actualSize != nil {
		fitSize = *w.actualSize
	}
	resolved := w.placement.frame(w.frame, fitSize, w.origin, w.progress)
	if w.progress < finalProgress && w.previous != nil {
		previous := geometry.Rect{X: w.previous.X, Y: w.previous.Y, Width: w.previous.Width, Height: w.previous.Height}
		if w.preparedPosition != nil {
			previous.X, previous.Y = w.preparedPosition.X, w.preparedPosition.Y
		}
		resolved = w.placement.intermediateFrame(resolved, w.frame, previous, w.maximumCorrection)
	}
	var current *Point
	switch {
	case w.preparedPosition != nil:
		current = w.preparedPosition
	case w.previous != nil:
		p := Point{X: w.previous.X, Y: w.previous.Y}
		current = &p
	}
	resolvedOrigin := Point{X: resolved.X, Y: resolved.Y}
	if current == nil || *current != resolvedOrigin {
		if e.writeAnimationPosition(resolvedOrigin) != AXSuccess {
			st.needsRecovery = w.progress < finalProgress
			e.resetPolicy()
			return false
		}
		if reads := st.reads; reads != nil {
			reads.position = nil
			reads.server = nil
		}
	}
	w.resolved = resolved
	return true
}

// recordWritePolicy tells the write policy what was requested, when the motion has one.
// The policy keeps a request only when the window landed on it.
func (e *axWindow) recordWritePolicy(w *constrainedFrame) {
	st := &e.st
	if st.policy == nil {
		return
	}
	if w.deferred || near(w.resolved, w.frame, SizeTolerance) {
		st.policy.requested(w.resolved)
	} else {
		st.policy.reset()
	}
}

// observedFrame is the planning state of one observed-frame step: the observed frame, the
// size it is planned at, and the position chosen for it.
type observedFrame struct {
	requested    geometry.Rect
	observed     geometry.Rect
	placement    Placement
	intermediate Placement
	origin       geometry.Rect
	previous     geometry.Rect
	now          float64
	current      geometry.Rect // the observed origin at the planned size
	currentSize  Size
	room         optional[Point] // where the window can grow from, if it has room
	size         Size            // the requested size, trimmed to the room the window has
	safeSize     Size            // the size the position may be planned against
	grows        bool
	freshSize    bool
	resizeDue    bool
	position     Point
	probe        bool
}

// setObservedAnimationFrame ports the private WindowAnimationElement.setObservedAnimationFrame.
// It is used while the window's last observed frame is known and the motion has not
// finished: it moves to safe positions first, and sizes only when the readback allows it.
func (e *axWindow) setObservedAnimationFrame(requested geometry.Rect, observed geometry.Rect, placement Placement,
	origin geometry.Rect, previous geometry.Rect) (geometry.Rect, bool) {
	o := e.planObservedFrame(requested, observed, placement, origin, previous)
	e.planSafePosition(o)
	e.probeConstrainedEdge(o)
	if !e.submitObservedPosition(o) {
		return nullFrame, false
	}
	achieved := geometry.Rect{X: o.position.X, Y: o.position.Y, Width: o.currentSize.Width, Height: o.currentSize.Height}
	if e.st.yieldRequested {
		return achieved, true
	}
	if o.grows && !o.freshSize {
		e.st.needsFreshGeometry = true
		return achieved, true
	}
	e.resizeObservedFrame(o)
	return achieved, true
}

// planObservedFrame sets up one observed-frame step: the time, the size the window is
// planned at, and the room it has to grow. The motion is marked deferred until a position is
// written.
func (e *axWindow) planObservedFrame(requested, observed geometry.Rect, placement Placement,
	origin, previous geometry.Rect) *observedFrame {
	st := &e.st
	now := e.clock()
	if st.verificationTime != nil {
		now = *st.verificationTime
	}
	st.motionApplied = false
	st.sizeDeferred = true
	currentSize := st.resizeResponse.planningSize(sizeOf(observed), now)
	current := geometry.Rect{X: observed.X, Y: observed.Y, Width: currentSize.Width, Height: currentSize.Height}
	room := optionalOf(placement.positionBeforeGrowing(current, requested))
	size := sizeOf(requested)
	if room.isSet() {
		size.Width = swiftMin(size.Width, swiftMax(currentSize.Width, placement.screenFrame.EndX()-observed.X))
		size.Height = swiftMin(size.Height, swiftMax(currentSize.Height, placement.screenFrame.EndY()-observed.Y))
	}
	grows := size.Width > currentSize.Width+resizeTolerance || size.Height > currentSize.Height+resizeTolerance
	freshSize := now-st.observedAt <= st.resizeResponse.freshnessInterval() || st.resizeResponse.hasRecentAcceptance(now)
	resizeDue := !st.yieldRequested && (!grows || freshSize) && st.resizeResponse.mayRequest(now) && e.sizeWriteDue(now)
	safeSize := Size{
		Width:  swiftMax(currentSize.Width, size.Width),
		Height: swiftMax(currentSize.Height, size.Height),
	}
	if pending, ok := st.resizeResponse.pendingSize(); ok {
		safeSize.Width = swiftMax(safeSize.Width, pending.Width)
		safeSize.Height = swiftMax(safeSize.Height, pending.Height)
	}
	return &observedFrame{
		requested:    requested,
		observed:     observed,
		placement:    placement,
		intermediate: Placement{screenFrame: placement.screenFrame, constrainToScreen: placement.constrainToScreen, gap: placement.gap},
		origin:       origin,
		previous:     previous,
		now:          now,
		current:      current,
		currentSize:  currentSize,
		room:         room,
		size:         size,
		safeSize:     safeSize,
		grows:        grows,
		freshSize:    freshSize,
		resizeDue:    resizeDue,
	}
}

// planSafePosition chooses the origin that is safe to write before any resize: the origin
// planned for the safe size, moved along with the destination it is coupled to.
func (e *axWindow) planSafePosition(o *observedFrame) {
	st := &e.st
	origin0 := o.intermediate.frame(o.requested, o.safeSize, o.origin, 0)
	o.position = Point{X: origin0.X, Y: origin0.Y}
	if st.destination == nil {
		return
	}
	// A responsive resize can accompany this position write. Only hold motion for a
	// size update that actually has to wait.
	coupledSize := o.currentSize
	if o.resizeDue && st.sizeInterval <= st.resizeResponse.frameInterval {
		coupledSize = o.size
	}
	coordinated := o.placement.coordinatedPosition(o.position, coupledSize, o.previous, o.origin, *st.destination)
	// At a screen edge, movement may be necessary before growth can fit.
	room, hasRoom := o.room.get()
	if !hasRoom || room.X == o.observed.X || o.size.Width > o.current.Width {
		o.position.X = coordinated.X
	}
	if !hasRoom || room.Y == o.observed.Y || o.size.Height > o.current.Height {
		o.position.Y = coordinated.Y
	}
	moved := o.intermediate.frame(geometry.Rect{X: o.position.X, Y: o.position.Y, Width: o.safeSize.Width, Height: o.safeSize.Height}, o.safeSize, o.origin, 0)
	o.position = Point{X: moved.X, Y: moved.Y}
}

// probeConstrainedEdge moves a window that is pressed against a constrained edge one point
// inside that edge, to learn where the edge is. Only the first such probe of a motion is
// flagged as a probe.
func (e *axWindow) probeConstrainedEdge(o *observedFrame) {
	st := &e.st
	dest := st.destination
	if dest == nil || !o.placement.constrainToScreen || !matchesDestination(o.requested, *dest) {
		return
	}
	bounds := inset(o.placement.screenFrame, o.placement.gap, o.placement.gap)
	switch {
	case o.observed.Width > dest.Width+SizeTolerance && o.observed.EndX() > bounds.EndX()+SizeTolerance:
		o.position.X = dest.X - ProbeNudge
		o.probe = !st.edgeProbeSent
	case o.observed.Height > dest.Height+SizeTolerance && o.observed.EndY() > bounds.EndY()+SizeTolerance:
		o.position.Y = dest.Y - ProbeNudge
		o.probe = !st.edgeProbeSent
	}
}

// matchesDestination reports whether a requested frame is the destination for the edge
// probe: its origin is within destinationMatchTolerance and its size is exactly the same.
func matchesDestination(requested, dest geometry.Rect) bool {
	return math.Abs(requested.X-dest.X) <= destinationMatchTolerance &&
		math.Abs(requested.Y-dest.Y) <= destinationMatchTolerance &&
		requested.Width == dest.Width && requested.Height == dest.Height
}

// submitObservedPosition writes the planned origin and records it as expected. It reports
// false when the write fails, and the motion must recover. Safe motion goes out before a
// potentially slow resize.
func (e *axWindow) submitObservedPosition(o *observedFrame) bool {
	st := &e.st
	if o.position != (Point{X: o.observed.X, Y: o.observed.Y}) {
		if e.writeAnimationPosition(o.position) != AXSuccess {
			st.needsRecovery = true
			return false
		}
		expected := o.position
		st.expectedOrigin = &expected
	}
	st.motionApplied = true
	if o.probe {
		st.needsFreshGeometry = true
	}
	return true
}

// resizeObservedFrame sends the size write when the readback allows one. A probe always
// may resize. The size request is recorded with the resize response.
func (e *axWindow) resizeObservedFrame(o *observedFrame) {
	st := &e.st
	needsSize := math.Abs(o.size.Width-o.currentSize.Width) > resizeTolerance ||
		math.Abs(o.size.Height-o.currentSize.Height) > resizeTolerance
	if !needsSize || !(o.probe || st.resizeResponse.mayRequest(o.now)) || !e.sizeWriteDue(o.now) {
		return
	}
	result := e.writeAnimationSize(o.size)
	if o.probe {
		st.edgeProbeSent = true
	}
	st.resizeResponse.requested(o.size, o.currentSize, o.now)
	st.lastSizeWrite = o.now
	if result != AXSuccess {
		st.needsRecovery = true
	}
}

// resetPolicy resets the write policy, when the motion has one.
func (e *axWindow) resetPolicy() {
	if e.st.policy != nil {
		e.st.policy.reset()
	}
}

// validSize returns size when both dimensions are finite and positive, and nil otherwise.
func validSize(size Size) *Size {
	if !finite(size.Width) || !finite(size.Height) || size.Width <= 0 || size.Height <= 0 {
		return nil
	}
	return &size
}
