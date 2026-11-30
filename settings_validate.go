package main

import (
	"fmt"
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"math"
)

// validateSettings checks a decoded or edited snapshot and returns its
// normalised copy. The checks run in the order of settingsChecks, which decides
// the error reported when several values are bad.
func validateSettings(settings SettingsSnapshot) (SettingsSnapshot, error) {
	for _, check := range settingsChecks {
		if err := check(&settings); err != nil {
			return SettingsSnapshot{}, err
		}
	}
	return settings, nil
}

// settingsChecks validate and normalise a snapshot in place.
var settingsChecks = []func(*SettingsSnapshot) error{
	validateEnumSettings,
	validateTodoSettings,
	validateSnapSettings,
	validateAppSettings,
	validateShortcutSettings,
	validateNumericSettings,
}

// validateEnumSettings covers the preset, the cycle size bits and the display,
// window write and tiling enumerations.
func validateEnumSettings(settings *SettingsSnapshot) error {
	if settings.ShortcutPreset == "" {
		settings.ShortcutPreset = shortcutPresetGo
	}
	if _, err := shortcutPresetShortcuts(settings.ShortcutPreset); err != nil {
		return err
	}
	if settings.SelectedCycleSizes < 0 || settings.SelectedCycleSizes & ^validCycleSizeBits != 0 {
		return fmt.Errorf("selectedCycleSizes must use only non-negative bits 0 through 4")
	}
	switch settings.ScreensOrderedByX {
	case screenOrderingMidX, screenOrderingMinX, screenOrderingYThenMinX:
	default:
		return fmt.Errorf("screensOrderedByX must be one of 1 (midX), 2 (minX), or 3 (yThenMinX); got %d", settings.ScreensOrderedByX)
	}
	// Zero selects the default, as upstream's IntEnumDefault does for a missing value.
	if settings.MoveFixedSizeToEdge == 0 {
		settings.MoveFixedSizeToEdge = int(defaultEdgeAlignment)
	}
	switch edgeAlignment(settings.MoveFixedSizeToEdge) {
	case edgeAlignmentEdgesAndCorners, edgeAlignmentCorners, edgeAlignmentCentered, edgeAlignmentLeadingCorner:
	default:
		return fmt.Errorf("moveFixedSizeToEdge must be one of 1 (edgesAndCorners), 2 (corners), 3 (centered), or 4 (leadingCorner); got %d", settings.MoveFixedSizeToEdge)
	}
	// Zero selects the default, as for moveFixedSizeToEdge. Upstream's IntEnumDefault
	// falls back to disableEnable for a stored value it does not know, so an unknown
	// value is rejected here instead, as screensOrderedByX is.
	if settings.EnhancedUI == 0 {
		settings.EnhancedUI = int(enhancedUIAutomatic)
	}
	switch enhancedUIMode(settings.EnhancedUI) {
	case enhancedUIDisableEnable, enhancedUIDisableOnly, enhancedUIFrontmostDisable, enhancedUIAutomatic:
	default:
		return fmt.Errorf("enhancedUI must be one of 1 (disableEnable), 2 (disableOnly), 3 (frontmostDisable), or 4 (automatic); got %d", settings.EnhancedUI)
	}
	// As upstream's PositiveIntDefault, values below 1 are raised to 1.
	settings.TileRowsMaxWindows = max(1, settings.TileRowsMaxWindows)
	settings.TileColumnsMaxWindows = max(1, settings.TileColumnsMaxWindows)
	// Deliberate difference from upstream, which falls back to horizontal for an
	// unknown value: unknown values are rejected here, like screensOrderedByX.
	switch settings.CornerCycleExpansionAxis {
	case cornerCycleExpansionHorizontal, cornerCycleExpansionVertical, cornerCycleExpansionDisplayOrientation:
	default:
		return fmt.Errorf("cornerCycleExpansionAxis must be 0 (horizontal), 1 (vertical) or 2 (display orientation); got %d", settings.CornerCycleExpansionAxis)
	}
	return nil
}

