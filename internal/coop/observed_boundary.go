package coop

import "math"

// The boundary that windows already on screen imply for a requested focused frame.

// observedBoundary is CooperativeCornerResize.ObservedCornerBoundary.
type observedBoundary struct {
	edge                      float64
	priority                  int
	distanceFromRequestedEdge float64
	id                        uint32
}

// FocusedFrameResolvingRealizedCornerBoundary ports
// CooperativeCornerResize.focusedFrameResolvingRealizedCornerBoundary. When a
// neighbor already occupies the requested edge, the focused frame is pulled
// back to the observed boundary. Otherwise the requested frame is returned.
func FocusedFrameResolvingRealizedCornerBoundary(requestedFocusedFrame, screenFrame Rect,
	candidates []Candidate, axis int, movedEdge MovedEdge, tolerance float64, gapSize float64) Rect {
	if requestedFocusedFrame.IsNull() || screenFrame.IsNull() {
		return requestedFocusedFrame
	}

	desiredEdge := edgeCoordinate(requestedFocusedFrame, movedEdge)
	observed, ok := observedCornerBoundary(requestedFocusedFrame, screenFrame, candidates, axis,
		movedEdge, desiredEdge, tolerance, gapSize)
	if !ok || !(math.Abs(observed.edge-desiredEdge) > tolerance) {
		return requestedFocusedFrame
	}

	return roundedFrameInsideVisibleFrame(
		sameSideFrame(requestedFocusedFrame, movedEdge, axis, observed.edge, requestedFocusedFrame, screenFrame),
		screenFrame)
}

// observedBoundaryFromAdjacentFrame ports CooperativeCornerResize.observedBoundaryFromAdjacentFrame:
// the shared edge a neighbor on the far side implies, if it reaches the outer edge.
func observedBoundaryFromAdjacentFrame(candidate, screenFrame Rect, movedEdge MovedEdge, axis int,
	tolerance, gapSize float64) (float64, bool) {
	switch movedEdge {
	case edgeRight, edgeTop:
		if !matchesOuterMax(axisMax(candidate, axis), screenFrame, axis, tolerance, gapSize) {
			return 0, false
		}
		return axisMin(candidate, axis) - gapSize, true
	default:
		if !matchesOuterMin(axisMin(candidate, axis), screenFrame, axis, tolerance, gapSize) {
			return 0, false
		}
		return axisMax(candidate, axis) + gapSize, true
	}
}

// isValidObservedBoundary ports CooperativeCornerResize.isValidObservedBoundary:
// the edge must lie inside the visible frame and on the moving side of the requested frame.
func isValidObservedBoundary(edge float64, requestedFocusedFrame, screenFrame Rect, movedEdge MovedEdge,
	axis int, tolerance float64) bool {
	visibleMin := axisMin(screenFrame, axis)
	visibleMax := axisMax(screenFrame, axis)
	if !(edge > visibleMin+tolerance && edge < visibleMax-tolerance) {
		return false
	}
	switch movedEdge {
	case edgeRight, edgeTop:
		return edge > axisMin(requestedFocusedFrame, axis)+tolerance
	default:
		return edge < axisMax(requestedFocusedFrame, axis)-tolerance
	}
}

// observedCornerBoundary ports CooperativeCornerResize.observedCornerBoundary.
// Among the observed boundaries, a same-side window (priority 0) outranks an
// adjacent one (priority 1). Within a priority, upstream's comparator selects the
// boundary farthest from the requested edge, which is the most restrictive, and
// breaks a remaining tie by the smallest window ID. The comparator is applied
// in Swift's max(by:) order.
func observedCornerBoundary(requestedFocusedFrame, screenFrame Rect, candidates []Candidate,
	axis int, movedEdge MovedEdge, desiredEdge, tolerance, gapSize float64) (observedBoundary, bool) {
	var observed []observedBoundary
	for _, candidate := range candidates {
		frame := candidate.Frame
		if frame.IsNull() || !screenFrame.Intersects(frame) ||
			!matchesPerpendicularSpan(frame, requestedFocusedFrame, movedEdge, tolerance) {
			continue
		}

		var edge float64
		var priority int
		if sharesSameSideFixedEdge(frame, requestedFocusedFrame, movedEdge, axis, tolerance) {
			edge, priority = edgeCoordinate(frame, movedEdge), 0
		} else {
			adjacentEdge, ok := observedBoundaryFromAdjacentFrame(frame, screenFrame, movedEdge, axis, tolerance, gapSize)
			if !ok {
				continue
			}
			edge, priority = adjacentEdge, 1
		}
		if !isValidObservedBoundary(edge, requestedFocusedFrame, screenFrame, movedEdge, axis, tolerance) {
			continue
		}
		observed = append(observed, observedBoundary{
			edge:                      edge,
			priority:                  priority,
			distanceFromRequestedEdge: math.Abs(edge - desiredEdge),
			id:                        candidate.ID,
		})
	}

	if len(observed) == 0 {
		return observedBoundary{}, false
	}
	// Swift's max(by:) keeps the first element and replaces it only when the
	// current result orders before the next element.
	result := observed[0]
	for _, next := range observed[1:] {
		if observedBoundaryLess(result, next) {
			result = next
		}
	}
	return result, true
}

// observedBoundaryLess is the areInIncreasingOrder closure of
// CooperativeCornerResize.observedCornerBoundary.
func observedBoundaryLess(lhs, rhs observedBoundary) bool {
	if lhs.priority != rhs.priority {
		return lhs.priority > rhs.priority
	}
	if math.Abs(lhs.distanceFromRequestedEdge-rhs.distanceFromRequestedEdge) > 0.001 {
		return lhs.distanceFromRequestedEdge < rhs.distanceFromRequestedEdge
	}
	return lhs.id > rhs.id
}
