package main

import (
	"context"
	"time"
)

// Accessibility onboarding for listen --menu-bar (upstream's AccessibilityAuthorization
// and the unauthorized status menu of AppDelegate). When the process is not trusted,
// the status item shows the unauthorized menu, the system prompt is shown once, and
// the listener waits: it polls AXIsProcessTrusted every 300 ms, as upstream does, and
// it pumps the menu's events in between. Authorize opens System Settings directly
// instead of upstream's authorization window, and Quit or Ctrl-C ends the listener
// cleanly. Without --menu-bar nothing waits: the listener reports the guidance text.

// accessibilityPollInterval is the trust poll interval, as upstream's timer.
const accessibilityPollInterval = 300 * time.Millisecond

// accessibilityWaitingLine is logged once when the wait begins.
const accessibilityWaitingLine = "waiting for Accessibility access; grant it in System Settings > Privacy & Security > Accessibility"

// accessibilityWait holds the native operations of the wait. Tests replace them.
type accessibilityWait struct {
	// trusted reports whether the process is trusted for Accessibility.
	trusted func() bool
	// prompt shows the system prompt. The wait calls it exactly once.
	prompt func()
	// pump runs the event loop for up to the duration, so the menu's clicks are
	// queued and the status item stays responsive.
	pump func(time.Duration)
	// take returns the oldest queued menu click, or false when none is queued.
	take func() (menuBarClick, bool)
	// openSettings opens the Accessibility pane of System Settings.
	openSettings func() error
	interval     time.Duration
	logf         func(format string, args ...any)
}

// awaitAccessibility waits until the process is trusted. It returns true when access
// is granted. It returns false with a nil error when the user chose Quit or ctx is
// canceled, so the listener stops cleanly. A failure to open System Settings is
// logged and does not end the wait.
func awaitAccessibility(ctx context.Context, w accessibilityWait) (bool, error) {
	interval := w.interval
	if interval <= 0 {
		interval = accessibilityPollInterval
	}
	w.prompt()
	w.logf("%s", accessibilityWaitingLine)
	for {
		if ctx.Err() != nil {
			return false, nil
		}
		if w.trusted() {
			return true, nil
		}
		w.pump(interval)
		for {
			click, ok := w.take()
			if !ok {
				break
			}
			switch click.Tag {
			case menuTagQuit:
				return false, nil
			case menuTagAuthorize:
				if err := w.openSettings(); err != nil {
					w.logf("could not open System Settings: %v", err)
				}
			}
		}
	}
}
