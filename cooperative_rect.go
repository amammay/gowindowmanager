package main

import (
	"math"
)

// CGRect semantics for Rect, as the cooperative planner and coordinator need them.

// isNull reports CGRectIsNull: an infinite origin with zero size, as
// CGRect.null.
func (r Rect) isNull() bool {
	return math.IsInf(r.X, 1) && math.IsInf(r.Y, 1) && r.Width == 0 && r.Height == 0
}

// coopNullRect is CGRect.null.
func coopNullRect() Rect { return Rect{X: math.Inf(1), Y: math.Inf(1)} }

// stdMinX is CGRect.minX: the smaller of origin.x and origin.x + width.
func (r Rect) stdMinX() float64 { return math.Min(r.X, r.X+r.Width) }

// stdMaxX is CGRect.maxX: the larger of origin.x and origin.x + width.
func (r Rect) stdMaxX() float64 { return math.Max(r.X, r.X+r.Width) }

// stdMinY is CGRect.minY.
func (r Rect) stdMinY() float64 { return math.Min(r.Y, r.Y+r.Height) }

// stdMaxY is CGRect.maxY.
func (r Rect) stdMaxY() float64 { return math.Max(r.Y, r.Y+r.Height) }

// standardized is CGRect.standardized: the same area with a positive size.
func (r Rect) standardized() Rect {
	return Rect{r.stdMinX(), r.stdMinY(), r.stdMaxX() - r.stdMinX(), r.stdMaxY() - r.stdMinY()}
}

// intersection is CGRectIntersection. It returns CGRect.null when either rect
// is null or when they share no area. Rects that only touch along an edge
// share no area, so they also give null, which makes intersects false.
func (r Rect) intersection(o Rect) Rect {
	if r.isNull() || o.isNull() {
		return coopNullRect()
	}
	x0 := math.Max(r.stdMinX(), o.stdMinX())
	x1 := math.Min(r.stdMaxX(), o.stdMaxX())
	y0 := math.Max(r.stdMinY(), o.stdMinY())
	y1 := math.Min(r.stdMaxY(), o.stdMaxY())
	// CoreGraphics returns a zero-width or zero-height rect for rects that
	// touch along an edge or at a corner, and null only when they are apart
	// (checked against CGRect on macOS).
	if x1 < x0 || y1 < y0 {
		return coopNullRect()
	}
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

// intersects is CGRect.intersects. Rects that only touch along an edge do not
// intersect, while a zero-width rect inside the other does (checked against
// CGRect on macOS).
func (r Rect) intersects(o Rect) bool {
	if r.isNull() || o.isNull() {
		return false
	}
	return !(r.stdMaxX() <= o.stdMinX() || o.stdMaxX() <= r.stdMinX() || r.stdMaxY() <= o.stdMinY() || o.stdMaxY() <= r.stdMinY())
}

// insetBy is CGRectInset on the standardized rect. A negative inset grows the
// rect. A null rect stays null.
func (r Rect) insetBy(dx, dy float64) Rect {
	if r.isNull() {
		return r
	}
	s := r.standardized()
	return Rect{s.X + dx, s.Y + dy, s.Width - 2*dx, s.Height - 2*dy}
}

// contains is CGRect.contains: true when o lies within r, edges included. A
// null rect on either side gives false.
func (r Rect) contains(o Rect) bool {
	if r.isNull() || o.isNull() {
		return false
	}
	return o.stdMinX() >= r.stdMinX() && o.stdMaxX() <= r.stdMaxX() &&
		o.stdMinY() >= r.stdMinY() && o.stdMaxY() <= r.stdMaxY()
}
