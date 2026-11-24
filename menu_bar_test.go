package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// errMenuOpened is returned by the fake session's focused-window open, so a test
// can see that a reflow reached the window lookup.
var errMenuOpened = errors.New("focused window opened")

type fakeMenuBar struct {
	startErr error
	starts   int
	stops    int
	menus    [][]menuEntry
	clicks   []menuBarClick
	takes    int
	// present is the presenter registered while the item is started, and
	// presenters counts the registrations.
	present    func(menuOpenInput) menuPresentation
	presenters int
	// buttonClicks counts ClickButton calls, and onButtonClick runs in place of
	// the menu when it is set, so a test can queue the clicks the menu makes.
	buttonClicks  int
	onButtonClick func()
	// removed is set when the test removes the item from the menu bar, and
	// TakeRemoved reports it once.
	removed bool
}

func (f *fakeMenuBar) Start() error { f.starts++; return f.startErr }
func (f *fakeMenuBar) Stop()        { f.stops++ }
func (f *fakeMenuBar) ClickButton() {
	f.buttonClicks++
	if f.onButtonClick != nil {
		f.onButtonClick()
	}
}
func (f *fakeMenuBar) TakeRemoved() bool {
	removed := f.removed
	f.removed = false
	return removed
}
func (f *fakeMenuBar) SetMenu(entries []menuEntry) {
	f.menus = append(f.menus, entries)
}
func (f *fakeMenuBar) SetPresenter(present func(menuOpenInput) menuPresentation) {
	f.present = present
	f.presenters++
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
	// Sync creates the item unless hideMenubarIcon removes it.
	r.c.Sync(settings)
	return r
}

func (r *menuRig) click(tag int, bundleID string) error {
	r.native.clicks = append(r.native.clicks, menuBarClick{Tag: tag, BundleID: bundleID})
	return r.c.Poll()
}

// present is what the menu shows when it opens for input, with two displays
// unless the input names a count.
func (r *menuRig) present(input menuOpenInput) menuPresentation {
	if input.ScreenCount == 0 {
		input.ScreenCount = 2
	}
	return r.c.present(input)
}

// presentedItem is the root item with tag in the menu for input.
func (r *menuRig) presentedItem(t *testing.T, input menuOpenInput, tag int) menuItemState {
	t.Helper()
	for _, item := range r.present(input).Items {
		if item.Tag == tag {
			return item
		}
	}
	t.Fatalf("no presented item with tag %d", tag)
	return menuItemState{}
}

