package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMenuBarSettingsExportAndImport(t *testing.T) {
	settings := menuTestSettings()
	settings.GapSize = 9
	r, window := newSettingsRig(t, true, settings)
	exported := t.TempDir() + "/RectangleConfig.json"
	window.changes = []settingsWindowChange{{settingsIDExportRectangleConfig, exported}}
	{
		err := r.c.Poll()
		require.NoError(t, err)
	}
	if r.reloads != 0 {
		require.FailNowf(t, "test failure", "export reloaded %d times", r.reloads)
	}
	data, err := os.ReadFile(exported)
	require.Falsef(t, err != nil || !strings.Contains(string(data), `"gapSize"`), "export: err=%v data=%.200s", err, data)

	// Change the config, then import the export back over it.
	window.changes = []settingsWindowChange{{settingsIDGapSize, "30"}}
	{
		err := r.c.Poll()
		require.Falsef(t, err != nil || r.fileSettings(t).GapSize != 30, "gap change: err=%v", err)
	}
	window.changes = []settingsWindowChange{{settingsIDImportRectangleConfig, exported}}
	{
		err := r.c.Poll()
		require.NoError(t, err)
	}
	if got := r.fileSettings(t).GapSize; got != 9 || r.reloads != 2 {
		require.FailNowf(t, "test failure", "after import gap=%v reloads=%d", got, r.reloads)
	}

	// A file that is not a Rectangle export leaves the config as it was.
	before, _ := os.ReadFile(r.path)
	bad := t.TempDir() + "/bad.json"
	{
		err := os.WriteFile(bad, []byte("not json"), 0o600)
		require.NoError(t, err)
	}
	window.changes = []settingsWindowChange{{settingsIDImportRectangleConfig, bad}}
	{
		err := r.c.Poll()
		require.Error(t, err, "a broken import was accepted")
	}
	{
		after, _ := os.ReadFile(r.path)
		require.False(t, string(after) != string(before) || r.reloads != 2, "a broken import changed the config or reloaded")
	}
}

func TestMenuBarSettingsExportWorksWithoutConfig(t *testing.T) {
	r, window := newSettingsRig(t, false, menuTestSettings())
	exported := t.TempDir() + "/RectangleConfig.json"
	window.changes = []settingsWindowChange{
		{settingsIDExportRectangleConfig, exported},
		{settingsIDImportRectangleConfig, exported},
	}
	{
		err := r.c.Poll()
		require.NoError(t, err)
	}
	{
		_, err := os.Stat(exported)
		require.NoErrorf(t, err, "export without --config: %v", err)
	}
	if r.reloads != 0 || !slices.ContainsFunc(r.logs, func(s string) bool { return strings.Contains(s, "need --config") }) {
		require.FailNowf(t, "test failure", "import without --config: reloads=%d logs=%q", r.reloads, r.logs)
	}
}

func TestMenuBarSettingsTodoUnitUsesPrimaryDisplay(t *testing.T) {
	r, window := newSettingsRig(t, true, menuTestSettings())
	r.c.displays = func() ([]Display, int, error) {
		return []Display{{Visible: Rect{Width: 1000}}, {Visible: Rect{Width: 2000}}}, 1, nil
	}
	window.changes = []settingsWindowChange{{settingsIDTodoSidebarWidthUnit, "2"}}
	{
		err := r.c.Poll()
		require.NoError(t, err)
	}
	{
		file := r.fileSettings(t)
		require.Falsef(t, file.TodoSidebarWidthUnit != todoWidthPercent || file.TodoSidebarWidth != 20, "todo width=%v unit=%v", file.TodoSidebarWidth, file.TodoSidebarWidthUnit)
	}
}

