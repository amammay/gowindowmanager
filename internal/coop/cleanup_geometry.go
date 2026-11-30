package coop

import "math"

// Cleanup source and target selection: which window a departing cooperative window
// leaves behind, and the frame it should take.

// frameOccupiesSourceFor ports the private frame(_:occupiesSourceFor:). The
// frame must intersect the screen and sit on the screen edges that the action
// anchors to, either exactly or at its gap inset. A corner must meet both of its
// edges. Any other action never occupies a source.
func frameOccupiesSourceFor(cfg GeometryConfig, frame Rect, action string, screen Rect, tolerance float64) bool {
	if frame.IsNull() || !screen.Intersects(frame) {
		return false
	}
	gap := cfg.GapSize
	left := func() bool {
		return matchesOuterMin(frame.MinX(), screen, ExpansionHorizontal, tolerance, gap)
	}
	right := func() bool {
		return matchesOuterMax(frame.MaxX(), screen, ExpansionHorizontal, tolerance, gap)
	}
	top := func() bool {
		return matchesOuterMax(frame.MaxY(), screen, ExpansionVertical, tolerance, gap)
	}
	bottom := func() bool {
		return matchesOuterMin(frame.MinY(), screen, ExpansionVertical, tolerance, gap)
	}
	switch action {
	case "left-half":
		return left()
	case "right-half":
		return right()
	case "top-half":
		return top()
	case "bottom-half":
		return bottom()
	case "top-left":
		return left() && top()
	case "top-right":
		return right() && top()
	case "bottom-left":
		return left() && bottom()
	case "bottom-right":
		return right() && bottom()
	}
	return false
}

// frameResizedToSize ports the private frame(_:axis:movedEdge:size:). The
// moved edge is pulled to the given size along the axis, and the opposite edge
// stays fixed. The size is clamped to the screen's extent on that axis, with a
// negative size treated as zero.
func frameResizedToSize(frame Rect, axis int, movedEdge MovedEdge, size float64, screen Rect) Rect {
	target := frame
	screenExtent := screen.Width
	if axis != ExpansionHorizontal {
		screenExtent = screen.Height
	}
	bounded := math.Max(0, math.Min(size, screenExtent))
	switch movedEdge {
	case edgeRight:
		target.Width = bounded
	case edgeLeft:
		target.X = frame.MaxX() - bounded
		target.Width = bounded
	case edgeTop:
		target.Height = bounded
	default:
		target.Y = frame.MaxY() - bounded
		target.Height = bounded
	}
	return target
}

// movedEdgeMatches ports the private movedEdgeMatches. A horizontal axis
// belongs with the left and right edges, and a vertical axis with the top and bottom.
func movedEdgeMatches(axis int, movedEdge MovedEdge) bool {
	if axis == ExpansionHorizontal {
		return movedEdge == edgeLeft || movedEdge == edgeRight
	}
	return movedEdge == edgeTop || movedEdge == edgeBottom
}

// frameIsAdjacentToCleanupSource ports the private frameIsAdjacentToCleanupSource.
// The frame must sit beyond the source's moved edge, with its perpendicular span
// matching the source's, and with a gap of cfg.GapSize between them.
func frameIsAdjacentToCleanupSource(cfg GeometryConfig, frame, source Rect, movedEdge MovedEdge, axis int, tolerance float64) bool {
	return movedEdgeMatches(axis, movedEdge) &&
		matchesPerpendicularSpan(frame, source, movedEdge, tolerance) &&
		touchesOldMovingEdge(frame, source, movedEdge, tolerance, cfg.GapSize)
}