// validateTodoSettings covers the Todo settings and the application shortcuts.
func validateTodoSettings(settings *SettingsSnapshot) error {
	// An empty value means no Todo application; anything else must be a bundle identifier.
	if settings.TodoApplication != "" && !validBundleID(settings.TodoApplication) {
		return fmt.Errorf("todoApplication must be empty or a bundle identifier without surrounding whitespace")
	}
	if err := validateLength("todoSidebarWidth", settings.TodoSidebarWidth); err != nil {
		return err
	}
	// Zero selects the default, as upstream's IntEnumDefault falls back to its
	// default for a stored value that is not an upstream raw value.
	if settings.TodoSidebarWidthUnit == 0 {
		settings.TodoSidebarWidthUnit = todoWidthPixels
	}
	switch settings.TodoSidebarWidthUnit {
	case todoWidthPixels, todoWidthPercent:
	default:
		return fmt.Errorf("todoSidebarWidthUnit must be one of 1 (pixels) or 2 (percent); got %d", settings.TodoSidebarWidthUnit)
	}
	if settings.TodoSidebarSide == 0 {
		settings.TodoSidebarSide = todoSideRight
	}
	switch settings.TodoSidebarSide {
	case todoSideRight, todoSideLeft:
	default:
		return fmt.Errorf("todoSidebarSide must be one of 1 (right) or 2 (left); got %d", settings.TodoSidebarSide)
	}
	for _, key := range []string{"toggleTodo", "reflowTodo", "toggleStackBadge"} {
		shortcut := settingsField(settings, key).(**Shortcut)
		valid, err := validateTodoShortcut(key, *shortcut, settings.AllowAnyShortcut)
		if err != nil {
			return err
		}
		*shortcut = valid
	}
	return nil
}

// validateSnapSettings covers drag snapping and its preview.
func validateSnapSettings(settings *SettingsSnapshot) error {
	for _, key := range []string{"snapEdgeMarginTop", "snapEdgeMarginBottom", "snapEdgeMarginLeft", "snapEdgeMarginRight",
		"cornerSnapAreaSize", "shortEdgeSnapAreaSize", "snapBeforeReachingEdges", "missionControlDraggingAllowedOffscreenDistance"} {
		if err := validateLength(key, *settingsField(settings, key).(*float64)); err != nil {
			return err
		}
	}
	if settings.MissionControlDraggingDisallowedDuration < 0 {
		return fmt.Errorf("missionControlDraggingDisallowedDuration must not be negative; got %d", settings.MissionControlDraggingDisallowedDuration)
	}
	// NaN fails both comparisons, so it is rejected with the out-of-range values.
	// A nil pointer is unset and is not checked.
	if settings.FootprintAlpha != nil && !(*settings.FootprintAlpha >= 0 && *settings.FootprintAlpha <= 1) {
		return fmt.Errorf("footprintAlpha must be a number from 0 to 1; got %v", *settings.FootprintAlpha)
	}
	if border := settings.FootprintBorderWidth; border != nil {
		if err := validateLength("footprintBorderWidth", *border); err != nil {
			return err
		}
	}
	switch settings.BlurAppearance {
	case blurAppearanceSystem, blurAppearanceLight, blurAppearanceDark:
	default:
		return fmt.Errorf("blurAppearance must be one of 0 (system), 1 (light), or 2 (dark); got %d", settings.BlurAppearance)
	}
	if settings.FootprintColor != nil {
		for _, component := range []struct {
			name  string
			value float64
		}{
			{"red", settings.FootprintColor.Red},
			{"green", settings.FootprintColor.Green},
			{"blue", settings.FootprintColor.Blue},
			{"alpha", settings.FootprintColor.Alpha},
		} {
			if !(component.value >= 0 && component.value <= 1) {
				return fmt.Errorf("footprintColor.%s must be a number from 0 to 1; got %v", component.name, component.value)
			}
		}
	}
	// Only the twelve snap areas named by snaparea.Option may be ignored.
	if settings.IgnoredSnapAreas < 0 || snaparea.Option(settings.IgnoredSnapAreas)&^snaparea.AllOptions != 0 {
		return fmt.Errorf("ignoredSnapAreas must be a bitmask of the twelve snap areas (bits 0 through 11); got %d", settings.IgnoredSnapAreas)
	}
	// Zero means no modifiers are required. Otherwise the flags must be a subset
	// of the device-independent mask, which is how upstream compares them.
	if settings.SnapModifiers < 0 || settings.SnapModifiers&^deviceIndependentModifierMask != 0 {
		return fmt.Errorf("snapModifiers must be zero or device-independent modifier flags within 0x%x; got %d", deviceIndependentModifierMask, settings.SnapModifiers)
	}
	for _, area := range []struct {
		key         string
		orientation snaparea.Orientation
	}{{"landscapeSnapAreas", snaparea.OrientationLandscape}, {"portraitSnapAreas", snaparea.OrientationPortrait}} {
		areas := settingsField(settings, area.key).(*map[snaparea.Directional]snaparea.Config)
		valid, err := validateSnapAreaMap(area.key, *areas, area.orientation)
		if err != nil {
			return err
		}
		*areas = valid
	}
	return nil
}

