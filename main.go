package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

const usage = `gowindowmanager <action>

Place the frontmost application's focused window using a static layout action.
  actions    List the supported actions (restore works only inside a running listener)
  version    Print the version of this build (also --version)
  diagnostics export [--since 1h|RFC3339] [--source S] [--outcome O]  Print retained diagnostic records as JSON Lines
  listen [--config file.json] [--menu-bar]  Register global shortcuts and wait in the foreground; --menu-bar adds a menu bar status item. A second listen asks the running one to open its menu or settings
  login-item install [--config file.json] [--menu-bar]  Start the listener at login: register the app bundle with SMAppService, or write a per-user LaunchAgent for a plain binary (the options apply to the LaunchAgent only)
  login-item remove|status  Disable the login item, or print whether it is installed (status is read-only)
  <action> [--config file.json]  Run one action with optional settings
  import-rectangle-config <file>  Print settings converted from a Rectangle RectangleConfig.json export (read-only)
  export-rectangle-config [--config file.json]  Print settings as a Rectangle RectangleConfig.json document (read-only)
  open-url <url> [--config file.json]  Run one action named by a rectangle://execute-action?name=<action> URL (one-shot; no session history), or apply a rectangle://execute-task?name=ignore-app|unignore-app&app-bundle-id=<id> URL to the disabledApps list in --config, which it requires (the frontmost app when app-bundle-id is omitted; send SIGHUP to a running listener to apply). gowindowmanager:// URLs work the same way
  help       Print this text (also -h, --help, and <command> --help)

Default shortcuts (Control+Option): Left, Right, Return.
Use kebab-case action names such as left-half, top-left-third, or next-display.
Exit status: 0 success, 2 failure or invalid arguments, 3 action skipped, 4 Accessibility not granted, 5 window constrained.
`

// isHelpArgument reports whether arg asks for the usage text.
func isHelpArgument(arg string) bool { return arg == "-h" || arg == "--help" }

// isCommandHelp reports whether args ask for help on a known command: a final -h
// or --help that is not the value of an option. Nothing else of the command runs.
func isCommandHelp(args []string) bool {
	if len(args) < 2 || !isHelpArgument(args[len(args)-1]) {
		return false
	}
	switch args[len(args)-2] {
	case "--config", "--since", "--source", "--outcome":
		return false
	}
	switch args[0] {
	case "actions", versionCommand, diagnosticsCommand, "listen", loginItemCommand,
		importRectangleConfigCommand, exportRectangleConfigCommand, openURLCommand, "restore":
		return true
	}
	return IsAction(args[0])
}

func parseCommand(args []string) (string, string, bool, error) {
	if len(args) == 0 || isHelpArgument(args[0]) || args[0] == "help" || isCommandHelp(args) {
		return "", "", true, nil
	}
	if len(args) == 1 && (args[0] == versionCommand || args[0] == "--version") {
		return versionCommand, "", false, nil
	}
	if args[0] == diagnosticsCommand {
		if len(args) >= 2 && args[1] == "export" {
			if _, err := parseExportFilter(args[2:], outcomeClock()); err != nil {
				return "", "", false, err
			}
			return diagnosticsCommand, "", false, nil
		}
		return "", "", false, fmt.Errorf("invalid arguments\n%s", usage)
	}
	if args[0] == importRectangleConfigCommand {
		if len(args) == 2 && args[1] != "" && !strings.HasPrefix(args[1], "-") {
			return importRectangleConfigCommand, args[1], false, nil
		}
		return "", "", false, fmt.Errorf("invalid arguments\n%s", usage)
	}
	if args[0] == exportRectangleConfigCommand {
		if len(args) == 1 {
			return exportRectangleConfigCommand, "", false, nil
		}
		if len(args) == 3 && args[1] == "--config" && args[2] != "" {
			return exportRectangleConfigCommand, args[2], false, nil
		}
		return "", "", false, fmt.Errorf("invalid arguments\n%s", usage)
	}
	if args[0] == openURLCommand {
		_, configPath, err := parseOpenURLArgs(args)
		if err != nil {
			return "", "", false, err
		}
		return openURLCommand, configPath, false, nil
	}
	if args[0] == loginItemCommand {
		parsed, err := parseLoginItemArgs(args)
		if err != nil {
			return "", "", false, err
		}
		return loginItemCommand, parsed.configPath, false, nil
	}
	if args[0] == "listen" {
		configPath, _, err := parseListenArgs(args)
		if err != nil {
			return "", "", false, err
		}
		return "listen", configPath, false, nil
	}
	if len(args) == 3 && args[1] == "--config" && args[2] != "" && args[0] != "actions" && (args[0] == "restore" || IsAction(args[0])) {
		return args[0], args[2], false, nil
	}
	if len(args) != 1 || (args[0] != "actions" && args[0] != "restore" && !IsAction(args[0])) {
		return "", "", false, fmt.Errorf("invalid arguments\n%s", usage)
	}
	return args[0], "", false, nil
}

