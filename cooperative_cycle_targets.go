package main

import (
	"math"
	"sort"
)

// Matching observed sizes against the cycle sizes of an action and its neighbor,
// including the look-ahead past a minimum-restricted neighbor.

// coopAdjacentCycleAction ports the private adjacentCycleAction: the action that
// places a neighbor on the far side of the moved edge, which is the one that
// shares a cooperative boundary. ok is false when the pair has no neighbor.
func coopAdjacentCycleAction(action string, movedEdge coopMovedEdge) (string, bool) {
	switch {
	case action == "left-half" && movedEdge == coopEdgeRight:
		return "right-half", true
	case action == "right-half" && movedEdge == coopEdgeLeft:
		return "left-half", true
	case action == "top-half" && movedEdge == coopEdgeBottom:
		return "bottom-half", true
	case action == "bottom-half" && movedEdge == coopEdgeTop:
		return "top-half", true
	case action == "top-left" && movedEdge == coopEdgeRight:
		return "top-right", true
	case action == "top-left" && movedEdge == coopEdgeBottom:
		return "bottom-left", true
	case action == "top-right" && movedEdge == coopEdgeLeft:
		return "top-left", true
	case action == "top-right" && movedEdge == coopEdgeBottom:
		return "bottom-right", true
	case action == "bottom-left" && movedEdge == coopEdgeRight:
		return "bottom-right", true
	case action == "bottom-left" && movedEdge == coopEdgeTop:
		return "top-left", true
	case action == "bottom-right" && movedEdge == coopEdgeLeft:
		return "bottom-left", true
	case action == "bottom-right" && movedEdge == coopEdgeTop:
		return "top-right", true
	}
	return "", false
}

// coopUniqueSortedSizes ports the private uniqueSortedSizes. The sizes are sorted
// ascending, and a size within 1/1000 of an earlier one is dropped.
func coopUniqueSortedSizes(sizes []float64) []float64 {
	sorted := append([]float64(nil), sizes...)
	sort.Float64s(sorted)
	var unique []float64
	for _, size := range sorted {
		duplicate := false
		for _, kept := range unique {
			if math.Abs(kept-size) <= 0.001 {
				duplicate = true
				break
			}
		}
		if !duplicate {
			unique = append(unique, size)
		}
	}
	return unique
}

// coopFrameAxisSize ports the private axisSize: the frame's width on the
// horizontal axis and its height otherwise. It reads the raw size, as upstream does.
func coopFrameAxisSize(frame Rect, axis int) float64 {
	if axis == cornerCycleExpansionHorizontal {
		return frame.Width
	}
	return frame.Height
}

// coopAdjacentAxisSize ports the private adjacentAxisSize: how far a neighbor's
// far edge would extend from the focused window's moved edge, after the gap,
// clamped to zero.
func coopAdjacentAxisSize(cfg coopGeometryConfig, frame, focused Rect, movedEdge coopMovedEdge) float64 {
	gap := cfg.GapSize
	switch movedEdge {
	case coopEdgeRight:
		return math.Max(0, frame.stdMaxX()-(focused.stdMaxX()+gap))
	case coopEdgeLeft:
		return math.Max(0, (focused.stdMinX()-gap)-frame.stdMinX())
	case coopEdgeTop:
		return math.Max(0, frame.stdMaxY()-(focused.stdMaxY()+gap))
	default:
		return math.Max(0, (focused.stdMinY()-gap)-frame.stdMinY())
	}
}

// coopFramesMatch ports the private framesMatch: the frames agree within the
// tolerance on every edge and size.
func coopFramesMatch(lhs, rhs Rect, tolerance float64) bool {
	return !coopFramesDiffer(lhs, rhs, tolerance)
}

// coopObservedFrameMatchesNonConfiguredCycleTarget ports the private function of
// the same name. The observed size matches a cycle size that differs from the
// configured size.
func coopObservedFrameMatchesNonConfiguredCycleTarget(cfg coopGeometryConfig, action string, observed, screen Rect, axis int, configuredSize, tolerance float64) bool {
	observedSize := coopFrameAxisSize(observed, axis)
	for _, target := range coopCycleTargetFrames(cfg, action, screen, axis) {
		targetSize := coopFrameAxisSize(target.gappedFrame, axis)
		if math.Abs(targetSize-observedSize) <= tolerance && math.Abs(targetSize-configuredSize) > tolerance {
			return true
		}
	}
	return false
}

// coopObservedFrameMatchesCycleTarget ports the private function of the same name.
// The observed size matches any cycle size.
func coopObservedFrameMatchesCycleTarget(cfg coopGeometryConfig, action string, observed, screen Rect, axis int, tolerance float64) bool {
	observedSize := coopFrameAxisSize(observed, axis)
	for _, target := range coopCycleTargetFrames(cfg, action, screen, axis) {
		if math.Abs(coopFrameAxisSize(target.gappedFrame, axis)-observedSize) <= tolerance {
			return true
		}
	}
	return false
}

