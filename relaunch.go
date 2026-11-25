package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// A second launch of the app while a listener runs is upstream's
// applicationShouldHandleReopen. Upstream opens the status menu when
// relaunchOpensMenu is on, and the Preferences window otherwise, which is this
// port's settings window. Without a settings window (no --menu-bar), or when it
// cannot be shown, the Preferences choice opens the --config file in the default
// application instead. The second launch is `listen`, which finds the lock held,
// signals the holder with SIGUSR1 (askRunningListener), and exits. The holder then
// runs the route below on its loop.

type relaunchAction int

const (
	relaunchNothing relaunchAction = iota
	relaunchOpenMenu
	relaunchOpenSettings
	relaunchOpenConfig
)

// relaunchRoute picks what a relaunch does in the running listener. The note is
// logged when the route falls back or has nothing to open. A menu request without
// --menu-bar cannot open a menu. A settings request without a settings window
// opens the --config file, or else the menu.
func relaunchRoute(hasMenu, hasSettings, opensMenu, hasConfig bool) (relaunchAction, string) {
	switch {
	case opensMenu && hasMenu:
		return relaunchOpenMenu, ""
	case opensMenu:
		return relaunchNothing, "relaunch: no menu bar item to open (start listen with --menu-bar)"
	case hasSettings:
		return relaunchOpenSettings, ""
	case hasConfig:
		return relaunchOpenConfig, "relaunch: no settings window (start listen with --menu-bar), so the --config file opened"
	case hasMenu:
		return relaunchOpenMenu, "relaunch: no settings window or --config file to open, so the menu opened instead"
	default:
		return relaunchNothing, "relaunch: no menu bar item or --config file to open"
	}
}

// relaunchHandler runs relaunchRoute on the listener's loop when SIGUSR1 arrives.
type relaunchHandler struct {
	// openMenu opens the status menu. Nil when the listener has no menu bar item.
	openMenu func() error
	// openSettings opens the settings window or brings it forward. Nil when the
	// listener has no settings window.
	openSettings func() error
	// configPath is the --config file, or empty when there is none.
	configPath string
	// opensMenu reads the current relaunchOpensMenu setting.
	opensMenu func() bool
	// openFile opens a file with its default application.
	openFile func(path string) error
	logf     func(format string, args ...any)
}

// Handle runs the route for one relaunch request. A settings window that cannot be
// shown is logged, and the route then runs as it does without one.
func (h *relaunchHandler) Handle() error {
	opensMenu := h.opensMenu()
	action, note := h.route(opensMenu, h.openSettings != nil)
	if action == relaunchOpenSettings {
		err := h.openSettings()
		if err == nil {
			return nil
		}
		h.log("relaunch: %v", err)
		action, note = h.route(opensMenu, false)
	}
	if note != "" {
		h.log("%s", note)
	}
	switch action {
	case relaunchOpenMenu:
		return h.openMenu()
	case relaunchOpenConfig:
		path, err := filepath.Abs(h.configPath)
		if err != nil {
			return err
		}
		return h.openFile(path)
	}
	return nil
}

func (h *relaunchHandler) route(opensMenu, hasSettings bool) (relaunchAction, string) {
	return relaunchRoute(h.openMenu != nil, hasSettings, opensMenu, h.configPath != "")
}

func (h *relaunchHandler) log(format string, args ...any) {
	if h.logf != nil {
		h.logf(format, args...)
	}
}

// pollRelaunch runs the route once when a relaunch request is waiting on signals.
// A nil channel, which tests and listeners without the signal use, never fires.
func pollRelaunch(signals <-chan os.Signal, handler *relaunchHandler) error {
	select {
	case <-signals:
		return handler.Handle()
	default:
		return nil
	}
}

// askRunningListener is the second launch while a listener holds lockPath. It
// signals the holder's PID with SIGUSR1 only after listenLockHolder shows the lock
// held, and reports what the listener was asked to open. A free lock, an unreadable
// PID, our own PID, or a failed signal leaves the original already-running error.
func askRunningListener(lockPath string, opensMenu bool, out io.Writer, running error) error {
	pid, held, err := listenLockHolder(lockPath)
	if err != nil || !held || pid <= 0 || pid == os.Getpid() {
		return running
	}
	if err := signalListener(pid); err != nil {
		return fmt.Errorf("%w (could not signal pid %d: %v)", running, pid, err)
	}
	what := "its settings"
	if opensMenu {
		what = "its menu"
	}
	fmt.Fprintf(out, "asked the running listener (pid %d) to open %s\n", pid, what)
	return nil
}
