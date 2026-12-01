package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// todoBindingConfig is the default configuration with the Todo feature set as
// given, the Todo application set, and the default toggleTodo and reflowTodo.
func todoBindingConfig(todo, todoMode bool) listenerConfig {
	c := DefaultSettings()
	c.Todo, c.TodoMode = todo, todoMode
	c.TodoApplication = todoTestApp
	return c
}

func hasTodoMarker(set []Shortcut, marker string) bool {
	return slices.ContainsFunc(set, func(s Shortcut) bool { return s.Action == marker })
}

// todoLogCapture records the messages a session logs.
type todoLogCapture struct{ lines []string }

func (c *todoLogCapture) logf(format string, args ...any) {
	c.lines = append(c.lines, fmt.Sprintf(format, args...))
}

// todoHotkeyRig is a Todo listener with a fake registrar. The session's Todo
// window is todo, and the registrar starts with the set the listener computed.
type todoHotkeyRig struct {
	r    *todoTestRig
	h    *todoHotkeys
	fake *fakeReconfigurableHotkeys
	logs *todoLogCapture
	todo *todoTestWindow
}

func newTodoHotkeyRig(t *testing.T, config listenerConfig) *todoHotkeyRig {
	t.Helper()
	todo := newTodoTestWindow("todo", Rect{600, 100, 300, 500})
	shifted := newTodoTestWindow("a", Rect{0, 0, 800, 800})
	r := newTodoTestRig(config, todoOneDisplay, 0, todo, shifted)
	logs := &todoLogCapture{}
	r.s.logf = logs.logf
	h := newTodoHotkeys(r.s, config)
	fake := &fakeReconfigurableHotkeys{}
	fake.registered = append([]Shortcut(nil), h.registered...)
	h.registrar = fake
	return &todoHotkeyRig{r: r, h: h, fake: fake, logs: logs, todo: todo}
}

// applyReload mirrors the listener's reload: the registration is replaced first,
// then the session takes the new settings, as reload.apply does.
func (rig *todoHotkeyRig) applyReload(t *testing.T, next listenerConfig) {
	t.Helper()
	{
		err := rig.h.replace(next)
		require.NoErrorf(t, err, "replace: %v", err)
	}
	rig.r.s.UpdateSettings(next)
}

func TestTodoListenerShortcutSet(t *testing.T) {
	withTodo := func(mutate func(*listenerConfig)) listenerConfig {
		c := todoBindingConfig(true, true)
		mutate(&c)
		return c
	}
	toggleChord := &Shortcut{Key: "B", Modifiers: []string{"Control", "Option"}}
	tests := []struct {
		name                   string
		config                 listenerConfig
		todoMode               bool
		wantToggle, wantReflow bool
		wantSkipped            int
	}{
		{"todo off", todoBindingConfig(false, true), true, false, false, 0},
		{"todo on, todoMode off", todoBindingConfig(true, false), false, true, false, 0},
		{"todo on, todoMode on", todoBindingConfig(true, true), true, true, true, 0},
		{"toggle unbound", withTodo(func(c *listenerConfig) { c.TodoToggleShortcut = nil }), true, false, true, 0},
		{"reflow unbound", withTodo(func(c *listenerConfig) { c.TodoReflowShortcut = nil }), true, true, false, 0},
		{"both unbound", withTodo(func(c *listenerConfig) { c.TodoToggleShortcut, c.TodoReflowShortcut = nil, nil }), true, false, false, 0},
		{"toggle conflicts with configured shortcut", withTodo(func(c *listenerConfig) {
			c.TodoToggleShortcut = &Shortcut{Key: "Return", Modifiers: []string{"Option", "Control"}}
		}), true, false, true, 1},
		{"reflow conflicts with configured shortcut", withTodo(func(c *listenerConfig) {
			c.TodoReflowShortcut = &Shortcut{Key: "Left", Modifiers: []string{"Control", "Option"}}
		}), true, true, false, 1},
		{"reflow conflicts with toggle", withTodo(func(c *listenerConfig) { c.TodoReflowShortcut = toggleChord }), true, true, false, 1},
		{"reflow conflict unevaluated while todoMode off", withTodo(func(c *listenerConfig) { c.TodoReflowShortcut = toggleChord }), false, true, false, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			set, skipped := listenerShortcutSet(tc.config, tc.todoMode)
			{
				got := hasTodoMarker(set, todoToggleMarker)
				assert.Equalf(t, tc.wantToggle, got, "toggle bound = %v; want %v (set %+v)", got, tc.wantToggle, set)
			}
			{
				got := hasTodoMarker(set, todoReflowMarker)
				assert.Equalf(t, tc.wantReflow, got, "reflow bound = %v; want %v (set %+v)", got, tc.wantReflow, set)
			}
			assert.Lenf(t, skipped, tc.wantSkipped, "skipped = %q; want %d messages", skipped, tc.wantSkipped)
			configured := 0
			for _, s := range set {
				if s.Action != todoToggleMarker && s.Action != todoReflowMarker {
					configured++
				}
			}
			assert.Lenf(t, tc.config.Shortcuts, configured, "configured shortcuts registered = %d; want %d", configured, len(tc.config.Shortcuts))
		})
	}
}

