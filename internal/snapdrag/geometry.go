package snapdrag

import (
	"math"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

// Upstream's WindowDragGeometry and DragRestorePlacement.

// WindowDragGeometry is upstream's WindowDragGeometry. InitialFrame is nil when
// the AX frame was read before the window was known.
type WindowDragGeometry struct {
	InitialFrame *geometry.Rect
	CurrentFrame geometry.Rect
}

// NewWindowDragGeometry uses the WindowServer frames when both the initial and
// the current server frames are usable, and the AX frames otherwise, so that
// the two sides of a comparison come from the same source.
func NewWindowDragGeometry(initialFrame, initialServerFrame, serverFrame *geometry.Rect, accessibilityFrame func() (geometry.Rect, bool)) (WindowDragGeometry, bool) {
	if usableServerFrame(initialServerFrame) && usableServerFrame(serverFrame) {
		return WindowDragGeometry{InitialFrame: initialServerFrame, CurrentFrame: *serverFrame}, true
	}
	frame, ok := accessibilityFrame()
	if !ok {
		return WindowDragGeometry{}, false
	}
	return WindowDragGeometry{InitialFrame: initialFrame, CurrentFrame: frame}, true
}

// usableServerFrame is a WindowServer frame that the drag geometry accepts.
func usableServerFrame(r *geometry.Rect) bool {
	return r != nil && (*r).IsFinite() && !(*r).IsEmpty()
}

// IsResizing reports whether the window changed size along a shared edge.
func (g WindowDragGeometry) IsResizing() bool {
	if g.InitialFrame == nil {
		return true
	}
	return !g.CurrentFrame.SameSize(*g.InitialFrame) && g.CurrentFrame.SharedEdgeCount(*g.InitialFrame) >= 2
}

// IsMoving reports whether the window changed origin without resizing.
func (g WindowDragGeometry) IsMoving() bool {
	if g.InitialFrame == nil {
		return false
	}
	return !g.IsResizing() && !g.CurrentFrame.SameOrigin(*g.InitialFrame)
}

// MovedWithoutResizing reports a pure move: same size, different origin.
func (g WindowDragGeometry) MovedWithoutResizing() bool {
	return g.InitialFrame != nil && g.InitialFrame.SameSize(g.CurrentFrame) &&
		!g.InitialFrame.SameOrigin(g.CurrentFrame)
}

// ReferenceCursor is DragRestorePlacement.referenceCursor. It maps the
// mouse-down point onto the current frame, or returns fallback when either
// reference is missing.
func ReferenceCursor(current geometry.Rect, initial *geometry.Rect, mouseDown *geometry.Point, fallback geometry.Point) geometry.Point {
	if initial == nil || mouseDown == nil {
		return fallback
	}
	minX, minY := current.MinX(), current.MinY()
	iMinX, iMinY := initial.MinX(), initial.MinY()
	return geometry.Point{X: minX + mouseDown.X - iMinX, Y: minY + mouseDown.Y - iMinY}
}

// Size is a CGSize.
type Size struct{ Width, Height float64 }

// SizeOf is the size of r.
func SizeOf(r geometry.Rect) Size { return Size{Width: r.Width, Height: r.Height} }

// WithSize is r at its origin with the given size.
func WithSize(r geometry.Rect, s Size) geometry.Rect {
	return geometry.Rect{X: r.X, Y: r.Y, Width: s.Width, Height: s.Height}
}

// RestoreFrame is DragRestorePlacement.frame. It keeps the current origin and
// moves only as far right as the grab point needs, so a restore does not shift
// the whole width difference when the cursor crosses the cutoff.
func RestoreFrame(current geometry.Rect, size Size, cursor *geometry.Point) geometry.Rect {
	restored := WithSize(current, size)
	if cursor != nil {
		minX := current.MinX()
		inset := math.Min(32, size.Width/2)
		neededShift := cursor.X - minX - (size.Width - inset)
		restored.X += math.Min(math.Max(0, neededShift), math.Max(0, current.Width-size.Width))
	}
	return restored
}

// NeedsNativeSizeRestore is true when the achieved size differs from the
// requested one by more than SizeTolerance, in either direction.
func NeedsNativeSizeRestore(actual, requested Size) bool {
	return math.Abs(actual.Width-requested.Width) > SizeTolerance ||
		math.Abs(actual.Height-requested.Height) > SizeTolerance
}

// GrowthFits reports whether every dimension of current that has to grow toward
// size stays inside the visible frame's far edges from the current origin.
func GrowthFits(current geometry.Rect, size Size, visible geometry.Rect) bool {
	wideBlocked := current.Width < size.Width-1 && current.X+size.Width > visible.EndX()
	tallBlocked := current.Height < size.Height-1 && current.Y+size.Height > visible.EndY()
	return !wideBlocked && !tallBlocked
}

// ConstrainFrameToBounds is WindowFrameBounds.constrained. It moves frame into
// bounds, and keeps the gap quirk of upstream: the right edge keeps the gap, the
// bottom edge is kept inside by the gap, and the left and top edges use no gap
// at all.
func ConstrainFrameToBounds(frame, bounds geometry.Rect, gap float64) geometry.Rect {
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
