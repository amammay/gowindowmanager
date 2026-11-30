package main

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Applying one change the window queued to a SettingsSnapshot.

// The controls bound directly to one setting, whose control ID is that setting's
// JSON key, so settingsField finds the field. A bool toggle sets the field; a
// number is a whole number in [lo, hi], written to a float64 or int field; a
// choice is one of the listed integers, written to an int or int-typed field.
// Controls whose value is not the field's value are in settingsSpecialChanges.
var (
	settingsBoolFields = map[string]bool{
		settingsIDWindowSnapping:                           true,
		settingsIDUnsnapRestore:                            true,
		settingsIDUnsnapRestoreFromSizeChange:              true,
		settingsIDHapticFeedbackOnSnap:                     true,
		settingsIDFootprintBlur:                            true,
		settingsIDCooperativeCornerResize:                  true,
		settingsIDSkipGapTopEdge:                           true,
		settingsIDUseCursorScreenDetection:                 true,
		settingsIDRepeatedMaximizeRestoresPrevious:         true,
		settingsIDGreenButtonOverride:                      true,
		settingsIDMoveCursorAcrossDisplays:                 true,
		settingsIDAutoMaximize:                             true,
		settingsIDCenterAcrossDisplays:                     true,
		settingsIDCyclingOverlapOffset:                     true,
		settingsIDStackSameSizeOnly:                        true,
		settingsIDStackBadge:                               true,
		settingsIDTodo:                                     true,
		settingsIDExperimentalWindowAnimations:             true,
		settingsIDHalvesPreserveOtherAxisSize:              true,
		settingsIDShowMinimumWindowSizeWarning:             true,
		settingsIDShowAdditionalSizesInMenu:                true,
		settingsIDMouseButtonShortcutsUseWindowUnderCursor: true,
		settingsIDCombinedDisplayMode:                      true,
		settingsIDHideMenubarIcon:                          true,
		settingsIDAllowAnyShortcut:                         true,
	}
	settingsNumberFields = map[string]struct{ lo, hi float64 }{
		settingsIDGapSize:              {0, settingsGapSizeMax},
		settingsIDStageSize:            {0, settingsStageSizeMax},
		settingsIDHorizontalSplitRatio: {settingsSplitRatioMin, settingsSplitRatioMax},
		settingsIDVerticalSplitRatio:   {settingsSplitRatioMin, settingsSplitRatioMax},
		settingsIDTodoSidebarWidth:     {0, settingsTodoWidthMax},
		settingsIDTileRowsMax:          {1, settingsTileMaxWindowsMax},
		settingsIDTileColumnsMax:       {1, settingsTileMaxWindowsMax},
		settingsIDWidthStepSize:        {1, settingsWidthStepMax},
	}
	settingsChoiceFields = map[string][]int{
		settingsIDBlurAppearance:           {blurAppearanceSystem, blurAppearanceLight, blurAppearanceDark},
		settingsIDCornerCycleExpansionAxis: {cornerCycleExpansionHorizontal, cornerCycleExpansionVertical, cornerCycleExpansionDisplayOrientation},
		settingsIDTodoSidebarSide:          {int(todoSideLeft), int(todoSideRight)},
	}
)

// settingsChangeFunc applies one control whose value is more than a field write:
// a toggle that keeps a distance or mode it does not own, a list, a named
// preset, or a change that also converts another setting. todoVisibleWidth is
// as applySettingsWindowChangeOn documents. It reports whether settings changed.
type settingsChangeFunc func(settings *SettingsSnapshot, change settingsWindowChange, todoVisibleWidth float64) (bool, error)

// settingsSpecialChanges maps each control applySettingsWindowChangeOn does not
// resolve through the tables above to its apply function.
var settingsSpecialChanges = map[string]settingsChangeFunc{
	settingsIDAnimateFootprint:              applyAnimateFootprintChange,
	settingsIDSnapBeforeReachingEdges:       applySnapBeforeReachingEdgesChange,
	settingsIDPreventMissionControlDragging: applyPreventMissionControlDraggingChange,
	settingsIDDoubleClickTitleBar:           applyDoubleClickTitleBarChange,
	settingsIDSelectedCycleSizes:            applySelectedCycleSizesChange,
	settingsIDSubsequentExecutionMode:       applySubsequentExecutionModeChange,
	settingsIDTodoSidebarWidthUnit:          applyTodoSidebarWidthUnitChange,
	settingsIDShortcutPreset:                applyShortcutPresetChange,
	settingsIDRestoreShortcuts:              applyRestoreShortcutsChange,
	settingsIDRestoreDefaults:               applyRestoreShortcutsChange,
	settingsIDLaunchOnLogin:                 refuseLaunchOnLoginChange,
	settingsIDImportRectangleConfig:         refuseControllerChange,
	settingsIDExportRectangleConfig:         refuseControllerChange,
}

// settingsChanged sets *field to value and reports whether it changed.
func settingsChanged[T comparable](field *T, value T) bool {
	if *field == value {
		return false
	}
	*field = value
	return true
}

