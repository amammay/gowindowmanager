package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
)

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

func parseListenCommand(args []string) (string, error) {
	configPath, _, err := parseListenArgs(args)
	return configPath, err
}

// runListenCommand loads the config, takes the single-listener lock and runs the
// listener until it is interrupted. A second listen asks the running one to open
// its menu or settings instead.
func runListenCommand(call commandCall) error {
	_, menuBar, err := parseListenArgs(call.args)
	if err != nil {
		return err
	}
	config, err := loadListenerConfig(call.configPath)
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
			return askRunningListener(lockPath, config.RelaunchOpensMenu, call.out, err)
		}
		return err
	}
	defer func() { _ = lock.Release() }() // the process is exiting; the kernel drops the flock anyway
	options := listenOptions{configPath: call.configPath, menuBar: menuBar, relaunch: relaunchSignals}
	// Launch at login, as upstream's checkLaunchOnLogin: once the lock is held, a
	// listener with the setting on installs the LaunchAgent when it is missing.
	if call.configPath != "" && config.LaunchOnLogin {
		if _, backend, err := defaultLaunchAtLogin(); err != nil {
			call.report(err)
		} else {
			ensureLaunchAtLogin(backend, call.configPath, menuBar, config, call.errOut, call.report)
		}
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	var reload *listenerReload
	if call.configPath != "" {
		var stopReload func()
		reload, stopReload = notifyConfigReload(call.configPath, config)
		defer stopReload()
	}
	announceListener(call.out, len(config.Shortcuts), reload != nil)
	return call.listen(ctx, config, reload, options, call.report)
}

// notifyConfigReload reloads the --config file on SIGHUP. stop releases the signal.
func notifyConfigReload(configPath string, config listenerConfig) (reload *listenerReload, stop func()) {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGHUP)
	return &listenerReload{
		signals: signals,
		config:  config,
		load:    func() (listenerConfig, error) { return loadListenerConfig(configPath) },
	}, func() { signal.Stop(signals) }
}

func announceListener(out io.Writer, shortcuts int, reloads bool) {
	fmt.Fprintf(out, "Starting shortcut listener with %d configured shortcuts. Press Ctrl-C to stop.", shortcuts)
	if reloads {
		fmt.Fprint(out, " Send SIGHUP to reload the config.")
	}
	fmt.Fprintln(out)
}
