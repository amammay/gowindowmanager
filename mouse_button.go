package main

import (
	"fmt"
	"github.com/amammay/gowindowmanager/internal/coop"
	"strings"
)

// mouseButtonNative is the active event tap and the window lookup behind the
// mouse-button shortcuts. Tests substitute a fake.
type mouseButtonNative interface {
	// Start installs the tap. It fails when the tap cannot be created.
	Start() error
	// Stop removes the tap; it is safe to call when the tap is not installed.
	Stop()
	// Bind replaces the bound set with bindings, in order, and drops presses queued
	// under the previous set. It fails for more than 32 bindings.
	Bind(bindings []mouseButtonBinding) error
	// Held reports whether a swallowed press is still down.
	Held() bool
	// Take pops the oldest queued press and reports false when none is queued.
	Take() (mouseButtonPress, bool)
	// WindowAt returns the window under the point, as upstream's window-under-cursor
	// lookup finds it, with windowID the press's event window (0 when none) and opts
	// the system-wide settings. The caller closes it. It fails when none is found.
	WindowAt(at Point, windowID uint32, opts cursorLookupOptions) (historyWindow, error)
	// Beep sounds the system alert.
	Beep()
}

// mouseButtonPress is one triggered press: the index of its binding in the bound
// set, where it happened, and the CGWindowID of the window under the pointer (0
// when unknown).
type mouseButtonPress struct {
	Index    int
	Location Point
	WindowID uint32
}

// mouseButtonController runs the mouse-button shortcuts for one listener session.
// It owns the active tap. The tap exists only while a shortcut is bound, or while a
// swallowed press is still held, as upstream's updateListening decides. Mouse-button
// shortcuts are bound through SetShortcuts, from the same registration set the
// keyboard shortcuts are derived from, so the suspension for a disabled application
// and the Todo toggles clear or change them as they do the keyboard set.
type mouseButtonController struct {
	native  mouseButtonNative
	session *actionSession
	// perform runs a bound shortcut the focused-window way, which is the Todo
	// bindings' path and the path of every shortcut unless the setting is on.
	perform func(Shortcut) error
	logf    func(format string, args ...any)
	// underCursor is mouseButtonShortcutsUseWindowUnderCursor.
	underCursor bool
	// cursor are the window-under-cursor settings, from the latest Sync.
	cursor cursorLookupOptions
	// shortcuts is the bound set, in the order native bindings index it.
	shortcuts []Shortcut
	started   bool
	startErr  string
}

// Sync applies settings. It is the only setting the controller reads.
func (c *mouseButtonController) Sync(s SettingsSnapshot) {
	c.underCursor = s.MouseButtonShortcutsUseWindowUnderCursor
	c.cursor = cursorLookupOptionsFor(s)
}

// SetShortcuts replaces the bound set with the mouse-button shortcuts of set. Keyboard
// shortcuts in set are ignored. Failures are logged and never returned, so a keyboard
// registration that succeeded is not rolled back over a mouse failure.
func (c *mouseButtonController) SetShortcuts(set []Shortcut) {
	_, mouse := splitMouseButtonShortcuts(set)
	bindings := make([]mouseButtonBinding, 0, len(mouse))
	for _, s := range mouse {
		b, ok := mouseButtonBindingFor(s)
		if !ok {
			continue
		}
		bindings = append(bindings, b)
	}
	if err := c.native.Bind(bindings); err != nil {
		c.log("mouse button shortcuts not bound: %v", err)
		return
	}
	c.shortcuts = append([]Shortcut(nil), mouse...)
	c.reconcile()
}

// carbonRegistrationSet returns the set Carbon registers for a registration set: the
// set validated as a whole, without its mouse-button shortcuts. The native start and
// the registration tests both use it, so the split is one rule.
func carbonRegistrationSet(set []Shortcut) ([]Shortcut, error) {
	validated, err := validateRegistrationShortcuts(set)
	if err != nil {
		return nil, err
	}
	keyboard, _ := splitMouseButtonShortcuts(validated)
	return keyboard, nil
}

// reconcile starts the tap when a binding exists and stops it when none does and no
// swallowed press is held. A start failure is logged once per message.
func (c *mouseButtonController) reconcile() {
	if len(c.shortcuts) > 0 {
		if c.started {
			return
		}
		if err := c.native.Start(); err != nil {
			msg := err.Error()
			if msg != c.startErr {
				c.startErr = msg
				c.log("mouse button shortcuts unavailable: %v", err)
			}
			return
		}
		c.started = true
		c.startErr = ""
		return
	}
	if c.started && !c.native.Held() {
		c.Stop()
	}
}

