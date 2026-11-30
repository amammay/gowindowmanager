package stackbadge

import (
	"cmp"
	"slices"
	"strings"
)

// Stack badge list model: the rows, their titles and natural order, the navigation
// keys and the selection.

// NavigationKey reads a key press of the list. Only bare arrow, Return and Escape
// keys navigate; a held Command, Option, Control or Shift returns false, so a chord
// reaches the window that has the keyboard. Arrow keys report the function and
// keypad flags on macOS, so those are not treated as modifiers. It mirrors
// StackBadgeManager.navigationKey(forKeyCode:modifiers:).
func NavigationKey(keyCode int, modifiers uint64) (Key, bool) {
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
		return KeyUp, true
	case keyDown:
		return KeyDown, true
	case keyReturn, keyEnter:
		return KeyCommit, true
	case keyEscape:
		return KeyEscape, true
	}
	return 0, false
}

// Selection returns the row selected after moving delta rows from current, clamped
// to a list of count rows. It returns false when there are no rows. It mirrors
// StackBadgeManager.selection(from:movedBy:count:).
func Selection(current, delta, count int) (int, bool) {
	if count <= 0 {
		return 0, false
	}
	return max(0, min(count-1, current+delta)), true
}

// DisplayTitle is the row title of a window: its Accessibility title with the
// application's name and a separator removed from the front, or the application's
// name when nothing is left. It mirrors StackBadgeStackedWindow.displayTitle.
func DisplayTitle(owner, axTitle string) string {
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

// Rows returns the rows of the stacked windows in listed order. title returns a
// window's Accessibility title and its application's name. The rows are ordered as
// upstream's StackBadgeListPanel does: by compare of the titles, which is
// localizedStandardCompare there (numeric-aware and ignoring case), then by window
// identifier.
func Rows(stacked []Window, title func(Window) (title, owner string), compare func(a, b string) int) []Row {
	rows := make([]Row, len(stacked))
	for index, window := range stacked {
		axTitle, owner := title(window)
		rows[index] = Row{ID: window.ID, PID: window.PID, Title: DisplayTitle(owner, axTitle)}
	}
	slices.SortStableFunc(rows, func(a, b Row) int {
		if c := compare(a.Title, b.Title); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return rows
}
