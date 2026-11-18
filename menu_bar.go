package main

import (
	"slices"
)

// Menu bar status item (upstream issue #17, the status menu of AppDelegate and
// RectangleStatusItem). It is opt-in with listen --menu-bar. It lists the window
// actions, as upstream's addWindowActionMenuItems does (see menu_actions.go), and
// the ignore-app, Todo, launch at login and quit items. The settings window,
// hideMenuBarIcon and upstream's authorization window are not ported. While
// Accessibility access is missing, the status item shows the unauthorized menu
// instead, see accessibility_onboarding.go.
//
// The native menu is tracked modally inside NSApp's event dispatch, so the listener
// loop is blocked while the menu is open. A click is queued by the native side and
// run by Poll on the next loop iteration. Go sends the whole menu when the settings
// change, and the item states are pushed from here, which the native menu applies
// each time it opens.
//
// Ignore and Use as Todo App write the --config file, and then reload the listener
// through the same path as SIGHUP. Without --config both items are disabled.
// Launch at Login writes launchOnLogin to the same file, installs or removes the
// LaunchAgent (login_item.go), and reloads the same way.
//
// A window action runs through the session's Perform path with keyboard false: it
// skips Mission Control suppression and the keyboard-only cursor move, as upstream's
// menu source does, and it still checks disabledApps.

// Menu item tags shared with native_darwin.m. Window-action item tags come from
// menu_actions.go.
const (
	menuTagIgnoreApp       = 1
	menuTagTodoMode        = 2
	menuTagUseTodoApp      = 3
	menuTagReflowTodo      = 4
	menuTagQuit            = 5
	menuTagLaunchAtLogin   = 6
	menuTagSeparatorIgnore = 10
	menuTagSeparatorTodo   = 11
	menuTagSeparatorLogin  = 12
)

// Unauthorized menu tags, shared with native_darwin.m. The menu is shown while
// Accessibility access is missing, before the listener starts.
const (
	menuTagUnauthorizedTitle     = 20
	menuTagAuthorize             = 21
	menuTagSeparatorUnauthorized = 22
)

// menuBarState is what the native menu shows when it next opens.
type menuBarState struct {
	DisabledApps []string
	TodoEnabled  bool
	TodoMode     bool
	HasConfig    bool
	// CombinedDisplay hides the display moves on a single screen or in combined
	// display mode, and ShowKeyEquivalents shows the key equivalents of the window
	// actions, which are hidden while the shortcuts are paused.
	CombinedDisplay    bool
	ShowKeyEquivalents bool
	// LaunchAtLogin is true while the LaunchAgent is installed.
	LaunchAtLogin bool
}

func (s menuBarState) equal(o menuBarState) bool {
	return slices.Equal(s.DisabledApps, o.DisabledApps) && s.TodoEnabled == o.TodoEnabled &&
		s.TodoMode == o.TodoMode && s.HasConfig == o.HasConfig &&
		s.CombinedDisplay == o.CombinedDisplay && s.ShowKeyEquivalents == o.ShowKeyEquivalents &&
		s.LaunchAtLogin == o.LaunchAtLogin
}

// menuBarClick is one clicked item. BundleID is the application the menu named when
// it opened, which may differ from the frontmost application at the click.
type menuBarClick struct {
	Tag      int
	BundleID string
}

// menuBarNative is the status item and its menu. Tests substitute a fake.
type menuBarNative interface {
	// Start creates the status item. It fails when the item cannot be created.
	Start() error
	// Stop removes the status item; it is safe to call when it is not started.
	Stop()
	// SetMenu replaces the menu with the flat entry list.
	SetMenu([]menuEntry)
	// SetState pushes the state the menu shows when it next opens.
	SetState(menuBarState)
	// Take returns the oldest clicked item and clears it, or reports false.
	Take() (menuBarClick, bool)
}

// menuBarController runs the status item for one listener session.
type menuBarController struct {
	native  menuBarNative
	session *actionSession
	todo    *todoHotkeys
	// configPath is the --config file, or empty when there is none.
	configPath string
	// reload applies the configuration file through the SIGHUP path. Nil without
	// a configuration file. It returns only a fatal error.
	reload func() error
	// quit ends the listener.
	quit func()
	// loginItem installs and removes the LaunchAgent for Launch at Login. Nil when
	// the home directory is unknown, which disables the item's effect.
	loginItem *loginItemAgent
	// launchAtLogin is whether the LaunchAgent was installed when the menu was last
	// synced or toggled. It is not re-read on each poll.
	launchAtLogin bool
	logf          func(format string, args ...any)
	started       bool
	// entries is the menu last sent, and combinedDisplay is the combinedDisplayMode
	// setting last synced. pushed is the state last sent, so an idle poll sends
	// the state again only when it changed, such as when the shortcuts pause.
	entries         []menuEntry
	combinedDisplay bool
	pushed          *menuBarState
}

