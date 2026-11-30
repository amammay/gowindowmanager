package main

import "github.com/amammay/gowindowmanager/internal/stackbadge"

// Stack badge presentation: the manager's steps that put the list on screen,
// keep the keyboard on it, and take it down again.

// query finds the stack at corner and shows its list. It mirrors the second half
// of StackBadgeManager.query and of show.
func (m *stackBadgeManager) query(corner stackbadge.Point, screen stackbadge.Rect, cursor stackbadge.Point) error {
	windows, err := m.native.Windows()
	if err != nil {
		return err
	}
	cascade := stackCascadeRange(m.settings.offsetSize, m.settings.maxCascade, stackCycleTolerance)
	stacked := stackBadgeStack(badgeWindows(windows), corner, cascade, m.settings.gap, m.settings.sameSizeOnly)
	if len(stacked) < 2 {
		return nil
	}
	return m.show(stacked, screen, cursor)
}

// badgeWindows converts the window list to the badge's windows, in order.
func badgeWindows(windows []stackCycleWindow) []stackbadge.Window {
	out := make([]stackbadge.Window, len(windows))
	for index, window := range windows {
		out[index] = stackbadge.Window{ID: stackbadge.WindowID(window.ID), PID: window.PID, Frame: stackbadge.Rect(window.Frame)}
	}
	return out
}

// title returns a badge window's Accessibility title and application's name from
// the natives.
func (m *stackBadgeManager) title(w stackbadge.Window) (string, string) {
	return m.native.Title(stackCycleWindow{ID: stackWindowID(w.ID), PID: w.PID, Frame: Rect(w.Frame)})
}

// show replaces the list with the one for stacked, which is front to back, with
// the front window's row selected. Only the rows that fit above the screen's
// bottom edge are listed, and with none nothing is shown.
func (m *stackBadgeManager) show(stacked []stackbadge.Window, screen stackbadge.Rect, cursor stackbadge.Point) error {
	layout, ok := stackbadge.Plan(stacked, screen, cursor, m.title, localizedStandardCompare)
	m.dismiss()
	if !ok {
		return nil
	}
	if err := m.native.Show(layout.Rows, layout.Selected, layout.Frame); err != nil {
		m.dismiss()
		return err
	}
	m.shown = true
	m.rows = layout.Rows
	m.selected = layout.Selected
	m.list = layout.Frame
	m.visible = layout.Visible
	return nil
}

// dismiss orders the list out and forgets it. It is safe when nothing is shown.
func (m *stackBadgeManager) dismiss() {
	if m.shown {
		m.native.Hide()
	}
	m.shown = false
	m.rows = nil
	m.selected = 0
	m.visible = nil
	m.awaitingKey = false
}

// takeKeyIfCursorIsOnIt gives the list the keyboard once the pointer is on it.
// Only then, so a bare dwell does not take keys from the window being typed in.
func (m *stackBadgeManager) takeKeyIfCursorIsOnIt(cursor stackbadge.Point) {
	if !m.shown || !m.native.Visible() || !stackbadge.Contains(m.list, cursor) || m.native.IsKey() {
		return
	}
	m.native.MakeKey()
}

// reclaimKeyIfNeeded takes the keyboard back after a Focus, which activates
// another application and so takes it from the list. It does not look at the
// pointer, since walking a stack moves the pointer off the rows.
func (m *stackBadgeManager) reclaimKeyIfNeeded() {
	if !m.awaitingKey {
		return
	}
	if !m.shown || !m.native.Visible() || m.native.IsKey() {
		return
	}
	m.awaitingKey = false
	m.native.MakeKey()
}
