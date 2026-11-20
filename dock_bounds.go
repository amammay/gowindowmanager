package main

import "math"

// Dock-corrected visible frames (upstream issue #6, ScreenDetection.swift
// DockUtil). macOS can leave NSScreen.visibleFrame stale after the Dock moves,
// hides or changes edge (#467), so upstream corrects it from the Dock's live
// Accessibility list frame. The correction is fail-closed: a missing or
// implausible Dock frame leaves the reported visible frame alone, and only the
// Dock's own screen is adjusted to its inset.
//
// Rectangles here are in this project's top-left space (Y grows downward), so the
// screen's bottom edge is maxY, unlike upstream's screen-flipped CoreGraphics
// frames. The rules are otherwise the same.

const (
	// dockEdgeTolerance is how close to a screen edge the Dock's list must be for
	// that edge to be recognized, as upstream edgeTolerance.
	dockEdgeTolerance = 24.0
	// dockMinimumReliableInset is the inset below which a reported visible-frame
	// edge is treated as the Dock's sliver rather than a real reservation, as
	// upstream minimumReliableInset.
	dockMinimumReliableInset = 8.0
	// dockMaximumInsetRatio caps how much of a screen the Dock may claim; a larger
	// inset is implausible and leaves the reported frame alone, as upstream
	// maximumInsetRatio.
	dockMaximumInsetRatio = 0.33
)

// dockEdge is the screen edge the Dock sits on.
type dockEdge int

const (
	dockEdgeNone dockEdge = iota
	dockEdgeLeft
	dockEdgeRight
	dockEdgeBottom
)

// correctedDisplayVisible returns screen's usable frame corrected for the Dock,
// as upstream DockUtil.correctedVisibleFrame does. screenFrames is every
// connected screen's frame, which decides the Dock's screen; dockFrame is the
// Dock's list frame, or nil when it could not be read; autoHide is whether the
// Dock hides automatically.
//
// With the Dock hidden automatically, AppKit intentionally keeps a small edge
// reserved for revealing it, so only insets of at most dockMinimumReliableInset
// survive. With the Dock on screen, its screen takes the Dock's inset when AppKit
// reports none, and every other screen only drops an inset the Dock cannot own.
func correctedDisplayVisible(screen, visible Rect, screenFrames []Rect, dockFrame *Rect, autoHide bool) Rect {
	if screen.Width <= 0 || screen.Height <= 0 || visible.Width <= 0 || visible.Height <= 0 {
		return visible
	}
	if autoHide {
		return reclaimDockEdges(visible, screen, true)
	}
	if dockFrame == nil || dockFrame.Width <= 0 || dockFrame.Height <= 0 {
		return visible
	}
	dockScreen, ok := dockScreenFrame(*dockFrame, screenFrames)
	if !ok {
		return visible
	}
	edge := dockEdgeFor(rectIntersection(*dockFrame, dockScreen), dockScreen)
	if edge == dockEdgeNone {
		return visible
	}
	dockInset := dockInsetFor(edge, *dockFrame, dockScreen)
	maximumInset := (dockScreen.Width) * dockMaximumInsetRatio
	if edge == dockEdgeBottom {
		maximumInset = dockScreen.Height * dockMaximumInsetRatio
	}
	if dockInset <= 0.5 || dockInset > maximumInset {
		return visible
	}
	if screen != dockScreen {
		// The Dock is on another screen, so this one only has a stale edge to drop.
		return reclaimDockEdges(visible, screen, false)
	}
	// The Dock's Accessibility list bounds describe its tiles rather than its
	// reserved area, so a plausible AppKit inset is kept and only a missing one is
	// recovered from the Dock.
	correctedInset := dockInset
	if reported := reportedInsetFor(edge, visible, screen); reported > dockMinimumReliableInset {
		correctedInset = reported
	}
	corrected := reclaimDockEdges(visible, screen, false)
	switch edge {
	case dockEdgeLeft:
		corrected.X = screen.X + correctedInset
		corrected.Width = screen.maxX() - corrected.X
	case dockEdgeRight:
		corrected.Width = screen.maxX() - correctedInset - corrected.X
	case dockEdgeBottom:
		corrected.Height = screen.maxY() - correctedInset - corrected.Y
	}
	if corrected.Width <= 0 || corrected.Height <= 0 {
		return visible
	}
	return corrected
}

