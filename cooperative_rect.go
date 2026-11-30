package main

import "github.com/amammay/gowindowmanager/internal/geometry"

// Compatibility adapters for the cooperative planner. The implementations and
// CoreGraphics edge/null contracts are owned and tested by internal/geometry.

func (r Rect) isNull() bool                { return geometry.Rect(r).IsNull() }
func coopNullRect() Rect                   { return Rect(geometry.NullRect()) }
func (r Rect) stdMinX() float64            { return geometry.Rect(r).MinX() }
func (r Rect) stdMaxX() float64            { return geometry.Rect(r).MaxX() }
func (r Rect) stdMinY() float64            { return geometry.Rect(r).MinY() }
func (r Rect) stdMaxY() float64            { return geometry.Rect(r).MaxY() }
func (r Rect) intersects(o Rect) bool      { return geometry.Rect(r).Intersects(geometry.Rect(o)) }
func (r Rect) insetBy(dx, dy float64) Rect { return Rect(geometry.Rect(r).InsetBy(dx, dy)) }
func (r Rect) contains(o Rect) bool        { return geometry.Rect(r).Contains(geometry.Rect(o)) }
