package main

import (
	"math"
	"strings"
)

// The size-change actions: larger/smaller (ChangeSizeCalculation) and
// halve/double, with their shrink minimums and the visible-frame constraint.

const resizeStep = 30.0
const resizeWidthStep = 30.0
const edgeCurtain = 5.0
const defaultMinimumWindowFraction = 0.25

// minimumWindowFraction is Rectangle's minimumWindowFraction: a non-finite
// value or one outside [0, 1] selects 0.25.
func minimumWindowFraction(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1 {
		return defaultMinimumWindowFraction
	}
	return v
}

// atEdge reports whether a distance to an edge is within the tolerance tol.
func atEdge(gap, tol float64) bool { return math.Abs(gap) <= tol }

// resizePlacementWithSteps is Rectangle's ChangeSizeCalculation with
// configurable steps and the default 25% shrink minimum. sizeStep is used by
// larger, smaller, larger-height and smaller-height; widthStep is used by
// larger-width and smaller-width.
func resizePlacementWithSteps(w, bounds Rect, action string, sizeStep, widthStep float64) Rect {
	return resizePlacementWithMinimums(w, bounds, action, sizeStep, widthStep, defaultMinimumWindowFraction, defaultMinimumWindowFraction)
}

// resizePlacementWithMinimums is resizePlacementWithSteps with the shrink
// minimum given as width and height fractions of the visible bounds.
func resizePlacementWithMinimums(w, bounds Rect, action string, sizeStep, widthStep, minWidthFraction, minHeightFraction float64) Rect {
	return resizePlacementWithCurtain(w, bounds, action, sizeStep, widthStep, minWidthFraction, minHeightFraction, 0, true, false)
}

// resizePlacementWithCurtain is resizePlacementWithMinimums with Rectangle's
// curtainChangeSize and smallerShrinksMaximizedHeight preferences. When curtain
// is false no edge pinning is applied. Upstream computes in bottom-origin
// coordinates, where the origin moves by floor(offset/2); in this package's
// top-origin coordinates the top edge moves by ceil(offset/2) (the two agree for
// even offsets). When smallerShrinksMaximizedHeight is
// true, smaller skips the top/bottom edge curtain like smaller-height does.
//
// gap is the window gap, as upstream's ChangeSizeCalculation uses it: when it is
// positive, a window within gap points of an edge counts as against that edge,
// is pinned gap points inside it, and a window against all four edges is
// maximized. When gap is zero or negative (gaps off), the 5-point edge tolerance
// applies and pinning is flush to the edges. Upstream would apply a negative gap
// as a raw offset; here it is treated as 0.
func resizePlacementWithCurtain(w, bounds Rect, action string, sizeStep, widthStep, minWidthFraction, minHeightFraction, gap float64, curtain, smallerShrinksMaximizedHeight bool) Rect {
	g := max(0, gap)
	tol := edgeCurtain
	if g > 0 {
		tol = g
	}
	r := w
	widthOffset, heightOffset := 0.0, 0.0
	switch action {
	case "larger":
		widthOffset, heightOffset = sizeStep, sizeStep
	case "smaller":
		widthOffset, heightOffset = -sizeStep, -sizeStep
	case "larger-width":
		widthOffset = widthStep
	case "smaller-width":
		widthOffset = -widthStep
	case "larger-height":
		heightOffset = sizeStep
	case "smaller-height":
		heightOffset = -sizeStep
	}
	maximized := atEdge(w.X-bounds.X, tol) && atEdge(w.maxX()-bounds.maxX(), tol) && atEdge(w.Y-bounds.Y, tol) && atEdge(w.maxY()-bounds.maxY(), tol)
	if widthOffset < 0 && maximized && (action == "smaller" || action == "smaller-width") {
		r.Width = w.Width + widthOffset
		r.X = w.X - math.Floor(widthOffset/2)
	} else if widthOffset != 0 {
		r.Width = w.Width + widthOffset
		r.X = w.X - math.Floor(widthOffset/2)
		if curtain {
			left, right := atEdge(w.X-bounds.X, tol), atEdge(w.maxX()-bounds.maxX(), tol)
			if right {
				r.X = bounds.maxX() - r.Width - g
				if left {
					r.Width = max(1, bounds.Width-2*g)
				}
			}
			if left {
				r.X = bounds.X + g
			}
		}
		if r.Width >= bounds.Width {
			r.Width = bounds.Width
		}
	}
	if heightOffset < 0 && maximized && (action == "smaller" || action == "smaller-height") {
		r.Height = w.Height + heightOffset
		r.Y = w.Y - math.Ceil(heightOffset/2)
	} else if heightOffset != 0 {
		r.Height = w.Height + heightOffset
		r.Y = w.Y - math.Ceil(heightOffset/2)
		top, bottom := atEdge(w.Y-bounds.Y, tol), atEdge(w.maxY()-bounds.maxY(), tol)
		heightCurtain := curtain && action != "smaller-height" && !(smallerShrinksMaximizedHeight && action == "smaller")
		if heightCurtain && top {
			r.Y = bounds.Y + g
			if bottom {
				r.Height = max(1, bounds.Height-2*g)
			}
		}
		if heightCurtain && bottom {
			r.Y = bounds.maxY() - r.Height - g
		}
		if r.Height >= bounds.Height {
			r.Height = bounds.Height
			r.Y = w.Y
		}
	}
	if (action == "smaller" || action == "smaller-width" || action == "smaller-height") && resizeTooSmall(r, bounds, minWidthFraction, minHeightFraction) {
		return w
	}
	return constrainResize(r, bounds)
}

