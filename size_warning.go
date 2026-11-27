package main

import (
	"errors"
	"math"
)

// sizeWarningTolerance is the amount, in points, by which the achieved size may
// exceed the requested size before upstream WindowSizeConstraint reports it.
const sizeWarningTolerance = 1

// sizeWarningCharacterCellTolerance is upstream WindowSizeConstraint.characterCellTolerance:
// terminals size their windows in whole character cells, so a window can end up as much as
// a cell larger than requested even though it could be made smaller.
const sizeWarningCharacterCellTolerance = 40

// sizeWarningCharacterCellBundleIDs is upstream WindowSizeConstraint.characterCellBundleIds:
// the terminals that size their windows in whole character cells.
var sizeWarningCharacterCellBundleIDs = map[string]bool{
	"com.apple.Terminal":     true,
	"com.googlecode.iterm2":  true,
	"com.mitchellh.ghostty":  true,
	"net.kovidgoyal.kitty":   true,
	"org.alacritty":          true,
	"com.github.wez.wezterm": true,
}

// sizeWarningNative shows the minimum window size notice and hides it. Show takes
// the visible frame of the display the placement landed on, in the flipped,
// top-left-origin space the placements use. The notice dismisses itself after
// three seconds. Hide removes it at once.
type sizeWarningNative interface {
	Show(visible Rect)
	Hide()
}

// windowSizeConstraintExceeded ports upstream WindowSizeConstraint.isExceeded. It
// reports whether the achieved frame is wider or taller than the requested one by
// more than sizeWarningTolerance, for an action that resizes and two valid rects.
func windowSizeConstraintExceeded(requested, actual Rect, actionResizes bool) bool {
	return windowSizeConstraintExceededBy(requested, actual, actionResizes, sizeWarningTolerance)
}

// windowSizeConstraintExceededBy is windowSizeConstraintExceeded with the tolerance
// supplied by the caller.
func windowSizeConstraintExceededBy(requested, actual Rect, actionResizes bool, tolerance float64) bool {
	if !actionResizes || !validSizeWarningRect(requested) || !validSizeWarningRect(actual) {
		return false
	}
	return actual.Width > requested.Width+tolerance || actual.Height > requested.Height+tolerance
}

// windowSizeConstraintExceededForApp ports upstream 2.0.5 WindowSizeConstraint.isExceeded
// with a bundle id: a terminal that sizes its windows in character cells may exceed the
// requested size by up to sizeWarningCharacterCellTolerance. bundleID is read only once
// the window is larger than requested, since it is a cross-process lookup upstream.
func windowSizeConstraintExceededForApp(requested, actual Rect, actionResizes bool, bundleID func() (string, bool)) bool {
	if !windowSizeConstraintExceeded(requested, actual, actionResizes) {
		return false
	}
	if bundleID != nil {
		if id, ok := bundleID(); ok && sizeWarningCharacterCellBundleIDs[id] {
			return windowSizeConstraintExceededBy(requested, actual, actionResizes, sizeWarningCharacterCellTolerance)
		}
	}
	return true
}

// sizeWarningBundleID returns a lazy bundle id lookup for w, or nil when w has none.
func sizeWarningBundleID(w any) func() (string, bool) {
	if id, ok := w.(interface{ AppBundleID() (string, bool) }); ok {
		return id.AppBundleID
	}
	return nil
}

// validSizeWarningRect ports the isValid check of upstream WindowSizeConstraint: a
// rect with finite origin and size and a positive width and height.
func validSizeWarningRect(r Rect) bool {
	for _, v := range []float64{r.X, r.Y, r.Width, r.Height} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return r.Width > 0 && r.Height > 0
}

// sizeWarningActionResizes reports whether upstream's WindowAction.resizes is true
// for action. That is actionResizes, except restore: upstream's restore is not one
// of the cases that return false, so it resizes, and the catalogue omits it.
func sizeWarningActionResizes(action string, resizeOnDirectionalMove bool) bool {
	if action == "restore" {
		return true
	}
	return actionResizes(action, resizeOnDirectionalMove)
}

// achievedWriter is a window whose write reports the frame the window reached,
// read back after the write. A write the application constrained returns the
// same frame inside a *constrainedPlacementError.
type achievedWriter interface {
	ApplyAchieved(Rect) (Rect, error)
}

// orderedAchievedWriter is an achievedWriter that also chooses the write order: size
// first, or position first. Upstream's ImmediateFrameOrder picks it per write.
type orderedAchievedWriter interface {
	ApplyAchievedOrdered(target Rect, sizeFirst bool) (Rect, error)
}

// writeAchievedFrameOrdered writes target to w in the chosen order and returns the
// frame the window reached. A window without an ordered write takes writeAchievedFrame.
func writeAchievedFrameOrdered(w historyWindow, target Rect, sizeFirst bool) (Rect, error) {
	if ow, ok := w.(orderedAchievedWriter); ok {
		return ow.ApplyAchievedOrdered(target, sizeFirst)
	}
	return writeAchievedFrame(w, target)
}

// writeAchievedFrame writes target to w and returns the frame the window reached. A
// window without a read-back reports target on success, and the constrained
// error's frame when the application constrained the write.
func writeAchievedFrame(w historyWindow, target Rect) (Rect, error) {
	if aw, ok := w.(achievedWriter); ok {
		return aw.ApplyAchieved(target)
	}
	err := w.Apply(target)
	var constrained *constrainedPlacementError
	if errors.As(err, &constrained) {
		return constrained.Actual, err
	}
	return target, err
}

// hideSizeWarning removes the notice at the start of every action, as upstream's
// WindowManager.execute does. It also invalidates pending notices from earlier actions.
func (s *actionSession) hideSizeWarning() {
	s.sizeWarningGeneration++
	if s.sizeWarning != nil {
		s.sizeWarning.Hide()
	}
}

// postProcessSizeWarning shows the notice on the display the placement targets
// when the setting is on and the achieved frame exceeds the requested one, as
// upstream's postProcess does. requested is the target including gaps; ds and
// primary locate the destination display; bundleID, when set, identifies a terminal
// window. Without displays nothing is shown.
func (s *actionSession) postProcessSizeWarning(resizes bool, requested, achieved Rect, ds []Display, primary int, bundleID func() (string, bool)) {
	if !s.showSizeWarning || s.sizeWarning == nil || len(ds) == 0 {
		return
	}
	if !windowSizeConstraintExceededForApp(requested, achieved, resizes, bundleID) {
		return
	}
	s.sizeWarning.Show(ds[BestDisplay(requested, ds, primary)].Visible)
}
