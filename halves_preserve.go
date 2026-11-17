package main

import "math"

// halvesPreserveTolerance is the slack, in points, when matching a window's
// position or extent against a docked half, quarter or cycle size.
const halvesPreserveTolerance = 10

// halvesPreserveCycle is the size cycle used along the docked edge's axis when
// the action is repeated inside a quarter in a resizing repeat mode. Its first
// entry is the side's base split fraction, then 2/3 and 1/3.
func halvesPreserveCycle(base float64) []float64 {
	return []float64{base, 2.0 / 3, 1.0 / 3}
}

// halvesAxis describes where a window sits along one axis of the visible frame.
// When docked is true, start and size are the canonical docked extent, not the
// window's own numbers.
type halvesAxis struct {
	docked bool
	side   int // 0 = leading (left or top), 1 = trailing (right or bottom)
	start  float64
	size   float64
}

// halvesPlace returns the docked start for a side and size along one axis.
func halvesPlace(boundsStart, boundsLength float64, side int, size float64) (float64, float64) {
	start := boundsStart
	if side == 1 {
		start = boundsStart + boundsLength - size
	}
	return start, size
}

// halvesExtent returns the docked extent along one axis for a side and fraction.
// It floors the cycled fractions as before; the base split uses halvesBaseExtent.
func halvesExtent(boundsStart, boundsLength float64, side int, fraction float64) (float64, float64) {
	return halvesPlace(boundsStart, boundsLength, side, math.Floor(boundsLength*fraction))
}

// halvesBaseExtent returns the docked extent for a side's base split fraction,
// using the same tolerance as the half placements.
func halvesBaseExtent(boundsStart, boundsLength float64, side int, fraction float64) (float64, float64) {
	return halvesPlace(boundsStart, boundsLength, side, splitExtent(boundsLength, fraction))
}

func halvesMatches(start, size, wantStart, wantSize float64) bool {
	return math.Abs(start-wantStart) <= halvesPreserveTolerance && math.Abs(size-wantSize) <= halvesPreserveTolerance
}

// halvesAxisState classifies a window's start and size along one axis. lead is
// the configured leading split fraction on that axis; its complement is also
// recognized, so a window tiled at the configured split is docked.
func halvesAxisState(windowStart, windowSize, boundsStart, boundsLength, lead float64) halvesAxis {
	if boundsLength <= 0 {
		return halvesAxis{}
	}
	fractions := []float64{.5, 2.0 / 3, .5, 1.0 / 3, .25, .75, lead, 1 - lead}
	for side := 0; side <= 1; side++ {
		for _, fraction := range fractions {
			candidateStart, candidateSize := halvesExtent(boundsStart, boundsLength, side, fraction)
			if candidateSize >= boundsLength-halvesPreserveTolerance {
				continue
			}
			if halvesMatches(windowStart, windowSize, candidateStart, candidateSize) {
				return halvesAxis{docked: true, side: side, start: candidateStart, size: candidateSize}
			}
		}
	}
	return halvesAxis{}
}

// halvesPreserveOtherAxisRect ports upstream HalvesPreserveOtherAxisSize.rect(for:)
// from Rectangle's WindowCalculation/HalvesPreserveOtherAxisSize.swift to top-left
// origin coordinates. A half action changes only its own axis: a window that spans
// that axis docks to the action's edge, a window docked to the opposite edge expands
// along the axis, and a window docked to the same edge inside a quarter cycles its
// size when the repeat mode resizes. It returns the target rect, the resulting
// action name and true, or false when the action must behave as it does without the
// feature (not a half action, no tiled axis, or a plain half repeated).
//
// The docked placement and the cycle along the own axis use the configured
// split ratios. Recognition uses the fixed 1/2, 2/3, 1/3, 1/4 and 3/4 extents
// plus the configured split and its complement.
//
// Not implemented: gap-inset window recognition and selectedCycleSizes
// progression in this path.
func halvesPreserveOtherAxisRect(window, visible Rect, action string, resizes bool) (Rect, string, bool) {
	return halvesPreserveOtherAxisRectSplit(window, visible, action, resizes, defaultSideSplit)
}

// halvesPreserveOtherAxisRectSplit is halvesPreserveOtherAxisRect with the
// configured split ratios.
func halvesPreserveOtherAxisRectSplit(window, visible Rect, action string, resizes bool, r sideSplit) (Rect, string, bool) {
	var onHorizontal bool
	var side int
	switch action {
	case "left-half":
		onHorizontal, side = true, 0
	case "right-half":
		onHorizontal, side = true, 1
	case "top-half":
		onHorizontal, side = false, 0
	case "bottom-half":
		onHorizontal, side = false, 1
	default:
		return Rect{}, "", false
	}
	if visible.Width <= 0 || visible.Height <= 0 {
		return Rect{}, "", false
	}

	horizontal := halvesAxisState(window.X, window.Width, visible.X, visible.Width, r.horizontal)
	vertical := halvesAxisState(window.Y, window.Height, visible.Y, visible.Height, r.vertical)
	own, other := vertical, horizontal
	ownStart, ownLength := visible.Y, visible.Height
	if onHorizontal {
		own, other = horizontal, vertical
		ownStart, ownLength = visible.X, visible.Width
	}
	base := r.fraction(onHorizontal, side)
	cycle := halvesPreserveCycle(base)
	// extent returns the docked extent of cycle entry i; entry 0 is the base split.
	extent := func(i int) (float64, float64) {
		if i == 0 {
			return halvesBaseExtent(ownStart, ownLength, side, base)
		}
		return halvesExtent(ownStart, ownLength, side, cycle[i])
	}

	var newOwn halvesAxis
	switch {
	case !own.docked:
		if !other.docked {
			return Rect{}, "", false
		}
		start, size := extent(0)
		newOwn = halvesAxis{docked: true, side: side, start: start, size: size}
	case own.side == side:
		if !other.docked {
			return Rect{}, "", false
		}
		newOwn = own
		if resizes {
			next := 0
			for i := range cycle {
				start, size := extent(i)
				if halvesMatches(start, size, own.start, own.size) {
					next = (i + 1) % len(cycle)
					break
				}
			}
			start, size := extent(next)
			newOwn = halvesAxis{docked: true, side: side, start: start, size: size}
		}
	default:
		newOwn = halvesAxis{}
	}

	if onHorizontal {
		horizontal = newOwn
	} else {
		vertical = newOwn
	}

	rect := visible
	if horizontal.docked {
		rect.X = horizontal.start
		rect.Width = horizontal.size
	}
	if vertical.docked {
		rect.Y = vertical.start
		rect.Height = vertical.size
	}
	return rect, halvesResultAction(horizontal, vertical), true
}

// halvesResultAction names the half, quarter or maximize action that produces the rect.
func halvesResultAction(horizontal, vertical halvesAxis) string {
	switch {
	case !horizontal.docked && !vertical.docked:
		return "maximize"
	case horizontal.docked && !vertical.docked:
		if horizontal.side == 0 {
			return "left-half"
		}
		return "right-half"
	case !horizontal.docked && vertical.docked:
		if vertical.side == 0 {
			return "top-half"
		}
		return "bottom-half"
	}
	if vertical.side == 0 {
		if horizontal.side == 0 {
			return "top-left"
		}
		return "top-right"
	}
	if horizontal.side == 0 {
		return "bottom-left"
	}
	return "bottom-right"
}
