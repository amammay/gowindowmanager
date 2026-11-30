package main

import (
	"cmp"
	"slices"
	"strings"
)

// Stack badge list model: the rows, their titles and natural order, the
// selection, and the input events of the list.

const (
	// stackBadgeEventKey and stackBadgeEventClick are the kinds of list event.
	stackBadgeEventKey   = 1
	stackBadgeEventClick = 2
	// The navigation keys stackBadgeNavigationKey returns.
	stackBadgeKeyUp     = 1
	stackBadgeKeyDown   = 2
	stackBadgeKeyCommit = 3
	stackBadgeKeyEscape = 4
)

// stackBadgeRow is one listed window: its identifier and process, which Focus
// needs, and the title the row shows.
type stackBadgeRow struct {
	ID    stackWindowID
	PID   int
	Title string
}

// stackBadgeEvent is one queued input from the list panel: a key press while the
// panel is key, or a row click. index is the clicked row; keyCode and modifiers
// describe the key.
type stackBadgeEvent struct {
	kind      int
	index     int
	keyCode   int
	modifiers uint64
}

// stackBadgeNavigationKey reads a key press of the list. Only bare arrow, Return
// and Escape keys navigate; a held Command, Option, Control or Shift returns
// false, so a chord reaches the window that has the keyboard. Arrow keys report
// the function and keypad flags on macOS, so those are not treated as modifiers.
// It mirrors StackBadgeManager.navigationKey(forKeyCode:modifiers:).
func stackBadgeNavigationKey(keyCode int, modifiers uint64) (int, bool) {
	const (
		flagShift   = 1 << 17
		flagControl = 1 << 18
		flagOption  = 1 << 19
		flagCommand = 1 << 20
		keyReturn   = 0x24
		keyEnter    = 0x4C
		keyUp       = 0x7E
		keyDown     = 0x7D
		keyEscape   = 0x35
	)
	if modifiers&(flagShift|flagControl|flagOption|flagCommand) != 0 {
		return 0, false
	}
	switch keyCode {
	case keyUp:
		return stackBadgeKeyUp, true
	case keyDown:
		return stackBadgeKeyDown, true
	case keyReturn, keyEnter:
		return stackBadgeKeyCommit, true
	case keyEscape:
		return stackBadgeKeyEscape, true
	}
	return 0, false
}

// stackBadgeSelection returns the row selected after moving delta rows from
// current, clamped to a list of count rows. It returns false when there are no
// rows. It mirrors StackBadgeManager.selection(from:movedBy:count:).
func stackBadgeSelection(current, delta, count int) (int, bool) {
	if count <= 0 {
		return 0, false
	}
	return max(0, min(count-1, current+delta)), true
}

// stackBadgeDisplayTitle is the row title of a window: its Accessibility title
// with the application's name and a separator removed from the front, or the
// application's name when nothing is left. It mirrors
// StackBadgeStackedWindow.displayTitle.
func stackBadgeDisplayTitle(owner, axTitle string) string {
	title := axTitle
	if owner != "" {
		for _, separator := range []string{" — ", " - ", ": "} {
			prefix := owner + separator
			if strings.HasPrefix(title, prefix) {
				title = title[len(prefix):]
				break
			}
		}
	}
	if title == "" {
		return owner
	}
	return title
}

// stackBadgeRowLess orders the rows as upstream's StackBadgeListPanel does: by
// localizedStandardCompare of the titles, which is numeric-aware and ignores case,
// then by window identifier. Without cgo, textutil.NaturalCompare stands in for it.
func stackBadgeRowLess(a, b stackBadgeRow) int {
	if c := localizedStandardCompare(a.Title, b.Title); c != 0 {
		return c
	}
	return cmp.Compare(a.ID, b.ID)
}

// stackBadgeRows returns the rows of the stacked windows in listed order. title
// returns a window's Accessibility title and its application's name.
func stackBadgeRows(stacked []stackCycleWindow, title func(stackCycleWindow) (title, owner string)) []stackBadgeRow {
	rows := make([]stackBadgeRow, len(stacked))
	for index, window := range stacked {
		axTitle, owner := title(window)
		rows[index] = stackBadgeRow{ID: window.ID, PID: window.PID, Title: stackBadgeDisplayTitle(owner, axTitle)}
	}
	slices.SortStableFunc(rows, stackBadgeRowLess)
	return rows
}
