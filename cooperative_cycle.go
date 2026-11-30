package main

import (
	"github.com/amammay/gowindowmanager/internal/coop"
	"math"
)

// This file ports the repeated-cycle selection of upstream Rectangle's
// CooperativeCornerResize/CooperativeResizeCycle.swift, which
// RepeatedExecutionsCalculation.calculateRepeatedRect hands to while
// cooperative corner resize is on. With the setting off, repeatCycleStep
// keeps the stored-index advance of nextCycleSize, so behavior is unchanged.
//
// Upstream chooses the next size from the window's current frame rather than
// only from the repeat count. For half actions it advances from the count and
// skips any size the window already occupies. For corners, and for the
// center-half and directional moves that share the same calculation, it finds
// the size the current frame matches and advances past it; when no size
// matches it falls back to the count.
//
// The repo keeps the index of the size the previous repeat applied where
// upstream keeps a count. Advancing that index by one gives the same size as
// upstream's cycleIndex(forExecutionCount:) for every selection of sizes,
// including one without 1/2, so the stored index stays the counter that the
// next repeat uses.

// cycleHalfFraction is the fraction of the 1/2 cycle entry, the base size every
// cycle starts from.
const cycleHalfFraction = .5

// cycleFrameBaseTolerance is the least distance, in points, within which a window
// edge or span counts as matching a cycle frame. The tolerance grows with the gap
// by cycleFrameGapScale times the gap.
const (
	cycleFrameBaseTolerance = 4
	cycleFrameGapScale      = 2
)

// cycleSizeRect places the window at a cycle size with the given fraction.
type cycleSizeRect func(fraction float64) Rect

// cycleEnv gives a placement the split ratios of the display it lands on and
// tells it whether cooperative corner resize drives its repeated cycle.
type cycleEnv struct {
	split       func(Rect) sideSplit
	cooperative bool
}

// fixedSplit is a cycleEnv split that ignores the display.
func fixedSplit(r sideSplit) func(Rect) sideSplit {
	return func(Rect) sideSplit { return r }
}

// halfCycleRect places a half action at a cycle fraction. The 1/2 entry is the
// configured split, so a window cycled back to 1/2 gets the same half as the
// first placement.
func halfCycleRect(window, bounds Rect, action string, fraction float64, r sideSplit) Rect {
	if fraction == cycleHalfFraction {
		return halfSplitPlacement(window, bounds, action, r)
	}
	return halfCyclePlacement(window, bounds, action, fraction)
}

// cornerCycleTarget places a basic corner at a cycle fraction, with the same
// convention for 1/2 as halfCycleRect.
func cornerCycleTarget(window, bounds Rect, action string, fraction float64, axis int, r sideSplit) Rect {
	if fraction == cycleHalfFraction {
		return cornerSplitPlacement(window, bounds, action, r)
	}
	return cornerCycleAxisPlacementSplit(bounds, action, fraction, axis, r)
}

// cycleNextIndex is the index after last in an n-entry cycle. An invalid
// stored index restarts the cycle at its first entry, as nextCycleSize does.
func cycleNextIndex(last, n int) int {
	if last < 0 || last >= n {
		return 0
	}
	return (last + 1) % n
}

// cycleFrameMatch is the test CooperativeResizeCycle uses to find which cycle
// size a window already occupies. Other than an exact match, only the four
// basic corners match: they also match the gap-adjusted cycle frame, and a
// frame within a tolerance of the cycle frame's fixed edge and spans.
type cycleFrameMatch struct {
	action  string
	axis    int
	gapSize float64
	// gapped applies the action's gaps to a cycle frame; it is used only for corners.
	gapped func(Rect) Rect
}

func (m cycleFrameMatch) matches(current, cycle Rect) bool {
	if current == cycle {
		return true
	}
	if _, _, ok := cornerSides(m.action); !ok {
		return false
	}
	gapped := m.gapped(cycle)
	if current == gapped {
		return true
	}
	tolerance := math.Max(cycleFrameBaseTolerance, m.gapSize*cycleFrameGapScale+cycleFrameBaseTolerance)
	currentSize := axisLength(current, m.axis)
	if math.Abs(currentSize-axisLength(cycle, m.axis)) > tolerance &&
		math.Abs(currentSize-axisLength(gapped, m.axis)) > tolerance {
		return false
	}
	for _, expected := range []Rect{cycle, gapped} {
		if m.matchesFixedEdge(current, expected, tolerance) && matchesCycleSpan(current, expected, m.axis, tolerance) {
			return true
		}
	}
	return false
}

