package main

import (
	"math"
)

// The boundary that windows already on screen imply for a requested focused frame.

// coopObservedBoundary is CooperativeCornerResize.ObservedCornerBoundary.
type coopObservedBoundary struct {
	edge                      float64
	priority                  int
	distanceFromRequestedEdge float64
	id                        uint32
}

// coopFocusedFramePreservingOccupiedCell ports
// CooperativeCornerResize.focusedFramePreservingOccupiedCell. It forwards to
// the realized-boundary resolver with no gap.
func coopFocusedFramePreservingOccupiedCell(requestedFocusedFrame, screenFrame Rect,
	candidates []coopCandidate, axis int, movedEdge coopMovedEdge, tolerance float64) Rect {
	return coopFocusedFrameResolvingRealizedCornerBoundary(requestedFocusedFrame, screenFrame,
		candidates, axis, movedEdge, tolerance, 0)
}

// coopFocusedFrameResolvingRealizedCornerBoundary ports
// CooperativeCornerResize.focusedFrameResolvingRealizedCornerBoundary. When a
// neighbor already occupies the requested edge, the focused frame is pulled
// back to the observed boundary. Otherwise the requested frame is returned.
func coopFocusedFrameResolvingRealizedCornerBoundary(requestedFocusedFrame, screenFrame Rect,
	candidates []coopCandidate, axis int, movedEdge coopMovedEdge, tolerance float64, gapSize float64) Rect {
	if requestedFocusedFrame.isNull() || screenFrame.isNull() {
		return requestedFocusedFrame
	}

	desiredEdge := coopEdgeCoordinate(requestedFocusedFrame, movedEdge)
	observed, ok := coopObservedCornerBoundary(requestedFocusedFrame, screenFrame, candidates, axis,
		movedEdge, desiredEdge, tolerance, gapSize)
	if !ok || !(math.Abs(observed.edge-desiredEdge) > tolerance) {
		return requestedFocusedFrame
	}

	return roundedFrameInsideVisibleFrame(
		coopSameSideFrame(requestedFocusedFrame, movedEdge, axis, observed.edge, requestedFocusedFrame, screenFrame),
		screenFrame)
}

// coopObservedBoundaryFromAdjacentFrame ports CooperativeCornerResize.observedBoundaryFromAdjacentFrame:
// the shared edge a neighbor on the far side implies, if it reaches the outer edge.
func coopObservedBoundaryFromAdjacentFrame(candidate, screenFrame Rect, movedEdge coopMovedEdge, axis int,
	tolerance, gapSize float64) (float64, bool) {
	switch movedEdge {
	case coopEdgeRight:
		if !coopMatchesOuterMax(coopAxisMax(candidate, axis), screenFrame, axis, tolerance, gapSize) {
			return 0, false
		}
		return coopAxisMin(candidate, axis) - gapSize, true
	case coopEdgeLeft:
		if !coopMatchesOuterMin(coopAxisMin(candidate, axis), screenFrame, axis, tolerance, gapSize) {
			return 0, false
		}
		return coopAxisMax(candidate, axis) + gapSize, true
	case coopEdgeTop:
		if !coopMatchesOuterMax(coopAxisMax(candidate, axis), screenFrame, axis, tolerance, gapSize) {
			return 0, false
		}
		return coopAxisMin(candidate, axis) - gapSize, true
	default:
		if !coopMatchesOuterMin(coopAxisMin(candidate, axis), screenFrame, axis, tolerance, gapSize) {
			return 0, false
		}
		return coopAxisMax(candidate, axis) + gapSize, true
	}
}

// coopIsValidObservedBoundary ports CooperativeCornerResize.isValidObservedBoundary:
// the edge must lie inside the visible frame and on the moving side of the requested frame.
func coopIsValidObservedBoundary(edge float64, requestedFocusedFrame, screenFrame Rect, movedEdge coopMovedEdge,
	axis int, tolerance float64) bool {
	visibleMin := coopAxisMin(screenFrame, axis)
	visibleMax := coopAxisMax(screenFrame, axis)
	if !(edge > visibleMin+tolerance && edge < visibleMax-tolerance) {
		return false
	}
	switch movedEdge {
	case coopEdgeRight, coopEdgeTop:
		return edge > coopAxisMin(requestedFocusedFrame, axis)+tolerance
	default:
		return edge < coopAxisMax(requestedFocusedFrame, axis)-tolerance
	}
}

// coopObservedCornerBoundary ports CooperativeCornerResize.observedCornerBoundary.
// Among the observed boundaries, a same-side window (priority 0) outranks an
// adjacent one (priority 1). Within a priority, upstream's comparator selects the
// boundary farthest from the requested edge, which is the most restrictive, and
// breaks a remaining tie by the smallest window ID. The comparator is applied
// in Swift's max(by:) order.
func coopObservedCornerBoundary(requestedFocusedFrame, screenFrame Rect, candidates []coopCandidate,
	axis int, movedEdge coopMovedEdge, desiredEdge, tolerance, gapSize float64) (coopObservedBoundary, bool) {
	var observed []coopObservedBoundary
	for _, candidate := range candidates {
		frame := candidate.Frame
		if frame.isNull() || !screenFrame.intersects(frame) ||
			!coopMatchesPerpendicularSpan(frame, requestedFocusedFrame, movedEdge, tolerance) {
			continue
		}

		if coopSharesSameSideFixedEdge(frame, requestedFocusedFrame, movedEdge, axis, tolerance) {
			edge := coopEdgeCoordinate(frame, movedEdge)
			if !coopIsValidObservedBoundary(edge, requestedFocusedFrame, screenFrame, movedEdge, axis, tolerance) {
				continue
			}
			observed = append(observed, coopObservedBoundary{
				edge:                      edge,
				priority:                  0,
				distanceFromRequestedEdge: math.Abs(edge - desiredEdge),
				id:                        candidate.ID,
			})
			continue
		}

		adjacentEdge, ok := coopObservedBoundaryFromAdjacentFrame(frame, screenFrame, movedEdge, axis, tolerance, gapSize)
		if !ok || !coopIsValidObservedBoundary(adjacentEdge, requestedFocusedFrame, screenFrame, movedEdge, axis, tolerance) {
			continue
		}
		observed = append(observed, coopObservedBoundary{
			edge:                      adjacentEdge,
			priority:                  1,
			distanceFromRequestedEdge: math.Abs(adjacentEdge - desiredEdge),
			id:                        candidate.ID,
		})
	}

	if len(observed) == 0 {
		return coopObservedBoundary{}, false
	}
	// Swift's max(by:) keeps the first element and replaces it only when the
	// current result orders before the next element.
	result := observed[0]
	for _, next := range observed[1:] {
		if coopObservedBoundaryLess(result, next) {
			result = next
		}
	}
	return result, true
}

// coopObservedBoundaryLess is the areInIncreasingOrder closure of
// CooperativeCornerResize.observedCornerBoundary.
func coopObservedBoundaryLess(lhs, rhs coopObservedBoundary) bool {
	if lhs.priority != rhs.priority {
		return lhs.priority > rhs.priority
	}
	if math.Abs(lhs.distanceFromRequestedEdge-rhs.distanceFromRequestedEdge) > 0.001 {
		return lhs.distanceFromRequestedEdge < rhs.distanceFromRequestedEdge
	}
	return lhs.id > rhs.id
}
