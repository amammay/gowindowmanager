package main

import (
	"fmt"
	"math"
	"strings"
)

// Neighbor planning: which candidates a resize affects, and in what role.

// coopRole is CooperativeCornerResize.AffectedRole.
type coopRole int

const (
	coopRoleMatchingFocusedFrame coopRole = iota
	coopRoleMatchingMovingSpan
	coopRoleAdjacent
)

func (r coopRole) String() string {
	switch r {
	case coopRoleMatchingFocusedFrame:
		return "matchingFocusedFrame"
	case coopRoleMatchingMovingSpan:
		return "matchingMovingSpan"
	case coopRoleAdjacent:
		return "adjacent"
	}
	return "unknown"
}

// coopAffectedWindow is CooperativeCornerResize.AffectedWindow.
type coopAffectedWindow struct {
	candidate       coopCandidate
	layoutFrame     Rect
	role            coopRole
	kind            coopAdjustmentKind
	minimumSize     coopSize
	inclusionReason string
}

// coopAffectedWindows ports CooperativeCornerResize.affectedWindows. Matching
// windows come first (matching the focused frame, then the moving span), then
// adjacent ones, each in candidate order.
func coopAffectedWindows(discoveryFocusedFrame, newFocusedFrame, screenFrame Rect, candidates []coopCandidate,
	movedEdge coopMovedEdge, tolerance, captureTolerance, perpendicularCaptureTolerance float64,
	fallbackMinimumSize coopSize, gapSize float64) ([]coopAffectedWindow, []string) {
	var matchingFocusedFrame, matchingMovingSpan, adjacent []coopAffectedWindow
	var debugLog []string

	for _, candidate := range candidates {
		if candidate.Frame.isNull() {
			debugLog = append(debugLog, fmt.Sprintf("Cooperative resize candidate %d excluded: null frame", candidate.ID))
			continue
		}
		if !screenFrame.intersects(candidate.Frame) {
			debugLog = append(debugLog, fmt.Sprintf("Cooperative resize candidate %d excluded: outside visible frame", candidate.ID))
			continue
		}

		minimumSize := fallbackMinimumSize
		if candidate.MinimumSize != nil {
			minimumSize = coopNormalizedMinimumSize(*candidate.MinimumSize)
		}
		strictLayoutFrame := coopNormalizedFullSpanFrame(candidate.Frame, discoveryFocusedFrame, movedEdge, tolerance)

		if coopApproximatelyMatchesFrame(candidate.Frame, discoveryFocusedFrame, tolerance) {
			matchingFocusedFrame = append(matchingFocusedFrame, coopAffectedWindow{
				candidate:       candidate,
				layoutFrame:     strictLayoutFrame,
				role:            coopRoleMatchingFocusedFrame,
				kind:            coopKindMatchingFocusedFrame,
				minimumSize:     minimumSize,
				inclusionReason: "matches focused frame",
			})
			debugLog = append(debugLog, fmt.Sprintf("Cooperative resize candidate %d included: matches focused frame", candidate.ID))
			continue
		}

		if coopMatchesMovingSpan(candidate.Frame, discoveryFocusedFrame, movedEdge, tolerance) &&
			coopIsSupportedPerpendicularSpan(candidate.Frame, discoveryFocusedFrame, movedEdge, tolerance) {
			matchingMovingSpan = append(matchingMovingSpan, coopAffectedWindow{
				candidate:       candidate,
				layoutFrame:     strictLayoutFrame,
				role:            coopRoleMatchingMovingSpan,
				kind:            coopKindMatchingFocusedFrame,
				minimumSize:     minimumSize,
				inclusionReason: "matches moving span",
			})
			debugLog = append(debugLog, fmt.Sprintf("Cooperative resize candidate %d included: matches moving span", candidate.ID))
			continue
		}

		if coopIsSupportedPerpendicularSpan(candidate.Frame, discoveryFocusedFrame, movedEdge, tolerance) &&
			coopTouchesOldMovingEdge(candidate.Frame, discoveryFocusedFrame, movedEdge, tolerance, gapSize) {
			adjacent = append(adjacent, coopAffectedWindow{
				candidate:       candidate,
				layoutFrame:     strictLayoutFrame,
				role:            coopRoleAdjacent,
				kind:            coopKindAdjacent,
				minimumSize:     minimumSize,
				inclusionReason: "touches shared edge",
			})
			debugLog = append(debugLog, fmt.Sprintf("Cooperative resize candidate %d included: touches shared edge", candidate.ID))
			continue
		}

		captured, ok := coopCapturedWindow(candidate, discoveryFocusedFrame, newFocusedFrame, screenFrame,
			movedEdge, captureTolerance, perpendicularCaptureTolerance, gapSize, minimumSize)
		if !ok {
			debugLog = append(debugLog, fmt.Sprintf("Cooperative resize candidate %d excluded: no shared edge, boundary crossing, or capture-tolerance match", candidate.ID))
			continue
		}

		switch captured.role {
		case coopRoleMatchingFocusedFrame:
			matchingFocusedFrame = append(matchingFocusedFrame, captured)
		case coopRoleMatchingMovingSpan:
			matchingMovingSpan = append(matchingMovingSpan, captured)
		case coopRoleAdjacent:
			adjacent = append(adjacent, captured)
		}
		debugLog = append(debugLog, fmt.Sprintf("Cooperative resize candidate %d included: %s", candidate.ID, captured.inclusionReason))
	}

	windows := make([]coopAffectedWindow, 0, len(matchingFocusedFrame)+len(matchingMovingSpan)+len(adjacent))
	windows = append(windows, matchingFocusedFrame...)
	windows = append(windows, matchingMovingSpan...)
	windows = append(windows, adjacent...)
	return windows, debugLog
}

