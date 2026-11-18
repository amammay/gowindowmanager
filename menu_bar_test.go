package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"testing"
)

// errMenuOpened is returned by the fake session's focused-window open, so a test
// can see that a reflow reached the window lookup.
var errMenuOpened = errors.New("focused window opened")

type fakeMenuBar struct {
	startErr error
	starts   int
	stops    int
	states   []menuBarState
	clicks   []menuBarClick
	takes    int
}

func (f *fakeMenuBar) Start() error { f.starts++; return f.startErr }
func (f *fakeMenuBar) Stop()        { f.stops++ }
func (f *fakeMenuBar) SetState(s menuBarState) {
	f.states = append(f.states, s)
}
func (f *fakeMenuBar) Take() (menuBarClick, bool) {
	f.takes++
	if len(f.clicks) == 0 {
		return menuBarClick{}, false
	}
	click := f.clicks[0]
	f.clicks = f.clicks[1:]
	return click, true
}

// menuRig is a menu bar controller over fakes. With configured set, its --config file
// is a real settings file, and reload applies it the way the listener does, through
// session.UpdateSettings.
type menuRig struct {
	c       *menuBarController
	native  *fakeMenuBar
	session *actionSession
	path    string
	reloads int
	quits   int
	opened  int
	logs    []string
}

func newMenuRig(t *testing.T, configured bool, settings SettingsSnapshot) *menuRig {
	t.Helper()
	r := &menuRig{native: &fakeMenuBar{}}
	if configured {
		r.path = filepath.Join(t.TempDir(), "settings.json")
		if err := WriteSettingsFile(r.path, settings); err != nil {
			t.Fatal(err)
		}
	}
	session := newActionSession(settings)
	session.open = func() (historyWindow, error) { r.opened++; return nil, errMenuOpened }
	session.logf = func(format string, args ...any) { r.logs = append(r.logs, fmt.Sprintf(format, args...)) }
	todo := newTodoHotkeys(session, settings)
	todo.registrar = &fakeReconfigurableHotkeys{}
	r.session = session
	r.c = &menuBarController{native: r.native, session: session, todo: todo, configPath: r.path, logf: session.logf, quit: func() { r.quits++ }}
	if configured {
		r.c.reload = func() error {
			r.reloads++
			next, err := loadListenerConfig(r.path)
			if err != nil {
				return err
			}
			session.UpdateSettings(next)
			return nil
		}
	}
	if err := r.c.Start(); err != nil {
		t.Fatal(err)
	}
	r.c.Sync(settings)
	return r
}

func (r *menuRig) click(tag int, bundleID string) error {
	r.native.clicks = append(r.native.clicks, menuBarClick{Tag: tag, BundleID: bundleID})
	return r.c.Poll()
}

func (r *menuRig) lastState(t *testing.T) menuBarState {
	t.Helper()
	if len(r.native.states) == 0 {
		t.Fatal("no state pushed")
	}
	return r.native.states[len(r.native.states)-1]
}

func (r *menuRig) fileSettings(t *testing.T) SettingsSnapshot {
	t.Helper()
	settings, err := loadListenerConfig(r.path)
	if err != nil {
		t.Fatal(err)
	}
	return settings
}

func menuTestSettings() SettingsSnapshot {
	settings := DefaultSettings()
	settings.Todo = true
	settings.TodoApplication = "com.example.todo"
	return settings
}

func TestParseListenArgs(t *testing.T) {
	valid := []struct {
		args     []string
		config   string
		menuBar  bool
		command  string
		cfgInCmd string
	}{
		{[]string{"listen"}, "", false, "listen", ""},
		{[]string{"listen", "--menu-bar"}, "", true, "listen", ""},
		{[]string{"listen", "--menu-bar", "--config", "a.json"}, "a.json", true, "listen", "a.json"},
		{[]string{"listen", "--config", "a.json", "--menu-bar"}, "a.json", true, "listen", "a.json"},
		{[]string{"listen", "--config", "a.json"}, "a.json", false, "listen", "a.json"},
	}
	for _, tc := range valid {
		config, menuBar, err := parseListenArgs(tc.args)
		if err != nil || config != tc.config || menuBar != tc.menuBar {
			t.Fatalf("parseListenArgs(%q) = %q %v %v", tc.args, config, menuBar, err)
		}
		command, path, help, err := parseCommand(tc.args)
		if err != nil || help || command != tc.command || path != tc.cfgInCmd {
			t.Fatalf("parseCommand(%q) = %q %q %v %v", tc.args, command, path, help, err)
		}
	}
	invalid := [][]string{
		{"listen", "--menu-bar", "--menu-bar"},
		{"listen", "--config"},
		{"listen", "--config", ""},
		{"listen", "--config", "--menu-bar"},
		{"listen", "--config", "a.json", "--config", "b.json"},
		{"listen", "--menu"},
		{"listen", "extra"},
	}
	for _, args := range invalid {
		if _, _, err := parseListenArgs(args); err == nil {
			t.Fatalf("parseListenArgs(%q) accepted invalid arguments", args)
		}
		if _, _, _, err := parseCommand(args); err == nil {
			t.Fatalf("parseCommand(%q) accepted invalid arguments", args)
		}
	}
}

