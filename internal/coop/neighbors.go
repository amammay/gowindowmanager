package coop

import (
	"fmt"
	"math"
	"strings"
)

// Neighbor planning: which candidates a resize affects, and in what role.

// role is CooperativeCornerResize.AffectedRole.
type role int

const (
	roleMatchingFocusedFrame role = iota
	roleMatchingMovingSpan
	roleAdjacent
)

func (r role) String() string {
	switch r {
	case roleMatchingFocusedFrame:
		return "matchingFocusedFrame"
	case roleMatchingMovingSpan:
		return "matchingMovingSpan"
	case roleAdjacent:
		return "adjacent"
	}
	return "unknown"
}

// kind is the adjustment kind of a window in this role: both matching roles move
// with the focused window.
func (r role) kind() AdjustmentKind {
	if r == roleAdjacent {
		return KindAdjacent
	}
	return KindMatchingFocusedFrame
}

// affectedWindow is CooperativeCornerResize.AffectedWindow.
type affectedWindow struct {
	candidate       Candidate
	layoutFrame     Rect
	role            role
	kind            AdjustmentKind
	minimumSize     Size
	inclusionReason string
}

// affectedRequest is the input of affectedWindows: the focused frames of the
// move, the candidates, and the edge, tolerances and minimum that classify them.
type affectedRequest struct {
	discoveryFocusedFrame, newFocusedFrame, screenFrame Rect
	candidates                                          []Candidate
	movedEdge                                           MovedEdge
	tolerance, captureTolerance                         float64
	perpendicularCaptureTolerance                       float64
	fallbackMinimumSize                                 Size
	gapSize                                             float64
}

// affectedWindows ports CooperativeCornerResize.affectedWindows. Matching
// windows come first (matching the focused frame, then the moving span), then
// adjacent ones, each in candidate order.
func affectedWindows(req affectedRequest) ([]affectedWindow, []string) {
	discoveryFocusedFrame, newFocusedFrame, screenFrame, candidates := req.discoveryFocusedFrame, req.newFocusedFrame, req.screenFrame, req.candidates
	movedEdge, tolerance, captureTolerance := req.movedEdge, req.tolerance, req.captureTolerance
	perpendicularCaptureTolerance, fallbackMinimumSize, gapSize := req.perpendicularCaptureTolerance, req.fallbackMinimumSize, req.gapSize
	var matchingFocusedFrame, matchingMovingSpan, adjacent []affectedWindow
	var debugLog []string
	exclude := func(id uint32, reason string) {
		debugLog = append(debugLog, fmt.Sprintf("Cooperative resize candidate %d excluded: %s", id, reason))
	}

	for _, candidate := range candidates {
		if candidate.Frame.IsNull() {
			exclude(candidate.ID, "null frame")
			continue
		}
		if !screenFrame.Intersects(candidate.Frame) {
			exclude(candidate.ID, "outside visible frame")
			continue
		}

		minimumSize := fallbackMinimumSize
		if candidate.MinimumSize != nil {
			minimumSize = normalizedMinimumSize(*candidate.MinimumSize)
		}
		affected, ok := strictWindow(candidate, discoveryFocusedFrame, movedEdge, tolerance, gapSize, minimumSize)
		if !ok {
			affected, ok = capturedWindow(candidate, discoveryFocusedFrame, newFocusedFrame, screenFrame,
				movedEdge, captureTolerance, perpendicularCaptureTolerance, gapSize, minimumSize)
		}
		if !ok {
			exclude(candidate.ID, "no shared edge, boundary crossing, or capture-tolerance match")
			continue
		}

		switch affected.role {
		case roleMatchingFocusedFrame:
			matchingFocusedFrame = append(matchingFocusedFrame, affected)
		case roleMatchingMovingSpan:
			matchingMovingSpan = append(matchingMovingSpan, affected)
		case roleAdjacent:
			adjacent = append(adjacent, affected)
		}
		debugLog = append(debugLog, fmt.Sprintf("Cooperative resize candidate %d included: %s", candidate.ID, affected.inclusionReason))
	}

	windows := make([]affectedWindow, 0, len(matchingFocusedFrame)+len(matchingMovingSpan)+len(adjacent))
	windows = append(windows, matchingFocusedFrame...)
	windows = append(windows, matchingMovingSpan...)
	windows = append(windows, adjacent...)
	return windows, debugLog
}

