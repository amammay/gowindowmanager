package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
		require.FailNow(t, "the window was never shown")
	}
	var model settingsWindowModel
	{
		err := json.Unmarshal(data, &model)
		require.NoError(t, err)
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
	require.FailNowf(t, "test failure", "no control %q in the model", id)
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
	{
		want := []string{"Shortcuts", "Snap Areas", "Behavior", "App Settings"}
		require.Truef(t, slices.Equal(tabs, want), "tabs = %q; want %q", tabs, want)
	}
	require.Equalf(t, string(""), model.Notice, "notice with a config file = %q", model.Notice)
	for _, c := range allSettingsControls(model) {
		assert.Truef(t, c.Enabled, "control %s disabled with a config file and a login item", c.ID)
	}
	{
		got := settingsControlByID(t, model, settingsIDShowAdditionalSizesInMenu).Title
		assert.Equalf(t, string("Show Extra shortcuts in menu"), got, "extra shortcuts title = %q", got)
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

	{
		c := settingsControlByID(t, model, settingsIDWindowSnapping)
		assert.Falsef(t, c.Kind != settingsControlToggle || c.On, "windowSnapping = %+v", c)
	}
	mode := settingsControlByID(t, model, settingsIDSubsequentExecutionMode)
	assert.Falsef(t, mode.Kind != settingsControlPopup || mode.Selected != string(SubsequentAcrossAndResize) || len(mode.Options) != 7, "subsequentExecutionMode = %+v", mode)
	// Upstream's ordered list.
	var values []string
	for _, o := range mode.Options {
		values = append(values, o.Value)
	}
	{
		want := []string{"none", "cycle-monitor", "resize", "across-monitor", "across-and-resize", "resize-and-cycle-quadrants", "switch-sides"}
		assert.Truef(t, slices.Equal(values, want), "mode order = %q; want %q", values, want)
	}
	{
		c := settingsControlByID(t, model, settingsIDGapSize)
		assert.Falsef(t, c.Kind != settingsControlSlider || c.Number != 12 || c.Min != 0 || c.Max != 100, "gapSize = %+v", c)
	}
	{
		c := settingsControlByID(t, model, settingsIDShowAdditionalSizesInMenu)
		assert.Truef(t, c.On, "showAdditionalSizesInMenu = %+v", c)
	}
	{
		c := settingsControlByID(t, model, settingsIDLaunchOnLogin)
		assert.Truef(t, c.On, "launchOnLogin = %+v", c)
	}
	hide := settingsControlByID(t, model, settingsIDHideMenubarIcon)
	assert.Falsef(t, !hide.On || !strings.Contains(hide.Note, "gowindowmanager"), "hideMenubarIcon = %+v", hide)
	preset := settingsControlByID(t, model, settingsIDShortcutPreset)
	assert.Falsef(t, preset.Selected != shortcutPresetGo || preset.Confirm != nil || slices.ContainsFunc(preset.Options, func(o settingsOption) bool { return o.Value == settingsPresetCustom }), "default preset = %+v", preset)
}

func TestSettingsWindowModelWithoutConfigDisablesEverything(t *testing.T) {
	model := settingsWindowModelFor(DefaultSettings(), settingsWindowEnv{HasConfig: false, LoginItemAvailable: true})
	require.Containsf(t, model.Notice, "--config", "notice = %q", model.Notice)
	for _, c := range allSettingsControls(model) {
		// Sections and labels send nothing, and export needs no config file.
		if c.Kind == settingsControlSection || c.Kind == settingsControlLabel || c.ID == settingsIDExportRectangleConfig {
			continue
		}
		assert.Falsef(t, c.Enabled, "control %s enabled without a config file", c.ID)
	}
	assert.True(t, settingsControlByID(t, model, settingsIDExportRectangleConfig).Enabled, "export disabled without a config file")
}

func TestSettingsWindowModelWithoutLoginItemDisablesLaunchOnly(t *testing.T) {
	model := settingsWindowModelFor(DefaultSettings(), settingsWindowEnv{HasConfig: true})
	launch := settingsControlByID(t, model, settingsIDLaunchOnLogin)
	require.Falsef(t, launch.Enabled || launch.Note == "", "launchOnLogin without a login item = %+v", launch)
	require.True(t, settingsControlByID(t, model, settingsIDHideMenubarIcon).Enabled, "hideMenubarIcon disabled without a login item")
}

func TestSettingsWindowModelCustomShortcutsAskBeforeReplacing(t *testing.T) {
	settings := DefaultSettings()
	settings.Shortcuts = []Shortcut{{Key: "F20", Modifiers: []string{"Control", "Option", "Shift", "Command"}, Action: "left-half"}}
	preset := settingsControlByID(t, settingsWindowModelFor(settings, settingsWindowEnv{HasConfig: true}), settingsIDShortcutPreset)
	require.Falsef(t, preset.Selected != settingsPresetCustom || preset.Confirm == nil, "custom preset = %+v", preset)
	i := slices.IndexFunc(preset.Options, func(o settingsOption) bool { return o.Value == settingsPresetCustom })
	require.Falsef(t, i < 0 || !preset.Options[i].Disabled, "custom option missing or choosable: %+v", preset.Options)

	spectacle := DefaultSettings()
	spectacle.ShortcutPreset = shortcutPresetSpectacle
	spectacle.Shortcuts, _ = shortcutPresetShortcuts(shortcutPresetSpectacle)
	{
		got := settingsControlByID(t, settingsWindowModelFor(spectacle, settingsWindowEnv{HasConfig: true}), settingsIDShortcutPreset)
		require.Falsef(t, got.Selected != shortcutPresetSpectacle || got.Confirm != nil, "spectacle preset = %+v", got)
	}
}

func TestSettingsWindowModelKeepsUnknownModeVisible(t *testing.T) {
	settings := DefaultSettings()
	settings.SubsequentExecutionMode = "future-mode"
	mode := settingsControlByID(t, settingsWindowModelFor(settings, settingsWindowEnv{HasConfig: true}), settingsIDSubsequentExecutionMode)
	last := mode.Options[len(mode.Options)-1]
	require.Falsef(t, mode.Selected != "future-mode" || last.Value != "future-mode" || !last.Disabled, "unknown mode = %+v", mode)
}

func TestSettingsWindowModelLocalized(t *testing.T) {
	withDisplayLanguage(t, "de")
	model := settingsWindowModelFor(DefaultSettings(), settingsWindowEnv{HasConfig: true})
	{
		got := settingsControlByID(t, model, settingsIDLaunchOnLogin).Title
		require.NotEqualf(t, string("Launch on login"), got, "launch on login is not translated in German: %q", got)
	}
	{
		got := settingsWindowTitle()
		require.NotEqualf(t, string("Settings…"), got, "Settings… is not translated in German: %q", got)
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
	require.Truef(t, slices.Equal(ids, want), "snap area controls = %q; want %q", ids, want)
	// Defaults: the blur appearance is hidden until blur is on, the animation and
	// the early snap are off, and Mission Control dragging is allowed.
	if !settingsControlByID(t, model, settingsIDBlurAppearance).Hidden ||
		settingsControlByID(t, model, settingsIDAnimateFootprint).On ||
		settingsControlByID(t, model, settingsIDSnapBeforeReachingEdges).On ||
		settingsControlByID(t, model, settingsIDPreventMissionControlDragging).On {
		require.FailNowf(t, "test failure", "snap area defaults = %+v", model.Tabs[1].Controls)
	}
	settings.UnsnapRestore = false
	require.False(t, settingsControlByID(t, settingsWindowModelFor(settings, settingsWindowEnv{HasConfig: true}), settingsIDUnsnapRestoreFromSizeChange).Enabled, "the size change restore is enabled with unsnap restore off")
}

func TestSettingsWindowModelBehaviorHidesRowsAsUpstream(t *testing.T) {
	settings := DefaultSettings()
	settings.SubsequentExecutionMode = SubsequentNone
	settings.GapSize = 0
	settings.Todo = false
	settings.UseCursorScreenDetection = false
	model := settingsWindowModelFor(settings, settingsWindowEnv{HasConfig: true, SeparateSpaces: true})
	// Upstream 2.0.5 (1e13c27) shows cursor screen detection even while it is off.
	{
		cursor := settingsControlByID(t, model, settingsIDUseCursorScreenDetection)
		assert.Falsef(t, cursor.Hidden || cursor.On ||
			cursor.Title != "Move window to display where cursor is" ||
			cursor.Note != "Commands use the display containing the cursor instead of the window.", "cursor screen detection row = %+v", cursor)
	}
	for _, id := range []string{settingsIDSelectedCycleSizes, settingsIDCornerCycleExpansionAxis, settingsIDCooperativeCornerResize, settingsIDSkipGapTopEdge, settingsIDTodoSidebarWidth, settingsIDTodoSidebarWidthUnit, settingsIDTodoSidebarSide, settingsIDCombinedDisplayMode} {
		assert.Truef(t, settingsControlByID(t, model, id).Hidden, "%s shown", id)
	}
	settings.SubsequentExecutionMode = SubsequentResize
	settings.CooperativeCornerResize = true
	settings.GapSize = 5
	settings.Todo = true
	settings.UseCursorScreenDetection = true
	model = settingsWindowModelFor(settings, settingsWindowEnv{HasConfig: true})
	for _, id := range []string{settingsIDSelectedCycleSizes, settingsIDCornerCycleExpansionAxis, settingsIDCooperativeCornerResize, settingsIDSkipGapTopEdge, settingsIDUseCursorScreenDetection, settingsIDTodoSidebarWidth, settingsIDTodoSidebarWidthUnit, settingsIDTodoSidebarSide, settingsIDCombinedDisplayMode} {
		assert.Falsef(t, settingsControlByID(t, model, id).Hidden, "%s hidden", id)
	}
	sizes := settingsControlByID(t, model, settingsIDSelectedCycleSizes)
	var titles []string
	for _, o := range sizes.Options {
		titles = append(titles, o.Title)
	}
	require.Falsef(t, !slices.Equal(titles, []string{"½", "⅔", "¾", "¼", "⅓"}) || !slices.Equal(sizes.Values, []string{"2", "1", "4"}), "cycle sizes = %+v", sizes)
}

func TestSettingsWindowModelAppSettings(t *testing.T) {
	model := settingsWindowModelFor(DefaultSettings(), settingsWindowEnv{HasConfig: true, ConfigDir: "/cfg", Version: "1.2.3"})
	{
		c := settingsControlByID(t, model, settingsIDVersion)
		assert.Falsef(t, c.Kind != settingsControlLabel || c.Text != "v1.2.3", "version = %+v", c)
	}
	{
		c := settingsControlByID(t, settingsWindowModelFor(DefaultSettings(), settingsWindowEnv{HasConfig: true, Version: "v0.4.0"}), settingsIDVersion)
		assert.Equalf(t, string("v0.4.0"), c.Text, "a v-prefixed version = %q", c.Text)
	}
	imp := settingsControlByID(t, model, settingsIDImportRectangleConfig)
	assert.Falsef(t, imp.Kind != settingsControlButton || imp.Panel != settingsPanelOpen || imp.Dir != "/cfg" || imp.Confirm == nil, "import = %+v", imp)
	exp := settingsControlByID(t, model, settingsIDExportRectangleConfig)
	assert.Falsef(t, exp.Kind != settingsControlButton || exp.Panel != settingsPanelSave || exp.FileName != "RectangleConfig.json" || exp.Dir != "/cfg" || exp.Confirm != nil, "export = %+v", exp)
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
				require.FailNowf(t, "test failure", "control after Across Display Settings = %+v", tab.Controls[i+1])
			}
			return
		}
	}
	require.FailNow(t, "no Across Display Settings section")
}
