package main

import "errors"

// drainEvents handles every queued list event.
func (m *stackBadgeManager) drainEvents() error {
	var err error
	for {
		event, ok := m.native.Take()
		if !ok {
			return err
		}
		err = errors.Join(err, m.handleEvent(event))
	}
}

// handleEvent applies one key press or row click, as StackBadgeListPanel does: an
// arrow moves the selection, Return raises the selected window, Escape and any
// other key dismiss, and a click selects the row and raises it. The list stays
// open after a raise, so Return reads as "show me this one".
func (m *stackBadgeManager) handleEvent(event stackBadgeEvent) error {
	if !m.shown {
		return nil
	}
	switch event.kind {
	case stackBadgeEventKey:
		return m.handleKey(event.keyCode, event.modifiers)
	case stackBadgeEventClick:
		return m.handleClick(event.index)
	}
	return nil
}

func (m *stackBadgeManager) handleKey(keyCode int, modifiers uint64) error {
	key, ok := stackBadgeNavigationKey(keyCode, modifiers)
	if !ok {
		m.dismiss()
		return nil
	}
	switch key {
	case stackBadgeKeyUp:
		m.moveSelection(-1)
	case stackBadgeKeyDown:
		m.moveSelection(1)
	case stackBadgeKeyCommit:
		return m.focusRow(m.selected)
	case stackBadgeKeyEscape:
		m.dismiss()
	}
	return nil
}

func (m *stackBadgeManager) handleClick(index int) error {
	if index < 0 || index >= len(m.rows) {
		return nil
	}
	m.selectRow(index)
	return m.focusRow(index)
}

// moveSelection moves the selected row by delta, stopping at either end.
func (m *stackBadgeManager) moveSelection(delta int) {
	if next, ok := stackBadgeSelection(m.selected, delta, len(m.rows)); ok && next != m.selected {
		m.selectRow(next)
	}
}

func (m *stackBadgeManager) selectRow(index int) {
	m.selected = index
	m.native.Select(index)
}

// focusRow raises the window of row index. The list is left open, and the
// keyboard is reclaimed on a later poll, once the activation has taken it.
func (m *stackBadgeManager) focusRow(index int) error {
	if index < 0 || index >= len(m.rows) {
		return nil
	}
	row := m.rows[index]
	m.awaitingKey = true
	return m.native.Focus(row.PID, row.ID)
}
