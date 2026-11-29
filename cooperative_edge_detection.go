package main

import (
	"math"
)

// The planner's tolerances and the tests that relate two frames: which edge moved,
// and which edges and spans of a candidate meet the focused window's.

// coopDetectionTolerance ports CooperativeCornerResize.detectionTolerance.
// Upstream does not use the configured gap; the parameter is kept for parity.
func coopDetectionTolerance(screen Rect, configuredGap float64) float64 {
	proportional := math.Min(screen.Width, screen.Height) * 0.015
	return math.Min(24, math.Max(8, proportional))
}

// coopCaptureTolerance ports CooperativeCornerResize.captureTolerance. The
// axis is the one whose screen dimension scales the tolerance.
func coopCaptureTolerance(screen Rect, axis int) float64 {
	dimension := screen.Height
	if axis == cornerCycleExpansionHorizontal {
		dimension = screen.Width
	}
	return math.Min(96, math.Max(8, dimension*0.08))
}

// coopFramesDiffer ports CooperativeCornerResize.framesDiffer. Two null rects
// are equal; a null rect differs from a non-null one.
func coopFramesDiffer(lhs, rhs Rect, tolerance float64) bool {
	if lhs.isNull() || rhs.isNull() {
		return lhs.isNull() != rhs.isNull()
	}
	return math.Abs(lhs.stdMinX()-rhs.stdMinX()) > tolerance ||
		math.Abs(lhs.stdMinY()-rhs.stdMinY()) > tolerance ||
		math.Abs(lhs.Width-rhs.Width) > tolerance ||
		math.Abs(lhs.Height-rhs.Height) > tolerance
}

// coopIsSideSwitch ports CooperativeCornerResize.isSideSwitch. Both edges on
// the axis moved, so the window jumped to the other side and no neighbor gives way.
func coopIsSideSwitch(oldFocusedFrame, newFocusedFrame Rect, axis int, tolerance float64) bool {
	minMoved, maxMoved := coopEndsMoved(oldFocusedFrame, newFocusedFrame, axis, tolerance)
	return minMoved && maxMoved
}

// coopEndsMoved reports which of the two edges on axis moved by more than tolerance.
func coopEndsMoved(oldFrame, newFrame Rect, axis int, tolerance float64) (minMoved, maxMoved bool) {
	return math.Abs(coopAxisMin(oldFrame, axis)-coopAxisMin(newFrame, axis)) > tolerance,
		math.Abs(coopAxisMax(oldFrame, axis)-coopAxisMax(newFrame, axis)) > tolerance
}

// coopMovedEdgeFrom ports CooperativeCornerResize.movedEdge(from:to:axis:tolerance:).
// It returns false when neither edge on the axis moved, or when both did.
func coopMovedEdgeFrom(oldFocusedFrame, newFocusedFrame Rect, axis int, tolerance float64) (coopMovedEdge, bool) {
	minMoved, maxMoved := coopEndsMoved(oldFocusedFrame, newFocusedFrame, axis, tolerance)
	if minMoved == maxMoved {
		return 0, false
	}
	minEdge, maxEdge := coopEdgeBottom, coopEdgeTop
	if axis == cornerCycleExpansionHorizontal {
		minEdge, maxEdge = coopEdgeLeft, coopEdgeRight
	}
	if minMoved {
		return minEdge, true
	}
	return maxEdge, true
}

// coopFocusedWindowIsExpanding ports CooperativeCornerResize.focusedWindowIsExpanding.
func coopFocusedWindowIsExpanding(oldFrame, newFrame Rect, axis int) bool {
	if axis == cornerCycleExpansionHorizontal {
		return newFrame.Width > oldFrame.Width
	}
	return newFrame.Height > oldFrame.Height
}

// coopCrossesSharedBoundary ports CooperativeCornerResize.crossesSharedBoundary.
func coopCrossesSharedBoundary(candidate Rect, boundary float64, movedEdge coopMovedEdge, gapSize float64) bool {
	axis := coopAxisForEdge(movedEdge)
	candidateMin := coopAxisMin(candidate, axis)
	candidateMax := coopAxisMax(candidate, axis)
	switch movedEdge {
	case coopEdgeRight, coopEdgeTop:
		return candidateMin < boundary+gapSize && candidateMax > boundary
	default:
		return candidateMin < boundary && candidateMax > boundary-gapSize
	}
}

// coopOverlapsBoundaryBand ports CooperativeCornerResize.overlapsBoundaryBand.
func coopOverlapsBoundaryBand(candidate Rect, boundary float64, axis int, tolerance float64) bool {
	return coopAxisMin(candidate, axis) <= boundary+tolerance &&
		coopAxisMax(candidate, axis) >= boundary-tolerance
}

// coopPerpendicularOverlap ports CooperativeCornerResize.perpendicularOverlap.
func coopPerpendicularOverlap(candidate, focused Rect, movedEdge coopMovedEdge) float64 {
	axis := coopPerpendicularAxis(coopAxisForEdge(movedEdge))
	return coopIntervalOverlap(coopAxisInterval(candidate, axis), coopAxisInterval(focused, axis))
}

// coopMatchesOuterMin ports CooperativeCornerResize.matchesOuterMin.
func coopMatchesOuterMin(value float64, screenFrame Rect, axis int, tolerance, gapSize float64) bool {
	screenMin := coopAxisMin(screenFrame, axis)
	return math.Abs(value-screenMin) <= tolerance || math.Abs(value-(screenMin+gapSize)) <= tolerance
}

// coopMatchesOuterMax ports CooperativeCornerResize.matchesOuterMax.
func coopMatchesOuterMax(value float64, screenFrame Rect, axis int, tolerance, gapSize float64) bool {
	screenMax := coopAxisMax(screenFrame, axis)
	return math.Abs(value-screenMax) <= tolerance || math.Abs(value-(screenMax-gapSize)) <= tolerance
}