func TestTodoListenerShortcutSetConflictMessages(t *testing.T) {
	c := todoBindingConfig(true, true)
	c.TodoToggleShortcut = &Shortcut{Key: "Return", Modifiers: []string{"Option", "Control"}}
	_, skipped := listenerShortcutSet(c, true)
	require.Falsef(t, len(skipped) != 1 || !strings.Contains(skipped[0], "toggleTodo") || !strings.Contains(skipped[0], "configured shortcut"), "skipped = %q; want one toggleTodo message naming the configured shortcut", skipped)
}

func TestTodoListenerShortcutSetRegisteredChordsAreUnique(t *testing.T) {
	c := todoBindingConfig(true, true)
	c.TodoReflowShortcut = &Shortcut{Key: "B", Modifiers: []string{"Control", "Option"}}
	set, _ := listenerShortcutSet(c, true)
	{
		_, err := validateRegistrationShortcuts(set)
		require.NoErrorf(t, err, "registration set is invalid: %v", err)
	}
}

func TestReloadedTodoModeKeepsOverrideUnlessFileChanged(t *testing.T) {
	tests := []struct {
		name                       string
		effective, fileAtLast, now bool
		want                       bool
	}{
		{"nothing set", false, false, false, false},
		{"toggled on, file unchanged", true, false, false, true},
		{"toggled off, file unchanged", false, true, true, false},
		{"file changed to on", false, false, true, true},
		{"file changed to off, override dropped", true, true, false, false},
		{"file changed to on while toggled off", false, false, true, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			{
				got := reloadedTodoMode(tc.effective, tc.fileAtLast, tc.now)
				require.Equalf(t, tc.want, got, "reloadedTodoMode(%v, %v, %v) = %v; want %v", tc.effective, tc.fileAtLast, tc.now, got, tc.want)
			}
		})
	}
}

func TestTodoToggleFlipsModeAndRegistersReflow(t *testing.T) {
	rig := newTodoHotkeyRig(t, todoBindingConfig(true, false))
	require.False(t, hasTodoMarker(rig.fake.registered, todoReflowMarker), "reflow bound while todoMode is off")
	{
		err := rig.h.PerformShortcut(Shortcut{Action: todoToggleMarker})
		require.NoErrorf(t, err, "toggle on: %v", err)
	}
	require.True(t, rig.r.s.todoModeOn, "toggle did not turn Todo mode on")
	if !hasTodoMarker(rig.fake.registered, todoReflowMarker) {
		require.FailNowf(t, "test failure", "reflow not registered after turning on: %+v", rig.fake.registered)
	}
	if len(rig.todo.state.applied) != 1 {
		require.FailNowf(t, "test failure", "todo window applied %v; want exactly one reflow", rig.todo.state.applied)
	}

	{
		err := rig.h.PerformShortcut(Shortcut{Action: todoToggleMarker})
		require.NoErrorf(t, err, "toggle off: %v", err)
	}
	require.False(t, rig.r.s.todoModeOn, "toggle did not turn Todo mode off")
	if hasTodoMarker(rig.fake.registered, todoReflowMarker) {
		require.FailNowf(t, "test failure", "reflow still registered after turning off: %+v", rig.fake.registered)
	}
	require.True(t, hasTodoMarker(rig.fake.registered, todoToggleMarker), "toggle binding lost on re-registration")
	if len(rig.todo.state.applied) != 1 {
		require.FailNowf(t, "test failure", "turning Todo mode off ran a reflow: applied %v", rig.todo.state.applied)
	}
}

