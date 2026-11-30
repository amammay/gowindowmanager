package main

import (
	"math"
	"slices"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

// Overlap offset (upstream issue #12, cyclingOverlapOffset). A placement that
// would land exactly on another window is shifted diagonally, so the window it
// covers stays visible. This file ports OverlapOffsetGeometry and the position
// rule of WindowAction.overlapOffsetApplies. It is pure: the windows on screen
// are passed in, and history.go reads them from the window list.
//
// Upstream computes in AppKit's bottom-left space, where a positive y step moves
// a window up the screen. The functions below keep that convention: rects are
// flipped into it with flipOverlapRect, and the result is flipped back.

// overlapOffsetTolerance is the slack, in points, for rounding in window
// corners when deciding whether a window sits on another one. It is the literal
// tolerance upstream's cascadedRect defaults to.
const overlapOffsetTolerance = 4.0

// overlapMaxCascadeLimit is the most cascade steps upstream allows, whatever the
// setting says.
const overlapMaxCascadeLimit = 5

// overlapCoverageFraction is how much of the screen, in each dimension, a window
// must cover to count as screen-filling.
const overlapCoverageFraction = 0.9

// overlapWindowNative is the window list the overlap offset reads: the on-screen
// normal windows of the other applications, and the focused window's identifier.
// stackCycleNative satisfies it, so the listener and one-shot commands share the
// CoreGraphics enumeration with the stack cycle.
type overlapWindowNative interface {
	Windows() ([]stackCycleWindow, error)
	WindowID(w historyWindow) (stackWindowID, error)
}

// overlapWindow is one on-screen window the placement must avoid. Its frame is
// in the top-left space of Rect, as the window list reports it.
type overlapWindow struct {
	ID    stackWindowID
	Frame Rect
}

// flipOverlapRect converts a rect between the top-left space of Rect and
// AppKit's bottom-left space, given the height of the primary display. The
// conversion is its own inverse.
func flipOverlapRect(r Rect, primaryHeight float64) Rect {
	return Rect(geometry.Rect(r).FlipY(primaryHeight))
}

// overlapTopLeft returns the top-left corner of r in AppKit space, which is the
// point that identifies a window for overlap purposes.
func overlapTopLeft(r Rect) Point {
	return Point{X: r.X, Y: r.maxY()}
}

// overlapCoversScreen reports whether r is large enough to count as covering
// the screen. Such a window does not offset the other, non-maximized windows.
func overlapCoversScreen(r, screen Rect) bool {
	return r.Width > screen.Width*overlapCoverageFraction && r.Height > screen.Height*overlapCoverageFraction
}

// overlapIntersects reports whether a and b share an area, as CGRect's
// intersects does: rects that only touch along an edge do not intersect.
func overlapIntersects(a, b Rect) bool {
	return math.Max(a.X, b.X) < math.Min(a.maxX(), b.maxX()) &&
		math.Max(a.Y, b.Y) < math.Min(a.maxY(), b.maxY())
}

// overlapStep is how far r can shift on each axis without crossing the far edge
// of screen. An axis with no room gets zero, since shifting there would push the
// window flush against that edge.
func overlapStep(r, screen Rect, offset float64) Point {
	var step Point
	if r.maxX()+offset <= screen.maxX() {
		step.X = offset
	}
	if r.maxY()+offset <= screen.maxY() {
		step.Y = offset
	}
	return step
}

// overlapCanOffset reports whether r has room to shift at all. A window sized to
// the whole visible frame does not, so the caller can skip the window scan.
func overlapCanOffset(r, screen Rect, offset float64) bool {
	step := overlapStep(r, screen, offset)
	return step.X != 0 || step.Y != 0
}

// overlapCascadedRect shifts r clear of any occupied corner, up to maxCascade
// times, and returns it. It returns r unchanged when nothing occupies its corner
// or when it has nowhere left to go. occupied holds AppKit top-left corners.
func overlapCascadedRect(r Rect, occupied []Point, screen Rect, offset float64, maxCascade int, tolerance float64) Rect {
	if offset <= 0 {
		return r
	}
	candidate := r
	for i := 0; i < maxCascade; i++ {
		corner := overlapTopLeft(candidate)
		overlaps := slices.ContainsFunc(occupied, func(p Point) bool {
			return math.Abs(p.X-corner.X) < tolerance && math.Abs(p.Y-corner.Y) < tolerance
		})
		if !overlaps {
			break
		}
		step := overlapStep(candidate, screen, offset)
		if step.X == 0 && step.Y == 0 {
			break
		}
		candidate.X += step.X
		candidate.Y += step.Y
	}
	return candidate
}

// applyOverlapOffset ports OverlapOffsetGeometry.applyOverlapOffsetIfNeeded. rect
// is the placement, screen the visible frame it lands on, and windows the
// on-screen windows. hasWindowID is false when the focused window's identifier is
// unknown, which upstream treats as no offset. windowID is the focused window,
// which is never an obstacle to itself. primaryHeight is the height of the
// primary display, which the AppKit flip uses. offsetSize and maxCascade are the
// cyclingOverlapOffsetSize and cyclingOverlapMaxCascade settings; the cascade
// count is clamped to 1 through 5 as upstream clamps it.
func applyOverlapOffset(rect Rect, windowID stackWindowID, hasWindowID bool, screen Rect, windows []overlapWindow, primaryHeight, offsetSize float64, maxCascade int) Rect {
	if offsetSize <= 0 || !hasWindowID {
		return rect
	}
	screenA := flipOverlapRect(screen, primaryHeight)
	placed := flipOverlapRect(rect, primaryHeight)
	if !overlapCanOffset(placed, screenA, offsetSize) {
		return rect
	}
	cascade := min(overlapMaxCascadeLimit, max(1, maxCascade))
	placedCovers := overlapCoversScreen(placed, screenA)
	var occupied []Point
	for _, w := range windows {
		if w.ID == windowID {
			continue
		}
		frame := flipOverlapRect(w.Frame, primaryHeight)
		if !overlapIntersects(screenA, frame) {
			continue
		}
		// A maximized placement may land on a maximized window, but a window that
		// covers the screen does not push the other, non-maximized windows aside.
		if !placedCovers && overlapCoversScreen(frame, screenA) {
			continue
		}
		occupied = append(occupied, overlapTopLeft(frame))
	}
	shifted := overlapCascadedRect(placed, occupied, screenA, offsetSize, cascade, overlapOffsetTolerance)
	if shifted == placed {
		return rect
	}
	// The flip negates the y axis, so a y change in AppKit space is the opposite
	// change in top-left space. Only the deltas are applied, which keeps the
	// untouched coordinates exact.
	return Rect{
		X:      rect.X + (shifted.X - placed.X),
		Y:      rect.Y - (shifted.Y - placed.Y),
		Width:  rect.Width,
		Height: rect.Height,
	}
}

// overlapOffsetApplies ports WindowAction.overlapOffsetApplies, which is
// positionCycles || self == .maximize. Actions that do not cycle a position
// (the size steps, the display moves, the directional moves, tiling and the
// cascades, restore and the session-only actions) never offset. Maximize is the
// exception: it does not cycle, but two maximized windows still land on top of
// each other. Every other action is a placement that cycles, and offsets.
func overlapOffsetApplies(action string) bool {
	switch action {
	case "maximize":
		return true
	case "almost-maximize", "maximize-height",
		"larger", "smaller", "larger-width", "smaller-width", "larger-height", "smaller-height",
		"center", "center-prominently",
		"restore",
		"next-display", "previous-display",
		"display-one", "display-two", "display-three", "display-four", "display-five",
		"display-six", "display-seven", "display-eight", "display-nine",
		"move-left", "move-right", "move-up", "move-down",
		"double-height-up", "double-height-down", "double-width-left", "double-width-right",
		"halve-height-up", "halve-height-down", "halve-width-left", "halve-width-right",
		"reverse-all", "tile-all", "tile-rows", "tile-columns", "cascade-all", "cascade-active-app", "tile-active-app",
		"cycle-stacked-windows", "cycle-stacked-windows-backward",
		"left-todo", "right-todo",
		"specified":
		return false
	}
	return true
}
