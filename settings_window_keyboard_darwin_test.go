//go:build darwin && cgo

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestSettingsWindowKeyboard opens the real settings window and checks its keyboard
// wiring: the initial first responder starts a key view loop over the controls, every
// control has an accessibility label, Control-Tab moves between the tabs, and
// Command-W closes. Keys are given to the window object in this process, so no input
// reaches another application. The test shows a window and activates the test binary,
// so it runs only with GOWINDOWMANAGER_NATIVE_SETTINGS=1.
func TestSettingsWindowKeyboard(t *testing.T) {
	if os.Getenv("GOWINDOWMANAGER_NATIVE_SETTINGS") != "1" {
		t.Skip("set GOWINDOWMANAGER_NATIVE_SETTINGS=1 to open the settings window")
	}
	for _, line := range settingsKeyboardReport {
		t.Log(line)
	}
	for _, failure := range settingsKeyboardFailures {
		assert.Fail(t, failure)
	}
}

var settingsKeyboardReport, settingsKeyboardFailures []string

// AppKit must run on the main thread, which TestMain owns, so the check runs there.
func init() {
	if os.Getenv("GOWINDOWMANAGER_NATIVE_SETTINGS") == "1" {
		mainThreadChecks = append(mainThreadChecks, checkSettingsWindowKeyboard)
	}
}

func checkSettingsWindowKeyboard() {
	t := &recorder{}
	defer func() { settingsKeyboardReport, settingsKeyboardFailures = t.logs, t.fails }()
	native := newSettingsWindowNative()
	model, err := json.Marshal(settingsWindowModelFor(DefaultSettings(), settingsWindowEnv{HasConfig: true, LoginItemAvailable: true}))
	if err != nil {
		assert.Fail(t, fmt.Sprint(err))
		return
	}
	if err := native.Show(model); err != nil {
		assert.Fail(t, fmt.Sprint(err))
		return
	}
	defer native.Close()

	loop := settingsWindowKeyLoop()
	t.Logf("key view loop: %q", loop)
	if len(loop) == 0 {
		assert.Fail(t, "the settings window has no initial first responder or an empty key view loop")
		return
	}
	if loop[0] != "Left" {
		assert.Failf(t, "test failure", "first control = %q; want the first recorder of the Shortcuts tab", loop[0])
	}
	for _, want := range []string{"Right", "Top Left", "Maximize"} {
		assert.Truef(t, slices.Contains(loop, want), "key view loop %q lacks %q", loop, want)
	}
	for _, label := range loop {
		assert.Falsef(t, len(label) > 3 && label[:2] == "NS" && label != "NSScroller", "key view loop has an unlabeled %s", label)
	}

	const (
		flagShift   = 1 << 17
		flagControl = 1 << 18
		flagCommand = 1 << 20
		keyTab      = 48
		keyW        = 13
		keyEscape   = 53
	)
	if got := settingsWindowCurrentTitle(); got != "Shortcuts" {
		assert.Failf(t, "test failure", "title = %q", got)
		return
	}
	// A recording recorder takes the window's own keys: Command-W is recorded for
	// left-half instead of closing, and Escape then only cancels a new recording.
	assert.True(t, settingsWindowPressFocused(), "the focused control is not a button")
	assert.False(t, !settingsWindowSendKey(keyW, flagCommand, "w") || !settingsWindowVisible(), "Command-W while recording was not recorded")
	{
		change, ok := native.Take()
		assert.Falsef(t, !ok || change.ID != "shortcut:left-half" || change.Value != fmt.Sprintf("%d %d", keyW, flagCommand), "recorded change = %+v, %v", change, ok)
	}
	settingsWindowPressFocused()
	assert.True(t, settingsWindowSendKey(keyEscape, 0, "\x1b"), "Escape while recording was not taken")
	{
		change, ok := native.Take()
		assert.Falsef(t, ok, "Escape queued %+v", change)
	}
	if !settingsWindowSendKey(keyTab, flagControl, "\t") || settingsWindowCurrentTitle() != "Snap Areas" {
		assert.Failf(t, "test failure", "Control-Tab: title = %q; want Snap Areas", settingsWindowCurrentTitle())
	}
	if !settingsWindowSendKey(keyTab, flagControl, "\t") || settingsWindowCurrentTitle() != "Behavior" {
		assert.Failf(t, "test failure", "Control-Tab: title = %q; want Behavior", settingsWindowCurrentTitle())
	}
	checkLabels := func(tab string) {
		loop := settingsWindowKeyLoop()
		t.Logf("%s key view loop: %q", tab, loop)
		assert.GreaterOrEqualf(t, len(loop), 5, "%s: key view loop has %d controls", tab, len(loop))
		for _, label := range loop {
			assert.Falsef(t, (strings.HasPrefix(label, "NS") && label != "NSScroller") || strings.HasPrefix(label, "RG") || label == "", "%s: control without an accessibility label: %q", tab, label)
		}
	}
	checkLabels("Behavior")
	if !settingsWindowSendKey(keyTab, flagControl|flagShift, "\t") || settingsWindowCurrentTitle() != "Snap Areas" {
		assert.Failf(t, "test failure", "Control-Shift-Tab: title = %q; want Snap Areas", settingsWindowCurrentTitle())
	}
	if !settingsWindowSendKey(keyTab, flagControl|flagShift, "\t") || settingsWindowCurrentTitle() != "Shortcuts" {
		assert.Failf(t, "test failure", "Control-Shift-Tab: title = %q; want Shortcuts", settingsWindowCurrentTitle())
	}
	if !settingsWindowSendKey(keyTab, flagControl|flagShift, "\t") || settingsWindowCurrentTitle() != "App Settings" {
		assert.Failf(t, "test failure", "Control-Shift-Tab wraps: title = %q; want App Settings", settingsWindowCurrentTitle())
	}
	checkLabels("App Settings")
	assert.False(t, settingsWindowSendKey(keyW, 0, "w"), "a plain w was handled as a window key")
	if !settingsWindowVisible() {
		assert.Fail(t, "settings window is not visible")
		return
	}
	assert.False(t, !settingsWindowSendKey(keyW, flagCommand, "w") || settingsWindowVisible(), "Command-W did not close the settings window")
}

// recorder is the part of testing.T the check uses, as the check runs outside a test.
type recorder struct{ logs, fails []string }

func (r *recorder) Logf(format string, args ...any) {
	r.logs = append(r.logs, fmt.Sprintf(format, args...))
}
func (r *recorder) Errorf(format string, args ...any) {
	r.fails = append(r.fails, fmt.Sprintf(format, args...))
}
func (r *recorder) Error(args ...any)                 { r.fails = append(r.fails, fmt.Sprint(args...)) }
func (r *recorder) Fatal(args ...any)                 { r.Error(args...) }
func (r *recorder) Fatalf(format string, args ...any) { r.Errorf(format, args...) }
