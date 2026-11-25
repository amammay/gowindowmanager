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
	// Dock is the Dock reading used to correct the combined frame, as
	// upstream's adjustedVisibleFrame corrects the union against the Dock; it
	// matters only while CombinedDisplays is set.
	Dock combinedDock
	// Todo reserves the Todo sidebar on one display; see todoReservation.
	Todo todoReservation
	// Stage reserves the Stage Manager strip on each display that shows one; see
	// stageReservation.
	Stage stageReservation
}

// combinedDock is a reading of the Dock for the combined display frame. Known is
// false when the Dock's frame could not be read, which leaves the union
// uncorrected.
type combinedDock struct {
	Frame    Rect
	Known    bool
	AutoHide bool
}

// combinedDockFunc reads the Dock for combined display mode. It is a variable
// so tests can substitute the native query.
var combinedDockFunc = func() combinedDock {
	frame, known, autoHide := dockInfoCached()
	return combinedDock{Frame: frame, Known: known, AutoHide: autoHide}
}

// stageReservation is the Stage Manager strip's share of a display's usable frame,
// as upstream's adjustedVisibleFrame reserves it. The strip is reserved on each
// display whose strip is visible, before the Todo sidebar, and it is not limited by
// MainScreenOnly. Center placements skip it unless AlwaysAccount is set, as upstream's
// CenterCalculation does; forPlacement sets Skip for them.
type stageReservation struct {
	// Size is stageSize: a value below 1 is a fraction of the usable width, and any
	// other positive value is points. Zero disables the reservation.
	Size float64
	// AlwaysAccount is alwaysAccountForStage.
	AlwaysAccount bool
	// Skip is set for a placement that ignores the strip.
	Skip bool
}

// active reports whether the reservation applies to a placement.
func (r stageReservation) active() bool {
	return r.Size > 0 && !r.Skip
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
// the displays are not combined, no Todo sidebar is reserved and no Stage Manager
// strip is reserved.
func (g screenEdgeGaps) isZero() bool {
	return g.Top == 0 && g.Bottom == 0 && g.Left == 0 && g.Right == 0 && g.TopNotch < 0 && !g.IgnoreMenuBar && !g.CombinedDisplays && !g.Todo.Active && !g.Stage.active()
}

// centerKind reports whether an action kind is a center placement: center and
// center-prominently, which ignore the Stage Manager strip unless
// alwaysAccountForStage is set.
func centerKind(kind actionKind) bool {
	return kind == kindCenter || kind == kindCenterProminent
}

// isCenterAction reports whether the named action is a center placement.
func isCenterAction(action string) bool {
	d, ok := LookupAction(action)
	return ok && centerKind(d.kind)
}

// forPlacement returns g for a placement, which ignores the Stage Manager strip when
// it is a center placement and alwaysAccountForStage is off, as upstream's
// CenterCalculation and CenterProminentlyCalculation do.
func (g screenEdgeGaps) forPlacement(center bool) screenEdgeGaps {
	g.Stage.Skip = center && !g.Stage.AlwaysAccount
	return g
}

// screenEdgeGapsFromSettings projects the validated settings into gaps.
func screenEdgeGapsFromSettings(s SettingsSnapshot) screenEdgeGaps {
	combined := combinedDisplaysActive(s)
	var dock combinedDock
	if combined {
		dock = combinedDockFunc()
	}
	return screenEdgeGaps{
		Top:              s.ScreenEdgeGapTop,
		Bottom:           s.ScreenEdgeGapBottom,
		Left:             s.ScreenEdgeGapLeft,
		Right:            s.ScreenEdgeGapRight,
		TopNotch:         s.ScreenEdgeGapTopNotch,
		IgnoreMenuBar:    s.IgnoreMenuBar,
		MainScreenOnly:   s.ScreenEdgeGapsOnMainScreenOnly,
		CombinedDisplays: combined,
		Dock:             dock,
		Stage:            stageReservation{Size: s.StageSize, AlwaysAccount: s.AlwaysAccountForStage},
	}
}

// applyStageReservation narrows the usable frame of each display whose Stage Manager
// strip is visible, in place. The strip's side and visibility come from the system
// through stageStripState; nothing changes when Stage Manager does not show a strip.
func applyStageReservation(out []Display, stageSize float64) {
	side, visible, ok := stageStripState(out)
	if !ok {
		return
	}
	for i := range out {
		if i < len(visible) && visible[i] {
			out[i].Visible = stageReservedVisible(out[i].Visible, stageSize, side)
		}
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

// unionFrames returns the smallest rectangle containing every display's frame.
func unionFrames(displays []Display) Rect {
	minX, minY := displays[0].Frame.X, displays[0].Frame.Y
	maxX, maxY := minX+displays[0].Frame.Width, minY+displays[0].Frame.Height
	for _, d := range displays[1:] {
		f := d.Frame
		minX, minY = min(minX, f.X), min(minY, f.Y)
		maxX, maxY = max(maxX, f.X+f.Width), max(maxY, f.Y+f.Height)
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
// IgnoreMenuBar runs first, on every display, as upstream corrects each screen's
// frame before combining. CombinedDisplays runs next: every usable frame becomes the
// union of all of them, corrected for the Dock against the combined screen frame. With
// one display the union is that display's own frame, and the Dock correction still runs,
// as upstream's adjustedVisibleFrame runs it for any number of screens. An active Stage Manager reservation narrows the usable frame of each
// display whose strip is visible, as applyStageReservation describes. An active Todo
// reservation then narrows the usable frame of its display, and it is not limited by
// MainScreenOnly. Then, for each display the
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
	if g.IgnoreMenuBar {
		for i := range out {
			out[i].Visible = ignoreMenuBarVisible(out[i])
		}
	}
	if g.CombinedDisplays && len(out) > 0 {
		union := unionVisible(out)
		// Upstream corrects the union for the Dock once more, against the
		// combined screen frame alone, since the per-display corrections
		// each saw only their own screen.
		var dockFrame *Rect
		if g.Dock.Known {
			f := g.Dock.Frame
			dockFrame = &f
		}
		union = correctedDisplayVisible(unionFrames(out), union, []Rect{unionFrames(out)}, dockFrame, g.Dock.AutoHide)
		for i := range out {
			out[i].Visible = union
		}
	}
	if g.Stage.active() {
		applyStageReservation(out, g.Stage.Size)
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
