package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/amammay/gowindowmanager/internal/localize"

	"github.com/amammay/gowindowmanager/internal/winanim"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

// listenerRuntime is the wiring of one running listener: the controllers it polls
// and the cleanups that run, newest first, when it returns.
type listenerRuntime struct {
	options listenOptions
	report  func(error)
	// reload is the SIGHUP reload, or nil without --config. source is the hotkey
	// source it re-registers; both are set before the loop starts.
	reload *listenerReload
	source hotkeySource
	logf   func(format string, args ...any)
	// current is the configuration in effect, which a reload replaces.
	current  listenerConfig
	cleanups []func()

	menuBar      *menuBarController
	session      *actionSession
	titleBar     *titleBarController
	greenButton  *greenButtonController
	mouseButtons *mouseButtonController
	newWindow    *newWindowController
	frontApp     *frontAppTracker
	snapDrag     *snapDragController
	enhancedUI   *enhancedUIActivation
	stackBadge   *stackBadgeController
	todoDisplays *todoDisplayReflow
	todo         *todoHotkeys
	relaunch     *relaunchHandler
	urls         *urlController
	trustMonitor *accessibilityMonitor
}

func (l *listenerRuntime) onClose(cleanup func()) { l.cleanups = append(l.cleanups, cleanup) }

// close runs the cleanups in the reverse of their registration, as defers do.
func (l *listenerRuntime) close() {
	for _, cleanup := range l.cleanups {
		defer cleanup()
	}
}

// newListener returns the listener that the listen command runs. Its log lines go
// to textDiagnostics. A nil outcomeSink discards the placement outcomes.
func newListener(textDiagnostics, outcomeSink io.Writer) listenFunc {
	return func(ctx context.Context, config listenerConfig, reload *listenerReload, options listenOptions, report func(error)) error {
		// The desktop UI follows the user's preferred languages. The CLI and the
		// --config file stay English, so this is set only for the listener.
		localize.SetPreferredLanguages(desktopLanguages(os.Getenv(languageEnvironmentVariable)))
		// quit cancels this listener's context, so the loop exits through the
		// normal cleanup. The menu bar's Quit item uses it.
		ctx, cancelListener := context.WithCancel(ctx)
		l := &listenerRuntime{options: options, report: report, current: config}
		l.logf = func(format string, args ...any) {
			fmt.Fprintf(textDiagnostics, "gowindowmanager: "+format+"\n", args...)
		}
		l.onClose(cancelListener)
		defer l.close()
		// URL actions (upstream issue #18) are delivered to the menu bar listener, which
		// is the bundle's launch mode. The handler is installed here, before the menu bar
		// or the event pump starts, so a URL that launched the app is queued, not lost.
		var urlSource urlEventSource
		if options.menuBar {
			urlSource = startURLEvents()
		}
		// onboardingWaited is set when access had to be granted at this launch, which is
		// when upstream shows the welcome window (see welcome.go).
		onboardingWaited := false
		if options.menuBar {
			proceed, waited, err := l.startMenuBar(ctx, cancelListener)
			if !proceed {
				return err
			}
			onboardingWaited = waited
		}
		// The welcome window runs before the session and the shortcuts are built, so the
		// listener starts with the choice it saved. current and the reload baseline follow it.
		config = runWelcomeOnboarding(options.configPath, config, onboardingWaited, options.menuBar, welcomeNative{
			run:   runWelcomeNative,
			write: WriteSettingsFile,
			logf:  l.logf,
		})
		l.current = config
		if reload != nil {
			reload.config = config
		}
		// Each step builds and fully connects its controllers from the ones before
		// it. Only the menu bar, which must exist before Accessibility is granted, is
		// connected late, in attachMenuBar.
		l.reload = reload
		l.startSession(config, outcomeSink)
		l.startInputControllers(config)
		l.startShortcuts(config)
		l.startHotkeySource()
		l.startURLActions(ctx, urlSource)
		l.attachMenuBar(ctx, config)
		// The relaunch signal wakes the loop, as the reload signal does in runListener.
		if l.options.relaunch != nil {
			l.options.relaunch = forwardSignalsWithWake(ctx, l.options.relaunch, listenerWake)
		}
		return runListener(ctx, l.source, listenerLoop{
			action:   l.todo.PerformShortcut,
			report:   l.report,
			poll:     l.poll,
			nextWake: l.nextWake(),
			reload:   reload,
			wake:     listenerWake,
		})
	}
}

