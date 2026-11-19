package main

import "math"

// This file ports the drag-to-snap state machine of upstream SnappingManager:
// handle(event:) and the helpers it calls, and the pure geometry they use. The
// machine has no native code. Every native read goes through snapDragNative,
// snapDragWindow and snapDragHistory, and every visible effect goes through
// snapDragSink, so the order of side effects can be checked with recorded
// events.
//
// Coordinates are flipped (top-left origin, y down), as Rect and AX frames are.
// The zone lookup is injected as resolve. The later wiring converts the cursor
// to Cocoa coordinates and calls snapAreaContainingCursor with
// snapAreaOptionsFor.
//
// The released size restore runs from RunDeferred, which the controller calls
// at the start of its next poll, not from a main-queue turn as upstream does.
//
// Not ported in this slice. Each call site that the slice omits has a TODO:
//   - filter(event:), the Mission Control drag clamp.
//   - WindowAnimator calls (finishForNewDrag, finish), the footprint animation
//     origin and duration, and the blur completion of snapPreviewCompletion.
//     Without blur, upstream orders the footprint out before posting the snap,
//     so the machine hides the preview before every Commit. With blur, upstream
//     keeps the footprint until the placement completes; this port hides it
//     before the commit in both paths, so the blur fades out first.
//   - traceNativeInput diagnostics.
//   - the footprint's waitingForPlacement state, which keyDown and the
//     window-activation notification also clear.
//   - reading the event's target window. The lookup is by the point, and the
//     event's window ID is recorded only.

type snapDragEventKind int

const (
	snapDragDown snapDragEventKind = iota
	snapDragUp
	snapDragDragged
	snapDragKeyDown
)

// snapDragEvent is the part of an NSEvent that the machine reads.
type snapDragEvent struct {
	Kind        snapDragEventKind
	Location    snapPoint // flipped; read only when HasLocation
	HasLocation bool
	Modifiers   uint64  // NSEvent modifier flags
	KeyCode     int     // keyDown only
	Timestamp   float64 // seconds, as NSEvent.timestamp
	// EventWindowID is the window the event targets, 0 when it names none.
	EventWindowID uint32
}

func (ev snapDragEvent) locationPtr() *snapPoint {
	if !ev.HasLocation {
		return nil
	}
	p := ev.Location
	return &p
}

const (
	snapDragEscapeKeyCode         = 53
	snapDragDeviceIndependentMask = uint64(0xffff0000)
	snapDragWindowIDAttemptLimit  = 20
	snapDragWindowIDRetryInterval = 0.1
	snapDragSizeTolerance         = 1.0
)

// snapDragConfig holds the settings the machine reads on every event.
type snapDragConfig struct {
	// SnapModifiers is upstream's snapModifiers. Zero requires no modifiers.
	SnapModifiers               uint64
	UnsnapRestore               bool
	UnsnapRestoreFromSizeChange bool
	// ObtainWindowOnClick looks up the window at mouse-down, as upstream's
	// obtainWindowOnClick does. When it is false, the lookup happens on the
	// first drag, through the window-ID retry path.
	ObtainWindowOnClick bool
	// HapticFeedbackOnSnap plays the alignment haptic when a drag enters a new
	// snap zone.
	HapticFeedbackOnSnap bool
}

// snapDragConfigFrom reads the drag settings from a snapshot.
func snapDragConfigFrom(s SettingsSnapshot) snapDragConfig {
	var mods uint64
	if s.SnapModifiers > 0 {
		mods = uint64(s.SnapModifiers)
	}
	return snapDragConfig{
		SnapModifiers:               mods,
		UnsnapRestore:               s.UnsnapRestore,
		UnsnapRestoreFromSizeChange: s.UnsnapRestoreFromSizeChange,
		ObtainWindowOnClick:         s.ObtainWindowOnClick,
		HapticFeedbackOnSnap:        s.HapticFeedbackOnSnap,
	}
}

// snapDragNative is the native reads the machine needs.
type snapDragNative interface {
	// WindowUnderCursor is AccessibilityElement.getWindowElementUnderCursor.
	// It returns false when no window is found.
	WindowUnderCursor(loc snapPoint, hasLoc bool, eventWindowID uint32) (snapDragWindow, bool)
	// ServerFrame is the WindowServer bounds of a window.
	ServerFrame(id uint32) (Rect, bool)
	// CursorLocation is NSEvent.mouseLocation, used when an event has no location.
	CursorLocation() snapPoint
}

// snapDragWindow is one window's Accessibility element.
type snapDragWindow interface {
	ID() (uint32, bool)
	// Frame is the AX frame. It returns false where upstream's frame is .null.
	Frame() (Rect, bool)
	// SetFrame writes the position when adjustPosition is set, then the size,
	// as upstream's setFrame does with adjustSizeFirst: false, which every
	// restore path passes. AX failures are not reported upstream either, so the
	// caller reads the achieved frame back instead.
	SetFrame(frame Rect, adjustPosition bool) error
}

