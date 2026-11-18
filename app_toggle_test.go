package main

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

const (
	toggleDisabledApp   = "com.example.disabled"
	toggleOtherDisabled = "com.example.other-disabled"
	toggleAllowedApp    = "com.example.allowed"
)

// toggleFrontmost is a frontmost-application fake for Poll.
type toggleFrontmost struct {
	bundleID  string
	available bool
}

func (f *toggleFrontmost) get() (string, bool) { return f.bundleID, f.available }

// newToggleRig returns a Todo listener with its frontmost fake installed and
// disabledApps set. Todo mode is on, so the registered set holds three configured
// shortcuts and two Todo bindings.
func newToggleRig(t *testing.T, todoMode bool, disabled ...string) (*todoHotkeyRig, *toggleFrontmost) {
	t.Helper()
	rig := newTodoHotkeyRig(t, todoBindingConfig(true, todoMode))
	front := &toggleFrontmost{bundleID: toggleAllowedApp, available: true}
	rig.h.frontmost = front.get
	rig.r.s.disabledApps = append([]string(nil), disabled...)
	return rig, front
}

// requireOnlyTodoBindings fails when set holds a configured shortcut.
func requireOnlyTodoBindings(t *testing.T, set []Shortcut) {
	t.Helper()
	for _, s := range set {
		if s.Action != todoToggleMarker && s.Action != todoReflowMarker {
			t.Fatalf("configured shortcut %+v registered while suspended: %+v", s, set)
		}
	}
	if len(set) == 0 {
		t.Fatalf("no Todo binding registered while suspended")
	}
}

// fullSetFor returns the validated full set the registrar receives for the
// rig's config, as a registrar sees it.
func fullSetFor(t *testing.T, rig *todoHotkeyRig, todoMode bool) []Shortcut {
	t.Helper()
	set, _ := listenerShortcutSet(rig.h.config, todoMode)
	validated, err := validateRegistrationShortcuts(set)
	if err != nil {
		t.Fatal(err)
	}
	return validated
}

func TestShortcutsSuspendedForTable(t *testing.T) {
	cases := []struct {
		name      string
		bundleID  string
		available bool
		disabled  []string
		want      bool
	}{
		{"unavailable id", toggleDisabledApp, false, []string{toggleDisabledApp}, false},
		{"empty id", "", true, []string{""}, false},
		{"exact match", toggleDisabledApp, true, []string{toggleDisabledApp}, true},
		{"case mismatch", "COM.EXAMPLE.DISABLED", true, []string{toggleDisabledApp}, false},
		{"empty list", toggleDisabledApp, true, nil, false},
		{"not listed", toggleAllowedApp, true, []string{toggleDisabledApp}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := shortcutsSuspendedFor(c.bundleID, c.available, c.disabled); got != c.want {
				t.Fatalf("shortcutsSuspendedFor(%q, %v, %v) = %v, want %v", c.bundleID, c.available, c.disabled, got, c.want)
			}
		})
	}
}

func TestWithoutConfiguredShortcutsKeepsOnlyTodoBindings(t *testing.T) {
	rig, _ := newToggleRig(t, true)
	full := fullSetFor(t, rig, true)
	got := withoutConfiguredShortcuts(full)
	want := []Shortcut{}
	for _, s := range full {
		if s.Action == todoToggleMarker || s.Action == todoReflowMarker {
			want = append(want, s)
		}
	}
	if !reflect.DeepEqual(got, want) || len(got) != 2 {
		t.Fatalf("withoutConfiguredShortcuts = %+v, want the two Todo bindings %+v", got, want)
	}
}

func TestPollSuspendsToTodoBindingsAndResumesFullSet(t *testing.T) {
	rig, front := newToggleRig(t, true, toggleDisabledApp)
	full := fullSetFor(t, rig, true)
	front.bundleID = toggleDisabledApp

	if err := rig.h.Poll(); err != nil {
		t.Fatal(err)
	}
	if !rig.h.suspended {
		t.Fatal("listener not suspended for a disabled frontmost application")
	}
	requireOnlyTodoBindings(t, rig.fake.registered)
	if len(rig.fake.registered) != 2 {
		t.Fatalf("suspended registration = %+v, want the two Todo bindings", rig.fake.registered)
	}
	if got := rig.logs.lines[len(rig.logs.lines)-1]; got != `shortcuts paused while disabled application "com.example.disabled" is frontmost` {
		t.Fatalf("suspend log = %q", rig.logs.lines)
	}

	front.bundleID = toggleAllowedApp
	if err := rig.h.Poll(); err != nil {
		t.Fatal(err)
	}
	if rig.h.suspended {
		t.Fatal("listener still suspended after an allowed application became frontmost")
	}
	if !reflect.DeepEqual(rig.fake.registered, full) {
		t.Fatalf("resumed registration = %+v, want full set %+v", rig.fake.registered, full)
	}
	if got := rig.logs.lines[len(rig.logs.lines)-1]; got != "shortcuts resumed" {
		t.Fatalf("resume log = %q", got)
	}
}

