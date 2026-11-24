package main

// cursorDisplayIndex returns the index of the first display whose Frame
// contains the global point (x, y). Containment is half-open: a point on a
// display's left or top edge is inside it, and a point on its right or bottom
// edge is not. It reports false when no display contains the point, and when
// there is fewer than two displays, where the window's own display already
// decides the placement.
func cursorDisplayIndex(x, y float64, displays []Display) (int, bool) {
	if len(displays) < 2 {
		return 0, false
	}
	for i, d := range displays {
		f := d.Frame
		if x >= f.X && x < f.maxX() && y >= f.Y && y < f.maxY() {
			return i, true
		}
	}
	return 0, false
}

// resolveCursorDisplay records the display under the mouse cursor for the
// placement call in progress. It does nothing unless useCursorScreenDetection
// is set and a cursor query is wired; an unresolved cursor leaves
// currentDisplay on the window's own display.
func (s *actionSession) resolveCursorDisplay(ds []Display) {
	s.cursorResolved = false
	s.cursorIndex = 0
	if s.forcedDisplaySet {
		if s.forcedDisplay < len(ds) {
			s.cursorIndex = s.forcedDisplay
			s.cursorResolved = true
		}
		return
	}
	if !s.useCursorScreenDetection || s.cursorLocation == nil {
		return
	}
	x, y, ok := s.cursorLocation()
	if !ok {
		return
	}
	if i, found := cursorDisplayIndex(x, y, ds); found {
		s.cursorIndex = i
		s.cursorResolved = true
	}
}

// currentDisplay is the index in ds of the display the window is treated as
// being on: the cursor's display when one was resolved for this call, and
// otherwise the display the window overlaps most.
func (s *actionSession) currentDisplay(frame Rect, ds []Display, primary int) int {
	if s.cursorResolved && s.cursorIndex < len(ds) {
		return s.cursorIndex
	}
	return BestDisplayOrdered(frame, ds, primary, s.screensOrderedByX)
}
