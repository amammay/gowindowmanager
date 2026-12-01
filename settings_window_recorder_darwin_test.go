//go:build darwin && cgo

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/amammay/gowindowmanager/internal/localize"

	"github.com/stretchr/testify/assert"
)

// TestSettingsWindowRecorder types chords into the shortcut recorders of the real
// settings window and follows them through Take, the controller and a temporary
// configuration file back to the window. The key and mouse events are built in this
// process and handed to the window object: nothing is posted to the system, no global
// shortcut is registered, and the window is ordered behind other windows without
// activating the test binary. It shows a window, so it runs only with
// GOWINDOWMANAGER_NATIVE_RECORDER=1.
func TestSettingsWindowRecorder(t *testing.T) {
	if os.Getenv("GOWINDOWMANAGER_NATIVE_RECORDER") != "1" {
		t.Skip("set GOWINDOWMANAGER_NATIVE_RECORDER=1 to type into the shortcut recorders")
	}
	for _, line := range settingsRecorderReport.logs {
		t.Log(line)
	}
	for _, failure := range settingsRecorderReport.fails {
		assert.Fail(t, failure)
	}
}

var settingsRecorderReport recorder

func init() {
	if os.Getenv("GOWINDOWMANAGER_NATIVE_RECORDER") == "1" {
		mainThreadChecks = append(mainThreadChecks, func() { checkSettingsRecorders(&settingsRecorderReport) })
	}
}

// takeSpy records every change the controller takes from the real window.
type takeSpy struct {
	settingsWindowNative
	taken []settingsWindowChange
}

func (s *takeSpy) Take() (settingsWindowChange, bool) {
	change, ok := s.settingsWindowNative.Take()
	if ok {
		s.taken = append(s.taken, change)
	}
	return change, ok
}

const (
	recKeyW             = 0x0D
	recKeyReturn        = 0x24
	recKeySpace         = 0x31
	recKeyDelete        = 0x33
	recKeyEscape        = 0x35
	recKeyForwardDelete = 0x75
	recKeyControl       = 0x3B
	recKeyOption        = 0x3A

	recFlagCapsLock   = 1 << 16
	recFlagNumericPad = 1 << 21
	recFlagFunction   = 1 << 23
)

