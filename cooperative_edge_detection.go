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
	if axis == cornerCycleExpansionHorizontal {
		return math.Abs(oldFocusedFrame.stdMinX()-newFocusedFrame.stdMinX()) > tolerance &&
			math.Abs(oldFocusedFrame.stdMaxX()-newFocusedFrame.stdMaxX()) > tolerance
	}
	return math.Abs(oldFocusedFrame.stdMinY()-newFocusedFrame.stdMinY()) > tolerance &&
		math.Abs(oldFocusedFrame.stdMaxY()-newFocusedFrame.stdMaxY()) > tolerance
}

// coopMovedEdgeFrom ports CooperativeCornerResize.movedEdge(from:to:axis:tolerance:).
// It returns false when neither edge on the axis moved, or when both did.
func coopMovedEdgeFrom(oldFocusedFrame, newFocusedFrame Rect, axis int, tolerance float64) (coopMovedEdge, bool) {
	if axis == cornerCycleExpansionHorizontal {
		leftMoved := math.Abs(oldFocusedFrame.stdMinX()-newFocusedFrame.stdMinX()) > tolerance
		rightMoved := math.Abs(oldFocusedFrame.stdMaxX()-newFocusedFrame.stdMaxX()) > tolerance
		if leftMoved == rightMoved {
			return 0, false
		}
		if leftMoved {
			return coopEdgeLeft, true
		}
		return coopEdgeRight, true
	}
	bottomMoved := math.Abs(oldFocusedFrame.stdMinY()-newFocusedFrame.stdMinY()) > tolerance
	topMoved := math.Abs(oldFocusedFrame.stdMaxY()-newFocusedFrame.stdMaxY()) > tolerance
	if bottomMoved == topMoved {
		return 0, false
	}
	if bottomMoved {
		return coopEdgeBottom, true
	}
	return coopEdgeTop, true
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
	switch movedEdge {
	case coopEdgeLeft, coopEdgeRight:
		return coopIntervalOverlap(coopInterval{candidate.stdMinY(), candidate.stdMaxY()},
			coopInterval{focused.stdMinY(), focused.stdMaxY()})
	default:
		return coopIntervalOverlap(coopInterval{candidate.stdMinX(), candidate.stdMaxX()},
			coopInterval{focused.stdMinX(), focused.stdMaxX()})
	}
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
	switch movedEdge {
	case coopEdgeLeft, coopEdgeRight:
		return coopApproximatelyMatchesSpan(candidate.stdMinY(), candidate.stdMaxY(),
			focused.stdMinY(), focused.stdMaxY(), tolerance)
	default:
		return coopApproximatelyMatchesSpan(candidate.stdMinX(), candidate.stdMaxX(),
			focused.stdMinX(), focused.stdMaxX(), tolerance)
	}
}

// coopMatchesPerpendicularSpan ports CooperativeCornerResize.matchesPerpendicularSpan:
// the candidate's perpendicular extent equals the focused window's, within tolerance.
func coopMatchesPerpendicularSpan(candidate, focused Rect, movedEdge coopMovedEdge, tolerance float64) bool {
	switch movedEdge {
	case coopEdgeLeft, coopEdgeRight:
		return math.Abs(candidate.stdMinY()-focused.stdMinY()) <= tolerance &&
			math.Abs(candidate.stdMaxY()-focused.stdMaxY()) <= tolerance
	default:
		return math.Abs(candidate.stdMinX()-focused.stdMinX()) <= tolerance &&
			math.Abs(candidate.stdMaxX()-focused.stdMaxX()) <= tolerance
	}
}

// coopMatchesMovingSpan ports CooperativeCornerResize.matchesMovingSpan: the
// candidate's extent along the moved axis equals the focused window's.
func coopMatchesMovingSpan(candidate, focused Rect, movedEdge coopMovedEdge, tolerance float64) bool {
	switch movedEdge {
	case coopEdgeLeft, coopEdgeRight:
		return math.Abs(candidate.stdMinX()-focused.stdMinX()) <= tolerance &&
			math.Abs(candidate.stdMaxX()-focused.stdMaxX()) <= tolerance
	default:
		return math.Abs(candidate.stdMinY()-focused.stdMinY()) <= tolerance &&
			math.Abs(candidate.stdMaxY()-focused.stdMaxY()) <= tolerance
	}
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
	return math.Abs(candidate.stdMinX()-focused.stdMinX()) <= tolerance &&
		math.Abs(candidate.stdMaxX()-focused.stdMaxX()) <= tolerance &&
		math.Abs(candidate.stdMinY()-focused.stdMinY()) <= tolerance &&
		math.Abs(candidate.stdMaxY()-focused.stdMaxY()) <= tolerance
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