// dockScreenFrame returns the screen the Dock sits on: the screen it overlaps the
// most, which must hold at least half of the Dock's area and must not tie with
// another screen, as upstream dockScreenFrame.
func dockScreenFrame(dock Rect, screenFrames []Rect) (Rect, bool) {
	best, bestOverlap, tied := Rect{}, 0.0, false
	for _, screen := range screenFrames {
		intersection := rectIntersection(dock, screen)
		if intersection.Width <= 0 || intersection.Height <= 0 {
			continue
		}
		overlap := intersection.Width * intersection.Height
		switch {
		case overlap > bestOverlap+1e-9 || bestOverlap == 0:
			best, bestOverlap, tied = screen, overlap, false
		case math.Abs(overlap-bestOverlap) < 1:
			tied = true
		}
	}
	if bestOverlap == 0 || tied || bestOverlap < dock.Width*dock.Height*0.5 {
		return Rect{}, false
	}
	return best, true
}

// dockEdgeFor names the screen edge the Dock's intersection with its screen lies
// on, as upstream dockEdge: the bottom for a wide intersection at the bottom, and
// the left or right for a tall intersection within the edge tolerance.
func dockEdgeFor(intersection, screen Rect) dockEdge {
	if intersection.Width <= 0 || intersection.Height <= 0 {
		return dockEdgeNone
	}
	if intersection.Width >= intersection.Height && screen.maxY()-intersection.maxY() <= dockEdgeTolerance {
		return dockEdgeBottom
	}
	if intersection.Height > intersection.Width {
		if intersection.X-screen.X <= dockEdgeTolerance {
			return dockEdgeLeft
		}
		if screen.maxX()-intersection.maxX() <= dockEdgeTolerance {
			return dockEdgeRight
		}
	}
	return dockEdgeNone
}

// dockInsetFor is the space the Dock takes from its screen on edge.
func dockInsetFor(edge dockEdge, dock, screen Rect) float64 {
	switch edge {
	case dockEdgeLeft:
		return math.Max(0, dock.maxX()-screen.X)
	case dockEdgeRight:
		return math.Max(0, screen.maxX()-dock.X)
	case dockEdgeBottom:
		return math.Max(0, screen.maxY()-dock.Y)
	}
	return 0
}

// reportedInsetFor is the space the reported visible frame reserves on edge.
func reportedInsetFor(edge dockEdge, visible, screen Rect) float64 {
	switch edge {
	case dockEdgeLeft:
		return math.Max(0, visible.X-screen.X)
	case dockEdgeRight:
		return math.Max(0, screen.maxX()-visible.maxX())
	case dockEdgeBottom:
		return math.Max(0, screen.maxY()-visible.maxY())
	}
	return 0
}

// reclaimDockEdges returns visible without a left, right or bottom inset the Dock
// owns. The top edge is always kept, because the Dock cannot reserve it and the
// menu bar or notch boundary there is real. With preservingSmall, an inset of at
// most dockMinimumReliableInset survives, which is the reveal sliver AppKit keeps
// for a hidden Dock.
func reclaimDockEdges(visible, screen Rect, preservingSmall bool) Rect {
	keep := func(inset float64) float64 {
		if preservingSmall && inset <= dockMinimumReliableInset {
			return inset
		}
		return 0
	}
	left := keep(reportedInsetFor(dockEdgeLeft, visible, screen))
	right := keep(reportedInsetFor(dockEdgeRight, visible, screen))
	bottom := keep(reportedInsetFor(dockEdgeBottom, visible, screen))
	top := math.Max(visible.Y, screen.Y)
	bottomLimit := screen.maxY() - bottom
	width := screen.Width - left - right
	if bottomLimit <= top || width <= 0 {
		return visible
	}
	return Rect{X: screen.X + left, Y: top, Width: width, Height: bottomLimit - top}
}

// rectIntersection returns the overlap of a and b, or an empty rectangle.
func rectIntersection(a, b Rect) Rect {
	x := math.Max(a.X, b.X)
	y := math.Max(a.Y, b.Y)
	maxX := math.Min(a.maxX(), b.maxX())
	maxY := math.Min(a.maxY(), b.maxY())
	if maxX <= x || maxY <= y {
		return Rect{}
	}
	return Rect{X: x, Y: y, Width: maxX - x, Height: maxY - y}
}
