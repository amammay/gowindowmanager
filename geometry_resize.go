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
	return resizePlacementWithCurtain(resizeRequest{
		Window: w, Bounds: bounds, Action: action,
		SizeStep: sizeStep, WidthStep: widthStep,
		MinWidthFraction: minWidthFraction, MinHeightFraction: minHeightFraction,
		Curtain: true,
	})
}

// resizeRequest is one resize calculation for resizePlacementWithCurtain.
type resizeRequest struct {
	Window, Bounds Rect
	Action         string
	// SizeStep changes both dimensions for larger/smaller and the height for
	// larger-height/smaller-height.
	SizeStep float64
	// WidthStep changes the width for larger-width/smaller-width.
	WidthStep float64
	// MinWidthFraction and MinHeightFraction are the shrink minimums, as
	// fractions of Bounds.
	MinWidthFraction, MinHeightFraction float64
	// Gap is the window gap; see resizePlacementWithCurtain.
	Gap float64
	// Curtain enables edge pinning.
	Curtain bool
	// SmallerShrinksMaximizedHeight makes smaller skip the top/bottom curtain
	// like smaller-height does.
	SmallerShrinksMaximizedHeight bool
}

// minimumResizeExtent is the smallest width or height a resize or shrink
// minimum produces, in points.
const minimumResizeExtent = 1.0

// resizePlacementWithCurtain is resizePlacementWithMinimums with Rectangle's
// curtainChangeSize and smallerShrinksMaximizedHeight preferences. When Curtain
// is false no edge pinning is applied. Upstream computes in bottom-origin
// coordinates, where the origin moves by floor(offset/2); in this package's
// top-origin coordinates the top edge moves by ceil(offset/2) (the two agree for
// even offsets). When SmallerShrinksMaximizedHeight is true, smaller skips the
// top/bottom edge curtain like smaller-height does.
//
// Gap is the window gap, as upstream's ChangeSizeCalculation uses it: when it is
// positive, a window within Gap points of an edge counts as against that edge,
// is pinned Gap points inside it, and a window against all four edges is
// maximized. When Gap is zero or negative (gaps off), the 5-point edge tolerance
// applies and pinning is flush to the edges. Upstream would apply a negative gap
// as a raw offset; here it is treated as 0.
//
// The width and height axes are computed independently (see resizeCalc), then
// the result is checked against the shrink minimums and clamped to the bounds.
func resizePlacementWithCurtain(q resizeRequest) Rect {
	c := newResizeCalc(q)
	widthOffset, heightOffset := resizeOffsets(q.Action, q.SizeStep, q.WidthStep)
	r := q.Window
	r.X, r.Width = c.widthAxis(widthOffset)
	r.Y, r.Height = c.heightAxis(heightOffset)
	if (q.Action == "smaller" || q.Action == "smaller-width" || q.Action == "smaller-height") && resizeTooSmall(r, q.Bounds, q.MinWidthFraction, q.MinHeightFraction) {
		return q.Window
	}
	return constrainResize(r, q.Bounds)
}

// resizeOffsets returns the width and height change of a resize action. larger
// and smaller change both dimensions by sizeStep; the width variants change the
// width by widthStep and the height variants change the height by sizeStep.
// Any other action changes neither.
func resizeOffsets(action string, sizeStep, widthStep float64) (widthOffset, heightOffset float64) {
	switch action {
	case "larger":
		return sizeStep, sizeStep
	case "smaller":
		return -sizeStep, -sizeStep
	case "larger-width":
		return widthStep, 0
	case "smaller-width":
		return -widthStep, 0
	case "larger-height":
		return 0, sizeStep
	case "smaller-height":
		return 0, -sizeStep
	}
	return 0, 0
}

// resizeCalc holds what the width and height steps of one resize share.
type resizeCalc struct {
	window, bounds Rect
	action         string
	gap            float64
	// tol is the edge tolerance: gap when gaps are on, else edgeCurtain.
	tol float64
	// curtain enables edge pinning.
	curtain bool
	// shrinkMaxHeight makes smaller skip the vertical curtain.
	shrinkMaxHeight bool
	// maximized reports whether the window is against all four edges.
	maximized bool
}

