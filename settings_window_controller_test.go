package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestMenuBarSettingsExportAndImport(t *testing.T) {
	settings := menuTestSettings()
	settings.GapSize = 9
	r, window := newSettingsRig(t, true, settings)
	exported := t.TempDir() + "/RectangleConfig.json"
	window.changes = []settingsWindowChange{{settingsIDExportRectangleConfig, exported}}
	if err := r.c.Poll(); err != nil {
		t.Fatal(err)
	}
	if r.reloads != 0 {
		t.Fatalf("export reloaded %d times", r.reloads)
	}
	data, err := os.ReadFile(exported)
	if err != nil || !strings.Contains(string(data), `"gapSize"`) {
		t.Fatalf("export: err=%v data=%.200s", err, data)
	}

	// Change the config, then import the export back over it.
	window.changes = []settingsWindowChange{{settingsIDGapSize, "30"}}
	if err := r.c.Poll(); err != nil || r.fileSettings(t).GapSize != 30 {
		t.Fatalf("gap change: err=%v", err)
	}
	window.changes = []settingsWindowChange{{settingsIDImportRectangleConfig, exported}}
	if err := r.c.Poll(); err != nil {
		t.Fatal(err)
	}
	if got := r.fileSettings(t).GapSize; got != 9 || r.reloads != 2 {
		t.Fatalf("after import gap=%v reloads=%d", got, r.reloads)
	}

	// A file that is not a Rectangle export leaves the config as it was.
	before, _ := os.ReadFile(r.path)
	bad := t.TempDir() + "/bad.json"
	if err := os.WriteFile(bad, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	window.changes = []settingsWindowChange{{settingsIDImportRectangleConfig, bad}}
	if err := r.c.Poll(); err == nil {
		t.Fatal("a broken import was accepted")
	}
	if after, _ := os.ReadFile(r.path); string(after) != string(before) || r.reloads != 2 {
		t.Fatal("a broken import changed the config or reloaded")
	}
}

func TestMenuBarSettingsExportWorksWithoutConfig(t *testing.T) {
	r, window := newSettingsRig(t, false, menuTestSettings())
	exported := t.TempDir() + "/RectangleConfig.json"
	window.changes = []settingsWindowChange{
		{settingsIDExportRectangleConfig, exported},
		{settingsIDImportRectangleConfig, exported},
	}
	if err := r.c.Poll(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(exported); err != nil {
		t.Fatalf("export without --config: %v", err)
	}
	if r.reloads != 0 || !slices.ContainsFunc(r.logs, func(s string) bool { return strings.Contains(s, "need --config") }) {
		t.Fatalf("import without --config: reloads=%d logs=%q", r.reloads, r.logs)
	}
}

func TestMenuBarSettingsTodoUnitUsesPrimaryDisplay(t *testing.T) {
	r, window := newSettingsRig(t, true, menuTestSettings())
	r.c.displays = func() ([]Display, int, error) {
		return []Display{{Visible: Rect{Width: 1000}}, {Visible: Rect{Width: 2000}}}, 1, nil
	}
	window.changes = []settingsWindowChange{{settingsIDTodoSidebarWidthUnit, "2"}}
	if err := r.c.Poll(); err != nil {
		t.Fatal(err)
	}
	if file := r.fileSettings(t); file.TodoSidebarWidthUnit != todoWidthPercent || file.TodoSidebarWidth != 20 {
		t.Fatalf("todo width=%v unit=%v", file.TodoSidebarWidth, file.TodoSidebarWidthUnit)
	}
}

func TestMenuBarSettingsItemFollowsIgnoreSeparator(t *testing.T) {
	entries := menuBarEntries(menuTestSettings())
	i := slices.IndexFunc(entries, func(e menuEntry) bool { return e.Tag == menuTagSettings })
	if i < 1 || entries[i-1].Tag != menuTagSeparatorIgnore || entries[i+1].Tag != menuTagLaunchAtLogin {
		t.Fatalf("Settings… is not between the Ignore separator and Launch at Login: %d", i)
	}
	if e := entries[i]; e.Kind != menuEntryItem || e.Title != "Settings…" || e.KeyEquivalent != "," || e.ModifierMask != nsEventModifierCommand {
		t.Fatalf("Settings… entry = %+v", e)
	}
}

func TestMenuBarSettingsClickShowsWindow(t *testing.T) {
	settings := menuTestSettings()
	settings.GapSize = 6
	r, window := newSettingsRig(t, true, settings)
	if err := r.click(menuTagSettings, ""); err != nil {
		t.Fatal(err)
	}
	if len(window.shows) != 1 {
		t.Fatalf("shows = %d", len(window.shows))
	}
	if got := settingsControlByID(t, window.last(t), settingsIDGapSize).Number; got != 6 {
		t.Fatalf("gap shown = %v", got)
	}
	// A second click brings the same window forward with the model again.
	if err := r.click(menuTagSettings, ""); err != nil || len(window.shows) != 2 {
		t.Fatalf("second click: err=%v shows=%d", err, len(window.shows))
	}
}

func TestMenuBarSettingsChangeWritesFileReloadsAndUpdates(t *testing.T) {
	r, window := newSettingsRig(t, true, menuTestSettings())
	window.changes = []settingsWindowChange{
		{settingsIDGapSize, "10"},
		{settingsIDSubsequentExecutionMode, "cycle-monitor"},
	}
	if err := r.c.Poll(); err != nil {
		t.Fatal(err)
	}
	file := r.fileSettings(t)
	if file.GapSize != 10 || file.SubsequentExecutionMode != SubsequentCycleMonitor || r.reloads != 2 {
		t.Fatalf("file gap=%v mode=%v reloads=%d", file.GapSize, file.SubsequentExecutionMode, r.reloads)
	}
	// The rig's reload updates the session, not the controller, so Sync shows the
	// reloaded settings as the listener's reload does.
	r.c.Sync(file)
	if got := settingsControlByID(t, window.last(t), settingsIDGapSize).Number; got != 10 {
		t.Fatalf("model gap after reload = %v", got)
	}
}

func TestMenuBarSettingsUnchangedValueDoesNotReload(t *testing.T) {
	r, window := newSettingsRig(t, true, menuTestSettings())
	window.changes = []settingsWindowChange{{settingsIDWindowSnapping, "true"}}
	if err := r.c.Poll(); err != nil || r.reloads != 0 || len(window.updates) == 0 {
		t.Fatalf("err=%v reloads=%d updates=%d", err, r.reloads, len(window.updates))
	}
}

func TestMenuBarSettingsInvalidChangeLeavesFileAndRefreshes(t *testing.T) {
	r, window := newSettingsRig(t, true, menuTestSettings())
	before, err := os.ReadFile(r.path)
	if err != nil {
		t.Fatal(err)
	}
	window.changes = []settingsWindowChange{{settingsIDGapSize, "500"}}
	if err := r.c.Poll(); err == nil {
		t.Fatal("an out-of-range gap was accepted")
	}
	after, _ := os.ReadFile(r.path)
	if string(after) != string(before) || r.reloads != 0 || len(window.updates) == 0 {
		t.Fatalf("file changed=%v reloads=%d updates=%d", string(after) != string(before), r.reloads, len(window.updates))
	}
}

func TestMenuBarSettingsRefusedWithoutConfig(t *testing.T) {
	r, window := newSettingsRig(t, false, menuTestSettings())
	window.changes = []settingsWindowChange{{settingsIDGapSize, "10"}}
	if err := r.c.Poll(); err != nil || r.reloads != 0 {
		t.Fatalf("err=%v reloads=%d", err, r.reloads)
	}
	if !slices.ContainsFunc(r.logs, func(s string) bool { return strings.Contains(s, "need --config") }) {
		t.Fatalf("logs = %q", r.logs)
	}
	if err := r.click(menuTagSettings, ""); err != nil {
		t.Fatal(err)
	}
	if model := window.last(t); model.Notice == "" {
		t.Fatal("the window shown without --config has no notice")
	}
}

func TestMenuBarSettingsHideIconKeepsWindowWorking(t *testing.T) {
	r, window := newSettingsRig(t, true, menuTestSettings())
	window.changes = []settingsWindowChange{{settingsIDHideMenubarIcon, "true"}}
	if err := r.c.Poll(); err != nil {
		t.Fatal(err)
	}
	file := r.fileSettings(t)
	r.c.Sync(file)
	if r.c.started || !file.HideMenubarIcon {
		t.Fatalf("item started=%v hide=%v", r.c.started, file.HideMenubarIcon)
	}
	if !settingsControlByID(t, window.last(t), settingsIDHideMenubarIcon).On {
		t.Fatal("the window does not show the hidden icon")
	}
	// With the item hidden the window's changes still apply.
	window.changes = []settingsWindowChange{{settingsIDHideMenubarIcon, "false"}}
	if err := r.c.Poll(); err != nil {
		t.Fatal(err)
	}
	file = r.fileSettings(t)
	r.c.Sync(file)
	if !r.c.started || file.HideMenubarIcon {
		t.Fatalf("after showing again: started=%v hide=%v", r.c.started, file.HideMenubarIcon)
	}
}

func TestMenuBarSettingsLaunchOnLoginUsesLoginItem(t *testing.T) {
	r, window := newSettingsRig(t, true, menuTestSettings())
	agent := attachLoginItem(t, r, menuTestSettings())
	window.changes = []settingsWindowChange{{settingsIDLaunchOnLogin, "true"}}
	if err := r.c.Poll(); err != nil {
		t.Fatal(err)
	}
	status, err := agent.Status()
	if err != nil || !status.Installed || !r.fileSettings(t).LaunchOnLogin {
		t.Fatalf("after on: status=%+v err=%v", status, err)
	}
	if !settingsControlByID(t, window.last(t), settingsIDLaunchOnLogin).On {
		t.Fatal("window does not show launch on login on")
	}
	// Setting the same value again keeps it on, unlike the menu's toggle.
	window.changes = []settingsWindowChange{{settingsIDLaunchOnLogin, "true"}}
	if err := r.c.Poll(); err != nil {
		t.Fatal(err)
	}
	if status, _ := agent.Status(); !status.Installed {
		t.Fatal("a repeated on removed the login item")
	}
	window.changes = []settingsWindowChange{{settingsIDLaunchOnLogin, "false"}}
	if err := r.c.Poll(); err != nil {
		t.Fatal(err)
	}
	if status, _ := agent.Status(); status.Installed || r.fileSettings(t).LaunchOnLogin {
		t.Fatal("off left the login item or the setting")
	}
}

func TestMenuBarSettingsFatalReloadStops(t *testing.T) {
	r, window := newSettingsRig(t, true, menuTestSettings())
	fatal := &fatalShortcutReloadError{err: errors.New("bindings lost")}
	r.c.reload = func() error { return fatal }
	window.changes = []settingsWindowChange{{settingsIDGapSize, "3"}, {settingsIDGapSize, "4"}}
	err := r.c.Poll()
	var got *fatalShortcutReloadError
	if !errors.As(err, &got) || len(window.changes) != 1 {
		t.Fatalf("err=%v remaining=%d", err, len(window.changes))
	}
}

func TestMenuBarCloseClosesSettingsWindow(t *testing.T) {
	r, window := newSettingsRig(t, true, menuTestSettings())
	r.c.Close()
	if window.closes != 1 || r.c.started {
		t.Fatalf("closes=%d started=%v", window.closes, r.c.started)
	}
}

func TestSettingsConfigDir(t *testing.T) {
	if got := settingsConfigDir(""); got != "" {
		t.Errorf("no config: %q", got)
	}
	if got := settingsConfigDir("/a/b/settings.json"); got != "/a/b" {
		t.Errorf("absolute: %q", got)
	}
	if got := settingsConfigDir("settings.json"); !filepath.IsAbs(got) {
		t.Errorf("relative: %q", got)
	}
}
