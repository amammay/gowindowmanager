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
	return performOneShotPlacement(action, settings, oneShotPlacementDeps{
		open:           func() (historyWindow, error) { return openFocused() },
		displays:       displays,
		cursorLocation: cursorLocation,
		warpCursor:     warpCursor,
		todoNative:     newTodoNative(),
	}, outcome)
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

// oneShotPlacementDeps supplies the window and environment for a one-shot action.
// open and displays are required. Nil optional collaborators disable their effects;
// the production caller explicitly supplies native cursor and Todo implementations.
type oneShotPlacementDeps struct {
	open           func() (historyWindow, error)
	displays       func() ([]Display, int, error)
	cursorLocation func() (float64, float64, bool)
	warpCursor     func(x, y float64) bool
	// todoNative reserves the sidebar, except when placing the Todo window itself.
	todoNative todoNative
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
func performOneShotPlacement(action string, settings SettingsSnapshot, deps oneShotPlacementDeps, outcome *placementOutcome) error {
	if action == "restore" {
		return fmt.Errorf("restore requires a configured shortcut during a running listener session; one-shot commands have no placement history")
	}
	if !IsAction(action) {
		return fmt.Errorf("invalid action: %s", action)
	}
	window, err := deps.open()
	if err != nil {
		return err
	}
	defer window.Close()
	if err := checkApplicationAllowed(window, settings.DisabledApps); err != nil {
		return err
	}
	ds, primary, err := deps.displays()
	if err != nil {
		return err
	}
	session := newActionSession(settings)
	session.cursorLocation = deps.cursorLocation
	session.warpCursor = deps.warpCursor
	session.todoNative = deps.todoNative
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
