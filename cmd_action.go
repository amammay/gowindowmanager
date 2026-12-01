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
	session.todoWindow.native = todo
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
	if err := checkOneShotAction(action); err != nil {
		return err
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
	session := newOneShotSession(settings, deps)
	ds = session.oneShotDisplays(settings, action, window, ds, primary)
	p := &oneShotPlacement{
		session: session,
		window:  window,
		action:  action,
		ds:      ds,
		primary: primary,
		before:  window.Frame(),
		outcome: outcome,
	}
	if err := p.planTarget(); err != nil {
		return err
	}
	if outcome != nil {
		outcome.RequestedFrame = placementFrameFrom(p.target)
	}
	fixedSize := p.fitFixedSize()
	if err := p.writeTarget(fixedSize); err != nil {
		return err
	}
	session.warpCursorAfter(p.before, p.target, p.ds, p.primary, false)
	return nil
}

// checkOneShotAction rejects an action a one-shot command cannot run. restore needs
// the listener's placement history, and an unknown name is not an action.
func checkOneShotAction(action string) error {
	if action == "restore" {
		return fmt.Errorf("restore requires a configured shortcut during a running listener session; one-shot commands have no placement history")
	}
	if !IsAction(action) {
		return fmt.Errorf("invalid action: %s", action)
	}
	return nil
}

// newOneShotSession is the action session a one-shot placement plans with, wired
// to the native collaborators the deps supply.
func newOneShotSession(settings SettingsSnapshot, deps oneShotPlacementDeps) *actionSession {
	session := newActionSession(settings)
	session.cursorLocation = deps.cursorLocation
	session.warpCursor = deps.warpCursor
	session.todoWindow.native = deps.todoNative
	session.overlapNative = newStackCycleNative()
	return session
}

// oneShotDisplays gives the one-shot placement its displays. The screen-edge gaps
// are applied to them, with the Todo reservation taken for the window, and the
// cursor display is resolved. A display action counts from the window's display,
// as upstream 2.0.5 ScreenSelector does.
func (s *actionSession) oneShotDisplays(settings SettingsSnapshot, action string, window historyWindow, ds []Display, primary int) []Display {
	gaps := screenEdgeGapsFromSettings(settings).forPlacement(isCenterAction(action))
	gaps.Todo = s.todoReservationFor(ds, primary, window)
	ds = applyScreenEdgeGaps(ds, primary, gaps)
	s.resolveCursorDisplay(ds)
	if d, ok := LookupAction(action); ok && displayActionKind(d.kind) {
		s.display.cursor = displayIndex{}
	}
	return ds
}

// oneShotPlacement is one one-shot placement in flight: the window, the session
// that plans it, the displays it lands on and the frames it moves between.
type oneShotPlacement struct {
	session *actionSession
	window  historyWindow
	action  string
	ds      []Display
	primary int
	before  Rect
	// initial is the static target, before the resulting-action and fixed-size
	// adjustments. The realigned retry aligns inside the zone it names.
	initial Rect
	target  Rect
	outcome *placementOutcome
}

// planTarget sets the static target and then applies the finished placement
// target, which carries the gaps and the resulting action.
func (p *oneShotPlacement) planTarget() error {
	target, err := p.session.staticPlacement(p.before, p.ds, p.primary, p.action)
	if err != nil {
		return err
	}
	p.initial = target
	p.target = p.session.finishPlacementTarget(p.window, p.action, p.session.oneShotResultingAction(p.before, p.ds, p.primary, p.action), target, p.ds, p.primary)
	return nil
}

// fitFixedSize aligns the target for a window that cannot resize, or a system
// dialog, as upstream's fixed-size mover does: the window keeps its size and sits
// inside the requested zone before the write. It reports whether that applied.
func (p *oneShotPlacement) fitFixedSize() bool {
	target, fixedSize := p.session.fixedSizeTarget(p.window, p.action, p.initial, p.target, p.before, p.ds, p.primary)
	p.target = target
	return fixedSize
}

// writeTarget writes the target in the order upstream's ImmediateFrameOrder picks
// from the window's frame before the write. A realigned retry keeps size first.
// It records the fixed-size outcome when the window took that mover.
func (p *oneShotPlacement) writeTarget(fixedSize bool) error {
	sizeFirst := p.session.immediateWriteSizeFirst(p.action, p.before, p.target, p.ds, p.primary)
	writeErr := p.write(p.target, sizeFirst)
	if writeErr != nil {
		realignWrite := func(frame Rect) error { return p.write(frame, true) }
		var realigned Rect
		if realigned, writeErr = p.session.realignConstrained(realignWrite, writeErr, p.action, p.initial, p.target, p.ds, p.primary); writeErr == nil {
			p.target = realigned
		}
	}
	if fixedSize {
		p.outcome.recordFixedSize(writeErr)
	}
	return writeErr
}

// write writes one frame in the given order and records the frame it achieved and
// the constraint it hit on the outcome.
func (p *oneShotPlacement) write(frame Rect, sizeFirst bool) error {
	achieved, err := writeAchievedFrameOrdered(p.window, frame, sizeFirst)
	if p.outcome != nil {
		_, verifiesFrame := p.window.(achievedWriter)
		p.outcome.ObservedFrame = nil
		if verifiesFrame && err == nil {
			p.outcome.ObservedFrame = placementFrameFrom(achieved)
		}
		p.outcome.recordConstraint(err)
	}
	return err
}
