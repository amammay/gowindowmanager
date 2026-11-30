package main

import (
	"github.com/amammay/gowindowmanager/internal/coop"
	"github.com/amammay/gowindowmanager/internal/geometry"
)

// Cooperative planner helpers. The Rect primitives and their CoreGraphics
// edge/null contracts are owned and tested by internal/geometry.

func coopNullRect() Rect { return Rect(geometry.NullRect()) }

// coopRectPtr is a pointer to the planner's copy of r, for the optional
// discovery frame of a plan.
func coopRectPtr(r Rect) *coop.Rect {
	c := coop.Rect(r)
	return &c
}

// coopSplit converts a screen's split ratios to the planner's Split.
func (r sideSplit) coopSplit() coop.Split {
	return coop.Split{Horizontal: r.horizontal, Vertical: r.vertical}
}
