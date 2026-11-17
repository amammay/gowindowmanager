package main

import "math"

// Split ratios port Rectangle's ActiveSideSplitRatios with cooperative corner
// resize off. horizontalSplitRatio gives the leading (left) side of the
// visible frame its share of the width, and the trailing (right) side the
// rest; verticalSplitRatio does the same for the top and bottom sides. The
// settings are percentages; sideSplit holds them as fractions.

// defaultSplitPercent is upstream's ActiveSideSplitRatios default, in percent.
const defaultSplitPercent = 50.0

// splitTolerance absorbs binary rounding before flooring, so the result
// yields 29 rather than 28 for 100 * 0.29, as upstream's floorDim does.
const splitTolerance = 0.0001

// sideSplit holds the leading-side fraction of the horizontal and vertical
// splits. Its zero value is not a valid split; see validSplitFraction.
type sideSplit struct{ horizontal, vertical float64 }

// defaultSideSplit is the even split used by the pure default placements.
var defaultSideSplit = sideSplit{horizontal: .5, vertical: .5}

// fraction returns the share of the frame for a side on the given axis. Side 0
// is the leading side (left or top) and side 1 the trailing side (right or
// bottom), whose share is the complement of the leading one.
func (r sideSplit) fraction(horizontalAxis bool, side int) float64 {
	lead := r.vertical
	if horizontalAxis {
		lead = r.horizontal
	}
	if side == 1 {
		return 1 - lead
	}
	return lead
}

// validSplitFraction maps a fraction outside (0, 1), including NaN, to one
// half. It lets a session built without settings, whose fields are zero, keep
// the even split.
func validSplitFraction(f float64) float64 {
	if math.IsNaN(f) || f <= 0 || f >= 1 {
		return .5
	}
	return f
}

// splitFractionFromPercent converts a validated horizontalSplitRatio or
// verticalSplitRatio into the session's fraction. The settings layer maps 0 to
// the default, so 0 here also yields one half.
func splitFractionFromPercent(percent float64) float64 {
	return validSplitFraction(percent / 100)
}

// splitExtent is upstream's floorDim applied to one dimension.
func splitExtent(length, fraction float64) float64 {
	return math.Floor(length*fraction + splitTolerance)
}

// trailingSide is 1 for a positive corner offset, which names the trailing side.
func trailingSide(offset int) int {
	if offset > 0 {
		return 1
	}
	return 0
}

// halfSplitRect places a half at the split ratio. Vertical halves use the
// height; horizontal halves use the width. The trailing side is right- or
// bottom-aligned to the frame.
func halfSplitRect(f Rect, side int, vertical bool, r sideSplit) Rect {
	if !vertical {
		w := splitExtent(f.Width, r.fraction(true, side))
		x := f.X
		if side == 1 {
			x = f.maxX() - w
		}
		return Rect{x, f.Y, w, f.Height}
	}
	h := splitExtent(f.Height, r.fraction(false, side))
	y := f.Y
	if side == 1 {
		y = f.maxY() - h
	}
	return Rect{f.X, y, f.Width, h}
}

// halfSideOf maps a half action to its side and axis.
func halfSideOf(action string) (side int, vertical, ok bool) {
	switch action {
	case "left-half":
		return 0, false, true
	case "right-half":
		return 1, false, true
	case "top-half":
		return 0, true, true
	case "bottom-half":
		return 1, true, true
	}
	return 0, false, false
}

// halfSplitPlacement is the base placement of a half action at the split
// ratio. It returns window unchanged for an action that is not a half.
func halfSplitPlacement(window, bounds Rect, action string, r sideSplit) Rect {
	side, vertical, ok := halfSideOf(action)
	if !ok {
		return window
	}
	return halfSplitRect(bounds, side, vertical, r)
}

// cornerSides returns the x and y sides of a basic corner action.
func cornerSides(action string) (xside, yside int, ok bool) {
	switch action {
	case "top-left":
		return 0, 0, true
	case "top-right":
		return 1, 0, true
	case "bottom-left":
		return 0, 1, true
	case "bottom-right":
		return 1, 1, true
	}
	return 0, 0, false
}

// cornerSplitRect places a basic corner: its width is the matching left or
// right share and its height the matching top or bottom share, anchored to the
// named corner.
func cornerSplitRect(f Rect, xside, yside int, r sideSplit) Rect {
	w := splitExtent(f.Width, r.fraction(true, xside))
	h := splitExtent(f.Height, r.fraction(false, yside))
	x, y := f.X, f.Y
	if xside == 1 {
		x = f.maxX() - w
	}
	if yside == 1 {
		y = f.maxY() - h
	}
	return Rect{x, y, w, h}
}

// cornerSplitPlacement is the base placement of a basic corner at the split
// ratio. It returns window unchanged for an action that is not a basic corner.
func cornerSplitPlacement(window, bounds Rect, action string, r sideSplit) Rect {
	xside, yside, ok := cornerSides(action)
	if !ok {
		return window
	}
	return cornerSplitRect(bounds, xside, yside, r)
}

// sideSplit returns the session's effective split fractions.
func (s *actionSession) sideSplit() sideSplit {
	return sideSplit{horizontal: validSplitFraction(s.horizontalSplit), vertical: validSplitFraction(s.verticalSplit)}
}
