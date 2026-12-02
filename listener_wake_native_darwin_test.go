//go:build darwin && cgo

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNativeListenerWake checks rg_listener_wake against the real event pumps: a wake
// from another goroutine ends a long wait at once, a burst of wakes ends one wait
// only, and a wait that timed out leaves the wake working. It runs first with the
// pump in whatever state the process has (Carbon unless AppKit already exists) and
// then with NSApplication created, as the menu bar listener runs. Nothing is shown and
// no input is synthesized. NSApplication stays created for the rest of the test
// binary, so the check runs only with GOWINDOWMANAGER_NATIVE_WAKE=1.
func TestNativeListenerWake(t *testing.T) {
	if os.Getenv("GOWINDOWMANAGER_NATIVE_WAKE") != "1" {
		t.Skip("set GOWINDOWMANAGER_NATIVE_WAKE=1 to check the listener wake on the real event pumps")
	}
	require.NotEmpty(t, wakeCaseResults, "the wake cases did not run on the main thread")
	for _, c := range wakeCaseResults {
		t.Run(c.name, func(t *testing.T) {
			for _, line := range c.logs {
				t.Log(line)
			}
			for _, failure := range c.fails {
				assert.Fail(t, failure)
			}
		})
	}
}

type wakeCaseResult struct {
	name  string
	logs  []string
	fails []string
}

var wakeCaseResults []wakeCaseResult

// The pump must run on the main thread, which TestMain owns.
func init() {
	if os.Getenv("GOWINDOWMANAGER_NATIVE_WAKE") == "1" {
		mainThreadChecks = append(mainThreadChecks, func() {
			wakeCaseResults = append(wakeCaseResults, runWakeCase("initial pump"))
			startURLEvents() // creates NSApplication
			wakeCaseResults = append(wakeCaseResults, runWakeCase("AppKit pump"))
			wakeCaseResults = append(wakeCaseResults, runTrustNotificationCase())
		})
	}
}

func runWakeCase(name string) wakeCaseResult {
	r := wakeCaseResult{name: name}
	failf := func(format string, args ...any) { r.fails = append(r.fails, fmt.Sprintf(format, args...)) }
	// The pump runs without registered shortcuts, as it does for a listener whose
	// keyboard shortcuts are all suspended.
	source := newHotkeySource(nil)
	// Drain whatever the process queued before, such as AppKit's launch events.
	for i := 0; i < 20; i++ {
		start := time.Now()
		if _, err := source.Next(20 * time.Millisecond); err != nil {
			failf("drain: %v", err)
			return r
		}
		if time.Since(start) >= 15*time.Millisecond {
			break
		}
	}
	wait := func(label string, timeout time.Duration) time.Duration {
		start := time.Now()
		if _, err := source.Next(timeout); err != nil {
			failf("%s: %v", label, err)
		}
		d := time.Since(start)
		r.logs = append(r.logs, fmt.Sprintf("%s: returned after %v", label, d.Round(time.Millisecond)))
		return d
	}

	// A wake from another goroutine ends a 3 s wait.
	go func() {
		time.Sleep(50 * time.Millisecond)
		listenerWake()
	}()
	if d := wait("wake from a goroutine", 3*time.Second); d > 500*time.Millisecond {
		failf("a wake after 50ms ended the wait after %v", d)
	}

	// A burst queues one wake: the first wait returns at once and the next one times out.
	for i := 0; i < 100; i++ {
		listenerWake()
	}
	if d := wait("burst, first wait", 3*time.Second); d > 500*time.Millisecond {
		failf("a burst of wakes ended the wait after %v", d)
	}
	if d := wait("burst, second wait", 300*time.Millisecond); d < 250*time.Millisecond {
		failf("a burst of wakes ended a second wait after %v; want one wake", d)
	}

	// After that timeout the wake still works.
	go func() {
		time.Sleep(50 * time.Millisecond)
		listenerWake()
	}()
	if d := wait("wake after a timeout", 3*time.Second); d > 500*time.Millisecond {
		failf("a wake after a timeout ended the wait after %v", d)
	}
	return r
}

// trustPosterSource posts the system's Accessibility change notification from
// another process, as System Settings does when the Accessibility list changes.
const trustPosterSource = `import Foundation
DistributedNotificationCenter.default().postNotificationName(NSNotification.Name("com.apple.accessibility.api"), object: nil, userInfo: nil, deliverImmediately: true)
`

// runTrustNotificationCase checks that a com.apple.accessibility.api notification
// from another process increments the change count and wakes the pump.
func runTrustNotificationCase() wakeCaseResult {
	r := wakeCaseResult{name: "Accessibility change notification"}
	failf := func(format string, args ...any) { r.fails = append(r.fails, fmt.Sprintf(format, args...)) }
	dir, err := os.MkdirTemp("", "gowindowmanager-trust-poster")
	if err != nil {
		failf("temp dir: %v", err)
		return r
	}
	defer os.RemoveAll(dir)
	src, bin := filepath.Join(dir, "poster.swift"), filepath.Join(dir, "poster")
	if err := os.WriteFile(src, []byte(trustPosterSource), 0o600); err != nil {
		failf("write poster: %v", err)
		return r
	}
	if out, err := exec.Command("swiftc", "-o", bin, src).CombinedOutput(); err != nil {
		failf("build poster: %v: %s", err, out)
		return r
	}
	changes := startTrustChangeNotifications()
	before := changes()
	source := newHotkeySource(nil)
	// Let the observer settle, draining any queued events.
	_, _ = source.Next(100 * time.Millisecond)
	done := make(chan error, 1)
	go func() { done <- exec.Command(bin).Run() }()
	start := time.Now()
	for changes() == before && time.Since(start) < 5*time.Second {
		if _, err := source.Next(5 * time.Second); err != nil {
			failf("wait: %v", err)
			return r
		}
	}
	d := time.Since(start)
	if err := <-done; err != nil {
		failf("poster: %v", err)
	}
	r.logs = append(r.logs, fmt.Sprintf("notification counted and pump woken after %v (includes the poster's launch)", d.Round(time.Millisecond)))
	if changes() == before {
		failf("no change notification arrived within 5s")
	} else if d > 3*time.Second {
		failf("the notification woke the pump after %v", d)
	}
	return r
}
