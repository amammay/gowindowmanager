package main

import (
	"github.com/amammay/gowindowmanager/internal/coop"
	"github.com/amammay/gowindowmanager/internal/geometry"
)

// Compatibility adapters for the cooperative planner. The implementations and
// CoreGraphics edge/null contracts are owned and tested by internal/geometry.

func (r Rect) isNull() bool                { return geometry.Rect(r).IsNull() }
func coopNullRect() Rect                   { return Rect(geometry.NullRect()) }
func (r Rect) intersects(o Rect) bool      { return geometry.Rect(r).Intersects(geometry.Rect(o)) }
func (r Rect) insetBy(dx, dy float64) Rect { return Rect(geometry.Rect(r).InsetBy(dx, dy)) }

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
