package main

// snapDragHistoryEnv is the machine's view of the session history, keyed by
// CGWindowID. It uses the same states as the keyboard and title bar actions.
type snapDragHistoryEnv struct{ c *snapDragController }

// LastAction is the session's last successful action for the window, with the
// frame it left the window at, and whether the action is a size action. A state
// without a last action reports none.
func (h snapDragHistoryEnv) LastAction(id uint32) (Rect, bool, bool) {
	state := h.c.stateFor(id)
	if state == nil || state.lastAction == "" {
		return Rect{}, false, false
	}
	return state.lastFrame, snapSizeAction(state.lastAction), true
}

// ForgetLastAction clears the last action and the frame it left, as removing
// the upstream record does. The next placement then takes the window's current
// frame as its restore frame.
func (h snapDragHistoryEnv) ForgetLastAction(id uint32) {
	if state := h.c.stateFor(id); state != nil {
		state.lastAction = ""
		state.lastFrame = Rect{}
	}
}

func (h snapDragHistoryEnv) RestoreRect(id uint32) (Rect, bool) {
	state := h.c.stateFor(id)
	if state == nil || rectIsEmpty(state.restoreFrame) {
		return Rect{}, false
	}
	return state.restoreFrame, true
}

func (h snapDragHistoryEnv) SetRestoreRect(id uint32, r Rect) { h.c.setRestoreRect(id, r) }

// ClearRestoreRect empties the saved frame of a tracked window. The restore
// action then reports that no frame is saved.
func (h snapDragHistoryEnv) ClearRestoreRect(id uint32) {
	if state := h.c.stateFor(id); state != nil {
		state.restoreFrame = Rect{}
	}
}

// stateFor is the session state of the window with the CGWindowID, or nil.
func (c *snapDragController) stateFor(id uint32) *historyState {
	for _, state := range c.session.states {
		if sid, ok := c.native.WindowID(state.window); ok && sid == id {
			return state
		}
	}
	return nil
}

// setRestoreRect saves the frame to restore for a window. A tracked window gets
// the frame in its state. An untracked window that is being dragged gets a new
// state, built from a second handle to it, so the state has its own handle. For
// a window that is neither, nothing is recorded.
func (c *snapDragController) setRestoreRect(id uint32, r Rect) {
	if state := c.stateFor(id); state != nil {
		state.restoreFrame = r
		return
	}
	current, ok := c.machine.windowElement.(*snapDragWindowAdapter)
	if !ok || !current.owned {
		return
	}
	if cid, ok := current.ID(); !ok || cid != id {
		return
	}
	kept, ok := c.native.Retain(current.w)
	if !ok {
		return
	}
	c.session.trackWindow(&historyState{window: kept, restoreFrame: r, cycleSizes: c.session.selectedCycleSizes})
}

// snapSizeActions are the actions whose upstream category is .size, the ones
// that unsnap restoration can be suppressed for.
var snapSizeActions = map[string]bool{
	"almost-maximize": true,
	"maximize-height": true,
	"larger":          true,
	"smaller":         true,
	"larger-width":    true,
	"smaller-width":   true,
	"larger-height":   true,
	"smaller-height":  true,
}

// snapSizeAction reports whether the action is one of the .size actions.
func snapSizeAction(name string) bool { return snapSizeActions[name] }

// trackWindow adds a window to the session's history, closing the oldest
// tracked window when the limit is exceeded, as performWindow does.
func (s *actionSession) trackWindow(state *historyState) {
	s.states = append(s.states, state)
	if len(s.states) > maxTrackedWindows {
		s.states[0].window.Close()
		s.states = s.states[1:]
	}
}
