package main

import (
	"fmt"
	"github.com/amammay/gowindowmanager/internal/coop"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/amammay/gowindowmanager/internal/textutil"
)

// New window action (upstream issue #10, NewWindowActionManager.swift). While
// newWindowAction names a single-window action, the listener applies it to every
// window that other applications open after the session starts. Windows that
// already exist at start are left alone. As upstream does, the workspace launch,
// activation and termination notifications drive the observers: a launch applies
// the application's existing windows, and an activation observes it without them
// and gives an application whose observer failed a second chance. The window-created
// observers are attached on the native thread that owns them. A one-second scan
// remains as a fallback for launches and quits the notifications did not report.

// newWindowAliases maps upstream case names to their aliasName values, from
// WindowAction.swift.
var newWindowAliases = map[string]string{
	"leftHalf":   "leftSide",
	"rightHalf":  "rightSide",
	"bottomHalf": "bottomSide",
	"topHalf":    "topSide",
	"centerHalf": "centerSection",
}

// newWindowExcluded lists the CLI names upstream's notForNewWindows rejects:
// actions that arrange other windows, and actions with nothing to do on a window
// that just opened. Display transfers are rejected by their action kind.
var newWindowExcluded = map[string]bool{
	"reverse-all":                    true,
	"tile-all":                       true,
	"tile-rows":                      true,
	"tile-columns":                   true,
	"cascade-all":                    true,
	"cascade-active-app":             true,
	"tile-active-app":                true,
	"cycle-stacked-windows":          true,
	"cycle-stacked-windows-backward": true,
	"left-todo":                      true,
	"right-todo":                     true,
	"restore":                        true,
}