// parseSettingsBool parses a toggle's value as true or false.
func parseSettingsBool(change settingsWindowChange) (bool, error) {
	value, err := strconv.ParseBool(change.Value)
	if err != nil {
		return false, fmt.Errorf("settings window: %s must be true or false, got %q", change.ID, change.Value)
	}
	return value, nil
}

// parseSettingsNumber parses a number in [lo, hi] and rounds it to a whole number.
func parseSettingsNumber(change settingsWindowChange, lo, hi float64) (float64, error) {
	value, err := strconv.ParseFloat(strings.TrimSpace(change.Value), 64)
	if err != nil || math.IsNaN(value) || value < lo || value > hi {
		return 0, fmt.Errorf("settings window: %s must be a number from %g to %g, got %q", change.ID, lo, hi, change.Value)
	}
	// Sliders move continuously and upstream's fields take whole numbers, so
	// the value written is the whole number shown.
	return math.Round(value), nil
}

// parseSettingsChoice parses a value that must be one of choices.
func parseSettingsChoice(change settingsWindowChange, choices ...int) (int, error) {
	value, err := strconv.Atoi(change.Value)
	if err != nil || !slices.Contains(choices, value) {
		return 0, fmt.Errorf("settings window: unknown %s %q", change.ID, change.Value)
	}
	return value, nil
}

// applySettingsWindowChange applies one window change to settings and reports
// whether they changed. An unknown control or an invalid value is an error and
// leaves settings as they were. Launch on login, import and export are not
// file-only changes and are refused here; the controller runs them itself.
func applySettingsWindowChange(settings *SettingsSnapshot, change settingsWindowChange) (bool, error) {
	return applySettingsWindowChangeOn(settings, change, 0)
}

// applySettingsWindowChangeOn is applySettingsWindowChange with the visible width
// of the Todo display, which converts the Todo width when its unit changes, as
// upstream's TodoManager.changeSidebarWidthUnit does. Zero keeps the number.
func applySettingsWindowChangeOn(settings *SettingsSnapshot, change settingsWindowChange, todoVisibleWidth float64) (bool, error) {
	if action, ok := strings.CutPrefix(change.ID, settingsShortcutPrefix); ok {
		return applySettingsShortcutChange(settings, action, change.Value)
	}
	if key, ok := strings.CutPrefix(change.ID, settingsAppShortcutPrefix); ok {
		return applySettingsAppShortcutChange(settings, key, change.Value)
	}
	if rest, ok := strings.CutPrefix(change.ID, settingsSnapAreaPrefix); ok {
		return applySettingsSnapAreaChange(settings, rest, change.Value)
	}
	if settingsBoolFields[change.ID] {
		value, err := parseSettingsBool(change)
		if err != nil {
			return false, err
		}
		return settingsChanged(settingsField(settings, change.ID).(*bool), value), nil
	}
	if r, ok := settingsNumberFields[change.ID]; ok {
		value, err := parseSettingsNumber(change, r.lo, r.hi)
		if err != nil {
			return false, err
		}
		switch field := settingsField(settings, change.ID).(type) {
		case *float64:
			return settingsChanged(field, value), nil
		case *int:
			return settingsChanged(field, int(value)), nil
		}
		panic("settings window: no number field for " + change.ID)
	}
	if choices, ok := settingsChoiceFields[change.ID]; ok {
		value, err := parseSettingsChoice(change, choices...)
		if err != nil {
			return false, err
		}
		switch field := settingsField(settings, change.ID).(type) {
		case *int:
			return settingsChanged(field, value), nil
		case *todoSide:
			return settingsChanged(field, todoSide(value)), nil
		}
		panic("settings window: no choice field for " + change.ID)
	}
	if apply, ok := settingsSpecialChanges[change.ID]; ok {
		return apply(settings, change, todoVisibleWidth)
	}
	return false, fmt.Errorf("settings window: unknown control %q", change.ID)
}

// applyAnimateFootprintChange turns footprint animation on or off.
func applyAnimateFootprintChange(settings *SettingsSnapshot, change settingsWindowChange, _ float64) (bool, error) {
	on, err := parseSettingsBool(change)
	if err != nil {
		return false, err
	}
	// Upstream keeps a custom multiplier when turning the animation on, and
	// sets 0.75 (the standard duration) only when it was off.
	if on == (settings.FootprintAnimationDurationMultiplier > 0) {
		return false, nil
	}
	settings.FootprintAnimationDurationMultiplier = 0
	if on {
		settings.FootprintAnimationDurationMultiplier = settingsFootprintAnimationOn
	}
	return true, nil
}

// applySnapBeforeReachingEdgesChange turns snapping before reaching edges on or off.
func applySnapBeforeReachingEdgesChange(settings *SettingsSnapshot, change settingsWindowChange, _ float64) (bool, error) {
	on, err := parseSettingsBool(change)
	if err != nil {
		return false, err
	}
	// As upstream, a distance that is already on stays as it is.
	if on == (settings.SnapBeforeReachingEdges > 0) {
		return false, nil
	}
	settings.SnapBeforeReachingEdges = 0
	if on {
		settings.SnapBeforeReachingEdges = settingsSnapBeforeReachingEdgesOn
	}
	return true, nil
}

