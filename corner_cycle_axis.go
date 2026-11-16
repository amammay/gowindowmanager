package main

import "math"

// Values of the cornerCycleExpansionAxis setting. They match Rectangle's
// CornerCycleExpansionAxis enum (WindowCalculation/CycleSize.swift).
const (
	cornerCycleExpansionHorizontal = 0
	cornerCycleExpansionVertical   = 1
)

// cornerCycleAxisPlacement ports upstream
// CornerCycleExpansionCalculation.calculateFractionalRect from Rectangle's
// WindowCalculation/RepeatedExecutionsCalculation.swift to top-left origin
// coordinates. With the horizontal axis the corner's width is the cycled
// fraction of the visible frame and its height stays at 1/2; with the vertical
// axis the height is the cycled fraction and the width stays at 1/2. The rect
// stays anchored to the named corner.
//
// Not implemented: custom split ratios, selectedCycleSizes and cooperative
// corner resize; callers pass the fixed 1/2, 2/3 and 1/3 fractions.
func cornerCycleAxisPlacement(bounds Rect, action string, fraction float64, axis int) Rect {
	if axis != cornerCycleExpansionVertical {
		return cornerCyclePlacement(bounds, action, fraction)
	}
	w := math.Floor(bounds.Width * .5)
	h := math.Floor(bounds.Height * fraction)
	x, y := bounds.X, bounds.Y
	if action == "top-right" || action == "bottom-right" {
		x = bounds.maxX() - w
	}
	if action == "bottom-left" || action == "bottom-right" {
		y = bounds.maxY() - h
	}
	return Rect{x, y, w, h}
}
