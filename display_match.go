package main

// displayReplay is the outcome of replaying a window's last layout action on
// another display in response to a display-transfer action.
type displayReplay struct {
	target Rect
	// action is the replayed layout action, kept as the window's last action so
	// a further display move replays it again.
	action string
	// subPosition is the sub-position a fresh press of action would record.
	subPosition string
}

// displayMatchDestination returns the ordered index that a display-transfer
// action moves to when that index differs from the current display. Every
// other case reports false, so the ordinary transfer (or its error) applies.
func displayMatchDestination(d ActionDefinition, current, count int) (int, bool) {
	if count < 2 || current < 0 || current >= count {
		return 0, false
	}
	var dest int
	switch d.kind {
	case kindDisplayNext:
		dest = (current + 1) % count
	case kindDisplayPrev:
		dest = (current + count - 1) % count
	case kindDisplayIndex:
		if d.index >= count {
			return 0, false
		}
		dest = d.index
	default:
		return 0, false
	}
	if dest == current {
		return 0, false
	}
	return dest, true
}

// replayableLastAction returns the definition of the window's last layout action
// when that action may be replayed on another display. As upstream, every
// single-window placement replays, including the resize steps, specified sizes and
// moves. Multi-window, stack-cycle and Todo actions act on more than this window,
// a display transfer needs the window's source display to mean anything, and
// restore has no calculation, so those keep the ordinary transfer.
func replayableLastAction(state *historyState) (ActionDefinition, bool) {
	if state.lastAction == "" {
		return ActionDefinition{}, false
	}
	last, ok := LookupAction(state.lastAction)
	if !ok {
		return ActionDefinition{}, false
	}
	switch last.kind {
	case kindMultiWindow, kindStackCycle, kindTodo, kindDisplayNext, kindDisplayPrev, kindDisplayIndex:
		return ActionDefinition{}, false
	}
	return last, true
}

// displayReplaySubPosition returns the sub-position that a fresh press of the
// named action records under the given subsequent mode.
func displayReplaySubPosition(mode SubsequentExecutionMode, name string) string {
	if !subsequentModeEnabled(mode) {
		return ""
	}
	if isTrackedVerticalBandAction(name) || isTrackedVerticalThirdAction(name) ||
		isTrackedCornerThirdAction(name) || isTrackedCornerSixthAction(name) || isTrackedCenterSixthAction(name) ||
		isTrackedGridAction(gridEighthRepeatOrder, name) || isTrackedGridAction(gridNinthRepeatOrder, name) ||
		isTrackedGridAction(gridTwelfthRepeatOrder, name) || isTrackedGridAction(gridSixteenthRepeatOrder, name) {
		return name
	}
	if isTrackedThirdFourthAction(name) {
		return thirdFourthSubPosition(name)
	}
	return ""
}

// displayMatchReplay computes the replay for a display-transfer action when
// attemptMatchOnNextPrevDisplay applies: the window is tracked and unmoved, its
// last action is replayable, and the destination differs from the current
// display, chosen as transferPlacement chooses it. It does not change state.
func (s *actionSession) displayMatchReplay(d ActionDefinition, frame Rect, ds []Display, primary, idx int, state *historyState) (displayReplay, bool) {
	if !s.attemptMatchOnNextPrevDisplay || idx < 0 || !sameFrame(frame, state.lastFrame) {
		return displayReplay{}, false
	}
	last, ok := replayableLastAction(state)
	if !ok {
		return displayReplay{}, false
	}
	ordered := OrderedDisplaysByX(ds, s.screensOrderedByX)
	current := orderedDisplayIndex(ds, ordered, s.currentDisplay(frame, ds, primary))
	dest, ok := displayMatchDestination(d, current, len(ordered))
	if !ok {
		return displayReplay{}, false
	}
	return displayReplay{
		target:      s.placeOnDisplay(frame, ordered[dest].Visible, last),
		action:      state.lastAction,
		subPosition: displayReplaySubPosition(s.subsequentExecutionMode, last.Name),
	}, true
}

// displayMoveTolerance is the edge tolerance transferPlacement passes to transferRect.
const displayMoveTolerance = 4

// centerOn centers window on dest at its own size, spanning dest on any axis
// the window exceeds. It is upstream CenterCalculation, which centerExisting
// already implements identically (including rounding and oversize handling).
func centerOn(window, dest Rect) Rect {
	return centerExisting(window, dest)
}

