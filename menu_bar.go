package main

import (
	"slices"
	"strings"
	"sync"

	"github.com/amammay/gowindowmanager/internal/localize"
)

// Menu bar status item (upstream issue #17, the status menu of AppDelegate and
// RectangleStatusItem). It is opt-in with listen --menu-bar. It lists the window
// actions, as upstream's addWindowActionMenuItems does (see menu_actions.go), and
// the ignore-app, Todo, Settings…, launch at login and quit items. Settings… opens
// the settings window (settings_window.go). Upstream's authorization window is not
// ported. While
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
// The item follows hideMenubarIcon. While it is set the item is removed from the
// menu bar and nothing is created, and each reload applies the setting again. When
// the user removes the item with Command-drag, the setting is written to the --config
// file and the listener reloads, so the item stays away; without --config it stays
// away for the session. OpenMenu shows the menu for a relaunch, adding the item for
// one click when it is hidden (relaunch.go).
//
// A window action runs through the session's Perform path with keyboard false: it
// skips Mission Control suppression and the keyboard-only cursor move, as upstream's
// menu source does, and it still checks disabledApps.

// Menu item tags shared with native_statusmenu_darwin.m. Window-action item tags come from
// menu_actions.go.
const (
	menuTagIgnoreApp       = 1
	menuTagTodoMode        = 2
	menuTagUseTodoApp      = 3
	menuTagReflowTodo      = 4
	menuTagQuit            = 5
	menuTagLaunchAtLogin   = 6
	menuTagUseTodoWindow   = 7
	menuTagSettings        = 8
	menuTagSeparatorIgnore = 10
	menuTagSeparatorTodo   = 11
	menuTagSeparatorLogin  = 12
)

// Unauthorized menu tags, shared with native_statusmenu_darwin.m. The menu is shown while
// Accessibility access is missing, before the listener starts.
const (
	menuTagUnauthorizedTitle     = 20
	menuTagAuthorize             = 21
	menuTagSeparatorUnauthorized = 22
)

// menuBarState is the listener state that presentMenu decides from when the menu
// opens.
type menuBarState struct {
	DisabledApps    []string
	TodoEnabled     bool
	TodoMode        bool
	TodoApplication string
	TodoWindowID    stackWindowID
	HasConfig       bool
	// CombinedDisplay hides the display moves in combined display mode, and
	// ShowKeyEquivalents shows the key equivalents of the window actions, which are
	// hidden while the shortcuts are paused.
	CombinedDisplay    bool
	ShowKeyEquivalents bool
	// LaunchAtLogin is true while the login item is enabled.
	LaunchAtLogin bool
}

func (s menuBarState) equal(o menuBarState) bool {
	return slices.Equal(s.DisabledApps, o.DisabledApps) && s.TodoEnabled == o.TodoEnabled &&
		s.TodoMode == o.TodoMode && s.TodoApplication == o.TodoApplication && s.TodoWindowID == o.TodoWindowID &&
		s.HasConfig == o.HasConfig &&
		s.CombinedDisplay == o.CombinedDisplay && s.ShowKeyEquivalents == o.ShowKeyEquivalents &&
		s.LaunchAtLogin == o.LaunchAtLogin
}

// menuBarClick is one clicked item. BundleID is the application the menu named when
// it opened, which may differ from the frontmost application at the click.
// WindowID is the focused window at menu opening for the Todo window item.
type menuBarClick struct {
	Tag      int
	BundleID string
	WindowID stackWindowID
}

