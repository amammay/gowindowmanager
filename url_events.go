package main

import (
	"errors"
)

// urlEvent is one URL the desktop delivered to the running listener, as the
// native URL handler recorded it (upstream issue #18). The frontmost application
// is the one at receipt: it is the default app-bundle-id of a task URL, and
// SelfTriggered decides whether the task is confirmed first, as upstream's
// triggeringApp does.
type urlEvent struct {
	URL                  string
	Truncated            bool
	FrontmostBundleID    string
	HasFrontmostBundleID bool
	SelfTriggered        bool
}

// urlEventSource is the native queue of URL events, and the confirmation prompt.
type urlEventSource interface {
	// Take returns the oldest queued event, or false when none is queued.
	Take() (urlEvent, bool)
	// Confirm asks the user whether to apply an execute-task URL for bundleID.
	Confirm(action, bundleID string) bool
}

// urlActionRunner runs an execute-action URL through the listener's session, so
// the action keeps the placement history of the session.
type urlActionRunner interface {
	PerformURL(action string) error
}

// urlController routes the URLs delivered to the listener. An execute-action URL
// runs through the session. An execute-task URL changes disabledApps in the
// --config file and then reloads the listener, after the user confirms it unless
// the frontmost application at receipt is this app. Invalid URLs are logged and
// change nothing.
type urlController struct {
	source     urlEventSource
	session    urlActionRunner
	configPath string
	write      func(path string, settings SettingsSnapshot) error
	// reload applies the saved configuration, as SIGHUP does.
	reload func() error
	logf   func(format string, args ...any)
}

// Poll handles every queued URL. A nil controller or source does nothing. The
// errors of the actions and reloads are joined, so a fatal shortcut reload error
// still reaches the listener loop.
func (c *urlController) Poll() error {
	if c == nil || c.source == nil {
		return nil
	}
	var errs []error
	for {
		ev, ok := c.source.Take()
		if !ok {
			break
		}
		if err := c.handle(ev); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (c *urlController) handle(ev urlEvent) error {
	if ev.Truncated {
		c.log("URL ignored: it is longer than the URL handler accepts")
		return nil
	}
	req, err := ParseURL(ev.URL)
	if err != nil {
		c.log("URL ignored: %v", err)
		return nil
	}
	if req.Task == "" {
		return c.session.PerformURL(req.Action)
	}
	return c.handleTask(req, ev)
}

func (c *urlController) handleTask(req urlRequest, ev urlEvent) error {
	if c.configPath == "" {
		c.log("URL %s ignored: it needs --config so the change can be saved", req.Task)
		return nil
	}
	bundleID := req.BundleID
	if !req.HasBundleID {
		if !ev.HasFrontmostBundleID || !validBundleID(ev.FrontmostBundleID) {
			c.log("URL %s ignored: could not identify the frontmost application; pass app-bundle-id", req.Task)
			return nil
		}
		bundleID = ev.FrontmostBundleID
	}
	if !ev.SelfTriggered && !c.source.Confirm(req.Task, bundleID) {
		c.log("URL %s for %s declined", req.Task, bundleID)
		return nil
	}
	changed, err := setDisabledAppTask(c.configPath, req.Task, bundleID, c.write)
	if err != nil {
		return err
	}
	if !changed || c.reload == nil {
		return nil
	}
	return c.reload()
}

func (c *urlController) log(format string, args ...any) {
	if c.logf != nil {
		c.logf(format, args...)
	}
}
