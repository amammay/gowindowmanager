package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"
)

type hotkeySource interface {
	Start() error
	Next(time.Duration) (Shortcut, error)
	Stop() error
}

const hotkeyPollInterval = 100 * time.Millisecond

type listenerReload struct {
	signals <-chan os.Signal
	config  listenerConfig
	load    func() (listenerConfig, error)
	apply   func(listenerConfig)
	// replace registers the shortcut set for a loaded config, with the same
	// results as replaceShortcutBindings. Nil keeps the configured shortcuts alone.
	replace func(listenerConfig) error
}

type shortcutRegistrar interface {
	Stop() error
	StartWithShortcuts([]Shortcut) error
}

type fatalShortcutReloadError struct{ err error }

func (e *fatalShortcutReloadError) Error() string { return e.err.Error() }
func (e *fatalShortcutReloadError) Unwrap() error { return e.err }

// replaceShortcutBindings validates both maps before native side effects, then
// replaces the registration set. If the new set conflicts, it cleans up any
// partial registration and restores the old set before returning a recoverable
// error. An unverifiable cleanup or restoration failure is fatal to the listener.
func replaceShortcutBindings(registrar shortcutRegistrar, old, next []Shortcut) error {
	validatedNext, err := validateRegistrationShortcuts(next)
	if err != nil {
		return fmt.Errorf("invalid shortcut configuration: %w", err)
	}
	validatedOld, err := validateRegistrationShortcuts(old)
	if err != nil {
		return &fatalShortcutReloadError{fmt.Errorf("cannot restore previous shortcut configuration: %w", err)}
	}
	if err := registrar.Stop(); err != nil {
		return &fatalShortcutReloadError{fmt.Errorf("could not unregister previous shortcuts before reload: %w", err)}
	}
	if err := registrar.StartWithShortcuts(validatedNext); err == nil {
		return nil
	} else {
		registrationErr := err
		if cleanupErr := registrar.Stop(); cleanupErr != nil {
			return &fatalShortcutReloadError{fmt.Errorf("new shortcut registration failed (%v), and partial registrations could not be cleaned up: %w", registrationErr, cleanupErr)}
		}
		if restoreErr := registrar.StartWithShortcuts(validatedOld); restoreErr != nil {
			return &fatalShortcutReloadError{fmt.Errorf("new shortcut registration failed (%v), and restoring the previous shortcuts also failed: %w", registrationErr, restoreErr)}
		}
		return fmt.Errorf("new shortcut registration failed; previous shortcuts were restored: %w", registrationErr)
	}
}

func runListener(ctx context.Context, source hotkeySource, action func(Shortcut) error, report func(error), reloadOptions ...*listenerReload) error {
	return runListenerWithPoll(ctx, source, action, report, nil, reloadOptions...)
}

// runListenerReload applies the configuration file as a SIGHUP does: it loads the
// file, replaces the shortcut registration transactionally, and then calls
// reload.apply. The SIGHUP path and the menu bar both use it, so they behave the
// same. A recoverable failure is reported and the previous configuration stays in
// effect. The result is stop=true when ctx was canceled during the load, which
// applies nothing, and a non-nil error only for a fatal registration failure,
// which stops the listener.
func runListenerReload(ctx context.Context, source hotkeySource, reload *listenerReload, report func(error)) (stop bool, fatal error) {
	if reload.load == nil {
		report(fmt.Errorf("shortcut reload is unavailable without a configuration file"))
		return false, nil
	}
	nextConfig, err := reload.load()
	if ctx.Err() != nil {
		return true, nil
	}
	if err != nil {
		report(fmt.Errorf("reload settings: %w", err))
		return false, nil
	}
	registrar, ok := source.(shortcutRegistrar)
	if !ok {
		report(fmt.Errorf("shortcut source does not support reconfiguration"))
		return false, nil
	}
	var replaceErr error
	if reload.replace != nil {
		replaceErr = reload.replace(nextConfig)
	} else {
		// Without the Todo replace hook there is no mouse-button controller, so only
		// the keyboard shortcuts are registered with Carbon.
		oldKeys, _ := splitMouseButtonShortcuts(reload.config.Shortcuts)
		nextKeys, _ := splitMouseButtonShortcuts(nextConfig.Shortcuts)
		replaceErr = replaceShortcutBindings(registrar, oldKeys, nextKeys)
	}
	if replaceErr != nil {
		var fatalErr *fatalShortcutReloadError
		if errors.As(replaceErr, &fatalErr) {
			return false, replaceErr
		}
		report(replaceErr)
		return false, nil
	}
	reload.config = nextConfig
	if reload.apply != nil {
		reload.apply(nextConfig)
	}
	return false, nil
}

// runListenerWithPoll is runListener with an optional poll, called once per
// loop iteration after the shortcut source has waited, so that other native
// event sources (the title bar double-click tap) are serviced at the same rate.
// A poll error is reported, except a fatal shortcut reload error, which stops the
// loop like a fatal action error.
func runListenerWithPoll(ctx context.Context, source hotkeySource, action func(Shortcut) error, report func(error), poll func() error, reloadOptions ...*listenerReload) (result error) {
	return runListenerWithWake(ctx, source, action, report, poll, nil, reloadOptions...)
}

// listenerWait is how long the loop waits for input. It is the hotkey poll interval,
// shortened to nextWake when that reports an earlier deadline, such as the next frame of a
// running window animation. It never returns less than a millisecond, the source's unit.
func listenerWait(nextWake func() (time.Duration, bool)) time.Duration {
	wait := hotkeyPollInterval
	if nextWake != nil {
		if d, ok := nextWake(); ok && d < wait {
			wait = d
		}
	}
	if wait < time.Millisecond {
		wait = time.Millisecond
	}
	return wait
}

// runListenerWithWake is runListenerWithPoll with nextWake, which shortens the wait of each
// loop when it reports a deadline. A nil nextWake keeps the hotkey poll interval.
func runListenerWithWake(ctx context.Context, source hotkeySource, action func(Shortcut) error, report func(error), poll func() error, nextWake func() (time.Duration, bool), reloadOptions ...*listenerReload) (result error) {
	if ctx.Err() != nil {
		return nil
	}
	var reload *listenerReload
	if len(reloadOptions) > 0 {
		reload = reloadOptions[0]
	}
	if err := source.Start(); err != nil {
		return err
	}
	defer func() {
		if err := source.Stop(); err != nil {
			result = errors.Join(result, fmt.Errorf("stop shortcut source: %w", err))
		}
	}()
	for ctx.Err() == nil {
		if reload != nil && reload.signals != nil {
			select {
			case _, ok := <-reload.signals:
				if !ok {
					reload.signals = nil
					continue
				}
				stop, err := runListenerReload(ctx, source, reload, report)
				if err != nil {
					return err
				}
				if stop {
					return nil
				}
			default:
			}
		}
		shortcut, err := source.Next(listenerWait(nextWake))
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return nil
		}
		if poll != nil {
			if err := poll(); err != nil {
				var fatal *fatalShortcutReloadError
				if errors.As(err, &fatal) {
					return err
				}
				report(err)
			}
		}
		if shortcut.Key == "" {
			continue
		}
		if err := action(shortcut); err != nil {
			// A fatal registration error leaves the bindings unknown, so the loop stops.
			var fatal *fatalShortcutReloadError
			if errors.As(err, &fatal) {
				return err
			}
			report(err)
		}
	}
	return nil
}