// relativeOn maps window from source onto dest proportionally, as upstream
// relativePositionedRect does. The mapped rectangle is shifted left or up to
// fit inside dest, then clamped to dest's leading edges. A source without
// positive size returns window unchanged.
func relativeOn(window, source, dest Rect) Rect {
	if source.Width <= 0 || source.Height <= 0 {
		return window
	}
	x := dest.X + (window.X-source.X)/source.Width*dest.Width
	y := dest.Y + (window.Y-source.Y)/source.Height*dest.Height
	w := window.Width / source.Width * dest.Width
	h := window.Height / source.Height * dest.Height
	if x+w > dest.maxX() {
		x = dest.maxX() - w
	}
	if x < dest.X {
		x = dest.X
	}
	if y+h > dest.maxY() {
		y = dest.maxY() - h
	}
	if y < dest.Y {
		y = dest.Y
	}
	return Rect{x, y, w, h}
}

// deemedMaximized reports whether window touches both edges of source on both
// axes within tolerance, using the same test transferAxis applies.
func deemedMaximized(window, source Rect, tolerance float64) bool {
	return touchesBothEdges(window.X, window.Width, source.X, source.Width, tolerance) &&
		touchesBothEdges(window.Y, window.Height, source.Y, source.Height, tolerance)
}

func touchesBothEdges(pos, size, src, srcSize, tol float64) bool {
	start := pos - src
	end := src + srcSize - (pos + size)
	return start <= tol && end <= tol
}

// displayMoveRect decides the placement of a display-transfer action whose
// replay does not apply. changed=false means the ordinary edge-preserving
// transfer applies unchanged. maximized reports that the result is a
// maximize on dest, which the caller records as the window's last action.
func displayMoveRect(window, source, dest Rect, centerAcross, attemptMatch, autoMaximize, lastWasMaximize bool) (target Rect, maximized bool, changed bool) {
	return displayMoveRectWithTolerance(window, source, dest, centerAcross, attemptMatch, autoMaximize, lastWasMaximize, displayMoveTolerance)
}

// displayMoveRectWithTolerance is displayMoveRect with the deemed-maximized
// edge tolerance supplied by the caller.
func displayMoveRectWithTolerance(window, source, dest Rect, centerAcross, attemptMatch, autoMaximize, lastWasMaximize bool, tolerance float64) (target Rect, maximized bool, changed bool) {
	if source.Width <= 0 || source.Height <= 0 || dest.Width <= 0 || dest.Height <= 0 {
		return window, false, false
	}
	if centerAcross {
		switch {
		case attemptMatch:
			return relativeOn(window, source, dest), false, true
		case lastWasMaximize && autoMaximize:
			return dest, true, true
		default:
			return centerOn(window, dest), false, true
		}
	}
	if deemedMaximized(window, source, tolerance) {
		// Upstream NextPrevDisplayCalculation: a window deemed maximized follows
		// autoMaximize, maximizing on the destination or else centering.
		if autoMaximize {
			return dest, true, true
		}
		return centerOn(window, dest), false, true
	}
	return window, false, false
}

// displayMoveTarget resolves the destination of a display-transfer action and
// applies displayMoveRect to it. ok is false unless a valid destination on a
// different display exists and the rules change the placement; the caller then
// uses the ordinary transfer or its error. It does not change state.
func (s *actionSession) displayMoveTarget(d ActionDefinition, frame Rect, ds []Display, primary int, lastWasMaximize bool) (target Rect, maximized, ok bool) {
	if len(ds) == 0 {
		return Rect{}, false, false
	}
	ordered := OrderedDisplaysByX(ds, s.screensOrderedByX)
	current := orderedDisplayIndex(ds, ordered, s.currentDisplay(frame, ds, primary))
	dest, ok := displayMatchDestination(d, current, len(ordered))
	if !ok {
		return Rect{}, false, false
	}
	target, maximized, changed := displayMoveRectWithTolerance(frame, ordered[current].Visible, ordered[dest].Visible,
		s.centerAcrossDisplays, s.attemptMatchOnNextPrevDisplay, !s.disableAutoMaximize, lastWasMaximize, s.displayTolerance())
	return target, maximized, changed
}
