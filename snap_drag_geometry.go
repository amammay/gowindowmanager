package main

import (
	"math"
)

// Upstream's WindowDragGeometry and DragRestorePlacement.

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

// usableServerFrame is a WindowServer frame that the drag geometry accepts.
func usableServerFrame(r *Rect) bool {
	return r != nil && (*r).IsFinite() && !(*r).IsEmpty()
}

func (g windowDragGeometry) isResizing() bool {
	if g.initialFrame == nil {
		return true
	}
	return !g.currentFrame.SameSize(*g.initialFrame) && g.currentFrame.SharedEdgeCount(*g.initialFrame) >= 2
}

func (g windowDragGeometry) isMoving() bool {
	if g.initialFrame == nil {
		return false
	}
	return !g.isResizing() && !g.currentFrame.SameOrigin(*g.initialFrame)
}

func (g windowDragGeometry) movedWithoutResizing() bool {
	return g.initialFrame != nil && g.initialFrame.SameSize(g.currentFrame) &&
		!g.initialFrame.SameOrigin(g.currentFrame)
}

// dragReferenceCursor is DragRestorePlacement.referenceCursor. It maps the
// mouse-down point onto the current frame, or returns fallback when either
// reference is missing.
func dragReferenceCursor(current Rect, initial *Rect, mouseDown *snapPoint, fallback snapPoint) snapPoint {
	if initial == nil || mouseDown == nil {
		return fallback
	}
	minX, minY := current.MinX(), current.MinY()
	iMinX, iMinY := initial.MinX(), initial.MinY()
	return snapPoint{X: minX + mouseDown.X - iMinX, Y: minY + mouseDown.Y - iMinY}
}

// dragRestoreFrame is DragRestorePlacement.frame. It keeps the current origin
// and moves only as far right as the grab point needs, so a restore does not
// shift the whole width difference when the cursor crosses the cutoff.
func dragRestoreFrame(current Rect, size snapDragSize, cursor *snapPoint) Rect {
	restored := withDragSize(current, size)
	if cursor != nil {
		minX := current.MinX()
		inset := math.Min(32, size.Width/2)
		neededShift := cursor.X - minX - (size.Width - inset)
		restored.X += math.Min(math.Max(0, neededShift), math.Max(0, current.Width-size.Width))
	}
	return restored
}