// snapDragHistory is the part of AppDelegate.windowHistory the machine uses.
type snapDragHistory interface {
	// LastAction is lastRectangleActions[id]. sizeCategory is action.category == .size.
	LastAction(id uint32) (rect Rect, sizeCategory bool, ok bool)
	ForgetLastAction(id uint32)
	// RestoreRect is restoreRects[id].
	RestoreRect(id uint32) (Rect, bool)
	SetRestoreRect(id uint32, r Rect)
	// ClearRestoreRect is restoreRects[id] = nil.
	ClearRestoreRect(id uint32)
}

// snapDragSink receives the machine's visible effects.
type snapDragSink interface {
	// ShowPreview replaces getBoxRect and showSnapPreview. current is the
	// window's frame as the machine read it. The box geometry belongs to a
	// later slice.
	ShowPreview(area snapArea, window snapDragWindow, current Rect)
	// HidePreview is box?.orderOut.
	HidePreview()
	// Commit is action.postSnap. window and the id may be absent.
	Commit(area snapArea, window snapDragWindow, id uint32, hasID bool)
}

// snapDragPreviewHandoff lets the native sink retain a visible blurred
// preview for the identified window until the placement completes.
type snapDragPreviewHandoff interface {
	HoldPreview(snapArea, snapDragWindow, uint32) bool
}

// snapDragHaptics is an optional sink method. The machine calls it when
// HapticFeedbackOnSnap is set and a drag enters a new zone, as upstream plays
// the alignment haptic before it shows the preview. A sink without the method
// gets no haptic.
type snapDragHaptics interface {
	Haptic()
}

// snapDragDeps bundles the machine's collaborators.
type snapDragDeps struct {
	Native  snapDragNative
	History snapDragHistory
	Sink    snapDragSink
	Resolve func(loc snapPoint, prior *snapArea) *snapArea
	// Screens returns the displays, flipped, for the size restores.
	Screens func() []snapDragScreen
}

// nativeSnapGesture is upstream's NativeSnapGesture. generation is a counter
// where upstream uses a UUID.
type nativeSnapGesture struct {
	generation   uint64
	held         bool
	cancelled    bool
	observedDrag bool
}

func (g *nativeSnapGesture) begin() {
	g.generation++
	g.held, g.cancelled, g.observedDrag = true, false, false
}

func (g *nativeSnapGesture) drag() {
	if g.held {
		g.observedDrag = true
	}
}

func (g *nativeSnapGesture) cancel() {
	if g.held {
		g.cancelled = true
	}
}

func (g *nativeSnapGesture) end() { g.held = false }

// snapDragSize is a CGSize.
type snapDragSize struct{ Width, Height float64 }

func (r Rect) dragSize() snapDragSize { return snapDragSize{Width: r.Width, Height: r.Height} }

// rectEdges returns CGRect's minX, maxX, minY and maxY, which normalize a
// negative size.
func rectEdges(r Rect) (minX, maxX, minY, maxY float64) {
	return math.Min(r.X, r.X+r.Width), math.Max(r.X, r.X+r.Width),
		math.Min(r.Y, r.Y+r.Height), math.Max(r.Y, r.Y+r.Height)
}

