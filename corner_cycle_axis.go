package main

import (
	"math"

	"github.com/amammay/gowindowmanager/internal/coop"
)

// Values of the cornerCycleExpansionAxis setting. They match Rectangle's
// CornerCycleExpansionMode enum (WindowCalculation/CycleSize.swift). The
// horizontal and vertical values are also the CornerCycleExpansionAxis an
// expansion runs along; display orientation is a mode only, resolved to an axis
// by cornerCycleAxisFor.
const (
	cornerCycleExpansionHorizontal         = coop.ExpansionHorizontal
	cornerCycleExpansionVertical           = coop.ExpansionVertical
	cornerCycleExpansionDisplayOrientation = coop.ExpansionDisplayOrientation
)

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
