package main

// screenEdgeGaps insets each display's usable (visible) frame, mirroring
// upstream Rectangle's NSScreen.adjustedVisibleFrame. Values are points. Top
// and Bottom move the usable frame's top and bottom edges inward, using this
// repo's Y-down coordinates where the top edge is at Y. Negative values extend
// the usable frame.
type screenEdgeGaps struct {
	Top, Bottom, Left, Right float64
	// TopNotch replaces Top on a display with a notch (a non-zero top
	// safe-area inset). A negative value means unset, so Top applies.
	TopNotch float64
	// IgnoreMenuBar extends each display's usable frame upward to the top of
	// the screen, staying below a notch. It applies before the gaps, to every
	// display, and is not limited by MainScreenOnly.
	IgnoreMenuBar bool
	// MainScreenOnly limits the gaps to the primary display.
	MainScreenOnly bool
	// CombinedDisplays replaces every display's usable frame with the union of
	// all displays' usable frames, before the other adjustments. It is set only
	// when combinedDisplayMode is on and the displays do not have separate
	// Spaces; see combinedDisplaysActive.
	CombinedDisplays bool
	// Todo reserves the Todo sidebar on one display; see todoReservation.
	Todo todoReservation
}

// todoReservation is the Todo sidebar's share of a display's usable frame. When
// Active, the usable frame of display index Display is narrowed by the sidebar
// before the edge gaps apply, as upstream's adjustedVisibleFrame does for the
// Todo window's screen. It is not limited by MainScreenOnly. Only the Todo
// reflow sets it; the placements leave it inactive.
type todoReservation struct {
	Active  bool
	Display int
	Width   float64
	Unit    todoWidthUnit
	Side    todoSide
}

// screensHaveSeparateSpacesFunc reports whether macOS gives each display its
// own Space. It is a variable so tests can substitute the native query.
var screensHaveSeparateSpacesFunc = screensHaveSeparateSpaces

// combinedDisplaysActive reports whether combined display mode applies to s.
// The native query runs only when the setting is on.
func combinedDisplaysActive(s SettingsSnapshot) bool {
	return s.CombinedDisplayMode && !screensHaveSeparateSpacesFunc()
}

// minimumGappedVisibleSize is the smallest usable width or height a display may
// keep after gaps. A display whose inset would fall below it keeps its
// unadjusted visible frame. This guard deliberately differs from upstream.
const minimumGappedVisibleSize = 1.0

// isZero reports whether the gaps leave every display unchanged: no edge
// carries a non-zero gap, no notch gap is set, the menu bar is not ignored and
// the displays are not combined and no Todo sidebar is reserved.
func (g screenEdgeGaps) isZero() bool {
	return g.Top == 0 && g.Bottom == 0 && g.Left == 0 && g.Right == 0 && g.TopNotch < 0 && !g.IgnoreMenuBar && !g.CombinedDisplays && !g.Todo.Active
}

// screenEdgeGapsFromSettings projects the validated settings into gaps.
func screenEdgeGapsFromSettings(s SettingsSnapshot) screenEdgeGaps {
	return screenEdgeGaps{
		Top:              s.ScreenEdgeGapTop,
		Bottom:           s.ScreenEdgeGapBottom,
		Left:             s.ScreenEdgeGapLeft,
		Right:            s.ScreenEdgeGapRight,
		TopNotch:         s.ScreenEdgeGapTopNotch,
		IgnoreMenuBar:    s.IgnoreMenuBar,
		MainScreenOnly:   s.ScreenEdgeGapsOnMainScreenOnly,
		CombinedDisplays: combinedDisplaysActive(s),
	}
}

// unionVisible returns the smallest rectangle containing every display's
// usable frame.
func unionVisible(displays []Display) Rect {
	minX, minY := displays[0].Visible.X, displays[0].Visible.Y
	maxX, maxY := minX+displays[0].Visible.Width, minY+displays[0].Visible.Height
	for _, d := range displays[1:] {
		v := d.Visible
		minX, minY = min(minX, v.X), min(minY, v.Y)
		maxX, maxY = max(maxX, v.X+v.Width), max(maxY, v.Y+v.Height)
	}
	return Rect{X: minX, Y: minY, Width: maxX - minX, Height: maxY - minY}
}

// ignoreMenuBarVisible extends d's usable frame upward to the top of the
// screen, but not above the bottom of a notch. It is a no-op when the usable
// frame already reaches that limit.
func ignoreMenuBarVisible(d Display) Rect {
	v := d.Visible
	limitY := d.Frame.Y + max(0, d.TopInset)
	if limitY < v.Y {
		v.Height += v.Y - limitY
		v.Y = limitY
	}
	return v
}

// applyScreenEdgeGaps returns displays with each usable Visible rect adjusted
// by g. Frame is never changed. With no effective setting the input slice
// itself is returned; otherwise a new slice is returned and the input is not
// mutated.
//
// CombinedDisplays runs first when there are at least two displays: every usable
// frame becomes the union of all of them. IgnoreMenuBar runs next, on every
// display. An active Todo reservation then narrows the usable frame of its
// display, and it is not limited by MainScreenOnly. Then, for each display the
// gaps apply to (all of them, or only the primary display when g.MainScreenOnly
// is set), the top inset is g.TopNotch instead of g.Top when the display has a
// notch (TopInset != 0) and g.TopNotch is non-negative. A display whose inset
// width or height would fall below minimumGappedVisibleSize keeps the frame it
// had before the gap step, which still includes any menu-bar extension.
func applyScreenEdgeGaps(displays []Display, primary int, g screenEdgeGaps) []Display {
	if g.isZero() {
		return displays
	}
	out := make([]Display, len(displays))
	copy(out, displays)
	if g.CombinedDisplays && len(out) >= 2 {
		union := unionVisible(out)
		for i := range out {
			out[i].Visible = union
		}
	}
	if g.IgnoreMenuBar {
		for i := range out {
			out[i].Visible = ignoreMenuBarVisible(out[i])
		}
	}
	if g.Todo.Active && g.Todo.Display >= 0 && g.Todo.Display < len(out) {
		v := out[g.Todo.Display].Visible
		out[g.Todo.Display].Visible = todoReservedVisible(v, todoSidebarWidthFor(g.Todo.Width, g.Todo.Unit, v.Width), g.Todo.Side)
	}
	for i := range out {
		if g.MainScreenOnly && i != primary {
			continue
		}
		top := g.Top
		if out[i].TopInset != 0 && g.TopNotch >= 0 {
			top = g.TopNotch
		}
		v := out[i].Visible
		inset := Rect{
			X:      v.X + g.Left,
			Y:      v.Y + top,
			Width:  v.Width - g.Left - g.Right,
			Height: v.Height - top - g.Bottom,
		}
		if inset.Width < minimumGappedVisibleSize || inset.Height < minimumGappedVisibleSize {
			continue
		}
		out[i].Visible = inset
	}
	return out
}
