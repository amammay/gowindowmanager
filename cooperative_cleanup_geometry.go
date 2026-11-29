package main

import (
	"math"
)

// Cleanup source and target selection: which window a departing cooperative window
// leaves behind, and the frame it should take.

// coopFrameOccupiesSourceFor ports the private frame(_:occupiesSourceFor:). The
// frame must intersect the screen and sit on the screen edges that the action
// anchors to, either exactly or at its gap inset. A corner must meet both of its
// edges. Any other action never occupies a source.
func coopFrameOccupiesSourceFor(cfg coopGeometryConfig, frame Rect, action string, screen Rect, tolerance float64) bool {
	if frame.isNull() || !screen.intersects(frame) {
		return false
	}
	gap := cfg.GapSize
	switch action {
	case "left-half":
		return coopMatchesOuterMin(frame.stdMinX(), screen, cornerCycleExpansionHorizontal, tolerance, gap)
	case "right-half":
		return coopMatchesOuterMax(frame.stdMaxX(), screen, cornerCycleExpansionHorizontal, tolerance, gap)
	case "top-half":
		return coopMatchesOuterMax(frame.stdMaxY(), screen, cornerCycleExpansionVertical, tolerance, gap)
	case "bottom-half":
		return coopMatchesOuterMin(frame.stdMinY(), screen, cornerCycleExpansionVertical, tolerance, gap)
	case "top-left":
		return coopMatchesOuterMin(frame.stdMinX(), screen, cornerCycleExpansionHorizontal, tolerance, gap) &&
			coopMatchesOuterMax(frame.stdMaxY(), screen, cornerCycleExpansionVertical, tolerance, gap)
	case "top-right":
		return coopMatchesOuterMax(frame.stdMaxX(), screen, cornerCycleExpansionHorizontal, tolerance, gap) &&
			coopMatchesOuterMax(frame.stdMaxY(), screen, cornerCycleExpansionVertical, tolerance, gap)
	case "bottom-left":
		return coopMatchesOuterMin(frame.stdMinX(), screen, cornerCycleExpansionHorizontal, tolerance, gap) &&
			coopMatchesOuterMin(frame.stdMinY(), screen, cornerCycleExpansionVertical, tolerance, gap)
	case "bottom-right":
		return coopMatchesOuterMax(frame.stdMaxX(), screen, cornerCycleExpansionHorizontal, tolerance, gap) &&
			coopMatchesOuterMin(frame.stdMinY(), screen, cornerCycleExpansionVertical, tolerance, gap)
	}
	return false
}

// coopFrameResizedToSize ports the private frame(_:axis:movedEdge:size:). The
// moved edge is pulled to the given size along the axis, and the opposite edge
// stays fixed. The size is clamped to the screen's extent on that axis, with a
// negative size treated as zero.
func coopFrameResizedToSize(frame Rect, axis int, movedEdge coopMovedEdge, size float64, screen Rect) Rect {
	target := frame
	screenExtent := screen.Width
	if axis != cornerCycleExpansionHorizontal {
		screenExtent = screen.Height
	}
	bounded := math.Max(0, math.Min(size, screenExtent))
	switch movedEdge {
	case coopEdgeRight:
		target.Width = bounded
	case coopEdgeLeft:
		target.X = frame.stdMaxX() - bounded
		target.Width = bounded
	case coopEdgeTop:
		target.Height = bounded
	default:
		target.Y = frame.stdMaxY() - bounded
		target.Height = bounded
	}
	return target
}

// coopMovedEdgeMatches ports the private movedEdgeMatches. A horizontal axis
// belongs with the left and right edges, and a vertical axis with the top and bottom.
func coopMovedEdgeMatches(axis int, movedEdge coopMovedEdge) bool {
	if axis == cornerCycleExpansionHorizontal {
		return movedEdge == coopEdgeLeft || movedEdge == coopEdgeRight
	}
	return movedEdge == coopEdgeTop || movedEdge == coopEdgeBottom
}

// coopFrameIsAdjacentToCleanupSource ports the private frameIsAdjacentToCleanupSource.
// The frame must sit beyond the source's moved edge, with its perpendicular span
// matching the source's, and with a gap of cfg.GapSize between them.
func coopFrameIsAdjacentToCleanupSource(cfg coopGeometryConfig, frame, source Rect, movedEdge coopMovedEdge, axis int, tolerance float64) bool {
	if !coopMovedEdgeMatches(axis, movedEdge) || !coopMatchesPerpendicularSpan(frame, source, movedEdge, tolerance) {
		return false
	}
	gap := cfg.GapSize
	switch movedEdge {
	case coopEdgeRight:
		return math.Abs((frame.stdMinX()-source.stdMaxX())-gap) <= tolerance
	case coopEdgeLeft:
		return math.Abs((source.stdMinX()-frame.stdMaxX())-gap) <= tolerance
	case coopEdgeTop:
		return math.Abs((frame.stdMinY()-source.stdMaxY())-gap) <= tolerance
	default:
		return math.Abs((source.stdMinY()-frame.stdMaxY())-gap) <= tolerance
	}
}