func checkSettingsRecorders(t *recorder) {
	dir, err := os.MkdirTemp("", "gowindowmanager-recorder")
	if err != nil {
		assert.Fail(t, fmt.Sprint(err))
		return
	}
	defer os.RemoveAll(dir)
	home, hadHome := os.LookupEnv("HOME")
	os.Setenv("HOME", dir)
	defer func() {
		if hadHome {
			os.Setenv("HOME", home)
		} else {
			os.Unsetenv("HOME")
		}
	}()
	previousLanguage := localize.Language()
	localize.SetLanguage("")
	defer localize.SetLanguage(previousLanguage)

	settings := DefaultSettings()
	settings.Todo = true // shows the Todo recorders on the Behavior tab
	path := filepath.Join(dir, "settings.json")
	if err := WriteSettingsFile(path, settings); err != nil {
		assert.Fail(t, fmt.Sprint(err))
		return
	}
	loaded, err := loadListenerConfig(path)
	if err != nil {
		assert.Fail(t, fmt.Sprint(err))
		return
	}

	window := &takeSpy{settingsWindowNative: newSettingsWindowNative()}
	reloads := 0
	c := &menuBarController{native: &fakeMenuBar{}, session: newActionSession(loaded), settingsWindow: window, configPath: path}
	c.logf = t.Logf
	c.reload = func() error {
		reloads++
		next, err := loadListenerConfig(path)
		if err != nil {
			return err
		}
		c.settings = next
		return nil
	}
	c.settings = loaded

	settingsWindowSetQuiet(true)
	defer settingsWindowSetQuiet(false)
	if err := window.Show(c.settingsModel()); err != nil {
		assert.Fail(t, fmt.Sprint(err))
		return
	}
	defer window.Close()

	const (
		row        = "shortcut:first-third"
		otherRow   = "shortcut:last-third"
		todoRow    = "appShortcut:toggleTodo"
		cycleRow   = "shortcut:cycle-stacked-windows"
		placeholds = "Record Shortcut"
		prompt     = "Type Shortcut"
	)
	ctrlOpt := uint(testCtrlOpt)

	expectRow := func(step, id, title, note string, recording bool) {
		gotTitle, gotNote, gotRecording, ok := settingsWindowRow(id)
		assert.Falsef(t, !ok || gotTitle != title || gotNote != note || gotRecording != recording, "%s: %s title %q note %q recording %v (found %v); want %q, %q, %v", step, id, gotTitle, gotNote, gotRecording, ok, title, note, recording)
	}
	idle := func(step, id string) {
		{
			_, _, recording, ok := settingsWindowRow(id)
			assert.Falsef(t, !ok || recording, "%s: %s still records (found %v)", step, id, ok)
		}
	}
	start := func(step, id string) {
		assert.Truef(t, settingsWindowClick(id), "%s: could not click %s", step, id)
		{
			title, _, recording, _ := settingsWindowRow(id)
			assert.Falsef(t, !recording || title != prompt, "%s: after a click %s title %q recording %v; want recording with %q", step, id, title, recording, prompt)
		}
	}
	key := func(code int, flags uint, chars string) int {
		return settingsWindowDeliverKey(true, code, flags, chars, false)
	}
	flagsChanged := func(code int, flags uint) { settingsWindowDeliverKey(false, code, flags, "", false) }
	// poll runs the controller once and compares what it took from the window.
	poll := func(step string, want ...settingsWindowChange) error {
		window.taken = nil
		err := c.pollSettings()
		if len(window.taken) != len(want) {
			assert.Failf(t, "test failure", "%s: took %+v; want %+v", step, window.taken, want)
			return err
		}
		for i := range want {
			if window.taken[i] != want[i] {
				assert.Failf(t, "test failure", "%s: took %+v; want %+v", step, window.taken[i], want[i])
			}
		}
		return err
	}
	nothing := func(step string) {
		before := reloads
		{
			err := poll(step)
			assert.Falsef(t, err != nil || reloads != before, "%s: err %v, reloads %d to %d", step, err, before, reloads)
		}
	}
	chordOf := func(id string) *Shortcut {
		file, err := loadListenerConfig(path)
		if err != nil {
			assert.Fail(t, fmt.Sprint(err))
			return nil
		}
		switch id {
		case todoRow:
			return file.TodoToggleShortcut
		}
		entries := singleActionShortcuts(file.Shortcuts, id[len(settingsShortcutPrefix):])
		if len(entries) == 0 {
			return nil
		}
		return &entries[0]
	}
	// record starts id, types the chord, and expects it to reach the file and the row.
	record := func(step, id string, code int, flags uint, chars, keyName string, mods ...string) {
		start(step, id)
		key(code, flags, chars)
		idle(step, id)
		value := recorded(code, int(flags&(testFlagShift|testCtrlOpt|testFlagCommand)))
		before := reloads
		{
			err := poll(step, settingsWindowChange{id, value})
			assert.Falsef(t, err != nil || reloads != before+1, "%s: err %v, reloads %d to %d", step, err, before, reloads)
		}
		{
			gotKey, gotMods, err := parseRecordedChord(value)
			assert.Falsef(t, err != nil || shortcutChord(gotKey, gotMods) != shortcutChord(keyName, mods), "%s: %q parses to %s %v %v; want %s %v", step, value, gotKey, gotMods, err, keyName, mods)
		}
		{
			got := chordOf(id)
			assert.Falsef(t, got == nil || shortcutChord(got.Key, got.Modifiers) != shortcutChord(keyName, mods), "%s: file binds %s to %+v; want %s %v", step, id, got, keyName, mods)
		}
		display := shortcutDisplay(keyName, mods)
		expectRow(step, id, display, "", false)
		t.Logf("%s: %s recorded %q as %s", step, id, value, display)
	}
	// refuse types a chord Go refuses: the file and the row keep what they had.
	refuse := func(step, id string, code int, flags uint, chars, note string) {
		title, _, _, _ := settingsWindowRow(id)
		before, _ := os.ReadFile(path)
		count := reloads
		start(step, id)
		key(code, flags, chars)
		idle(step, id)
		err := poll(step, settingsWindowChange{id, recorded(code, int(flags))})
		var refused *settingsShortcutError
		assert.Falsef(t, !errors.As(err, &refused) || refused.message != note, "%s: err %v; want %q", step, err, note)
		{
			after, _ := os.ReadFile(path)
			assert.Falsef(t, string(after) != string(before) || reloads != count, "%s: a refused chord changed the file or reloaded", step)
		}
		expectRow(step, id, title, note, false)
		t.Logf("%s: %s refused with %q", step, id, note)
	}
	usedBy := func(title string) string {
		return localize.Format(localize.Text("This shortcut is already used by %@."), localize.Text(title))
	}

	assert.False(t, settingsWindowAppActive(), "showing the window activated the test process")
	expectRow("initial", row, placeholds, "", false)
	nothing("initial")

	// A modifier on its own is shown while held and records nothing.
	start("modifiers", row)
	flagsChanged(recKeyControl, testFlagControl)
	expectRow("Control held", row, "⌃", "", true)
	flagsChanged(recKeyOption, ctrlOpt)
	expectRow("Control and Option held", row, "⌃⌥", "", true)
	flagsChanged(recKeyOption, testFlagControl)
	flagsChanged(recKeyControl, 0)
	expectRow("modifiers released", row, prompt, "", true)
	nothing("modifier-only press")

	// Escape cancels an unbound row's recording.
	key(recKeyEscape, 0, "\x1b")
	expectRow("Escape on an unbound row", row, placeholds, "", false)
	nothing("Escape on an unbound row")
	// A key after that is not recorded.
	key(testKeyF, ctrlOpt, "f")
	nothing("key while idle")

	record("Control-Option chord", row, testKeyF, ctrlOpt, "f", "F", "Control", "Option")
	// Escape keeps a bound row's chord, with Caps Lock on too.
	start("Escape", row)
	key(recKeyEscape, recFlagCapsLock, "\x1b")
	expectRow("Escape on a bound row", row, "⌃⌥F", "", false)
	nothing("Escape on a bound row")

	// Typing the row's own chord again changes nothing.
	start("same chord", row)
	key(testKeyF, ctrlOpt, "f")
	before := reloads
	{
		err := poll("same chord", settingsWindowChange{row, recorded(testKeyF, testCtrlOpt)})
		assert.Falsef(t, err != nil || reloads != before, "same chord: err %v, reloads %d to %d", err, before, reloads)
	}
	expectRow("same chord", row, "⌃⌥F", "", false)

	// Option alone takes the keyDown: path; Command takes the key-equivalent path,
	// including the window's own Command-W. Flags outside the four are dropped.
	record("Option chord", row, testKeyF, testFlagOption, "ƒ", "F", "Option")
	record("Command-W", row, recKeyW, testFlagCommand, "w", "W", "Command")
	assert.True(t, settingsWindowVisible(), "Command-W while recording closed the window")
	record("arrow with function flags", row, testKeyLeft, testCtrlOpt|testFlagCommand|recFlagNumericPad|recFlagFunction|recFlagCapsLock, "", "Left", "Control", "Option", "Command")
	record("function key", row, testKeyF20, testFlagShift|recFlagFunction, "", "F20", "Shift")
	record("Control-Tab", row, 0x30, testFlagControl, "\t", "Tab", "Control")
	{
		got := settingsWindowCurrentTitle()
		assert.Equalf(t, string("Shortcuts"), got, "Control-Tab while recording switched to %q", got)
	}
	record("Control-Option-Delete", row, recKeyDelete, ctrlOpt, "\x7f", "Delete", "Control", "Option")
	record("Control-Escape", row, recKeyEscape, testFlagControl, "\x1b", "Escape", "Control")

	// Delete and Forward Delete alone clear the row.
	for _, del := range []struct {
		name  string
		code  int
		flags uint
		chars string
	}{{"Delete", recKeyDelete, 0, "\x7f"}, {"Forward Delete", recKeyForwardDelete, recFlagFunction, ""}} {
		if chordOf(row) == nil {
			record("rebind before "+del.name, row, testKeyF, ctrlOpt, "f", "F", "Control", "Option")
		}
		start(del.name, row)
		key(del.code, del.flags, del.chars)
		idle(del.name, row)
		count := reloads
		{
			err := poll(del.name, settingsWindowChange{row, ""})
			assert.Falsef(t, err != nil || reloads != count+1, "%s: err %v, reloads %d to %d", del.name, err, count, reloads)
		}
		{
			got := chordOf(row)
			assert.Nilf(t, got, "%s: file still binds %+v", del.name, got)
		}
		expectRow(del.name, row, placeholds, "", false)
	}

	// Chords already taken.
	refuse("another action's chord", row, testKeyLeft, ctrlOpt, "", usedBy("Left"))
	refuse("Toggle Todo's chord", row, testKeyB, ctrlOpt, "b", usedBy("Toggle Todo"))
	refuse("no modifier", row, testKeyF, 0, "f", localize.Text("A shortcut needs a modifier key unless Remove keyboard shortcut restrictions is on."))
	record("after a refusal", row, testKeyF, ctrlOpt, "f", "F", "Control", "Option")
	refuse("taken over a bound row", otherRow, testKeyF, ctrlOpt, "f", usedBy("First Third"))

	// The Behavior tab's recorders.
	refuse("Todo recorder, action's chord", todoRow, testKeyLeft, ctrlOpt, "", usedBy("Left"))
	{
		got := settingsWindowCurrentTitle()
		assert.Equalf(t, string("Behavior"), got, "title = %q; want Behavior", got)
	}
	record("Todo recorder", todoRow, testKeyF20, ctrlOpt|testFlagShift|testFlagCommand, "", "F20", "Control", "Option", "Shift", "Command")
	refuse("cycle recorder, Todo's chord", cycleRow, testKeyF20, ctrlOpt|testFlagShift|testFlagCommand, "", usedBy("Toggle Todo"))
	start("clear Todo", todoRow)
	key(recKeyDelete, 0, "\x7f")
	if err := poll("clear Todo", settingsWindowChange{todoRow, ""}); err != nil || chordOf(todoRow) != nil {
		assert.Failf(t, "test failure", "clear Todo: err %v, file %+v", err, chordOf(todoRow))
	}
	expectRow("clear Todo", todoRow, placeholds, "", false)

	// Space and Return start recording from the keyboard, and their auto-repeat is
	// not the recorded chord.
	for _, starter := range []struct {
		name, chars string
		code        int
	}{{"Space", " ", recKeySpace}, {"Return", "\r", recKeyReturn}} {
		step := starter.name + " starts"
		start(step, otherRow)
		key(recKeyEscape, 0, "\x1b")
		key(starter.code, 0, starter.chars)
		recording := func(step string) {
			{
				title, _, recording, _ := settingsWindowRow(otherRow)
				assert.Falsef(t, !recording || title != prompt, "%s: title %q recording %v; want recording with %q", step, title, recording, prompt)
			}
		}
		recording(step)
		settingsWindowDeliverKey(true, starter.code, 0, starter.chars, true)
		recording(step + ", held")
		nothing(step + ", held")
		key(recKeyEscape, 0, "\x1b")
		settingsWindowDeliverKey(true, starter.code, 0, starter.chars, true)
		idle(step+", repeat while idle", otherRow)
		nothing(step)
	}

	// Recording stops without a change on a second click, a click on another
	// recorder or on the background, and when the window stops being key or closes.
	start("second click", row)
	assert.True(t, settingsWindowClick(row), "second click missed")
	idle("second click", row)
	start("first recorder", row)
	start("other recorder", otherRow)
	idle("other recorder", row)
	assert.True(t, settingsWindowClick(""), "the background click hit a control")
	idle("background click", otherRow)
	key(testKeyF20, ctrlOpt, "")
	nothing("after a background click")
	start("resign key", row)
	settingsWindowResignKey()
	idle("resign key", row)
	key(testKeyF20, ctrlOpt, "")
	nothing("after resigning key")
	start("close", row)
	window.Close()
	idle("close", row)
	nothing("close")

	assert.False(t, settingsWindowAppActive(), "the test process became active")
}
