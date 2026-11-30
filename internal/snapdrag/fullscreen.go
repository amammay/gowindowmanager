package snapdrag

import "github.com/amammay/gowindowmanager/internal/geometry"

// FullScreenGate is upstream's FullScreenSnapGate. It keeps drag-to-snap away
// from a window in fullscreen, on the display that the window covers.
type FullScreenGate struct {
	isFullScreen bool
	// displayFrame is the display showing the fullscreen window, flipped.
	displayFrame *geometry.Rect
	// SuspendsListening is set when listening should stop altogether: the
	// window's display is unknown, or it is the only display.
	SuspendsListening bool
}

// NewFullScreenGate takes flipped frames, as AX and NSScreen give them.
func NewFullScreenGate(isFullScreen bool, windowFrame *geometry.Rect, displayFrames []geometry.Rect) FullScreenGate {
	g := FullScreenGate{isFullScreen: isFullScreen}
	if isFullScreen {
		if d, ok := DisplayContaining(windowFrame, displayFrames); ok {
			g.displayFrame = &d
		}
	}
	g.SuspendsListening = isFullScreen && (g.displayFrame == nil || len(displayFrames) < 2)
	return g
}

// IgnoresGesture reports whether a mouse gesture that starts at loc is left
// alone. loc is nil when the event has no location.
func (g FullScreenGate) IgnoresGesture(loc *geometry.Point) bool {
	if !g.isFullScreen {
		return false
	}
	if g.displayFrame == nil || loc == nil {
		return true
	}
	return g.displayFrame.ContainsPoint(*loc)
}

// DisplayContaining is FullScreenSnapGate.display(containing:). It returns the
// display with the largest overlap with the window, and the first one on a tie.
func DisplayContaining(windowFrame *geometry.Rect, displayFrames []geometry.Rect) (geometry.Rect, bool) {
	if windowFrame == nil || !windowFrame.IsFinite() || windowFrame.IsEmpty() {
		return geometry.Rect{}, false
	}
	var best geometry.Rect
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