func TestPollMakesNoNativeCallWhileStateUnchanged(t *testing.T) {
	rig, front := newToggleRig(t, true, toggleDisabledApp)
	front.bundleID = toggleDisabledApp
	if err := rig.h.Poll(); err != nil {
		t.Fatal(err)
	}
	starts, stops := len(rig.fake.startCalls), rig.fake.stopCalls
	for range 5 {
		if err := rig.h.Poll(); err != nil {
			t.Fatal(err)
		}
	}
	if len(rig.fake.startCalls) != starts || rig.fake.stopCalls != stops {
		t.Fatalf("unchanged state made native calls: starts %d -> %d, stops %d -> %d", starts, len(rig.fake.startCalls), stops, rig.fake.stopCalls)
	}

	front.bundleID, front.available = toggleAllowedApp, true
	if err := rig.h.Poll(); err != nil {
		t.Fatal(err)
	}
	starts, stops = len(rig.fake.startCalls), rig.fake.stopCalls
	for range 5 {
		if err := rig.h.Poll(); err != nil {
			t.Fatal(err)
		}
	}
	if len(rig.fake.startCalls) != starts || rig.fake.stopCalls != stops {
		t.Fatal("resumed state made native calls on unchanged polls")
	}
}

func TestPollNilFrontmostNeverSuspends(t *testing.T) {
	rig, _ := newToggleRig(t, true, toggleDisabledApp)
	rig.h.frontmost = nil
	starts := len(rig.fake.startCalls)
	if err := rig.h.Poll(); err != nil {
		t.Fatal(err)
	}
	if rig.h.suspended || len(rig.fake.startCalls) != starts || rig.fake.stopCalls != 0 {
		t.Fatal("nil frontmost source changed the registration")
	}
}

func TestPollUnavailableBundleIDDoesNotSuspend(t *testing.T) {
	rig, front := newToggleRig(t, true, toggleDisabledApp)
	front.bundleID, front.available = toggleDisabledApp, false
	if err := rig.h.Poll(); err != nil {
		t.Fatal(err)
	}
	if rig.h.suspended || rig.fake.stopCalls != 0 {
		t.Fatal("an unavailable bundle identifier suspended the shortcuts")
	}
}

func TestPollRecoverableFailureIsNotRetriedUntilFrontmostChanges(t *testing.T) {
	rig, front := newToggleRig(t, true, toggleDisabledApp, toggleOtherDisabled)
	full := fullSetFor(t, rig, true)
	front.bundleID = toggleDisabledApp
	rig.fake.startErrs = []error{errors.New("native conflict")}

	if err := rig.h.Poll(); err == nil {
		t.Fatal("suspension failure was not reported")
	}
	if rig.h.suspended {
		t.Fatal("failed suspension marked the listener suspended")
	}
	if !reflect.DeepEqual(rig.fake.registered, full) {
		t.Fatalf("failed suspension did not restore the full set: %+v", rig.fake.registered)
	}

	starts := len(rig.fake.startCalls)
	for range 3 {
		if err := rig.h.Poll(); err != nil {
			t.Fatalf("unchanged failed state was retried or re-reported: %v", err)
		}
	}
	if len(rig.fake.startCalls) != starts {
		t.Fatalf("failed state retried %d times", len(rig.fake.startCalls)-starts)
	}

	// A different disabled application is a new state, so the suspension is tried again.
	front.bundleID = toggleOtherDisabled
	if err := rig.h.Poll(); err != nil {
		t.Fatal(err)
	}
	if !rig.h.suspended {
		t.Fatal("suspension not retried after the frontmost application changed")
	}
	requireOnlyTodoBindings(t, rig.fake.registered)
}

func TestPollRecoverableFailureRetriedAfterDisabledAppsChange(t *testing.T) {
	rig, front := newToggleRig(t, true, toggleDisabledApp)
	front.bundleID = toggleDisabledApp
	rig.fake.startErrs = []error{errors.New("native conflict")}
	if err := rig.h.Poll(); err == nil {
		t.Fatal("suspension failure was not reported")
	}
	rig.r.s.disabledApps = []string{toggleDisabledApp, toggleOtherDisabled}
	if err := rig.h.Poll(); err != nil {
		t.Fatal(err)
	}
	if !rig.h.suspended {
		t.Fatal("suspension not retried after disabledApps changed")
	}
}

func TestPollFatalErrorPropagates(t *testing.T) {
	rig, front := newToggleRig(t, true, toggleDisabledApp)
	front.bundleID = toggleDisabledApp
	rig.fake.stopErr = errors.New("unregister failure")

	err := rig.h.Poll()
	var fatal *fatalShortcutReloadError
	if !errors.As(err, &fatal) {
		t.Fatalf("Poll error = %v, want a fatal shortcut reload error", err)
	}
	if rig.h.suspended {
		t.Fatal("fatal failure marked the listener suspended")
	}
}