// menuBarFlag opts a listener into the menu bar status item.
const menuBarFlag = "--menu-bar"

// parseListenArgs reads the arguments of listen: --config file.json and
// --menu-bar, in any order, each at most once. args[0] is listen.
func parseListenArgs(args []string) (configPath string, menuBar bool, err error) {
	invalid := fmt.Errorf("invalid arguments\n%s", usage)
	if len(args) == 0 || args[0] != "listen" {
		return "", false, invalid
	}
	var configSet bool
	for i := 1; i < len(args); i++ {
		switch args[i] {
		case "--config":
			if configSet || i+1 >= len(args) || args[i+1] == "" || args[i+1] == menuBarFlag {
				return "", false, invalid
			}
			configPath, configSet = args[i+1], true
			i++
		case menuBarFlag:
			if menuBar {
				return "", false, invalid
			}
			menuBar = true
		default:
			return "", false, invalid
		}
	}
	return configPath, menuBar, nil
}

// listenOptions are the listen settings that only the listener's wiring reads.
type listenOptions struct {
	configPath string
	menuBar    bool
	// relaunch delivers SIGUSR1, which a second launch sends to ask for the menu or
	// the settings. Nil in tests, which never receive it.
	relaunch <-chan os.Signal
}

func performAction(action string, settings SettingsSnapshot, outcome *placementOutcome) error {
	if d, ok := LookupAction(action); ok && d.kind == kindMultiWindow {
		return performMultiWindowOneShot(action, settings, func() (historyWindow, error) { return openFocused() }, displays, newTodoNative())
	}
	if d, ok := LookupAction(action); ok && d.kind == kindStackCycle {
		return performStackCycleOneShotWithTodo(d.direction == "forward", settings, func() (historyWindow, error) { return openFocused() }, newStackCycleNative(), newTodoNative())
	}
	if d, ok := LookupAction(action); ok && d.kind == kindTodo {
		return performTodoOneShot(settings, func() (historyWindow, error) { return openFocused() }, displays, newTodoNative())
	}
	return performOneShotPlacement(action, settings, func() (historyWindow, error) { return openFocused() }, displays, cursorLocation, warpCursor, newTodoNative(), outcome)
}

// performMultiWindowOneShot runs a multi-window action as a one-shot command. A
// fresh session has no earlier stage, so no grid state or Todo window is
// remembered, and the Todo window is found again by the lookup.
func performMultiWindowOneShot(action string, settings SettingsSnapshot, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), todo todoNative) error {
	session := newActionSession(settings)
	session.open = open
	session.displays = getDisplays
	session.todoNative = todo
	return session.arrangeMultiWindow(action, settings.DisabledApps, cascadeDelta(settings.CascadeAllDeltaSize), screenEdgeGapsFromSettings(settings))
}

func performOneShotAction(action string, settings SettingsSnapshot, open func() (historyWindow, error), getDisplays func() ([]Display, int, error)) error {
	return performOneShotActionWithCursor(action, settings, open, getDisplays, cursorLocation)
}

// performOneShotActionWithCursor is performOneShotAction with the mouse-location
// query supplied, so tests can place the cursor. The query is consulted only
// when useCursorScreenDetection is enabled.
func performOneShotActionWithCursor(action string, settings SettingsSnapshot, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), cursor func() (float64, float64, bool)) error {
	return performOneShotActionWithWarp(action, settings, open, getDisplays, cursor, warpCursor)
}

// performOneShotActionWithWarp is performOneShotActionWithCursor with the cursor
// warp supplied as well. Only moveCursorAcrossDisplays can warp here, since a
// one-shot command is not a keyboard-shortcut source. It has no Todo source, so
// the Todo sidebar is not reserved.
func performOneShotActionWithWarp(action string, settings SettingsSnapshot, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), cursor func() (float64, float64, bool), warp func(x, y float64) bool) error {
	return performOneShotActionWithTodo(action, settings, open, getDisplays, cursor, warp, nil)
}