// Stop removes the tap if it is installed.
func (c *mouseButtonController) Stop() {
	if c.started {
		c.native.Stop()
		c.started = false
	}
}

// Poll takes at most one triggered press per call and runs it, then reconciles
// the tap, so a released press stops it. Presses are processed one per listener loop,
// as the other native sources are.
func (c *mouseButtonController) Poll() {
	if c.started {
		if press, ok := c.native.Take(); ok {
			if err := c.handle(press); err != nil {
				c.log("mouse button shortcut failed: %v", err)
			}
		}
	}
	c.reconcile()
}

// handle runs the bound shortcut of one press. With the window-under-cursor setting
// off, or for a Todo binding, it runs the focused-window path. Otherwise it targets
// the window under the press, without focusing it, and beeps when there is none.
func (c *mouseButtonController) handle(press mouseButtonPress) error {
	if press.Index < 0 || press.Index >= len(c.shortcuts) {
		return nil
	}
	s := c.shortcuts[press.Index]
	if !c.underCursor || isInternalShortcutAction(s.Action) {
		return c.perform(s)
	}
	if c.session.suppressForMissionControl(shortcutActionList(s)) {
		return nil
	}
	w, err := c.native.WindowAt(press.Location, press.WindowID, c.cursor)
	if err != nil {
		c.native.Beep()
		c.log("mouse button shortcut has no window under the pointer: %v", err)
		return nil
	}
	return c.session.performShortcutOnWindow(w, s)
}

func (c *mouseButtonController) log(format string, args ...any) {
	if c.logf != nil {
		c.logf(format, args...)
	}
}

// isInternalShortcutAction reports whether an action is one of the internal bindings
// (the Todo pair and the stack badge toggle), which run the focused-window path.
func isInternalShortcutAction(action string) bool {
	return action == todoToggleMarker || action == todoReflowMarker || action == stackBadgeToggleMarker
}

// suppressForMissionControl reports whether a shortcut with these actions must be
// skipped because Mission Control is showing, and logs it when it is. It is the check
// PerformShortcut makes before it touches a window.
func (s *actionSession) suppressForMissionControl(actions []string) bool {
	if !s.ignoreShortcutsInMissionControl || s.missionControlActive == nil || !s.missionControlActive() {
		return false
	}
	if s.logf != nil {
		s.logf("ignoring %s while Mission Control is active", strings.Join(actions, ", "))
	}
	return true
}

// performShortcutOnWindow runs one configured shortcut on w, which the session takes
// ownership of, as the window-under-cursor setting asks for. It follows the same rules
// as PerformShortcut: a cycle group selects its next action for w, and the multi-window,
// stacked-window and Todo actions act on w as performTitleBarAction does. The keyboard
// source applies, as upstream's mouse-button executions do, and the focus is not moved.
func (s *actionSession) performShortcutOnWindow(w historyWindow, shortcut Shortcut) error {
	validated, err := validateShortcuts([]Shortcut{shortcut})
	if err != nil {
		w.Close()
		return err
	}
	actions := shortcutActionList(validated[0])
	if len(actions) > 1 {
		identity := strings.Join(validated[0].Modifiers, "+") + "+" + validated[0].Key
		return s.performWindow(w, actions[0], actions, identity, coop.SourceKeyboardShortcut)
	}
	action := actions[0]
	if d, ok := LookupAction(action); ok {
		switch d.kind {
		case kindMultiWindow:
			w.Close()
			if s.activeAppArrangement == nil {
				return s.recordNonWindowAction(d.Name, coop.SourceKeyboardShortcut, nil, func() error { return fmt.Errorf("%s is unavailable in this session", d.Name) })
			}
			return s.recordNonWindowAction(d.Name, coop.SourceKeyboardShortcut, nil, func() error {
				return s.activeAppArrangement(d.Name, s.disabledApps, s.cascadeDelta, s.edgeGaps)
			})
		case kindStackCycle:
			// The window under the pointer is not focused, so the front window of
			// its stack stands in for the focus, as upstream's preservesFocus does.
			return s.recordNonWindowAction(d.Name, coop.SourceKeyboardShortcut, w, func() error { return s.cycleStackedWindowFrom(w, d.direction == "forward", false) })
		case kindTodo:
			return s.reflowTodoFrom(w, true, coop.SourceKeyboardShortcut)
		}
	}
	return s.performWindow(w, action, nil, "", coop.SourceKeyboardShortcut)
}
