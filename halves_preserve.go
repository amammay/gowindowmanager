package main

import "math"

// halvesPreserveTolerance is the slack, in points, when matching a window's
// position or extent against a docked half, quarter or cycle size.
const halvesPreserveTolerance = 10

// halvesPreserveCycle is the fixed size cycle used along the docked edge's axis
// when the action is repeated inside a quarter in a resizing repeat mode.
var halvesPreserveCycle = []float64{.5, 2.0 / 3, 1.0 / 3}

// halvesAxis describes where a window sits along one axis of the visible frame.
// When docked is true, start and size are the canonical docked extent, not the
// window's own numbers.
type halvesAxis struct {
	docked bool
	side   int // 0 = leading (left or top), 1 = trailing (right or bottom)
	start  float64
	size   float64
}

// halvesExtent returns the docked extent along one axis for a side and fraction.
func halvesExtent(boundsStart, boundsLength float64, side int, fraction float64) (float64, float64) {
	size := math.Floor(boundsLength * fraction)
	start := boundsStart
	if side == 1 {
		start = boundsStart + boundsLength - size
	}
	return start, size
}

func halvesMatches(start, size, wantStart, wantSize float64) bool {
	return math.Abs(start-wantStart) <= halvesPreserveTolerance && math.Abs(size-wantSize) <= halvesPreserveTolerance
}

// halvesAxisState classifies a window's start and size along one axis.
func halvesAxisState(windowStart, windowSize, boundsStart, boundsLength float64) halvesAxis {
	if boundsLength <= 0 {
		return halvesAxis{}
	}
	for side := 0; side <= 1; side++ {
		for _, fraction := range []float64{.5, 2.0 / 3, .5, 1.0 / 3, .25, .75} {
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
// Not implemented: gap-inset window recognition, custom split ratios and
// selectedCycleSizes; the fixed 1/2, 2/3, 1/3, 1/4 and 3/4 extents are used instead.
func halvesPreserveOtherAxisRect(window, visible Rect, action string, resizes bool) (Rect, string, bool) {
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

	horizontal := halvesAxisState(window.X, window.Width, visible.X, visible.Width)
	vertical := halvesAxisState(window.Y, window.Height, visible.Y, visible.Height)
	own, other := vertical, horizontal
	ownStart, ownLength := visible.Y, visible.Height
	if onHorizontal {
		own, other = horizontal, vertical
		ownStart, ownLength = visible.X, visible.Width
	}

	var newOwn halvesAxis
	switch {
	case !own.docked:
		if !other.docked {
			return Rect{}, "", false
		}
		start, size := halvesExtent(ownStart, ownLength, side, .5)
		newOwn = halvesAxis{docked: true, side: side, start: start, size: size}
	case own.side == side:
		if !other.docked {
			return Rect{}, "", false
		}
		newOwn = own
		if resizes {
			next := halvesPreserveCycle[0]
			for i, fraction := range halvesPreserveCycle {
				start, size := halvesExtent(ownStart, ownLength, side, fraction)
				if halvesMatches(start, size, own.start, own.size) {
					next = halvesPreserveCycle[(i+1)%len(halvesPreserveCycle)]
					break
				}
			}
			start, size := halvesExtent(ownStart, ownLength, side, next)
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