// Start creates the status item. A failure leaves the controller inert.
func (c *menuBarController) Start() error {
	if c.started {
		return nil
	}
	if err := c.native.Start(); err != nil {
		return err
	}
	c.started = true
	return nil
}

// Stop removes the status item if it is started.
func (c *menuBarController) Stop() {
	if c.started {
		c.native.Stop()
		c.started = false
		c.entries = nil
		c.pushed = nil
	}
}

// Sync sends the menu for settings when its entries changed, and then pushes the
// state, with the session's effective Todo mode. It runs at start and after every
// reload.
func (c *menuBarController) Sync(settings listenerConfig) {
	if !c.started {
		return
	}
	c.combinedDisplay = settings.CombinedDisplayMode
	c.refreshLaunchAtLogin()
	entries := menuBarEntries(settings)
	if !slices.Equal(entries, c.entries) {
		c.native.SetMenu(entries)
		c.entries = entries
	}
	c.push(settings.DisabledApps, settings.Todo)
}

// Poll runs the oldest queued click, if any, and then pushes the state again. An
// idle poll pushes the state only when it changed. A fatal error from the reload is
// returned unchanged, so the listener stops. Other errors are returned for the
// listener to report.
func (c *menuBarController) Poll() error {
	if !c.started {
		return nil
	}
	click, ok := c.native.Take()
	if !ok {
		if next := c.state(c.session.disabledApps, c.session.todoEnabled); c.pushed == nil || !next.equal(*c.pushed) {
			c.push(c.session.disabledApps, c.session.todoEnabled)
		}
		return nil
	}
	err := c.handle(click)
	c.push(c.session.disabledApps, c.session.todoEnabled)
	return err
}

func (c *menuBarController) state(disabledApps []string, todoEnabled bool) menuBarState {
	showKeys := c.todo == nil || !c.todo.suspended
	return menuBarState{
		DisabledApps:       slices.Clone(disabledApps),
		TodoEnabled:        todoEnabled,
		TodoMode:           c.session.todoModeOn,
		HasConfig:          c.configPath != "",
		CombinedDisplay:    c.combinedDisplay,
		ShowKeyEquivalents: showKeys,
		LaunchAtLogin:      c.launchAtLogin,
	}
}

func (c *menuBarController) push(disabledApps []string, todoEnabled bool) {
	state := c.state(disabledApps, todoEnabled)
	c.pushed = &state
	c.native.SetState(state)
}

// menuBarEntries returns the whole status menu for settings: the window-action
// section, then the Ignore, Todo and Quit items, as upstream's main menu does.
func menuBarEntries(settings listenerConfig) []menuEntry {
	tree := buildWindowActionMenu(settings.ShowAdditionalSizesInMenu, settings.ShowAllActionsInMenu)
	entries := flattenWindowActionMenu(tree, windowActionKeyEquivalents(settings.Shortcuts))
	return append(entries,
		menuEntry{Kind: menuEntryItem, Tag: menuTagIgnoreApp, Title: "Ignore"},
		menuEntry{Kind: menuEntrySeparator, Tag: menuTagSeparatorIgnore},
		menuEntry{Kind: menuEntryItem, Tag: menuTagTodoMode, Title: "Enable Todo Mode"},
		menuEntry{Kind: menuEntryItem, Tag: menuTagUseTodoApp, Title: "Use as Todo App"},
		menuEntry{Kind: menuEntryItem, Tag: menuTagReflowTodo, Title: "Reflow Todo"},
		menuEntry{Kind: menuEntrySeparator, Tag: menuTagSeparatorTodo},
		menuEntry{Kind: menuEntryItem, Tag: menuTagLaunchAtLogin, Title: "Launch at Login"},
		menuEntry{Kind: menuEntrySeparator, Tag: menuTagSeparatorLogin},
		menuEntry{Kind: menuEntryItem, Tag: menuTagQuit, Title: "Quit rectanglego"},
	)
}

// ShowUnauthorized replaces the menu with the unauthorized menu, which offers
// Authorize and Quit while Accessibility access is missing. The next Sync sends the
// main menu, because the entries last sent are cleared here. It does nothing when
// the status item is not started.
func (c *menuBarController) ShowUnauthorized() {
	if !c.started {
		return
	}
	c.native.SetMenu(unauthorizedMenuEntries())
	c.entries = nil
}

// unauthorizedMenuEntries is the menu shown while Accessibility access is missing,
// as upstream's unauthorizedMenu: a disabled notice, Authorize, a separator and Quit.
func unauthorizedMenuEntries() []menuEntry {
	return []menuEntry{
		{Kind: menuEntryItem, Tag: menuTagUnauthorizedTitle, Title: "Not Authorized to Control Your Computer", Disabled: true},
		{Kind: menuEntryItem, Tag: menuTagAuthorize, Title: "Authorize…"},
		{Kind: menuEntrySeparator, Tag: menuTagSeparatorUnauthorized},
		{Kind: menuEntryItem, Tag: menuTagQuit, Title: "Quit rectanglego"},
	}
}

