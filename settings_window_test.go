package main

import (
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
)

// fakeSettingsWindow records what the controller shows and queues the changes a
// test makes.
type fakeSettingsWindow struct {
	shows   [][]byte
	updates [][]byte
	changes []settingsWindowChange
	closes  int
	showErr error
}

func (f *fakeSettingsWindow) Show(model []byte) error {
	f.shows = append(f.shows, model)
	return f.showErr
}
func (f *fakeSettingsWindow) Update(model []byte) { f.updates = append(f.updates, model) }
func (f *fakeSettingsWindow) Take() (settingsWindowChange, bool) {
	if len(f.changes) == 0 {
		return settingsWindowChange{}, false
	}
	change := f.changes[0]
	f.changes = f.changes[1:]
	return change, true
}
func (f *fakeSettingsWindow) Close() { f.closes++ }

// last decodes the model the window shows now.
func (f *fakeSettingsWindow) last(t *testing.T) settingsWindowModel {
	t.Helper()
	var data []byte
	switch {
	case len(f.updates) > 0:
		data = f.updates[len(f.updates)-1]
	case len(f.shows) > 0:
		data = f.shows[len(f.shows)-1]
	default:
		t.Fatal("the window was never shown")
	}
	var model settingsWindowModel
	if err := json.Unmarshal(data, &model); err != nil {
		t.Fatal(err)
	}
	return model
}

func settingsControlByID(t *testing.T, model settingsWindowModel, id string) settingsControl {
	t.Helper()
	for _, tab := range model.Tabs {
		for _, c := range tab.Controls {
			if c.ID == id {
				return c
			}
		}
	}
	t.Fatalf("no control %q in the model", id)
	return settingsControl{}
}

func allSettingsControls(model settingsWindowModel) []settingsControl {
	var out []settingsControl
	for _, tab := range model.Tabs {
		out = append(out, tab.Controls...)
	}
	return out
}

func newSettingsRig(t *testing.T, configured bool, settings SettingsSnapshot) (*menuRig, *fakeSettingsWindow) {
	t.Helper()
	r := newMenuRig(t, configured, settings)
	window := &fakeSettingsWindow{}
	r.c.settingsWindow = window
	return r, window
}

func TestSettingsWindowModelTabsFollowUpstream(t *testing.T) {
	withDisplayLanguage(t, "")
	model := settingsWindowModelFor(DefaultSettings(), settingsWindowEnv{HasConfig: true, LoginItemAvailable: true})
	var tabs []string
	for _, tab := range model.Tabs {
		tabs = append(tabs, tab.Title)
	}
	if want := []string{"Snap Areas", "Behavior", "App Settings"}; !slices.Equal(tabs, want) {
		t.Fatalf("tabs = %q; want %q", tabs, want)
	}
	if model.Notice != "" {
		t.Fatalf("notice with a config file = %q", model.Notice)
	}
	for _, c := range allSettingsControls(model) {
		if !c.Enabled {
			t.Errorf("control %s disabled with a config file and a login item", c.ID)
		}
	}
	if got := settingsControlByID(t, model, settingsIDShowAdditionalSizesInMenu).Title; got != "Show Extra shortcuts in menu" {
		t.Errorf("extra shortcuts title = %q", got)
	}
}

func TestSettingsWindowModelMapsValues(t *testing.T) {
	settings := DefaultSettings()
	settings.WindowSnapping = false
	settings.SubsequentExecutionMode = SubsequentAcrossAndResize
	settings.GapSize = 12
	settings.ShowAdditionalSizesInMenu = true
	settings.HideMenubarIcon = true
	model := settingsWindowModelFor(settings, settingsWindowEnv{HasConfig: true, LoginItemAvailable: true, LaunchAtLogin: true})

	if c := settingsControlByID(t, model, settingsIDWindowSnapping); c.Kind != settingsControlToggle || c.On {
		t.Errorf("windowSnapping = %+v", c)
	}
	mode := settingsControlByID(t, model, settingsIDSubsequentExecutionMode)
	if mode.Kind != settingsControlPopup || mode.Selected != string(SubsequentAcrossAndResize) || len(mode.Options) != 7 {
		t.Errorf("subsequentExecutionMode = %+v", mode)
	}
	// Upstream's ordered list.
	var values []string
	for _, o := range mode.Options {
		values = append(values, o.Value)
	}
	if want := []string{"none", "cycle-monitor", "resize", "across-monitor", "across-and-resize", "resize-and-cycle-quadrants", "switch-sides"}; !slices.Equal(values, want) {
		t.Errorf("mode order = %q; want %q", values, want)
	}
	if c := settingsControlByID(t, model, settingsIDGapSize); c.Kind != settingsControlSlider || c.Number != 12 || c.Min != 0 || c.Max != 100 {
		t.Errorf("gapSize = %+v", c)
	}
	if c := settingsControlByID(t, model, settingsIDShowAdditionalSizesInMenu); !c.On {
		t.Errorf("showAdditionalSizesInMenu = %+v", c)
	}
	if c := settingsControlByID(t, model, settingsIDLaunchOnLogin); !c.On {
		t.Errorf("launchOnLogin = %+v", c)
	}
	hide := settingsControlByID(t, model, settingsIDHideMenubarIcon)
	if !hide.On || !strings.Contains(hide.Note, "rectanglego") {
		t.Errorf("hideMenubarIcon = %+v", hide)
	}
	preset := settingsControlByID(t, model, settingsIDShortcutPreset)
	if preset.Selected != shortcutPresetGo || preset.Confirm != nil || slices.ContainsFunc(preset.Options, func(o settingsOption) bool { return o.Value == settingsPresetCustom }) {
		t.Errorf("default preset = %+v", preset)
	}
}

