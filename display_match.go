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

// replayableLastAction returns the definition of the window's last layout
// action when that action may be replayed on another display. Moves, multi-window
// actions, resizes, specified sizes, restores and display transfers are not replayed.
func replayableLastAction(state *historyState) (ActionDefinition, bool) {
	if state.lastAction == "" {
		return ActionDefinition{}, false
	}
	last, ok := LookupAction(state.lastAction)
	if !ok || !cycleMonitorEligible(last) || last.kind == kindMove || last.kind == kindMultiWindow {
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
	current := orderedDisplayIndex(ds, ordered, BestDisplay(frame, ds, primary))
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
