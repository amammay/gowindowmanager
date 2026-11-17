package main

import (
	"fmt"
	"math"
)

// PlanWindowFrames returns one target frame per input window, in input order.
// The grid uses Rectangle's tile-all shape (ceil(sqrt(n)) columns and
// row-major placement). Bounds are half-open geometric extents and may have negative
// origins. Gaps and minimum/fixed-size constraints are not applied here.
// For positive counts bounds must have finite, positive dimensions. Sub-point
// bounds are split fractionally; a zero count returns an empty plan.
func PlanWindowFrames(bounds Rect, count int) ([]Rect, error) {
	if count < 0 {
		return nil, fmt.Errorf("window count must not be negative")
	}
	if count == 0 {
		return []Rect{}, nil
	}
	if math.IsNaN(bounds.X) || math.IsInf(bounds.X, 0) || math.IsNaN(bounds.Y) || math.IsInf(bounds.Y, 0) || math.IsNaN(bounds.Width) || math.IsInf(bounds.Width, 0) || math.IsNaN(bounds.Height) || math.IsInf(bounds.Height, 0) || bounds.Width <= 0 || bounds.Height <= 0 {
		return nil, fmt.Errorf("tiling bounds must have finite positive dimensions")
	}

	columns := int(math.Ceil(math.Sqrt(float64(count))))
	rows := (count + columns - 1) / columns

	frames := make([]Rect, count)
	for index := range frames {
		column, row := index%columns, index/columns
		x0 := bounds.X + bounds.Width*float64(column)/float64(columns)
		x1 := bounds.X + bounds.Width*float64(column+1)/float64(columns)
		y0 := bounds.Y + bounds.Height*float64(row)/float64(rows)
		y1 := bounds.Y + bounds.Height*float64(row+1)/float64(rows)
		frames[index] = Rect{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
	}
	return frames, nil
}

// PlanCascadeActiveAppFrames returns cascade targets in execution order. The
// input frames are in native enumeration order; the first input is rotated to
// the end, matching Rectangle's active-app stack policy. All targets use the
// first input's size, capped to fit within bounds after standard 30-point
// offsets. Offsets shrink uniformly when needed to keep every frame in bounds.
func PlanCascadeActiveAppFrames(bounds Rect, input []Rect, delta float64) ([]Rect, error) {
	if len(input) == 0 {
		return []Rect{}, nil
	}
	if !validPlanBounds(bounds) {
		return nil, fmt.Errorf("cascade bounds must have finite positive dimensions")
	}
	if math.IsNaN(delta) || math.IsInf(delta, 0) || delta < 0 {
		return nil, fmt.Errorf("cascade offset must be finite and nonnegative")
	}
	first := input[0]
	if math.IsNaN(first.X) || math.IsInf(first.X, 0) || math.IsNaN(first.Y) || math.IsInf(first.Y, 0) || math.IsNaN(first.Width) || math.IsInf(first.Width, 0) || math.IsNaN(first.Height) || math.IsInf(first.Height, 0) || first.Width <= 0 || first.Height <= 0 {
		return nil, fmt.Errorf("first cascade window must have a finite positive frame")
	}
	steps := float64(len(input) - 1)
	if steps > 0 {
		delta = math.Min(delta, math.Max(0, (bounds.Width-1)/steps))
		delta = math.Min(delta, math.Max(0, (bounds.Height-1)/steps))
	}
	width := math.Min(first.Width, bounds.Width-delta*steps)
	height := math.Min(first.Height, bounds.Height-delta*steps)
	right := first.X+first.Width/2 > bounds.X+bounds.Width/2
	bottom := first.Y+first.Height/2 > bounds.Y+bounds.Height/2
	frames := make([]Rect, len(input))
	for index := range frames {
		x := bounds.X + delta*float64(index)
		y := bounds.Y + delta*float64(index)
		if right {
			x = bounds.maxX() - width - delta*float64(index)
		}
		if bottom {
			y = bounds.maxY() - height - delta*float64(len(input)-1-index)
		}
		frames[index] = Rect{X: x, Y: y, Width: width, Height: height}
	}
	return frames, nil
}

// PlanCascadeAllFrames returns cascade-all targets, one per input window in the
// same order. Each window keeps its own size, and its origin is bounds' origin
// offset by delta*index on both axes, as upstream cascadeAllWindowsOnScreen.
// Unlike PlanCascadeActiveAppFrames, nothing is rotated, resized or clamped, so
// targets may extend past bounds when windows or offsets are large.
func PlanCascadeAllFrames(bounds Rect, input []Rect, delta float64) ([]Rect, error) {
	if len(input) == 0 {
		return []Rect{}, nil
	}
	if !validPlanBounds(bounds) {
		return nil, fmt.Errorf("cascade bounds must have finite positive dimensions")
	}
	if math.IsNaN(delta) || math.IsInf(delta, 0) || delta < 0 {
		return nil, fmt.Errorf("cascade offset must be finite and nonnegative")
	}
	for index, window := range input {
		if !finitePlanFrame(window) || window.Width <= 0 || window.Height <= 0 {
			return nil, fmt.Errorf("cascade window %d must have a finite positive frame", index+1)
		}
	}
	frames := make([]Rect, len(input))
	for index, window := range input {
		offset := delta * float64(index)
		frames[index] = Rect{X: bounds.X + offset, Y: bounds.Y + offset, Width: window.Width, Height: window.Height}
	}
	return frames, nil
}

// PlanReverseAllFrames returns reverse-all targets, one per input window in the
// same order. Each window keeps its size and Y origin, and its X is mirrored
// within bounds, as upstream ReverseAllManager:
// newX = bounds.maxX - (window.minX - bounds.minX) - window.width.
// Nothing is clamped, reordered or raised, so a window that extends past bounds
// mirrors to a position that extends past the opposite edge.
func PlanReverseAllFrames(bounds Rect, input []Rect) ([]Rect, error) {
	if len(input) == 0 {
		return []Rect{}, nil
	}
	if !validPlanBounds(bounds) {
		return nil, fmt.Errorf("reverse bounds must have finite positive dimensions")
	}
	for index, window := range input {
		if !finitePlanFrame(window) || window.Width <= 0 || window.Height <= 0 {
			return nil, fmt.Errorf("reverse window %d must have a finite positive frame", index+1)
		}
	}
	frames := make([]Rect, len(input))
	for index, window := range input {
		x := bounds.maxX() - (window.X - bounds.X) - window.Width
		frames[index] = Rect{X: x, Y: window.Y, Width: window.Width, Height: window.Height}
	}
	return frames, nil
}

func finitePlanFrame(r Rect) bool {
	return !math.IsNaN(r.X) && !math.IsInf(r.X, 0) && !math.IsNaN(r.Y) && !math.IsInf(r.Y, 0) && !math.IsNaN(r.Width) && !math.IsInf(r.Width, 0) && !math.IsNaN(r.Height) && !math.IsInf(r.Height, 0)
}

func validPlanBounds(bounds Rect) bool {
	return !math.IsNaN(bounds.X) && !math.IsInf(bounds.X, 0) && !math.IsNaN(bounds.Y) && !math.IsInf(bounds.Y, 0) && !math.IsNaN(bounds.Width) && !math.IsInf(bounds.Width, 0) && !math.IsNaN(bounds.Height) && !math.IsInf(bounds.Height, 0) && bounds.Width > 0 && bounds.Height > 0
}