func TestSettingsWindowModelWithoutConfigDisablesEverything(t *testing.T) {
	model := settingsWindowModelFor(DefaultSettings(), settingsWindowEnv{HasConfig: false, LoginItemAvailable: true})
	if !strings.Contains(model.Notice, "--config") {
		t.Fatalf("notice = %q", model.Notice)
	}
	for _, c := range allSettingsControls(model) {
		if c.Enabled {
			t.Errorf("control %s enabled without a config file", c.ID)
		}
	}
}

func TestSettingsWindowModelWithoutLoginItemDisablesLaunchOnly(t *testing.T) {
	model := settingsWindowModelFor(DefaultSettings(), settingsWindowEnv{HasConfig: true})
	launch := settingsControlByID(t, model, settingsIDLaunchOnLogin)
	if launch.Enabled || launch.Note == "" {
		t.Fatalf("launchOnLogin without a login item = %+v", launch)
	}
	if !settingsControlByID(t, model, settingsIDHideMenubarIcon).Enabled {
		t.Fatal("hideMenubarIcon disabled without a login item")
	}
}

func TestSettingsWindowModelCustomShortcutsAskBeforeReplacing(t *testing.T) {
	settings := DefaultSettings()
	settings.Shortcuts = []Shortcut{{Key: "F20", Modifiers: []string{"Control", "Option", "Shift", "Command"}, Action: "left-half"}}
	preset := settingsControlByID(t, settingsWindowModelFor(settings, settingsWindowEnv{HasConfig: true}), settingsIDShortcutPreset)
	if preset.Selected != settingsPresetCustom || preset.Confirm == nil {
		t.Fatalf("custom preset = %+v", preset)
	}
	i := slices.IndexFunc(preset.Options, func(o settingsOption) bool { return o.Value == settingsPresetCustom })
	if i < 0 || !preset.Options[i].Disabled {
		t.Fatalf("custom option missing or choosable: %+v", preset.Options)
	}

	spectacle := DefaultSettings()
	spectacle.ShortcutPreset = shortcutPresetSpectacle
	spectacle.Shortcuts, _ = shortcutPresetShortcuts(shortcutPresetSpectacle)
	if got := settingsControlByID(t, settingsWindowModelFor(spectacle, settingsWindowEnv{HasConfig: true}), settingsIDShortcutPreset); got.Selected != shortcutPresetSpectacle || got.Confirm != nil {
		t.Fatalf("spectacle preset = %+v", got)
	}
}

func TestSettingsWindowModelKeepsUnknownModeVisible(t *testing.T) {
	settings := DefaultSettings()
	settings.SubsequentExecutionMode = "future-mode"
	mode := settingsControlByID(t, settingsWindowModelFor(settings, settingsWindowEnv{HasConfig: true}), settingsIDSubsequentExecutionMode)
	last := mode.Options[len(mode.Options)-1]
	if mode.Selected != "future-mode" || last.Value != "future-mode" || !last.Disabled {
		t.Fatalf("unknown mode = %+v", mode)
	}
}

func TestSettingsWindowModelLocalized(t *testing.T) {
	withDisplayLanguage(t, "de")
	model := settingsWindowModelFor(DefaultSettings(), settingsWindowEnv{HasConfig: true})
	if got := settingsControlByID(t, model, settingsIDLaunchOnLogin).Title; got == "Launch on login" {
		t.Fatalf("launch on login is not translated in German: %q", got)
	}
	if got := settingsWindowTitle(); got == "Settings…" {
		t.Fatalf("Settings… is not translated in German: %q", got)
	}
}

