package main

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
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
		require.Falsef(t, s.Action != todoToggleMarker && s.Action != todoReflowMarker, "configured shortcut %+v registered while suspended: %+v", s, set)
	}
	require.NotEmptyf(t, set, "no Todo binding registered while suspended")
}

// fullSetFor returns the validated full set the registrar receives for the
// rig's config, as a registrar sees it.
func fullSetFor(t *testing.T, rig *todoHotkeyRig, todoMode bool) []Shortcut {
	t.Helper()
	set, _ := listenerShortcutSet(rig.h.config, todoMode)
	validated, err := validateRegistrationShortcuts(set)
	require.NoError(t, err)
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
			{
				got := shortcutsSuspendedFor(c.bundleID, c.available, c.disabled)
				require.Equalf(t, c.want, got, "shortcutsSuspendedFor(%q, %v, %v) = %v, want %v", c.bundleID, c.available, c.disabled, got, c.want)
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
	require.Falsef(t, !reflect.DeepEqual(got, want) || len(got) != 2, "withoutConfiguredShortcuts = %+v, want the two Todo bindings %+v", got, want)
}

func TestPollSuspendsToTodoBindingsAndResumesFullSet(t *testing.T) {
	rig, front := newToggleRig(t, true, toggleDisabledApp)
	full := fullSetFor(t, rig, true)
	front.bundleID = toggleDisabledApp

	noErr(t, rig.h.Poll())
	require.True(t, rig.h.suspended, "listener not suspended for a disabled frontmost application")
	requireOnlyTodoBindings(t, rig.fake.registered)
	if len(rig.fake.registered) != 2 {
		require.FailNowf(t, "test failure", "suspended registration = %+v, want the two Todo bindings", rig.fake.registered)
	}
	if got := rig.logs.lines[len(rig.logs.lines)-1]; got != `shortcuts paused while disabled application "com.example.disabled" is frontmost` {
		require.FailNowf(t, "test failure", "suspend log = %q", rig.logs.lines)
	}

	front.bundleID = toggleAllowedApp
	noErr(t, rig.h.Poll())
	require.False(t, rig.h.suspended, "listener still suspended after an allowed application became frontmost")
	if !reflect.DeepEqual(rig.fake.registered, full) {
		require.FailNowf(t, "test failure", "resumed registration = %+v, want full set %+v", rig.fake.registered, full)
	}
	{
		got := rig.logs.lines[len(rig.logs.lines)-1]
		require.Equalf(t, string("shortcuts resumed"), got, "resume log = %q", got)
	}
}

func TestPollMakesNoNativeCallWhileStateUnchanged(t *testing.T) {
	rig, front := newToggleRig(t, true, toggleDisabledApp)
	front.bundleID = toggleDisabledApp
	noErr(t, rig.h.Poll())
	starts, stops := len(rig.fake.startCalls), rig.fake.stopCalls
	for range 5 {
		noErr(t, rig.h.Poll())
	}
	if len(rig.fake.startCalls) != starts || rig.fake.stopCalls != stops {
		require.FailNowf(t, "test failure", "unchanged state made native calls: starts %d -> %d, stops %d -> %d", starts, len(rig.fake.startCalls), stops, rig.fake.stopCalls)
	}

	front.bundleID, front.available = toggleAllowedApp, true
	noErr(t, rig.h.Poll())
	starts, stops = len(rig.fake.startCalls), rig.fake.stopCalls
	for range 5 {
		noErr(t, rig.h.Poll())
	}
	require.False(t, len(rig.fake.startCalls) != starts || rig.fake.stopCalls != stops, "resumed state made native calls on unchanged polls")
}

func TestPollNilFrontmostNeverSuspends(t *testing.T) {
	rig, _ := newToggleRig(t, true, toggleDisabledApp)
	rig.h.frontmost = nil
	starts := len(rig.fake.startCalls)
	noErr(t, rig.h.Poll())
	require.False(t, rig.h.suspended || len(rig.fake.startCalls) != starts || rig.fake.stopCalls != 0, "nil frontmost source changed the registration")
}

func TestPollUnavailableBundleIDDoesNotSuspend(t *testing.T) {
	rig, front := newToggleRig(t, true, toggleDisabledApp)
	front.bundleID, front.available = toggleDisabledApp, false
	noErr(t, rig.h.Poll())
	require.False(t, rig.h.suspended || rig.fake.stopCalls != 0, "an unavailable bundle identifier suspended the shortcuts")
}

func TestPollRecoverableFailureIsNotRetriedUntilFrontmostChanges(t *testing.T) {
	rig, front := newToggleRig(t, true, toggleDisabledApp, toggleOtherDisabled)
	full := fullSetFor(t, rig, true)
	front.bundleID = toggleDisabledApp
	rig.fake.startErrs = []error{errors.New("native conflict")}

	{
		err := rig.h.Poll()
		require.Error(t, err, "suspension failure was not reported")
	}
	require.False(t, rig.h.suspended, "failed suspension marked the listener suspended")
	if !reflect.DeepEqual(rig.fake.registered, full) {
		require.FailNowf(t, "test failure", "failed suspension did not restore the full set: %+v", rig.fake.registered)
	}

	starts := len(rig.fake.startCalls)
	for range 3 {
		{
			err := rig.h.Poll()
			require.NoErrorf(t, err, "unchanged failed state was retried or re-reported: %v", err)
		}
	}
	if len(rig.fake.startCalls) != starts {
		require.FailNowf(t, "test failure", "failed state retried %d times", len(rig.fake.startCalls)-starts)
	}

	// A different disabled application is a new state, so the suspension is tried again.
	front.bundleID = toggleOtherDisabled
	noErr(t, rig.h.Poll())
	require.True(t, rig.h.suspended, "suspension not retried after the frontmost application changed")
	requireOnlyTodoBindings(t, rig.fake.registered)
}

func TestPollRecoverableFailureRetriedAfterDisabledAppsChange(t *testing.T) {
	rig, front := newToggleRig(t, true, toggleDisabledApp)
	front.bundleID = toggleDisabledApp
	rig.fake.startErrs = []error{errors.New("native conflict")}
	{
		err := rig.h.Poll()
		require.Error(t, err, "suspension failure was not reported")
	}
	rig.r.s.disabledApps = []string{toggleDisabledApp, toggleOtherDisabled}
	noErr(t, rig.h.Poll())
	require.True(t, rig.h.suspended, "suspension not retried after disabledApps changed")
}

func TestPollFatalErrorPropagates(t *testing.T) {
	rig, front := newToggleRig(t, true, toggleDisabledApp)
	front.bundleID = toggleDisabledApp
	rig.fake.stopErr = errors.New("unregister failure")

	err := rig.h.Poll()
	var fatal *fatalShortcutReloadError
	require.ErrorAsf(t, err, &fatal, "Poll error = %v, want a fatal shortcut reload error", err)
	require.False(t, rig.h.suspended, "fatal failure marked the listener suspended")
}

func TestToggleWhileSuspendedRegistersOnlyTodoBindings(t *testing.T) {
	rig, front := newToggleRig(t, false, toggleDisabledApp)
	front.bundleID = toggleDisabledApp
	noErr(t, rig.h.Poll())

	// Turning Todo mode on adds the reflow binding, still without the configured shortcuts.
	noErr(t, rig.h.toggle())
	requireOnlyTodoBindings(t, rig.fake.registered)
	if !hasTodoMarker(rig.fake.registered, todoReflowMarker) {
		require.FailNowf(t, "test failure", "reflow not registered while suspended after toggling on: %+v", rig.fake.registered)
	}

	noErr(t, rig.h.toggle())
	requireOnlyTodoBindings(t, rig.fake.registered)
	if hasTodoMarker(rig.fake.registered, todoReflowMarker) {
		require.FailNowf(t, "test failure", "reflow still registered after toggling off: %+v", rig.fake.registered)
	}
}

func TestReplaceWhileSuspendedRegistersOnlyTodoBindings(t *testing.T) {
	rig, front := newToggleRig(t, true, toggleDisabledApp)
	front.bundleID = toggleDisabledApp
	noErr(t, rig.h.Poll())

	next := todoBindingConfig(true, true)
	next.Shortcuts = []Shortcut{{Key: "B", Modifiers: []string{"Control", "Option"}, Action: "left-half"}}
	noErr(t, rig.h.replace(next))
	requireOnlyTodoBindings(t, rig.fake.registered)
}

func TestReloadRemovingAppFromDisabledAppsResumesOnNextPoll(t *testing.T) {
	rig, front := newToggleRig(t, true, toggleDisabledApp)
	front.bundleID = toggleDisabledApp
	noErr(t, rig.h.Poll())

	// A reload runs replace before the session takes the new disabledApps.
	next := todoBindingConfig(true, true)
	noErr(t, rig.h.replace(next))
	rig.r.s.disabledApps = nil
	noErr(t, rig.h.Poll())
	require.False(t, rig.h.suspended, "listener still suspended after the app left disabledApps")
	if want := fullSetFor(t, rig, true); !reflect.DeepEqual(rig.fake.registered, want) {
		require.FailNowf(t, "test failure", "resumed registration = %+v, want %+v", rig.fake.registered, want)
	}
}

func TestSuspendWithoutTodoBindingsUnregistersAndRestarts(t *testing.T) {
	rig := newTodoHotkeyRig(t, todoBindingConfig(false, false))
	front := &toggleFrontmost{bundleID: toggleDisabledApp, available: true}
	rig.h.frontmost = front.get
	rig.r.s.disabledApps = []string{toggleDisabledApp}
	full := fullSetFor(t, rig, false)

	noErr(t, rig.h.Poll())
	if !rig.h.suspended || rig.fake.stopCalls != 1 || len(rig.h.registered) != 0 {
		require.FailNowf(t, "test failure", "suspension with no Todo bindings: suspended=%v stops=%d registered=%+v", rig.h.suspended, rig.fake.stopCalls, rig.h.registered)
	}

	front.bundleID = toggleAllowedApp
	noErr(t, rig.h.Poll())
	{
		last := rig.fake.startCalls[len(rig.fake.startCalls)-1]
		require.Equalf(t, full, last, "resume started %+v, want %+v", last, full)
	}
}

func TestRunListenerPollErrorsAreReportedOrFatal(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	recoverable := errors.New("suspend failed")
	f := &fakeHotkeys{events: []Shortcut{{Key: "A", Action: "left"}}}
	var reported []error
	actions := 0
	err := runListener(ctx, f, listenerLoop{action: func(Shortcut) error { actions++; return nil }, report: func(err error) { reported = append(reported, err) }, poll: func() error { return recoverable }})
	require.Falsef(t, actions != 1 || len(reported) != 1 || !errors.Is(reported[0], recoverable), "recoverable poll error: actions=%d reported=%v err=%v", actions, reported, err)

	fatalErr := &fatalShortcutReloadError{errors.New("cannot restore")}
	f = &fakeHotkeys{events: []Shortcut{{Key: "A", Action: "left"}, {Key: "B", Action: "right"}}}
	actions = 0
	err = runListener(ctx, f, listenerLoop{action: func(Shortcut) error { actions++; return nil }, report: func(error) { require.FailNow(t, "fatal poll error was reported instead of stopping the listener") }, poll: func() error { return fatalErr }})
	var fatal *fatalShortcutReloadError
	require.Falsef(t, !errors.As(err, &fatal) || actions != 0, "fatal poll error: err=%v actions=%d", err, actions)
}

func TestValidateRegistrationAcceptsOnlyTodoBindings(t *testing.T) {
	todoOnly := []Shortcut{{Key: "B", Modifiers: []string{"Control", "Option"}, Action: todoToggleMarker}}
	{
		_, err := validateRegistrationShortcuts(todoOnly)
		require.NoErrorf(t, err, "Todo-only set rejected: %v", err)
	}
	{
		_, err := validateRegistrationShortcuts(nil)
		require.Error(t, err, "empty set accepted")
	}
}