// startMenuBar creates the status item and, while Accessibility access is
// missing, waits for it under the unauthorized menu. proceed is false when the
// listener must return err, which is nil when it was stopped during the wait.
// waited reports that access was granted during this launch.
func (l *listenerRuntime) startMenuBar(ctx context.Context, quit context.CancelFunc) (proceed, waited bool, err error) {
	// The status item is created before the session, so that the unauthorized
	// menu can show while Accessibility access is missing. The session and Todo
	// are attached later, once they exist.
	var loginItem launchAtLoginBackend
	if _, backend, err := defaultLaunchAtLogin(); err != nil {
		l.logf("%v", err)
	} else {
		loginItem = backend
	}
	menuBar := &menuBarController{native: newMenuBarNative(), settingsWindow: newSettingsWindowNative(), displays: displays, configPath: l.options.configPath, quit: quit, logf: l.logf, loginItem: loginItem, openAccessibility: openAccessibilitySettings}
	l.menuBar = menuBar
	// hideMenubarIcon keeps the item out of the menu bar, so it is not started.
	if err := menuBar.applyVisibility(l.current.HideMenubarIcon); err != nil {
		l.report(fmt.Errorf("menu bar unavailable: %w", err))
	}
	l.onClose(menuBar.Close)
	if !menuBar.started || accessibilityTrusted() {
		return true, false, nil
	}
	menuBar.ShowUnauthorized()
	trusted, err := awaitAccessibility(ctx, accessibilityWait{
		trusted:      accessibilityTrusted,
		prompt:       promptAccessibility,
		pump:         pumpEvents,
		take:         menuBar.native.Take,
		openSettings: openAccessibilitySettings,
		interval:     accessibilityPollInterval,
		logf:         l.logf,
	})
	if err != nil || !trusted {
		return false, false, err
	}
	return true, true, nil
}

// startSession builds the listener's action session and its natives.
func (l *listenerRuntime) startSession(config listenerConfig, outcomeSink io.Writer) {
	session := newActionSession(config)
	l.session = session
	// Outcomes are always built, so enabling or disabling the sinks cannot
	// change placement. Skipped and failed actions already log their error;
	// a constrained success has no error, so it gets a summary line.
	if outcomeSink == nil {
		outcomeSink = io.Discard
	}
	session.reportPlacement = func(outcome *placementOutcome, err error) {
		writePlacementOutcome(outcomeSink, outcome, err)
		if err == nil && outcome.Status == "constrained" {
			l.logf("%s", outcomeSummary(outcome))
		}
	}
	session.frontmostBundle = frontmostBundleID
	session.open = func() (historyWindow, error) { return openFocused() }
	session.displays = displays
	session.cursorLocation = cursorLocation
	session.warpCursor = warpCursor
	session.missionControlActive = missionControlActive
	session.logf = l.logf
	session.activeAppArrangement = session.arrangeMultiWindow
	session.stack.native = newStackCycleNative()
	session.overlapNative = newStackCycleNative()
	session.todoWindow.native = newTodoNative()
	session.cooperativeWindows = newCooperativeWindowsNative()
	// Window animation (upstream issue #13). The animator is off unless the
	// experimentalWindowAnimations setting is on; its gate reads the session's settings.
	session.animator = newListenerAnimator(session)
	session.animationAccessibility = func() bool {
		return reduceMotionEnabled() || builtInAssistiveTechnologyEnabled()
	}
	session.separateSpaces = screensHaveSeparateSpaces
	// The minimum window size notice. One-shot commands leave it nil, since they
	// exit right after the placement and cannot keep the notice up for its 3 seconds.
	session.sizeWarning = newSizeWarningNative()
	l.onClose(session.Close)
}

// newListenerAnimator is the window animator over the native window queries.
func newListenerAnimator(session *actionSession) *winanim.Animator {
	return winanim.NewAnimator(winanim.AnimatorOptions{
		Enabled: session.animationEnabled,
		Clock:   snapEventClock,
		DisplayFrames: func() []geometry.Rect {
			ds, _, err := displays()
			if err != nil {
				return nil
			}
			return displayFrames(ds)
		},
		ServerFrame: func(id uint32) (geometry.Rect, bool) {
			frame, ok := windowServerFrame(id)
			return geometry.Rect(frame), ok
		},
		LaunchTime: func(pid int32) (float64, bool) {
			return processLaunchTime(int(pid))
		},
		Frontmost:            frontmostProcessID,
		MissionControlActive: missionControlActive,
		IsNativeResizeApp: func(bundle string, known bool) bool {
			return known && containsBundleID(session.directAnimationNativeResizeApps, bundle)
		},
	})
}