// coopAdjacentSmallerCycleTargetContainsWindow ports the private function of the
// same name. A neighbor on the moved edge is narrower than the configured size
// and matches a cycle size of the adjacent action, which means the observed
// window is not a cleanup source: the neighbor already occupies the space.
func coopAdjacentSmallerCycleTargetContainsWindow(cfg coopGeometryConfig, candidates []coopCandidate, observed Rect, action string, screen Rect, axis int, movedEdge coopMovedEdge, configuredSize, tolerance float64) bool {
	adjacentAction, ok := coopAdjacentCycleAction(action, movedEdge)
	if !ok {
		return false
	}
	var adjacentSizes []float64
	for _, target := range coopCycleTargetFrames(cfg, adjacentAction, screen, axis) {
		adjacentSizes = append(adjacentSizes, coopFrameAxisSize(target.gappedFrame, axis))
	}
	sizeTolerance := math.Max(4, tolerance)

	for _, candidate := range candidates {
		frame := candidate.Frame
		if !coopFrameIsAdjacentToCleanupSource(cfg, frame, observed, movedEdge, axis, tolerance) {
			continue
		}
		currentSize := coopFrameAxisSize(frame, axis)
		if !(currentSize < configuredSize-sizeTolerance) {
			continue
		}
		for _, adjacentSize := range adjacentSizes {
			if math.Abs(adjacentSize-currentSize) <= sizeTolerance {
				return true
			}
		}
	}
	return false
}

// coopCycleLookAheadTargetForMinimumRestrictedAdjacent ports the function of the
// same name. A neighbor between the smallest and second-smallest cycle sizes is
// often already minimum-constrained. Expanding into that band would spend a
// repeat as a no-op, so the target skips ahead to the next cycle size that
// differs from the old frame.
func coopCycleLookAheadTargetForMinimumRestrictedAdjacent(cfg coopGeometryConfig, action string, oldFocused, requested, screen Rect, candidates []coopCandidate, axis int, movedEdge coopMovedEdge, tolerance float64) (coopCycleLookAheadTarget, bool) {
	if !coopFocusedWindowIsExpanding(oldFocused, requested, axis) {
		return coopCycleLookAheadTarget{}, false
	}
	adjacentAction, ok := coopAdjacentCycleAction(action, movedEdge)
	if !ok {
		return coopCycleLookAheadTarget{}, false
	}

	targetFrames := coopCycleTargetFrames(cfg, action, screen, axis)
	if len(targetFrames) <= 1 {
		return coopCycleLookAheadTarget{}, false
	}
	requestedIndex := -1
	for i, target := range targetFrames {
		if coopFramesMatch(target.gappedFrame, requested, 1) {
			requestedIndex = i
			break
		}
	}
	if requestedIndex < 0 {
		return coopCycleLookAheadTarget{}, false
	}

	var adjacentSizes []float64
	for _, target := range coopCycleTargetFrames(cfg, adjacentAction, screen, axis) {
		adjacentSizes = append(adjacentSizes, coopFrameAxisSize(target.gappedFrame, axis))
	}
	adjacentSizes = coopUniqueSortedSizes(adjacentSizes)
	if len(adjacentSizes) < 2 {
		return coopCycleLookAheadTarget{}, false
	}
	minimumCycleSize := adjacentSizes[0]
	secondMinimumCycleSize := adjacentSizes[1]
	sizeTolerance := math.Max(4, tolerance)
	// Detection tolerance finds neighbors; only a fixed 4 points decides that a
	// size sits on a cycle boundary.
	const cycleBoundaryTolerance = 4.0

	var restrictedAdjacent *coopCandidate
	for i := range candidates {
		candidate := candidates[i]
		frame := candidate.Frame
		if !coopFrameIsAdjacentToCleanupSource(cfg, frame, oldFocused, movedEdge, axis, tolerance) {
			continue
		}
		currentSize := coopFrameAxisSize(frame, axis)
		proposedSize := coopAdjacentAxisSize(cfg, frame, requested, movedEdge)
		if currentSize > minimumCycleSize+cycleBoundaryTolerance &&
			currentSize < secondMinimumCycleSize-cycleBoundaryTolerance &&
			proposedSize < currentSize-sizeTolerance {
			restrictedAdjacent = &candidate
			break
		}
	}
	if restrictedAdjacent == nil {
		return coopCycleLookAheadTarget{}, false
	}

	nextIndex := (requestedIndex + 1) % len(targetFrames)
	for range targetFrames {
		target := targetFrames[nextIndex]
		if !coopFramesMatch(target.gappedFrame, oldFocused, sizeTolerance) {
			return coopCycleLookAheadTarget{
				rawFrame:             target.rawFrame,
				gappedFrame:          target.gappedFrame,
				skippedFraction:      targetFrames[requestedIndex].fraction,
				targetFraction:       target.fraction,
				restrictedAdjacentID: restrictedAdjacent.ID,
			}, true
		}
		nextIndex = (nextIndex + 1) % len(targetFrames)
	}
	return coopCycleLookAheadTarget{}, false
}
