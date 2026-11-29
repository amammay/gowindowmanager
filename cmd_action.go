package main

import "fmt"

// parseActionCommand reads an action name, or restore, with an optional --config.
func parseActionCommand(args []string) (string, error) {
	known := args[0] == "restore" || IsAction(args[0])
	if len(args) == 3 && args[1] == "--config" && args[2] != "" && known {
		return args[2], nil
	}
	if len(args) != 1 || !known {
		return "", invalidArguments()
	}
	return "", nil
}

// runActionCommand loads the settings and runs one action.
func runActionCommand(name string, call commandCall) error {
	call.outcome.setAction(name)
	settings, err := loadListenerConfig(call.configPath)
	if err != nil {
		return err
	}
	return call.action(name, settings)
}

func performAction(action string, settings SettingsSnapshot, outcome *placementOutcome) error {
	if d, ok := LookupAction(action); ok && d.kind == kindMultiWindow {
		return performMultiWindowOneShot(action, settings, func() (historyWindow, error) { return openFocused() }, displays, newTodoNative())
	}
	if d, ok := LookupAction(action); ok && d.kind == kindStackCycle {
		return performStackCycleOneShotWithTodo(d.direction == "forward", settings, func() (historyWindow, error) { return openFocused() }, newStackCycleNative(), newTodoNative())
	}
	if d, ok := LookupAction(action); ok && d.kind == kindTodo {
		return performTodoOneShot(settings, func() (historyWindow, error) { return openFocused() }, displays, newTodoNative())
	}
	return performOneShotPlacement(action, settings, func() (historyWindow, error) { return openFocused() }, displays, cursorLocation, warpCursor, newTodoNative(), outcome)
}

// performMultiWindowOneShot runs a multi-window action as a one-shot command. A
// fresh session has no earlier stage, so no grid state or Todo window is
// remembered, and the Todo window is found again by the lookup.
func performMultiWindowOneShot(action string, settings SettingsSnapshot, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), todo todoNative) error {
	session := newActionSession(settings)
	session.open = open
	session.displays = getDisplays
	session.todoNative = todo
	return session.arrangeMultiWindow(action, settings.DisabledApps, cascadeDelta(settings.CascadeAllDeltaSize), screenEdgeGapsFromSettings(settings))
}

func performOneShotAction(action string, settings SettingsSnapshot, open func() (historyWindow, error), getDisplays func() ([]Display, int, error)) error {
	return performOneShotActionWithCursor(action, settings, open, getDisplays, cursorLocation)
}

// performOneShotActionWithCursor is performOneShotAction with the mouse-location
// query supplied, so tests can place the cursor. The query is consulted only
// when useCursorScreenDetection is enabled.
func performOneShotActionWithCursor(action string, settings SettingsSnapshot, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), cursor func() (float64, float64, bool)) error {
	return performOneShotActionWithWarp(action, settings, open, getDisplays, cursor, warpCursor)
}

// performOneShotActionWithWarp is performOneShotActionWithCursor with the cursor
// warp supplied as well. Only moveCursorAcrossDisplays can warp here, since a
// one-shot command is not a keyboard-shortcut source. It has no Todo source, so
// the Todo sidebar is not reserved.
func performOneShotActionWithWarp(action string, settings SettingsSnapshot, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), cursor func() (float64, float64, bool), warp func(x, y float64) bool) error {
	return performOneShotActionWithTodo(action, settings, open, getDisplays, cursor, warp, nil)
}

// performOneShotActionWithTodo is performOneShotActionWithWarp with the Todo
// source supplied. The Todo sidebar is reserved on its display, unless the
// focused window is the Todo window itself. A nil source reserves nothing.
func performOneShotActionWithTodo(action string, settings SettingsSnapshot, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), cursor func() (float64, float64, bool), warp func(x, y float64) bool, todo todoNative) error {
	return performOneShotPlacement(action, settings, open, getDisplays, cursor, warp, todo, nil)
}

