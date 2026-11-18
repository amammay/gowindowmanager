package main

import (
	"slices"
)

// Menu bar status item (upstream issue #17, the status menu of AppDelegate and
// RectangleStatusItem). It is opt-in with listen --menu-bar, and it ports only the
// ignore-app, Todo and quit items. The window-action menu, the settings window,
// launch at login, hideMenuBarIcon and the accessibility onboarding are not ported.
//
// The native menu is tracked modally inside NSApp's event dispatch, so the listener
// loop is blocked while the menu is open. A click is queued by the native side and
// run by Poll on the next loop iteration. The item states are pushed from here, and
// the native menu applies them each time it opens.
//
// Ignore and Use as Todo App write the --config file, and then reload the listener
// through the same path as SIGHUP. Without --config both items are disabled.

// Menu item tags shared with native_darwin.m.
const (
	menuTagIgnoreApp  = 1
	menuTagTodoMode   = 2
	menuTagUseTodoApp = 3
	menuTagReflowTodo = 4
	menuTagQuit       = 5
)

// menuBarState is what the native menu shows when it next opens.
type menuBarState struct {
	DisabledApps []string
	TodoEnabled  bool
	TodoMode     bool
	HasConfig    bool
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
	quit    func()
	logf    func(format string, args ...any)
	started bool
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
	}
}

// Sync pushes the state for settings, with the session's effective Todo mode. It
// runs at start and after every reload.
func (c *menuBarController) Sync(settings listenerConfig) {
	if !c.started {
		return
	}
	c.push(settings.DisabledApps, settings.Todo)
}

// Poll runs the oldest queued click, if any, and then pushes the state again. A
// fatal error from the reload is returned unchanged, so the listener stops. Other
// errors are returned for the listener to report.
func (c *menuBarController) Poll() error {
	if !c.started {
		return nil
	}
	click, ok := c.native.Take()
	if !ok {
		return nil
	}
	err := c.handle(click)
	c.push(c.session.disabledApps, c.session.todoEnabled)
	return err
}

func (c *menuBarController) push(disabledApps []string, todoEnabled bool) {
	c.native.SetState(menuBarState{
		DisabledApps: slices.Clone(disabledApps),
		TodoEnabled:  todoEnabled,
		TodoMode:     c.session.todoModeOn,
		HasConfig:    c.configPath != "",
	})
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
	case menuTagQuit:
		if c.quit != nil {
			c.quit()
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