// coopIntendedCleanupTargetFrames ports the private intendedCleanupTargetFrames.
// The configured frame, with gaps, comes first. The cycle frames follow, but
// only when the caller includes cycle targets and subsequent executions resize.
// Each frame is added once: a frame equal to one already listed (within 1/1000)
// is skipped, and so is a null frame.
func coopIntendedCleanupTargetFrames(cfg coopGeometryConfig, action string, screen Rect, axis int, includeCycleTargets bool) []Rect {
	var frames []Rect
	appendUnique := func(frame Rect) {
		if frame.isNull() {
			return
		}
		for _, kept := range frames {
			if !coopFramesDiffer(kept, frame, 0.001) {
				return
			}
		}
		frames = append(frames, frame)
	}

	if configured, ok := coopConfiguredActionFrame(cfg, action, screen); ok {
		appendUnique(coopGappedFrame(cfg, configured, action))
	}
	if !includeCycleTargets || !cfg.SubsequentResizes {
		return frames
	}
	for _, target := range coopCycleTargetFrames(cfg, action, screen, axis) {
		appendUnique(target.gappedFrame)
	}
	return frames
}

// coopNearestTargetSize ports the private nearestTargetSize. It returns the target
// size closest to the observed size, and false when that size is within the
// tolerance of the observed one. On a tie the earlier frame wins, as Swift's
// min(by:) does.
func coopNearestTargetSize(observedSize float64, frames []Rect, axis int, tolerance float64) (float64, bool) {
	if len(frames) == 0 {
		return 0, false
	}
	target := coopFrameAxisSize(frames[0], axis)
	for _, frame := range frames[1:] {
		size := coopFrameAxisSize(frame, axis)
		if math.Abs(size-observedSize) < math.Abs(target-observedSize) {
			target = size
		}
	}
	if !(math.Abs(target-observedSize) > tolerance) {
		return 0, false
	}
	return target, true
}

// coopMinimumRestrictedCleanupTargetFrame ports the private function of the same
// name. An observed size strictly between the smallest and second-smallest cycle
// sizes (each shifted 4 points inward) is taken to be pinned at the smallest one.
// The frame returned is resized to that smallest size on the moved edge.
func coopMinimumRestrictedCleanupTargetFrame(cfg coopGeometryConfig, action string, observed, screen Rect, axis int, movedEdge coopMovedEdge, tolerance float64) (Rect, bool) {
	var sizes []float64
	for _, target := range coopCycleTargetFrames(cfg, action, screen, axis) {
		sizes = append(sizes, coopFrameAxisSize(target.gappedFrame, axis))
	}
	sizes = coopUniqueSortedSizes(sizes)
	if len(sizes) < 2 {
		return Rect{}, false
	}
	minimumCycleSize := sizes[0]
	secondMinimumCycleSize := sizes[1]
	observedSize := coopFrameAxisSize(observed, axis)
	// Keep a near-boundary constrained size distinct from the exact cycle size it could not reach.
	const cycleBoundaryTolerance = 4.0

	if !(observedSize > minimumCycleSize+cycleBoundaryTolerance && observedSize < secondMinimumCycleSize-cycleBoundaryTolerance) {
		return Rect{}, false
	}
	return coopFrameResizedToSize(observed, axis, movedEdge, minimumCycleSize, screen), true
}

// coopCleanupSourceFrame ports cleanupSourceFrame. It returns the source frame a
// departing cooperative window leaves behind: the observed source window if one
// is found, otherwise the old focused frame when the action is a corner pinned at
// its minimum.
func coopCleanupSourceFrame(cfg coopGeometryConfig, action string, oldFocused Rect, candidates []coopCandidate, screen Rect, axis int, movedEdge coopMovedEdge, tolerance, captureTolerance float64) (Rect, bool) {
	if frame, ok := coopObservedCooperativeSourceFrame(cfg, action, oldFocused, candidates, screen, axis, movedEdge, tolerance, captureTolerance); ok {
		return frame, true
	}
	return coopDepartedMinimumRestrictedCleanupSourceFrame(cfg, action, oldFocused, screen, axis, movedEdge, tolerance)
}