func TestTodoToggleWithoutTodoApplicationRegistersButLogsReflowError(t *testing.T) {
	c := todoBindingConfig(true, false)
	c.TodoApplication = ""
	rig := newTodoHotkeyRig(t, c)
	err := rig.h.PerformShortcut(Shortcut{Action: todoToggleMarker})
	require.Falsef(t, err == nil || !errors.Is(err, errTodoApplicationUnset), "toggle err = %v; want the missing application error from the reflow", err)
	require.False(t, !rig.r.s.todoModeOn || !hasTodoMarker(rig.fake.registered, todoReflowMarker), "the mode change and re-registration must stand when only the reflow fails")
}

func TestTodoReflowPressRunsReflowWithoutChangingMode(t *testing.T) {
	rig := newTodoHotkeyRig(t, todoBindingConfig(true, true))
	starts := len(rig.fake.startCalls)
	{
		err := rig.h.PerformShortcut(Shortcut{Action: todoReflowMarker})
		require.NoErrorf(t, err, "reflow: %v", err)
	}
	if len(rig.todo.state.applied) != 1 {
		require.FailNowf(t, "test failure", "todo window applied %v; want one reflow", rig.todo.state.applied)
	}
	require.False(t, !rig.r.s.todoModeOn || len(rig.fake.startCalls) != starts, "reflow press changed the mode or re-registered the bindings")
}

func TestTodoToggleFailureRestoresModeAndRegistration(t *testing.T) {
	rig := newTodoHotkeyRig(t, todoBindingConfig(true, false))
	before := append([]Shortcut(nil), rig.fake.registered...)
	rig.fake.startErrs = []error{errors.New("native conflict"), nil}
	err := rig.h.PerformShortcut(Shortcut{Action: todoToggleMarker})
	var fatal *fatalShortcutReloadError
	require.Falsef(t, err == nil || errors.As(err, &fatal), "toggle err = %v; want a recoverable error", err)
	require.False(t, rig.r.s.todoModeOn, "failed toggle left Todo mode on")
	if !reflect.DeepEqual(rig.fake.registered, before) || !reflect.DeepEqual(rig.h.registered, before) {
		require.FailNowf(t, "test failure", "registration not restored: fake %+v, listener %+v; want %+v", rig.fake.registered, rig.h.registered, before)
	}
	if len(rig.todo.state.applied) != 0 {
		require.FailNowf(t, "test failure", "failed toggle ran the reflow: %v", rig.todo.state.applied)
	}
}

func TestTodoToggleFatalRegistrationErrorIsReturned(t *testing.T) {
	rig := newTodoHotkeyRig(t, todoBindingConfig(true, false))
	rig.fake.startErrs = []error{errors.New("native conflict"), errors.New("restore conflict")}
	err := rig.h.PerformShortcut(Shortcut{Action: todoToggleMarker})
	var fatal *fatalShortcutReloadError
	require.ErrorAsf(t, err, &fatal, "toggle err = %v; want a fatal error so the listener stops", err)
}

func TestTodoShortcutsSuppressedInMissionControl(t *testing.T) {
	rig := newTodoHotkeyRig(t, todoBindingConfig(true, false))
	rig.r.s.missionControlActive = func() bool { return true }
	starts := len(rig.fake.startCalls)
	for _, action := range []string{todoToggleMarker, todoReflowMarker} {
		{
			err := rig.h.PerformShortcut(Shortcut{Action: action})
			require.NoErrorf(t, err, "%s: %v", action, err)
		}
	}
	require.False(t, rig.r.s.todoModeOn || len(rig.todo.state.applied) != 0 || len(rig.fake.startCalls) != starts, "a Todo shortcut acted while Mission Control was active")
	require.NotEmpty(t, rig.logs.lines, "suppressed Todo shortcuts were not logged")
}

func TestTodoPassesOtherShortcutsToSession(t *testing.T) {
	rig := newTodoHotkeyRig(t, todoBindingConfig(true, false))
	{
		err := rig.h.PerformShortcut(Shortcut{Key: "Delete", Modifiers: []string{"Control"}, Action: "not-an-action"})
		require.Error(t, err, "configured action dispatch skipped validation")
	}
}