// performOneShotPlacement places the focused window once, with no session
// history. It shares the listener's stages where the two behave alike
// (staticPlacement, finishPlacementTarget, fixedSizeTarget, realignConstrained)
// and deliberately differs from performWindow where it does not:
//   - it has no history, so no restore, action groups, repeat modes, display
//     replay, cooperative move or animation, and it always takes the static
//     placement;
//   - it reads the displays once and applies the screen-edge gaps to them
//     directly, rather than through placementDisplays;
//   - the gaps take oneShotResultingAction, not the listener's resulting action;
//   - its realigned retry is an ordered size-first write that records every write
//     on the outcome, where writePlacementImmediately retries through Apply and
//     records the realignment's final error;
//   - it shows no size warning, and its cursor warp is never a keyboard one.
func performOneShotPlacement(action string, settings SettingsSnapshot, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), cursor func() (float64, float64, bool), warp func(x, y float64) bool, todo todoNative, outcome *placementOutcome) error {
	if action == "restore" {
		return fmt.Errorf("restore requires a configured shortcut during a running listener session; one-shot commands have no placement history")
	}
	if !IsAction(action) {
		return fmt.Errorf("invalid action: %s", action)
	}
	window, err := open()
	if err != nil {
		return err
	}
	defer window.Close()
	if err := checkApplicationAllowed(window, settings.DisabledApps); err != nil {
		return err
	}
	ds, primary, err := getDisplays()
	if err != nil {
		return err
	}
	session := newActionSession(settings)
	session.cursorLocation = cursor
	session.warpCursor = warp
	session.todoNative = todo
	session.overlapNative = newStackCycleNative()
	gaps := screenEdgeGapsFromSettings(settings).forPlacement(isCenterAction(action))
	gaps.Todo = session.todoReservationFor(ds, primary, window)
	ds = applyScreenEdgeGaps(ds, primary, gaps)
	session.resolveCursorDisplay(ds)
	if d, ok := LookupAction(action); ok && displayActionKind(d.kind) {
		// Display actions count from the window's display, as upstream 2.0.5 ScreenSelector.
		session.cursorResolved = false
	}
	before := window.Frame()
	target, err := session.staticPlacement(before, ds, primary, action)
	if err != nil {
		return err
	}
	initial := target
	target = session.finishPlacementTarget(window, action, session.oneShotResultingAction(before, ds, primary, action), target, ds, primary)
	if outcome != nil {
		outcome.RequestedFrame = placementFrameFrom(target)
	}
	// A window that cannot resize, or a system dialog, takes upstream's fixed-size
	// mover in a single write, as in the listener: it keeps its size and is aligned
	// inside the requested zone before the write.
	target, fixedSize := session.fixedSizeTarget(window, action, initial, target, before, ds, primary)
	// The first write takes the order upstream's ImmediateFrameOrder picks from the
	// window's frame before the write. A realigned retry keeps size first.
	sizeFirst := session.immediateWriteSizeFirst(action, before, target, ds, primary)
	write := func(frame Rect, sizeFirst bool) error {
		achieved, err := writeAchievedFrameOrdered(window, frame, sizeFirst)
		if outcome != nil {
			_, verifiesFrame := window.(achievedWriter)
			outcome.ObservedFrame = nil
			if verifiesFrame && err == nil {
				outcome.ObservedFrame = placementFrameFrom(achieved)
			}
			outcome.recordConstraint(err)
		}
		return err
	}
	writeErr := write(target, sizeFirst)
	if writeErr != nil {
		realignWrite := func(frame Rect) error { return write(frame, true) }
		var realigned Rect
		if realigned, writeErr = session.realignConstrained(realignWrite, writeErr, action, initial, target, ds, primary); writeErr == nil {
			target = realigned
		}
	}
	if fixedSize {
		outcome.recordFixedSize(writeErr)
	}
	if writeErr != nil {
		return writeErr
	}
	session.warpCursorAfter(before, target, ds, primary, false)
	return nil
}