// rectFinite is false where CGRect would be infinite or NaN. Rect has no null
// state, so this is the closest check to CGRect.isNull.
func rectFinite(r Rect) bool {
	for _, v := range [4]float64{r.X, r.Y, r.Width, r.Height} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

// rectIsEmpty is CGRect.isEmpty: no positive width and height.
func rectIsEmpty(r Rect) bool { return r.Width <= 0 || r.Height <= 0 }

// animationRectValid is WindowAnimationGeometry.valid.
func animationRectValid(r Rect) bool {
	return rectFinite(r) && r.Width > 0 && r.Height > 0
}

// animationRectNear is WindowAnimationGeometry.near with a tolerance.
func animationRectNear(a, b Rect, tolerance float64) bool {
	return animationRectValid(a) && animationRectValid(b) &&
		math.Abs(a.X-b.X) <= tolerance && math.Abs(a.Y-b.Y) <= tolerance &&
		math.Abs(a.Width-b.Width) <= tolerance && math.Abs(a.Height-b.Height) <= tolerance
}

// numSharedEdges is CGRect.numSharedEdges(withRect:): how many of the four
// edges are exactly equal.
func numSharedEdges(a, b Rect) int {
	aMinX, aMaxX, aMinY, aMaxY := rectEdges(a)
	bMinX, bMaxX, bMinY, bMaxY := rectEdges(b)
	n := 0
	if aMinX == bMinX {
		n++
	}
	if aMaxX == bMaxX {
		n++
	}
	if aMinY == bMinY {
		n++
	}
	if aMaxY == bMaxY {
		n++
	}
	return n
}

func sameSize(a, b Rect) bool { return a.Width == b.Width && a.Height == b.Height }

func sameOrigin(a, b Rect) bool { return a.X == b.X && a.Y == b.Y }

// usableServerFrame is a WindowServer frame that the drag geometry accepts.
func usableServerFrame(r *Rect) bool {
	return r != nil && rectFinite(*r) && !rectIsEmpty(*r)
}

// windowDragGeometry is upstream's WindowDragGeometry. initialFrame is nil
// when the AX frame was read before the window was known.
type windowDragGeometry struct {
	initialFrame *Rect
	currentFrame Rect
}

// newWindowDragGeometry uses the WindowServer frames when both the initial and
// the current server frames are usable, and the AX frames otherwise, so that
// the two sides of a comparison come from the same source.
func newWindowDragGeometry(initialFrame, initialServerFrame, serverFrame *Rect, accessibilityFrame func() (Rect, bool)) (windowDragGeometry, bool) {
	if usableServerFrame(initialServerFrame) && usableServerFrame(serverFrame) {
		return windowDragGeometry{initialFrame: initialServerFrame, currentFrame: *serverFrame}, true
	}
	frame, ok := accessibilityFrame()
	if !ok {
		return windowDragGeometry{}, false
	}
	return windowDragGeometry{initialFrame: initialFrame, currentFrame: frame}, true
}

func (g windowDragGeometry) isResizing() bool {
	if g.initialFrame == nil {
		return true
	}
	return !sameSize(g.currentFrame, *g.initialFrame) && numSharedEdges(g.currentFrame, *g.initialFrame) >= 2
}

func (g windowDragGeometry) isMoving() bool {
	if g.initialFrame == nil {
		return false
	}
	return !g.isResizing() && !sameOrigin(g.currentFrame, *g.initialFrame)
}

func (g windowDragGeometry) movedWithoutResizing() bool {
	return g.initialFrame != nil && sameSize(*g.initialFrame, g.currentFrame) &&
		!sameOrigin(*g.initialFrame, g.currentFrame)
}

// releasedMovement is WindowDragGeometry.releasedMovement. The two mouse-down
// reads may straddle the first native movement, so AX catching up to the
// server still counts, but a difference that persists between the two sources
// does not.
func releasedMovement(initialAX, initialServer, ax Rect, server *Rect) bool {
	if serverGeometry, ok := newWindowDragGeometry(&initialAX, &initialServer, server, noAccessibilityFrame); ok && serverGeometry.movedWithoutResizing() {
		return true
	}
	if server == nil || !animationRectNear(ax, *server, 1) || animationRectNear(initialAX, ax, 1) {
		return false
	}
	axGeometry, ok := newWindowDragGeometry(&initialAX, nil, nil, func() (Rect, bool) { return ax, true })
	return ok && axGeometry.movedWithoutResizing()
}

func noAccessibilityFrame() (Rect, bool) { return Rect{}, false }

// dragReferenceCursor is DragRestorePlacement.referenceCursor. It maps the
// mouse-down point onto the current frame, or returns fallback when either
// reference is missing.
func dragReferenceCursor(current Rect, initial *Rect, mouseDown *snapPoint, fallback snapPoint) snapPoint {
	if initial == nil || mouseDown == nil {
		return fallback
	}
	minX, _, minY, _ := rectEdges(current)
	iMinX, _, iMinY, _ := rectEdges(*initial)
	return snapPoint{X: minX + mouseDown.X - iMinX, Y: minY + mouseDown.Y - iMinY}
}

// dragRestoreFrame is DragRestorePlacement.frame. It keeps the current origin
// and moves only as far right as the grab point needs, so a restore does not
// shift the whole width difference when the cursor crosses the cutoff.
func dragRestoreFrame(current Rect, size snapDragSize, cursor *snapPoint) Rect {
	restored := Rect{X: current.X, Y: current.Y, Width: size.Width, Height: size.Height}
	if cursor != nil {
		minX, _, _, _ := rectEdges(current)
		inset := math.Min(32, size.Width/2)
		neededShift := cursor.X - minX - (size.Width - inset)
		restored.X += math.Min(math.Max(0, neededShift), math.Max(0, current.Width-size.Width))
	}
	return restored
}

// fullScreenSnapGate is upstream's FullScreenSnapGate. It keeps drag-to-snap
// away from a window in fullscreen, on the display that the window covers.
type fullScreenSnapGate struct {
	isFullScreen bool
	// displayFrame is the display showing the fullscreen window, flipped.
	displayFrame *Rect
	// suspendsListening is set when listening should stop altogether: the
	// window's display is unknown, or it is the only display.
	suspendsListening bool
}

// newFullScreenSnapGate takes flipped frames, as AX and NSScreen give them.
func newFullScreenSnapGate(isFullScreen bool, windowFrame *Rect, displayFrames []Rect) fullScreenSnapGate {
	g := fullScreenSnapGate{isFullScreen: isFullScreen}
	if isFullScreen {
		if d, ok := fullScreenDisplayContaining(windowFrame, displayFrames); ok {
			g.displayFrame = &d
		}
	}
	g.suspendsListening = isFullScreen && (g.displayFrame == nil || len(displayFrames) < 2)
	return g
}

// ignoresGesture reports whether a mouse gesture that starts at loc is left
// alone. loc is nil when the event has no location.
func (g fullScreenSnapGate) ignoresGesture(loc *snapPoint) bool {
	if !g.isFullScreen {
		return false
	}
	if g.displayFrame == nil || loc == nil {
		return true
	}
	return rectContainsPoint(*g.displayFrame, *loc)
}

// fullScreenDisplayContaining is FullScreenSnapGate.display(containing:). It
// returns the display with the largest overlap with the window, and the first
// one on a tie.
func fullScreenDisplayContaining(windowFrame *Rect, displayFrames []Rect) (Rect, bool) {
	if windowFrame == nil || !rectFinite(*windowFrame) || rectIsEmpty(*windowFrame) {
		return Rect{}, false
	}
	var best Rect
	bestArea := 0.0
	found := false
	for _, d := range displayFrames {
		overlap, ok := intersectRects(d, *windowFrame)
		if !ok {
			continue
		}
		if area := overlap.area(); !found || area > bestArea {
			best, bestArea, found = d, area, true
		}
	}
	return best, found
}

// intersectRects is CGRectIntersection with an emptiness test. ok is false
// when the overlap has no area.
func intersectRects(a, b Rect) (Rect, bool) {
	aMinX, aMaxX, aMinY, aMaxY := rectEdges(a)
	bMinX, bMaxX, bMinY, bMaxY := rectEdges(b)
	minX, maxX := math.Max(aMinX, bMinX), math.Min(aMaxX, bMaxX)
	minY, maxY := math.Max(aMinY, bMinY), math.Min(aMaxY, bMaxY)
	if maxX <= minX || maxY <= minY {
		return Rect{}, false
	}
	return Rect{X: minX, Y: minY, Width: maxX - minX, Height: maxY - minY}, true
}

// rectContainsPoint is CGRect.contains: the minimum edges are inside and the
// maximum edges are outside.
func rectContainsPoint(r Rect, p snapPoint) bool {
	minX, maxX, minY, maxY := rectEdges(r)
	return p.X >= minX && p.X < maxX && p.Y >= minY && p.Y < maxY
}

// snapDragNativeSizeRestore is the NativeSizeRestore record. A native drag
// can leave a window short of its saved size, and the record keeps that size
// pending for the retries while the drag continues.
type snapDragNativeSizeRestore struct {
	windowID          uint32
	size              snapDragSize
	lastAttemptOrigin snapPoint
}

// snapDragScreen is one display for the size restores: its flipped frame, which
// picks the display that holds a point, and its flipped visible frame.
type snapDragScreen struct{ Frame, Visible Rect }

// snapDragReleasedRestore is upstream's pendingReleasedRestore operation. It
// is recorded at mouse-up and runs once native tracking has ended. token
// identifies the operation, as upstream's UUID does.
type snapDragReleasedRestore struct {
	token    uint64
	windowID uint32
	size     snapDragSize
	element  snapDragWindow
}

// constrainFrameToBounds is WindowFrameBounds.constrained. It moves frame
// into bounds, and keeps the gap quirk of upstream: the right edge keeps the
// gap, the bottom edge is kept inside by the gap, and the left and top edges
// use no gap at all.
func constrainFrameToBounds(frame, bounds Rect, gap float64) Rect {
	if !rectFinite(frame) || !rectFinite(bounds) {
		return frame
	}
	result := frame
	if result.X < bounds.X {
		result.X = bounds.X
	} else if result.maxX() > bounds.maxX() {
		result.X = bounds.maxX() - result.Width - gap
	}
	// Window coordinates grow downwards; the bottom-first correction is kept.
	if result.maxY() > bounds.maxY() {
		result.Y = bounds.maxY() - result.Height
	} else if result.Y < bounds.Y {
		result.Y = bounds.Y + gap
	}
	return result
}

// snapDragMachine is upstream's SnappingManager drag state. Field names follow
// upstream.
type snapDragMachine struct {
	cfg     snapDragConfig
	native  snapDragNative
	history snapDragHistory
	sink    snapDragSink
	resolve func(loc snapPoint, prior *snapArea) *snapArea
	// stageStrip reports whether a window is in a Stage Manager strip group, which
	// cannot be snapped. Nil reports none.
	stageStrip func(id uint32) bool

	fullScreenGate  fullScreenSnapGate
	ignoringGesture bool
	nativeGesture   nativeSnapGesture
	windowMoving    bool
	previewShown    bool // stands in for box.realIsVisible

	windowElement           snapDragWindow
	windowId                *uint32
	windowIdAttempt         int
	lastWindowIdAttempt     *float64
	initialWindowRect       *Rect
	initialWindowServerRect *Rect
	initialCursorLocation   *snapPoint
	initialEventWindowID    uint32 // 0 when the event named no window
	currentSnapArea         *snapArea
	nativeSizeRestore       *snapDragNativeSizeRestore
	// releasedRestore is the size restore that runs after mouse-up. It keeps
	// its window handle until RunDeferred consumes it.
	releasedRestore *snapDragReleasedRestore
	releaseToken    uint64
	screens         func() []snapDragScreen
}

func newSnapDragMachine(cfg snapDragConfig, deps snapDragDeps) *snapDragMachine {
	return &snapDragMachine{
		cfg:        cfg,
		native:     deps.Native,
		history:    deps.History,
		sink:       deps.Sink,
		resolve:    deps.Resolve,
		screens:    deps.Screens,
		stageStrip: stageStripContains,
	}
}

// Reset ends the gesture in progress without a commit, as a cancelled gesture
// does, and clears the per-gesture state. It is used when listening is
// suspended (a disabled frontmost application) or stopped. Until the next
// mouse-down, dragged events are ignored, and the release that follows is
// swallowed, so a gesture that began before the reset cannot resume.
func (m *snapDragMachine) Reset() {
	m.nativeGesture.end()
	m.resetNativeDragState()
	// Listening stopped drops the released restore, as stopEventMonitor does.
	m.releasedRestore = nil
	m.ignoringGesture = true
}

// SetConfig replaces the settings that the next event reads.
func (m *snapDragMachine) SetConfig(cfg snapDragConfig) { m.cfg = cfg }

// SetFullScreenGate replaces the fullscreen gate. The controller calls it at
// each mouse-down, where upstream's checkFullScreen recomputes it on notifications.
func (m *snapDragMachine) SetFullScreenGate(gate fullScreenSnapGate) { m.fullScreenGate = gate }

// Handle is handle(event:) for keyDown, leftMouseDown, leftMouseUp and
// leftMouseDragged.
func (m *snapDragMachine) Handle(ev snapDragEvent) {
	switch ev.Kind {
	case snapDragKeyDown:
		m.keyDown(ev)
	case snapDragDown:
		m.mouseDown(ev)
	case snapDragUp:
		m.mouseUp(ev)
	case snapDragDragged:
		m.mouseDragged(ev)
	}
}

func (m *snapDragMachine) keyDown(ev snapDragEvent) {
	if ev.KeyCode != snapDragEscapeKeyCode || !m.nativeGesture.held {
		return
	}
	m.nativeGesture.cancel()
	m.currentSnapArea = nil
	m.hidePreview()
}

func (m *snapDragMachine) mouseDown(ev snapDragEvent) {
	// Left alone, as every gesture was while listening stopped for a
	// fullscreen window: no window lookup, no drag tracking.
	m.ignoringGesture = m.fullScreenGate.ignoresGesture(ev.locationPtr())
	if m.ignoringGesture {
		// A release that never arrived must not leave the previous gesture
		// behind.
		if m.nativeGesture.held {
			m.nativeGesture.end()
			m.resetNativeDragState()
		}
		return
	}
	m.beginNativeDrag()
	// TODO: WindowAnimator.shared.finishForNewDrag().
	m.initialCursorLocation = ev.locationPtr()
	// The event's original target is kept for every window-ID retry.
	m.initialEventWindowID = ev.EventWindowID
	if m.cfg.ObtainWindowOnClick {
		m.windowElement = m.windowUnderCursor()
		m.readWindowIdentity()
	}
	// TODO: traceNativeInput(event, phase: "down").
}

func (m *snapDragMachine) mouseUp(ev snapDragEvent) {
	if m.ignoringGesture {
		m.ignoringGesture = false
		return
	}
	m.nativeGesture.end()
	// TODO: traceNativeInput(event, phase: "up").
	// TODO: if windowMoving && currentSnapArea != nil { WindowAnimator.shared.finish() }
	if m.currentSnapArea != nil {
		// A coalesced final drag can leave the preview on the previous zone.
		// Commit the release event's position, including withdrawal from an edge.
		m.currentSnapArea = m.snapAreaForNativeRelease(ev, m.currentSnapArea)
		if m.currentSnapArea == nil {
			m.hidePreview()
		}
	}
	if area := m.currentSnapArea; area != nil {
		m.nativeSizeRestore = nil
		m.commitSnap(*area)
		m.currentSnapArea = nil
	} else if !m.nativeGesture.cancelled {
		// The window may have moved without the drag events showing it. This
		// happens with very quick drags. The footprint is not shown, but the
		// snap still happens when the window's position at mouse-up is in a zone.
		if geometry, ok := m.dragGeometry(); ok && geometry.movedWithoutResizing() {
			// Displayed bounds may still have the old size just after finish().
			if !m.windowMoving && m.windowId != nil {
				m.unsnapRestore(*m.windowId, geometry.currentFrame, ev.locationPtr())
			}
			if area := m.resolve(m.cursorFor(ev), m.currentSnapArea); area != nil {
				if m.canSnap(ev) {
					m.commitSnap(*area)
				} else {
					m.hidePreview()
				}
				m.currentSnapArea = nil
			}
		}
	}
	m.finishNativeSizeRestore()
	m.windowElement = nil
	m.windowId = nil
	m.windowMoving = false
	m.initialWindowRect = nil
	m.initialWindowServerRect = nil
	m.initialCursorLocation = nil
	m.initialEventWindowID = 0
	m.windowIdAttempt = 0
	m.lastWindowIdAttempt = nil
}

func (m *snapDragMachine) mouseDragged(ev snapDragEvent) {
	if m.ignoringGesture {
		return
	}
	m.nativeGesture.drag()
	if m.nativeGesture.cancelled {
		return
	}
	if m.windowId == nil && m.windowIdAttempt < snapDragWindowIDAttemptLimit {
		if m.lastWindowIdAttempt != nil && ev.Timestamp-*m.lastWindowIdAttempt < snapDragWindowIDRetryInterval {
			return
		}
		if m.windowElement == nil {
			m.windowElement = m.windowUnderCursor()
		}
		m.readWindowIdentity()
		m.windowIdAttempt++
		ts := ev.Timestamp
		m.lastWindowIdAttempt = &ts
	}
	var currentRect *Rect
	if !m.windowMoving {
		geometry, ok := m.dragGeometry()
		if !ok {
			return
		}
		current := geometry.currentFrame
		currentRect = &current
		if geometry.isMoving() {
			m.windowMoving = true
			if m.windowId != nil {
				m.unsnapRestore(*m.windowId, current, ev.locationPtr())
			}
		} else if geometry.isResizing() && m.windowId != nil {
			m.history.ForgetLastAction(*m.windowId)
		}
	}
	if !m.windowMoving {
		return
	}
	m.retryNativeSizeRestore(ev.locationPtr())
	if !m.canSnap(ev) {
		if m.currentSnapArea != nil {
			m.hidePreview()
			m.currentSnapArea = nil
		}
		return
	}
	if area := m.resolve(m.cursorFor(ev), m.currentSnapArea); area != nil {
		if m.currentSnapArea != nil && *area == *m.currentSnapArea {
			return
		}
		if currentRect == nil {
			geometry, ok := m.dragGeometry()
			if !ok {
				return
			}
			current := geometry.currentFrame
			currentRect = &current
		}
		if m.cfg.HapticFeedbackOnSnap {
			m.haptic()
		}
		m.showPreview(*area, *currentRect)
		m.currentSnapArea = area
	} else if m.currentSnapArea != nil {
		m.hidePreview()
		m.currentSnapArea = nil
	}
}

// commitSnap posts the snap. A sink can keep a blurred preview through the placement.
func (m *snapDragMachine) commitSnap(area snapArea) {
	// A commit hands the window to the session, so no size restore may follow
	// it. Upstream's restore is cleared by a snap posted from the zone branch,
	// and the same holds for the moved-without-resizing branch here.
	m.nativeSizeRestore = nil
	id, hasID := idValue(m.windowId)
	handoff, canHold := m.sink.(snapDragPreviewHandoff)
	if !m.previewShown || !hasID || !canHold || !handoff.HoldPreview(area, m.windowElement, id) {
		m.hidePreview()
	}
	m.previewShown = false
	m.sink.Commit(area, m.windowElement, id, hasID)
}

// haptic plays the alignment haptic through the sink, when it offers one.
func (m *snapDragMachine) haptic() {
	if h, ok := m.sink.(snapDragHaptics); ok {
		h.Haptic()
	}
}

func (m *snapDragMachine) showPreview(area snapArea, current Rect) {
	m.previewShown = true
	m.sink.ShowPreview(area, m.windowElement, current)
}

// hidePreview is box?.orderOut(nil). It runs even when no preview is shown.
func (m *snapDragMachine) hidePreview() {
	m.previewShown = false
	m.sink.HidePreview()
}

// beginNativeDrag starts a gesture and returns its generation.
func (m *snapDragMachine) beginNativeDrag() uint64 {
	m.releasedRestore = nil
	m.nativeGesture.begin()
	m.resetNativeDragState()
	return m.nativeGesture.generation
}

// resetNativeDragState clears the per-gesture state. The preview is hidden
// only when one is shown, as box?.realIsVisible guards it upstream.
func (m *snapDragMachine) resetNativeDragState() {
	m.nativeSizeRestore = nil
	if m.previewShown {
		m.hidePreview()
	}
	m.currentSnapArea = nil
	m.windowElement = nil
	m.windowId = nil
	m.windowMoving = false
	m.initialWindowRect = nil
	m.initialWindowServerRect = nil
	m.initialCursorLocation = nil
	m.initialEventWindowID = 0
	m.windowIdAttempt = 0
	m.lastWindowIdAttempt = nil
}

// canSnap checks the snap modifiers, and that the window is not in a Stage Manager
// strip group, as upstream's SnappingManager.canSnap does.
func (m *snapDragMachine) canSnap(ev snapDragEvent) bool {
	if m.cfg.SnapModifiers > 0 && ev.Modifiers&snapDragDeviceIndependentMask != m.cfg.SnapModifiers {
		return false
	}
	if m.windowId != nil && m.stageStrip != nil && m.stageStrip(*m.windowId) {
		return false
	}
	return true
}

// cursorFor is the release or drag location, or the cursor when the event has none.
func (m *snapDragMachine) cursorFor(ev snapDragEvent) snapPoint {
	if ev.HasLocation {
		return ev.Location
	}
	return m.native.CursorLocation()
}

func (m *snapDragMachine) snapAreaForNativeRelease(ev snapDragEvent, prior *snapArea) *snapArea {
	if m.nativeGesture.cancelled || !m.canSnap(ev) {
		return nil
	}
	return m.resolve(m.cursorFor(ev), prior)
}

// windowUnderCursor is the window lookup for the mouse-down location and the
// event's target window. It returns nil when no window is found.
func (m *snapDragMachine) windowUnderCursor() snapDragWindow {
	var loc snapPoint
	if m.initialCursorLocation != nil {
		loc = *m.initialCursorLocation
	}
	w, ok := m.native.WindowUnderCursor(loc, m.initialCursorLocation != nil, m.initialEventWindowID)
	if !ok {
		return nil
	}
	return w
}

// readWindowIdentity reads the ID, AX frame and WindowServer frame of
// windowElement, as the mouse-down and window-ID retry paths do.
func (m *snapDragMachine) readWindowIdentity() {
	m.windowId = windowIDOf(m.windowElement)
	m.initialWindowRect = windowFrameOf(m.windowElement)
	m.initialWindowServerRect = m.serverFrameOf(m.windowId)
}

func (m *snapDragMachine) serverFrameOf(id *uint32) *Rect {
	if id == nil {
		return nil
	}
	r, ok := m.native.ServerFrame(*id)
	if !ok {
		return nil
	}
	return &r
}

func (m *snapDragMachine) dragGeometry() (windowDragGeometry, bool) {
	return newWindowDragGeometry(m.initialWindowRect, m.initialWindowServerRect, m.serverFrameOf(m.windowId),
		func() (Rect, bool) {
			if m.windowElement == nil {
				return Rect{}, false
			}
			return m.windowElement.Frame()
		})
}

// unsnapRestore restores a window's saved size when a drag moves it away from
// its snap, and forgets that snap. A window that Rectangle did not place has
// its pre-drag frame recorded instead.
func (m *snapDragMachine) unsnapRestore(id uint32, current Rect, cursor *snapPoint) {
	if !m.cfg.UnsnapRestore {
		return
	}
	if m.isRestoreSuppressedBySizeChange(id) {
		return
	}
	restore, ok := m.getRestoreRect(id)
	if !ok {
		m.setOrClearRestoreRect(id)
		return
	}
	if m.windowElement != nil {
		// cursorLoc ?? NSEvent.mouseLocation: the cursor is read only without an event location.
		var fallback snapPoint
		if cursor != nil {
			fallback = *cursor
		} else {
			fallback = m.native.CursorLocation()
		}
		// Pair the displayed frame with its native grab point, not a newer mouse sample.
		initialCursor := dragReferenceCursor(current, m.initialWindowRect, m.initialCursorLocation, fallback)
		newRect := dragRestoreFrame(current, restore.dragSize(), &initialCursor)
		// Native drag restoration applies the saved size immediately.
		_ = m.windowElement.SetFrame(newRect, newRect.X != current.X || newRect.Y != current.Y)
		// AX can report success while the Dock limits only the width. Keep the
		// unachieved size after consuming snap history so the native drag can
		// make room for it on a later event. A failed read counts as zero,
		// which is upstream's .null size.
		achieved, ok := m.windowElement.Frame()
		if !ok {
			achieved = Rect{}
		}
		if needsNativeSizeRestore(achieved.dragSize(), restore.dragSize()) {
			m.nativeSizeRestore = &snapDragNativeSizeRestore{
				windowID:          id,
				size:              restore.dragSize(),
				lastAttemptOrigin: snapPoint{X: current.X, Y: current.Y},
			}
		}
	}
	m.history.ForgetLastAction(id)
}

// setOrClearRestoreRect is restoreRects[id] = initialWindowRect.
func (m *snapDragMachine) setOrClearRestoreRect(id uint32) {
	if m.initialWindowRect == nil {
		m.history.ClearRestoreRect(id)
		return
	}
	m.history.SetRestoreRect(id, *m.initialWindowRect)
}

// needsNativeSizeRestore is true when the achieved size differs from the
// requested one by more than a point, in either direction.
func needsNativeSizeRestore(actual, requested snapDragSize) bool {
	return math.Abs(actual.Width-requested.Width) > snapDragSizeTolerance ||
		math.Abs(actual.Height-requested.Height) > snapDragSizeTolerance
}

// isRestoreSuppressedBySizeChange reports whether the window's last action was a
// size action, which the user has opted out of restoring from.
func (m *snapDragMachine) isRestoreSuppressedBySizeChange(id uint32) bool {
	if m.cfg.UnsnapRestoreFromSizeChange {
		return false
	}
	rect, sizeCategory, ok := m.history.LastAction(id)
	if !ok || m.initialWindowRect == nil || *m.initialWindowRect != rect {
		return false
	}
	return sizeCategory
}

// getRestoreRect returns the saved size for a window that Rectangle placed where
// it is now.
func (m *snapDragMachine) getRestoreRect(id uint32) (Rect, bool) {
	if m.isRestoreSuppressedBySizeChange(id) {
		return Rect{}, false
	}
	rect, _, ok := m.history.LastAction(id)
	if !ok || m.initialWindowRect == nil || *m.initialWindowRect != rect {
		return Rect{}, false
	}
	return m.history.RestoreRect(id)
}

func windowIDOf(w snapDragWindow) *uint32 {
	if w == nil {
		return nil
	}
	id, ok := w.ID()
	if !ok {
		return nil
	}
	return &id
}

func windowFrameOf(w snapDragWindow) *Rect {
	if w == nil {
		return nil
	}
	r, ok := w.Frame()
	if !ok {
		return nil
	}
	return &r
}

func idValue(p *uint32) (uint32, bool) {
	if p == nil {
		return 0, false
	}
	return *p, true
}

// screenContaining is the first display whose flipped frame holds the point,
// as upstream's NSScreen.screens.first(where:) finds it.
func (m *snapDragMachine) screenContaining(p snapPoint) (snapDragScreen, bool) {
	if m.screens == nil {
		return snapDragScreen{}, false
	}
	for _, screen := range m.screens() {
		if rectContainsPoint(screen.Frame, p) {
			return screen, true
		}
	}
	return snapDragScreen{}, false
}

// retryNativeSizeRestore is upstream's retryNativeSizeRestore. It runs on each
// drag event while the window moves. The pending size is applied again when
// the window has moved since the last attempt, unless the growth cannot fit at
// the current origin on the display under the cursor. Position stays with the
// app, so only the size is written.
func (m *snapDragMachine) retryNativeSizeRestore(cursor *snapPoint) {
	pending := m.nativeSizeRestore
	if pending == nil || m.windowId == nil || pending.windowID != *m.windowId ||
		m.windowElement == nil || !m.cfg.UnsnapRestore {
		return
	}
	current, ok := m.windowElement.Frame()
	if !ok || !animationRectValid(current) {
		return
	}
	if !needsNativeSizeRestore(current.dragSize(), pending.size) {
		m.nativeSizeRestore = nil
		return
	}
	if current.X == pending.lastAttemptOrigin.X && current.Y == pending.lastAttemptOrigin.Y {
		return
	}
	point := snapPoint{X: current.X + current.Width/2, Y: current.Y + current.Height/2}
	if cursor != nil {
		point = *cursor
	}
	if screen, ok := m.screenContaining(point); ok {
		// Do not repeatedly ask for growth that still cannot fit at the native
		// drag's current origin.
		if current.Width < pending.size.Width-1 && current.X+pending.size.Width > screen.Visible.maxX() {
			return
		}
		if current.Height < pending.size.Height-1 && current.Y+pending.size.Height > screen.Visible.maxY() {
			return
		}
	}
	pending.lastAttemptOrigin = snapPoint{X: current.X, Y: current.Y}
	_ = m.windowElement.SetFrame(Rect{X: current.X, Y: current.Y, Width: pending.size.Width, Height: pending.size.Height}, false)
	achieved, ok := m.windowElement.Frame()
	if !ok {
		achieved = Rect{}
	}
	if !needsNativeSizeRestore(achieved.dragSize(), pending.size) {
		m.nativeSizeRestore = nil
	}
}

// finishNativeSizeRestore is upstream's finishNativeSizeRestore. At mouse-up
// the pending size is handed to RunDeferred, when the history has no last
// action for the window. The window handle stays with the machine until then.
// The record is cleared either way.
func (m *snapDragMachine) finishNativeSizeRestore() {
	pending := m.nativeSizeRestore
	if pending == nil || m.windowElement == nil {
		m.nativeSizeRestore = nil
		return
	}
	if _, _, ok := m.history.LastAction(pending.windowID); ok {
		m.nativeSizeRestore = nil
		return
	}
	m.nativeSizeRestore = nil
	m.releaseToken++
	m.releasedRestore = &snapDragReleasedRestore{
		token:    m.releaseToken,
		windowID: pending.windowID,
		size:     pending.size,
		element:  m.windowElement,
	}
}

// RunDeferred runs the released size restore that mouse-up recorded. The
// controller calls it at the start of its next poll, which is the next
// listener loop, not the next main-queue turn as upstream's
// DispatchQueue.main.async is. The guards are checked here, when the work runs.
// The record is consumed either way, as a failed guard leaves nothing pending
// upstream either.
func (m *snapDragMachine) RunDeferred() {
	rr := m.releasedRestore
	if rr == nil {
		return
	}
	m.releasedRestore = nil
	if m.nativeGesture.held || !m.cfg.UnsnapRestore {
		return
	}
	if _, _, ok := m.history.LastAction(rr.windowID); ok {
		return
	}
	current, ok := rr.element.Frame()
	if !ok || !animationRectValid(current) || !needsNativeSizeRestore(current.dragSize(), rr.size) {
		return
	}
	target := Rect{X: current.X, Y: current.Y, Width: rr.size.Width, Height: rr.size.Height}
	if screen, ok := m.screenContaining(snapPoint{X: current.X, Y: current.Y}); ok {
		target = constrainFrameToBounds(target, screen.Visible, 0)
	}
	_ = rr.element.SetFrame(target, true)
}

// holdsWindow reports whether the machine still references w. The controller
// keeps the handle open while this is true.
func (m *snapDragMachine) holdsWindow(w snapDragWindow) bool {
	if w == nil {
		return false
	}
	if w == m.windowElement {
		return true
	}
	return m.releasedRestore != nil && w == m.releasedRestore.element
}