// strictWindow is the part of affectedWindows that needs no capture: a
// candidate that matches the focused frame or its moving span, or touches the
// shared edge, within the detection tolerance.
func strictWindow(candidate Candidate, discoveryFocusedFrame Rect, movedEdge MovedEdge,
	tolerance, gapSize float64, minimumSize Size) (affectedWindow, bool) {
	frame := candidate.Frame
	var role role
	var reason string
	switch {
	case approximatelyMatchesFrame(frame, discoveryFocusedFrame, tolerance):
		role, reason = roleMatchingFocusedFrame, "matches focused frame"
	case matchesMovingSpan(frame, discoveryFocusedFrame, movedEdge, tolerance) &&
		isSupportedPerpendicularSpan(frame, discoveryFocusedFrame, movedEdge, tolerance):
		role, reason = roleMatchingMovingSpan, "matches moving span"
	case isSupportedPerpendicularSpan(frame, discoveryFocusedFrame, movedEdge, tolerance) &&
		touchesOldMovingEdge(frame, discoveryFocusedFrame, movedEdge, tolerance, gapSize):
		role, reason = roleAdjacent, "touches shared edge"
	default:
		return affectedWindow{}, false
	}
	return affectedWindow{
		candidate:       candidate,
		layoutFrame:     normalizedFullSpanFrame(frame, discoveryFocusedFrame, movedEdge, tolerance),
		role:            role,
		kind:            role.kind(),
		minimumSize:     minimumSize,
		inclusionReason: reason,
	}, true
}

