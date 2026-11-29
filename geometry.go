package main

// Rect primitives shared by the placement calculations. Coordinates are
// top-left origin points, as the Accessibility API reports them. The action
// catalogue is in geometry_actions.go, display selection and transfer in
// geometry_displays.go, placement dispatch in geometry_placement.go, the
// size-change actions in geometry_resize.go and the fixed-shape calculations in
// geometry_shapes.go.

type Rect struct{ X, Y, Width, Height float64 }

// Display is one screen. TopInset is the top safe-area inset in points, which
// is non-zero only for a display with a notch (and always zero where macOS
// does not report safe-area insets).
type Display struct {
	Frame, Visible Rect
	TopInset       float64
}

func (r Rect) maxX() float64 { return r.X + r.Width }
func (r Rect) maxY() float64 { return r.Y + r.Height }
func (r Rect) area() float64 { return max(0, r.Width) * max(0, r.Height) }

func overlapArea(a, b Rect) float64 {
	w := min(a.maxX(), b.maxX()) - max(a.X, b.X)
	h := min(a.maxY(), b.maxY()) - max(a.Y, b.Y)
	if w <= 0 || h <= 0 {
		return 0
	}
	return w * h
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