func TestTodoReloadRuleKeepsToggleUnlessFileChanges(t *testing.T) {
	rig := newTodoHotkeyRig(t, todoBindingConfig(true, false))
	fileOff := todoBindingConfig(true, false)
	fileOn := todoBindingConfig(true, true)

	mustShortcut(t, rig.h, Shortcut{Action: todoToggleMarker})
	require.True(t, rig.r.s.todoModeOn, "setup: toggle did not turn Todo mode on")

	// The file still says off, so the toggled mode is kept.
	rig.applyReload(t, fileOff)
	require.False(t, !rig.r.s.todoModeOn || !hasTodoMarker(rig.fake.registered, todoReflowMarker), "reload with an unchanged file value dropped the toggled mode")

	// The file changes to on, so the file's value wins.
	rig.applyReload(t, fileOn)
	require.True(t, rig.r.s.todoModeOn, "reload with a changed file value did not apply it")

	// Toggle off, then reload the unchanged file (still on): the override holds.
	mustShortcut(t, rig.h, Shortcut{Action: todoToggleMarker})
	rig.applyReload(t, fileOn)
	require.False(t, rig.r.s.todoModeOn || hasTodoMarker(rig.fake.registered, todoReflowMarker), "reload with an unchanged file value restored the file's mode over the toggle")

	// Toggle on again, then the file changes to off: the file's value wins.
	mustShortcut(t, rig.h, Shortcut{Action: todoToggleMarker})
	rig.applyReload(t, fileOff)
	require.False(t, rig.r.s.todoModeOn, "reload with a changed file value to off did not apply it")
}

func TestTodoReloadFailureKeepsToggledMode(t *testing.T) {
	rig := newTodoHotkeyRig(t, todoBindingConfig(true, false))
	mustShortcut(t, rig.h, Shortcut{Action: todoToggleMarker})
	next := todoBindingConfig(true, false)
	next.TodoReflowShortcut = &Shortcut{Key: "Left", Modifiers: []string{"Control", "Option"}}
	rig.fake.startErrs = []error{errors.New("native conflict"), nil}
	{
		err := rig.h.replace(next)
		require.Error(t, err, "reload with a conflicting registration succeeded")
	}
	require.True(t, rig.r.s.todoModeOn, "failed reload changed the session's Todo mode")
}

func TestTodoToggleNeverWritesSettingsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg := todoBindingConfig(true, false)
	noErr(t, WriteSettingsFile(path, cfg))
	before, err := os.ReadFile(path)
	require.NoError(t, err)
	info, err := os.Stat(path)
	require.NoError(t, err)

	rig := newTodoHotkeyRig(t, cfg)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rig.fake.events = []Shortcut{
		{Key: "B", Modifiers: []string{"Control", "Option"}, Action: todoToggleMarker},
	}
	var reports []error
	err = runListener(ctx, rig.fake, listenerLoop{action: func(sc Shortcut) error {
		err := rig.h.PerformShortcut(sc)
		cancel()
		return err
	}, report: func(err error) { reports = append(reports, err) }})
	require.NoErrorf(t, err, "listener: %v", err)
	if len(reports) != 0 || !rig.r.s.todoModeOn {
		require.FailNowf(t, "test failure", "reports = %v, todoModeOn = %v; want the toggle to apply", reports, rig.r.s.todoModeOn)
	}

	after, err := os.ReadFile(path)
	require.NoError(t, err)
	afterInfo, err := os.Stat(path)
	require.NoError(t, err)
	require.False(t, !bytes.Equal(before, after) || !afterInfo.ModTime().Equal(info.ModTime()), "the toggle wrote the settings file")
}

