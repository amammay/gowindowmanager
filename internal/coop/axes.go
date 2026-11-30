package coop

import "math"

// Edges, axes and intervals of the planner's y-up space.

// MovedEdge is CooperativeCornerResize.MovedEdge.
type MovedEdge int

const (
	edgeLeft MovedEdge = iota
	edgeRight
	edgeTop
	edgeBottom
)

// edgeCoordinate ports CooperativeCornerResize.edgeCoordinate. The top edge
// is maxY and the bottom edge is minY, in the upward-growing space described above.
func edgeCoordinate(frame Rect, edge MovedEdge) float64 {
	switch edge {
	case edgeLeft:
		return frame.MinX()
	case edgeRight:
		return frame.MaxX()
	case edgeTop:
		return frame.MaxY()
	default:
		return frame.MinY()
	}
}

// axisMin ports CooperativeCornerResize.axisMin.
func axisMin(frame Rect, axis int) float64 {
	if axis == ExpansionHorizontal {
		return frame.MinX()
	}
	return frame.MinY()
}

// axisMax ports CooperativeCornerResize.axisMax.
func axisMax(frame Rect, axis int) float64 {
	if axis == ExpansionHorizontal {
		return frame.MaxX()
	}
	return frame.MaxY()
}

// axisSize ports CooperativeCornerResize.axisSize.
func axisSize(size Size, axis int) float64 {
	if axis == ExpansionHorizontal {
		return size.Width
	}
	return size.Height
}

// axisSizeName ports CooperativeCornerResize.axisSizeName.
func axisSizeName(axis int) string {
	if axis == ExpansionHorizontal {
		return "width"
	}
	return "height"
}

// axisForEdge ports CooperativeCornerResize.axis(for:): left and right
// edges move along the horizontal axis, top and bottom along the vertical.
func axisForEdge(edge MovedEdge) int {
	switch edge {
	case edgeLeft, edgeRight:
		return ExpansionHorizontal
	default:
		return ExpansionVertical
	}
}

// perpendicularAxis ports CooperativeCornerResize.perpendicularAxis.
func perpendicularAxis(axis int) int {
	if axis == ExpansionHorizontal {
		return ExpansionVertical
	}
	return ExpansionHorizontal
}

// clamp ports CooperativeCornerResize.clamp. Unlike the package's clamp, it
// keeps upstream's behavior for an inverted range: a value below lo gives lo,
// and any other value gives hi.
func clamp(value, lo, hi float64) float64 {
	if lo > hi {
		if value < lo {
			return lo
		}
		return hi
	}
	return math.Min(math.Max(value, lo), hi)
}

// interval is a closed range on one axis, used for the interval helpers.
type interval struct{ lo, hi float64 }

// axisInterval is the frame's extent on axis.
func axisInterval(frame Rect, axis int) interval {
	return interval{axisMin(frame, axis), axisMax(frame, axis)}
}

// intervalOverlap ports CooperativeCornerResize.intervalOverlap.
func intervalOverlap(lhs, rhs interval) float64 {
	return math.Max(0, math.Min(lhs.hi, rhs.hi)-math.Max(lhs.lo, rhs.lo))
}
