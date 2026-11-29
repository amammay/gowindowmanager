package main

import (
	"math"
)

// The frames windows take for a position of the shared edge, and whether a window
// is off its frame.

// coopProposedFrameForAffectedWindow ports CooperativeCornerResize.proposedFrameForAffectedWindow.
// It is for diagnostics only; the proposed frame is not rounded or clamped.
func coopProposedFrameForAffectedWindow(aw coopAffectedWindow, desiredEdge float64, movedEdge coopMovedEdge,
	axis int, newFocusedFrame, screenFrame Rect, gapSize float64) Rect {
	return coopFrameForAffectedWindow(aw, desiredEdge, movedEdge, axis, newFocusedFrame, screenFrame, gapSize)
}

// coopClampedFrameForAffectedWindow ports CooperativeCornerResize.clampedFrameForAffectedWindow.
func coopClampedFrameForAffectedWindow(aw coopAffectedWindow, clampedEdge float64, movedEdge coopMovedEdge,
	axis int, newFocusedFrame, screenFrame Rect, gapSize float64) Rect {
	return roundedFrameInsideVisibleFrame(
		coopFrameForAffectedWindow(aw, clampedEdge, movedEdge, axis, newFocusedFrame, screenFrame, gapSize),
		screenFrame)
}

// coopFrameForAffectedWindow ports CooperativeCornerResize.frameForAffectedWindow:
// the frame an affected window takes when the shared edge is at edge.
func coopFrameForAffectedWindow(aw coopAffectedWindow, edge float64, movedEdge coopMovedEdge, axis int,
	newFocusedFrame, screenFrame Rect, gapSize float64) Rect {
	switch aw.role {
	case coopRoleMatchingFocusedFrame:
		return coopFrameWithMinimumSize(
			coopSameSideFrame(newFocusedFrame, movedEdge, axis, edge, newFocusedFrame, screenFrame),
			aw.minimumSize, axis, screenFrame)
	case coopRoleMatchingMovingSpan:
		return coopFrameWithMinimumSize(
			coopSameSideFrame(aw.layoutFrame, movedEdge, axis, edge, newFocusedFrame, screenFrame),
			aw.minimumSize, axis, screenFrame)
	default:
		return coopFrameWithMinimumSize(
			coopAdjacentFrame(aw.layoutFrame, movedEdge, axis, edge, screenFrame, gapSize),
			aw.minimumSize, axis, screenFrame)
	}
}

// coopSameSideFrame ports CooperativeCornerResize.sameSideFrame: the base frame
// extended from the focused window's fixed edge to edge.
func coopSameSideFrame(baseFrame Rect, movedEdge coopMovedEdge, axis int, edge float64,
	newFocusedFrame, screenFrame Rect) Rect {
	visibleMin := coopAxisMin(screenFrame, axis)
	visibleMax := coopAxisMax(screenFrame, axis)
	switch movedEdge {
	case coopEdgeRight, coopEdgeTop:
		fixedMin := coopClamp(coopAxisMin(newFocusedFrame, axis), visibleMin, visibleMax)
		return coopFrame(baseFrame, axis, fixedMin, edge, screenFrame)
	default:
		fixedMax := coopClamp(coopAxisMax(newFocusedFrame, axis), visibleMin, visibleMax)
		return coopFrame(baseFrame, axis, edge, fixedMax, screenFrame)
	}
}

// coopAdjacentFrame ports CooperativeCornerResize.adjacentFrame: the base frame
// running from the shared edge, past the gap, to the outer edge.
func coopAdjacentFrame(baseFrame Rect, movedEdge coopMovedEdge, axis int, edge float64, screenFrame Rect,
	gapSize float64) Rect {
	switch movedEdge {
	case coopEdgeRight, coopEdgeTop:
		outerMax := math.Min(coopAxisMax(baseFrame, axis), coopAxisMax(screenFrame, axis))
		return coopFrame(baseFrame, axis, edge+gapSize, outerMax, screenFrame)
	default:
		outerMin := math.Max(coopAxisMin(baseFrame, axis), coopAxisMin(screenFrame, axis))
		return coopFrame(baseFrame, axis, outerMin, edge-gapSize, screenFrame)
	}
}

