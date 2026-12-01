package main

import (
	"fmt"
	"github.com/amammay/gowindowmanager/internal/coop"
	"strings"

	"github.com/amammay/gowindowmanager/internal/winanim"
)

// actionSession owns retained window identities and all history for one listener run.
// Configuration can be replaced without rebuilding its collaborators or runtime state.
type actionSession struct {
	actionSessionConfiguration
	actionSessionDependencies
	actionSessionRuntime
}

// actionSessionDependencies holds injected collaborators, which survive reloads.
type actionSessionDependencies struct {
	reportPlacement func(*placementOutcome, error)
	frontmostBundle func() (string, bool)
	open            func() (historyWindow, error)
	displays        func() ([]Display, int, error)
	// cooperativeWindows is available only in listener sessions.
	cooperativeWindows   coopWindowSource
	activeAppArrangement func(string, []string, float64, screenEdgeGaps) error
	// cursorLocation uses display-frame coordinates. Nil disables cursor selection.
	cursorLocation func() (float64, float64, bool)
	// Nil cursor, Mission Control and log sinks disable their respective effects.
	warpCursor           func(x, y float64) bool
	missionControlActive func() bool
	logf                 func(format string, args ...any)
	// A nil window source disables the overlap features.
	overlapNative overlapWindowNative
	// sizeWarning is nil for one-shot commands and sessions without a native panel.
	sizeWarning sizeWarningNative
	// animationAccessibility reports Reduce Motion, VoiceOver or Switch Control.
	// Nil reports none, so animation remains eligible.
	animationAccessibility func() bool
	// Nil means displays share Spaces.
	separateSpaces func() bool
}

// actionSessionRuntime holds history and operations that outlive a single action.
type actionSessionRuntime struct {
	states []*historyState
	// Learned split fractions intentionally survive settings reloads.
	sideRatios *activeSideSplitRatios
	// Bounds equality validates reused display indices. No window handles are kept.
	gridStates map[int]gridState
	// cursorIndex is meaningful only while cursorResolved is true.
	cursorIndex    int
	cursorResolved bool
	// stack is the stacked-window cycle: its window source and the walk kept
	// between presses. A nil source disables the cycle.
	stack stackCycler
	// todoWindow is the Todo application's window source and the remembered Todo
	// window, kept only while the Todo application stays the same. A nil source
	// disables the Todo features.
	todoWindow todoWindowTracker
	// forcedDisplay overrides cursor and window display selection during performSnap.
	forcedDisplay    int
	forcedDisplaySet bool
	// The animator survives reloads; nil keeps placements immediate.
	animator *winanim.Animator
	// Effective Todo mode can differ from the settings-file baseline above.
	todoModeOn bool
	// Invalidates a pending notice when a newer action starts.
	sizeWarningGeneration uint64
}

// arrangeMultiWindow runs a multi-window action for the listener. Successful
// placements clear repeat state as batch placements do, and tile-rows and
// tile-columns advance the retained stage of the focused display.
//
// The Todo sidebar, when reserved, is filled into the gaps here, since the
// reservation depends on the loaded displays. A multi-window action acts on many
// windows, so no window is exempt from the reservation (actedOn is nil). The
// Todo window is excluded from the candidates whenever the todo setting is on.
func (s *actionSession) arrangeMultiWindow(action string, disabledApps []string, cascadeDelta float64, gaps screenEdgeGaps) error {
	// Batch placements are synchronous and can overwrite the animated window.
	if s.animator != nil {
		s.animator.Cancel()
	}
	getDisplays := s.displays
	var exclude windowExclusion
	gaps.Todo = todoReservation{}
	if s.displays != nil {
		ds, primary, err := s.displays()
		getDisplays = func() ([]Display, int, error) { return ds, primary, err }
		if err == nil {
			if info, ok := s.todoWindowInfoFor(); ok {
				gaps.Todo = s.todoReservationOn(info, ds, primary, false)
				exclude = excludeTodoWindow(s.todoWindow.native, info.id)
			}
		}
	}
	return performMultiWindowActionExcluding(multiWindowRequest{
		action:       action,
		disabledApps: disabledApps,
		cascadeDelta: cascadeDelta,
		gaps:         gaps,
		open:         s.open,
		getDisplays:  getDisplays,
		applied:      s.recordBatchPlacement,
		grid:         s.gridOptions(),
		exclude:      exclude,
	})
}

// gridOptions returns the grid limits and the session's retained stage map,
// creating the map on first use.
func (s *actionSession) gridOptions() gridTilingOptions {
	if s.gridStates == nil {
		s.gridStates = map[int]gridState{}
	}
	return gridTilingOptions{rowsLimit: s.tileRowsMaxWindows, columnsLimit: s.tileColumnsMaxWindows, states: s.gridStates}
}

func (s *actionSession) Perform(action string) error {
	return s.perform(action, nil, "", coop.SourceKeyboardShortcut)
}

// PerformMenu runs one action chosen from the status menu. It is a non-keyboard
// source, as upstream's menu item is: it skips the keyboard-only cursor move and
// the Mission Control suppression, which applies to shortcuts alone. It still
// checks disabledApps through performWindow.
func (s *actionSession) PerformMenu(action string) error {
	return s.perform(action, nil, "", coop.SourceMenuItem)
}

