package main

// displayIndex is an index into the display list that may be absent. The zero
// value is absent.
type displayIndex struct {
	index int
	ok    bool
}

// displayIndexOf returns a present displayIndex for i.
func displayIndexOf(i int) displayIndex { return displayIndex{index: i, ok: true} }

// in returns the index and reports whether it is present and within ds.
func (d displayIndex) in(ds []Display) (int, bool) {
	return d.index, d.ok && d.index < len(ds)
}

// placementDisplay is the display choice for the placement in progress. A
// settings reload resets it, and a snap preview saves and restores it whole.
type placementDisplay struct {
	// forced overrides cursor and window display selection during performSnap
	// and snap previews.
	forced displayIndex
	// cursor is the display under the mouse cursor, resolved for each placement.
	// It is cleared when the cursor's display must not be used.
	cursor displayIndex
}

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
		if x >= f.X && x < f.EndX() && y >= f.Y && y < f.EndY() {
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
	s.display.cursor = displayIndex{}
	if s.display.forced.ok {
		if _, ok := s.display.forced.in(ds); ok {
			s.display.cursor = s.display.forced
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
		s.display.cursor = displayIndexOf(i)
	}
}

// currentDisplay is the index in ds of the display the window is treated as
// being on: the cursor's display when one was resolved for this call, and
// otherwise the display the window overlaps most.
func (s *actionSession) currentDisplay(frame Rect, ds []Display, primary int) int {
	if i, ok := s.display.cursor.in(ds); ok {
		return i
	}
	return BestDisplayOrdered(frame, ds, primary, s.screensOrderedByX)
}

// cursorScreenSelectionApplies reports whether upstream 2.0.5 ScreenSelector picks
// the cursor's display for action d: the setting is on, a cursor query is wired,
// the placement does not name its display (drag-to-snap), and d is not a display
// action, which counts from the window's display.
func (s *actionSession) cursorScreenSelectionApplies(d ActionDefinition, known bool) bool {
	return s.useCursorScreenDetection && s.cursorLocation != nil && !s.display.forced.ok && !(known && displayActionKind(d.kind))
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
	if s.display.forced.ok {
		return false
	}
	if known && displayActionKind(d.kind) {
		s.display.cursor = displayIndex{}
		return false
	}
	cursorIndex, ok := s.display.cursor.in(ds)
	if !ok {
		return false
	}
	cursorFrame := ds[cursorIndex].Frame
	changed := !state.cursorScreenSet || state.cursorScreenFrame != cursorFrame
	sameAgain := state.cursorScreenSet && state.cursorCommand == action
	state.cursorScreenFrame, state.cursorCommand, state.cursorScreenSet = cursorFrame, action, true
	if idx >= 0 {
		// The press is recorded even if the placement then fails, as upstream's is.
		stored := s.states[idx]
		stored.cursorScreenFrame, stored.cursorCommand, stored.cursorScreenSet = cursorFrame, action, true
	}
	if !changed && sameAgain {
		s.display.cursor = displayIndex{}
		return false
	}
	return changed || BestDisplayOrdered(frame, ds, primary, s.screensOrderedByX) != cursorIndex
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