// newWindowURLName is upstream's urlName: leftHalf becomes left-half.
func newWindowURLName(name string) string {
	var b strings.Builder
	for _, r := range name {
		if unicode.IsUpper(r) {
			b.WriteByte('-')
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isDisplayActionKind(k actionKind) bool {
	return k == kindDisplayNext || k == kindDisplayPrev || k == kindDisplayIndex
}

// newWindowActionName resolves a newWindowAction value to its CLI action name,
// as upstream's NewWindowActionPolicy.action(named:) does. The value may be the
// CLI name, the upstream case name, the aliasName, or the URL form of either,
// compared case-insensitively after trimming white space. Multi-window and
// stacked-window actions, the excluded names above and display transfers are refused, and so is
// anything unknown. Aliases of this CLI are not accepted, since upstream does not
// accept them.
func newWindowActionName(value string) (string, bool) {
	v := textutil.ASCIILower(strings.TrimSpace(value))
	if v == "" {
		return "", false
	}
	for _, u := range upstreamWindowActions {
		if u.CLI == "" || newWindowExcluded[u.CLI] {
			continue
		}
		d, ok := LookupAction(u.CLI)
		if !ok || d.kind == kindMultiWindow || d.kind == kindStackCycle || d.kind == kindTodo || isDisplayActionKind(d.kind) {
			continue
		}
		names := []string{u.Upstream}
		if alias, ok := newWindowAliases[u.Upstream]; ok {
			names = append(names, alias)
		}
		for _, name := range names {
			if strings.ToLower(name) == v || newWindowURLName(name) == v {
				return u.CLI, true
			}
		}
		if u.CLI == v {
			return u.CLI, true
		}
	}
	return "", false
}

// newWindowApp is one regular running application. Finished reports whether it
// has finished launching; one that has not is left for a later scan, as upstream
// leaves it to its launch notification.
type newWindowApp struct {
	PID      int
	Finished bool
}

// newWindowWorkspaceKind is the NSWorkspace notification an event came from.
type newWindowWorkspaceKind int

const (
	workspaceLaunch newWindowWorkspaceKind = iota + 1
	workspaceActivate
	workspaceTerminate
)

// newWindowWorkspaceEvent is one queued workspace notification. Regular reports
// whether the application is a regular one; the termination kind ignores it.
type newWindowWorkspaceEvent struct {
	Kind    newWindowWorkspaceKind
	PID     int
	Regular bool
}

// newWindowEligible checks the role first and probes only as far as necessary.
func newWindowEligible(isWindow, standard, sheet bool, minimized, fullscreen, frameReadable func() bool) bool {
	return isWindow && standard && !sheet && !minimized() && !fullscreen() && frameReadable()
}

// newWindowNative is the observer thread, its window-created queue and the
// Accessibility surface of the source. Tests substitute a fake.
type newWindowNative interface {
	// Start starts the observer thread. It fails when the thread cannot start.
	Start() error
	// Stop removes every observer and releases every queued window. It is safe to
	// call when the source is not running.
	Stop()
	// RunningApps lists the regular running applications, other than this process.
	RunningApps() []newWindowApp
	// Observe attaches a window-created observer to pid. It returns 0 on success,
	// 1 when the application's accessibility server is not up yet (retry later),
	// and -1 when observation is impossible.
	Observe(pid int) int
	// Unobserve detaches the observer for pid, if any.
	Unobserve(pid int)
	// EnqueueExisting queues the current windows of pid as if they were new.
	EnqueueExisting(pid int) error
	// TakeWorkspaceEvents returns the workspace notifications queued since the
	// last call, oldest first. It is empty while the source is stopped.
	TakeWorkspaceEvents() []newWindowWorkspaceEvent
	// Take pops the oldest queued window once it is at least minAge old. It
	// skips a ready window while the primary button is down, and reports false
	// when none is ready. applied is true when the window should
	// be placed; the caller then owns it and must hand it to the session. When
	// applied is false the window has already been released.
	Take(minAge time.Duration) (w historyWindow, applied bool, ok bool)
}

const (
	// newWindowScanInterval is the spacing of application scans.
	newWindowScanInterval = time.Second
	// newWindowMinAge is the time between a window appearing and the action, so
	// the application can finish its own initial placement first.
	newWindowMinAge = 150 * time.Millisecond
	// newWindowMaxTakesPerPoll bounds the windows handled in one listener pass.
	newWindowMaxTakesPerPoll = 8
	// newWindowRetryBase is the first retry delay of an observer attach. Each
	// later retry doubles it, as upstream's AccessibilityWindowCreationObserver
	// does.
	newWindowRetryBase = 200 * time.Millisecond
	// newWindowAttachRetries is the number of retries after the first attach
	// attempt, so an observer is attempted at most newWindowAttachRetries+1 times.
	newWindowAttachRetries = 6
)

type newWindowAttachState int

const (
	attachActive newWindowAttachState = iota
	attachRetrying
	attachGivenUp
)

// newWindowObservation is the controller's record of one application.
type newWindowObservation struct {
	state newWindowAttachState
	calls int
	due   time.Time

	// existingPending is set while the windows that existed when the application
	// first appeared are still to be queued. existingCalls counts the attempts
	// and existingDue is the next attempt time.
	existingPending bool
	existingCalls   int
	existingDue     time.Time
}

// newWindowController runs the new window source for one listener session. It
// observes every regular application that appears after start, and applies the
// configured action to each new window it sees.
type newWindowController struct {
	native   newWindowNative
	session  *actionSession
	action   string
	started  bool
	observed map[int]*newWindowObservation
	lastScan time.Time
	logf     func(format string, args ...any)
	now      func() time.Time
}

func (c *newWindowController) clock() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

func (c *newWindowController) log(format string, args ...any) {
	if c.logf != nil {
		c.logf(format, args...)
	}
}

// Sync applies settings. An empty newWindowAction stops the source. Otherwise the
// source starts if needed, records the applications already running as
// pre-existing (observed, but their windows are not acted on), and the action
// takes effect for later windows. A start failure is returned and leaves the
// source stopped.
func (c *newWindowController) Sync(s SettingsSnapshot) error {
	if s.NewWindowAction == "" {
		c.action = ""
		c.Stop()
		return nil
	}
	name, ok := newWindowActionName(s.NewWindowAction)
	if !ok {
		return fmt.Errorf("newWindowAction %q is not a single-window action", s.NewWindowAction)
	}
	c.action = name
	if c.started {
		return nil
	}
	if err := c.native.Start(); err != nil {
		return err
	}
	c.started = true
	c.observed = map[int]*newWindowObservation{}
	now := c.clock()
	c.lastScan = now
	for _, app := range c.native.RunningApps() {
		if !app.Finished {
			continue
		}
		obs := &newWindowObservation{}
		c.observed[app.PID] = obs
		c.attach(app.PID, obs, now)
	}
	return nil
}

// Stop removes the source if it is running.
func (c *newWindowController) Stop() {
	if c.started {
		c.native.Stop()
		c.started = false
		c.observed = nil
	}
}

// Poll applies the workspace notifications that arrived since the last pass, then
// rescans applications at most once per newWindowScanInterval, retries observers
// and existing-window enqueues that are due, and handles queued windows. It is a
// no-op while the source is stopped.
func (c *newWindowController) Poll() {
	if !c.started {
		return
	}
	now := c.clock()
	c.handleWorkspaceEvents(now)
	if now.Sub(c.lastScan) >= newWindowScanInterval {
		c.lastScan = now
		c.scan(now)
	}
	for pid, obs := range c.observed {
		if obs.state == attachRetrying && !now.Before(obs.due) {
			c.attach(pid, obs, now)
		}
		if obs.state == attachActive && obs.existingPending && !now.Before(obs.existingDue) {
			c.enqueueExisting(pid, obs, now)
		}
	}
	c.drain()
}

// handleWorkspaceEvents applies the queued notifications in arrival order. The
// application's own process is ignored, and so is any launch or activation of an
// application that is not regular.
func (c *newWindowController) handleWorkspaceEvents(now time.Time) {
	for _, ev := range c.native.TakeWorkspaceEvents() {
		if ev.PID <= 0 || ev.PID == os.Getpid() {
			continue
		}
		switch ev.Kind {
		case workspaceLaunch:
			if ev.Regular {
				c.launched(ev.PID, now)
			}
		case workspaceActivate:
			if ev.Regular {
				c.activated(ev.PID, now)
			}
		case workspaceTerminate:
			c.native.Unobserve(ev.PID)
			delete(c.observed, ev.PID)
		}
	}
}

// launched handles a launch notification. An unknown application is observed and
// its existing windows are queued once the observer is active. A known one that
// activation observed without them has them queued now, or once its observer is
// ready. A given-up one gets a fresh attach, with the existing windows to queue.
func (c *newWindowController) launched(pid int, now time.Time) {
	obs, known := c.observed[pid]
	if !known {
		obs = &newWindowObservation{existingPending: true}
		c.observed[pid] = obs
		c.attach(pid, obs, now)
		c.log("new window action: observing pid %d after launch", pid)
		return
	}
	obs.existingPending = true
	obs.existingCalls = 0
	obs.existingDue = now
	if obs.state == attachGivenUp {
		obs.calls = 0
		c.attach(pid, obs, now)
		c.log("new window action: observing pid %d after launch", pid)
	}
}

// activated handles an activation notification. An unknown application is observed
// without its existing windows, which stay the user's. An observer that gave up is
// attached again. An observed or retrying application needs nothing.
func (c *newWindowController) activated(pid int, now time.Time) {
	obs, known := c.observed[pid]
	if !known {
		obs = &newWindowObservation{}
		c.observed[pid] = obs
		c.attach(pid, obs, now)
		c.log("new window action: observing pid %d after activation", pid)
		return
	}
	if obs.state == attachGivenUp {
		obs.calls = 0
		c.attach(pid, obs, now)
		c.log("new window action: observing pid %d after activation", pid)
	}
}

// scan observes applications that are new since the last scan and forgets those
// that have quit. A new application's windows are queued as new, since they
// were opened after the session started, as are the windows an application
// restores while launching. The accessibility window list of a just-launched
// application is often not ready yet, so a failed enqueue is retried with the
// same doubling backoff as an observer attach, and logged only when the last
// attempt fails. Applications recorded by Sync at start are not enqueued.
func (c *newWindowController) scan(now time.Time) {
	running := map[int]bool{}
	for _, app := range c.native.RunningApps() {
		running[app.PID] = true
		if _, known := c.observed[app.PID]; known || !app.Finished {
			continue
		}
		obs := &newWindowObservation{existingPending: true}
		c.observed[app.PID] = obs
		c.attach(app.PID, obs, now)
	}
	for pid := range c.observed {
		if !running[pid] {
			c.native.Unobserve(pid)
			delete(c.observed, pid)
		}
	}
}

// attach makes one observer attempt for an application. A not-yet-ready
// application schedules a retry with doubling delay; after the last retry, the
// application is given up on until it quits.
func (c *newWindowController) attach(pid int, obs *newWindowObservation, now time.Time) {
	obs.calls++
	switch c.native.Observe(pid) {
	case 0:
		obs.state = attachActive
	case 1:
		if obs.calls > newWindowAttachRetries {
			obs.state = attachGivenUp
			c.log("unable to observe new windows of pid %d: accessibility server not ready after %d attempts", pid, obs.calls)
			return
		}
		obs.state = attachRetrying
		obs.due = now.Add(newWindowRetryBase * time.Duration(1<<(obs.calls-1)))
	default:
		obs.state = attachGivenUp
		c.log("unable to observe new windows of pid %d", pid)
	}
}

// enqueueExisting makes one attempt to queue the current windows of an
// application. A failure schedules a retry with doubling delay. After the last
// retry the failure is logged and the application's existing windows are
// abandoned; the observer may still catch later windows.
func (c *newWindowController) enqueueExisting(pid int, obs *newWindowObservation, now time.Time) {
	obs.existingCalls++
	err := c.native.EnqueueExisting(pid)
	if err == nil {
		obs.existingPending = false
		return
	}
	if obs.existingCalls > newWindowAttachRetries {
		obs.existingPending = false
		c.log("new window action could not read the windows of pid %d after %d attempts: %v", pid, obs.existingCalls, err)
		return
	}
	obs.existingDue = now.Add(newWindowRetryBase * time.Duration(1<<(obs.existingCalls-1)))
}

// drain processes up to newWindowMaxTakesPerPoll due windows per pass.
func (c *newWindowController) drain() {
	for i := 0; i < newWindowMaxTakesPerPoll; i++ {
		w, applied, ok := c.native.Take(newWindowMinAge)
		if !ok {
			return
		}
		if applied {
			c.apply(w)
		}
	}
}

// apply places a new window with the configured action. The session takes
// ownership of w, and performWindow enforces disabledApps.
func (c *newWindowController) apply(w historyWindow) {
	if err := checkApplicationAllowed(w, c.session.disabledApps); err != nil {
		w.Close()
		c.log("new window action skipped for %s: %v", newWindowLabel(w), err)
		return
	}
	if c.session.isTodoModeWindow(w) {
		w.Close()
		c.log("new window action skipped for %s: it is the Todo application's window in Todo mode", newWindowLabel(w))
		return
	}
	c.log("applying %s to a new window of %s", c.action, newWindowLabel(w))
	if err := c.session.performWindow(w, c.action, nil, "", coop.SourceNewWindow); err != nil {
		c.log("new window action failed: %v", err)
	}
}

// newWindowLabel names the application of a window for the log: its bundle
// identifier when available, otherwise its process identifier. It never reads
// window titles.
func newWindowLabel(w historyWindow) string {
	if id, ok := w.(interface{ AppBundleID() (string, bool) }); ok {
		if bundleID, available := id.AppBundleID(); available && bundleID != "" {
			return bundleID
		}
	}
	if p, ok := w.(interface{ ProcessIdentifier() int }); ok {
		return fmt.Sprintf("pid %d", p.ProcessIdentifier())
	}
	return "an application"
}
