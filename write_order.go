package main

import (
	"github.com/amammay/gowindowmanager/internal/coop"
	"math"
)

// immediateSizeFirst ports upstream ImmediateFrameOrder.sizeFirst from Rectangle's
// WindowMover/StandardWindowMover.swift to top-left origin coordinates. It reports
// whether an immediate write of target should resize the window before moving it.
//
// A window that crosses displays, or that is not inside bounds (grown by one point
// on each side), resizes first. Otherwise the order that leaves less of the frame
// outside bounds wins, and within one point of each other preferSizeFirst decides.
func immediateSizeFirst(current, target, bounds Rect, acrossScreens, preferSizeFirst bool) bool {
	grown := Rect{bounds.X - 1, bounds.Y - 1, bounds.Width + 2, bounds.Height + 2}
	if acrossScreens || !rectContainsRect(grown, current) {
		return true
	}
	resized := rectOverflow(bounds, Rect{current.X, current.Y, target.Width, target.Height})
	moved := rectOverflow(bounds, Rect{target.X, target.Y, current.Width, current.Height})
	if math.Abs(resized-moved) > 1 {
		return resized < moved
	}
	return preferSizeFirst
}

// rectContainsRect reports whether inner lies wholly inside outer, edges included.
func rectContainsRect(outer, inner Rect) bool {
	return inner.X >= outer.X && inner.Y >= outer.Y && inner.maxX() <= outer.maxX() && inner.maxY() <= outer.maxY()
}

// rectOverflow is how far frame sticks out of bounds, summed over the four sides.
func rectOverflow(bounds, frame Rect) float64 {
	return math.Max(0, bounds.X-frame.X) + math.Max(0, frame.maxX()-bounds.maxX()) +
		math.Max(0, bounds.Y-frame.Y) + math.Max(0, frame.maxY()-bounds.maxY())
}

// preferSizeFirstFor ports upstream StandardWindowMover.shouldAdjustSizeFirst. The
// corner actions that grow toward the expansion axis move first; every other
// action resizes first. action is the kebab-case action name.
func preferSizeFirstFor(action string, cornerCycleExpansionAxis int) bool {
	switch {
	case action == "top-right" && cornerCycleExpansionAxis == cornerCycleExpansionHorizontal,
		action == "bottom-right" && cornerCycleExpansionAxis == cornerCycleExpansionHorizontal,
		action == "bottom-left" && cornerCycleExpansionAxis == cornerCycleExpansionVertical,
		action == "bottom-right" && cornerCycleExpansionAxis == cornerCycleExpansionVertical:
		return false
	default:
		return true
	}
}

// immediateWriteSizeFirst chooses the write order for a single-window immediate
// write of target, where frame is the window's frame before the write. Bounds are
// the usable frame of the display target lands on, and the write crosses displays
// when the window's current display differs from that one.
func (s *actionSession) immediateWriteSizeFirst(action string, frame, target Rect, ds []Display, primary int) bool {
	if len(ds) == 0 {
		return true
	}
	targetDisplay := BestDisplay(target, ds, primary)
	currentDisplay := s.currentDisplay(frame, ds, primary)
	return immediateSizeFirst(frame, target, ds[targetDisplay].Visible, currentDisplay != targetDisplay,
		preferSizeFirstFor(action, coop.CornerCycleAxisFor(s.cornerCycleExpansionAxis, coop.Rect(ds[targetDisplay].Visible))))
}