func (c *menuBarController) handle(click menuBarClick) error {
	switch click.Tag {
	case menuTagIgnoreApp:
		return c.ignoreApp(click.BundleID)
	case menuTagTodoMode:
		if !c.session.todoEnabled {
			c.log("menu bar: Enable Todo Mode ignored while todo is off")
			return nil
		}
		return c.todo.toggle()
	case menuTagUseTodoApp:
		return c.useTodoApp(click.BundleID)
	case menuTagReflowTodo:
		if !c.session.todoEnabled {
			c.log("menu bar: Reflow Todo ignored while todo is off")
			return nil
		}
		return c.session.reflowTodo(true)
	case menuTagLaunchAtLogin:
		return c.toggleLaunchAtLogin()
	case menuTagQuit:
		if c.quit != nil {
			c.quit()
		}
	default:
		if action, ok := windowMenuActionForTag(click.Tag); ok {
			return c.session.PerformMenu(action)
		}
	}
	return nil
}

// ignoreApp toggles bundleID in disabledApps of the configuration file, as
// upstream's ignoreFrontMostApp does, and then reloads the listener.
func (c *menuBarController) ignoreApp(bundleID string) error {
	if c.configPath == "" {
		c.log("menu bar: Ignore needs --config so the change can be saved")
		return nil
	}
	if bundleID == "" {
		return nil
	}
	if _, err := editSettingsFile(c.configPath, WriteSettingsFile, func(s *SettingsSnapshot) bool {
		s.DisabledApps = flipDisabledApp(s.DisabledApps, bundleID)
		return true
	}); err != nil {
		return err
	}
	return c.reloadListener()
}

// useTodoApp sets todoApplication in the configuration file to bundleID, reloads
// the listener, and then runs the Todo reflow when Todo mode is on, as upstream's
// setTodoApp followed by moveAllIfNeeded does.
func (c *menuBarController) useTodoApp(bundleID string) error {
	if c.configPath == "" {
		c.log("menu bar: Use as Todo App needs --config so the change can be saved")
		return nil
	}
	if bundleID == "" {
		return nil
	}
	if _, err := editSettingsFile(c.configPath, WriteSettingsFile, func(s *SettingsSnapshot) bool {
		if s.TodoApplication == bundleID {
			return false
		}
		s.TodoApplication = bundleID
		return true
	}); err != nil {
		return err
	}
	if err := c.reloadListener(); err != nil {
		return err
	}
	if c.session.todoEnabled && c.session.todoModeOn {
		return c.session.reflowTodo(true)
	}
	return nil
}

// toggleLaunchAtLogin turns Launch at Login on or off, as the item shows it. It
// first writes launchOnLogin to the --config file, then installs or removes the
// LaunchAgent for this listener's arguments, and then reloads the listener. The
// state is read again afterwards, so a failed agent change is shown as it is. A
// failed change leaves the file as written, and the next listener start installs
// the agent again while the setting is on.
func (c *menuBarController) toggleLaunchAtLogin() error {
	if c.configPath == "" {
		c.log("menu bar: Launch at Login needs --config so the change can be saved")
		return nil
	}
	if c.loginItem == nil {
		c.log("menu bar: Launch at Login unavailable: the home directory is unknown")
		return nil
	}
	status, err := c.loginItem.Status()
	if err != nil {
		return err
	}
	enable := !status.Installed
	if _, err := editSettingsFile(c.configPath, WriteSettingsFile, func(s *SettingsSnapshot) bool {
		if s.LaunchOnLogin == enable {
			return false
		}
		s.LaunchOnLogin = enable
		return true
	}); err != nil {
		return err
	}
	var agentErr error
	if enable {
		_, agentErr = c.loginItem.Install(c.configPath, true)
	} else {
		_, agentErr = c.loginItem.Remove()
	}
	c.refreshLaunchAtLogin()
	if err := c.reloadListener(); err != nil {
		return err
	}
	return agentErr
}

// refreshLaunchAtLogin reads whether the LaunchAgent is installed. A status error
// is logged and reads as not installed.
func (c *menuBarController) refreshLaunchAtLogin() {
	c.launchAtLogin = false
	if c.loginItem == nil {
		return
	}
	status, err := c.loginItem.Status()
	if err != nil {
		c.log("menu bar: %v", err)
		return
	}
	c.launchAtLogin = status.Installed
}

func (c *menuBarController) reloadListener() error {
	if c.reload == nil {
		return nil
	}
	return c.reload()
}

func (c *menuBarController) log(format string, args ...any) {
	if c.logf != nil {
		c.logf(format, args...)
	}
}

// flipDisabledApp returns disabledApps with bundleID added when it is absent and
// removed when it is present, using the same rules as the ignore-app and
// unignore-app tasks.
func flipDisabledApp(disabledApps []string, bundleID string) []string {
	task := taskIgnoreApp
	if slices.Contains(disabledApps, bundleID) {
		task = taskUnignoreApp
	}
	updated, _ := applyDisabledAppTask(disabledApps, task, bundleID)
	return updated
}