func TestTodoRegistrationValidation(t *testing.T) {
	toggle := Shortcut{Key: "B", Modifiers: []string{"Control", "Option"}, Action: todoToggleMarker}
	reflow := Shortcut{Key: "N", Modifiers: []string{"Control", "Option"}, Action: todoReflowMarker}
	configured := Shortcut{Key: "Left", Modifiers: []string{"Control", "Option"}, Action: "left-half"}

	{
		out, err := validateRegistrationShortcuts([]Shortcut{configured, toggle, reflow})
		require.Falsef(t, err != nil || len(out) != 3 || out[1].Action != todoToggleMarker || out[2].Action != todoReflowMarker, "valid registration set rejected or reordered: %+v, %v", out, err)
	}

	var thirtyTwo []Shortcut
	for _, k := range []string{"A", "B", "C", "D", "E", "F", "G", "H", "I", "J", "K", "L", "M", "N", "O", "P", "Q", "R", "S", "T", "U", "V", "W", "X", "Y", "Z", "1", "2", "3", "4", "5", "6"} {
		thirtyTwo = append(thirtyTwo, Shortcut{Key: k, Modifiers: []string{"Control"}, Action: "left-half"})
	}
	{
		_, err := validateRegistrationShortcuts(append(append([]Shortcut(nil), thirtyTwo...), toggle, reflow))
		require.NoErrorf(t, err, "32 configured shortcuts plus Todo bindings rejected: %v", err)
	}
	{
		_, err := validateRegistrationShortcuts(append(append([]Shortcut(nil), thirtyTwo...), configured))
		require.Error(t, err, "33 configured shortcuts accepted")
	}

	rejected := map[string][]Shortcut{
		"duplicate chord":    {configured, {Key: "Left", Modifiers: []string{"Option", "Control"}, Action: todoToggleMarker}},
		"bad key":            {configured, {Key: "Nope", Modifiers: []string{"Control"}, Action: todoToggleMarker}},
		"action group":       {configured, {Key: "B", Modifiers: []string{"Control"}, Action: todoToggleMarker, Actions: []string{"left-half", "right-half"}}},
		"duplicate binding":  {configured, toggle, toggle},
		"unknown configured": {{Key: "A", Modifiers: []string{"Control"}, Action: "not-an-action"}},
	}
	for name, set := range rejected {
		{
			_, err := validateRegistrationShortcuts(set)
			assert.Errorf(t, err, "%s: accepted %+v", name, set)
		}
	}
}

func TestTodoMarkersCannotBeConfigured(t *testing.T) {
	for _, doc := range []string{
		`{"version":1,"shortcuts":[{"key":"A","modifiers":["Control"],"action":"` + todoToggleMarker + `"}]}`,
		`{"version":1,"shortcuts":[{"key":"A","modifiers":["Control"],"action":"` + todoReflowMarker + `"}]}`,
		`{"shortcuts":[{"key":"A","modifiers":["Control"],"action":"` + todoReflowMarker + `"}]}`,
	} {
		{
			_, err := DecodeSettings(strings.NewReader(doc))
			require.Errorf(t, err, "DecodeSettings accepted the internal Todo action: %s", doc)
		}
	}
	{
		_, err := validateShortcuts([]Shortcut{{Key: "B", Modifiers: []string{"Control"}, Action: todoToggleMarker}})
		assert.Error(t, err, "validateShortcuts accepted the internal Todo action")
	}
}

func TestTodoShortcutSettingsDefaults(t *testing.T) {
	got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
	require.NoError(t, err)
	want := &Shortcut{Key: "B", Modifiers: []string{"Control", "Option"}}
	require.Falsef(t, got.TodoToggleShortcut == nil || !reflect.DeepEqual(*got.TodoToggleShortcut, *want), "toggleTodo default = %+v; want %+v", got.TodoToggleShortcut, want)
	wantReflow := &Shortcut{Key: "N", Modifiers: []string{"Control", "Option"}}
	require.Falsef(t, got.TodoReflowShortcut == nil || !reflect.DeepEqual(*got.TodoReflowShortcut, *wantReflow), "reflowTodo default = %+v; want %+v", got.TodoReflowShortcut, wantReflow)
}

func TestTodoShortcutSettingsParse(t *testing.T) {
	got, err := DecodeSettings(strings.NewReader(`{"version":1,"toggleTodo":{},"reflowTodo":{}}`))
	require.NoError(t, err)
	require.Falsef(t, got.TodoToggleShortcut != nil || got.TodoReflowShortcut != nil, "empty objects should be unbound: %+v %+v", got.TodoToggleShortcut, got.TodoReflowShortcut)

	got, err = DecodeSettings(strings.NewReader(`{"version":1,"toggleTodo":{"key":"b","modifiers":["cmd","ctrl"]},"reflowTodo":{"key":"Return","modifiers":["Shift"]}}`))
	require.NoError(t, err)
	require.Falsef(t, got.TodoToggleShortcut == nil || got.TodoToggleShortcut.Key != "B" || !reflect.DeepEqual(got.TodoToggleShortcut.Modifiers, []string{"Control", "Command"}), "toggleTodo = %+v", got.TodoToggleShortcut)
	require.Falsef(t, got.TodoReflowShortcut == nil || got.TodoReflowShortcut.Key != "Return" || !reflect.DeepEqual(got.TodoReflowShortcut.Modifiers, []string{"Shift"}), "reflowTodo = %+v", got.TodoReflowShortcut)
	require.Falsef(t, got.TodoReflowShortcut.Action != "" || len(got.TodoReflowShortcut.Actions) != 0, "reflowTodo carries an action: %+v", got.TodoReflowShortcut)

	got, err = DecodeSettings(strings.NewReader(`{"version":1,"allowAnyShortcut":true,"reflowTodo":{"key":"N"}}`))
	require.NoErrorf(t, err, "modifier-less reflowTodo with allowAnyShortcut: %v", err)
	require.Falsef(t, got.TodoReflowShortcut == nil || len(got.TodoReflowShortcut.Modifiers) != 0, "reflowTodo = %+v", got.TodoReflowShortcut)
}