func resizePlacement(w, bounds Rect, action string) Rect {
	return resizePlacementWithSteps(w, bounds, action, resizeStep, resizeWidthStep)
}

// resizeTooSmall reports whether r is below the minimum width or height, each
// a fraction of bounds with a 1-point floor.
func resizeTooSmall(r, bounds Rect, minWidthFraction, minHeightFraction float64) bool {
	minW := max(1, math.Floor(bounds.Width*minWidthFraction))
	minH := max(1, math.Floor(bounds.Height*minHeightFraction))
	return r.Width < minW || r.Height < minH
}

// halfDoublePlacement is halfDoublePlacementWithMinimums with the default 25%
// shrink minimum.
func halfDoublePlacement(w, bounds Rect, action string) Rect {
	return halfDoublePlacementWithMinimums(w, bounds, action, defaultMinimumWindowFraction, defaultMinimumWindowFraction)
}

// halfDoublePlacementWithMinimums computes the halve-* and double-* actions. A
// halve that would fall below the given width or height fraction of bounds
// leaves w unchanged. double-* actions are never rejected.
func halfDoublePlacementWithMinimums(w, bounds Rect, action string, minWidthFraction, minHeightFraction float64) Rect {
	r := w
	switch action {
	case "halve-height-up":
		r.Height = w.Height * .5
		r.Y = w.Y
	case "halve-height-down":
		r.Height = w.Height * .5
		r.Y = w.Y + w.Height - r.Height
	case "halve-width-left":
		r.Width = w.Width * .5
		r.X = w.X
	case "halve-width-right":
		r.Width = w.Width * .5
		r.X = w.X + w.Width - r.Width
	case "double-height-up":
		r.Height = w.Height * 2
		r.Y = w.Y - w.Height
	case "double-height-down":
		r.Height = w.Height * 2
		r.Y = w.Y
	case "double-width-left":
		r.Width = w.Width * 2
		r.X = w.X - w.Width
	case "double-width-right":
		r.Width = w.Width * 2
		r.X = w.X
	}
	if strings.HasPrefix(action, "halve-") && resizeTooSmall(r, bounds, minWidthFraction, minHeightFraction) {
		return w
	}
	return constrainResize(r, bounds)
}

// Resize commands stay inside the selected visible frame in this prototype. When a
// doubled window cannot fit, its size is capped before its origin is clamped.
func constrainResize(r, bounds Rect) Rect {
	if r.Width > bounds.Width {
		r.Width = bounds.Width
	}
	if r.Height > bounds.Height {
		r.Height = bounds.Height
	}
	r.X = clamp(r.X, bounds.X, bounds.maxX()-r.Width)
	r.Y = clamp(r.Y, bounds.Y, bounds.maxY()-r.Height)
	return r
}
