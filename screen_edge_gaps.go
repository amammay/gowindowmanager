package main

// screenEdgeGaps insets each display's usable (visible) frame, mirroring
// upstream Rectangle's NSScreen.adjustedVisibleFrame. Values are points. Top
// and Bottom move the usable frame's top and bottom edges inward, using this
// repo's Y-down coordinates where the top edge is at Y. Negative values extend
// the usable frame.
type screenEdgeGaps struct {
	Top, Bottom, Left, Right float64
	// MainScreenOnly limits the gaps to the primary display.
	MainScreenOnly bool
}

// minimumGappedVisibleSize is the smallest usable width or height a display may
// keep after gaps. A display whose inset would fall below it keeps its
// unadjusted visible frame. This guard deliberately differs from upstream.
const minimumGappedVisibleSize = 1.0

// isZero reports whether no edge carries a non-zero gap.
func (g screenEdgeGaps) isZero() bool {
	return g.Top == 0 && g.Bottom == 0 && g.Left == 0 && g.Right == 0
}

// screenEdgeGapsFromSettings projects the validated settings into gaps.
func screenEdgeGapsFromSettings(s SettingsSnapshot) screenEdgeGaps {
	return screenEdgeGaps{
		Top:            s.ScreenEdgeGapTop,
		Bottom:         s.ScreenEdgeGapBottom,
		Left:           s.ScreenEdgeGapLeft,
		Right:          s.ScreenEdgeGapRight,
		MainScreenOnly: s.ScreenEdgeGapsOnMainScreenOnly,
	}
}

// applyScreenEdgeGaps returns displays with each usable Visible rect inset by
// g. Frame is never changed. With no non-zero gap the input slice itself is
// returned; otherwise a new slice is returned and the input is not mutated.
// Only the display at primary is adjusted when g.MainScreenOnly is set. A
// display whose inset width or height would fall below minimumGappedVisibleSize
// is left unadjusted.
func applyScreenEdgeGaps(displays []Display, primary int, g screenEdgeGaps) []Display {
	if g.isZero() {
		return displays
	}
	out := make([]Display, len(displays))
	copy(out, displays)
	for i := range out {
		if g.MainScreenOnly && i != primary {
			continue
		}
		v := out[i].Visible
		inset := Rect{
			X:      v.X + g.Left,
			Y:      v.Y + g.Top,
			Width:  v.Width - g.Left - g.Right,
			Height: v.Height - g.Top - g.Bottom,
		}
		if inset.Width < minimumGappedVisibleSize || inset.Height < minimumGappedVisibleSize {
			continue
		}
		out[i].Visible = inset
	}
	return out
}