// frontmostMenuInput is the root menu for a focused application with a focused
// window on a two-display arrangement.
func frontmostMenuInput(bundleID string) menuOpenInput {
	return menuOpenInput{
		Root:              true,
		Focused:           true,
		FocusedWindowID:   8,
		BundleID:          bundleID,
		BundleIDAvailable: true,
		AppName:           "Example",
		ScreenCount:       2,
	}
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
	if err != nil || got.configPath != path || !got.menuBar || got.relaunch == nil {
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
	if item := r.presentedItem(t, frontmostMenuInput("com.example.app"), menuTagIgnoreApp); item.State != 1 || !item.Enabled {
		t.Fatalf("Ignore item after ignoring = %+v; want it checked and enabled", item)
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
	if item := r.presentedItem(t, frontmostMenuInput("com.example.app"), menuTagIgnoreApp); item.Enabled {
		t.Fatal("Ignore item enabled without a configuration file")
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
	if item := r.presentedItem(t, frontmostMenuInput("com.example.app"), menuTagTodoMode); item.State != 1 {
		t.Fatalf("Todo Mode item after toggle = %+v; want it checked", item)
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

func TestMenuBarUseTodoWindowRemembersCapturedWindow(t *testing.T) {
	settings := todoTestSettings()
	for _, active := range []bool{false, true} {
		settings.TodoMode = active
		r := newMenuRig(t, true, settings)
		first := newTodoTestWindow("first", Rect{100, 100, 300, 500})
		second := newTodoTestWindow("second", Rect{500, 100, 300, 500})
		reflow := newTodoTestRig(settings, todoOneDisplay, 0, first, second)
		reflow.native.windows[todoTestApp] = []historyWindow{first, second}
		reflow.native.ids[second] = 8
		r.session.open = reflow.s.open
		r.session.displays = reflow.s.displays
		r.session.todoNative = reflow.native
		r.native.clicks = []menuBarClick{{Tag: menuTagUseTodoWindow, BundleID: todoTestApp, WindowID: 8}}
		if err := r.c.Poll(); err != nil {
			t.Fatal(err)
		}
		// A different focused window in the Todo app can be selected; the window
		// that is already the Todo window cannot.
		input := frontmostMenuInput(todoTestApp)
		input.FocusedWindowID = 9
		item := r.presentedItem(t, input, menuTagUseTodoWindow)
		if !r.session.todoWindowKnown || r.session.todoWindowID != 8 || item.WindowID != 9 || item.Hidden {
			t.Fatalf("selected id=%d known=%v Todo window item=%+v", r.session.todoWindowID, r.session.todoWindowKnown, item)
		}
		selected := frontmostMenuInput(todoTestApp)
		if item := r.presentedItem(t, selected, menuTagUseTodoWindow); !item.Hidden {
			t.Fatalf("the selected Todo window is offered again: %+v", item)
		}
		if r.reloads != 0 || r.fileSettings(t).TodoApplication != todoTestApp {
			t.Fatalf("window selection changed the configured application or reloaded")
		}
		if got := len(second.state.applied); (got == 1) != active {
			t.Fatalf("mode=%v: selected window got %d placements", active, got)
		}
	}
}

func TestMenuBarUseTodoWindowKeepsSelectionAfterWindowCloses(t *testing.T) {
	settings := todoTestSettings()
	r := newMenuRig(t, false, settings)
	first := newTodoTestWindow("first", Rect{100, 100, 300, 500})
	reflow := newTodoTestRig(settings, todoOneDisplay, 0, first)
	r.session.todoNative = reflow.native
	r.session.todoWindowID, r.session.todoWindowKnown = 7, true
	r.native.clicks = []menuBarClick{{Tag: menuTagUseTodoWindow, BundleID: todoTestApp, WindowID: 8}}
	if err := r.c.Poll(); err != nil {
		t.Fatal(err)
	}
	if !r.session.todoWindowKnown || r.session.todoWindowID != 7 || r.opened != 0 {
		t.Fatalf("stale click changed selection or attempted reflow: selected=%d opened=%d", r.session.todoWindowID, r.opened)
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

func TestMenuBarSyncRegistersPresenterForTheSentMenu(t *testing.T) {
	settings := menuTestSettings()
	settings.DisabledApps = []string{"com.example.app"}
	r := newMenuRig(t, true, settings)
	if r.native.presenters != 1 || r.native.present == nil {
		t.Fatalf("presenters=%d; Sync must register the presenter once", r.native.presenters)
	}
	item := r.presentedItem(t, frontmostMenuInput("com.example.app"), menuTagIgnoreApp)
	if item.State != 1 || !item.Enabled {
		t.Fatalf("Ignore item after Sync = %+v; want it checked and enabled", item)
	}
	if title := r.presentedItem(t, frontmostMenuInput("com.example.app"), menuTagUseTodoApp).Title; title != "Use Example as Todo App" {
		t.Fatalf("Use as Todo App title = %q", title)
	}
	r.c.Sync(menuTestSettings())
	if item := r.presentedItem(t, frontmostMenuInput("com.example.app"), menuTagIgnoreApp); item.State != 0 {
		t.Fatalf("Ignore item after Sync with no disabled apps = %+v; want it unchecked", item)
	}
}

func TestMenuBarNoConfigStateHasConfigFalse(t *testing.T) {
	r := newMenuRig(t, false, menuTestSettings())
	if item := r.presentedItem(t, frontmostMenuInput("com.example.app"), menuTagIgnoreApp); item.Enabled {
		t.Fatal("Ignore item enabled without --config")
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
	if native.presenters != 0 || native.takes != 0 || native.stops != 0 {
		t.Fatalf("inert controller touched the native item: presenters=%d takes=%d stops=%d", native.presenters, native.takes, native.stops)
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

// menuTagFor returns the tag of a window-action item in the entry list.
func menuTagFor(t *testing.T, action string) int {
	t.Helper()
	items, _ := windowMenuItems()
	for _, item := range items {
		if item.action == action {
			return item.tag
		}
	}
	t.Fatalf("no menu item for %s", action)
	return 0
}

func TestMenuBarSendsWholeMenuOnSyncAndRebuildsOnChange(t *testing.T) {
	r := newMenuRig(t, true, menuTestSettings())
	if len(r.native.menus) != 1 {
		t.Fatalf("Sync sent %d menus; want 1", len(r.native.menus))
	}
	menu := r.native.menus[0]
	if got := menu[len(menu)-1]; got.Kind != menuEntryItem || got.Tag != menuTagQuit || got.Title != "Quit rectanglego" {
		t.Fatalf("the menu does not end with Quit: %+v", got)
	}
	// As upstream: window actions, a separator, the Todo items and their separator,
	// then Ignore, its separator, Settings…, Launch at Login and Quit.
	tail := []int{menuTagUseTodoWindow, menuTagReflowTodo, menuTagSeparatorTodo, menuTagIgnoreApp, menuTagSeparatorIgnore, menuTagSettings, menuTagLaunchAtLogin, menuTagSeparatorLogin, menuTagQuit}
	for i, tag := range tail {
		if got := menu[len(menu)-len(tail)+i].Tag; got != tag {
			t.Fatalf("fixed item %d from the end has tag %d; want %d", len(tail)-i, got, tag)
		}
	}

	r.c.Sync(menuTestSettings())
	if len(r.native.menus) != 1 {
		t.Fatalf("Sync with unchanged entries sent a menu; menus=%d", len(r.native.menus))
	}

	all := menuTestSettings()
	all.ShowAllActionsInMenu = true
	r.c.Sync(all)
	if len(r.native.menus) != 2 {
		t.Fatalf("showAllActionsInMenu change sent %d menus; want 2", len(r.native.menus))
	}
	for _, e := range r.native.menus[1] {
		if e.Kind == menuEntrySubmenuBegin {
			t.Fatal("show-all menu has a submenu")
		}
	}

	shortcuts := menuTestSettings()
	shortcuts.ShowAllActionsInMenu = true
	shortcuts.Shortcuts = []Shortcut{{Key: "Left", Modifiers: []string{"Command", "Option"}, Action: "left-half"}}
	r.c.Sync(shortcuts)
	if len(r.native.menus) != 3 {
		t.Fatalf("shortcut change sent %d menus; want 3", len(r.native.menus))
	}
	var keyed menuEntry
	for _, e := range r.native.menus[2] {
		if e.Tag == menuTagWindowActionBase {
			keyed = e
		}
	}
	if keyed.KeyEquivalent != "" || keyed.ModifierMask != nsEventModifierCommand|nsEventModifierOption {
		t.Fatalf("left-half key equivalent = %+v", keyed)
	}
}

func TestMenuBarWindowActionClickRunsMenuPathWithoutCursorMove(t *testing.T) {
	r := newMenuRig(t, false, menuTestSettings())
	window := fakeState("w", Rect{10, 10, 20, 20})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": window}, next: []string{"w", "w"}}
	rec := &warpRecorder{ok: true}
	r.session.open = backend.open
	r.session.displays = backend.displays
	r.session.moveCursor = true
	r.session.warpCursor = rec.warp

	if err := r.click(menuTagFor(t, "left-half"), ""); err != nil {
		t.Fatal(err)
	}
	if len(window.applied) != 1 || !sameFrame(window.applied[0], Rect{0, 0, 50, 100}) {
		t.Fatalf("menu click applied %+v; want the left half", window.applied)
	}
	if len(rec.calls) != 0 {
		t.Fatalf("menu click warped the cursor %v; the menu source does not move it", rec.calls)
	}

	// The same action from a keyboard source does move the cursor, which is the
	// difference the menu path keeps.
	if err := r.session.Perform("right-half"); err != nil {
		t.Fatal(err)
	}
	if len(rec.calls) != 1 {
		t.Fatalf("keyboard-source action warped %d times; want 1", len(rec.calls))
	}
}

func TestMenuBarWindowActionClickErrorIsReturned(t *testing.T) {
	r := newMenuRig(t, false, menuTestSettings())
	if err := r.click(menuTagFor(t, "maximize"), ""); !errors.Is(err, errMenuOpened) {
		t.Fatalf("err=%v; want the window lookup error", err)
	}
	if r.opened != 1 {
		t.Fatalf("opened=%d", r.opened)
	}
}

func TestMenuBarKeyEquivalentsFollowShortcutSuspension(t *testing.T) {
	settings := menuTestSettings()
	settings.ShowAllActionsInMenu = true
	settings.Shortcuts = []Shortcut{{Key: "Left", Modifiers: []string{"Command", "Option"}, Action: "left-half"}}
	r := newMenuRig(t, true, settings)
	input := frontmostMenuInput("com.example.app")
	if !r.present(input).ShowKeyEquivalents {
		t.Fatal("key equivalents hidden while shortcuts are active")
	}

	if err := r.c.Poll(); err != nil {
		t.Fatal(err)
	}

	r.c.todo.suspended = true
	if err := r.c.Poll(); err != nil {
		t.Fatal(err)
	}
	if r.present(input).ShowKeyEquivalents {
		t.Fatal("key equivalents shown while the shortcuts are paused")
	}

	r.c.todo.suspended = false
	if err := r.c.Poll(); err != nil {
		t.Fatal(err)
	}
	if !r.present(input).ShowKeyEquivalents {
		t.Fatal("key equivalents not shown again after resume")
	}
}

func TestMenuBarDisplayMovesHideWithCombinedDisplayMode(t *testing.T) {
	settings := menuTestSettings()
	r := newMenuRig(t, true, settings)
	input := frontmostMenuInput("com.example.app")
	if r.present(input).HideDisplayMoves {
		t.Fatal("display moves hidden while the setting is off on two displays")
	}
	single := input
	single.ScreenCount = 1
	if !r.present(single).HideDisplayMoves {
		t.Fatal("display moves shown on one display")
	}
	combined := menuTestSettings()
	combined.CombinedDisplayMode = true
	r.c.Sync(combined)
	if !r.present(input).HideDisplayMoves {
		t.Fatal("display moves shown in combined display mode")
	}
}

func TestMenuBarSyncWithoutStartSendsNothing(t *testing.T) {
	native := &fakeMenuBar{startErr: errors.New("no status bar")}
	c := &menuBarController{native: native, session: newActionSession(menuTestSettings())}
	_ = c.Start()
	c.Sync(menuTestSettings())
	if len(native.menus) != 0 {
		t.Fatalf("menus=%d", len(native.menus))
	}
}

// attachLoginItem gives the rig a LaunchAgent over temporary directories and
// syncs the menu, so the state reflects the agent.
func attachLoginItem(t *testing.T, r *menuRig, settings SettingsSnapshot) *loginItemAgent {
	t.Helper()
	agent, _ := newTestLoginItemAgent(t)
	r.c.loginItem = &launchAgentBackend{agent: agent}
	r.c.Sync(settings)
	return agent
}

func TestMenuBarLaunchAtLoginItemPlacedBeforeQuit(t *testing.T) {
	r := newMenuRig(t, true, menuTestSettings())
	menu := r.native.menus[0]
	n := len(menu)
	if menu[n-1].Tag != menuTagQuit || menu[n-2].Tag != menuTagSeparatorLogin || menu[n-3].Tag != menuTagLaunchAtLogin {
		t.Fatalf("the menu does not end with Launch at Login, a separator and Quit: %+v", menu[n-3:])
	}
	if item := menu[n-3]; item.Kind != menuEntryItem || item.Title != "Launch at Login" || item.Disabled {
		t.Fatalf("Launch at Login entry = %+v", item)
	}
}

func TestMenuBarLaunchAtLoginToggleWritesSettingAndAgent(t *testing.T) {
	r := newMenuRig(t, true, menuTestSettings())
	agent := attachLoginItem(t, r, menuTestSettings())
	input := frontmostMenuInput("com.example.app")
	if r.presentedItem(t, input, menuTagLaunchAtLogin).State != 0 {
		t.Fatal("Launch at Login item checked before the agent exists")
	}

	if err := r.click(menuTagLaunchAtLogin, ""); err != nil {
		t.Fatal(err)
	}
	if !r.fileSettings(t).LaunchOnLogin {
		t.Fatal("launchOnLogin not written by the first toggle")
	}
	status, err := agent.Status()
	if err != nil || !status.Installed {
		t.Fatalf("agent after toggle on: status=%+v err=%v", status, err)
	}
	if item := r.presentedItem(t, input, menuTagLaunchAtLogin); item.State != 1 || r.reloads != 1 {
		t.Fatalf("after toggle on: item=%+v reloads=%d", item, r.reloads)
	}

	if err := r.click(menuTagLaunchAtLogin, ""); err != nil {
		t.Fatal(err)
	}
	if r.fileSettings(t).LaunchOnLogin {
		t.Fatal("launchOnLogin still set after the second toggle")
	}
	if _, err := os.Stat(agent.plistPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("second toggle left the agent: %v", err)
	}
	if item := r.presentedItem(t, input, menuTagLaunchAtLogin); item.State != 0 || r.reloads != 2 {
		t.Fatalf("after toggle off: item=%+v reloads=%d", item, r.reloads)
	}
}

func TestMenuBarLaunchAtLoginStateFollowsInstalledAgentAtSync(t *testing.T) {
	r := newMenuRig(t, true, menuTestSettings())
	agent := attachLoginItem(t, r, menuTestSettings())
	if _, err := agent.Install(r.path, true); err != nil {
		t.Fatal(err)
	}
	r.c.Sync(menuTestSettings())
	if item := r.presentedItem(t, frontmostMenuInput("com.example.app"), menuTagLaunchAtLogin); item.State != 1 {
		t.Fatalf("Launch at Login item after Sync with an installed agent = %+v", item)
	}
}

func TestMenuBarLaunchAtLoginRefusedWithoutConfig(t *testing.T) {
	r := newMenuRig(t, false, menuTestSettings())
	agent := attachLoginItem(t, r, menuTestSettings())
	if err := r.click(menuTagLaunchAtLogin, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(agent.plistPath); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("refused toggle installed the agent: %v", err)
	}
	if r.reloads != 0 || !slices.ContainsFunc(r.logs, func(s string) bool { return strings.Contains(s, "needs --config") }) {
		t.Fatalf("refused toggle reloads=%d logs=%v", r.reloads, r.logs)
	}
}

func TestMenuBarLaunchAtLoginAgentFailureIsReturnedAfterReload(t *testing.T) {
	r := newMenuRig(t, true, menuTestSettings())
	agent := attachLoginItem(t, r, menuTestSettings())
	agent.executable = func() (string, error) { return "", errors.New("no running binary") }
	if err := r.click(menuTagLaunchAtLogin, ""); err == nil || !strings.Contains(err.Error(), "no running binary") {
		t.Fatalf("click error = %v; want the agent failure", err)
	}
	if !r.fileSettings(t).LaunchOnLogin {
		t.Fatal("the setting was not written before the agent failed")
	}
	if item := r.presentedItem(t, frontmostMenuInput("com.example.app"), menuTagLaunchAtLogin); r.reloads != 1 || item.State != 0 {
		t.Fatalf("after failed install: reloads=%d item=%+v", r.reloads, item)
	}
}

func TestWindowActionMenuItemsCarryUpstreamImages(t *testing.T) {
	settings := menuTestSettings()
	settings.ShowAllActionsInMenu = true
	entries := menuBarEntries(settings)
	withImage := 0
	for _, e := range entries {
		if e.Kind != menuEntryItem || e.Tag < menuTagWindowActionBase || e.Tag >= menuTagSubmenuBase {
			if e.Image != "" {
				t.Fatalf("fixed item %d has an image %q", e.Tag, e.Image)
			}
			continue
		}
		if e.Image == "" || len(menuImageData(e.Image)) == 0 {
			t.Fatalf("action item %q (tag %d) has no embedded image %q", e.Title, e.Tag, e.Image)
		}
		withImage++
	}
	if withImage == 0 {
		t.Fatal("no action item has an image")
	}
}
