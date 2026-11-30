// Package geometry provides window-independent rectangle and point primitives.
//
// Coordinates use logical points. Callers choose top-left, y-down Accessibility
// space or bottom-left, y-up Cocoa space; FlipY converts between them using the
// top edge of the primary display. The package applies no rounding or tolerances.
//
// EndX and EndY use stored origin plus size. MinX, MaxX, MinY and MaxY standardize
// negative dimensions. Intersection retains touching edges, while Overlap requires
// positive area. These distinctions preserve the callers' CoreGraphics contracts.
package geometry

import "math"

// Rect stores an origin and size without normalizing its dimensions.
type Rect struct{ X, Y, Width, Height float64 }

// Point is a position in the caller's coordinate space.
type Point struct{ X, Y float64 }

// EndX is the stored X origin plus width, without standardization.
func (r Rect) EndX() float64 { return r.X + r.Width }

// EndY is the stored Y origin plus height, without standardization.
func (r Rect) EndY() float64 { return r.Y + r.Height }

// Area is the product of the non-negative dimensions.
func (r Rect) Area() float64 { return max(0, r.Width) * max(0, r.Height) }

// OverlapArea uses stored origins and endpoints, without standardizing negative
// dimensions. Touching edges give zero.
func (a Rect) OverlapArea(b Rect) float64 {
	w := min(a.EndX(), b.EndX()) - max(a.X, b.X)
	h := min(a.EndY(), b.EndY()) - max(a.Y, b.Y)
	if w <= 0 || h <= 0 {
		return 0
	}
	return w * h
}

// IsNull reports CGRectIsNull: an infinite origin with zero size, as
// CGRect.null.
func (r Rect) IsNull() bool {
	return math.IsInf(r.X, 1) && math.IsInf(r.Y, 1) && r.Width == 0 && r.Height == 0
}

// NullRect is CGRect.null.
func NullRect() Rect { return Rect{X: math.Inf(1), Y: math.Inf(1)} }

// MinX is CGRect.minX: the smaller of origin.x and origin.x + width.
func (r Rect) MinX() float64 { return math.Min(r.X, r.X+r.Width) }

// MaxX is CGRect.maxX: the larger of origin.x and origin.x + width.
func (r Rect) MaxX() float64 { return math.Max(r.X, r.X+r.Width) }

// MinY is CGRect.minY.
func (r Rect) MinY() float64 { return math.Min(r.Y, r.Y+r.Height) }

// MaxY is CGRect.maxY.
func (r Rect) MaxY() float64 { return math.Max(r.Y, r.Y+r.Height) }

// Standardized describes the same area with non-negative dimensions.
func (r Rect) Standardized() Rect {
	return Rect{r.MinX(), r.MinY(), r.MaxX() - r.MinX(), r.MaxY() - r.MinY()}
}

// Intersection standardizes both rects and returns their shared region. Touching
// edges give a zero-width or zero-height rectangle. Disjoint or null inputs give null.
func (r Rect) Intersection(o Rect) Rect {
	if r.IsNull() || o.IsNull() {
		return NullRect()
	}
	x0 := math.Max(r.MinX(), o.MinX())
	x1 := math.Min(r.MaxX(), o.MaxX())
	y0 := math.Max(r.MinY(), o.MinY())
	y1 := math.Min(r.MaxY(), o.MaxY())
	// CoreGraphics returns a zero-width or zero-height rect for rects that
	// touch along an edge or at a corner, and null only when they are apart
	// (checked against CGRect on macOS).
	if x1 < x0 || y1 < y0 {
		return NullRect()
	}
	return Rect{x0, y0, x1 - x0, y1 - y0}
}

// Intersects is CGRect.intersects. Rects that only touch along an edge do not
// intersect, while a zero-width rect inside the other does (checked against
// CGRect on macOS).
func (r Rect) Intersects(o Rect) bool {
	if r.IsNull() || o.IsNull() {
		return false
	}
	return !(r.MaxX() <= o.MinX() || o.MaxX() <= r.MinX() || r.MaxY() <= o.MinY() || o.MaxY() <= r.MinY())
}

// InsetBy is CGRectInset on the standardized rect. A negative inset grows the
// rect. A null rect stays null.
func (r Rect) InsetBy(dx, dy float64) Rect {
	if r.IsNull() {
		return r
	}
	s := r.Standardized()
	return Rect{s.X + dx, s.Y + dy, s.Width - 2*dx, s.Height - 2*dy}
}

// Contains is CGRect.contains: true when o lies within r, edges included. A
// null rect on either side gives false.
func (r Rect) Contains(o Rect) bool {
	if r.IsNull() || o.IsNull() {
		return false
	}
	return o.MinX() >= r.MinX() && o.MaxX() <= r.MaxX() &&
		o.MinY() >= r.MinY() && o.MaxY() <= r.MaxY()
}

// IsFinite reports whether every component is finite.
func (r Rect) IsFinite() bool {
	for _, v := range [4]float64{r.X, r.Y, r.Width, r.Height} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

// IsEmpty reports a non-positive stored width or height. It does not check finiteness.
func (r Rect) IsEmpty() bool { return r.Width <= 0 || r.Height <= 0 }

// IsValid reports finite coordinates and strictly positive dimensions.
func (r Rect) IsValid() bool { return r.IsFinite() && r.Width > 0 && r.Height > 0 }

// ContainsPoint uses standardized edges, including minimum edges and excluding maximum edges.
func (r Rect) ContainsPoint(p Point) bool {
	return p.X >= r.MinX() && p.X < r.MaxX() && p.Y >= r.MinY() && p.Y < r.MaxY()
}

// SharedEdgeCount counts exactly equal standardized edges, with no tolerance.
func (r Rect) SharedEdgeCount(o Rect) int {
	n := 0
	if r.MinX() == o.MinX() {
		n++
	}
	if r.MaxX() == o.MaxX() {
		n++
	}
	if r.MinY() == o.MinY() {
		n++
	}
	if r.MaxY() == o.MaxY() {
		n++
	}
	return n
}

// Overlap returns the positive-area intersection of the standardized rectangles.
// An edge touch gives a zero rectangle and false, unlike Intersection.
func (r Rect) Overlap(o Rect) (Rect, bool) {
	x0, x1 := math.Max(r.MinX(), o.MinX()), math.Min(r.MaxX(), o.MaxX())
	y0, y1 := math.Max(r.MinY(), o.MinY()), math.Min(r.MaxY(), o.MaxY())
	if x1 <= x0 || y1 <= y0 {
		return Rect{}, false
	}
	return Rect{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}, true
}

// SameOrigin reports whether r and o have exactly equal origins, with no tolerance.
func (r Rect) SameOrigin(o Rect) bool { return r.X == o.X && r.Y == o.Y }

// SameSize reports whether r and o have exactly equal stored dimensions, with no tolerance.
func (r Rect) SameSize(o Rect) bool { return r.Width == o.Width && r.Height == o.Height }
