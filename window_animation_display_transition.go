package main

// Port of upstream Rectangle/WindowAnimation/WindowDisplayTransition.swift. Coordinates:
// AX space, the same as the display frames the caller passes in. Upstream reads
// NSScreen.screens and flips each frame with screenFlipped. The runtime does that and
// passes the flipped frames in here.

// winAnimDisplayContaining ports WindowDisplayTransition.display(containing:displays:).
// It returns the display that shares the largest area with frame, and false when no
// display overlaps it. On a tie, the first display in the list wins, as Swift's max(by:) does.
func winAnimDisplayContaining(frame Rect, displays []Rect) (Rect, bool) {
	var best Rect
	bestArea := 0.0
	found := false
	for _, d := range displays {
		overlap, ok := winAnimIntersection(d, frame)
		if !ok {
			continue
		}
		area := overlap.Width * overlap.Height
		if !found || bestArea < area {
			best = d
			bestArea = area
			found = true
		}
	}
	return best, found
}

// winAnimCrossesDisplays ports WindowDisplayTransition.crossesDisplays(from:to:) with
// the display frames supplied by the caller. It is false when either frame is on no
// display, and otherwise true when the two frames resolve to different displays.
func winAnimCrossesDisplays(from, to Rect, displays []Rect) bool {
	a, okA := winAnimDisplayContaining(from, displays)
	b, okB := winAnimDisplayContaining(to, displays)
	if !okA || !okB {
		return false
	}
	return a != b
}