// matchesFixedEdge reports whether current keeps the edge that the corner's
// named side anchors on the expanding axis. The cycle grows away from that edge.
func (m cycleFrameMatch) matchesFixedEdge(current, expected Rect, tolerance float64) bool {
	xside, yside, _ := cornerSides(m.action)
	if m.axis == cornerCycleExpansionVertical {
		if yside == 0 {
			return math.Abs(current.Y-expected.Y) <= tolerance
		}
		return math.Abs(current.EndY()-expected.EndY()) <= tolerance
	}
	if xside == 0 {
		return math.Abs(current.X-expected.X) <= tolerance
	}
	return math.Abs(current.EndX()-expected.EndX()) <= tolerance
}

// matchesCycleSpan reports whether current spans the same extent as expected
// across the axis that does not expand.
func matchesCycleSpan(current, expected Rect, axis int, tolerance float64) bool {
	if axis == cornerCycleExpansionVertical {
		return math.Abs(current.X-expected.X) <= tolerance && math.Abs(current.EndX()-expected.EndX()) <= tolerance
	}
	return math.Abs(current.Y-expected.Y) <= tolerance && math.Abs(current.EndY()-expected.EndY()) <= tolerance
}

// axisLength is the window's extent along the cycle's expanding axis.
func axisLength(frame Rect, axis int) float64 {
	if axis == cornerCycleExpansionVertical {
		return frame.Height
	}
	return frame.Width
}

// cycleTable is the size cycle a repeated action steps through: the selected
// fractions in cycle order, the stored index of the size the previous repeat
// applied, and the rect each fraction makes from the frame being cycled.
type cycleTable struct {
	fractions []float64
	last      int
	sizeRect  cycleSizeRect
}

// repeatCycleRequest is one step of a repeated cycle action. current is the frame
// being cycled and bounds the visible frame the action places in. table is the
// size cycle, half selects a half action's rule, action names the action for
// corner matching, and gapped applies that action's gaps (nil for other actions).
type repeatCycleRequest struct {
	current, bounds Rect
	table           cycleTable
	half            bool
	action          string
	gapped          func(Rect) Rect
}

// cooperativeCycleStep ports CooperativeResizeCycle.nextRect for a repeated
// cycle action. It returns the fraction of the next cycle size and the index the
// history counter stores for it.
//
// last is the stored index of the size the previous repeat applied. fractions
// are in cycle order (cycleSizeFractions). A half action advances from last,
// skipping any size whose rect equals the current frame; if every size equals
// it, the result is the 1/2 base, as upstream's calculateFirstRect. Any other
// action takes the size after the first one that match matches, or the size
// after last when none does.
func cooperativeCycleStep(current Rect, table cycleTable, half bool, match cycleFrameMatch) (float64, int) {
	fractions, last, sizeRect := table.fractions, table.last, table.sizeRect
	base := firstCycleSizeIndex(fractions)
	n := len(fractions)
	if n == 0 {
		return cycleHalfFraction, base
	}
	if half {
		position := cycleNextIndex(last, n)
		for range fractions {
			if sizeRect(fractions[position]) != current {
				return fractions[position], position
			}
			position = (position + 1) % n
		}
		return cycleHalfFraction, base
	}
	for i, fraction := range fractions {
		if match.matches(current, sizeRect(fraction)) {
			next := (i + 1) % n
			return fractions[next], next
		}
	}
	next := cycleNextIndex(last, n)
	return fractions[next], next
}

// repeatCycleStep chooses the next cycle size of a repeated cycle action and
// reports whether a size was chosen. Without cooperative resize it is
// nextCycleSize on the stored index. With it, the window's current frame
// decides, as upstream's cooperative cycle does.
//
// The bounds' orientation, in corner mode, picks the axis corner frames match on.
func (s *actionSession) repeatCycleStep(req repeatCycleRequest) (float64, int, bool) {
	if !s.cooperativeCornerResize {
		return nextCycleSize(req.table.fractions, req.table.last)
	}
	match := cycleFrameMatch{action: req.action, axis: coop.CornerCycleAxisFor(s.cornerCycleExpansionAxis, coop.Rect(req.bounds)), gapSize: s.gapSize, gapped: req.gapped}
	fraction, next := cooperativeCycleStep(req.current, req.table, req.half, match)
	return fraction, next, true
}