// performOneShotActionWithTodo is performOneShotActionWithWarp with the Todo
// source supplied. The Todo sidebar is reserved on its display, unless the
// focused window is the Todo window itself. A nil source reserves nothing.
func performOneShotActionWithTodo(action string, settings SettingsSnapshot, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), cursor func() (float64, float64, bool), warp func(x, y float64) bool, todo todoNative) error {
	return performOneShotPlacement(action, settings, open, getDisplays, cursor, warp, todo, nil)
}

// performOneShotPlacement places the focused window once, with no session
// history. It shares the listener's stages where the two behave alike
// (staticPlacement, finishPlacementTarget, fixedSizeTarget, realignConstrained)
// and deliberately differs from performWindow where it does not:
//   - it has no history, so no restore, action groups, repeat modes, display
//     replay, cooperative move or animation, and it always takes the static
//     placement;
//   - it reads the displays once and applies the screen-edge gaps to them
//     directly, rather than through placementDisplays;
//   - the gaps take oneShotResultingAction, not the listener's resulting action;
//   - its realigned retry is an ordered size-first write that records every write
//     on the outcome, where writePlacementImmediately retries through Apply and
//     records the realignment's final error;
//   - it shows no size warning, and its cursor warp is never a keyboard one.
func performOneShotPlacement(action string, settings SettingsSnapshot, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), cursor func() (float64, float64, bool), warp func(x, y float64) bool, todo todoNative, outcome *placementOutcome) error {
	if action == "restore" {
		return fmt.Errorf("restore requires a configured shortcut during a running listener session; one-shot commands have no placement history")
	}
	if !IsAction(action) {
		return fmt.Errorf("invalid action: %s", action)
	}
	window, err := open()
	if err != nil {
		return err
	}
	defer window.Close()
	if err := checkApplicationAllowed(window, settings.DisabledApps); err != nil {
		return err
	}
	ds, primary, err := getDisplays()
	if err != nil {
		return err
	}
	session := newActionSession(settings)
	session.cursorLocation = cursor
	session.warpCursor = warp
	session.todoNative = todo
	session.overlapNative = newStackCycleNative()
	gaps := screenEdgeGapsFromSettings(settings).forPlacement(isCenterAction(action))
	gaps.Todo = session.todoReservationFor(ds, primary, window)
	ds = applyScreenEdgeGaps(ds, primary, gaps)
	session.resolveCursorDisplay(ds)
	if d, ok := LookupAction(action); ok && displayActionKind(d.kind) {
		// Display actions count from the window's display, as upstream 2.0.5 ScreenSelector.
		session.cursorResolved = false
	}
	before := window.Frame()
	target, err := session.staticPlacement(before, ds, primary, action)
	if err != nil {
		return err
	}
	initial := target
	target = session.finishPlacementTarget(window, action, session.oneShotResultingAction(before, ds, primary, action), target, ds, primary)
	if outcome != nil {
		outcome.RequestedFrame = placementFrameFrom(target)
	}
	// A window that cannot resize, or a system dialog, takes upstream's fixed-size
	// mover in a single write, as in the listener: it keeps its size and is aligned
	// inside the requested zone before the write.
	target, fixedSize := session.fixedSizeTarget(window, action, initial, target, before, ds, primary)
	// The first write takes the order upstream's ImmediateFrameOrder picks from the
	// window's frame before the write. A realigned retry keeps size first.
	sizeFirst := session.immediateWriteSizeFirst(action, before, target, ds, primary)
	write := func(frame Rect, sizeFirst bool) error {
		achieved, err := writeAchievedFrameOrdered(window, frame, sizeFirst)
		if outcome != nil {
			_, verifiesFrame := window.(achievedWriter)
			outcome.ObservedFrame = nil
			if verifiesFrame && err == nil {
				outcome.ObservedFrame = placementFrameFrom(achieved)
			}
			outcome.recordConstraint(err)
		}
		return err
	}
	writeErr := write(target, sizeFirst)
	if writeErr != nil {
		realignWrite := func(frame Rect) error { return write(frame, true) }
		var realigned Rect
		if realigned, writeErr = session.realignConstrained(realignWrite, writeErr, action, initial, target, ds, primary); writeErr == nil {
			target = realigned
		}
	}
	if fixedSize {
		outcome.recordFixedSize(writeErr)
	}
	if writeErr != nil {
		return writeErr
	}
	session.warpCursorAfter(before, target, ds, primary, false)
	return nil
}