// coopObservedCooperativeSourceFrame ports the function of the same name. A
// candidate qualifies when its size on the axis matches the old focused frame
// within the detection or capture tolerance, and it occupies the source of the
// action. A half must also share the old frame's perpendicular span, while a
// corner need not. Among the qualifying candidates, the largest wins. Ties go to
// the lowest window id, as upstream's comparator decides.
func coopObservedCooperativeSourceFrame(cfg coopGeometryConfig, action string, oldFocused Rect, candidates []coopCandidate, screen Rect, axis int, movedEdge coopMovedEdge, tolerance, captureTolerance float64) (Rect, bool) {
	sizeTolerance := math.Max(tolerance, captureTolerance)
	var sourceCandidates []coopCandidate
	for _, candidate := range candidates {
		frame := candidate.Frame
		if !(math.Abs(coopFrameAxisSize(frame, axis)-coopFrameAxisSize(oldFocused, axis)) <= sizeTolerance) {
			continue
		}
		if !coopFrameOccupiesSourceFor(cfg, frame, action, screen, tolerance) {
			continue
		}
		if coopIsCornerAction(action) || coopMatchesPerpendicularSpan(frame, oldFocused, movedEdge, sizeTolerance) {
			sourceCandidates = append(sourceCandidates, candidate)
		}
	}
	if len(sourceCandidates) == 0 {
		return Rect{}, false
	}

	// Swift's max(by:): the result is replaced only by a strictly greater element.
	best := sourceCandidates[0]
	for _, candidate := range sourceCandidates[1:] {
		if coopSourceCandidateLess(best, candidate, axis, tolerance) {
			best = candidate
		}
	}
	return best.Frame, true
}

// coopSourceCandidateLess is the strict ordering of the source candidates:
// smaller on the axis is less, and an equal size puts the higher id first.
func coopSourceCandidateLess(lhs, rhs coopCandidate, axis int, tolerance float64) bool {
	lhsSize := coopFrameAxisSize(lhs.Frame, axis)
	rhsSize := coopFrameAxisSize(rhs.Frame, axis)
	if math.Abs(lhsSize-rhsSize) > tolerance {
		return lhsSize < rhsSize
	}
	return lhs.ID > rhs.ID
}

// coopDepartedMinimumRestrictedCleanupSourceFrame ports the function of the same
// name. A corner whose old frame is pinned at its minimum still counts as a
// source, so the old frame itself is returned.
func coopDepartedMinimumRestrictedCleanupSourceFrame(cfg coopGeometryConfig, action string, oldFocused Rect, screen Rect, axis int, movedEdge coopMovedEdge, tolerance float64) (Rect, bool) {
	if !coopIsCornerAction(action) {
		return Rect{}, false
	}
	if _, ok := coopMinimumRestrictedCleanupTargetFrame(cfg, action, oldFocused, screen, axis, movedEdge, tolerance); !ok {
		return Rect{}, false
	}
	return oldFocused, true
}

// coopCleanupTargetFrame ports the function of the same name. It returns the frame
// that a cleanup should leave on the source window, or false when nothing needs
// changing. The observed window is matched first against the configured frame,
// then against the cycle sizes, and then against the minimum-restricted size.
func coopCleanupTargetFrame(cfg coopGeometryConfig, action string, observed, screen Rect, axis int, movedEdge coopMovedEdge, tolerance float64, includeCycleTargets bool, candidates []coopCandidate) (Rect, bool) {
	observedSize := coopFrameAxisSize(observed, axis)
	targetFrames := coopIntendedCleanupTargetFrames(cfg, action, screen, axis, includeCycleTargets)
	if configured, ok := coopConfiguredActionFrame(cfg, action, screen); ok {
		configuredSize := coopFrameAxisSize(coopGappedFrame(cfg, configured, action), axis)
		if observedSize > configuredSize+tolerance {
			if coopObservedFrameMatchesNonConfiguredCycleTarget(cfg, action, observed, screen, axis, configuredSize, tolerance) {
				return Rect{}, false
			}
			if coopAdjacentSmallerCycleTargetContainsWindow(cfg, candidates, observed, action, screen, axis, movedEdge, configuredSize, tolerance) {
				return Rect{}, false
			}
			if targetSize, ok := coopNearestTargetSize(observedSize, targetFrames, axis, tolerance); ok {
				return coopFrameResizedToSize(observed, axis, movedEdge, targetSize, screen), true
			}
		}
	}

	if includeCycleTargets && coopObservedFrameMatchesCycleTarget(cfg, action, observed, screen, axis, tolerance) {
		return Rect{}, false
	}
	return coopMinimumRestrictedCleanupTargetFrame(cfg, action, observed, screen, axis, movedEdge, tolerance)
}

// coopCleanupDestinationAllowsSourceResize ports the function of the same name. A
// source may shrink when its destination is adjacent to it. Otherwise the
// destination must match the source's minimum-restricted target.
func coopCleanupDestinationAllowsSourceResize(cfg coopGeometryConfig, action string, observed, target, focusedDestination Rect, screen Rect, axis int, movedEdge coopMovedEdge, tolerance float64) bool {
	if coopFrameIsAdjacentToCleanupSource(cfg, focusedDestination, observed, movedEdge, axis, tolerance) {
		return true
	}
	minimumRestrictedTarget, ok := coopMinimumRestrictedCleanupTargetFrame(cfg, action, observed, screen, axis, movedEdge, tolerance)
	if !ok {
		return false
	}
	return coopFramesMatch(minimumRestrictedTarget, target, math.Max(4, tolerance))
}