func TestMenuBarSettingsItemFollowsIgnoreSeparator(t *testing.T) {
	entries := menuBarEntries(menuTestSettings())
	i := slices.IndexFunc(entries, func(e menuEntry) bool { return e.Tag == menuTagSettings })
	require.Falsef(t, i < 1 || entries[i-1].Tag != menuTagSeparatorIgnore || entries[i+1].Tag != menuTagLaunchAtLogin, "Settings… is not between the Ignore separator and Launch at Login: %d", i)
	{
		e := entries[i]
		require.Falsef(t, e.Kind != menuEntryItem || e.Title != "Settings…" || e.KeyEquivalent != "," || e.ModifierMask != nsEventModifierCommand, "Settings… entry = %+v", e)
	}
}

func TestMenuBarSettingsClickShowsWindow(t *testing.T) {
	settings := menuTestSettings()
	settings.GapSize = 6
	r, window := newSettingsRig(t, true, settings)
	{
		err := r.click(menuTagSettings, "")
		require.NoError(t, err)
	}
	if len(window.shows) != 1 {
		require.FailNowf(t, "test failure", "shows = %d", len(window.shows))
	}
	{
		got := settingsControlByID(t, window.last(t), settingsIDGapSize).Number
		require.Equalf(t, float64(6), got, "gap shown = %v", got)
	}
	// A second click brings the same window forward with the model again.
	if err := r.click(menuTagSettings, ""); err != nil || len(window.shows) != 2 {
		require.FailNowf(t, "test failure", "second click: err=%v shows=%d", err, len(window.shows))
	}
}

func TestMenuBarSettingsChangeWritesFileReloadsAndUpdates(t *testing.T) {
	r, window := newSettingsRig(t, true, menuTestSettings())
	window.changes = []settingsWindowChange{
		{settingsIDGapSize, "10"},
		{settingsIDSubsequentExecutionMode, "cycle-monitor"},
	}
	{
		err := r.c.Poll()
		require.NoError(t, err)
	}
	file := r.fileSettings(t)
	if file.GapSize != 10 || file.SubsequentExecutionMode != SubsequentCycleMonitor || r.reloads != 2 {
		require.FailNowf(t, "test failure", "file gap=%v mode=%v reloads=%d", file.GapSize, file.SubsequentExecutionMode, r.reloads)
	}
	// The rig's reload updates the session, not the controller, so Sync shows the
	// reloaded settings as the listener's reload does.
	r.c.Sync(file)
	{
		got := settingsControlByID(t, window.last(t), settingsIDGapSize).Number
		require.Equalf(t, float64(10), got, "model gap after reload = %v", got)
	}
}

func TestMenuBarSettingsUnchangedValueDoesNotReload(t *testing.T) {
	r, window := newSettingsRig(t, true, menuTestSettings())
	window.changes = []settingsWindowChange{{settingsIDWindowSnapping, "true"}}
	if err := r.c.Poll(); err != nil || r.reloads != 0 || len(window.updates) == 0 {
		require.FailNowf(t, "test failure", "err=%v reloads=%d updates=%d", err, r.reloads, len(window.updates))
	}
}

func TestMenuBarSettingsInvalidChangeLeavesFileAndRefreshes(t *testing.T) {
	r, window := newSettingsRig(t, true, menuTestSettings())
	before, err := os.ReadFile(r.path)
	require.NoError(t, err)
	window.changes = []settingsWindowChange{{settingsIDGapSize, "500"}}
	{
		err := r.c.Poll()
		require.Error(t, err, "an out-of-range gap was accepted")
	}
	after, _ := os.ReadFile(r.path)
	if string(after) != string(before) || r.reloads != 0 || len(window.updates) == 0 {
		require.FailNowf(t, "test failure", "file changed=%v reloads=%d updates=%d", string(after) != string(before), r.reloads, len(window.updates))
	}
}

