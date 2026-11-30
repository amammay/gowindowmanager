package main

import "slices"

// Stack badge presentation: the manager's steps that put the list on screen,
// keep the keyboard on it, and take it down again.

// query finds the stack at corner and shows its list. It mirrors the second half
// of StackBadgeManager.query and of show.
func (m *stackBadgeManager) query(corner Point, screen Rect, cursor Point) error {
	windows, err := m.native.Windows()
	if err != nil {
		return err
	}
	cascade := stackCascadeRange(m.settings.offsetSize, m.settings.maxCascade, stackCycleTolerance)
	stacked := stackBadgeStack(windows, corner, cascade, m.settings.gap, m.settings.sameSizeOnly)
	if len(stacked) < 2 {
		return nil
	}
	return m.show(stacked, screen, cursor)
}

// show replaces the list with the one for stacked, which is front to back, with
// the front window's row selected. Only the rows that fit above the screen's
// bottom edge are listed, and with none nothing is shown.
func (m *stackBadgeManager) show(stacked []stackCycleWindow, screen Rect, cursor Point) error {
	anchor := stackBadgeAnchor(stacked)
	front := stacked[0].ID
	rows := stackBadgeRows(stacked, m.native.Title)

	listTop := Point{X: anchor.X + stackBadgeListInset, Y: anchor.Y + stackBadgeTitleBarClearance}
	fit := stackBadgeRowsThatFit(listTop.Y, screen.EndY())
	listed := rows[:min(fit, len(rows))]
	m.dismiss()
	if len(listed) == 0 {
		return nil
	}
	selected := slices.IndexFunc(listed, func(row stackBadgeRow) bool { return row.ID == front })
	if selected < 0 {
		selected = 0
	}
	frame := stackBadgeListFrame(listTop, len(listed), screen)
	if err := m.native.Show(listed, selected, frame); err != nil {
		m.dismiss()
		return err
	}
	m.shown = true
	m.rows = listed
	m.selected = selected
	m.list = frame
	m.visible = []Rect{frame, stackBadgeCorridor(frame, anchor, cursor)}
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
func (m *stackBadgeManager) takeKeyIfCursorIsOnIt(cursor Point) {
	if !m.shown || !m.native.Visible() || !stackBadgeContains(m.list, cursor) || m.native.IsKey() {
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
