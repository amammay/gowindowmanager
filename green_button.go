package main

import (
	"github.com/amammay/gowindowmanager/internal/coop"
)

// Green button override (upstream issue #10, GreenButtonManager.swift). When
// greenButtonOverride is on, a click on a window's full-screen button is consumed
// by the native tap, so the application never enters native full screen. The
// listener then maximizes the clicked window, or restores it when the session's
// last action for that window was maximize and left it at its current frame, as
// upstream's executeAction does. Unlike the title bar action, the window need not
// be focused: the consumed press means the application is never activated.

// greenButtonNative is the active event tap and its hand-off of the clicked
// window. Tests substitute a fake.
type greenButtonNative interface {
	// Start installs the tap. It fails when the tap cannot be created.
	Start() error
	// Stop removes the tap; it is safe to call when the tap is not installed.
	Stop()
	// Take returns the window of a completed full-screen button click, with its
	// frame read at the click, and transfers ownership of it to the caller, who
	// closes it. It reports false when no click is pending.
	Take() (historyWindow, bool)
}

// performGreenButtonAction maximizes the clicked window w, which the session takes
// ownership of, or restores it when the repeat rule of upstream's executeAction
// applies. disabledApps is enforced by performWindow.
func (s *actionSession) performGreenButtonAction(w historyWindow) error {
	resolved := s.resolveTitleBarAction(w, "maximize", true)
	return s.performWindow(w, resolved, nil, "", coop.SourceTitleBar)
}

// greenButtonController runs the green button source for one listener session.
// It starts the native tap only while greenButtonOverride is enabled, and it
// handles at most one clicked button per poll.
type greenButtonController struct {
	native  greenButtonNative
	session *actionSession
	started bool
	logf    func(format string, args ...any)
}

// Sync applies settings: it starts the tap when the override is enabled and
// stops it when not. A start failure is returned and leaves the tap stopped.
func (c *greenButtonController) Sync(s SettingsSnapshot) error {
	if !s.GreenButtonOverride {
		c.Stop()
		return nil
	}
	if c.started {
		return nil
	}
	if err := c.native.Start(); err != nil {
		return err
	}
	c.started = true
	return nil
}

// Stop removes the tap if it is installed.
func (c *greenButtonController) Stop() {
	if c.started {
		c.native.Stop()
		c.started = false
	}
}

// Poll takes the pending click, if any, and maximizes or restores its window. It
// is a no-op while the tap is not installed.
func (c *greenButtonController) Poll() {
	if !c.started {
		return
	}
	w, ok := c.native.Take()
	if !ok {
		return
	}
	if err := c.session.performGreenButtonAction(w); err != nil && c.logf != nil {
		c.logf("green button override failed: %v", err)
	}
}
