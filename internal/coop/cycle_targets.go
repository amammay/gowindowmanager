package coop

import (
	"math"
	"sort"
)

// Matching observed sizes against the cycle sizes of an action and its neighbor,
// including the look-ahead past a minimum-restricted neighbor.

// AdjacentCycleAction ports the private adjacentCycleAction: the action that
// places a neighbor on the far side of the moved edge, which is the one that
// shares a cooperative boundary. ok is false when the pair has no neighbor.
func AdjacentCycleAction(action string, movedEdge MovedEdge) (string, bool) {
	switch {
	case action == "left-half" && movedEdge == edgeRight:
		return "right-half", true
	case action == "right-half" && movedEdge == edgeLeft:
		return "left-half", true
	case action == "top-half" && movedEdge == edgeBottom:
		return "bottom-half", true
	case action == "bottom-half" && movedEdge == edgeTop:
		return "top-half", true
	case action == "top-left" && movedEdge == edgeRight:
		return "top-right", true
	case action == "top-left" && movedEdge == edgeBottom:
		return "bottom-left", true
	case action == "top-right" && movedEdge == edgeLeft:
		return "top-left", true
	case action == "top-right" && movedEdge == edgeBottom:
		return "bottom-right", true
	case action == "bottom-left" && movedEdge == edgeRight:
		return "bottom-right", true
	case action == "bottom-left" && movedEdge == edgeTop:
		return "top-left", true
	case action == "bottom-right" && movedEdge == edgeLeft:
		return "bottom-left", true
	case action == "bottom-right" && movedEdge == edgeTop:
		return "top-right", true
	}
	return "", false
}

