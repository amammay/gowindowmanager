package main

import "github.com/amammay/gowindowmanager/internal/stackbadge"

// Stack selection for the badge: which windows are stacked at a corner. It stays
// in main because the cascade clustering it needs is the stack cycle's, in
// stack_cycle_plan.go. The candidate box and the row geometry are in
// internal/stackbadge.

// stackBadgeStack returns the windows stacked at the corner, front to back. The
// candidates are the windows whose origin is within the candidate box around the
// corner, which is the gap plus the cascade range. The stack is the densest
// cascade cluster among them. With sameSizeOnly the stack holds only windows of
// the front window's size. It mirrors the candidate and stack steps of
// StackBadgeManager.query.
func stackBadgeStack(windows []stackbadge.Window, corner stackbadge.Point, cascadeRange, gap float64, sameSizeOnly bool) []stackbadge.Window {
	candidates := stackbadge.Candidates(windows, corner, cascadeRange, gap, stackCycleTolerance)
	frames := make([]Rect, len(candidates))
	for index, window := range candidates {
		frames[index] = Rect(window.Frame)
	}
	var indices []int
	if sameSizeOnly {
		indices = stackBadgeSameSizeIndices(frames, cascadeRange, stackCycleTolerance, stackSizeTolerance)
	} else {
		indices = stackBadgeDensestIndices(stackOrigins(frames), cascadeRange, stackCycleTolerance)
	}
	stacked := make([]stackbadge.Window, len(indices))
	for position, index := range indices {
		stacked[position] = candidates[index]
	}
	return stacked
}

// stackBadgeDensestIndices returns the indices of the densest cascade cluster
// among origins, the first anchor winning a tie. It mirrors
// StackBadgeGeometry.stackIndices.
func stackBadgeDensestIndices(origins []Point, cascadeRange, tolerance float64) []int {
	var best []int
	for _, anchor := range origins {
		cluster := stackClusterIndices(anchor, origins, cascadeRange, tolerance)
		if len(cluster) > len(best) {
			best = cluster
		}
	}
	return best
}

// stackBadgeSameSizeIndices returns the stack, among frames, of the densest
// cluster's front member, clustered only with frames of its size. It mirrors
// StackBadgeGeometry.sameSizeStackIndices.
func stackBadgeSameSizeIndices(frames []Rect, cascadeRange, tolerance, sizeTolerance float64) []int {
	hovered := stackBadgeDensestIndices(stackOrigins(frames), cascadeRange, tolerance)
	if len(hovered) == 0 {
		return nil
	}
	size := sizeTolerance
	anchor, ok := stackAnchor(hovered[0], frames, cascadeRange, tolerance, &size)
	if !ok {
		return nil
	}
	return stackMembers(anchor, frames, cascadeRange, tolerance, &size)
}