func TestApplySettingsWindowChange(t *testing.T) {
	cases := []struct {
		change  settingsWindowChange
		changed bool
		check   func(SettingsSnapshot) bool
	}{
		{settingsWindowChange{settingsIDWindowSnapping, "false"}, true, func(s SettingsSnapshot) bool { return !s.WindowSnapping }},
		{settingsWindowChange{settingsIDWindowSnapping, "true"}, false, func(s SettingsSnapshot) bool { return s.WindowSnapping }},
		{settingsWindowChange{settingsIDShowAdditionalSizesInMenu, "true"}, true, func(s SettingsSnapshot) bool { return s.ShowAdditionalSizesInMenu }},
		{settingsWindowChange{settingsIDHideMenubarIcon, "true"}, true, func(s SettingsSnapshot) bool { return s.HideMenubarIcon }},
		{settingsWindowChange{settingsIDSubsequentExecutionMode, "cycle-monitor"}, true, func(s SettingsSnapshot) bool { return s.SubsequentExecutionMode == SubsequentCycleMonitor }},
		{settingsWindowChange{settingsIDGapSize, "7.6"}, true, func(s SettingsSnapshot) bool { return s.GapSize == 8 }},
		{settingsWindowChange{settingsIDGapSize, "0"}, false, func(s SettingsSnapshot) bool { return s.GapSize == 0 }},
		{settingsWindowChange{settingsIDGapSize, "100"}, true, func(s SettingsSnapshot) bool { return s.GapSize == 100 }},
		{settingsWindowChange{settingsIDShortcutPreset, shortcutPresetSpectacle}, true, func(s SettingsSnapshot) bool {
			want, _ := shortcutPresetShortcuts(shortcutPresetSpectacle)
			return s.ShortcutPreset == shortcutPresetSpectacle && slices.EqualFunc(s.Shortcuts, want, func(a, b Shortcut) bool { return a.Action == b.Action && a.Key == b.Key })
		}},
		{settingsWindowChange{settingsIDShortcutPreset, shortcutPresetGo}, false, func(s SettingsSnapshot) bool { return s.ShortcutPreset == shortcutPresetGo }},
	}
	for _, tc := range cases {
		settings := DefaultSettings()
		changed, err := applySettingsWindowChange(&settings, tc.change)
		if err != nil || changed != tc.changed || !tc.check(settings) {
			t.Errorf("%+v: changed=%v err=%v", tc.change, changed, err)
		}
	}
}

func TestApplySettingsWindowChangeRejectsInvalidValues(t *testing.T) {
	for _, change := range []settingsWindowChange{
		{settingsIDWindowSnapping, "maybe"},
		{settingsIDSubsequentExecutionMode, "sideways"},
		{settingsIDGapSize, "-1"},
		{settingsIDGapSize, "101"},
		{settingsIDGapSize, "NaN"},
		{settingsIDGapSize, "wide"},
		{settingsIDShortcutPreset, settingsPresetCustom},
		{settingsIDShortcutPreset, "emacs"},
		{settingsIDLaunchOnLogin, "true"},
		{"specifiedWidth", "1"},
	} {
		settings := DefaultSettings()
		before := settings
		changed, err := applySettingsWindowChange(&settings, change)
		if err == nil || changed {
			t.Errorf("%+v: changed=%v err=%v; want an error", change, changed, err)
		}
		if !slices.EqualFunc(settings.Shortcuts, before.Shortcuts, func(a, b Shortcut) bool { return a.Action == b.Action }) || settings.GapSize != before.GapSize || settings.WindowSnapping != before.WindowSnapping {
			t.Errorf("%+v changed the settings", change)
		}
	}
}

func TestApplySettingsWindowChangeResetsCustomShortcutsToSamePreset(t *testing.T) {
	settings := DefaultSettings()
	settings.Shortcuts = settings.Shortcuts[:1]
	changed, err := applySettingsWindowChange(&settings, settingsWindowChange{settingsIDShortcutPreset, shortcutPresetGo})
	if err != nil || !changed || !welcomeShortcutsAreDefaults(settings) {
		t.Fatalf("reset to go preset: changed=%v err=%v shortcuts=%d", changed, err, len(settings.Shortcuts))
	}
}

// Each change round-trips: applied, written by the settings writer, read back by
// the loader, and shown by the model.
func TestSettingsWindowChangesRoundTripThroughConfigFile(t *testing.T) {
	path := t.TempDir() + "/settings.json"
	if err := WriteSettingsFile(path, DefaultSettings()); err != nil {
		t.Fatal(err)
	}
	changes := []settingsWindowChange{
		{settingsIDWindowSnapping, "false"},
		{settingsIDSubsequentExecutionMode, "switch-sides"},
		{settingsIDGapSize, "24"},
		{settingsIDShowAdditionalSizesInMenu, "true"},
		{settingsIDHideMenubarIcon, "true"},
		{settingsIDShortcutPreset, shortcutPresetRectangleRecommended},
	}
	for _, change := range changes {
		var applyErr error
		if _, err := editSettingsFile(path, WriteSettingsFile, func(s *SettingsSnapshot) bool {
			changed, err := applySettingsWindowChange(s, change)
			applyErr = err
			return changed
		}); err != nil || applyErr != nil {
			t.Fatalf("%+v: %v %v", change, err, applyErr)
		}
	}
	loaded, err := loadListenerConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	model := settingsWindowModelFor(loaded, settingsWindowEnv{HasConfig: true, LoginItemAvailable: true})
	if settingsControlByID(t, model, settingsIDWindowSnapping).On ||
		settingsControlByID(t, model, settingsIDSubsequentExecutionMode).Selected != "switch-sides" ||
		settingsControlByID(t, model, settingsIDGapSize).Number != 24 ||
		!settingsControlByID(t, model, settingsIDShowAdditionalSizesInMenu).On ||
		!settingsControlByID(t, model, settingsIDHideMenubarIcon).On ||
		settingsControlByID(t, model, settingsIDShortcutPreset).Selected != shortcutPresetRectangleRecommended {
		t.Fatalf("model after the round trip = %+v", model)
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
