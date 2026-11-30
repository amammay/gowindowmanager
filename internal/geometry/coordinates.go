package geometry

// FlipY converts a rectangle between top-left, y-down and bottom-left, y-up
// coordinates. top is the top edge of the primary display in y-up space.
// It preserves the stored size and is its own inverse, subject to floating-point rounding.
func (r Rect) FlipY(top float64) Rect {
	return Rect{r.X, top - (r.Y + r.Height), r.Width, r.Height}
}

// FlipY converts a point between the same coordinate spaces as Rect.FlipY.
func (p Point) FlipY(top float64) Point { return Point{X: p.X, Y: top - p.Y} }