// menuBarNative is the status item and its menu. Tests substitute a fake.
type menuBarNative interface {
	// Start creates the status item. It fails when the item cannot be created.
	Start() error
	// Stop removes the status item; it is safe to call when it is not started.
	Stop()
	// SetMenu replaces the menu with the flat entry list.
	SetMenu([]menuEntry)
	// Take returns the oldest clicked item and clears it, or reports false.
	Take() (menuBarClick, bool)
	// ClickButton opens the menu as a click on the item does, and returns when the
	// menu closes. It does nothing when the item is not started.
	ClickButton()
	// TakeRemoved reports once that the user removed the item from the menu bar.
	TakeRemoved() bool
	// SetPresenter registers what the menu shows when it opens. A nil presenter
	// leaves the sent entries as they are.
	SetPresenter(present func(menuOpenInput) menuPresentation)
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
	// openAccessibility opens the Accessibility pane of System Settings for the
	// unauthorized menu's Authorize item. Nil disables the item's effect.
	openAccessibility func() error
	// loginItem enables and disables the login item for Launch at Login (the
	// LaunchAgent, or SMAppService in the app bundle). Nil when the home directory
	// is unknown, which disables the item's effect.
	loginItem launchAtLoginBackend
	// launchAtLogin is whether the login item was enabled when the menu was last
	// synced or toggled. It is not re-read on each poll.
	launchAtLogin bool
	logf          func(format string, args ...any)
	// settingsWindow is the native settings window that Settings… opens. Nil
	// disables the item's effect.
	settingsWindow settingsWindowNative
	// settingsErrors maps a settings control to why its last change was refused,
	// which the window shows on the row.
	settingsErrors map[string]string
	// displays lists the displays and the primary index, for the settings that
	// depend on the screen. Nil leaves them unconverted.
	displays func() ([]Display, int, error)
	started  bool
	// hidden is whether the item is removed on purpose: by hideMenubarIcon, or by
	// the user for this session when there is no configuration file to save it.
	hidden bool
	// settings is the configuration last synced. OpenMenu sends its menu when it
	// adds the item back.
	settings listenerConfig
	// unauthorized is whether Accessibility access is missing, so that the item
	// shows the unauthorized menu, also when it is added while access is missing.
	unauthorized bool
	// entries is the menu last sent, and combinedDisplay is the combinedDisplayMode
	// setting last synced. pushed is the state recorded last, so an idle poll
	// replaces it only when it changed, such as when the shortcuts pause.
	entries         []menuEntry
	combinedDisplay bool
	pushed          *menuBarState
	// presentMu guards the snapshot the native menu reads from the main thread
	// while it opens: the menu last sent and the state last pushed.
	presentMu      sync.Mutex
	presentEntries []menuEntry
	presentState   menuBarState
}

// Start creates the status item. A failure leaves the controller inert.
func (c *menuBarController) Start() error {
	if c.started {
		return nil
	}
	return c.startNative()
}

// startNative creates the item and registers what it asks when it opens. The
// presenter is registered before the item can be clicked.
func (c *menuBarController) startNative() error {
	if err := c.native.Start(); err != nil {
		return err
	}
	c.native.SetPresenter(c.present)
	c.started = true
	return nil
}

// Stop removes the status item if it is started.
func (c *menuBarController) Stop() {
	if c.started {
		c.native.SetPresenter(nil)
		c.native.Stop()
		c.started = false
		c.entries = nil
		c.pushed = nil
		c.presentMu.Lock()
		c.presentEntries = nil
		c.presentMu.Unlock()
	}
}

// present is what the status menu asks when it opens. It decides from the menu
// last sent and the state last pushed, so the main thread never reads the
// listener's fields.
func (c *menuBarController) present(input menuOpenInput) menuPresentation {
	c.presentMu.Lock()
	entries, state := c.presentEntries, c.presentState
	c.presentMu.Unlock()
	return presentMenu(entries, state, input)
}

// sendMenu replaces the native menu and records it for present.
func (c *menuBarController) sendMenu(entries []menuEntry) {
	c.native.SetMenu(entries)
	c.entries = entries
	c.presentMu.Lock()
	c.presentEntries = entries
	c.presentMu.Unlock()
}

// applyVisibility removes the item when hidden and creates it when it is not. It
// does nothing when the item is already in that state, and a failed creation is
// returned with the item absent.
func (c *menuBarController) applyVisibility(hidden bool) error {
	c.hidden = hidden
	if hidden {
		c.Stop()
		return nil
	}
	return c.Start()
}

// Close removes the status item and closes the settings window, when the
// listener ends.
func (c *menuBarController) Close() {
	c.Stop()
	if c.settingsWindow != nil {
		c.settingsWindow.Close()
	}
}

// Sync applies hideMenubarIcon, then sends the menu for settings when its entries
// changed, and then pushes the state, with the session's effective Todo mode. It
// runs at start and after every reload. An open settings window shows the settings
// too, also while the item is hidden.
func (c *menuBarController) Sync(settings listenerConfig) {
	c.settings = settings
	defer c.updateSettings()
	if err := c.applyVisibility(settings.HideMenubarIcon); err != nil {
		c.log("menu bar: %v", err)
		return
	}
	if !c.started {
		return
	}
	c.syncContent(settings)
}

// syncContent sends the menu and pushes the state for settings. The item must be
// started.
func (c *menuBarController) syncContent(settings listenerConfig) {
	c.combinedDisplay = settings.CombinedDisplayMode
	c.refreshLaunchAtLogin()
	entries := menuBarEntries(settings)
	if c.unauthorized {
		entries = unauthorizedMenuEntries()
	}
	if !slices.Equal(entries, c.entries) {
		c.sendMenu(entries)
	}
	c.push(settings.DisabledApps, settings.Todo)
}