// coopCapturedWindow ports CooperativeCornerResize.capturedWindow: a candidate
// that is not an exact or touching match is still captured when it is within
// capture tolerance of the moving edge, or when it crosses the boundary.
func coopCapturedWindow(candidate coopCandidate, discoveryFocusedFrame, newFocusedFrame, screenFrame Rect,
	movedEdge coopMovedEdge, captureTolerance, perpendicularCaptureTolerance, gapSize float64,
	minimumSize coopSize) (coopAffectedWindow, bool) {
	perpendicularSupported := coopIsSupportedPerpendicularSpan(candidate.Frame, discoveryFocusedFrame,
		movedEdge, perpendicularCaptureTolerance)
	perpendicularOverlaps := coopPerpendicularOverlap(candidate.Frame, discoveryFocusedFrame, movedEdge) > 0

	touchesDiscoveryEdge := coopTouchesOldMovingEdge(candidate.Frame, discoveryFocusedFrame, movedEdge,
		captureTolerance, gapSize)
	touchesTargetEdge := coopTouchesOldMovingEdge(candidate.Frame, newFocusedFrame, movedEdge,
		captureTolerance, gapSize)
	crossesDiscoveryBoundary := coopCrossesSharedBoundary(candidate.Frame,
		coopEdgeCoordinate(discoveryFocusedFrame, movedEdge), movedEdge, gapSize)
	crossesTargetBoundary := coopCrossesSharedBoundary(candidate.Frame,
		coopEdgeCoordinate(newFocusedFrame, movedEdge), movedEdge, gapSize)
	overlapsTargetBoundary := coopOverlapsBoundaryBand(candidate.Frame,
		coopEdgeCoordinate(newFocusedFrame, movedEdge), coopAxisForEdge(movedEdge), captureTolerance)

	edgeCapture := perpendicularSupported &&
		(touchesDiscoveryEdge || touchesTargetEdge ||
			(newFocusedFrame.intersects(candidate.Frame) && overlapsTargetBoundary))
	boundaryCapture := perpendicularOverlaps && (crossesDiscoveryBoundary || crossesTargetBoundary)
	if !(edgeCapture || boundaryCapture) {
		return coopAffectedWindow{}, false
	}

	assignment := coopNearestRole(candidate.Frame, newFocusedFrame, screenFrame, movedEdge, gapSize)
	layoutFrame := coopNormalizedCapturedFrame(candidate.Frame, discoveryFocusedFrame, screenFrame, movedEdge,
		assignment, perpendicularCaptureTolerance, gapSize)

	var reasonParts []string
	if touchesDiscoveryEdge {
		reasonParts = append(reasonParts, "capture-tolerance shared edge")
	}
	if touchesTargetEdge {
		reasonParts = append(reasonParts, "capture-tolerance target edge")
	}
	if crossesDiscoveryBoundary || crossesTargetBoundary {
		reasonParts = append(reasonParts, "boundary crossing")
	}
	if overlapsTargetBoundary {
		reasonParts = append(reasonParts, "target-boundary overlap")
	}
	reasonParts = append(reasonParts, fmt.Sprintf("nearest-region %s", assignment))

	kind := coopKindMatchingFocusedFrame
	if assignment == coopRoleAdjacent {
		kind = coopKindAdjacent
	}
	return coopAffectedWindow{
		candidate:       candidate,
		layoutFrame:     layoutFrame,
		role:            assignment,
		kind:            kind,
		minimumSize:     minimumSize,
		inclusionReason: strings.Join(reasonParts, ", "),
	}, true
}

