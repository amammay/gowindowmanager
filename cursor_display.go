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

// cursorScreenSelectionApplies reports whether upstream 2.0.5 ScreenSelector picks
// the cursor's display for action d: the setting is on, a cursor query is wired,
// the placement does not name its display (drag-to-snap), and d is not a display
// action, which counts from the window's display.
func (s *actionSession) cursorScreenSelectionApplies(d ActionDefinition, known bool) bool {
	return s.useCursorScreenDetection && s.cursorLocation != nil && !s.forcedDisplaySet && !(known && displayActionKind(d.kind))
}

// displayActionKind reports whether kind is upstream's .display classification:
// next-display, previous-display and display-N.
func displayActionKind(k actionKind) bool {
	return k == kindDisplayNext || k == kindDisplayPrev || k == kindDisplayIndex
}

// selectCursorScreen ports upstream 2.0.5 ScreenSelector.cursorSelection (1e13c27)
// after placementDisplays has resolved the display under the cursor. It records the
// cursor's display and the command for the window. Pressing the same command again
// without pointing at another display uses the window's own display, so repeats that
// cycle sizes or cross displays keep working. Otherwise the cursor's display is used,
// and the result reports whether the window's last action no longer counts as the
// one being repeated: the cursor changed display, or the window is not on it.
// A display action never uses the cursor's display.
func (s *actionSession) selectCursorScreen(d ActionDefinition, known bool, action string, idx int, state *historyState, frame Rect, ds []Display, primary int) bool {
	if s.forcedDisplaySet {
		return false
	}
	if known && displayActionKind(d.kind) {
		s.cursorResolved = false
		return false
	}
	if !s.cursorResolved || s.cursorIndex >= len(ds) {
		return false
	}
	cursorFrame := ds[s.cursorIndex].Frame
	changed := !state.cursorScreenSet || state.cursorScreenFrame != cursorFrame
	sameAgain := state.cursorScreenSet && state.cursorCommand == action
	state.cursorScreenFrame, state.cursorCommand, state.cursorScreenSet = cursorFrame, action, true
	if idx >= 0 {
		// The press is recorded even if the placement then fails, as upstream's is.
		stored := s.states[idx]
		stored.cursorScreenFrame, stored.cursorCommand, stored.cursorScreenSet = cursorFrame, action, true
	}
	if !changed && sameAgain {
		s.cursorResolved = false
		return false
	}
	return changed || BestDisplayOrdered(frame, ds, primary, s.screensOrderedByX) != s.cursorIndex
}

// forgetLastAction clears what upstream keeps in lastRectangleActions for a window,
// so the next placement is a first press, not a repeat. The restore frame stays.
func forgetLastAction(state *historyState, baseCycleIndex int) {
	state.lastAction = ""
	state.actionCount = 0
	state.preMaxValid = false
	state.cornerSubValid = false
	state.lastSubPosition = ""
	state.halfCycleIndex = baseCycleIndex
	state.moveCycleIndex = baseCycleIndex
	state.centerHalfCycleIndex = baseCycleIndex
	state.cornerCycleIndex = baseCycleIndex
}