// coopTouchesOldMovingEdge ports CooperativeCornerResize.touchesOldMovingEdge:
// the candidate sits across the focused window's moving edge, one gap away.
func coopTouchesOldMovingEdge(candidate, focused Rect, movedEdge coopMovedEdge, tolerance, gapSize float64) bool {
	switch movedEdge {
	case coopEdgeLeft:
		return math.Abs((focused.stdMinX()-candidate.stdMaxX())-gapSize) <= tolerance
	case coopEdgeRight:
		return math.Abs((candidate.stdMinX()-focused.stdMaxX())-gapSize) <= tolerance
	case coopEdgeBottom:
		return math.Abs((focused.stdMinY()-candidate.stdMaxY())-gapSize) <= tolerance
	default:
		return math.Abs((candidate.stdMinY()-focused.stdMaxY())-gapSize) <= tolerance
	}
}

// coopIsSupportedPerpendicularSpan ports CooperativeCornerResize.isSupportedPerpendicularSpan.
func coopIsSupportedPerpendicularSpan(candidate, focused Rect, movedEdge coopMovedEdge, tolerance float64) bool {
	axis := coopPerpendicularAxis(coopAxisForEdge(movedEdge))
	return coopApproximatelyMatchesSpan(coopAxisMin(candidate, axis), coopAxisMax(candidate, axis),
		coopAxisMin(focused, axis), coopAxisMax(focused, axis), tolerance)
}

// coopSpansMatch reports whether both ends of the frames' extents on axis agree
// within tolerance.
func coopSpansMatch(lhs, rhs Rect, axis int, tolerance float64) bool {
	return math.Abs(coopAxisMin(lhs, axis)-coopAxisMin(rhs, axis)) <= tolerance &&
		math.Abs(coopAxisMax(lhs, axis)-coopAxisMax(rhs, axis)) <= tolerance
}

// coopMatchesPerpendicularSpan ports CooperativeCornerResize.matchesPerpendicularSpan:
// the candidate's perpendicular extent equals the focused window's, within tolerance.
func coopMatchesPerpendicularSpan(candidate, focused Rect, movedEdge coopMovedEdge, tolerance float64) bool {
	return coopSpansMatch(candidate, focused, coopPerpendicularAxis(coopAxisForEdge(movedEdge)), tolerance)
}

// coopMatchesMovingSpan ports CooperativeCornerResize.matchesMovingSpan: the
// candidate's extent along the moved axis equals the focused window's.
func coopMatchesMovingSpan(candidate, focused Rect, movedEdge coopMovedEdge, tolerance float64) bool {
	return coopSpansMatch(candidate, focused, coopAxisForEdge(movedEdge), tolerance)
}

// coopApproximatelyMatchesSpan ports CooperativeCornerResize.approximatelyMatchesSpan.
// A span matches when both ends match, or when it lies within the focused span,
// shares one of its ends, and is longer than the tolerance.
func coopApproximatelyMatchesSpan(candidateMin, candidateMax, focusedMin, focusedMax, tolerance float64) bool {
	fullMatch := math.Abs(candidateMin-focusedMin) <= tolerance && math.Abs(candidateMax-focusedMax) <= tolerance
	if fullMatch {
		return true
	}
	candidateIsWithinFocused := candidateMin >= focusedMin-tolerance && candidateMax <= focusedMax+tolerance
	sharesFocusedBoundary := math.Abs(candidateMin-focusedMin) <= tolerance || math.Abs(candidateMax-focusedMax) <= tolerance
	meaningfulSpan := candidateMax-candidateMin > tolerance
	return candidateIsWithinFocused && sharesFocusedBoundary && meaningfulSpan
}

// coopIsContainedInSameSideRegion ports CooperativeCornerResize.isContainedInSameSideRegion.
// Upstream does not call it; it is ported for parity with the Swift file.
func coopIsContainedInSameSideRegion(candidate, focused Rect, movedEdge coopMovedEdge, axis int, tolerance float64) bool {
	candidateMin := coopAxisMin(candidate, axis)
	candidateMax := coopAxisMax(candidate, axis)
	focusedMin := coopAxisMin(focused, axis)
	focusedMax := coopAxisMax(focused, axis)
	candidateIsWithinFocused := candidateMin >= focusedMin-tolerance && candidateMax <= focusedMax+tolerance
	if !candidateIsWithinFocused {
		return false
	}
	switch movedEdge {
	case coopEdgeRight, coopEdgeTop:
		return math.Abs(candidateMin-focusedMin) <= tolerance
	default:
		return math.Abs(candidateMax-focusedMax) <= tolerance
	}
}

// coopApproximatelyMatchesFrame ports CooperativeCornerResize.approximatelyMatchesFrame.
func coopApproximatelyMatchesFrame(candidate, focused Rect, tolerance float64) bool {
	return coopSpansMatch(candidate, focused, cornerCycleExpansionHorizontal, tolerance) &&
		coopSpansMatch(candidate, focused, cornerCycleExpansionVertical, tolerance)
}

// coopSharesSameSideFixedEdge ports CooperativeCornerResize.sharesSameSideFixedEdge.
func coopSharesSameSideFixedEdge(candidate, focused Rect, movedEdge coopMovedEdge, axis int, tolerance float64) bool {
	switch movedEdge {
	case coopEdgeRight, coopEdgeTop:
		return math.Abs(coopAxisMin(candidate, axis)-coopAxisMin(focused, axis)) <= tolerance
	default:
		return math.Abs(coopAxisMax(candidate, axis)-coopAxisMax(focused, axis)) <= tolerance
	}
}