func TestMenuBarSettingsRefusedWithoutConfig(t *testing.T) {
	r, window := newSettingsRig(t, false, menuTestSettings())
	window.changes = []settingsWindowChange{{settingsIDGapSize, "10"}}
	if err := r.c.Poll(); err != nil || r.reloads != 0 {
		require.FailNowf(t, "test failure", "err=%v reloads=%d", err, r.reloads)
	}
	if !slices.ContainsFunc(r.logs, func(s string) bool { return strings.Contains(s, "need --config") }) {
		require.FailNowf(t, "test failure", "logs = %q", r.logs)
	}
	{
		err := r.click(menuTagSettings, "")
		require.NoError(t, err)
	}
	{
		model := window.last(t)
		require.NotEqual(t, string(""), model.Notice, "the window shown without --config has no notice")
	}
}

func TestMenuBarSettingsHideIconKeepsWindowWorking(t *testing.T) {
	r, window := newSettingsRig(t, true, menuTestSettings())
	window.changes = []settingsWindowChange{{settingsIDHideMenubarIcon, "true"}}
	{
		err := r.c.Poll()
		require.NoError(t, err)
	}
	file := r.fileSettings(t)
	r.c.Sync(file)
	if r.c.started || !file.HideMenubarIcon {
		require.FailNowf(t, "test failure", "item started=%v hide=%v", r.c.started, file.HideMenubarIcon)
	}
	require.True(t, settingsControlByID(t, window.last(t), settingsIDHideMenubarIcon).On, "the window does not show the hidden icon")
	// With the item hidden the window's changes still apply.
	window.changes = []settingsWindowChange{{settingsIDHideMenubarIcon, "false"}}
	{
		err := r.c.Poll()
		require.NoError(t, err)
	}
	file = r.fileSettings(t)
	r.c.Sync(file)
	if !r.c.started || file.HideMenubarIcon {
		require.FailNowf(t, "test failure", "after showing again: started=%v hide=%v", r.c.started, file.HideMenubarIcon)
	}
}

func TestMenuBarSettingsLaunchOnLoginUsesLoginItem(t *testing.T) {
	r, window := newSettingsRig(t, true, menuTestSettings())
	agent := attachLoginItem(t, r, menuTestSettings())
	window.changes = []settingsWindowChange{{settingsIDLaunchOnLogin, "true"}}
	{
		err := r.c.Poll()
		require.NoError(t, err)
	}
	status, err := agent.Status()
	require.Falsef(t, err != nil || !status.Installed || !r.fileSettings(t).LaunchOnLogin, "after on: status=%+v err=%v", status, err)
	require.True(t, settingsControlByID(t, window.last(t), settingsIDLaunchOnLogin).On, "window does not show launch on login on")
	// Setting the same value again keeps it on, unlike the menu's toggle.
	window.changes = []settingsWindowChange{{settingsIDLaunchOnLogin, "true"}}
	{
		err := r.c.Poll()
		require.NoError(t, err)
	}
	{
		status, _ := agent.Status()
		require.True(t, status.Installed, "a repeated on removed the login item")
	}
	window.changes = []settingsWindowChange{{settingsIDLaunchOnLogin, "false"}}
	{
		err := r.c.Poll()
		require.NoError(t, err)
	}
	{
		status, _ := agent.Status()
		require.False(t, status.Installed || r.fileSettings(t).LaunchOnLogin, "off left the login item or the setting")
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
		require.FailNowf(t, "test failure", "err=%v remaining=%d", err, len(window.changes))
	}
}

func TestMenuBarCloseClosesSettingsWindow(t *testing.T) {
	r, window := newSettingsRig(t, true, menuTestSettings())
	r.c.Close()
	if window.closes != 1 || r.c.started {
		require.FailNowf(t, "test failure", "closes=%d started=%v", window.closes, r.c.started)
	}
}

func TestSettingsConfigDir(t *testing.T) {
	{
		got := settingsConfigDir("")
		assert.Equalf(t, string(""), got, "no config: %q", got)
	}
	{
		got := settingsConfigDir("/a/b/settings.json")
		assert.Equalf(t, string("/a/b"), got, "absolute: %q", got)
	}
	{
		got := settingsConfigDir("settings.json")
		assert.Truef(t, filepath.IsAbs(got), "relative: %q", got)
	}
}