// startInputControllers starts the taps and monitors that act on the session.
func (l *listenerRuntime) startInputControllers(config listenerConfig) {
	session := l.session
	l.titleBar = &titleBarController{native: newTitleBarNative(), session: session, logf: session.logf}
	if err := l.titleBar.Sync(config); err != nil {
		l.report(fmt.Errorf("title bar double-click unavailable: %w", err))
	}
	l.onClose(l.titleBar.Stop)
	l.greenButton = &greenButtonController{native: newGreenButtonNative(), session: session, logf: session.logf}
	if err := l.greenButton.Sync(config); err != nil {
		l.report(fmt.Errorf("green button override unavailable: %w", err))
	}
	l.onClose(l.greenButton.Stop)
	l.mouseButtons = &mouseButtonController{native: newMouseButtonNative(), session: session, logf: session.logf}
	l.mouseButtons.Sync(config)
	l.onClose(l.mouseButtons.Stop)
	l.newWindow = &newWindowController{native: newNewWindowNative(), session: session, logf: session.logf}
	if err := l.newWindow.Sync(config); err != nil {
		l.report(fmt.Errorf("new window action unavailable: %w", err))
	}
	l.onClose(l.newWindow.Stop)
	// The frontmost application for disabledApps follows workspace activations.
	l.frontApp = &frontAppTracker{native: newAppActivationNative(), read: frontmostBundleID, logf: l.logf}
	l.frontApp.Start()
	l.onClose(l.frontApp.Stop)
	l.snapDrag = newSnapDragController(newSnapTapNative(), session, l.frontApp.Current, session.logf)
	// A left mouse-down cancels a running window animation, as upstream's mouse monitor does.
	l.snapDrag.onMouseDown = session.animator.MouseDown
	l.snapDrag.onRelease = session.animator.Finish
	if err := l.snapDrag.Sync(config); err != nil {
		l.report(fmt.Errorf("mouse event tap unavailable: %w", err))
	}
	l.onClose(l.snapDrag.Stop)
	l.enhancedUI = newEnhancedUIActivation(newEnhancedUINative(), session.logf)
	// The frontmost application is read only after an activation, as upstream
	// applies the policy from didActivateApplication.
	l.enhancedUI.activations = l.frontApp.Activations
	// The stacked window badge (upstream issue #12). Its poll reads nothing while
	// the stackBadge setting is off.
	l.stackBadge = newStackBadgeController(newStackBadgeNative(), config, nil)
}

// applyConfig applies a reloaded configuration to the running controllers.
func (l *listenerRuntime) applyConfig(next listenerConfig) {
	l.current = next
	l.session.UpdateSettings(next)
	if err := l.titleBar.Sync(next); err != nil {
		l.report(fmt.Errorf("title bar double-click unavailable: %w", err))
	}
	if err := l.greenButton.Sync(next); err != nil {
		l.report(fmt.Errorf("green button override unavailable: %w", err))
	}
	l.mouseButtons.Sync(next)
	if err := l.newWindow.Sync(next); err != nil {
		l.report(fmt.Errorf("new window action unavailable: %w", err))
	}
	if err := l.snapDrag.Sync(next); err != nil {
		l.report(fmt.Errorf("mouse event tap unavailable: %w", err))
	}
	l.stackBadge.Sync(next)
	if l.menuBar != nil {
		l.menuBar.Sync(next)
	}
}

