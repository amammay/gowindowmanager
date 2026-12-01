package coop

import "math"

// The frames windows take for a position of the shared edge, and whether a window
// is off its frame.

// clampedFrameForAffectedWindow ports CooperativeCornerResize.clampedFrameForAffectedWindow.
func clampedFrameForAffectedWindow(aw affectedWindow, clampedEdge float64, movedEdge MovedEdge,
	axis int, newFocusedFrame, screenFrame Rect, gapSize float64) Rect {
	return roundedFrameInsideVisibleFrame(
		frameForAffectedWindow(aw, clampedEdge, movedEdge, axis, newFocusedFrame, screenFrame, gapSize),
		screenFrame)
}

// frameForAffectedWindow ports CooperativeCornerResize.frameForAffectedWindow:
// the frame an affected window takes when the shared edge is at edge. It is also
// upstream's proposedFrameForAffectedWindow, the unrounded and unclamped frame
// that the plan only logs.
func frameForAffectedWindow(aw affectedWindow, edge float64, movedEdge MovedEdge, axis int,
	newFocusedFrame, screenFrame Rect, gapSize float64) Rect {
	switch aw.role {
	case roleMatchingFocusedFrame:
		return frameWithMinimumSize(
			sameSideFrame(newFocusedFrame, movedEdge, axis, edge, newFocusedFrame, screenFrame),
			aw.minimumSize, axis, screenFrame)
	case roleMatchingMovingSpan:
		return frameWithMinimumSize(
			sameSideFrame(aw.layoutFrame, movedEdge, axis, edge, newFocusedFrame, screenFrame),
			aw.minimumSize, axis, screenFrame)
	default:
		return frameWithMinimumSize(
			adjacentFrame(aw.layoutFrame, movedEdge, axis, edge, screenFrame, gapSize),
			aw.minimumSize, axis, screenFrame)
	}
}

// sameSideFrame ports CooperativeCornerResize.sameSideFrame: the base frame
// extended from the focused window's fixed edge to edge.
func sameSideFrame(baseFrame Rect, movedEdge MovedEdge, axis int, edge float64,
	newFocusedFrame, screenFrame Rect) Rect {
	visibleMin := axisMin(screenFrame, axis)
	visibleMax := axisMax(screenFrame, axis)
	switch movedEdge {
	case edgeRight, edgeTop:
		fixedMin := clamp(axisMin(newFocusedFrame, axis), visibleMin, visibleMax)
		return frame(baseFrame, axis, fixedMin, edge, screenFrame)
	default:
		fixedMax := clamp(axisMax(newFocusedFrame, axis), visibleMin, visibleMax)
		return frame(baseFrame, axis, edge, fixedMax, screenFrame)
	}
}

// adjacentFrame ports CooperativeCornerResize.adjacentFrame: the base frame
// running from the shared edge, past the gap, to the outer edge.
func adjacentFrame(baseFrame Rect, movedEdge MovedEdge, axis int, edge float64, screenFrame Rect,
	gapSize float64) Rect {
	switch movedEdge {
	case edgeRight, edgeTop:
		outerMax := math.Min(axisMax(baseFrame, axis), axisMax(screenFrame, axis))
		return frame(baseFrame, axis, edge+gapSize, outerMax, screenFrame)
	default:
		outerMin := math.Max(axisMin(baseFrame, axis), axisMin(screenFrame, axis))
		return frame(baseFrame, axis, outerMin, edge-gapSize, screenFrame)
	}
}

// frame ports CooperativeCornerResize.frame: sets the span on axis from start
// to end (ordered), keeping the perpendicular span clipped to the visible frame.
func frame(baseFrame Rect, axis int, start, end float64, visibleFrame Rect) Rect {
	rect := baseFrame
	orderedMin := math.Min(start, end)
	orderedMax := math.Max(start, end)
	if axis == ExpansionHorizontal {
		perpMin := math.Max(baseFrame.MinY(), visibleFrame.MinY())
		perpMax := math.Min(baseFrame.MaxY(), visibleFrame.MaxY())
		rect.X = orderedMin
		rect.Width = orderedMax - orderedMin
		rect.Y = perpMin
		rect.Height = math.Max(0, perpMax-perpMin)
	} else {
		perpMin := math.Max(baseFrame.MinX(), visibleFrame.MinX())
		perpMax := math.Min(baseFrame.MaxX(), visibleFrame.MaxX())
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
	rect := Rect{X: math.Round(frame.X), Y: math.Round(frame.Y), Width: math.Round(frame.Width), Height: math.Round(frame.Height)}

	if rect.MinX() < visibleFrame.MinX() {
		delta := visibleFrame.MinX() - rect.MinX()
		rect.X += delta
		rect.Width = math.Max(0, rect.Width-delta)
	}
	if rect.MinY() < visibleFrame.MinY() {
		delta := visibleFrame.MinY() - rect.MinY()
		rect.Y += delta
		rect.Height = math.Max(0, rect.Height-delta)
	}
	if rect.MaxX() > visibleFrame.MaxX() {
		rect.Width = math.Max(0, visibleFrame.MaxX()-rect.MinX())
	}
	if rect.MaxY() > visibleFrame.MaxY() {
		rect.Height = math.Max(0, visibleFrame.MaxY()-rect.MinY())
	}
	return rect
}

// frameWithMinimumSize ports CooperativeCornerResize.frameWithMinimumSize.
// Along the resize axis it enforces the minimum on the perpendicular dimension,
// as upstream does, growing the frame and keeping it on the visible frame.
func frameWithMinimumSize(frame Rect, minimumSize Size, resizeAxis int, visibleFrame Rect) Rect {
	rect := frame
	if resizeAxis == ExpansionHorizontal {
		if rect.Height < minimumSize.Height {
			rect.Height = math.Min(minimumSize.Height, visibleFrame.Height)
			if rect.MaxY() > visibleFrame.MaxY() {
				rect.Y = visibleFrame.MaxY() - rect.Height
			}
			if rect.MinY() < visibleFrame.MinY() {
				rect.Y = visibleFrame.MinY()
			}
		}
	} else {
		if rect.Width < minimumSize.Width {
			rect.Width = math.Min(minimumSize.Width, visibleFrame.Width)
			if rect.MaxX() > visibleFrame.MaxX() {
				rect.X = visibleFrame.MaxX() - rect.Width
			}
			if rect.MinX() < visibleFrame.MinX() {
				rect.X = visibleFrame.MinX()
			}
		}
	}
	return rect
}

// frameNeedsCorrection ports CooperativeCornerResize.frameNeedsCorrection.
// A null actual frame never needs correction. An actual frame outside the screen
// (within tolerance) does, as does any edge or size differing from the plan by
// more than the tolerance.
func frameNeedsCorrection(plannedFrame, actualFrame, screenFrame Rect, tolerance float64) bool {
	if actualFrame.IsNull() {
		return false
	}
	if !screenFrame.InsetBy(-tolerance, -tolerance).Contains(actualFrame) {
		return true
	}
	return framesDiffer(plannedFrame, actualFrame, tolerance)
}

// FrameNeedsApplication ports CooperativeCornerResize.frameNeedsApplication:
// whether the current frame is off the solved frame or outside the screen.
func FrameNeedsApplication(currentFrame, solvedFrame, screenFrame Rect, layoutTolerance float64) bool {
	return frameNeedsCorrection(solvedFrame, currentFrame, screenFrame, layoutTolerance)
}