// intendedCleanupTargetFrames ports the private intendedCleanupTargetFrames.
// The configured frame, with gaps, comes first. The cycle frames follow, but
// only when the caller includes cycle targets and subsequent executions resize.
// Each frame is added once: a frame equal to one already listed (within 1/1000)
// is skipped, and so is a null frame.
func intendedCleanupTargetFrames(cfg GeometryConfig, action string, screen Rect, axis int, includeCycleTargets bool) []Rect {
	var frames []Rect
	appendUnique := func(frame Rect) {
		if frame.IsNull() {
			return
		}
		for _, kept := range frames {
			if !framesDiffer(kept, frame, 0.001) {
				return
			}
		}
		frames = append(frames, frame)
	}

	if configured, ok := ConfiguredActionFrame(cfg, action, screen); ok {
		appendUnique(gappedFrame(cfg, configured, action))
	}
	if !includeCycleTargets || !cfg.SubsequentResizes {
		return frames
	}
	for _, target := range cycleTargetFrames(cfg, action, screen, axis) {
		appendUnique(target.gappedFrame)
	}
	return frames
}

// nearestTargetSize ports the private nearestTargetSize. It returns the target
// size closest to the observed size, and false when that size is within the
// tolerance of the observed one. On a tie the earlier frame wins, as Swift's
// min(by:) does.
func nearestTargetSize(observedSize float64, frames []Rect, axis int, tolerance float64) (float64, bool) {
	if len(frames) == 0 {
		return 0, false
	}
	target := frameAxisSize(frames[0], axis)
	for _, frame := range frames[1:] {
		size := frameAxisSize(frame, axis)
		if math.Abs(size-observedSize) < math.Abs(target-observedSize) {
			target = size
		}
	}
	if !(math.Abs(target-observedSize) > tolerance) {
		return 0, false
	}
	return target, true
}

// minimumRestrictedCleanupTargetFrame ports the private function of the same
// name. An observed size strictly between the smallest and second-smallest cycle
// sizes (each shifted cycleBoundaryTolerance inward) is taken to be pinned at the smallest one.
// The frame returned is resized to that smallest size on the moved edge.
func minimumRestrictedCleanupTargetFrame(cfg GeometryConfig, action string, observed, screen Rect, axis int, movedEdge MovedEdge, tolerance float64) (Rect, bool) {
	minimumCycleSize, secondMinimumCycleSize, ok := smallestCycleSizes(cfg, action, screen, axis)
	if !ok || !betweenSmallestSizes(frameAxisSize(observed, axis), minimumCycleSize, secondMinimumCycleSize) {
		return Rect{}, false
	}
	return frameResizedToSize(observed, axis, movedEdge, minimumCycleSize, screen), true
}

// CleanupSourceFrame ports cleanupSourceFrame. It returns the source frame a
// departing cooperative window leaves behind: the observed source window if one
// is found, otherwise the old focused frame when the action is a corner pinned at
// its minimum.
func CleanupSourceFrame(cfg GeometryConfig, action string, oldFocused Rect, candidates []Candidate, screen Rect, axis int, movedEdge MovedEdge, tolerance, captureTolerance float64) (Rect, bool) {
	if frame, ok := observedCooperativeSourceFrame(cfg, action, oldFocused, candidates, screen, axis, movedEdge, tolerance, captureTolerance); ok {
		return frame, true
	}
	return departedMinimumRestrictedCleanupSourceFrame(cfg, action, oldFocused, screen, axis, movedEdge, tolerance)
}

// observedCooperativeSourceFrame ports the function of the same name. A
// candidate qualifies when its size on the axis matches the old focused frame
// within the detection or capture tolerance, and it occupies the source of the
// action. A half must also share the old frame's perpendicular span, while a
// corner need not. Among the qualifying candidates, the largest wins. Ties go to
// the lowest window id, as upstream's comparator decides.
func observedCooperativeSourceFrame(cfg GeometryConfig, action string, oldFocused Rect, candidates []Candidate, screen Rect, axis int, movedEdge MovedEdge, tolerance, captureTolerance float64) (Rect, bool) {
	sizeTolerance := math.Max(tolerance, captureTolerance)
	var sourceCandidates []Candidate
	for _, candidate := range candidates {
		frame := candidate.Frame
		if !(math.Abs(frameAxisSize(frame, axis)-frameAxisSize(oldFocused, axis)) <= sizeTolerance) {
			continue
		}
		if !frameOccupiesSourceFor(cfg, frame, action, screen, tolerance) {
			continue
		}
		if IsCornerAction(action) || matchesPerpendicularSpan(frame, oldFocused, movedEdge, sizeTolerance) {
			sourceCandidates = append(sourceCandidates, candidate)
		}
	}
	if len(sourceCandidates) == 0 {
		return Rect{}, false
	}

	// Swift's max(by:): the result is replaced only by a strictly greater element.
	best := sourceCandidates[0]
	for _, candidate := range sourceCandidates[1:] {
		if sourceCandidateLess(best, candidate, axis, tolerance) {
			best = candidate
		}
	}
	return best.Frame, true
}

