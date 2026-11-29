package main

import (
	"math"
)

// Edges, axes and intervals of the planner's y-up space.

// coopMovedEdge is CooperativeCornerResize.MovedEdge.
type coopMovedEdge int

const (
	coopEdgeLeft coopMovedEdge = iota
	coopEdgeRight
	coopEdgeTop
	coopEdgeBottom
)

// coopEdgeCoordinate ports CooperativeCornerResize.edgeCoordinate. The top edge
// is maxY and the bottom edge is minY, in the upward-growing space described above.
func coopEdgeCoordinate(frame Rect, edge coopMovedEdge) float64 {
	switch edge {
	case coopEdgeLeft:
		return frame.stdMinX()
	case coopEdgeRight:
		return frame.stdMaxX()
	case coopEdgeTop:
		return frame.stdMaxY()
	default:
		return frame.stdMinY()
	}
}

// coopAxisMin ports CooperativeCornerResize.axisMin.
func coopAxisMin(frame Rect, axis int) float64 {
	if axis == cornerCycleExpansionHorizontal {
		return frame.stdMinX()
	}
	return frame.stdMinY()
}

// coopAxisMax ports CooperativeCornerResize.axisMax.
func coopAxisMax(frame Rect, axis int) float64 {
	if axis == cornerCycleExpansionHorizontal {
		return frame.stdMaxX()
	}
	return frame.stdMaxY()
}

// coopAxisSize ports CooperativeCornerResize.axisSize.
func coopAxisSize(size coopSize, axis int) float64 {
	if axis == cornerCycleExpansionHorizontal {
		return size.Width
	}
	return size.Height
}

// coopAxisSizeName ports CooperativeCornerResize.axisSizeName.
func coopAxisSizeName(axis int) string {
	if axis == cornerCycleExpansionHorizontal {
		return "width"
	}
	return "height"
}

// coopAxisForEdge ports CooperativeCornerResize.axis(for:): left and right
// edges move along the horizontal axis, top and bottom along the vertical.
func coopAxisForEdge(edge coopMovedEdge) int {
	switch edge {
	case coopEdgeLeft, coopEdgeRight:
		return cornerCycleExpansionHorizontal
	default:
		return cornerCycleExpansionVertical
	}
}

// coopPerpendicularAxis ports CooperativeCornerResize.perpendicularAxis.
func coopPerpendicularAxis(axis int) int {
	if axis == cornerCycleExpansionHorizontal {
		return cornerCycleExpansionVertical
	}
	return cornerCycleExpansionHorizontal
}

// coopClamp ports CooperativeCornerResize.clamp. Unlike the package's clamp, it
// keeps upstream's behavior for an inverted range: a value below lo gives lo,
// and any other value gives hi.
func coopClamp(value, lo, hi float64) float64 {
	if lo > hi {
		if value < lo {
			return lo
		}
		return hi
	}
	return math.Min(math.Max(value, lo), hi)
}

// coopInterval is a closed range on one axis, used for the interval helpers.
type coopInterval struct{ lo, hi float64 }

// coopAxisInterval is the frame's extent on axis.
func coopAxisInterval(frame Rect, axis int) coopInterval {
	return coopInterval{coopAxisMin(frame, axis), coopAxisMax(frame, axis)}
}

// coopIntervalOverlap ports CooperativeCornerResize.intervalOverlap.
func coopIntervalOverlap(lhs, rhs coopInterval) float64 {
	return math.Max(0, math.Min(lhs.hi, rhs.hi)-math.Max(lhs.lo, rhs.lo))
}