func TestToggleWhileSuspendedRegistersOnlyTodoBindings(t *testing.T) {
	rig, front := newToggleRig(t, false, toggleDisabledApp)
	front.bundleID = toggleDisabledApp
	if err := rig.h.Poll(); err != nil {
		t.Fatal(err)
	}

	// Turning Todo mode on adds the reflow binding, still without the configured shortcuts.
	if err := rig.h.toggle(); err != nil {
		t.Fatal(err)
	}
	requireOnlyTodoBindings(t, rig.fake.registered)
	if !hasTodoMarker(rig.fake.registered, todoReflowMarker) {
		t.Fatalf("reflow not registered while suspended after toggling on: %+v", rig.fake.registered)
	}

	if err := rig.h.toggle(); err != nil {
		t.Fatal(err)
	}
	requireOnlyTodoBindings(t, rig.fake.registered)
	if hasTodoMarker(rig.fake.registered, todoReflowMarker) {
		t.Fatalf("reflow still registered after toggling off: %+v", rig.fake.registered)
	}
}

func TestReplaceWhileSuspendedRegistersOnlyTodoBindings(t *testing.T) {
	rig, front := newToggleRig(t, true, toggleDisabledApp)
	front.bundleID = toggleDisabledApp
	if err := rig.h.Poll(); err != nil {
		t.Fatal(err)
	}

	next := todoBindingConfig(true, true)
	next.Shortcuts = []Shortcut{{Key: "B", Modifiers: []string{"Control", "Option"}, Action: "left-half"}}
	if err := rig.h.replace(next); err != nil {
		t.Fatal(err)
	}
	requireOnlyTodoBindings(t, rig.fake.registered)
}

func TestReloadRemovingAppFromDisabledAppsResumesOnNextPoll(t *testing.T) {
	rig, front := newToggleRig(t, true, toggleDisabledApp)
	front.bundleID = toggleDisabledApp
	if err := rig.h.Poll(); err != nil {
		t.Fatal(err)
	}

	// A reload runs replace before the session takes the new disabledApps.
	next := todoBindingConfig(true, true)
	if err := rig.h.replace(next); err != nil {
		t.Fatal(err)
	}
	rig.r.s.disabledApps = nil
	if err := rig.h.Poll(); err != nil {
		t.Fatal(err)
	}
	if rig.h.suspended {
		t.Fatal("listener still suspended after the app left disabledApps")
	}
	if want := fullSetFor(t, rig, true); !reflect.DeepEqual(rig.fake.registered, want) {
		t.Fatalf("resumed registration = %+v, want %+v", rig.fake.registered, want)
	}
}

func TestSuspendWithoutTodoBindingsUnregistersAndRestarts(t *testing.T) {
	rig := newTodoHotkeyRig(t, todoBindingConfig(false, false))
	front := &toggleFrontmost{bundleID: toggleDisabledApp, available: true}
	rig.h.frontmost = front.get
	rig.r.s.disabledApps = []string{toggleDisabledApp}
	full := fullSetFor(t, rig, false)

	if err := rig.h.Poll(); err != nil {
		t.Fatal(err)
	}
	if !rig.h.suspended || rig.fake.stopCalls != 1 || len(rig.h.registered) != 0 {
		t.Fatalf("suspension with no Todo bindings: suspended=%v stops=%d registered=%+v", rig.h.suspended, rig.fake.stopCalls, rig.h.registered)
	}

	front.bundleID = toggleAllowedApp
	if err := rig.h.Poll(); err != nil {
		t.Fatal(err)
	}
	if last := rig.fake.startCalls[len(rig.fake.startCalls)-1]; !reflect.DeepEqual(last, full) {
		t.Fatalf("resume started %+v, want %+v", last, full)
	}
}

func TestRunListenerPollErrorsAreReportedOrFatal(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	recoverable := errors.New("suspend failed")
	f := &fakeHotkeys{events: []Shortcut{{Key: "A", Action: "left"}}}
	var reported []error
	actions := 0
	err := runListenerWithPoll(ctx, f, func(Shortcut) error { actions++; return nil },
		func(err error) { reported = append(reported, err) },
		func() error { return recoverable })
	if actions != 1 || len(reported) != 1 || !errors.Is(reported[0], recoverable) {
		t.Fatalf("recoverable poll error: actions=%d reported=%v err=%v", actions, reported, err)
	}

	fatalErr := &fatalShortcutReloadError{errors.New("cannot restore")}
	f = &fakeHotkeys{events: []Shortcut{{Key: "A", Action: "left"}, {Key: "B", Action: "right"}}}
	actions = 0
	err = runListenerWithPoll(ctx, f, func(Shortcut) error { actions++; return nil },
		func(error) { t.Fatal("fatal poll error was reported instead of stopping the listener") },
		func() error { return fatalErr })
	var fatal *fatalShortcutReloadError
	if !errors.As(err, &fatal) || actions != 0 {
		t.Fatalf("fatal poll error: err=%v actions=%d", err, actions)
	}
}

func TestValidateRegistrationAcceptsOnlyTodoBindings(t *testing.T) {
	todoOnly := []Shortcut{{Key: "B", Modifiers: []string{"Control", "Option"}, Action: todoToggleMarker}}
	if _, err := validateRegistrationShortcuts(todoOnly); err != nil {
		t.Fatalf("Todo-only set rejected: %v", err)
	}
	if _, err := validateRegistrationShortcuts(nil); err == nil {
		t.Fatal("empty set accepted")
	}
}