func TestTodoShortcutSettingsRejected(t *testing.T) {
	rejected := []struct {
		json string
		want string
	}{
		{`{"version":1,"toggleTodo":null}`, "toggleTodo"},
		{`{"version":1,"toggleTodo":"B"}`, "toggleTodo"},
		{`{"version":1,"toggleTodo":[]}`, "toggleTodo"},
		{`{"version":1,"toggleTodo":{"key":"B","action":"left-half","modifiers":["Control"]}}`, "action"},
		{`{"version":1,"toggleTodo":{"key":"B","actions":["left-half","right-half"],"modifiers":["Control"]}}`, "actions"},
		{`{"version":1,"toggleTodo":{"key":"Nope","modifiers":["Control"]}}`, "toggleTodo"},
		{`{"version":1,"toggleTodo":{"modifiers":["Control"]}}`, "toggleTodo"},
		{`{"version":1,"toggleTodo":{"key":"B","modifiers":["Hyper"]}}`, "toggleTodo"},
		{`{"version":1,"toggleTodo":{"key":"B","modifiers":["Control","Ctrl"]}}`, "toggleTodo"},
		{`{"version":1,"reflowTodo":{"key":"N"}}`, "reflowTodo"},
		{`{"version":1,"reflowTodo":{"key":"N","modifiers":"Control"}}`, "reflowTodo"},
		{`{"shortcuts":[{"key":"A","modifiers":["Control"],"action":"left-half"}],"reflowTodo":{}}`, "reflowTodo"},
	}
	for _, tc := range rejected {
		t.Run(tc.json, func(t *testing.T) {
			{
				_, err := DecodeSettings(strings.NewReader(tc.json))
				assert.Falsef(t, err == nil || !strings.Contains(err.Error(), tc.want), "DecodeSettings(%s) err = %v; want rejection naming %s", tc.json, err, tc.want)
			}
		})
	}
}

func TestTodoShortcutSettingsEncodeRoundTrip(t *testing.T) {
	unbound := DefaultSettings()
	unbound.TodoToggleShortcut = nil
	unbound.TodoReflowShortcut = &Shortcut{Key: "F", Modifiers: []string{"Shift", "Command"}}
	data := mustEncode(t, unbound)
	var doc map[string]json.RawMessage
	noErr(t, json.Unmarshal(data, &doc))
	if string(bytes.Join(bytes.Fields(doc["toggleTodo"]), nil)) != "{}" {
		require.FailNowf(t, "test failure", "unbound toggleTodo encoded as %s; want {}", doc["toggleTodo"])
	}
	if got := decodeBytes(t, data); !reflect.DeepEqual(got, mustValidated(t, unbound)) {
		require.FailNowf(t, "test failure", "round trip = %+v; want %+v", got, mustValidated(t, unbound))
	}

	bound := DefaultSettings()
	bound.AllowAnyShortcut = true
	bound.TodoToggleShortcut = &Shortcut{Key: "G"}
	{
		got := decodeBytes(t, mustEncode(t, bound))
		require.Falsef(t, got.TodoToggleShortcut == nil || got.TodoToggleShortcut.Key != "G" || len(got.TodoToggleShortcut.Modifiers) != 0, "modifier-less round trip = %+v", got.TodoToggleShortcut)
	}
	{
		got := decodeBytes(t, mustEncode(t, DefaultSettings()))
		require.Equalf(t, mustValidated(t, DefaultSettings()), got, "default round trip = %+v", got)
	}

	bad := DefaultSettings()
	bad.TodoReflowShortcut = &Shortcut{Key: ""}
	{
		_, err := EncodeSettings(bad)
		require.Falsef(t, err == nil || !strings.Contains(err.Error(), "reflowTodo"), "EncodeSettings(empty reflow key) err = %v; want rejection naming reflowTodo", err)
	}
}
