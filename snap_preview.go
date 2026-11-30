package main

import "github.com/amammay/gowindowmanager/internal/snaparea"

// This file computes the drag-snap preview footprint. It ports the target of
// upstream SnappingManager.getBoxRect: the rectangle the zone's action would
// place a window in on the zone's display, with no repeat or cycle state (the
// upstream lastAction is nil for a preview).
//
// The preview runs the same display steps as the commit. The usable frames come
// from placementDisplays, so screen edge gaps and the Todo reservation match
// performWindow, and the final gap step is gapTarget. The placement itself is
// staticPlacement, the fresh-placement path that the one-shot listener also uses,
// so a subsequent-execution mode that changes a fresh placement is not reflected
// in the preview. Todo actions use the strip that reflowTodoFrom places.

// snapPreviewRect returns the target of the snap area for a window at frame. It
// reads the displays through the session and never writes to a window or to the
// history. isTodoWindow is true when the dragged window is the Todo window: the
// Todo reservation is then inactive, as it is for the commit. It returns false
// when the target cannot be computed (no displays, an unknown action, a zone
// whose display does not exist, or no Todo application for a Todo action), and
// the caller then shows no preview.
func (s *actionSession) snapPreviewRect(frame Rect, area snaparea.Area, isTodoWindow bool) (Rect, bool) {
	if s.displays == nil {
		return Rect{}, false
	}
	action, ok := LookupAction(area.Action)
	if !ok {
		return Rect{}, false
	}
	ds, primary, err := s.displays()
	if err != nil || len(ds) == 0 || area.Screen < 0 || area.Screen >= len(ds) {
		return Rect{}, false
	}
	// The zone's display overrides the cursor and the window's display for the
	// placement, as performSnap does. The cursor-display record is restored after.
	prevDisplay, prevSet := s.forcedDisplay, s.forcedDisplaySet
	prevIndex, prevResolved := s.cursorIndex, s.cursorResolved
	s.forcedDisplay, s.forcedDisplaySet = area.Screen, true
	defer func() {
		s.forcedDisplay, s.forcedDisplaySet = prevDisplay, prevSet
		s.cursorIndex, s.cursorResolved = prevIndex, prevResolved
	}()

	if action.kind == kindTodo {
		// reflowTodoFrom places the strip within the usable frame that ignores
		// the sidebar, sized against that frame, with the window gaps applied.
		if s.todoApplication == "" {
			return Rect{}, false
		}
		ignoring := applyScreenEdgeGaps(ds, primary, s.todoGaps(false, area.Screen))[area.Screen].Visible
		width := todoSidebarWidthFor(s.todoSidebarWidth, s.todoWidthUnit, ignoring.Width)
		return todoWindowTarget(ignoring, width, s.todoSidebarSide, s.gapSize), true
	}

	todo := todoReservation{}
	if !isTodoWindow {
		todo = s.todoReservationFor(ds, primary, nil)
	}
	gapped, err := s.placementDisplays(ds, primary, todo, false)
	if err != nil {
		return Rect{}, false
	}
	target, err := s.staticPlacement(frame, gapped, primary, area.Action)
	if err != nil {
		return Rect{}, false
	}
	return s.gapTarget(target, gapped, primary, area.Action), true
}