// startShortcuts builds what the shortcuts and a second launch drive: the Todo
// bindings, which perform every shortcut, the relaunch handler and the
// Accessibility monitor.
func (l *listenerRuntime) startShortcuts(config listenerConfig) {
	session := l.session
	// Samples the display layout only while Todo mode is on. Turning it on records
	// the layout in effect, so the reflow never runs from a layout recorded earlier.
	l.todoDisplays = newTodoDisplayReflow(session, displays, time.Now, session.logf)
	l.todo = newTodoHotkeys(session, config)
	l.todo.frontmost = l.frontApp.Current
	l.todo.stackBadge = l.stackBadge
	// Mouse-button shortcuts and the Todo bindings refer to each other: a pressed
	// button performs through the Todo bindings, which register the buttons.
	l.mouseButtons.perform = l.todo.PerformShortcut
	l.todo.mouse = l.mouseButtons
	l.mouseButtons.SetShortcuts(l.todo.registered)
	l.relaunch = &relaunchHandler{
		configPath: l.options.configPath,
		opensMenu:  func() bool { return l.current.RelaunchOpensMenu },
		openFile:   openFileWithDefaultApp,
		logf:       l.logf,
	}
	if l.menuBar != nil {
		l.relaunch.openMenu = l.menuBar.OpenMenu
		if l.menuBar.settingsWindow != nil {
			l.relaunch.openSettings = l.menuBar.openSettings
		}
	}
	l.trustMonitor = &accessibilityMonitor{trusted: accessibilityTrusted, now: time.Now, interval: accessibilityMonitorInterval, logf: l.logf}
	// With the system's change notification observed, trust is sampled when it
	// reports a change, and otherwise only once a minute.
	if changes := startTrustChangeNotifications(); changes != nil {
		l.trustMonitor.changes = changes
		l.trustMonitor.interval = accessibilitySafetyInterval
	}
}

// startHotkeySource creates the hotkey source for the registered shortcuts and
// connects the SIGHUP reload to it and to the running controllers.
func (l *listenerRuntime) startHotkeySource() {
	l.source = newHotkeySource(l.todo.registered)
	l.todo.registrar, _ = l.source.(shortcutRegistrar)
	if l.reload != nil {
		l.reload.replace = l.todo.replace
		l.reload.apply = l.applyConfig
	}
}

// reloadFromFile returns the function that applies the --config file as SIGHUP
// does, for the menu bar and the URL task handler. It is nil without --config.
func (l *listenerRuntime) reloadFromFile(ctx context.Context) func() error {
	if l.reload == nil {
		return nil
	}
	return func() error {
		stop, err := runListenerReload(ctx, l.source, l.reload, l.report)
		if stop {
			return nil
		}
		return err
	}
}

// startURLActions builds the URL action handler. URL actions run through the
// session, so they keep its history. urlSource is nil without the menu bar.
func (l *listenerRuntime) startURLActions(ctx context.Context, urlSource urlEventSource) {
	if urlSource == nil {
		return
	}
	l.urls = &urlController{source: urlSource, session: l.session, configPath: l.options.configPath, write: WriteSettingsFile, reload: l.reloadFromFile(ctx), logf: l.logf}
}

// attachMenuBar connects the menu bar, created before the session so it could
// show the unauthorized menu, to the session, the Todo bindings, the reload and
// the trust monitor. Its Sync replaces the unauthorized menu.
func (l *listenerRuntime) attachMenuBar(ctx context.Context, config listenerConfig) {
	if l.menuBar == nil {
		return
	}
	l.menuBar.session = l.session
	l.menuBar.todo = l.todo
	l.menuBar.reload = l.reloadFromFile(ctx)
	l.menuBar.watchTrust(l.trustMonitor)
	l.menuBar.Sync(config)
}

// nextWake reports the nearest timed work of the controllers. Everything else they
// poll is queued by a native source that wakes the loop, or changes only during a
// pass.
func (l *listenerRuntime) nextWake() func() (time.Duration, bool) {
	return earliestWake(
		l.session.animator.NextDeadline,
		l.titleBar.NextDeadline,
		l.frontApp.NextDeadline,
		l.trustMonitor.NextDeadline,
		l.enhancedUI.NextDeadline,
		l.todoDisplays.NextDeadline,
		l.stackBadge.NextDeadline,
		l.newWindow.NextDeadline,
		l.snapDrag.NextDeadline,
		l.mouseButtons.NextDeadline,
	)
}

// poll runs one pass of every controller in the listener loop.
func (l *listenerRuntime) poll() error {
	// First, since snap drag and the shortcut suspension read it.
	l.frontApp.Poll()
	l.trustMonitor.Poll()
	l.titleBar.Poll()
	l.greenButton.Poll()
	l.mouseButtons.Poll()
	l.newWindow.Poll()
	l.snapDrag.Poll()
	l.todoDisplays.Poll()
	l.enhancedUI.Poll()
	l.session.animator.Poll()
	var menuErr error
	if l.menuBar != nil {
		menuErr = l.menuBar.Poll()
	}
	relaunchErr := pollRelaunch(l.options.relaunch, l.relaunch)
	return errors.Join(menuErr, relaunchErr, l.urls.Poll(), l.todo.Poll(), l.stackBadge.Poll())
}