func TestExecutePassesListenOptions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := WriteSettingsFile(path, DefaultSettings()); err != nil {
		t.Fatal(err)
	}
	var got listenOptions
	err := execute([]string{"listen", "--menu-bar", "--config", path}, io.Discard, io.Discard, func(string, SettingsSnapshot) error { return nil }, func(_ context.Context, _ listenerConfig, _ *listenerReload, options listenOptions, _ func(error)) error {
		got = options
		return nil
	})
	if err != nil || got != (listenOptions{configPath: path, menuBar: true}) {
		t.Fatalf("options=%+v err=%v", got, err)
	}
}

func TestMenuBarIgnoreTogglesFileAndReloads(t *testing.T) {
	r := newMenuRig(t, true, menuTestSettings())
	if err := r.click(menuTagIgnoreApp, "com.example.app"); err != nil {
		t.Fatal(err)
	}
	if got := r.fileSettings(t).DisabledApps; !slices.Equal(got, []string{"com.example.app"}) {
		t.Fatalf("disabledApps after ignore = %v", got)
	}
	if r.reloads != 1 || !slices.Equal(r.session.disabledApps, []string{"com.example.app"}) {
		t.Fatalf("reloads=%d session disabled=%v", r.reloads, r.session.disabledApps)
	}
	if !slices.Equal(r.lastState(t).DisabledApps, []string{"com.example.app"}) || !r.lastState(t).HasConfig {
		t.Fatalf("state after ignore = %+v", r.lastState(t))
	}
	if err := r.click(menuTagIgnoreApp, "com.example.app"); err != nil {
		t.Fatal(err)
	}
	if got := r.fileSettings(t).DisabledApps; len(got) != 0 {
		t.Fatalf("disabledApps after unignore = %v", got)
	}
	if r.reloads != 2 || len(r.session.disabledApps) != 0 {
		t.Fatalf("reloads=%d session disabled=%v", r.reloads, r.session.disabledApps)
	}
}

func TestMenuBarIgnoreRefusedWithoutConfig(t *testing.T) {
	r := newMenuRig(t, false, menuTestSettings())
	if err := r.click(menuTagIgnoreApp, "com.example.app"); err != nil {
		t.Fatal(err)
	}
	if r.reloads != 0 || len(r.logs) == 0 {
		t.Fatalf("reloads=%d logs=%v", r.reloads, r.logs)
	}
	if r.lastState(t).HasConfig {
		t.Fatal("hasConfig pushed true without a configuration file")
	}
}

func TestMenuBarUseTodoAppWritesFileAndReflowsOnlyInTodoMode(t *testing.T) {
	settings := menuTestSettings()
	settings.TodoApplication = ""
	r := newMenuRig(t, true, settings)
	if err := r.click(menuTagUseTodoApp, "com.example.new"); err != nil {
		t.Fatal(err)
	}
	if got := r.fileSettings(t).TodoApplication; got != "com.example.new" {
		t.Fatalf("todoApplication = %q", got)
	}
	if r.reloads != 1 || r.session.todoApplication != "com.example.new" {
		t.Fatalf("reloads=%d session todoApplication=%q", r.reloads, r.session.todoApplication)
	}
	if r.opened != 0 {
		t.Fatal("reflow ran while todoMode was off")
	}

	settings = menuTestSettings()
	settings.TodoMode = true
	r = newMenuRig(t, true, settings)
	err := r.click(menuTagUseTodoApp, "com.example.new")
	if !errors.Is(err, errMenuOpened) || r.opened != 1 {
		t.Fatalf("err=%v opened=%d; want the reflow to reach the window lookup", err, r.opened)
	}
}

