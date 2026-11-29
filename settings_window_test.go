package main

import (
	"encoding/json"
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
	if want := []string{"Shortcuts", "Snap Areas", "Behavior", "App Settings"}; !slices.Equal(tabs, want) {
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
	if !hide.On || !strings.Contains(hide.Note, "gowindowmanager") {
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
		// Sections and labels send nothing, and export needs no config file.
		if c.Kind == settingsControlSection || c.Kind == settingsControlLabel || c.ID == settingsIDExportRectangleConfig {
			continue
		}
		if c.Enabled {
			t.Errorf("control %s enabled without a config file", c.ID)
		}
	}
	if !settingsControlByID(t, model, settingsIDExportRectangleConfig).Enabled {
		t.Error("export disabled without a config file")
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

func TestSettingsWindowModelSnapAreasFollowUpstream(t *testing.T) {
	withDisplayLanguage(t, "")
	settings := DefaultSettings()
	model := settingsWindowModelFor(settings, settingsWindowEnv{HasConfig: true})
	var ids []string
	for _, c := range model.Tabs[1].Controls {
		if c.Kind != settingsControlSection && !strings.HasPrefix(c.ID, settingsSnapAreaPrefix) {
			ids = append(ids, c.ID)
		}
	}
	want := []string{settingsIDWindowSnapping, settingsIDUnsnapRestore, settingsIDUnsnapRestoreFromSizeChange, settingsIDHapticFeedbackOnSnap, settingsIDAnimateFootprint, settingsIDFootprintBlur, settingsIDBlurAppearance, settingsIDSnapBeforeReachingEdges, settingsIDPreventMissionControlDragging}
	if !slices.Equal(ids, want) {
		t.Fatalf("snap area controls = %q; want %q", ids, want)
	}
	// Defaults: the blur appearance is hidden until blur is on, the animation and
	// the early snap are off, and Mission Control dragging is allowed.
	if !settingsControlByID(t, model, settingsIDBlurAppearance).Hidden ||
		settingsControlByID(t, model, settingsIDAnimateFootprint).On ||
		settingsControlByID(t, model, settingsIDSnapBeforeReachingEdges).On ||
		settingsControlByID(t, model, settingsIDPreventMissionControlDragging).On {
		t.Fatalf("snap area defaults = %+v", model.Tabs[1].Controls)
	}
	settings.UnsnapRestore = false
	if settingsControlByID(t, settingsWindowModelFor(settings, settingsWindowEnv{HasConfig: true}), settingsIDUnsnapRestoreFromSizeChange).Enabled {
		t.Fatal("the size change restore is enabled with unsnap restore off")
	}
}

func TestSettingsWindowModelBehaviorHidesRowsAsUpstream(t *testing.T) {
	settings := DefaultSettings()
	settings.SubsequentExecutionMode = SubsequentNone
	settings.GapSize = 0
	settings.Todo = false
	settings.UseCursorScreenDetection = false
	model := settingsWindowModelFor(settings, settingsWindowEnv{HasConfig: true, SeparateSpaces: true})
	// Upstream 2.0.5 (1e13c27) shows cursor screen detection even while it is off.
	if cursor := settingsControlByID(t, model, settingsIDUseCursorScreenDetection); cursor.Hidden || cursor.On ||
		cursor.Title != "Move window to display where cursor is" ||
		cursor.Note != "Commands use the display containing the cursor instead of the window." {
		t.Errorf("cursor screen detection row = %+v", cursor)
	}
	for _, id := range []string{settingsIDSelectedCycleSizes, settingsIDCornerCycleExpansionAxis, settingsIDCooperativeCornerResize, settingsIDSkipGapTopEdge, settingsIDTodoSidebarWidth, settingsIDTodoSidebarWidthUnit, settingsIDTodoSidebarSide, settingsIDCombinedDisplayMode} {
		if !settingsControlByID(t, model, id).Hidden {
			t.Errorf("%s shown", id)
		}
	}
	settings.SubsequentExecutionMode = SubsequentResize
	settings.CooperativeCornerResize = true
	settings.GapSize = 5
	settings.Todo = true
	settings.UseCursorScreenDetection = true
	model = settingsWindowModelFor(settings, settingsWindowEnv{HasConfig: true})
	for _, id := range []string{settingsIDSelectedCycleSizes, settingsIDCornerCycleExpansionAxis, settingsIDCooperativeCornerResize, settingsIDSkipGapTopEdge, settingsIDUseCursorScreenDetection, settingsIDTodoSidebarWidth, settingsIDTodoSidebarWidthUnit, settingsIDTodoSidebarSide, settingsIDCombinedDisplayMode} {
		if settingsControlByID(t, model, id).Hidden {
			t.Errorf("%s hidden", id)
		}
	}
	sizes := settingsControlByID(t, model, settingsIDSelectedCycleSizes)
	var titles []string
	for _, o := range sizes.Options {
		titles = append(titles, o.Title)
	}
	if !slices.Equal(titles, []string{"½", "⅔", "¾", "¼", "⅓"}) || !slices.Equal(sizes.Values, []string{"2", "1", "4"}) {
		t.Fatalf("cycle sizes = %+v", sizes)
	}
}

func TestSettingsWindowModelAppSettings(t *testing.T) {
	model := settingsWindowModelFor(DefaultSettings(), settingsWindowEnv{HasConfig: true, ConfigDir: "/cfg", Version: "1.2.3"})
	if c := settingsControlByID(t, model, settingsIDVersion); c.Kind != settingsControlLabel || c.Text != "v1.2.3" {
		t.Errorf("version = %+v", c)
	}
	if c := settingsControlByID(t, settingsWindowModelFor(DefaultSettings(), settingsWindowEnv{HasConfig: true, Version: "v0.4.0"}), settingsIDVersion); c.Text != "v0.4.0" {
		t.Errorf("a v-prefixed version = %q", c.Text)
	}
	imp := settingsControlByID(t, model, settingsIDImportRectangleConfig)
	if imp.Kind != settingsControlButton || imp.Panel != settingsPanelOpen || imp.Dir != "/cfg" || imp.Confirm == nil {
		t.Errorf("import = %+v", imp)
	}
	exp := settingsControlByID(t, model, settingsIDExportRectangleConfig)
	if exp.Kind != settingsControlButton || exp.Panel != settingsPanelSave || exp.FileName != "RectangleConfig.json" || exp.Dir != "/cfg" || exp.Confirm != nil {
		t.Errorf("export = %+v", exp)
	}
}

// TestSettingsWindowCursorScreenDetectionUnderAcrossDisplays checks upstream 2.0.5's
// placement of the cursor screen detection toggle: first under Across Display Settings.
func TestSettingsWindowCursorScreenDetectionUnderAcrossDisplays(t *testing.T) {
	model := settingsWindowModelFor(DefaultSettings(), settingsWindowEnv{HasConfig: true})
	for _, tab := range model.Tabs {
		for i, c := range tab.Controls {
			if c.ID != "behavior.acrossDisplays" {
				continue
			}
			if i+1 >= len(tab.Controls) || tab.Controls[i+1].ID != settingsIDUseCursorScreenDetection {
				t.Fatalf("control after Across Display Settings = %+v", tab.Controls[i+1])
			}
			return
		}
	}
	t.Fatal("no Across Display Settings section")
}
