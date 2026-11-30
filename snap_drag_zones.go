package main

import (
	"github.com/amammay/gowindowmanager/internal/geometry"
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"github.com/amammay/gowindowmanager/internal/snapdrag"
)

// resolve is the machine's zone lookup. It converts the flipped location and the
// display frames to Cocoa space and runs the zone resolver. Its area.Screen indexes
// the session's displays, in the same order.
func (c *snapDragController) resolve(loc snaparea.Point, prior *snaparea.Area) *snaparea.Area {
	ds, primary, ok := c.readDisplays()
	if !ok || len(ds) == 0 {
		return nil
	}
	s := c.session
	frames, top := snapScreenFrames(ds, primary)
	opts := c.opts
	opts.TodoActive = s.todoEnabled && s.todoModeOn && c.draggedTodo
	opts.TodoSide = s.todoSidebarSide
	return snaparea.ResolveAt(frames, snapFlippedToCocoa(loc, top), prior, opts)
}

// snapScreenFrames converts display frames from the flipped, top-left space to
// Cocoa's bottom-left space, and returns the flipped top edge that the conversion
// uses. The conversion is snapdrag.ScreenFramesToCocoa; this keeps the zone
// resolver's snaparea.Frame type. The frames keep the order of ds.
func snapScreenFrames(ds []Display, primary int) ([]snaparea.Frame, float64) {
	flipped := make([]geometry.Rect, len(ds))
	for i, d := range ds {
		flipped[i] = geometry.Rect(d.Frame)
	}
	cocoa, top := snapdrag.ScreenFramesToCocoa(flipped, primary)
	frames := make([]snaparea.Frame, len(cocoa))
	for i, f := range cocoa {
		frames[i] = snaparea.Frame{X: f.X, Y: f.Y, W: f.Width, H: f.Height}
	}
	return frames, top
}

// snapFlippedToCocoa converts a flipped point to Cocoa space, using the top edge
// from snapScreenFrames.
func snapFlippedToCocoa(p snaparea.Point, top float64) snaparea.Point {
	return snaparea.Point(geometry.Point(p).FlipY(top))
}