func TestMenuBarUseTodoAppRefusedWithoutConfig(t *testing.T) {
	r := newMenuRig(t, false, menuTestSettings())
	if err := r.click(menuTagUseTodoApp, "com.example.new"); err != nil {
		t.Fatal(err)
	}
	if r.reloads != 0 || r.opened != 0 || len(r.logs) == 0 {
		t.Fatalf("reloads=%d opened=%d logs=%v", r.reloads, r.opened, r.logs)
	}
}

func TestMenuBarEnableTodoModeTogglesSessionOnly(t *testing.T) {
	r := newMenuRig(t, true, menuTestSettings())
	err := r.click(menuTagTodoMode, "")
	if !errors.Is(err, errMenuOpened) || !r.session.todoModeOn {
		t.Fatalf("err=%v todoMode=%v; turning on runs the reflow", err, r.session.todoModeOn)
	}
	if r.fileSettings(t).TodoMode {
		t.Fatal("Enable Todo Mode wrote the configuration file")
	}
	if !r.lastState(t).TodoMode {
		t.Fatalf("state after toggle = %+v", r.lastState(t))
	}
	if err := r.click(menuTagTodoMode, ""); err != nil || r.session.todoModeOn {
		t.Fatalf("second toggle err=%v todoMode=%v", err, r.session.todoModeOn)
	}
}

func TestMenuBarTodoItemsIgnoredWhileTodoOff(t *testing.T) {
	settings := menuTestSettings()
	settings.Todo = false
	r := newMenuRig(t, true, settings)
	for _, tag := range []int{menuTagTodoMode, menuTagReflowTodo} {
		if err := r.click(tag, ""); err != nil {
			t.Fatalf("tag %d: %v", tag, err)
		}
	}
	if r.opened != 0 || r.session.todoModeOn {
		t.Fatalf("opened=%d todoMode=%v", r.opened, r.session.todoModeOn)
	}
	if len(r.logs) != 2 {
		t.Fatalf("logs=%v", r.logs)
	}
}

func TestMenuBarReflowTodoRunsReflow(t *testing.T) {
	r := newMenuRig(t, false, menuTestSettings())
	if err := r.click(menuTagReflowTodo, ""); !errors.Is(err, errMenuOpened) || r.opened != 1 {
		t.Fatalf("err=%v opened=%d", err, r.opened)
	}
}

func TestMenuBarQuitCancelsListener(t *testing.T) {
	r := newMenuRig(t, true, menuTestSettings())
	if err := r.click(menuTagQuit, ""); err != nil {
		t.Fatal(err)
	}
	if r.quits != 1 || r.reloads != 0 || r.opened != 0 {
		t.Fatalf("quits=%d reloads=%d opened=%d", r.quits, r.reloads, r.opened)
	}
}

func TestMenuBarUnknownTagIgnored(t *testing.T) {
	r := newMenuRig(t, true, menuTestSettings())
	before := r.fileSettings(t)
	if err := r.click(99, "com.example.app"); err != nil {
		t.Fatal(err)
	}
	if r.quits != 0 || r.reloads != 0 || r.opened != 0 || r.session.todoModeOn {
		t.Fatalf("quits=%d reloads=%d opened=%d todoMode=%v", r.quits, r.reloads, r.opened, r.session.todoModeOn)
	}
	if after := r.fileSettings(t); !slices.Equal(after.DisabledApps, before.DisabledApps) {
		t.Fatalf("file changed: %v", after.DisabledApps)
	}
}

func TestMenuBarSyncAndPollPushState(t *testing.T) {
	settings := menuTestSettings()
	settings.DisabledApps = []string{"com.example.app"}
	r := newMenuRig(t, true, settings)
	if len(r.native.states) != 1 {
		t.Fatalf("Sync pushed %d states", len(r.native.states))
	}
	want := menuBarState{DisabledApps: []string{"com.example.app"}, TodoEnabled: true, TodoMode: false, HasConfig: true}
	if got := r.lastState(t); !slices.Equal(got.DisabledApps, want.DisabledApps) || got.TodoEnabled != want.TodoEnabled || got.TodoMode != want.TodoMode || got.HasConfig != want.HasConfig {
		t.Fatalf("state after Sync = %+v", got)
	}
	if err := r.c.Poll(); err != nil {
		t.Fatal(err)
	}
	if len(r.native.states) != 1 {
		t.Fatal("Poll without a click pushed state")
	}
	if err := r.click(menuTagQuit, ""); err != nil {
		t.Fatal(err)
	}
	if len(r.native.states) != 2 {
		t.Fatalf("a click must be followed by a state push; states=%d", len(r.native.states))
	}
	r.c.Sync(menuTestSettings())
	if got := r.lastState(t); len(got.DisabledApps) != 0 {
		t.Fatalf("Sync did not use the new settings: %+v", got)
	}
}

