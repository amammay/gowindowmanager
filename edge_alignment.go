package main

import (
	"errors"
	"math"
)

// edgeAlignment selects how a window that the application refused to size to
// its zone is repositioned inside that zone. Values match Rectangle's
// EdgeAlignment, which backs the moveFixedSizeToEdge preference.
type edgeAlignment int

const (
	edgeAlignmentEdgesAndCorners edgeAlignment = 1
	edgeAlignmentCorners         edgeAlignment = 2
	edgeAlignmentCentered        edgeAlignment = 3
	edgeAlignmentLeadingCorner   edgeAlignment = 4
	defaultEdgeAlignment                       = edgeAlignmentEdgesAndCorners
)

// edgeAlignmentTolerance is the size difference, in points, below which an
// axis is left alone, as upstream ClampedWindowAligner.alignmentTolerance does.
const edgeAlignmentTolerance = 1.0

// edgeAlignmentFromSetting maps the moveFixedSizeToEdge setting to a mode. Zero
// and unknown values select the default; validation rejects unknown values
// before a session is built.
func edgeAlignmentFromSetting(v int) edgeAlignment {
	switch edgeAlignment(v) {
	case edgeAlignmentEdgesAndCorners, edgeAlignmentCorners, edgeAlignmentCentered, edgeAlignmentLeadingCorner:
		return edgeAlignment(v)
	}
	return defaultEdgeAlignment
}

// alignmentEdges records which edges of a target coincide exactly with the
// usable frame of its display. Y grows downward, so top is minY and bottom is maxY.
type alignmentEdges struct {
	top, bottom, left, right bool
}

// sharedAlignmentEdges compares the calculated target, before window gaps, with
// the usable frame it was placed on. The comparison is exact, as upstream's
// sharedEdges is.
func sharedAlignmentEdges(initial, bounds Rect) alignmentEdges {
	return alignmentEdges{
		top:    initial.Y == bounds.Y,
		bottom: initial.EndY() == bounds.EndY(),
		left:   initial.X == bounds.X,
		right:  initial.EndX() == bounds.EndX(),
	}
}

// isCorner reports whether the shared edges form a corner: exactly one
// horizontal edge and exactly one vertical edge.
func (e alignmentEdges) isCorner() bool {
	return e.top != e.bottom && e.left != e.right
}

// alignmentEdgesFor returns the edges that steer alignment for mode.
// edgesAndCorners keeps every shared edge, corners keeps them only when they
// form a corner, and centered keeps none. leadingCorner does not use edges.
func alignmentEdgesFor(mode edgeAlignment, initial, bounds Rect) alignmentEdges {
	edges := sharedAlignmentEdges(initial, bounds)
	switch mode {
	case edgeAlignmentCorners:
		if edges.isCorner() {
			return edges
		}
		return alignmentEdges{}
	case edgeAlignmentCentered:
		return alignmentEdges{}
	}
	return edges
}

// alignConstrainedFrame returns actual moved within zone, keeping its size. zone
// is the gapped target that was requested; initial is the target before gaps,
// which decides the shared edges against bounds, the visible frame of the
// display. An axis moves only when the window differs from the zone by more
// than edgeAlignmentTolerance. The adjusted frame then, when constrainToScreen
// is set and it fits within bounds, is clamped into bounds as upstream
// WindowFrameBounds.constrained does, with gap applied on the right and top sides.
func alignConstrainedFrame(actual, zone, initial, bounds Rect, mode edgeAlignment, gap float64, constrainToScreen bool) Rect {
	result := actual
	if mode == edgeAlignmentLeadingCorner {
		result.X, result.Y = zone.X, zone.Y
	} else {
		edges := alignmentEdgesFor(mode, initial, bounds)
		if math.Abs(actual.Width-zone.Width) > edgeAlignmentTolerance {
			switch {
			case edges.left && !edges.right:
				result.X = zone.X
			case edges.right && !edges.left:
				result.X = zone.EndX() - actual.Width
			default:
				result.X = math.Round((zone.Width-actual.Width)/2) + zone.X
			}
		}
		if math.Abs(actual.Height-zone.Height) > edgeAlignmentTolerance {
			switch {
			case edges.top && !edges.bottom:
				result.Y = zone.Y
			case edges.bottom && !edges.top:
				result.Y = zone.EndY() - actual.Height
			default:
				result.Y = math.Round((zone.Height-actual.Height)/2) + zone.Y
			}
		}
	}
	if constrainToScreen && result.Width <= bounds.Width && result.Height <= bounds.Height {
		result = clampFrameToBounds(result, bounds, gap)
	}
	return result
}

