package main

import (
	"fmt"
	"math"
)

// MultiWindowLayout selects one of the initial, static multi-window layouts.
type MultiWindowLayout uint8

const (
	MultiWindowGrid MultiWindowLayout = iota + 1
	MultiWindowRows
	MultiWindowColumns
)

// PlanWindowFrames returns one target frame per input window, in input order.
// Grid uses Rectangle's tile-all shape (ceil(sqrt(n)) columns, then row-major
// placement); rows and columns create one full-width row or full-height column
// per window. Bounds are half-open geometric extents and may have negative
// origins. Gaps and minimum/fixed-size constraints are not applied here.
// For positive counts bounds must have finite, positive dimensions. Sub-point
// bounds are split fractionally; a zero count returns an empty plan.
func PlanWindowFrames(bounds Rect, count int, layout MultiWindowLayout) ([]Rect, error) {
	if count < 0 {
		return nil, fmt.Errorf("window count must not be negative")
	}
	if count == 0 {
		return []Rect{}, nil
	}
	if math.IsNaN(bounds.X) || math.IsInf(bounds.X, 0) || math.IsNaN(bounds.Y) || math.IsInf(bounds.Y, 0) || math.IsNaN(bounds.Width) || math.IsInf(bounds.Width, 0) || math.IsNaN(bounds.Height) || math.IsInf(bounds.Height, 0) || bounds.Width <= 0 || bounds.Height <= 0 {
		return nil, fmt.Errorf("tiling bounds must have finite positive dimensions")
	}

	columns, rows := 1, 1
	switch layout {
	case MultiWindowGrid:
		columns = int(math.Ceil(math.Sqrt(float64(count))))
		rows = (count + columns - 1) / columns
	case MultiWindowRows:
		rows = count
	case MultiWindowColumns:
		columns = count
	default:
		return nil, fmt.Errorf("unknown multi-window layout %d", layout)
	}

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