// coopFrame ports CooperativeCornerResize.frame: sets the span on axis from min
// to max (ordered), keeping the perpendicular span clipped to the visible frame.
func coopFrame(baseFrame Rect, axis int, min, max float64, visibleFrame Rect) Rect {
	rect := baseFrame
	orderedMin := math.Min(min, max)
	orderedMax := math.Max(min, max)
	if axis == cornerCycleExpansionHorizontal {
		perpMin := math.Max(baseFrame.stdMinY(), visibleFrame.stdMinY())
		perpMax := math.Min(baseFrame.stdMaxY(), visibleFrame.stdMaxY())
		rect.X = orderedMin
		rect.Width = orderedMax - orderedMin
		rect.Y = perpMin
		rect.Height = math.Max(0, perpMax-perpMin)
	} else {
		perpMin := math.Max(baseFrame.stdMinX(), visibleFrame.stdMinX())
		perpMax := math.Min(baseFrame.stdMaxX(), visibleFrame.stdMaxX())
		rect.X = perpMin
		rect.Width = math.Max(0, perpMax-perpMin)
		rect.Y = orderedMin
		rect.Height = orderedMax - orderedMin
	}
	return rect
}

// roundedFrameInsideVisibleFrame ports CooperativeCornerResize.roundedFrameInsideVisibleFrame.
// It rounds every value to whole points and crops the frame to the visible frame.
func roundedFrameInsideVisibleFrame(frame, visibleFrame Rect) Rect {
	rect := Rect{math.Round(frame.X), math.Round(frame.Y), math.Round(frame.Width), math.Round(frame.Height)}

	if rect.stdMinX() < visibleFrame.stdMinX() {
		delta := visibleFrame.stdMinX() - rect.stdMinX()
		rect.X += delta
		rect.Width = math.Max(0, rect.Width-delta)
	}
	if rect.stdMinY() < visibleFrame.stdMinY() {
		delta := visibleFrame.stdMinY() - rect.stdMinY()
		rect.Y += delta
		rect.Height = math.Max(0, rect.Height-delta)
	}
	if rect.stdMaxX() > visibleFrame.stdMaxX() {
		rect.Width = math.Max(0, visibleFrame.stdMaxX()-rect.stdMinX())
	}
	if rect.stdMaxY() > visibleFrame.stdMaxY() {
		rect.Height = math.Max(0, visibleFrame.stdMaxY()-rect.stdMinY())
	}
	return rect
}

// coopFrameWithMinimumSize ports CooperativeCornerResize.frameWithMinimumSize.
// Along the resize axis it enforces the minimum on the perpendicular dimension,
// as upstream does, growing the frame and keeping it on the visible frame.
func coopFrameWithMinimumSize(frame Rect, minimumSize coopSize, resizeAxis int, visibleFrame Rect) Rect {
	rect := frame
	if resizeAxis == cornerCycleExpansionHorizontal {
		if rect.Height < minimumSize.Height {
			rect.Height = math.Min(minimumSize.Height, visibleFrame.Height)
			if rect.stdMaxY() > visibleFrame.stdMaxY() {
				rect.Y = visibleFrame.stdMaxY() - rect.Height
			}
			if rect.stdMinY() < visibleFrame.stdMinY() {
				rect.Y = visibleFrame.stdMinY()
			}
		}
	} else {
		if rect.Width < minimumSize.Width {
			rect.Width = math.Min(minimumSize.Width, visibleFrame.Width)
			if rect.stdMaxX() > visibleFrame.stdMaxX() {
				rect.X = visibleFrame.stdMaxX() - rect.Width
			}
			if rect.stdMinX() < visibleFrame.stdMinX() {
				rect.X = visibleFrame.stdMinX()
			}
		}
	}
	return rect
}

// coopFrameNeedsCorrection ports CooperativeCornerResize.frameNeedsCorrection.
// A null actual frame never needs correction. An actual frame outside the screen
// (within tolerance) does, as does any edge or size differing from the plan by
// more than the tolerance.
func coopFrameNeedsCorrection(plannedFrame, actualFrame, screenFrame Rect, tolerance float64) bool {
	if actualFrame.isNull() {
		return false
	}
	if !screenFrame.insetBy(-tolerance, -tolerance).contains(actualFrame) {
		return true
	}
	return math.Abs(plannedFrame.stdMinX()-actualFrame.stdMinX()) > tolerance ||
		math.Abs(plannedFrame.stdMinY()-actualFrame.stdMinY()) > tolerance ||
		math.Abs(plannedFrame.Width-actualFrame.Width) > tolerance ||
		math.Abs(plannedFrame.Height-actualFrame.Height) > tolerance
}

// coopFrameNeedsApplication ports CooperativeCornerResize.frameNeedsApplication:
// whether the current frame is off the solved frame or outside the screen.
func coopFrameNeedsApplication(currentFrame, solvedFrame, screenFrame Rect, layoutTolerance float64) bool {
	return coopFrameNeedsCorrection(solvedFrame, currentFrame, screenFrame, layoutTolerance)
}