// clampFrameToBounds moves frame back inside bounds, as upstream
// WindowFrameBounds.constrained does after flipping to Y-down coordinates. The
// gap is applied on the right side and the top side only.
func clampFrameToBounds(frame, bounds Rect, gap float64) Rect {
	r := frame
	if r.X < bounds.X {
		r.X = bounds.X
	} else if r.EndX() > bounds.EndX() {
		r.X = bounds.EndX() - r.Width - gap
	}
	if r.EndY() > bounds.EndY() {
		r.Y = bounds.EndY() - r.Height
	} else if r.Y < bounds.Y {
		r.Y = bounds.Y + gap
	}
	return r
}

// actionResizes reports whether an action resizes the window, as upstream
// WindowAction.resizes does. Center, center-prominently and the display actions
// do not. Move actions resize only when resizeOnDirectionalMove is set. Restore
// is not in the catalogue and reports false.
func actionResizes(action string, resizeOnDirectionalMove bool) bool {
	d, ok := LookupAction(action)
	if !ok {
		return false
	}
	switch d.kind {
	case kindCenter, kindCenterProminent, kindDisplayNext, kindDisplayPrev, kindDisplayIndex:
		return false
	case kindMove:
		return resizeOnDirectionalMove
	}
	return true
}

// actionAllowedToExtendOutsideScreen reports the double-* actions, which may
// leave the visible frame, as upstream allowedToExtendOutsideCurrentScreenArea does.
func actionAllowedToExtendOutsideScreen(action string) bool {
	switch action {
	case "double-height-up", "double-height-down", "double-width-left", "double-width-right":
		return true
	}
	return false
}

// windowTraits are the Accessibility traits that choose the fixed-size mover: a
// window that cannot be resized, and a system dialog.
type windowTraits struct {
	resizable    bool
	systemDialog bool
}

// windowTraitsSource is a window whose traits can be read before writing, as
// upstream reads them when it picks the mover chain. A window without it takes the
// standard chain.
type windowTraitsSource interface {
	WindowTraits() windowTraits
}

// fixedSizeTarget returns the frame upstream's FixedSizeWindowMover writes for a
// window that cannot resize or is a system dialog, and reports whether that mover
// applies. It keeps the window's size, aligns the window inside the gapped target
// zone by the moveFixedSizeToEdge mode, and then clamps it into the visible frame
// when it fits, so the write never asks for a size the application refuses.
//
// willResize follows upstream: the action resizes, or the gapped target differs in
// size from the window. A system dialog takes the fixed-size mover even when it is
// resizable.
func (s *actionSession) fixedSizeTarget(w historyWindow, action string, initial, target, frame Rect, ds []Display, primary int) (Rect, bool) {
	source, ok := w.(windowTraitsSource)
	if !ok || len(ds) == 0 {
		return target, false
	}
	traits := source.WindowTraits()
	willResize := actionResizes(action, s.resizeOnDirectionalMove) ||
		target.Width != frame.Width || target.Height != frame.Height
	if (!traits.resizable && willResize) || traits.systemDialog {
		bounds := ds[BestDisplay(initial, ds, primary)].Visible
		placed := Rect{X: target.X, Y: target.Y, Width: frame.Width, Height: frame.Height}
		return alignConstrainedFrame(placed, target, initial, bounds, s.moveFixedSizeToEdge, max(s.gapSize, 0),
			!actionAllowedToExtendOutsideScreen(action)), true
	}
	return target, false
}

// realignConstrained repositions a window whose resizing write the application
// constrained, so that it stays aligned to the screen edges its target shares.
// writeErr is the error from the write of zone, the gapped target, and initial
// is the target before gaps. ds and primary give the displays the target came
// from; they are empty for restores, which never realign.
//
// It returns the realigned frame and nil when the second write succeeds. When
// the origin would not change, or the second write fails, it returns the error to
// report: the second write's constrained error, or writeErr for any other failure.
func (s *actionSession) realignConstrained(apply func(Rect) error, writeErr error, action string, initial, zone Rect, ds []Display, primary int) (Rect, error) {
	var constrained *constrainedPlacementError
	if !errors.As(writeErr, &constrained) || len(ds) == 0 || !actionResizes(action, s.resizeOnDirectionalMove) {
		return Rect{}, writeErr
	}
	bounds := ds[BestDisplay(initial, ds, primary)].Visible
	aligned := alignConstrainedFrame(constrained.Actual, zone, initial, bounds, s.moveFixedSizeToEdge, max(s.gapSize, 0), !actionAllowedToExtendOutsideScreen(action))
	if aligned.X == constrained.Actual.X && aligned.Y == constrained.Actual.Y {
		return Rect{}, writeErr
	}
	second := apply(aligned)
	if second == nil {
		return aligned, nil
	}
	var again *constrainedPlacementError
	if errors.As(second, &again) {
		return Rect{}, second
	}
	return Rect{}, writeErr
}