// PerformURL runs one action named by a rectangle:// URL that the listener
// received (upstream issue #18). It is a non-keyboard source, as upstream's URL
// action is: it skips the keyboard-only cursor move and the Mission Control
// suppression, and it does not resize cooperating neighbours. It keeps the
// session's placement history, which a one-shot URL action does not have.
func (s *actionSession) PerformURL(action string) error {
	return s.perform(action, nil, "", coop.SourceURL)
}

// PerformShortcut executes one configured shortcut. A shortcut may contain a
// single action or an ordered action group that cycles per focused window.
func (s *actionSession) PerformShortcut(shortcut Shortcut) error {
	validated, err := validateShortcuts([]Shortcut{shortcut})
	if err != nil {
		return err
	}
	shortcut = validated[0]
	actions := shortcutActionList(shortcut)
	// Checked before any window access, so a suppressed shortcut leaves the
	// window and its placement history untouched. Only this keyboard path
	// consults the detector; menu and URL entry points never do.
	if s.suppressForMissionControl(actions) {
		return nil
	}
	if len(actions) == 1 {
		return s.perform(actions[0], nil, "", coop.SourceKeyboardShortcut)
	}
	identity := strings.Join(shortcut.Modifiers, "+") + "+" + shortcut.Key
	return s.perform(actions[0], actions, identity, coop.SourceKeyboardShortcut)
}

// perform dispatches session actions before opening a window for placements.
// performWindow takes source as the origin of a single-window action.
func (s *actionSession) perform(action string, actionGroup []string, shortcutGroup string, source coop.Source) error {
	s.hideSizeWarning()
	d, ok := LookupAction(action)
	if !ok && action != "restore" {
		return fmt.Errorf("invalid action: %s", action)
	}
	if ok {
		action = d.Name
		switch d.kind {
		case kindMultiWindow:
			if s.activeAppArrangement == nil {
				return s.recordNonWindowAction(action, source, nil, func() error { return fmt.Errorf("%s is unavailable in this session", action) })
			}
			return s.recordNonWindowAction(action, source, nil, func() error {
				return s.activeAppArrangement(action, s.disabledApps, s.cascadeDelta, s.edgeGaps)
			})
		case kindStackCycle:
			return s.recordNonWindowAction(action, source, nil, func() error { return s.cycleStackedWindows(d.direction == "forward") })
		case kindTodo:
			return s.reflowTodo(true)
		}
	}
	w, err := s.open()
	if err != nil {
		if s.reportPlacement != nil {
			s.reportPlacement(listenerPlacementOutcome(action, source), err)
			return &reportedPlacementError{err}
		}
		return err
	}
	return s.performWindow(w, action, actionGroup, shortcutGroup, source)
}

// performWindow runs one placement action on w, which the session takes
// ownership of: it is closed on every path that does not keep it in the
// session's history. source is where the action came from. Only a keyboard
// shortcut applies moveCursor, and cooperative corner resize resizes neighbours
// only for the sources upstream allows.
//
// Resolution and target calculation are in placement_pipeline.go. Application,
// settlement and history commitment are in placement_application.go.
func (s *actionSession) performWindow(w historyWindow, action string, actionGroup []string, shortcutGroup string, source coop.Source) (result error) {
	p := &placementPlan{context: placementContext{
		window: w, action: action, source: source, shortcutGroup: shortcutGroup,
	}}
	var applied placementResult
	retainedIncoming := false
	defer func() {
		if !retainedIncoming {
			w.Close()
		}
	}()
	if s.reportPlacement != nil {
		p.outcome = listenerPlacementOutcome(action, source)
		p.outcome.setApp(w)
		defer func() {
			if p.outcome != nil && !applied.animated {
				s.reportPlacement(p.outcome, result)
				if result != nil {
					result = &reportedPlacementError{result}
				}
			}
		}()
	}

	if err := s.resolvePlacement(p, actionGroup); err != nil {
		return err
	}
	if err := s.calculatePlacementTarget(p); err != nil {
		return err
	}
	write := s.preparePlacementWrite(p)
	defer write.cooperative.release(s)
	applied, result = s.applyPlacement(p, write)
	retainedIncoming = s.recordPlacementResult(p, write, applied, result)
	return result
}

type bundleIdentifierWindow interface {
	AppBundleID() (string, bool)
}

// Drag snapping evaluates exclusions in its event controller, including
// ignoreDragSnapToo and fullIgnoreBundleIds.
func (s *actionSession) checkPlacementApplication(w historyWindow, source coop.Source) error {
	if source == coop.SourceDragToSnap {
		return nil
	}
	return checkApplicationAllowed(w, s.disabledApps)
}

// checkApplicationAllowed uses metadata captured from the same focused-app
// lookup as the AX window. Missing metadata preserves behavior when exclusions
// are unused and fails closed when a policy must be enforced.
func checkApplicationAllowed(w historyWindow, disabledApps []string) error {
	if len(disabledApps) == 0 {
		return nil
	}
	identified, ok := w.(bundleIdentifierWindow)
	if !ok {
		return fmt.Errorf("application exclusion could not be enforced: focused application bundle identifier is unavailable")
	}
	bundleID, available := identified.AppBundleID()
	if !available || bundleID == "" {
		return fmt.Errorf("application exclusion could not be enforced: focused application bundle identifier is unavailable")
	}
	for _, excluded := range disabledApps {
		if bundleID == excluded {
			return skipped(skipDisabledApp, fmt.Errorf("action skipped: disabledApps excludes application bundle ID %q", bundleID))
		}
	}
	return nil
}
