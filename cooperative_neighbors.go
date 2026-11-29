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

// kind is the adjustment kind of a window in this role: both matching roles move
// with the focused window.
func (r coopRole) kind() coopAdjustmentKind {
	if r == coopRoleAdjacent {
		return coopKindAdjacent
	}
	return coopKindMatchingFocusedFrame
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
	exclude := func(id uint32, reason string) {
		debugLog = append(debugLog, fmt.Sprintf("Cooperative resize candidate %d excluded: %s", id, reason))
	}

	for _, candidate := range candidates {
		if candidate.Frame.isNull() {
			exclude(candidate.ID, "null frame")
			continue
		}
		if !screenFrame.intersects(candidate.Frame) {
			exclude(candidate.ID, "outside visible frame")
			continue
		}

		minimumSize := fallbackMinimumSize
		if candidate.MinimumSize != nil {
			minimumSize = coopNormalizedMinimumSize(*candidate.MinimumSize)
		}
		affected, ok := coopStrictWindow(candidate, discoveryFocusedFrame, movedEdge, tolerance, gapSize, minimumSize)
		if !ok {
			affected, ok = coopCapturedWindow(candidate, discoveryFocusedFrame, newFocusedFrame, screenFrame,
				movedEdge, captureTolerance, perpendicularCaptureTolerance, gapSize, minimumSize)
		}
		if !ok {
			exclude(candidate.ID, "no shared edge, boundary crossing, or capture-tolerance match")
			continue
		}

		switch affected.role {
		case coopRoleMatchingFocusedFrame:
			matchingFocusedFrame = append(matchingFocusedFrame, affected)
		case coopRoleMatchingMovingSpan:
			matchingMovingSpan = append(matchingMovingSpan, affected)
		case coopRoleAdjacent:
			adjacent = append(adjacent, affected)
		}
		debugLog = append(debugLog, fmt.Sprintf("Cooperative resize candidate %d included: %s", candidate.ID, affected.inclusionReason))
	}

	windows := make([]coopAffectedWindow, 0, len(matchingFocusedFrame)+len(matchingMovingSpan)+len(adjacent))
	windows = append(windows, matchingFocusedFrame...)
	windows = append(windows, matchingMovingSpan...)
	windows = append(windows, adjacent...)
	return windows, debugLog
}

// coopStrictWindow is the part of affectedWindows that needs no capture: a
// candidate that matches the focused frame or its moving span, or touches the
// shared edge, within the detection tolerance.
func coopStrictWindow(candidate coopCandidate, discoveryFocusedFrame Rect, movedEdge coopMovedEdge,
	tolerance, gapSize float64, minimumSize coopSize) (coopAffectedWindow, bool) {
	frame := candidate.Frame
	var role coopRole
	var reason string
	switch {
	case coopApproximatelyMatchesFrame(frame, discoveryFocusedFrame, tolerance):
		role, reason = coopRoleMatchingFocusedFrame, "matches focused frame"
	case coopMatchesMovingSpan(frame, discoveryFocusedFrame, movedEdge, tolerance) &&
		coopIsSupportedPerpendicularSpan(frame, discoveryFocusedFrame, movedEdge, tolerance):
		role, reason = coopRoleMatchingMovingSpan, "matches moving span"
	case coopIsSupportedPerpendicularSpan(frame, discoveryFocusedFrame, movedEdge, tolerance) &&
		coopTouchesOldMovingEdge(frame, discoveryFocusedFrame, movedEdge, tolerance, gapSize):
		role, reason = coopRoleAdjacent, "touches shared edge"
	default:
		return coopAffectedWindow{}, false
	}
	return coopAffectedWindow{
		candidate:       candidate,
		layoutFrame:     coopNormalizedFullSpanFrame(frame, discoveryFocusedFrame, movedEdge, tolerance),
		role:            role,
		kind:            role.kind(),
		minimumSize:     minimumSize,
		inclusionReason: reason,
	}, true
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

	return coopAffectedWindow{
		candidate:       candidate,
		layoutFrame:     layoutFrame,
		role:            assignment,
		kind:            assignment.kind(),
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

	candidateInterval := coopAxisInterval(candidate, axis)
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
	if !coopMatchesPerpendicularSpan(candidate, focusedFrame, movedEdge, tolerance) {
		return result
	}
	if coopAxisForEdge(movedEdge) == cornerCycleExpansionHorizontal {
		result.Y = focusedFrame.stdMinY()
		result.Height = focusedFrame.Height
	} else {
		result.X = focusedFrame.stdMinX()
		result.Width = focusedFrame.Width
	}
	return result
}