// uniqueSortedSizes ports the private uniqueSortedSizes. The sizes are sorted
// ascending, and a size within 1/1000 of an earlier one is dropped.
func uniqueSortedSizes(sizes []float64) []float64 {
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

// frameAxisSize ports the private axisSize: the frame's width on the
// horizontal axis and its height otherwise. It reads the raw size, as upstream does.
func frameAxisSize(frame Rect, axis int) float64 {
	if axis == ExpansionHorizontal {
		return frame.Width
	}
	return frame.Height
}

// cycleTargetSizes is the gapped size on axis of each cycle target of an
// action, in cycling order.
func cycleTargetSizes(cfg GeometryConfig, action string, screen Rect, axis int) []float64 {
	var sizes []float64
	for _, target := range cycleTargetFrames(cfg, action, screen, axis) {
		sizes = append(sizes, frameAxisSize(target.gappedFrame, axis))
	}
	return sizes
}

// cycleBoundaryTolerance keeps a near-boundary constrained size distinct from
// the exact cycle size it could not reach. Detection tolerance finds neighbors;
// only these fixed 4 points decide that a size sits on a cycle boundary.
const cycleBoundaryTolerance = 4.0

// smallestCycleSizes returns the smallest and second-smallest distinct cycle
// sizes of an action, false when it has fewer than two.
func smallestCycleSizes(cfg GeometryConfig, action string, screen Rect, axis int) (smallest, second float64, ok bool) {
	sizes := uniqueSortedSizes(cycleTargetSizes(cfg, action, screen, axis))
	if len(sizes) < 2 {
		return 0, 0, false
	}
	return sizes[0], sizes[1], true
}

// betweenSmallestSizes reports whether size lies strictly between the two
// sizes, each moved the boundary tolerance inward.
func betweenSmallestSizes(size, smallest, second float64) bool {
	return size > smallest+cycleBoundaryTolerance && size < second-cycleBoundaryTolerance
}

// adjacentAxisSize ports the private adjacentAxisSize: how far a neighbor's
// far edge would extend from the focused window's moved edge, after the gap,
// clamped to zero.
func adjacentAxisSize(cfg GeometryConfig, frame, focused Rect, movedEdge MovedEdge) float64 {
	gap := cfg.GapSize
	switch movedEdge {
	case edgeRight:
		return math.Max(0, frame.MaxX()-(focused.MaxX()+gap))
	case edgeLeft:
		return math.Max(0, (focused.MinX()-gap)-frame.MinX())
	case edgeTop:
		return math.Max(0, frame.MaxY()-(focused.MaxY()+gap))
	default:
		return math.Max(0, (focused.MinY()-gap)-frame.MinY())
	}
}

// framesMatch ports the private framesMatch: the frames agree within the
// tolerance on every edge and size.
func framesMatch(lhs, rhs Rect, tolerance float64) bool {
	return !framesDiffer(lhs, rhs, tolerance)
}

// observedFrameMatchesNonConfiguredCycleTarget ports the private function of
// the same name. The observed size matches a cycle size that differs from the
// configured size.
func observedFrameMatchesNonConfiguredCycleTarget(cfg GeometryConfig, action string, observed, screen Rect, axis int, configuredSize, tolerance float64) bool {
	observedSize := frameAxisSize(observed, axis)
	for _, targetSize := range cycleTargetSizes(cfg, action, screen, axis) {
		if math.Abs(targetSize-observedSize) <= tolerance && math.Abs(targetSize-configuredSize) > tolerance {
			return true
		}
	}
	return false
}

// observedFrameMatchesCycleTarget ports the private function of the same name.
// The observed size matches any cycle size.
func observedFrameMatchesCycleTarget(cfg GeometryConfig, action string, observed, screen Rect, axis int, tolerance float64) bool {
	observedSize := frameAxisSize(observed, axis)
	for _, size := range cycleTargetSizes(cfg, action, screen, axis) {
		if math.Abs(size-observedSize) <= tolerance {
			return true
		}
	}
	return false
}

// adjacentSmallerCycleTargetContainsWindow ports the private function of the
// same name. A neighbor on the moved edge is narrower than the configured size
// and matches a cycle size of the adjacent action, which means the observed
// window is not a cleanup source: the neighbor already occupies the space.
func adjacentSmallerCycleTargetContainsWindow(cfg GeometryConfig, candidates []Candidate, observed Rect, action string, screen Rect, axis int, movedEdge MovedEdge, configuredSize, tolerance float64) bool {
	adjacentAction, ok := AdjacentCycleAction(action, movedEdge)
	if !ok {
		return false
	}
	adjacentSizes := cycleTargetSizes(cfg, adjacentAction, screen, axis)
	sizeTolerance := math.Max(4, tolerance)

	for _, candidate := range candidates {
		frame := candidate.Frame
		if !frameIsAdjacentToCleanupSource(cfg, frame, observed, movedEdge, axis, tolerance) {
			continue
		}
		currentSize := frameAxisSize(frame, axis)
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

// LookAheadRequest is the input of CycleLookAheadTargetForMinimumRestrictedAdjacent:
// the focused frames before and after the requested move, the screen, the
// candidates, and the edge and tolerance of the move.
type LookAheadRequest struct {
	Config                GeometryConfig
	Action                string
	OldFocused, Requested Rect
	Screen                Rect
	Candidates            []Candidate
	Axis                  int
	MovedEdge             MovedEdge
	Tolerance             float64
}

// CycleLookAheadTargetForMinimumRestrictedAdjacent ports the function of the
// same name. A neighbor between the smallest and second-smallest cycle sizes is
// often already minimum-constrained. Expanding into that band would spend a
// repeat as a no-op, so the target skips ahead to the next cycle size that
// differs from the old frame.
func CycleLookAheadTargetForMinimumRestrictedAdjacent(req LookAheadRequest) (CycleLookAheadTarget, bool) {
	cfg, action, oldFocused, requested, screen := req.Config, req.Action, req.OldFocused, req.Requested, req.Screen
	candidates, axis, movedEdge, tolerance := req.Candidates, req.Axis, req.MovedEdge, req.Tolerance
	if !FocusedWindowIsExpanding(oldFocused, requested, axis) {
		return CycleLookAheadTarget{}, false
	}
	adjacentAction, ok := AdjacentCycleAction(action, movedEdge)
	if !ok {
		return CycleLookAheadTarget{}, false
	}

	targetFrames := cycleTargetFrames(cfg, action, screen, axis)
	if len(targetFrames) <= 1 {
		return CycleLookAheadTarget{}, false
	}
	requestedIndex := -1
	for i, target := range targetFrames {
		if framesMatch(target.gappedFrame, requested, 1) {
			requestedIndex = i
			break
		}
	}
	if requestedIndex < 0 {
		return CycleLookAheadTarget{}, false
	}

	minimumCycleSize, secondMinimumCycleSize, ok := smallestCycleSizes(cfg, adjacentAction, screen, axis)
	if !ok {
		return CycleLookAheadTarget{}, false
	}
	sizeTolerance := math.Max(4, tolerance)

	var restrictedAdjacent *Candidate
	for i := range candidates {
		candidate := candidates[i]
		frame := candidate.Frame
		if !frameIsAdjacentToCleanupSource(cfg, frame, oldFocused, movedEdge, axis, tolerance) {
			continue
		}
		currentSize := frameAxisSize(frame, axis)
		proposedSize := adjacentAxisSize(cfg, frame, requested, movedEdge)
		if betweenSmallestSizes(currentSize, minimumCycleSize, secondMinimumCycleSize) &&
			proposedSize < currentSize-sizeTolerance {
			restrictedAdjacent = &candidate
			break
		}
	}
	if restrictedAdjacent == nil {
		return CycleLookAheadTarget{}, false
	}

	nextIndex := (requestedIndex + 1) % len(targetFrames)
	for range targetFrames {
		target := targetFrames[nextIndex]
		if !framesMatch(target.gappedFrame, oldFocused, sizeTolerance) {
			return CycleLookAheadTarget{
				RawFrame:             target.rawFrame,
				GappedFrame:          target.gappedFrame,
				SkippedFraction:      targetFrames[requestedIndex].fraction,
				TargetFraction:       target.fraction,
				RestrictedAdjacentID: restrictedAdjacent.ID,
			}, true
		}
		nextIndex = (nextIndex + 1) % len(targetFrames)
	}
	return CycleLookAheadTarget{}, false
}
