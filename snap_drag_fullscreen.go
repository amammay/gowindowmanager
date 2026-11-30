package main

import "github.com/amammay/gowindowmanager/internal/geometry"

// fullScreenSnapGate is upstream's FullScreenSnapGate. It keeps drag-to-snap
// away from a window in fullscreen, on the display that the window covers.
type fullScreenSnapGate struct {
	isFullScreen bool
	// displayFrame is the display showing the fullscreen window, flipped.
	displayFrame *Rect
	// suspendsListening is set when listening should stop altogether: the
	// window's display is unknown, or it is the only display.
	suspendsListening bool
}

// newFullScreenSnapGate takes flipped frames, as AX and NSScreen give them.
func newFullScreenSnapGate(isFullScreen bool, windowFrame *Rect, displayFrames []Rect) fullScreenSnapGate {
	g := fullScreenSnapGate{isFullScreen: isFullScreen}
	if isFullScreen {
		if d, ok := fullScreenDisplayContaining(windowFrame, displayFrames); ok {
			g.displayFrame = &d
		}
	}
	g.suspendsListening = isFullScreen && (g.displayFrame == nil || len(displayFrames) < 2)
	return g
}

// ignoresGesture reports whether a mouse gesture that starts at loc is left
// alone. loc is nil when the event has no location.
func (g fullScreenSnapGate) ignoresGesture(loc *snapPoint) bool {
	if !g.isFullScreen {
		return false
	}
	if g.displayFrame == nil || loc == nil {
		return true
	}
	return g.displayFrame.ContainsPoint(geometry.Point(*loc))
}

// fullScreenDisplayContaining is FullScreenSnapGate.display(containing:). It
// returns the display with the largest overlap with the window, and the first
// one on a tie.
func fullScreenDisplayContaining(windowFrame *Rect, displayFrames []Rect) (Rect, bool) {
	if windowFrame == nil || !windowFrame.IsFinite() || windowFrame.IsEmpty() {
		return Rect{}, false
	}
	var best Rect
	bestArea := 0.0
	found := false
	for _, d := range displayFrames {
		overlap, ok := d.Overlap(*windowFrame)
		if !ok {
			continue
		}
		if area := overlap.Area(); !found || area > bestArea {
			best, bestArea, found = d, area, true
		}
	}
	return best, found
}