// capturedWindow ports CooperativeCornerResize.capturedWindow: a candidate
// that is not an exact or touching match is still captured when it is within
// capture tolerance of the moving edge, or when it crosses the boundary.
func capturedWindow(candidate Candidate, discoveryFocusedFrame, newFocusedFrame, screenFrame Rect,
	movedEdge MovedEdge, captureTolerance, perpendicularCaptureTolerance, gapSize float64,
	minimumSize Size) (affectedWindow, bool) {
	perpendicularSupported := isSupportedPerpendicularSpan(candidate.Frame, discoveryFocusedFrame,
		movedEdge, perpendicularCaptureTolerance)
	perpendicularOverlaps := perpendicularOverlap(candidate.Frame, discoveryFocusedFrame, movedEdge) > 0

	touchesDiscoveryEdge := touchesOldMovingEdge(candidate.Frame, discoveryFocusedFrame, movedEdge,
		captureTolerance, gapSize)
	touchesTargetEdge := touchesOldMovingEdge(candidate.Frame, newFocusedFrame, movedEdge,
		captureTolerance, gapSize)
	crossesDiscoveryBoundary := crossesSharedBoundary(candidate.Frame,
		edgeCoordinate(discoveryFocusedFrame, movedEdge), movedEdge, gapSize)
	crossesTargetBoundary := crossesSharedBoundary(candidate.Frame,
		edgeCoordinate(newFocusedFrame, movedEdge), movedEdge, gapSize)
	overlapsTargetBoundary := overlapsBoundaryBand(candidate.Frame,
		edgeCoordinate(newFocusedFrame, movedEdge), axisForEdge(movedEdge), captureTolerance)

	edgeCapture := perpendicularSupported &&
		(touchesDiscoveryEdge || touchesTargetEdge ||
			(newFocusedFrame.Intersects(candidate.Frame) && overlapsTargetBoundary))
	boundaryCapture := perpendicularOverlaps && (crossesDiscoveryBoundary || crossesTargetBoundary)
	if !(edgeCapture || boundaryCapture) {
		return affectedWindow{}, false
	}

	assignment := nearestRole(candidate.Frame, newFocusedFrame, screenFrame, movedEdge, gapSize)
	layoutFrame := normalizedCapturedFrame(candidate.Frame, discoveryFocusedFrame, screenFrame, movedEdge,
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

	return affectedWindow{
		candidate:       candidate,
		layoutFrame:     layoutFrame,
		role:            assignment,
		kind:            assignment.kind(),
		minimumSize:     minimumSize,
		inclusionReason: strings.Join(reasonParts, ", "),
	}, true
}

// nearestRole ports CooperativeCornerResize.nearestRole: whether a
// captured candidate sits mainly on the focused window's side (matching the
// moving span) or on the far side of the shared edge (adjacent).
func nearestRole(candidate, focusedFrame, screenFrame Rect, movedEdge MovedEdge, gapSize float64) role {
	axis := axisForEdge(movedEdge)
	boundary := edgeCoordinate(focusedFrame, movedEdge)
	var sameInterval, adjacentInterval interval
	switch movedEdge {
	case edgeRight, edgeTop:
		sameInterval = interval{axisMin(focusedFrame, axis), boundary}
		adjacentInterval = interval{boundary + gapSize, axisMax(screenFrame, axis)}
	case edgeLeft, edgeBottom:
		sameInterval = interval{boundary, axisMax(focusedFrame, axis)}
		adjacentInterval = interval{axisMin(screenFrame, axis), boundary - gapSize}
	}

	candidateInterval := axisInterval(candidate, axis)
	sameOverlap := intervalOverlap(candidateInterval, sameInterval)
	adjacentOverlap := intervalOverlap(candidateInterval, adjacentInterval)

	if math.Abs(adjacentOverlap-sameOverlap) > 0.001 {
		if adjacentOverlap > sameOverlap {
			return roleAdjacent
		}
		return roleMatchingMovingSpan
	}

	center := (candidateInterval.lo + candidateInterval.hi) / 2.0
	switch movedEdge {
	case edgeRight, edgeTop:
		if center >= boundary {
			return roleAdjacent
		}
		return roleMatchingMovingSpan
	default:
		if center <= boundary {
			return roleAdjacent
		}
		return roleMatchingMovingSpan
	}
}

// normalizedCapturedFrame ports CooperativeCornerResize.normalizedCapturedFrame.
// Only an adjacent capture is extended to the outer edge of the visible frame,
// inset by the gap.
func normalizedCapturedFrame(candidate, focusedFrame, screenFrame Rect, movedEdge MovedEdge,
	role role, tolerance, gapSize float64) Rect {
	result := normalizedFullSpanFrame(candidate, focusedFrame, movedEdge, tolerance)
	if role != roleAdjacent {
		return result
	}

	switch movedEdge {
	case edgeRight:
		result.Width = outerMax(candidate.MaxX(), screenFrame.MinX(), screenFrame.MaxX(), gapSize) - result.MinX()
	case edgeLeft:
		oldMaxX := result.MaxX()
		result.X = outerMin(candidate.MinX(), screenFrame.MinX(), screenFrame.MaxX(), gapSize)
		result.Width = oldMaxX - result.MinX()
	case edgeTop:
		result.Height = outerMax(candidate.MaxY(), screenFrame.MinY(), screenFrame.MaxY(), gapSize) - result.MinY()
	case edgeBottom:
		oldMaxY := result.MaxY()
		result.Y = outerMin(candidate.MinY(), screenFrame.MinY(), screenFrame.MaxY(), gapSize)
		result.Height = oldMaxY - result.MinY()
	}
	return result
}

// outerMin ports CooperativeCornerResize.outerMin: the visible edge or the
// gap-inset edge, whichever the candidate's minimum is nearer to. The gap is
// clamped to half the visible span.
func outerMin(candidateMin, screenMin, screenMax, gapSize float64) float64 {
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

// outerMax ports CooperativeCornerResize.outerMax, the mirror of outerMin.
func outerMax(candidateMax, screenMin, screenMax, gapSize float64) float64 {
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

// normalizedFullSpanFrame ports CooperativeCornerResize.normalizedFullSpanFrame.
// A candidate that spans the focused window's perpendicular extent within
// tolerance is snapped to exactly that extent.
func normalizedFullSpanFrame(candidate, focusedFrame Rect, movedEdge MovedEdge, tolerance float64) Rect {
	result := candidate
	if !matchesPerpendicularSpan(candidate, focusedFrame, movedEdge, tolerance) {
		return result
	}
	if axisForEdge(movedEdge) == ExpansionHorizontal {
		result.Y = focusedFrame.MinY()
		result.Height = focusedFrame.Height
	} else {
		result.X = focusedFrame.MinX()
		result.Width = focusedFrame.Width
	}
	return result
}
