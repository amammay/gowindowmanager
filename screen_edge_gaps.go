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
}

// minimumGappedVisibleSize is the smallest usable width or height a display may
// keep after gaps. A display whose inset would fall below it keeps its
// unadjusted visible frame. This guard deliberately differs from upstream.
const minimumGappedVisibleSize = 1.0

// isZero reports whether the gaps leave every display unchanged: no edge
// carries a non-zero gap, no notch gap is set and the menu bar is not ignored.
func (g screenEdgeGaps) isZero() bool {
	return g.Top == 0 && g.Bottom == 0 && g.Left == 0 && g.Right == 0 && g.TopNotch < 0 && !g.IgnoreMenuBar
}

// screenEdgeGapsFromSettings projects the validated settings into gaps.
func screenEdgeGapsFromSettings(s SettingsSnapshot) screenEdgeGaps {
	return screenEdgeGaps{
		Top:            s.ScreenEdgeGapTop,
		Bottom:         s.ScreenEdgeGapBottom,
		Left:           s.ScreenEdgeGapLeft,
		Right:          s.ScreenEdgeGapRight,
		TopNotch:       s.ScreenEdgeGapTopNotch,
		IgnoreMenuBar:  s.IgnoreMenuBar,
		MainScreenOnly: s.ScreenEdgeGapsOnMainScreenOnly,
	}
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
// IgnoreMenuBar runs first, on every display. Then, for each display the gaps
// apply to (all of them, or only the primary display when g.MainScreenOnly is
// set), the top inset is g.TopNotch instead of g.Top when the display has a
// notch (TopInset != 0) and g.TopNotch is non-negative. A display whose inset
// width or height would fall below minimumGappedVisibleSize keeps the frame it
// had before the gap step, which still includes any menu-bar extension.
func applyScreenEdgeGaps(displays []Display, primary int, g screenEdgeGaps) []Display {
	if g.isZero() {
		return displays
	}
	out := make([]Display, len(displays))
	copy(out, displays)
	if g.IgnoreMenuBar {
		for i := range out {
			out[i].Visible = ignoreMenuBarVisible(out[i])
		}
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
