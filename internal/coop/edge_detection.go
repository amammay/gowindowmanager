package coop

import "math"

// The planner's tolerances and the tests that relate two frames: which edge moved,
// and which edges and spans of a candidate meet the focused window's.

// DetectionTolerance ports CooperativeCornerResize.detectionTolerance.
// Upstream does not use the configured gap; the parameter is kept for parity.
func DetectionTolerance(screen Rect, configuredGap float64) float64 {
	proportional := math.Min(screen.Width, screen.Height) * 0.015
	return math.Min(24, math.Max(8, proportional))
}

// CaptureTolerance ports CooperativeCornerResize.captureTolerance. The
// axis is the one whose screen dimension scales the tolerance.
func CaptureTolerance(screen Rect, axis int) float64 {
	dimension := screen.Height
	if axis == ExpansionHorizontal {
		dimension = screen.Width
	}
	return math.Min(96, math.Max(8, dimension*0.08))
}

// framesDiffer ports CooperativeCornerResize.framesDiffer. Two null rects
// are equal; a null rect differs from a non-null one.
func framesDiffer(lhs, rhs Rect, tolerance float64) bool {
	if lhs.IsNull() || rhs.IsNull() {
		return lhs.IsNull() != rhs.IsNull()
	}
	return math.Abs(lhs.MinX()-rhs.MinX()) > tolerance ||
		math.Abs(lhs.MinY()-rhs.MinY()) > tolerance ||
		math.Abs(lhs.Width-rhs.Width) > tolerance ||
		math.Abs(lhs.Height-rhs.Height) > tolerance
}

// IsSideSwitch ports CooperativeCornerResize.isSideSwitch. Both edges on
// the axis moved, so the window jumped to the other side and no neighbor gives way.
func IsSideSwitch(oldFocusedFrame, newFocusedFrame Rect, axis int, tolerance float64) bool {
	minMoved, maxMoved := endsMoved(oldFocusedFrame, newFocusedFrame, axis, tolerance)
	return minMoved && maxMoved
}

// endsMoved reports which of the two edges on axis moved by more than tolerance.
func endsMoved(oldFrame, newFrame Rect, axis int, tolerance float64) (minMoved, maxMoved bool) {
	return math.Abs(axisMin(oldFrame, axis)-axisMin(newFrame, axis)) > tolerance,
		math.Abs(axisMax(oldFrame, axis)-axisMax(newFrame, axis)) > tolerance
}

// movedEdgeFrom ports CooperativeCornerResize.movedEdge(from:to:axis:tolerance:).
// It returns false when neither edge on the axis moved, or when both did.
func movedEdgeFrom(oldFocusedFrame, newFocusedFrame Rect, axis int, tolerance float64) (MovedEdge, bool) {
	minMoved, maxMoved := endsMoved(oldFocusedFrame, newFocusedFrame, axis, tolerance)
	if minMoved == maxMoved {
		return 0, false
	}
	minEdge, maxEdge := edgeBottom, edgeTop
	if axis == ExpansionHorizontal {
		minEdge, maxEdge = edgeLeft, edgeRight
	}
	if minMoved {
		return minEdge, true
	}
	return maxEdge, true
}

// FocusedWindowIsExpanding ports CooperativeCornerResize.focusedWindowIsExpanding.
func FocusedWindowIsExpanding(oldFrame, newFrame Rect, axis int) bool {
	if axis == ExpansionHorizontal {
		return newFrame.Width > oldFrame.Width
	}
	return newFrame.Height > oldFrame.Height
}

// crossesSharedBoundary ports CooperativeCornerResize.crossesSharedBoundary.
func crossesSharedBoundary(candidate Rect, boundary float64, movedEdge MovedEdge, gapSize float64) bool {
	axis := axisForEdge(movedEdge)
	candidateMin := axisMin(candidate, axis)
	candidateMax := axisMax(candidate, axis)
	switch movedEdge {
	case edgeRight, edgeTop:
		return candidateMin < boundary+gapSize && candidateMax > boundary
	default:
		return candidateMin < boundary && candidateMax > boundary-gapSize
	}
}

// overlapsBoundaryBand ports CooperativeCornerResize.overlapsBoundaryBand.
func overlapsBoundaryBand(candidate Rect, boundary float64, axis int, tolerance float64) bool {
	return axisMin(candidate, axis) <= boundary+tolerance &&
		axisMax(candidate, axis) >= boundary-tolerance
}

// perpendicularOverlap ports CooperativeCornerResize.perpendicularOverlap.
func perpendicularOverlap(candidate, focused Rect, movedEdge MovedEdge) float64 {
	axis := perpendicularAxis(axisForEdge(movedEdge))
	return intervalOverlap(axisInterval(candidate, axis), axisInterval(focused, axis))
}

