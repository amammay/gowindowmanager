package main

// This file and its siblings port the drag-to-snap state machine of upstream
// SnappingManager: handle(event:) and the helpers it calls, and the pure geometry
// they use. The machine has no native code. Every native read goes through
// snapDragNative, snapDragWindow and snapDragHistory, and every visible effect
// goes through snapDragSink, so the order of side effects can be checked with
// recorded events.
//
//   snap_drag.go             the machine's state and its event handlers
//   snap_drag_types.go       events, settings and the collaborator interfaces
//   snap_drag_target.go      the dragged window's identity and the snap effects
//   snap_drag_geometry.go    move and resize classification, restore placement
//   snap_drag_restore.go     unsnap restore and the native size restores
//   snap_drag_fullscreen.go  the fullscreen gate
//   snap_rect.go             the CGRect operations these use
//
// Coordinates are flipped (top-left origin, y down), as Rect and AX frames are.
// The zone lookup is injected as resolve. The controller's resolve converts the
// cursor to Cocoa coordinates and calls snapAreaContainingCursor with the options
// of snapAreaOptionsFor.
//
// The released size restore runs from RunDeferred, which the controller calls
// at the start of its next poll, not from a main-queue turn as upstream does.
//
// Differences from upstream that remain, each marked with a TODO at its call site
// or described in the controller (snap_drag_native.go):
//   - traceNativeInput diagnostics.
//   - the footprint's waitingForPlacement state is handled by the controller:
//     a key press, another window action, a new motion, a mouse-down that
//     cancels the motion and an activation that cancels it all end the held
//     preview.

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
	// finishMotion jumps a running window animation to its destination. Nil does nothing.
	finishMotion func()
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
	if m.windowMoving && m.currentSnapArea != nil && m.finishMotion != nil {
		// Upstream's WindowAnimator.shared.finish(): a motion started during the drag
		// jumps to its destination before the release commits a zone.
		m.finishMotion()
	}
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
		m.snapFastDrag(ev)
	}
	m.finishNativeSizeRestore()
	m.clearDragWindow()
}

// snapFastDrag handles a release without a zone from the drag events. The window
// may have moved without them showing it, which happens with very quick drags.
// The footprint is not shown, but the snap still happens when the window's
// position at mouse-up is in a zone.
func (m *snapDragMachine) snapFastDrag(ev snapDragEvent) {
	geometry, ok := m.dragGeometry()
	if !ok || !geometry.movedWithoutResizing() {
		return
	}
	// Displayed bounds may still have the old size just after finish().
	if !m.windowMoving && m.windowId != nil {
		m.unsnapRestore(*m.windowId, geometry.currentFrame, ev.locationPtr())
	}
	area := m.resolve(m.cursorFor(ev), m.currentSnapArea)
	if area == nil {
		return
	}
	if m.canSnap(ev) {
		m.commitSnap(*area)
	} else {
		m.hidePreview()
	}
	m.currentSnapArea = nil
}

func (m *snapDragMachine) mouseDragged(ev snapDragEvent) {
	if m.ignoringGesture {
		return
	}
	m.nativeGesture.drag()
	if m.nativeGesture.cancelled || !m.retryWindowIdentity(ev) {
		return
	}
	var currentRect *Rect
	if !m.windowMoving {
		var ok bool
		if currentRect, ok = m.detectMovement(ev); !ok {
			return
		}
	}
	if !m.windowMoving {
		return
	}
	m.retryNativeSizeRestore(ev.locationPtr())
	m.updateSnapArea(ev, currentRect)
}

// retryWindowIdentity looks the dragged window up again while it has no ID, up
// to the attempt limit. It returns false for an event inside the retry interval,
// which the drag ignores.
func (m *snapDragMachine) retryWindowIdentity(ev snapDragEvent) bool {
	if m.windowId != nil || m.windowIdAttempt >= snapDragWindowIDAttemptLimit {
		return true
	}
	if m.lastWindowIdAttempt != nil && ev.Timestamp-*m.lastWindowIdAttempt < snapDragWindowIDRetryInterval {
		return false
	}
	if m.windowElement == nil {
		m.windowElement = m.windowUnderCursor()
	}
	m.readWindowIdentity()
	m.windowIdAttempt++
	ts := ev.Timestamp
	m.lastWindowIdAttempt = &ts
	return true
}

// detectMovement classifies the drag of a window that is not yet known to move.
// A move starts the unsnap restore, and a resize forgets the last action. It
// returns the frame it read, and false when no frame can be read.
func (m *snapDragMachine) detectMovement(ev snapDragEvent) (*Rect, bool) {
	geometry, ok := m.dragGeometry()
	if !ok {
		return nil, false
	}
	current := geometry.currentFrame
	if geometry.isMoving() {
		m.windowMoving = true
		if m.windowId != nil {
			m.unsnapRestore(*m.windowId, current, ev.locationPtr())
		}
	} else if geometry.isResizing() && m.windowId != nil {
		m.history.ForgetLastAction(*m.windowId)
	}
	return &current, true
}

// updateSnapArea shows the preview of the zone under a moving window, or
// withdraws it. current is the frame this event already read, or nil.
func (m *snapDragMachine) updateSnapArea(ev snapDragEvent, current *Rect) {
	if !m.canSnap(ev) {
		m.withdrawSnapArea()
		return
	}
	area := m.resolve(m.cursorFor(ev), m.currentSnapArea)
	if area == nil {
		m.withdrawSnapArea()
		return
	}
	if m.currentSnapArea != nil && *area == *m.currentSnapArea {
		return
	}
	if current == nil {
		geometry, ok := m.dragGeometry()
		if !ok {
			return
		}
		current = &geometry.currentFrame
	}
	if m.cfg.HapticFeedbackOnSnap {
		m.haptic()
	}
	m.showPreview(*area, *current)
	m.currentSnapArea = area
}

// withdrawSnapArea hides the preview of the current zone, when there is one.
func (m *snapDragMachine) withdrawSnapArea() {
	if m.currentSnapArea != nil {
		m.hidePreview()
		m.currentSnapArea = nil
	}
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
	m.clearDragWindow()
}

// clearDragWindow forgets the dragged window and what was read about it.
func (m *snapDragMachine) clearDragWindow() {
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
