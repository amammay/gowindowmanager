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

// hotkeyPollInterval is the loop's pace while a controller has timed work, such as
// a Todo display sample or a stack badge hover. Controllers ask for it through
// their NextDeadline.
const hotkeyPollInterval = 100 * time.Millisecond

// listenerIdleWait is the longest the loop waits when no controller has timed work.
// Native sources wake the loop as soon as they queue something (rg_listener_wake),
// so an idle listener sleeps instead of polling. It matches the one-second
// fallback reads of the frontmost application and the Accessibility trust state,
// which report their own deadlines anyway.
const listenerIdleWait = time.Second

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
	registrationErr := registrar.StartWithShortcuts(validatedNext)
	if registrationErr == nil {
		return nil
	}
	if cleanupErr := registrar.Stop(); cleanupErr != nil {
		return &fatalShortcutReloadError{fmt.Errorf("new shortcut registration failed (%w), and partial registrations could not be cleaned up: %w", registrationErr, cleanupErr)}
	}
	if restoreErr := registrar.StartWithShortcuts(validatedOld); restoreErr != nil {
		return &fatalShortcutReloadError{fmt.Errorf("new shortcut registration failed (%w), and restoring the previous shortcuts also failed: %w", registrationErr, restoreErr)}
	}
	return fmt.Errorf("new shortcut registration failed; previous shortcuts were restored: %w", registrationErr)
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

// listenerWait is how long the loop waits for input. It is the idle wait, shortened to
// nextWake when that reports an earlier deadline, such as the next frame of a running
// window animation. It never returns less than a millisecond, the source's unit.
func listenerWait(nextWake func() (time.Duration, bool)) time.Duration {
	wait := listenerIdleWait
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

// listenerLoop is what runListener drives besides the hotkey source.
type listenerLoop struct {
	// action performs a shortcut. Its errors are reported, except a fatal
	// shortcut reload error, which stops the loop.
	action func(Shortcut) error
	report func(error)
	// poll, when set, runs once per loop after the source has waited, so other
	// native event sources (the title bar double-click tap) are serviced at the
	// same rate. Its errors are handled like action's.
	poll func() error
	// nextWake, when set, shortens the wait of each loop to the deadline it
	// reports, such as the next frame of a window animation.
	nextWake func() (time.Duration, bool)
	// reload, when set, applies the configuration file on each of its signals.
	reload *listenerReload
	// wake, when set, makes the source's current wait return early. The loop calls it
	// when its context ends or a reload signal arrives, so neither waits out the idle
	// wait.
	wake func()
}

// runListener starts source and, until ctx ends, applies pending reloads, waits
// for the next shortcut, polls and performs the shortcut.
func runListener(ctx context.Context, source hotkeySource, loop listenerLoop) (result error) {
	if ctx.Err() != nil {
		return nil
	}
	reload := loop.reload
	if err := source.Start(); err != nil {
		return err
	}
	if loop.wake != nil {
		stopWake := wakeOnDone(ctx, loop.wake)
		defer stopWake()
		if reload != nil && reload.signals != nil {
			reload.signals = forwardSignalsWithWake(ctx, reload.signals, loop.wake)
		}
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
				stop, err := runListenerReload(ctx, source, reload, loop.report)
				if err != nil {
					return err
				}
				if stop {
					return nil
				}
			default:
			}
		}
		shortcut, err := source.Next(listenerWait(loop.nextWake))
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return nil
		}
		if loop.poll != nil {
			if err := loop.poll(); err != nil {
				var fatal *fatalShortcutReloadError
				if errors.As(err, &fatal) {
					return err
				}
				loop.report(err)
			}
		}
		if shortcut.Key == "" {
			continue
		}
		if err := loop.action(shortcut); err != nil {
			// A fatal registration error leaves the bindings unknown, so the loop stops.
			var fatal *fatalShortcutReloadError
			if errors.As(err, &fatal) {
				return err
			}
			loop.report(err)
		}
	}
	return nil
}

// wakeOnDone calls wake once ctx ends, so a loop blocked in its idle wait stops at
// once. The returned function releases the goroutine when the loop returns first.
func wakeOnDone(ctx context.Context, wake func()) (stop func()) {
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			wake()
		case <-done:
		}
	}()
	return func() { close(done) }
}

// forwardSignalsWithWake returns a channel that carries the signals of in, in order,
// and calls wake after each one is ready, so the loop handles it without waiting out
// its idle wait. The returned channel closes when in closes. Forwarding stops when
// ctx ends.
func forwardSignalsWithWake(ctx context.Context, in <-chan os.Signal, wake func()) <-chan os.Signal {
	out := make(chan os.Signal, 1)
	go func() {
		defer close(out)
		for {
			select {
			case sig, ok := <-in:
				if !ok {
					wake()
					return
				}
				select {
				case out <- sig:
					wake()
				case <-ctx.Done():
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}