func TestMenuBarNoConfigStateHasConfigFalse(t *testing.T) {
	r := newMenuRig(t, false, menuTestSettings())
	if r.lastState(t).HasConfig {
		t.Fatal("hasConfig true without --config")
	}
}

func TestMenuBarStartFailureLeavesControllerInert(t *testing.T) {
	native := &fakeMenuBar{startErr: errors.New("no status bar")}
	session := newActionSession(menuTestSettings())
	c := &menuBarController{native: native, session: session}
	if err := c.Start(); err == nil {
		t.Fatal("expected start failure")
	}
	c.Sync(menuTestSettings())
	if err := c.Poll(); err != nil {
		t.Fatal(err)
	}
	c.Stop()
	if len(native.states) != 0 || native.takes != 0 || native.stops != 0 {
		t.Fatalf("inert controller touched the native item: states=%d takes=%d stops=%d", len(native.states), native.takes, native.stops)
	}
}

func TestMenuBarStopIsIdempotent(t *testing.T) {
	r := newMenuRig(t, false, menuTestSettings())
	r.c.Stop()
	r.c.Stop()
	if r.native.stops != 1 {
		t.Fatalf("stops=%d", r.native.stops)
	}
}

func TestMenuBarFatalReloadErrorStopsPoll(t *testing.T) {
	r := newMenuRig(t, true, menuTestSettings())
	fatal := &fatalShortcutReloadError{errors.New("registration unknown")}
	r.c.reload = func() error { return fatal }
	err := r.click(menuTagIgnoreApp, "com.example.app")
	var got *fatalShortcutReloadError
	if !errors.As(err, &got) {
		t.Fatalf("err=%v; want the fatal reload error", err)
	}
}

func TestRunListenerReloadAppliesThroughSharedPath(t *testing.T) {
	old := Shortcut{Key: "A", Modifiers: []string{"Control"}, Action: "left-half"}
	next := Shortcut{Key: "B", Modifiers: []string{"Control"}, Action: "right-half"}
	f := &fakeReconfigurableHotkeys{}
	f.registered = []Shortcut{old}
	applied := 0
	reload := &listenerReload{
		config: listenerConfig{Shortcuts: []Shortcut{old}},
		load:   func() (listenerConfig, error) { return listenerConfig{Shortcuts: []Shortcut{next}}, nil },
		apply:  func(listenerConfig) { applied++ },
	}
	stop, err := runListenerReload(context.Background(), f, reload, func(err error) { t.Errorf("unexpected report: %v", err) })
	if stop || err != nil || applied != 1 || reload.config.Shortcuts[0].Key != "B" || len(f.startCalls) != 1 {
		t.Fatalf("stop=%v err=%v applied=%d config=%+v starts=%d", stop, err, applied, reload.config, len(f.startCalls))
	}
}

func TestRunListenerReloadCancelledDuringLoadAppliesNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	old := Shortcut{Key: "A", Modifiers: []string{"Control"}, Action: "left-half"}
	f := &fakeReconfigurableHotkeys{}
	reload := &listenerReload{
		config: listenerConfig{Shortcuts: []Shortcut{old}},
		load: func() (listenerConfig, error) {
			cancel()
			return listenerConfig{Shortcuts: []Shortcut{old}}, nil
		},
	}
	stop, err := runListenerReload(ctx, f, reload, func(error) {})
	if !stop || err != nil || len(f.startCalls) != 0 {
		t.Fatalf("stop=%v err=%v starts=%d", stop, err, len(f.startCalls))
	}
}

func TestRunListenerReloadFatalRegistrationFailureIsReturned(t *testing.T) {
	old := Shortcut{Key: "A", Modifiers: []string{"Control"}, Action: "left-half"}
	next := Shortcut{Key: "B", Modifiers: []string{"Control"}, Action: "right-half"}
	f := &fakeReconfigurableHotkeys{startErrs: []error{errors.New("native conflict"), errors.New("restore conflict")}}
	f.registered = []Shortcut{old}
	reload := &listenerReload{
		config: listenerConfig{Shortcuts: []Shortcut{old}},
		load:   func() (listenerConfig, error) { return listenerConfig{Shortcuts: []Shortcut{next}}, nil },
	}
	stop, err := runListenerReload(context.Background(), f, reload, func(error) {})
	var fatal *fatalShortcutReloadError
	if stop || !errors.As(err, &fatal) {
		t.Fatalf("stop=%v err=%v; want a fatal error", stop, err)
	}
}