// applyPreventMissionControlDraggingChange stores the inverse of the control,
// which asks whether to prevent Mission Control dragging.
func applyPreventMissionControlDraggingChange(settings *SettingsSnapshot, change settingsWindowChange, _ float64) (bool, error) {
	prevent, err := parseSettingsBool(change)
	if err != nil {
		return false, err
	}
	return settingsChanged(&settings.MissionControlDragging, !prevent), nil
}

// applyDoubleClickTitleBarChange sets double-click on the title bar to maximize or nothing.
func applyDoubleClickTitleBarChange(settings *SettingsSnapshot, change settingsWindowChange, _ float64) (bool, error) {
	on, err := parseSettingsBool(change)
	if err != nil {
		return false, err
	}
	// Upstream's toggle stores maximize when on; another action that was set
	// counts as on and is kept.
	if on == (settings.DoubleClickTitleBar != "") {
		return false, nil
	}
	settings.DoubleClickTitleBar = ""
	if on {
		settings.DoubleClickTitleBar = "maximize"
	}
	return true, nil
}

// applySelectedCycleSizesChange sets the cycle sizes from a comma-separated list
// of their bits; an empty value selects none.
func applySelectedCycleSizesChange(settings *SettingsSnapshot, change settingsWindowChange, _ float64) (bool, error) {
	bits := 0
	if change.Value != "" {
		for _, part := range strings.Split(change.Value, ",") {
			bit, err := strconv.Atoi(part)
			if err != nil || !slices.ContainsFunc(settingsCycleSizes, func(c settingsCycleSize) bool { return c.bit == bit }) {
				return false, fmt.Errorf("settings window: unknown cycle size %q", part)
			}
			bits |= bit
		}
	}
	return settingsChanged(&settings.SelectedCycleSizes, bits), nil
}

// applySubsequentExecutionModeChange sets the mode used on repeated execution.
func applySubsequentExecutionModeChange(settings *SettingsSnapshot, change settingsWindowChange, _ float64) (bool, error) {
	mode := SubsequentExecutionMode(change.Value)
	if !slices.ContainsFunc(settingsSubsequentModes, func(m settingsModeChoice) bool { return m.mode == mode }) {
		return false, fmt.Errorf("settings window: unknown subsequentExecutionMode %q", change.Value)
	}
	return settingsChanged(&settings.SubsequentExecutionMode, mode), nil
}

// applyTodoSidebarWidthUnitChange changes the Todo width unit, converting the
// width when the Todo display is visible.
func applyTodoSidebarWidthUnitChange(settings *SettingsSnapshot, change settingsWindowChange, todoVisibleWidth float64) (bool, error) {
	value, err := parseSettingsChoice(change, int(todoWidthPixels), int(todoWidthPercent))
	if err != nil {
		return false, err
	}
	unit := todoWidthUnit(value)
	if settings.TodoSidebarWidthUnit == unit {
		return false, nil
	}
	if todoVisibleWidth > 0 {
		settings.TodoSidebarWidth = todoConvertWidth(settings.TodoSidebarWidth, unit, todoVisibleWidth)
	}
	settings.TodoSidebarWidthUnit = unit
	return true, nil
}

// applyShortcutPresetChange replaces the shortcuts with the named preset's.
func applyShortcutPresetChange(settings *SettingsSnapshot, change settingsWindowChange, _ float64) (bool, error) {
	if !slices.ContainsFunc(settingsShortcutPresets, func(p settingsPresetChoice) bool { return p.name == change.Value }) {
		return false, fmt.Errorf("settings window: unknown shortcut preset %q", change.Value)
	}
	shortcuts, err := shortcutPresetShortcuts(change.Value)
	if err != nil {
		return false, err
	}
	next := *settings
	next.ShortcutPreset = change.Value
	next.Shortcuts = shortcuts
	if next.ShortcutPreset == settings.ShortcutPreset && welcomeShortcutsAreDefaults(*settings) {
		return false, nil
	}
	*settings = next
	return true, nil
}

// applyRestoreShortcutsChange restores the default shortcuts. The defaults
// control also resets the other defaults; restoreDefaultShortcuts takes that
// choice from the control ID.
func applyRestoreShortcutsChange(settings *SettingsSnapshot, change settingsWindowChange, _ float64) (bool, error) {
	return restoreDefaultShortcuts(settings, change.ID == settingsIDRestoreDefaults)
}

// refuseLaunchOnLoginChange refuses launch on login, which is applied through the login item.
func refuseLaunchOnLoginChange(_ *SettingsSnapshot, _ settingsWindowChange, _ float64) (bool, error) {
	return false, fmt.Errorf("settings window: launchOnLogin is applied through the login item")
}

// refuseControllerChange refuses import and export, which the controller applies itself.
func refuseControllerChange(_ *SettingsSnapshot, change settingsWindowChange, _ float64) (bool, error) {
	return false, fmt.Errorf("settings window: %s is applied by the controller", change.ID)
}
