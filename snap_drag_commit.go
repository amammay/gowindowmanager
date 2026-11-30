package main

import (
	"github.com/amammay/gowindowmanager/internal/coop"
	"github.com/amammay/gowindowmanager/internal/snaparea"

	"github.com/amammay/gowindowmanager/internal/winanim"
)

// Commit runs the snap of area on the dragged window. The handle moves to the
// session, which closes it or keeps it in history. The machine's window ID and
// its ID flag are not needed, since the session finds history by the handle.
func (c *snapDragController) Commit(area snaparea.Area, window snapDragWindow, _ uint32, _ bool) {
	a, ok := window.(*snapDragWindowAdapter)
	if !ok || !a.owned {
		c.HidePreview()
		return
	}
	a.transfer()
	// The frame cached at the lookup is the one from mouse-down. The placement
	// reads the frame at release, so the handle is refreshed first.
	w := c.native.Refresh(a.w)
	animator := c.session.animator
	var motion uint64
	if animator != nil {
		motion = animator.MotionGeneration()
	}
	err := c.session.performSnap(w, area)
	c.settleHeldPreview(animator, motion, err)
	if err != nil && c.logf != nil {
		c.logf("drag snap to %s failed: %v", area.Action, err)
	}
}

// settleHeldPreview keeps a held preview until the motion that the commit
// started ends. It hides the preview now when the placement failed or started no
// motion. motion is the animator's generation before the placement.
func (c *snapDragController) settleHeldPreview(animator *winanim.Animator, motion uint64, placementErr error) {
	if !c.footprintHeld {
		return
	}
	generation := c.footprintGeneration
	if placementErr != nil || !animator.HoldPreviewForNewMotion(motion, func() {
		if c.footprintHeld && generation == c.footprintGeneration {
			c.HidePreview()
		}
	}) {
		c.HidePreview()
	}
}

// performSnap runs a drag-to-snap placement of area.Action on w, which the
// session takes ownership of. Placements act on area.Screen, the display of the
// zone, rather than on the cursor's or the window's display. The Todo actions run
// the Todo reflow with w as the focused window, as the title bar action does.
// The controller applies application exclusions before processing drag events.
//
// A snap does not change a tracked window's restore frame. Upstream records the
// restore rect only for keyboard and title bar actions, so the frame saved
// before the drag stays, and performWindow's displacement rule, which would
// replace it with the frame at release, is undone here.
func (s *actionSession) performSnap(w historyWindow, area snaparea.Area) error {
	if d, ok := LookupAction(area.Action); ok && d.kind == kindTodo {
		return s.reflowTodoFrom(w, true, coop.SourceDragToSnap)
	}
	prevDisplay, prevSet := s.forcedDisplay, s.forcedDisplaySet
	s.forcedDisplay, s.forcedDisplaySet = area.Screen, true
	defer func() { s.forcedDisplay, s.forcedDisplaySet = prevDisplay, prevSet }()
	idx := s.find(w)
	var keep Rect
	if idx >= 0 {
		keep = s.states[idx].restoreFrame
	}
	err := s.performWindow(w, area.Action, nil, "", coop.SourceDragToSnap)
	if err == nil && idx >= 0 && idx < len(s.states) {
		s.states[idx].restoreFrame = keep
	}
	return err
}
