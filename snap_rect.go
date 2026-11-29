package main

import (
	"math"
)

// CGRect operations on Rect that drag snapping uses.

// rectEdges returns CGRect's minX, maxX, minY and maxY, which normalize a
// negative size.
func rectEdges(r Rect) (minX, maxX, minY, maxY float64) {
	return math.Min(r.X, r.X+r.Width), math.Max(r.X, r.X+r.Width),
		math.Min(r.Y, r.Y+r.Height), math.Max(r.Y, r.Y+r.Height)
}

// rectFinite is false where CGRect would be infinite or NaN. Rect has no null
// state, so this is the closest check to CGRect.isNull.
func rectFinite(r Rect) bool {
	for _, v := range [4]float64{r.X, r.Y, r.Width, r.Height} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return true
}

// rectIsEmpty is CGRect.isEmpty: no positive width and height.
func rectIsEmpty(r Rect) bool { return r.Width <= 0 || r.Height <= 0 }

// animationRectValid is WindowAnimationGeometry.valid.
func animationRectValid(r Rect) bool {
	return rectFinite(r) && r.Width > 0 && r.Height > 0
}

// numSharedEdges is CGRect.numSharedEdges(withRect:): how many of the four
// edges are exactly equal.
func numSharedEdges(a, b Rect) int {
	aMinX, aMaxX, aMinY, aMaxY := rectEdges(a)
	bMinX, bMaxX, bMinY, bMaxY := rectEdges(b)
	n := 0
	if aMinX == bMinX {
		n++
	}
	if aMaxX == bMaxX {
		n++
	}
	if aMinY == bMinY {
		n++
	}
	if aMaxY == bMaxY {
		n++
	}
	return n
}

func sameSize(a, b Rect) bool { return a.Width == b.Width && a.Height == b.Height }

func sameOrigin(a, b Rect) bool { return a.X == b.X && a.Y == b.Y }

// intersectRects is CGRectIntersection with an emptiness test. ok is false
// when the overlap has no area.
func intersectRects(a, b Rect) (Rect, bool) {
	aMinX, aMaxX, aMinY, aMaxY := rectEdges(a)
	bMinX, bMaxX, bMinY, bMaxY := rectEdges(b)
	minX, maxX := math.Max(aMinX, bMinX), math.Min(aMaxX, bMaxX)
	minY, maxY := math.Max(aMinY, bMinY), math.Min(aMaxY, bMaxY)
	if maxX <= minX || maxY <= minY {
		return Rect{}, false
	}
	return Rect{X: minX, Y: minY, Width: maxX - minX, Height: maxY - minY}, true
}

// rectContainsPoint is CGRect.contains: the minimum edges are inside and the
// maximum edges are outside.
func rectContainsPoint(r Rect, p snapPoint) bool {
	minX, maxX, minY, maxY := rectEdges(r)
	return p.X >= minX && p.X < maxX && p.Y >= minY && p.Y < maxY
}