// newResizeCalc derives the edge tolerance and maximized state of q.
func newResizeCalc(q resizeRequest) resizeCalc {
	g := max(0, q.Gap)
	tol := edgeCurtain
	if g > 0 {
		tol = g
	}
	w, b := q.Window, q.Bounds
	return resizeCalc{
		window:          w,
		bounds:          b,
		action:          q.Action,
		gap:             g,
		tol:             tol,
		curtain:         q.Curtain,
		shrinkMaxHeight: q.SmallerShrinksMaximizedHeight,
		maximized:       atEdge(w.X-b.X, tol) && atEdge(w.maxX()-b.maxX(), tol) && atEdge(w.Y-b.Y, tol) && atEdge(w.maxY()-b.maxY(), tol),
	}
}

// widthAxis returns the new X and width for a width change of offset. Changes
// are centered by half the offset (floored, as upstream); a smaller or
// smaller-width of a maximized window keeps that position with no curtain. Other
// changes pin to a curtained edge and are capped at the bounds width.
func (c resizeCalc) widthAxis(offset float64) (x, width float64) {
	w, b, g := c.window, c.bounds, c.gap
	if offset < 0 && c.maximized && (c.action == "smaller" || c.action == "smaller-width") {
		return w.X - math.Floor(offset/2), w.Width + offset
	}
	if offset == 0 {
		return w.X, w.Width
	}
	x, width = w.X-math.Floor(offset/2), w.Width+offset
	if c.curtain {
		left, right := atEdge(w.X-b.X, c.tol), atEdge(w.maxX()-b.maxX(), c.tol)
		if right {
			x = b.maxX() - width - g
			if left {
				width = max(minimumResizeExtent, b.Width-2*g)
			}
		}
		if left {
			x = b.X + g
		}
	}
	if width >= b.Width {
		width = b.Width
	}
	return x, width
}

// heightAxis is widthAxis for the vertical axis. It centers by the ceiling of
// half the offset, since the top edge moves in top-origin coordinates, and it
// also pins to the top and bottom edges. A pinned-to-both-edges window takes the
// full height less the gaps. A height capped at the bounds height returns to the
// window's own Y.
func (c resizeCalc) heightAxis(offset float64) (y, height float64) {
	w, b, g := c.window, c.bounds, c.gap
	if offset < 0 && c.maximized && (c.action == "smaller" || c.action == "smaller-height") {
		return w.Y - math.Ceil(offset/2), w.Height + offset
	}
	if offset == 0 {
		return w.Y, w.Height
	}
	y, height = w.Y-math.Ceil(offset/2), w.Height+offset
	top, bottom := atEdge(w.Y-b.Y, c.tol), atEdge(w.maxY()-b.maxY(), c.tol)
	pin := c.curtain && c.action != "smaller-height" && !(c.shrinkMaxHeight && c.action == "smaller")
	if pin && top {
		y = b.Y + g
		if bottom {
			height = max(minimumResizeExtent, b.Height-2*g)
		}
	}
	if pin && bottom {
		y = b.maxY() - height - g
	}
	if height >= b.Height {
		height = b.Height
		y = w.Y
	}
	return y, height
}

func resizePlacement(w, bounds Rect, action string) Rect {
	return resizePlacementWithSteps(w, bounds, action, resizeStep, resizeWidthStep)
}

// resizeTooSmall reports whether r is below the minimum width or height, each
// a fraction of bounds with a 1-point floor.
func resizeTooSmall(r, bounds Rect, minWidthFraction, minHeightFraction float64) bool {
	minW := max(minimumResizeExtent, math.Floor(bounds.Width*minWidthFraction))
	minH := max(minimumResizeExtent, math.Floor(bounds.Height*minHeightFraction))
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
