package main

import (
	"errors"

	"github.com/amammay/gowindowmanager/internal/stackbadge"
)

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
func (m *stackBadgeManager) handleEvent(event stackbadge.Event) error {
	if !m.shown {
		return nil
	}
	switch event.Kind {
	case stackbadge.EventKey:
		return m.handleKey(event.KeyCode, event.Modifiers)
	case stackbadge.EventClick:
		return m.handleClick(event.Index)
	}
	return nil
}

func (m *stackBadgeManager) handleKey(keyCode int, modifiers uint64) error {
	key, ok := stackbadge.NavigationKey(keyCode, modifiers)
	if !ok {
		m.dismiss()
		return nil
	}
	switch key {
	case stackbadge.KeyUp:
		m.moveSelection(-1)
	case stackbadge.KeyDown:
		m.moveSelection(1)
	case stackbadge.KeyCommit:
		return m.focusRow(m.selected)
	case stackbadge.KeyEscape:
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
	if next, ok := stackbadge.Selection(m.selected, delta, len(m.rows)); ok && next != m.selected {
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
	return m.native.Focus(row.PID, stackWindowID(row.ID))
}