// matchesOuterMin ports CooperativeCornerResize.matchesOuterMin.
func matchesOuterMin(value float64, screenFrame Rect, axis int, tolerance, gapSize float64) bool {
	screenMin := axisMin(screenFrame, axis)
	return math.Abs(value-screenMin) <= tolerance || math.Abs(value-(screenMin+gapSize)) <= tolerance
}

// matchesOuterMax ports CooperativeCornerResize.matchesOuterMax.
func matchesOuterMax(value float64, screenFrame Rect, axis int, tolerance, gapSize float64) bool {
	screenMax := axisMax(screenFrame, axis)
	return math.Abs(value-screenMax) <= tolerance || math.Abs(value-(screenMax-gapSize)) <= tolerance
}

// touchesOldMovingEdge ports CooperativeCornerResize.touchesOldMovingEdge:
// the candidate sits across the focused window's moving edge, one gap away.
func touchesOldMovingEdge(candidate, focused Rect, movedEdge MovedEdge, tolerance, gapSize float64) bool {
	switch movedEdge {
	case edgeLeft:
		return math.Abs((focused.MinX()-candidate.MaxX())-gapSize) <= tolerance
	case edgeRight:
		return math.Abs((candidate.MinX()-focused.MaxX())-gapSize) <= tolerance
	case edgeBottom:
		return math.Abs((focused.MinY()-candidate.MaxY())-gapSize) <= tolerance
	default:
		return math.Abs((candidate.MinY()-focused.MaxY())-gapSize) <= tolerance
	}
}

// isSupportedPerpendicularSpan ports CooperativeCornerResize.isSupportedPerpendicularSpan.
func isSupportedPerpendicularSpan(candidate, focused Rect, movedEdge MovedEdge, tolerance float64) bool {
	axis := perpendicularAxis(axisForEdge(movedEdge))
	return approximatelyMatchesSpan(axisMin(candidate, axis), axisMax(candidate, axis),
		axisMin(focused, axis), axisMax(focused, axis), tolerance)
}

// spansMatch reports whether both ends of the frames' extents on axis agree
// within tolerance.
func spansMatch(lhs, rhs Rect, axis int, tolerance float64) bool {
	return math.Abs(axisMin(lhs, axis)-axisMin(rhs, axis)) <= tolerance &&
		math.Abs(axisMax(lhs, axis)-axisMax(rhs, axis)) <= tolerance
}

// matchesPerpendicularSpan ports CooperativeCornerResize.matchesPerpendicularSpan:
// the candidate's perpendicular extent equals the focused window's, within tolerance.
func matchesPerpendicularSpan(candidate, focused Rect, movedEdge MovedEdge, tolerance float64) bool {
	return spansMatch(candidate, focused, perpendicularAxis(axisForEdge(movedEdge)), tolerance)
}

// matchesMovingSpan ports CooperativeCornerResize.matchesMovingSpan: the
// candidate's extent along the moved axis equals the focused window's.
func matchesMovingSpan(candidate, focused Rect, movedEdge MovedEdge, tolerance float64) bool {
	return spansMatch(candidate, focused, axisForEdge(movedEdge), tolerance)
}

// approximatelyMatchesSpan ports CooperativeCornerResize.approximatelyMatchesSpan.
// A span matches when both ends match, or when it lies within the focused span,
// shares one of its ends, and is longer than the tolerance.
func approximatelyMatchesSpan(candidateMin, candidateMax, focusedMin, focusedMax, tolerance float64) bool {
	fullMatch := math.Abs(candidateMin-focusedMin) <= tolerance && math.Abs(candidateMax-focusedMax) <= tolerance
	if fullMatch {
		return true
	}
	candidateIsWithinFocused := candidateMin >= focusedMin-tolerance && candidateMax <= focusedMax+tolerance
	sharesFocusedBoundary := math.Abs(candidateMin-focusedMin) <= tolerance || math.Abs(candidateMax-focusedMax) <= tolerance
	meaningfulSpan := candidateMax-candidateMin > tolerance
	return candidateIsWithinFocused && sharesFocusedBoundary && meaningfulSpan
}

// approximatelyMatchesFrame ports CooperativeCornerResize.approximatelyMatchesFrame.
func approximatelyMatchesFrame(candidate, focused Rect, tolerance float64) bool {
	return spansMatch(candidate, focused, ExpansionHorizontal, tolerance) &&
		spansMatch(candidate, focused, ExpansionVertical, tolerance)
}

// sharesSameSideFixedEdge ports CooperativeCornerResize.sharesSameSideFixedEdge.
func sharesSameSideFixedEdge(candidate, focused Rect, movedEdge MovedEdge, axis int, tolerance float64) bool {
	switch movedEdge {
	case edgeRight, edgeTop:
		return math.Abs(axisMin(candidate, axis)-axisMin(focused, axis)) <= tolerance
	default:
		return math.Abs(axisMax(candidate, axis)-axisMax(focused, axis)) <= tolerance
	}
}
