package stackbadge

import "slices"

// Layout is the list for one stack: the rows that fit, the selected row, the panel
// frame, and the frames the pointer may stay within while the list is up.
type Layout struct {
	Rows     []Row
	Selected int
	Frame    Rect
	Visible  []Rect
}

// Plan lays out the list for stacked, which is front to back, with the front
// window's row selected. Only the rows that fit above the screen's bottom edge are
// listed. It returns false when none fit, so nothing is to be shown. Titles come
// from title and the row order from compare, which the caller supplies.
func Plan(stacked []Window, screen Rect, cursor Point, title func(Window) (title, owner string), compare func(a, b string) int) (Layout, bool) {
	anchor := Anchor(stacked)
	front := stacked[0].ID
	rows := Rows(stacked, title, compare)

	listTop := Point{X: anchor.X + ListInset, Y: anchor.Y + TitleBarClearance}
	fit := RowsThatFit(listTop.Y, screen.EndY())
	listed := rows[:min(fit, len(rows))]
	if len(listed) == 0 {
		return Layout{}, false
	}
	selected := slices.IndexFunc(listed, func(row Row) bool { return row.ID == front })
	if selected < 0 {
		selected = 0
	}
	frame := ListFrame(listTop, len(listed), screen)
	return Layout{
		Rows:     listed,
		Selected: selected,
		Frame:    frame,
		Visible:  []Rect{frame, Corridor(frame, anchor, cursor)},
	}, true
}