// OpenMenu opens the status menu as upstream's RectangleStatusItem.openMenu does:
// it adds the item when it is absent, clicks it, runs the clicks the menu queued,
// and removes the item again when it is hidden. The menu is tracked modally, so
// OpenMenu returns when the menu closes.
func (c *menuBarController) OpenMenu() error {
	if !c.started {
		if err := c.startNative(); err != nil {
			return err
		}
		c.entries = nil
		c.pushed = nil
		c.syncContent(c.settings)
	}
	c.native.ClickButton()
	err := c.Poll()
	if c.hidden {
		c.Stop()
	}
	return err
}

// iconRemoved handles the user removing the item from the menu bar. The item stays
// removed: with --config the hideMenubarIcon setting is written and the listener
// reloads, as the other menu items do. Without --config it stays removed for this
// session only, and the log says so.
func (c *menuBarController) iconRemoved() error {
	c.Stop()
	c.hidden = true
	if c.configPath == "" {
		c.log("menu bar: the icon was removed and stays hidden for this session; use --config to save hideMenubarIcon")
		return nil
	}
	if _, err := editSettingsFile(c.configPath, WriteSettingsFile, func(s *SettingsSnapshot) bool {
		if s.HideMenubarIcon {
			return false
		}
		s.HideMenubarIcon = true
		return true
	}); err != nil {
		return err
	}
	return c.reloadListener()
}

