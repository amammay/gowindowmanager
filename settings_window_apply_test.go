package main

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
		assert.Falsef(t, err != nil || changed != tc.changed || !tc.check(settings), "%+v: changed=%v err=%v", tc.change, changed, err)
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
		assert.Falsef(t, err == nil || changed, "%+v: changed=%v err=%v; want an error", change, changed, err)
		assert.Falsef(t, !slices.EqualFunc(settings.Shortcuts, before.Shortcuts, func(a, b Shortcut) bool { return a.Action == b.Action }) || settings.GapSize != before.GapSize || settings.WindowSnapping != before.WindowSnapping, "%+v changed the settings", change)
	}
}

func TestApplySettingsWindowChangeResetsCustomShortcutsToSamePreset(t *testing.T) {
	settings := DefaultSettings()
	settings.Shortcuts = settings.Shortcuts[:1]
	changed, err := applySettingsWindowChange(&settings, settingsWindowChange{settingsIDShortcutPreset, shortcutPresetGo})
	require.Falsef(t, err != nil || !changed || !welcomeShortcutsAreDefaults(settings), "reset to go preset: changed=%v err=%v shortcuts=%d", changed, err, len(settings.Shortcuts))
}

// Each change round-trips: applied, written by the settings writer, read back by
// the loader, and shown by the model.
func TestSettingsWindowChangesRoundTripThroughConfigFile(t *testing.T) {
	path := t.TempDir() + "/settings.json"
	{
		err := WriteSettingsFile(path, DefaultSettings())
		require.NoError(t, err)
	}
	changes := []settingsWindowChange{
		{settingsIDWindowSnapping, "false"},
		{settingsIDSubsequentExecutionMode, "switch-sides"},
		{settingsIDGapSize, "24"},
		{settingsIDShowAdditionalSizesInMenu, "true"},
		{settingsIDHideMenubarIcon, "true"},
		{settingsIDShortcutPreset, shortcutPresetRectangleRecommended},
		{settingsIDUnsnapRestore, "false"},
		{settingsIDHapticFeedbackOnSnap, "true"},
		{settingsIDAnimateFootprint, "true"},
		{settingsIDFootprintBlur, "true"},
		{settingsIDBlurAppearance, "2"},
		{settingsIDSnapBeforeReachingEdges, "true"},
		{settingsIDPreventMissionControlDragging, "true"},
		{settingsIDSelectedCycleSizes, "2,8"},
		{settingsIDCornerCycleExpansionAxis, "1"},
		{settingsIDSkipGapTopEdge, "true"},
		{settingsIDDoubleClickTitleBar, "true"},
		{settingsIDGreenButtonOverride, "true"},
		{settingsIDCenterAcrossDisplays, "true"},
		{settingsIDStackBadge, "true"},
		{settingsIDHorizontalSplitRatio, "60"},
		{settingsIDTodo, "true"},
		{settingsIDTodoSidebarWidth, "320"},
		{settingsIDTodoSidebarSide, "2"},
		{settingsIDStageSize, "250"},
		{settingsIDExperimentalWindowAnimations, "true"},
		{settingsIDAllowAnyShortcut, "true"},
	}
	for _, change := range changes {
		var applyErr error
		{
			_, err := editSettingsFile(path, WriteSettingsFile, func(s *SettingsSnapshot) bool {
				changed, err := applySettingsWindowChange(s, change)
				applyErr = err
				return changed
			})
			require.Falsef(t, err != nil || applyErr != nil, "%+v: %v %v", change, err, applyErr)
		}
	}
	loaded, err := loadListenerConfig(path)
	require.NoError(t, err)
	model := settingsWindowModelFor(loaded, settingsWindowEnv{HasConfig: true, LoginItemAvailable: true})
	require.Falsef(t, settingsControlByID(t, model, settingsIDWindowSnapping).On ||
		settingsControlByID(t, model, settingsIDSubsequentExecutionMode).Selected != "switch-sides" ||
		settingsControlByID(t, model, settingsIDGapSize).Number != 24 ||
		!settingsControlByID(t, model, settingsIDShowAdditionalSizesInMenu).On ||
		!settingsControlByID(t, model, settingsIDHideMenubarIcon).On ||
		settingsControlByID(t, model, settingsIDShortcutPreset).Selected != shortcutPresetRectangleRecommended, "model after the round trip = %+v", model)
	for _, id := range []string{settingsIDHapticFeedbackOnSnap, settingsIDAnimateFootprint, settingsIDFootprintBlur, settingsIDSnapBeforeReachingEdges, settingsIDPreventMissionControlDragging, settingsIDSkipGapTopEdge, settingsIDDoubleClickTitleBar, settingsIDGreenButtonOverride, settingsIDCenterAcrossDisplays, settingsIDStackBadge, settingsIDTodo, settingsIDExperimentalWindowAnimations, settingsIDAllowAnyShortcut} {
		assert.Truef(t, settingsControlByID(t, model, id).On, "%s is off after the round trip", id)
	}
	assert.False(t, settingsControlByID(t, model, settingsIDUnsnapRestore).On || settingsControlByID(t, model, settingsIDUnsnapRestoreFromSizeChange).Enabled, "unsnapRestore off did not survive the round trip or left its follow-up enabled")
	{
		c := settingsControlByID(t, model, settingsIDBlurAppearance)
		assert.Falsef(t, c.Selected != "2" || c.Hidden, "blurAppearance = %+v", c)
	}
	{
		c := settingsControlByID(t, model, settingsIDSelectedCycleSizes)
		assert.Truef(t, slices.Equal(c.Values, []string{"2", "8"}), "cycle sizes = %+v", c)
	}
	{
		c := settingsControlByID(t, model, settingsIDCornerCycleExpansionAxis)
		assert.Equalf(t, string("1"), c.Selected, "corner axis = %+v", c)
	}
	assert.Falsef(t, loaded.HorizontalSplitRatio != 60 || loaded.TodoSidebarWidth != 320 || loaded.TodoSidebarSide != todoSideLeft || loaded.StageSize != 250 || loaded.SelectedCycleSizes != cycleOneHalf|cycleOneQuarter, "numbers after the round trip: split=%v todo=%v side=%v stage=%v sizes=%b", loaded.HorizontalSplitRatio, loaded.TodoSidebarWidth, loaded.TodoSidebarSide, loaded.StageSize, loaded.SelectedCycleSizes)
}

