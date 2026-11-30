package main

import (
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"math"
)

// todoWidthUnit is upstream's TodoSidebarWidthUnit. The raw values match
// upstream: todoWidthPixels (1, the default) and todoWidthPercent (2).
type todoWidthUnit int

const (
	todoWidthPixels  todoWidthUnit = 1
	todoWidthPercent todoWidthUnit = 2
)

const (
	// todoFractionLimit is the largest width that upstream reads as a fraction
	// of the visible width.
	todoFractionLimit = 1
	// todoPercentScale is the number of percent in a whole visible width.
	todoPercentScale = 100
	// todoFractionPerPercent is one percent as a fraction of the visible width.
	todoFractionPerPercent = 0.01
)

// todoSide is upstream's TodoSidebarSide. The type and its raw values live in
// internal/snaparea, which the snap-area model reads; these names are the
// main-package spelling of the same values.
type todoSide = snaparea.TodoSide

const (
	todoSideRight = snaparea.TodoSideRight
	todoSideLeft  = snaparea.TodoSideLeft
)

// The planners below mirror TodoManager.swift and ScreenDetection.swift. They
// use this repo's top-left, y-down coordinates, where upstream uses AppKit's
// bottom-left origin. Only the horizontal geometry matters for the sidebar, and
// x is the same in both systems. The vertical insets applied by applyWindowGaps
// are symmetric, so the flip does not change any result.

// todoSidebarWidthFor mirrors TodoManager.getSidebarWidth. A width greater than
// zero and at most one is a fraction of the visible width. Otherwise a percent
// width is converted to pixels, and any other width is taken as pixels.
func todoSidebarWidthFor(width float64, unit todoWidthUnit, visibleWidth float64) float64 {
	if width > 0 && width <= todoFractionLimit {
		return width * visibleWidth
	}
	if unit == todoWidthPercent {
		return todoConvertWidth(width, todoWidthPixels, visibleWidth)
	}
	return width
}

// todoConvertWidth mirrors TodoManager.convert. The result is rounded to whole
// units; math.Round rounds halves away from zero, as Swift's .rounded() does.
func todoConvertWidth(width float64, toUnit todoWidthUnit, visibleWidth float64) float64 {
	if toUnit == todoWidthPixels {
		return math.Round((width * todoFractionPerPercent) * visibleWidth)
	}
	return math.Round((width / visibleWidth) * todoPercentScale)
}

// todoReservedVisible mirrors the Todo block of ScreenDetection's
// adjustedVisibleFrame. The sidebar's width is removed from the visible frame,
// and on the left side the frame also starts after the sidebar.
func todoReservedVisible(visible Rect, sidebarWidth float64, side todoSide) Rect {
	r := visible
	r.Width -= sidebarWidth
	if side == todoSideLeft {
		r.X += sidebarWidth
	}
	return r
}

// todoWindowTarget mirrors the rectangle moveTodoWindow places the Todo window
// in: a full-height strip of sidebarWidth at the side's edge of the visible
// frame that ignores the sidebar. With a positive gap, gaps apply on both axes,
// and the inner edge is shared with the other windows, so it receives half a gap.
func todoWindowTarget(visibleIgnoringTodo Rect, sidebarWidth float64, side todoSide, gapSize float64) Rect {
	rect := visibleIgnoringTodo
	if side == todoSideRight {
		rect.X = visibleIgnoringTodo.EndX() - sidebarWidth
	}
	rect.Width = sidebarWidth
	if gapSize > 0 {
		shared := gapEdges{Left: side == todoSideRight, Right: side == todoSideLeft}
		rect = applyWindowGaps(rect, gapAxes{horizontal: true, vertical: true}, shared, gapSize, false)
	}
	return rect
}

// todoShiftOffSidebar mirrors TodoManager's shiftWindowOffSidebar for one
// window that may overlap the sidebar. reservedVisible is the visible frame
// with the sidebar removed, as adjustedVisibleFrame returns it. The window is
// shifted off the sidebar and, if it is still too wide, scaled down. It returns
// ok=false when upstream would not set a frame, which is when the window does
// not overlap the sidebar's side. A negative gap is used as given, as upstream does.
func todoShiftOffSidebar(frame, reservedVisible Rect, side todoSide, gapSize float64) (Rect, bool) {
	half := gapSize / 2
	minX := reservedVisible.X + half
	maxX := reservedVisible.EndX() - half
	rect := frame

	if side == todoSideLeft && rect.X < minX {
		// Shift it to the right.
		rect.X = math.Min(maxX-rect.Width, minX)
		// If it is still too wide, scale it down.
		if rect.X < minX {
			diff := minX - rect.X
			rect.X += diff
			rect.Width -= diff
		}
		return rect, true
	}
	if side == todoSideRight && rect.EndX() > maxX {
		// Shift it to the left.
		rect.X = math.Min(rect.X, math.Max(minX, maxX-rect.Width))
		// If it is still too wide, scale it down.
		if rect.EndX() > maxX {
			rect.Width -= rect.EndX() - maxX
		}
		return rect, true
	}
	return frame, false
}

// todoKeepOnScreen mirrors TodoManager's keepOnScreen (upstream issue #1307). An
// application can refuse the sidebar size, most often when its minimum width is
// wider than the strip, which leaves a right-side window reaching past the
// screen's edge. achieved is the frame the application kept, zone is the strip
// the reflow asked for, and visible is the usable frame that ignores the
// sidebar. It returns the corrected frame and true when the window must move.
// The size is never changed. A wider window is aligned with the outer edge of
// its zone, which is the right edge on the right side and the left edge on the
// left side. The frame is then clamped into visible, and the leading edges stay
// on screen even when the window is wider than visible. It returns false when
// the size fits within edgeAlignmentTolerance or the origin needs no change.
func todoKeepOnScreen(achieved, zone, visible Rect, isRight bool, gapSize float64) (Rect, bool) {
	tol := edgeAlignmentTolerance
	if !(achieved.Width > zone.Width+tol || achieved.Height > zone.Height+tol) {
		return achieved, false
	}
	corrected := achieved
	if achieved.Width > zone.Width+tol {
		if isRight {
			corrected.X = zone.EndX() - achieved.Width
		} else {
			corrected.X = zone.X
		}
	}
	corrected = clampFrameToBounds(corrected, visible, gapSize)
	// clampFrameToBounds favours the far edge of a window that cannot fit. Keep
	// the leading edges, where the title bar is, on screen instead.
	corrected.X = math.Max(corrected.X, visible.X)
	corrected.Y = math.Max(corrected.Y, visible.Y)
	if corrected.X == achieved.X && corrected.Y == achieved.Y {
		return achieved, false
	}
	return corrected, true
}