// validateAppSettings covers the bundle identifier lists and the settings that
// name an action.
func validateAppSettings(settings *SettingsSnapshot) error {
	if err := validateBundleIDKeys(settings, "disabledApps"); err != nil {
		return err
	}
	// An alias is stored under its canonical name, which the Rectangle export needs.
	if name := settings.DoubleClickTitleBar; name != "" && name != "restore" {
		def, ok := LookupAction(name)
		if !ok {
			return fmt.Errorf("doubleClickTitleBar must be an action name or empty; unknown action %q", name)
		}
		settings.DoubleClickTitleBar = def.Name
	}
	if err := validateBundleIDKeys(settings, "doubleClickTitleBarIgnoredApps", "fullIgnoreBundleIds",
		"systemWideMouseDownApps", "directAnimationNativeResizeApps", "doubleClickToolBarIgnoredApps"); err != nil {
		return err
	}
	if settings.SystemWideMouseDown != nil {
		value := *settings.SystemWideMouseDown
		settings.SystemWideMouseDown = &value
	}
	// An empty value turns the feature off; anything else must name a single-window
	// action, and is stored in its CLI form.
	if settings.NewWindowAction != "" {
		name, ok := newWindowActionName(settings.NewWindowAction)
		if !ok {
			return fmt.Errorf("newWindowAction must be a single-window action name or empty; unsupported value %q", settings.NewWindowAction)
		}
		settings.NewWindowAction = name
	}
	return nil
}

// validateShortcutSettings covers the repeat mode and the shortcut list.
func validateShortcutSettings(settings *SettingsSnapshot) error {
	mode := settings.SubsequentExecutionMode
	switch mode {
	case SubsequentNone, SubsequentResize, SubsequentSwitchSides, SubsequentCycleMonitor, SubsequentResizeAndCycleQuadrants, SubsequentAcrossMonitor, SubsequentAcrossAndResize:
	default:
		return fmt.Errorf("unsupported subsequentExecutionMode %q", mode)
	}
	shortcuts, err := validateShortcuts(settings.Shortcuts)
	if err != nil {
		return err
	}
	if !settings.AllowAnyShortcut {
		if err := requireShortcutModifiers(shortcuts); err != nil {
			return err
		}
	}
	settings.Shortcuts = shortcuts
	return nil
}

// validateNumericSettings covers sizes, gaps, steps and split ratios.
func validateNumericSettings(settings *SettingsSnapshot) error {
	for _, dim := range []struct {
		name  string
		value float64
	}{{"specifiedWidth", settings.SpecifiedWidth}, {"specifiedHeight", settings.SpecifiedHeight}} {
		if err := validateFinite(dim.name, dim.value); err != nil {
			return err
		}
		if dim.value <= 0 {
			return fmt.Errorf("%s must be greater than zero", dim.name)
		}
	}
	for _, key := range []string{"almostMaximizeWidth", "almostMaximizeHeight", "sizeOffset", "widthStepSize", "cascadeAllDeltaSize", "minimumWindowWidth", "minimumWindowHeight",
		"screenEdgeGapTop", "screenEdgeGapBottom", "screenEdgeGapLeft", "screenEdgeGapRight", "screenEdgeGapTopNotch",
		"gapSize", "cyclingOverlapOffsetSize", "stageSize", "footprintAnimationDurationMultiplier"} {
		if err := validateFinite(key, *settingsField(settings, key).(*float64)); err != nil {
			return err
		}
	}
	// Deliberate difference from upstream: its settings UI clamps to at least 1,
	// but a negative step here would invert larger-width and smaller-width.
	if settings.WidthStepSize < 0 {
		return fmt.Errorf("widthStepSize must not be negative")
	}
	if settings.FootprintAnimationDurationMultiplier < 0 {
		return fmt.Errorf("footprintAnimationDurationMultiplier must not be negative")
	}
	if settings.CascadeAllDeltaSize < 0 {
		return fmt.Errorf("cascadeAllDeltaSize must not be negative")
	}
	if settings.StageSize < 0 {
		return fmt.Errorf("stageSize must not be negative")
	}
	for _, split := range []struct {
		name  string
		value float64
	}{{"horizontalSplitRatio", settings.HorizontalSplitRatio}, {"verticalSplitRatio", settings.VerticalSplitRatio}} {
		// Zero selects the default 50, as upstream's FloatDefault does.
		if split.value == 0 {
			continue
		}
		if math.IsNaN(split.value) || math.IsInf(split.value, 0) || split.value < 1 || split.value > 99 {
			return fmt.Errorf("%s must be 0 (default 50) or a number from 1 to 99", split.name)
		}
	}
	return nil
}