func execute(args []string, out, errOut io.Writer, action func(string, SettingsSnapshot) error, listen func(context.Context, listenerConfig, *listenerReload, listenOptions, func(error)) error) error {
	return executeWithDiagnostics(args, out, errOut, action, listen, diagnosticReporter(errOut, false), nil)
}

func executeWithDiagnostics(args []string, out, errOut io.Writer, action func(string, SettingsSnapshot) error, listen func(context.Context, listenerConfig, *listenerReload, listenOptions, func(error)) error, report func(error), outcome *placementOutcome) error {
	command, configPath, help, err := parseCommand(args)
	if err != nil {
		return &classifiedDiagnosticError{diagnosticInvalidArguments, err}
	}
	if help {
		fmt.Fprint(out, usage)
		return nil
	}
	if command == "actions" {
		fmt.Fprint(out, FormatActionList())
		return nil
	}
	if command == versionCommand {
		fmt.Fprintln(out, installedVersion())
		return nil
	}
	if command == diagnosticsCommand {
		filter, err := parseExportFilter(args[2:], outcomeClock())
		if err != nil {
			return &classifiedDiagnosticError{diagnosticInvalidArguments, err}
		}
		return exportDiagnostics(out, filter)
	}
	if command == importRectangleConfigCommand {
		return runRectangleImport(configPath, out, errOut)
	}
	if command == exportRectangleConfigCommand {
		return runRectangleExport(configPath, out, errOut)
	}
	if command == openURLCommand {
		return runOpenURL(args, out, action, openURLDeps{frontmost: commandFrontmostBundleID, write: WriteSettingsFile, placement: outcome})
	}
	if command == loginItemCommand {
		parsed, err := parseLoginItemArgs(args)
		if err != nil {
			return err
		}
		agent, backend, err := defaultLaunchAtLogin()
		if err != nil {
			return err
		}
		return runLoginItemCommand(parsed, agent, backend, out)
	}
	if command != "listen" {
		outcome.setAction(command)
		settings, err := loadListenerConfig(configPath)
		if err != nil {
			return err
		}
		return action(command, settings)
	}
	_, menuBar, err := parseListenArgs(args)
	if err != nil {
		return err
	}
	config, err := loadListenerConfig(configPath)
	if err != nil {
		return err
	}
	// The lock is taken before any hotkey or tap is registered, and it is held
	// until the listener returns.
	lockPath, err := listenLockPath()
	if err != nil {
		return err
	}
	// SIGUSR1 is routed before the lock is taken, so a second launch that finds the
	// lock held never signals a listener that still has the default action.
	relaunchSignals, stopRelaunch := notifyListenerRelaunch()
	defer stopRelaunch()
	lock, err := acquireListenLock(lockPath)
	if err != nil {
		var running *listenerRunningError
		if errors.As(err, &running) {
			return askRunningListener(lockPath, config.RelaunchOpensMenu, out, err)
		}
		return err
	}
	defer lock.Release()
	options := listenOptions{configPath: configPath, menuBar: menuBar, relaunch: relaunchSignals}
	// Launch at login, as upstream's checkLaunchOnLogin: once the lock is held, a
	// listener with the setting on installs the LaunchAgent when it is missing.
	if configPath != "" && config.LaunchOnLogin {
		if _, backend, err := defaultLaunchAtLogin(); err != nil {
			report(err)
		} else {
			ensureLaunchAtLogin(backend, configPath, menuBar, config, errOut, report)
		}
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	var reload *listenerReload
	if configPath != "" {
		signals := make(chan os.Signal, 1)
		signal.Notify(signals, syscall.SIGHUP)
		defer signal.Stop(signals)
		reload = &listenerReload{
			signals: signals,
			config:  config,
			load:    func() (listenerConfig, error) { return loadListenerConfig(configPath) },
		}
	}
	fmt.Fprintf(out, "Starting shortcut listener with %d configured shortcuts. Press Ctrl-C to stop.", len(config.Shortcuts))
	if reload != nil {
		fmt.Fprint(out, " Send SIGHUP to reload the config.")
	}
	fmt.Fprintln(out)
	return listen(ctx, config, reload, options, report)
}

func main() {
	structured := os.Getenv("GOWINDOWMANAGER_DIAGNOSTICS") == "json"
	report := diagnosticReporter(os.Stderr, structured)
	// Export failures are reported normally and never become retained records.
	capture := os.Getenv("GOWINDOWMANAGER_DIAGNOSTICS_CAPTURE") == "1" &&
		(len(os.Args) < 2 || os.Args[1] != diagnosticsCommand)
	var structuredOutput io.Writer = os.Stderr
	if capture {
		if !structured {
			structuredOutput = io.Discard
		}
		structuredOutput = diagnosticCapture{out: structuredOutput}
		jsonReport := diagnosticReporter(structuredOutput, true)
		humanReport := report
		report = func(err error) {
			jsonReport(err)
			if !structured {
				humanReport(err)
			}
		}
	}
	var textDiagnostics io.Writer = os.Stderr
	if structured {
		textDiagnostics = io.Discard
	}
	listen := func(ctx context.Context, config listenerConfig, reload *listenerReload, options listenOptions, report func(error)) error {
		// The desktop UI follows the user's preferred languages. The CLI and the
		// --config file stay English, so this is set only for the listener.
		setDisplayLanguage(desktopLanguages(os.Getenv(languageEnvironmentVariable)))
		// quit cancels this listener's context, so the loop exits through the
		// normal cleanup. The menu bar's Quit item uses it.
		ctx, cancelListener := context.WithCancel(ctx)
		defer cancelListener()
		logf := func(format string, args ...any) {
			fmt.Fprintf(textDiagnostics, "gowindowmanager: "+format+"\n", args...)
		}
		// URL actions (upstream issue #18) are delivered to the menu bar listener, which
		// is the bundle's launch mode. The handler is installed here, before the menu bar
		// or the event pump starts, so a URL that launched the app is queued, not lost.
		var urlSource urlEventSource
		if options.menuBar {
			urlSource = startURLEvents()
		}
		// current is the configuration in effect, which a reload replaces.
		current := config
		// The status item is created before the session, so that the unauthorized
		// menu can show while Accessibility access is missing. The session and Todo
		// are attached below, once they exist.
		var menuBar *menuBarController
		// onboardingWaited is set when access had to be granted at this launch, which is
		// when upstream shows the welcome window (see welcome.go).
		onboardingWaited := false
		if options.menuBar {
			var loginItem launchAtLoginBackend
			if _, backend, err := defaultLaunchAtLogin(); err != nil {
				logf("%v", err)
			} else {
				loginItem = backend
			}
			menuBar = &menuBarController{native: newMenuBarNative(), settingsWindow: newSettingsWindowNative(), displays: displays, configPath: options.configPath, quit: cancelListener, logf: logf, loginItem: loginItem, openAccessibility: openAccessibilitySettings}
			// hideMenubarIcon keeps the item out of the menu bar, so it is not started.
			if err := menuBar.applyVisibility(config.HideMenubarIcon); err != nil {
				report(fmt.Errorf("menu bar unavailable: %w", err))
			}
			defer menuBar.Close()
			if menuBar.started && !accessibilityTrusted() {
				menuBar.ShowUnauthorized()
				trusted, err := awaitAccessibility(ctx, accessibilityWait{
					trusted:      accessibilityTrusted,
					prompt:       promptAccessibility,
					pump:         pumpEvents,
					take:         menuBar.native.Take,
					openSettings: openAccessibilitySettings,
					interval:     accessibilityPollInterval,
					logf:         logf,
				})
				if err != nil || !trusted {
					return err
				}
				onboardingWaited = true
			}
		}
		// The welcome window runs before the session and the shortcuts are built, so the
		// listener starts with the choice it saved. current and the reload baseline follow it.
		config = runWelcomeOnboarding(options.configPath, config, onboardingWaited, options.menuBar, welcomeNative{
			run:   runWelcomeNative,
			write: WriteSettingsFile,
			logf:  logf,
		})
		current = config
		if reload != nil {
			reload.config = config
		}
		session := newActionSession(config)
		// Outcomes are always built, so enabling or disabling the sinks cannot
		// change placement. Skipped and failed actions already log their error;
		// a constrained success has no error, so it gets a summary line.
		var outcomeSink io.Writer = io.Discard
		if structured || capture {
			outcomeSink = structuredOutput
		}
		session.reportPlacement = func(outcome *placementOutcome, err error) {
			writePlacementOutcome(outcomeSink, outcome, err)
			if err == nil && outcome.Status == "constrained" {
				logf("%s", outcomeSummary(outcome))
			}
		}
		session.frontmostBundle = frontmostBundleID
		session.open = func() (historyWindow, error) { return openFocused() }
		session.displays = displays
		session.cursorLocation = cursorLocation
		session.warpCursor = warpCursor
		session.missionControlActive = missionControlActive
		session.logf = logf
		session.activeAppArrangement = session.arrangeMultiWindow
		session.stackNative = newStackCycleNative()
		session.overlapNative = newStackCycleNative()
		session.todoNative = newTodoNative()
		session.cooperativeWindows = newCooperativeWindowsNative()
		// Window animation (upstream issue #13). The animator is off unless the
		// experimentalWindowAnimations setting is on; its gate reads the session's settings.
		session.animator = newWindowAnimator(windowAnimatorOptions{
			Enabled: session.animationEnabled,
			Clock:   snapEventClock,
			DisplayFrames: func() []Rect {
				ds, _, err := displays()
				if err != nil {
					return nil
				}
				return displayFrames(ds)
			},
			ServerFrame: windowServerFrame,
			LaunchTime: func(pid int32) (float64, bool) {
				return processLaunchTime(int(pid))
			},
			Frontmost:            frontmostProcessID,
			MissionControlActive: missionControlActive,
			IsNativeResizeApp: func(bundle string, known bool) bool {
				return known && containsBundleID(session.directAnimationNativeResizeApps, bundle)
			},
		})
		session.animationAccessibility = func() bool {
			return reduceMotionEnabled() || builtInAssistiveTechnologyEnabled()
		}
		session.separateSpaces = screensHaveSeparateSpaces
		// The minimum window size notice. One-shot commands leave it nil, since they
		// exit right after the placement and cannot keep the notice up for its 3 seconds.
		session.sizeWarning = newSizeWarningNative()
		defer session.Close()
		titleBar := &titleBarController{native: newTitleBarNative(), session: session, logf: session.logf}
		if err := titleBar.Sync(config); err != nil {
			report(fmt.Errorf("title bar double-click unavailable: %w", err))
		}
		defer titleBar.Stop()
		greenButton := &greenButtonController{native: newGreenButtonNative(), session: session, logf: session.logf}
		if err := greenButton.Sync(config); err != nil {
			report(fmt.Errorf("green button override unavailable: %w", err))
		}
		defer greenButton.Stop()
		mouseButtons := &mouseButtonController{native: newMouseButtonNative(), session: session, logf: session.logf}
		mouseButtons.Sync(config)
		defer mouseButtons.Stop()
		newWindow := &newWindowController{native: newNewWindowNative(), session: session, logf: session.logf}
		if err := newWindow.Sync(config); err != nil {
			report(fmt.Errorf("new window action unavailable: %w", err))
		}
		defer newWindow.Stop()
		// The frontmost application for disabledApps follows workspace activations.
		frontApp := &frontAppTracker{native: newAppActivationNative(), read: frontmostBundleID, logf: logf}
		frontApp.Start()
		defer frontApp.Stop()
		snapDrag := newSnapDragController(newSnapTapNative(), session, frontApp.Current, session.logf)
		// A left mouse-down cancels a running window animation, as upstream's mouse monitor does.
		snapDrag.onMouseDown = session.animator.MouseDown
		snapDrag.onRelease = session.animator.Finish
		if err := snapDrag.Sync(config); err != nil {
			report(fmt.Errorf("mouse event tap unavailable: %w", err))
		}
		defer snapDrag.Stop()
		enhancedUI := newEnhancedUIActivation(newEnhancedUINative(), session.logf)
		// The frontmost application is read only after an activation, as upstream
		// applies the policy from didActivateApplication.
		enhancedUI.activations = frontApp.Activations
		// The stacked window badge (upstream issue #12). Its poll reads nothing while
		// the stackBadge setting is off.
		stackBadge := newStackBadgeController(newStackBadgeNative(), config, nil)
		if reload != nil {
			reload.apply = func(next listenerConfig) {
				current = next
				session.UpdateSettings(next)
				if err := titleBar.Sync(next); err != nil {
					report(fmt.Errorf("title bar double-click unavailable: %w", err))
				}
				if err := greenButton.Sync(next); err != nil {
					report(fmt.Errorf("green button override unavailable: %w", err))
				}
				mouseButtons.Sync(next)
				if err := newWindow.Sync(next); err != nil {
					report(fmt.Errorf("new window action unavailable: %w", err))
				}
				if err := snapDrag.Sync(next); err != nil {
					report(fmt.Errorf("mouse event tap unavailable: %w", err))
				}
				stackBadge.Sync(next)
				if menuBar != nil {
					menuBar.Sync(next)
				}
			}
		}
		// Samples the display layout only while Todo mode is on. Turning it on records
		// the layout in effect, so the reflow never runs from a layout recorded earlier.
		todoDisplays := newTodoDisplayReflow(session, displays, time.Now, session.logf)
		todo := newTodoHotkeys(session, config)
		todo.frontmost = frontApp.Current
		todo.stackBadge = stackBadge
		mouseButtons.perform = todo.PerformShortcut
		todo.mouse = mouseButtons
		mouseButtons.SetShortcuts(todo.registered)
		relaunch := &relaunchHandler{
			configPath: options.configPath,
			opensMenu:  func() bool { return current.RelaunchOpensMenu },
			openFile:   openFileWithDefaultApp,
			logf:       logf,
		}
		if menuBar != nil {
			relaunch.openMenu = menuBar.OpenMenu
			if menuBar.settingsWindow != nil {
				relaunch.openSettings = menuBar.openSettings
			}
		}
		// URL actions run through the session, so they keep its history. The reload
		// is set below, once the hotkey source exists.
		var urls *urlController
		if urlSource != nil {
			urls = &urlController{source: urlSource, session: session, configPath: options.configPath, write: WriteSettingsFile, logf: logf}
		}
		trustMonitor := &accessibilityMonitor{trusted: accessibilityTrusted, now: time.Now, interval: accessibilityMonitorInterval, logf: logf}
		poll := func() error {
			// First, since snap drag and the shortcut suspension read it.
			frontApp.Poll()
			trustMonitor.Poll()
			titleBar.Poll()
			greenButton.Poll()
			mouseButtons.Poll()
			newWindow.Poll()
			snapDrag.Poll()
			todoDisplays.Poll()
			enhancedUI.Poll()
			session.animator.Poll()
			var menuErr error
			if menuBar != nil {
				menuErr = menuBar.Poll()
			}
			relaunchErr := pollRelaunch(options.relaunch, relaunch)
			return errors.Join(menuErr, relaunchErr, urls.Poll(), todo.Poll(), stackBadge.Poll())
		}
		source := newHotkeySource(todo.registered)
		todo.registrar, _ = source.(shortcutRegistrar)
		if reload != nil {
			reload.replace = todo.replace
		}
		// reloadFromFile applies the --config file as SIGHUP does. The menu bar and the
		// URL task handler both use it.
		var reloadFromFile func() error
		if reload != nil {
			reloadFromFile = func() error {
				stop, err := runListenerReload(ctx, source, reload, report)
				if stop {
					return nil
				}
				return err
			}
		}
		if urls != nil {
			urls.reload = reloadFromFile
		}
		if menuBar != nil {
			menuBar.session = session
			menuBar.todo = todo
			if reload != nil {
				menuBar.reload = reloadFromFile
			}
			menuBar.watchTrust(trustMonitor)
			// Sync also replaces the unauthorized menu shown while waiting.
			menuBar.Sync(config)
		}
		return runListenerWithWake(ctx, source, todo.PerformShortcut, report, poll, earliestWake(session.animator.NextDeadline, titleBar.NextDeadline), reload)
	}
	args, err := bundleLaunchArgs(os.Args[1:], runningExecutablePath(), os.UserHomeDir)
	if err != nil {
		report(err)
		os.Exit(2)
	}
	var outcome *placementOutcome
	if structured || capture {
		outcome = newPlacementOutcome("one_shot")
	}
	action := func(name string, settings SettingsSnapshot) error { return performAction(name, settings, outcome) }
	err = executeWithDiagnostics(args, os.Stdout, textDiagnostics, action, listen, report, outcome)
	reportCommandResult(structuredOutput, report, outcome, err)
	if capture && !structured && outcome != nil && outcome.Action != "" && err != nil {
		diagnosticReporter(os.Stderr, false)(err)
	}
	if err != nil {
		os.Exit(exitCodeFor(err))
	}
}