// coopNearestRole ports CooperativeCornerResize.nearestRole: whether a
// captured candidate sits mainly on the focused window's side (matching the
// moving span) or on the far side of the shared edge (adjacent).
func coopNearestRole(candidate, focusedFrame, screenFrame Rect, movedEdge coopMovedEdge, gapSize float64) coopRole {
	axis := coopAxisForEdge(movedEdge)
	boundary := coopEdgeCoordinate(focusedFrame, movedEdge)
	var sameInterval, adjacentInterval coopInterval
	switch movedEdge {
	case coopEdgeRight, coopEdgeTop:
		sameInterval = coopInterval{coopAxisMin(focusedFrame, axis), boundary}
		adjacentInterval = coopInterval{boundary + gapSize, coopAxisMax(screenFrame, axis)}
	case coopEdgeLeft, coopEdgeBottom:
		sameInterval = coopInterval{boundary, coopAxisMax(focusedFrame, axis)}
		adjacentInterval = coopInterval{coopAxisMin(screenFrame, axis), boundary - gapSize}
	}

	candidateInterval := coopInterval{coopAxisMin(candidate, axis), coopAxisMax(candidate, axis)}
	sameOverlap := coopIntervalOverlap(candidateInterval, sameInterval)
	adjacentOverlap := coopIntervalOverlap(candidateInterval, adjacentInterval)

	if math.Abs(adjacentOverlap-sameOverlap) > 0.001 {
		if adjacentOverlap > sameOverlap {
			return coopRoleAdjacent
		}
		return coopRoleMatchingMovingSpan
	}

	center := (candidateInterval.lo + candidateInterval.hi) / 2.0
	switch movedEdge {
	case coopEdgeRight, coopEdgeTop:
		if center >= boundary {
			return coopRoleAdjacent
		}
		return coopRoleMatchingMovingSpan
	default:
		if center <= boundary {
			return coopRoleAdjacent
		}
		return coopRoleMatchingMovingSpan
	}
}

// coopNormalizedCapturedFrame ports CooperativeCornerResize.normalizedCapturedFrame.
// Only an adjacent capture is extended to the outer edge of the visible frame,
// inset by the gap.
func coopNormalizedCapturedFrame(candidate, focusedFrame, screenFrame Rect, movedEdge coopMovedEdge,
	role coopRole, tolerance, gapSize float64) Rect {
	result := coopNormalizedFullSpanFrame(candidate, focusedFrame, movedEdge, tolerance)
	if role != coopRoleAdjacent {
		return result
	}

	switch movedEdge {
	case coopEdgeRight:
		result.Width = coopOuterMax(candidate.stdMaxX(), screenFrame.stdMinX(), screenFrame.stdMaxX(), gapSize) - result.stdMinX()
	case coopEdgeLeft:
		oldMaxX := result.stdMaxX()
		result.X = coopOuterMin(candidate.stdMinX(), screenFrame.stdMinX(), screenFrame.stdMaxX(), gapSize)
		result.Width = oldMaxX - result.stdMinX()
	case coopEdgeTop:
		result.Height = coopOuterMax(candidate.stdMaxY(), screenFrame.stdMinY(), screenFrame.stdMaxY(), gapSize) - result.stdMinY()
	case coopEdgeBottom:
		oldMaxY := result.stdMaxY()
		result.Y = coopOuterMin(candidate.stdMinY(), screenFrame.stdMinY(), screenFrame.stdMaxY(), gapSize)
		result.Height = oldMaxY - result.stdMinY()
	}
	return result
}

// coopOuterMin ports CooperativeCornerResize.outerMin: the visible edge or the
// gap-inset edge, whichever the candidate's minimum is nearer to. The gap is
// clamped to half the visible span.
func coopOuterMin(candidateMin, screenMin, screenMax, gapSize float64) float64 {
	resolvedGapSize := math.Max(0, math.Min(gapSize, (screenMax-screenMin)/2.0))
	if !(resolvedGapSize > 0) {
		return screenMin
	}
	gapMin := screenMin + resolvedGapSize
	if math.Abs(candidateMin-screenMin) < math.Abs(candidateMin-gapMin) {
		return screenMin
	}
	return gapMin
}

// coopOuterMax ports CooperativeCornerResize.outerMax, the mirror of coopOuterMin.
func coopOuterMax(candidateMax, screenMin, screenMax, gapSize float64) float64 {
	resolvedGapSize := math.Max(0, math.Min(gapSize, (screenMax-screenMin)/2.0))
	if !(resolvedGapSize > 0) {
		return screenMax
	}
	gapMax := screenMax - resolvedGapSize
	if math.Abs(candidateMax-screenMax) < math.Abs(candidateMax-gapMax) {
		return screenMax
	}
	return gapMax
}

// coopNormalizedFullSpanFrame ports CooperativeCornerResize.normalizedFullSpanFrame.
// A candidate that spans the focused window's perpendicular extent within
// tolerance is snapped to exactly that extent.
func coopNormalizedFullSpanFrame(candidate, focusedFrame Rect, movedEdge coopMovedEdge, tolerance float64) Rect {
	result := candidate
	switch movedEdge {
	case coopEdgeLeft, coopEdgeRight:
		if math.Abs(candidate.stdMinY()-focusedFrame.stdMinY()) <= tolerance &&
			math.Abs(candidate.stdMaxY()-focusedFrame.stdMaxY()) <= tolerance {
			result.Y = focusedFrame.stdMinY()
			result.Height = focusedFrame.Height
		}
	default:
		if math.Abs(candidate.stdMinX()-focusedFrame.stdMinX()) <= tolerance &&
			math.Abs(candidate.stdMaxX()-focusedFrame.stdMaxX()) <= tolerance {
			result.X = focusedFrame.stdMinX()
			result.Width = focusedFrame.Width
		}
	}
	return result
}