func TestApplySettingsWindowChangeNewControls(t *testing.T) {
	cases := []struct {
		change  settingsWindowChange
		prepare func(*SettingsSnapshot)
		changed bool
		check   func(SettingsSnapshot) bool
	}{
		{settingsWindowChange{settingsIDAnimateFootprint, "true"}, nil, true, func(s SettingsSnapshot) bool { return s.FootprintAnimationDurationMultiplier == 0.75 }},
		// A custom multiplier is kept when the animation is already on.
		{settingsWindowChange{settingsIDAnimateFootprint, "true"}, func(s *SettingsSnapshot) { s.FootprintAnimationDurationMultiplier = 2 }, false, func(s SettingsSnapshot) bool { return s.FootprintAnimationDurationMultiplier == 2 }},
		{settingsWindowChange{settingsIDAnimateFootprint, "false"}, func(s *SettingsSnapshot) { s.FootprintAnimationDurationMultiplier = 2 }, true, func(s SettingsSnapshot) bool { return s.FootprintAnimationDurationMultiplier == 0 }},
		{settingsWindowChange{settingsIDSnapBeforeReachingEdges, "true"}, nil, true, func(s SettingsSnapshot) bool { return s.SnapBeforeReachingEdges == 20 }},
		{settingsWindowChange{settingsIDSnapBeforeReachingEdges, "true"}, func(s *SettingsSnapshot) { s.SnapBeforeReachingEdges = 35 }, false, func(s SettingsSnapshot) bool { return s.SnapBeforeReachingEdges == 35 }},
		{settingsWindowChange{settingsIDPreventMissionControlDragging, "true"}, nil, true, func(s SettingsSnapshot) bool { return !s.MissionControlDragging }},
		{settingsWindowChange{settingsIDDoubleClickTitleBar, "true"}, nil, true, func(s SettingsSnapshot) bool { return s.DoubleClickTitleBar == "maximize" }},
		{settingsWindowChange{settingsIDDoubleClickTitleBar, "true"}, func(s *SettingsSnapshot) { s.DoubleClickTitleBar = "center" }, false, func(s SettingsSnapshot) bool { return s.DoubleClickTitleBar == "center" }},
		{settingsWindowChange{settingsIDDoubleClickTitleBar, "false"}, func(s *SettingsSnapshot) { s.DoubleClickTitleBar = "center" }, true, func(s SettingsSnapshot) bool { return s.DoubleClickTitleBar == "" }},
		{settingsWindowChange{settingsIDSelectedCycleSizes, ""}, nil, true, func(s SettingsSnapshot) bool { return s.SelectedCycleSizes == 0 }},
		{settingsWindowChange{settingsIDSelectedCycleSizes, "1,2,4"}, nil, false, func(s SettingsSnapshot) bool { return s.SelectedCycleSizes == defaultCycleSizeBits }},
		{settingsWindowChange{settingsIDHorizontalSplitRatio, "33.4"}, nil, true, func(s SettingsSnapshot) bool { return s.HorizontalSplitRatio == 33 }},
		{settingsWindowChange{settingsIDVerticalSplitRatio, "70"}, nil, true, func(s SettingsSnapshot) bool { return s.VerticalSplitRatio == 70 }},
		{settingsWindowChange{settingsIDTodoSidebarSide, "2"}, nil, true, func(s SettingsSnapshot) bool { return s.TodoSidebarSide == todoSideLeft }},
		// Without a display the unit changes and the number stays.
		{settingsWindowChange{settingsIDTodoSidebarWidthUnit, "2"}, nil, true, func(s SettingsSnapshot) bool {
			return s.TodoSidebarWidthUnit == todoWidthPercent && s.TodoSidebarWidth == defaultTodoSidebarWidth
		}},
		{settingsWindowChange{settingsIDCombinedDisplayMode, "true"}, nil, true, func(s SettingsSnapshot) bool { return s.CombinedDisplayMode }},
		{settingsWindowChange{settingsIDAllowAnyShortcut, "true"}, nil, true, func(s SettingsSnapshot) bool { return s.AllowAnyShortcut }},
	}
	for _, tc := range cases {
		settings := DefaultSettings()
		if tc.prepare != nil {
			tc.prepare(&settings)
		}
		changed, err := applySettingsWindowChange(&settings, tc.change)
		assert.Falsef(t, err != nil || changed != tc.changed || !tc.check(settings), "%+v: changed=%v err=%v", tc.change, changed, err)
	}
	// With the display's width the Todo width converts, as upstream's unit change.
	settings := DefaultSettings()
	{
		changed, err := applySettingsWindowChangeOn(&settings, settingsWindowChange{settingsIDTodoSidebarWidthUnit, "2"}, 1600)
		require.Falsef(t, err != nil || !changed || settings.TodoSidebarWidth != 25, "todo unit change on 1600 points: changed=%v err=%v width=%v", changed, err, settings.TodoSidebarWidth)
	}
	for _, bad := range []settingsWindowChange{
		{settingsIDAnimateFootprint, "yes"},
		{settingsIDBlurAppearance, "3"},
		{settingsIDCornerCycleExpansionAxis, "3"},
		{settingsIDSelectedCycleSizes, "3"},
		{settingsIDSelectedCycleSizes, "2,x"},
		{settingsIDHorizontalSplitRatio, "0"},
		{settingsIDVerticalSplitRatio, "100"},
		{settingsIDTodoSidebarWidth, "-5"},
		{settingsIDTodoSidebarWidthUnit, "0"},
		{settingsIDTodoSidebarSide, "left"},
		{settingsIDStageSize, "401"},
		{settingsIDImportRectangleConfig, "/tmp/x.json"},
		{settingsIDExportRectangleConfig, "/tmp/x.json"},
	} {
		settings := DefaultSettings()
		{
			changed, err := applySettingsWindowChange(&settings, bad)
			assert.Falsef(t, err == nil || changed, "%+v: changed=%v err=%v; want an error", bad, changed, err)
		}
	}
}

// TestSettingsWindowFieldTablesBindSettingsFields checks that every
// table-driven control ID is the JSON key of a field of the type its table
// writes.
func TestSettingsWindowFieldTablesBindSettingsFields(t *testing.T) {
	var s SettingsSnapshot
	for id := range settingsBoolFields {
		{
			_, ok := settingsField(&s, id).(*bool)
			assert.Truef(t, ok, "%s is not a bool setting", id)
		}
	}
	for id := range settingsNumberFields {
		switch settingsField(&s, id).(type) {
		case *float64, *int:
		default:
			assert.Failf(t, "test failure", "%s is not a number setting", id)
		}
	}
	for id := range settingsChoiceFields {
		switch settingsField(&s, id).(type) {
		case *int, *todoSide:
		default:
			assert.Failf(t, "test failure", "%s is not a choice setting", id)
		}
	}
}
