package main

import (
	"errors"
	"fmt"
	"slices"
)

// Application toggle (upstream issue #16, ApplicationToggle). While the
// frontmost application is listed in disabledApps, upstream unbinds every
// window-action shortcut so the key chords reach that application. The listener
// does the same by unregistering its configured shortcuts while such an
// application is frontmost. Upstream reacts to the activation notification, and
// this port polls the frontmost application once per listener loop instead. The
// Todo bindings stay registered, as upstream's TodoManager keeps its own keys.
//
// The configured shortcuts are unregistered only; the session still checks
// disabledApps for every action that does run, so a race is still refused.

// appToggleState is what a suspension decision depends on. Poll retries a
// failed registration only after this state changes.
type appToggleState struct {
	bundleID  string
	available bool
	disabled  []string
}

// shortcutsSuspendedFor reports whether the configured shortcuts are paused for
// the frontmost application. It is true only when the bundle identifier is
// available and non-empty and matches an entry of disabledApps exactly.
func shortcutsSuspendedFor(bundleID string, available bool, disabledApps []string) bool {
	if !available || bundleID == "" {
		return false
	}
	return slices.Contains(disabledApps, bundleID)
}

// withoutConfiguredShortcuts keeps only the Todo bindings of set, in order. It is
// the registration while the configured shortcuts are suspended. The stack badge
// toggle is a configured-style binding for this purpose, so it is dropped too: the
// disabled application receives its chord, as it does the window actions.
func withoutConfiguredShortcuts(set []Shortcut) []Shortcut {
	out := make([]Shortcut, 0, len(set))
	for _, s := range set {
		// The internal toggles stay bound, as upstream's TodoManager and
		// StackBadgeManager keep their own keys while an app is ignored.
		if s.Action == todoToggleMarker || s.Action == todoReflowMarker || s.Action == stackBadgeToggleMarker {
			out = append(out, s)
		}
	}
	return out
}

// registrationFor returns the set to register for a full set, given whether the
// configured shortcuts are suspended.
func registrationFor(full []Shortcut, suspended bool) []Shortcut {
	if suspended {
		return withoutConfiguredShortcuts(full)
	}
	return full
}

// applyRegistration moves the registrar from the set currently registered to
// target. A recoverable error leaves the previous registration in place, as
// replaceShortcutBindings does. An empty target unregisters everything, and an
// empty current set starts from nothing, since StartWithShortcuts rejects an
// empty list and a restore has nothing to return to.
//
// target is split: its keyboard shortcuts move the Carbon registration, and its
// mouse-button shortcuts are handed to the mouse-button controller once the keyboard
// side has succeeded. The keyboard side is compared against the keyboard shortcuts
// of h.registered, so a mouse-only change leaves the Carbon set as it is.
func (h *todoHotkeys) applyRegistration(target []Shortcut) error {
	if h.registrar == nil {
		return errors.New("shortcut source does not support reconfiguration")
	}
	keys, _ := splitMouseButtonShortcuts(target)
	registered, _ := splitMouseButtonShortcuts(h.registered)
	if err := applyKeyboardRegistration(h.registrar, registered, keys); err != nil {
		return err
	}
	if h.mouse != nil {
		h.mouse.SetShortcuts(target)
	}
	return nil
}

// applyKeyboardRegistration moves the Carbon registrar from the keyboard set
// registered to target. The rules are those of applyRegistration: a recoverable error
// leaves the previous registration in place.
func applyKeyboardRegistration(registrar shortcutRegistrar, registered, target []Shortcut) error {
	if len(target) == 0 {
		if len(registered) == 0 {
			return nil
		}
		if err := registrar.Stop(); err != nil {
			return &fatalShortcutReloadError{fmt.Errorf("could not unregister shortcuts: %w", err)}
		}
		return nil
	}
	if len(registered) == 0 {
		validated, err := validateRegistrationShortcuts(target)
		if err != nil {
			return fmt.Errorf("invalid shortcut configuration: %w", err)
		}
		validated, _ = splitMouseButtonShortcuts(validated)
		if err := registrar.StartWithShortcuts(validated); err != nil {
			if cleanupErr := registrar.Stop(); cleanupErr != nil {
				return &fatalShortcutReloadError{fmt.Errorf("new shortcut registration failed (%v), and partial registrations could not be cleaned up: %w", err, cleanupErr)}
			}
			return fmt.Errorf("new shortcut registration failed: %w", err)
		}
		return nil
	}
	return replaceShortcutBindings(registrar, registered, target)
}

// Poll suspends or resumes the configured shortcuts to match the frontmost
// application. It makes no native call while the state is unchanged. A
// recoverable failure is returned once, and it is not retried until the
// frontmost application or disabledApps changes. A fatal error is returned
// unchanged, so the listener stops.
func (h *todoHotkeys) Poll() error {
	if h.frontmost == nil {
		return nil
	}
	bundleID, available := h.frontmost()
	state := appToggleState{bundleID: bundleID, available: available, disabled: slices.Clone(h.session.disabledApps)}
	if h.failed != nil && slices.Equal(h.failed.disabled, state.disabled) && h.failed.bundleID == state.bundleID && h.failed.available == state.available {
		return nil
	}
	want := shortcutsSuspendedFor(bundleID, available, h.session.disabledApps)
	if want == h.suspended {
		h.failed = nil
		return nil
	}
	full, _ := listenerShortcutSet(h.config, h.session.todoModeOn)
	target := registrationFor(full, want)
	if err := h.applyRegistration(target); err != nil {
		var fatal *fatalShortcutReloadError
		if errors.As(err, &fatal) {
			return err
		}
		h.failed = &state
		return err
	}
	h.registered = target
	h.suspended = want
	h.failed = nil
	if h.session.logf != nil {
		if want {
			h.session.logf("shortcuts paused while disabled application %q is frontmost", bundleID)
		} else {
			h.session.logf("shortcuts resumed")
		}
	}
	return nil
}
