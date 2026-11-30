package main

import (
	"github.com/amammay/gowindowmanager/internal/geometry"
	"math"
)

// Unsnap restore, and the size restores that finish it when a native drag leaves
// the window short of its saved size.

// snapDragSize is a CGSize.
type snapDragSize struct{ Width, Height float64 }

func dragSizeOf(r Rect) snapDragSize { return snapDragSize{Width: r.Width, Height: r.Height} }

// withDragSize is r at its origin with the given size.
func withDragSize(r Rect, s snapDragSize) Rect {
	return Rect{X: r.X, Y: r.Y, Width: s.Width, Height: s.Height}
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
		newRect := dragRestoreFrame(current, dragSizeOf(restore), &initialCursor)
		// Native drag restoration applies the saved size immediately.
		_ = m.windowElement.SetFrame(newRect, newRect.X != current.X || newRect.Y != current.Y)
		// AX can report success while the Dock limits only the width. Keep the
		// unachieved size after consuming snap history so the native drag can
		// make room for it on a later event.
		if needsNativeSizeRestore(achievedSize(m.windowElement), dragSizeOf(restore)) {
			m.nativeSizeRestore = &snapDragNativeSizeRestore{
				windowID:          id,
				size:              dragSizeOf(restore),
				lastAttemptOrigin: snapPoint{X: current.X, Y: current.Y},
			}
		}
	}
	m.history.ForgetLastAction(id)
}

// achievedSize reads a window's size after a write. A failed read counts as
// zero, which is upstream's .null size.
func achievedSize(w snapDragWindow) snapDragSize {
	frame, ok := w.Frame()
	if !ok {
		return snapDragSize{}
	}
	return dragSizeOf(frame)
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
	sizeCategory, placed := m.placedByLastAction(id)
	return placed && sizeCategory
}

// placedByLastAction reports whether the window's drag started at the frame its
// last action left it at, and whether that action is a size action.
func (m *snapDragMachine) placedByLastAction(id uint32) (sizeCategory, placed bool) {
	rect, sizeCategory, ok := m.history.LastAction(id)
	if !ok || m.initialWindowRect == nil || *m.initialWindowRect != rect {
		return false, false
	}
	return sizeCategory, true
}

// getRestoreRect returns the saved size for a window that Rectangle placed where
// it is now.
func (m *snapDragMachine) getRestoreRect(id uint32) (Rect, bool) {
	if m.isRestoreSuppressedBySizeChange(id) {
		return Rect{}, false
	}
	if _, placed := m.placedByLastAction(id); !placed {
		return Rect{}, false
	}
	return m.history.RestoreRect(id)
}

// screenContaining is the first display whose flipped frame holds the point,
// as upstream's NSScreen.screens.first(where:) finds it.
func (m *snapDragMachine) screenContaining(p snapPoint) (snapDragScreen, bool) {
	if m.screens == nil {
		return snapDragScreen{}, false
	}
	for _, screen := range m.screens() {
		if screen.Frame.ContainsPoint(geometry.Point(p)) {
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
	if !ok || !current.IsValid() {
		return
	}
	if !needsNativeSizeRestore(dragSizeOf(current), pending.size) {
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
	// Do not repeatedly ask for growth that still cannot fit at the native
	// drag's current origin.
	if screen, ok := m.screenContaining(point); ok && !growthFits(current, pending.size, screen.Visible) {
		return
	}
	pending.lastAttemptOrigin = snapPoint{X: current.X, Y: current.Y}
	_ = m.windowElement.SetFrame(withDragSize(current, pending.size), false)
	if !needsNativeSizeRestore(achievedSize(m.windowElement), pending.size) {
		m.nativeSizeRestore = nil
	}
}

// growthFits reports whether every dimension of current that has to grow toward
// size stays inside the visible frame's far edges from the current origin.
func growthFits(current Rect, size snapDragSize, visible Rect) bool {
	wideBlocked := current.Width < size.Width-1 && current.X+size.Width > visible.EndX()
	tallBlocked := current.Height < size.Height-1 && current.Y+size.Height > visible.EndY()
	return !wideBlocked && !tallBlocked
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
	if !ok || !current.IsValid() || !needsNativeSizeRestore(dragSizeOf(current), rr.size) {
		return
	}
	target := withDragSize(current, rr.size)
	if screen, ok := m.screenContaining(snapPoint{X: current.X, Y: current.Y}); ok {
		target = constrainFrameToBounds(target, screen.Visible, 0)
	}
	_ = rr.element.SetFrame(target, true)
}

// constrainFrameToBounds is WindowFrameBounds.constrained. It moves frame
// into bounds, and keeps the gap quirk of upstream: the right edge keeps the
// gap, the bottom edge is kept inside by the gap, and the left and top edges
// use no gap at all.
func constrainFrameToBounds(frame, bounds Rect, gap float64) Rect {
	if !frame.IsFinite() || !bounds.IsFinite() {
		return frame
	}
	result := frame
	if result.X < bounds.X {
		result.X = bounds.X
	} else if result.EndX() > bounds.EndX() {
		result.X = bounds.EndX() - result.Width - gap
	}
	// Window coordinates grow downwards; the bottom-first correction is kept.
	if result.EndY() > bounds.EndY() {
		result.Y = bounds.EndY() - result.Height
	} else if result.Y < bounds.Y {
		result.Y = bounds.Y + gap
	}
	return result
}
