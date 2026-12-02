package main

// cursorWarpPoint decides whether the mouse cursor follows a placement that
// moved a window from before to after, and returns the center of after when it
// should. keyboard reports that the action came from a keyboard shortcut, the
// only source that moveCursor applies to, as upstream does. acrossDisplays
// applies to every source: it warps when the window's display changed, judged
// by BestDisplay over ds, the display list of the action. It never warps for
// an empty display list.
func cursorWarpPoint(before, after Rect, ds []Display, primary int, keyboard, moveCursor, acrossDisplays bool) (float64, float64, bool) {
	sameDisplay := keyboard && moveCursor
	crossed := acrossDisplays && len(ds) > 0 && BestDisplay(before, ds, primary) != BestDisplay(after, ds, primary)
	if !sameDisplay && !crossed {
		return 0, 0, false
	}
	return after.X + after.Width/2, after.Y + after.Height/2, true
}

// warpCursorAfter warps the cursor to the center of the frame an action just
// applied, when the settings call for it. A failed warp is ignored, and nothing
// happens without a warp function. The display list is loaded only when the
// caller did not already have one, which happens for restores.
//
// The Todo sidebar reservation is not applied to a display list loaded here,
// and needs no window: cursorWarpPoint decides by BestDisplay, which reads only
// each display's Frame, and the reservation changes only the usable Visible
// frame. The reserved area therefore never changes whether the cursor warps.
func (s *actionSession) warpCursorAfter(before, after Rect, ds []Display, primary int, keyboard bool) {
	s.warpCursorAfterFor(nil, before, after, ds, primary, keyboard)
}

// warpCursorAfterFor is warpCursorAfter for the window whose history is state,
// which may be nil. With cursor screen detection on it ports upstream 2.0.5
// ScreenSelector: a window that crossed onto the display already under the
// cursor was sent there by the cursor, so moveCursorAcrossDisplays leaves the
// cursor where it is; and a warp onto a display records that display for the
// window, since Rectangle moving the cursor is not the user pointing elsewhere.
func (s *actionSession) warpCursorAfterFor(state *historyState, before, after Rect, ds []Display, primary int, keyboard bool) {
	if s.warpCursor == nil || (!(keyboard && s.moveCursor) && !s.moveCursorAcrossDisplays) {
		return
	}
	if s.moveCursorAcrossDisplays && len(ds) == 0 && s.displays != nil {
		loaded, p, err := s.displays()
		if err != nil || len(loaded) == 0 {
			return
		}
		ds, primary = applyScreenEdgeGaps(loaded, p, s.edgeGaps), p
	}
	across := s.moveCursorAcrossDisplays
	if across && s.cursorOnDisplayOf(after, ds, primary) {
		across = false
	}
	x, y, ok := cursorWarpPoint(before, after, ds, primary, keyboard, s.moveCursor, across)
	if !ok {
		return
	}
	s.warpCursor(x, y)
	if state != nil && s.useCursorScreenDetection && len(ds) > 0 {
		// The last command stays: only the display under the cursor changed.
		record, _ := state.cursorScreen.get()
		record.frame = ds[BestDisplay(after, ds, primary)].Frame
		state.cursorScreen.set(record)
	}
}

// cursorOnDisplayOf reports whether cursor screen detection is on and the cursor
// is on the display frame lands on, as upstream's shouldMoveCursorAcrossDisplays.
func (s *actionSession) cursorOnDisplayOf(frame Rect, ds []Display, primary int) bool {
	if !s.useCursorScreenDetection || s.cursorLocation == nil || len(ds) == 0 {
		return false
	}
	x, y, ok := s.cursorLocation()
	if !ok {
		return false
	}
	i, found := cursorDisplayIndex(x, y, ds)
	return found && i == BestDisplay(frame, ds, primary)
}
