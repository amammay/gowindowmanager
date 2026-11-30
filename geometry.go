package main

import "github.com/amammay/gowindowmanager/internal/geometry"

// Rect primitives shared by the placement calculations. Coordinates are
// top-left origin points, as the Accessibility API reports them. The action
// catalogue is in geometry_actions.go, display selection and transfer in
// geometry_displays.go, placement dispatch in geometry_placement.go, the
// size-change actions in geometry_resize.go and the fixed-shape calculations in
// geometry_shapes.go.

// Rect is the shared rectangle from internal/geometry as a local defined type,
// so the positional literals used throughout the package stay local and vet's
// composite-literal check does not apply to them. The methods below delegate to
// internal/geometry and add no logic; they are the permanent boundary between
// this package and the pure geometry package. Conversions to geometry.Rect are
// needed only where a value crosses into another internal package.
type Rect geometry.Rect

func (r Rect) EndX() float64               { return geometry.Rect(r).EndX() }
func (r Rect) EndY() float64               { return geometry.Rect(r).EndY() }
func (r Rect) Area() float64               { return geometry.Rect(r).Area() }
func (r Rect) OverlapArea(o Rect) float64  { return geometry.Rect(r).OverlapArea(geometry.Rect(o)) }
func (r Rect) IsNull() bool                { return geometry.Rect(r).IsNull() }
func (r Rect) MinX() float64               { return geometry.Rect(r).MinX() }
func (r Rect) MaxX() float64               { return geometry.Rect(r).MaxX() }
func (r Rect) MinY() float64               { return geometry.Rect(r).MinY() }
func (r Rect) MaxY() float64               { return geometry.Rect(r).MaxY() }
func (r Rect) Standardized() Rect          { return Rect(geometry.Rect(r).Standardized()) }
func (r Rect) Intersection(o Rect) Rect    { return Rect(geometry.Rect(r).Intersection(geometry.Rect(o))) }
func (r Rect) Intersects(o Rect) bool      { return geometry.Rect(r).Intersects(geometry.Rect(o)) }
func (r Rect) InsetBy(dx, dy float64) Rect { return Rect(geometry.Rect(r).InsetBy(dx, dy)) }
func (r Rect) Contains(o Rect) bool        { return geometry.Rect(r).Contains(geometry.Rect(o)) }
func (r Rect) IsFinite() bool              { return geometry.Rect(r).IsFinite() }
func (r Rect) IsEmpty() bool               { return geometry.Rect(r).IsEmpty() }
func (r Rect) IsValid() bool               { return geometry.Rect(r).IsValid() }
func (r Rect) ContainsPoint(p geometry.Point) bool {
	return geometry.Rect(r).ContainsPoint(p)
}
func (r Rect) SharedEdgeCount(o Rect) int { return geometry.Rect(r).SharedEdgeCount(geometry.Rect(o)) }
func (r Rect) SameOrigin(o Rect) bool     { return geometry.Rect(r).SameOrigin(geometry.Rect(o)) }
func (r Rect) SameSize(o Rect) bool       { return geometry.Rect(r).SameSize(geometry.Rect(o)) }
func (r Rect) FlipY(top float64) Rect     { return Rect(geometry.Rect(r).FlipY(top)) }
func (r Rect) Overlap(o Rect) (Rect, bool) {
	f, ok := geometry.Rect(r).Overlap(geometry.Rect(o))
	return Rect(f), ok
}

// Display is one screen. TopInset is the top safe-area inset in points, which
// is non-zero only for a display with a notch (and always zero where macOS
// does not report safe-area insets).
type Display struct {
	Frame, Visible Rect
	TopInset       float64
}

func clamp(v, lo, hi float64) float64 { return min(max(v, lo), hi) }

// orientationAxis is the long axis of f: 0 (width) for a landscape frame and 1
// (height) otherwise, including a square one.
func orientationAxis(f Rect) int {
	if f.Width > f.Height {
		return 0
	}
	return 1
}

// sideLength is the length of f along axis: its width for 0, its height for 1.
func sideLength(f Rect, axis int) float64 {
	if axis == 1 {
		return f.Height
	}
	return f.Width
}

// sizeWithin is w's size capped to f's on each axis.
func sizeWithin(w, f Rect) (width, height float64) {
	width, height = w.Width, w.Height
	if width > f.Width {
		width = f.Width
	}
	if height > f.Height {
		height = f.Height
	}
	return width, height
}
