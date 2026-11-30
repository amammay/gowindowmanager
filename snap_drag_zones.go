package main

import "github.com/amammay/gowindowmanager/internal/geometry"

// resolve is the machine's zone lookup. It converts the flipped location and the
// display frames to Cocoa space and runs the zone resolver. Its area.Screen indexes
// the session's displays, in the same order.
func (c *snapDragController) resolve(loc snapPoint, prior *snapArea) *snapArea {
	ds, primary, ok := c.readDisplays()
	if !ok || len(ds) == 0 {
		return nil
	}
	s := c.session
	frames, top := snapScreenFrames(ds, primary)
	opts := c.opts
	opts.TodoActive = s.todoEnabled && s.todoModeOn && c.draggedTodo
	opts.TodoSide = s.todoSidebarSide
	return snapAreaContainingCursor(frames, snapFlippedToCocoa(loc, top), prior, opts)
}

// snapScreenFrames converts display frames from the flipped, top-left space to
// Cocoa's bottom-left space, and returns the flipped top edge that the conversion
// uses. The primary display is the one at the origin of Cocoa space, which
// rg_displays reports as NSScreen.screens[0]. Its flipped maxY is the top edge,
// so a Cocoa Y is top minus a flipped maxY. The frames keep the order of ds.
func snapScreenFrames(ds []Display, primary int) ([]snapFrame, float64) {
	if primary < 0 || primary >= len(ds) {
		primary = 0
	}
	top := ds[primary].Frame.maxY()
	frames := make([]snapFrame, len(ds))
	for i, d := range ds {
		f := d.Frame
		frames[i] = snapFrame{X: f.X, Y: top - f.maxY(), W: f.Width, H: f.Height}
	}
	return frames, top
}

// snapFlippedToCocoa converts a flipped point to Cocoa space, using the top edge
// from snapScreenFrames.
func snapFlippedToCocoa(p snapPoint, top float64) snapPoint {
	return snapPoint(geometry.Point(p).FlipY(top))
}
