package main

import "github.com/amammay/gowindowmanager/internal/geometry"

// Drag-snap adapters keep the resolver's coordinate-space types separate from
// the shared rectangle primitives. Implementations live in internal/geometry.

func rectEdges(r Rect) (minX, maxX, minY, maxY float64) {
	g := geometry.Rect(r)
	return g.MinX(), g.MaxX(), g.MinY(), g.MaxY()
}
func rectFinite(r Rect) bool         { return geometry.Rect(r).IsFinite() }
func rectIsEmpty(r Rect) bool        { return geometry.Rect(r).IsEmpty() }
func animationRectValid(r Rect) bool { return geometry.Rect(r).IsValid() }
func numSharedEdges(a, b Rect) int   { return geometry.Rect(a).SharedEdgeCount(geometry.Rect(b)) }
func sameSize(a, b Rect) bool        { return a.Width == b.Width && a.Height == b.Height }
func sameOrigin(a, b Rect) bool      { return a.X == b.X && a.Y == b.Y }
func intersectRects(a, b Rect) (Rect, bool) {
	frame, ok := geometry.Rect(a).Overlap(geometry.Rect(b))
	return Rect(frame), ok
}
func rectContainsPoint(r Rect, p snapPoint) bool {
	return geometry.Rect(r).ContainsPoint(geometry.Point(p))
}