// sourceCandidateLess is the strict ordering of the source candidates:
// smaller on the axis is less, and an equal size puts the higher id first.
func sourceCandidateLess(lhs, rhs Candidate, axis int, tolerance float64) bool {
	lhsSize := frameAxisSize(lhs.Frame, axis)
	rhsSize := frameAxisSize(rhs.Frame, axis)
	if math.Abs(lhsSize-rhsSize) > tolerance {
		return lhsSize < rhsSize
	}
	return lhs.ID > rhs.ID
}

// departedMinimumRestrictedCleanupSourceFrame ports the function of the same
// name. A corner whose old frame is pinned at its minimum still counts as a
// source, so the old frame itself is returned.
func departedMinimumRestrictedCleanupSourceFrame(cfg GeometryConfig, action string, oldFocused Rect, screen Rect, axis int, movedEdge MovedEdge, tolerance float64) (Rect, bool) {
	if !IsCornerAction(action) {
		return Rect{}, false
	}
	if _, ok := minimumRestrictedCleanupTargetFrame(cfg, action, oldFocused, screen, axis, movedEdge, tolerance); !ok {
		return Rect{}, false
	}
	return oldFocused, true
}

// CleanupTargetFrame ports the function of the same name. It returns the frame
// that a cleanup should leave on the source window, or false when nothing needs
// changing. The observed window is matched first against the configured frame,
// then against the cycle sizes, and then against the minimum-restricted size.
func CleanupTargetFrame(cfg GeometryConfig, action string, observed, screen Rect, axis int, movedEdge MovedEdge, tolerance float64, includeCycleTargets bool, candidates []Candidate) (Rect, bool) {
	observedSize := frameAxisSize(observed, axis)
	targetFrames := intendedCleanupTargetFrames(cfg, action, screen, axis, includeCycleTargets)
	if configured, ok := ConfiguredActionFrame(cfg, action, screen); ok {
		configuredSize := frameAxisSize(gappedFrame(cfg, configured, action), axis)
		if observedSize > configuredSize+tolerance {
			if observedFrameMatchesNonConfiguredCycleTarget(cfg, action, observed, screen, axis, configuredSize, tolerance) {
				return Rect{}, false
			}
			if adjacentSmallerCycleTargetContainsWindow(cfg, candidates, observed, action, screen, axis, movedEdge, configuredSize, tolerance) {
				return Rect{}, false
			}
			if targetSize, ok := nearestTargetSize(observedSize, targetFrames, axis, tolerance); ok {
				return frameResizedToSize(observed, axis, movedEdge, targetSize, screen), true
			}
		}
	}

	if includeCycleTargets && observedFrameMatchesCycleTarget(cfg, action, observed, screen, axis, tolerance) {
		return Rect{}, false
	}
	return minimumRestrictedCleanupTargetFrame(cfg, action, observed, screen, axis, movedEdge, tolerance)
}

// CleanupDestinationAllowsSourceResize ports the function of the same name. A
// source may shrink when its destination is adjacent to it. Otherwise the
// destination must match the source's minimum-restricted target.
func CleanupDestinationAllowsSourceResize(cfg GeometryConfig, action string, observed, target, focusedDestination Rect, screen Rect, axis int, movedEdge MovedEdge, tolerance float64) bool {
	if frameIsAdjacentToCleanupSource(cfg, focusedDestination, observed, movedEdge, axis, tolerance) {
		return true
	}
	minimumRestrictedTarget, ok := minimumRestrictedCleanupTargetFrame(cfg, action, observed, screen, axis, movedEdge, tolerance)
	if !ok {
		return false
	}
	return framesMatch(minimumRestrictedTarget, target, math.Max(4, tolerance))
}
