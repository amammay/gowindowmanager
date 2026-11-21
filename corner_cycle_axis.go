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
// coordinates at the default even split. See cornerCycleAxisPlacementSplit.
//
// Callers pass the fraction from the selected cycle sizes; the cooperative
// cycle (cooperative_cycle.go) passes its own.
func cornerCycleAxisPlacement(bounds Rect, action string, fraction float64, axis int) Rect {
	return cornerCycleAxisPlacementSplit(bounds, action, fraction, axis, defaultSideSplit)
}

// cornerCycleAxisPlacementSplit ports upstream
// CornerCycleExpansionCalculation.calculateFractionalRect with the configured
// split ratios. With the horizontal axis the corner's width is the cycled
// fraction of the visible frame and its height stays at the corner's vertical
// split fraction; with the vertical axis the height is the cycled fraction and
// the width stays at the corner's horizontal split fraction. The rect stays
// anchored to the named corner. The cycled fraction is never the base half:
// callers use cornerSplitPlacement for the base size.
func cornerCycleAxisPlacementSplit(bounds Rect, action string, fraction float64, axis int, r sideSplit) Rect {
	xside, yside, _ := cornerSides(action)
	var w, h float64
	if axis != cornerCycleExpansionVertical {
		w = math.Floor(bounds.Width * fraction)
		h = splitExtent(bounds.Height, r.fraction(false, yside))
	} else {
		w = splitExtent(bounds.Width, r.fraction(true, xside))
		h = math.Floor(bounds.Height * fraction)
	}
	x, y := bounds.X, bounds.Y
	if xside == 1 {
		x = bounds.maxX() - w
	}
	if yside == 1 {
		y = bounds.maxY() - h
	}
	return Rect{x, y, w, h}
}