// Poll handles a removal from the menu bar first. It then runs the oldest queued
// click, if any, and pushes the state again. An idle poll pushes the state only
// when it changed. A fatal error from the reload is returned unchanged, so the
// listener stops. Other errors are returned for the listener to report.
func (c *menuBarController) Poll() error {
	// The settings window stays open while the item is hidden, so its changes are
	// applied first and whether or not the item is started.
	if err := c.pollSettings(); err != nil {
		return err
	}
	if !c.started {
		return nil
	}
	if c.native.TakeRemoved() {
		return c.iconRemoved()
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
	var todoWindowID stackWindowID
	if c.session.todoWindow.known {
		todoWindowID = c.session.todoWindow.id
	}
	return menuBarState{
		DisabledApps:       slices.Clone(disabledApps),
		TodoEnabled:        todoEnabled,
		TodoMode:           c.session.todoModeOn,
		TodoApplication:    c.session.todoApplication,
		TodoWindowID:       todoWindowID,
		HasConfig:          c.configPath != "",
		CombinedDisplay:    c.combinedDisplay,
		ShowKeyEquivalents: showKeys,
		LaunchAtLogin:      c.launchAtLogin,
	}
}

// push records the state the menu shows when it opens. Poll calls it on an idle
// loop only when the state changed, so the snapshot is not replaced needlessly.
func (c *menuBarController) push(disabledApps []string, todoEnabled bool) {
	state := c.state(disabledApps, todoEnabled)
	c.pushed = &state
	c.presentMu.Lock()
	c.presentState = state
	c.presentMu.Unlock()
}

// menuBarEntries returns the whole status menu for settings: the window-action
// section, then the Ignore, Todo and Quit items, as upstream's main menu does.
func menuBarEntries(settings listenerConfig) []menuEntry {
	tree := buildWindowActionMenu(settings.ShowAdditionalSizesInMenu, settings.ShowAllActionsInMenu)
	entries := flattenWindowActionMenu(tree, windowActionKeyEquivalents(settings.Shortcuts))
	return append(entries,
		// The Todo items come first and the Ignore item follows them, as in upstream,
		// whose storyboard items trail the dynamically inserted ones. The Ignore and
		// Use as Todo App titles are templates: the native menu replaces
		// frontmost.app with the application's name when the menu opens.
		menuEntry{Kind: menuEntryItem, Tag: menuTagTodoMode, Title: localize.Text("Enable Todo Mode")},
		menuEntry{Kind: menuEntryItem, Tag: menuTagUseTodoApp, Title: localize.Text("Use frontmost.app as Todo App")},
		menuEntry{Kind: menuEntryItem, Tag: menuTagUseTodoWindow, Title: localize.Text("Use as Todo Window")},
		menuEntry{Kind: menuEntryItem, Tag: menuTagReflowTodo, Title: localize.Text("Reflow Todo")},
		menuEntry{Kind: menuEntrySeparator, Tag: menuTagSeparatorTodo},
		menuEntry{Kind: menuEntryItem, Tag: menuTagIgnoreApp, Title: localize.Text("Ignore frontmost.app")},
		menuEntry{Kind: menuEntrySeparator, Tag: menuTagSeparatorIgnore},
		// Settings… follows the Ignore separator, as in upstream's storyboard menu.
		// Its Command-comma key equivalent is the one upstream's app menu gives it.
		menuEntry{Kind: menuEntryItem, Tag: menuTagSettings, Title: settingsWindowTitle(), KeyEquivalent: ",", ModifierMask: nsEventModifierCommand},
		// Launch at Login has no catalog entry (upstream's is "Launch on login"), so it
		// stays English.
		menuEntry{Kind: menuEntryItem, Tag: menuTagLaunchAtLogin, Title: localize.Text("Launch at Login")},
		menuEntry{Kind: menuEntrySeparator, Tag: menuTagSeparatorLogin},
		menuEntry{Kind: menuEntryItem, Tag: menuTagQuit, Title: quitTitle()},
	)
}

// quitTitle is upstream's Quit Rectangle with the product name of this CLI, which
// is gowindowmanager, so the brand word is replaced in the localized text.
func quitTitle() string {
	return strings.Replace(localize.Text("Quit Rectangle"), "Rectangle", "gowindowmanager", 1)
}

// ShowUnauthorized replaces the menu with the unauthorized menu, which offers
// Authorize and Quit while Accessibility access is missing. An item that is not
// started gets that menu when it is added. ShowAuthorized ends this.
func (c *menuBarController) ShowUnauthorized() {
	c.unauthorized = true
	if c.started {
		c.sendMenu(unauthorizedMenuEntries())
	}
}

// ShowAuthorized brings the main menu back once Accessibility access is granted. It
// does not add an item that is hidden or was removed.
func (c *menuBarController) ShowAuthorized() {
	c.unauthorized = false
	if c.started {
		c.syncContent(c.settings)
	}
}

// watchTrust makes the menu follow m, whether or not the item is started yet,
// because a reload can add it later. It takes m's first sample, and the next Sync
// sends the menu that matches it.
func (c *menuBarController) watchTrust(m *accessibilityMonitor) {
	m.onLost = c.ShowUnauthorized
	m.onRegained = c.ShowAuthorized
	m.Poll()
	c.unauthorized = !m.last
}

// unauthorizedMenuEntries is the menu shown while Accessibility access is missing,
// as upstream's unauthorizedMenu: a disabled notice, Authorize, a separator and Quit.
func unauthorizedMenuEntries() []menuEntry {
	return []menuEntry{
		{Kind: menuEntryItem, Tag: menuTagUnauthorizedTitle, Title: localize.Text("Not Authorized to Control Your Computer"), Disabled: true},
		{Kind: menuEntryItem, Tag: menuTagAuthorize, Title: localize.Text("Authorize…")},
		{Kind: menuEntrySeparator, Tag: menuTagSeparatorUnauthorized},
		{Kind: menuEntryItem, Tag: menuTagQuit, Title: quitTitle()},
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
	case menuTagUseTodoWindow:
		return c.session.useTodoWindow(click.BundleID, click.WindowID)
	case menuTagReflowTodo:
		if !c.session.todoEnabled {
			c.log("menu bar: Reflow Todo ignored while todo is off")
			return nil
		}
		return c.session.reflowTodo(true)
	case menuTagLaunchAtLogin:
		return c.toggleLaunchAtLogin()
	case menuTagSettings:
		return c.openSettings()
	case menuTagQuit:
		if c.quit != nil {
			c.quit()
		}
	case menuTagAuthorize:
		// Access can be revoked while the listener runs; the item then opens
		// System Settings, as it does during the startup wait. A failure is logged
		// and does not end the listener.
		if c.openAccessibility == nil {
			return nil
		}
		if err := c.openAccessibility(); err != nil {
			c.log("menu bar: could not open System Settings: %v", err)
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
	enabled, err := c.loginItem.Enabled()
	if err != nil {
		return err
	}
	return c.setLaunchAtLogin(!enabled)
}

// setLaunchAtLogin turns Launch at Login on or off, for the menu item and the
// settings window: it writes launchOnLogin, installs or removes the login item and
// reloads, as toggleLaunchAtLogin describes.
func (c *menuBarController) setLaunchAtLogin(enable bool) error {
	if c.configPath == "" {
		c.log("menu bar: Launch at Login needs --config so the change can be saved")
		return nil
	}
	if c.loginItem == nil {
		c.log("menu bar: Launch at Login unavailable: the home directory is unknown")
		return nil
	}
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
		_, agentErr = c.loginItem.Enable(c.configPath, true)
	} else {
		_, agentErr = c.loginItem.Disable()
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
	enabled, err := c.loginItem.Enabled()
	if err != nil {
		c.log("menu bar: %v", err)
		return
	}
	c.launchAtLogin = enabled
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
