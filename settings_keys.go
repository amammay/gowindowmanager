package main

import (
	"encoding/json"
	"reflect"
	"strings"
)

// settingsKey describes one preference of the versioned settings document. Its
// Go field is the SettingsSnapshot field with the same JSON name, whose type
// selects how the value is decoded; DefaultSettings holds its default, and
// EncodeSettings writes it from the versionedSettingsDocument field of the same
// Go name.
type settingsKey struct {
	key string
	// rect is the Rectangle import and export conversion of the upstream
	// preference of the same name. Zero means it is not a Rectangle default.
	rect rectangleValueKind
	// manual marks a key that decodeSettingsShortcuts decodes.
	manual bool
	// decode replaces the decoding selected by the field type.
	decode func(*SettingsSnapshot, json.RawMessage) error
	// export replaces the field value as the value exported to Rectangle.
	export func(SettingsSnapshot) any
}

// settingsKeys lists every preference once. The order is the order in which a
// versioned document is decoded, so it decides which error is reported when
// several values are bad.
var settingsKeys = []settingsKey{
	{key: "shortcutPreset", manual: true},
	{key: "shortcuts", manual: true},
	{key: "allowAnyShortcut", rect: rectBool},
	{key: "repeatedMaximizeRestoresPrevious", rect: rectBool},
	{key: "subsequentExecutionMode", rect: rectSubsequentMode, decode: decodeSubsequentModeKey},
	{key: "specifiedWidth", rect: rectFloat},
	{key: "specifiedHeight", rect: rectFloat},
	{key: "almostMaximizeWidth", rect: rectFloat},
	{key: "almostMaximizeHeight", rect: rectFloat},
	{key: "sizeOffset", rect: rectFloat},
	{key: "widthStepSize", rect: rectFloat},
	{key: "cascadeAllDeltaSize", rect: rectFloat},
	{key: "horizontalSplitRatio", rect: rectFloat},
	{key: "verticalSplitRatio", rect: rectFloat},
	{key: "minimumWindowWidth", rect: rectDouble},
	{key: "minimumWindowHeight", rect: rectDouble},
	{key: "curtainChangeSize", rect: rectOptionalBool},
	{key: "smallerShrinksMaximizedHeight", rect: rectBool},
	{key: "centeredDirectionalMove", rect: rectOptionalBool},
	{key: "resizeOnDirectionalMove", rect: rectBool},
	{key: "centerHalfCycles", rect: rectOptionalBool},
	{key: "selectedCycleSizes", rect: rectCycleSizes, decode: decodeCycleSizesKey},
	{key: "thirdsAndFourthsAcrossDisplays", rect: rectOptionalBool},
	{key: "verticalSixthsCycleTwelfths", rect: rectOptionalBool},
	{key: "halvesPreserveOtherAxisSize", rect: rectBool},
	{key: "cooperativeCornerResize", rect: rectBool},
	{key: "cornerCycleExpansionAxis", rect: rectInt},
	{key: "traverseSingleScreen", rect: rectOptionalBool},
	{key: "attemptMatchOnNextPrevDisplay", rect: rectOptionalBool},
	{key: "centerAcrossDisplays", rect: rectOptionalBool},
	{key: "useCursorScreenDetection", rect: rectBool},
	{key: "moveCursor", rect: rectOptionalBool},
	{key: "moveCursorAcrossDisplays", rect: rectOptionalBool},
	{key: "ignoreShortcutsInMissionControl", rect: rectBool},
	{key: "autoMaximize", rect: rectOptionalBool},
	{key: "combinedDisplayMode", rect: rectOptionalBool},
	{key: "screensOrderedByX", rect: rectInt},
	{key: "moveFixedSizeToEdge", rect: rectInt},
	{key: "enhancedUI", rect: rectEnhancedUI},
	{key: "cyclingOverlapOffsetSize", rect: rectFloat},
	{key: "cyclingOverlapMaxCascade", rect: rectInt},
	{key: "stackSameSizeOnly", rect: rectOptionalBool},
	{key: "cyclingOverlapOffset", rect: rectOptionalBool},
	{key: "tileRowsMaxWindows", rect: rectInt},
	{key: "tileColumnsMaxWindows", rect: rectInt},
	{key: "screenEdgeGapTop", rect: rectFloat},
	{key: "screenEdgeGapBottom", rect: rectFloat},
	{key: "screenEdgeGapLeft", rect: rectFloat},
	{key: "screenEdgeGapRight", rect: rectFloat},
	{key: "screenEdgeGapTopNotch", rect: rectDouble},
	{key: "screenEdgeGapsOnMainScreenOnly", rect: rectBool},
	{key: "stageSize", rect: rectFloat},
	{key: "gapSize", rect: rectFloat},
	{key: "footprintAnimationDurationMultiplier", rect: rectFloat},
	{key: "skipGapTopEdge", rect: rectBool},
	{key: "applyGapsToMaximize", rect: rectOptionalBool},
	{key: "applyGapsToMaximizeHeight", rect: rectOptionalBool},
	{key: "ignoreMenuBar", rect: rectOptionalBool},
	{key: "alwaysAccountForStage", rect: rectOptionalBool},
	{key: "dragFromStage", rect: rectOptionalBool},
	{key: "disabledApps", rect: rectDisabledApps},
	{key: "doubleClickTitleBar", rect: rectTitleBarAction},
	{key: "doubleClickTitleBarRestore", rect: rectOptionalBool},
	{key: "doubleClickTitleBarIgnoredApps", rect: rectDisabledApps},
	{key: "fullIgnoreBundleIds", rect: rectBundleIDList},
	{key: "doubleClickToolBarIgnoredApps", rect: rectDisabledApps},
	{key: "greenButtonOverride", rect: rectBool},
	{key: "mouseButtonShortcutsUseWindowUnderCursor", rect: rectBool},
	{key: "newWindowAction", rect: rectNewWindowAction},
	{key: "todo", rect: rectOptionalBool},
	{key: "todoMode", rect: rectBool},
	{key: "stackBadge", rect: rectOptionalBool},
	{key: "showMinimumWindowSizeWarning", rect: rectOptionalBool},
	{key: "todoApplication", rect: rectString},
	{key: "todoSidebarWidth", rect: rectFloat},
	{key: "todoSidebarWidthUnit", rect: rectInt, export: func(s SettingsSnapshot) any { return int(s.TodoSidebarWidthUnit) }},
	{key: "todoSidebarSide", rect: rectInt, export: func(s SettingsSnapshot) any { return int(s.TodoSidebarSide) }},
	{key: "toggleTodo"},
	{key: "reflowTodo"},
	{key: "toggleStackBadge"},
	{key: "windowSnapping", rect: rectOptionalBool},
	{key: "missionControlDragging", rect: rectOptionalBool},
	{key: "sixthsSnapArea", rect: rectOptionalBool},
	{key: "unsnapRestore", rect: rectOptionalBool},
	{key: "unsnapRestoreFromSizeChange", rect: rectOptionalBool},
	{key: "ignoreDragSnapToo", rect: rectOptionalBool},
	{key: "obtainWindowOnClick", rect: rectOptionalBool},
	{key: "footprintFade", rect: rectOptionalBool},
	{key: "footprintBlur", rect: rectBool},
	{key: "hapticFeedbackOnSnap", rect: rectOptionalBool},
	{key: "showAllActionsInMenu", rect: rectOptionalBool},
	{key: "showAdditionalSizesInMenu", rect: rectOptionalBool},
	{key: "launchOnLogin", rect: rectBool},
	{key: "hideMenubarIcon", rect: rectBool},
	{key: "relaunchOpensMenu", rect: rectBool},
	{key: "wasWelcomeDisplayed", rect: rectBool},
	{key: "experimentalWindowAnimations", rect: rectBool},
	{key: "snapEdgeMarginTop", rect: rectFloat},
	{key: "snapEdgeMarginBottom", rect: rectFloat},
	{key: "snapEdgeMarginLeft", rect: rectFloat},
	{key: "snapEdgeMarginRight", rect: rectFloat},
	{key: "cornerSnapAreaSize", rect: rectFloat},
	{key: "shortEdgeSnapAreaSize", rect: rectFloat},
	{key: "snapBeforeReachingEdges", rect: rectDouble},
	{key: "missionControlDraggingAllowedOffscreenDistance", rect: rectFloat},
	{key: "ignoredSnapAreas", rect: rectInt},
	{key: "snapModifiers", rect: rectInt},
	{key: "missionControlDraggingDisallowedDuration", rect: rectInt},
	{key: "landscapeSnapAreas", rect: rectSnapAreas},
	{key: "portraitSnapAreas", rect: rectSnapAreas},
	{key: "footprintAlpha", rect: rectDouble, export: func(s SettingsSnapshot) any { return effectiveFootprintAlpha(s, s.FootprintBlur) }},
	{key: "footprintBorderWidth", rect: rectFloat, export: func(s SettingsSnapshot) any { return effectiveFootprintBorderWidth(s, s.FootprintBlur) }},
	{key: "blurAppearance", rect: rectBlurAppearance},
	{key: "footprintColor", rect: rectFootprintColor},
	{key: "systemWideMouseDown", rect: rectOptionalBool},
	{key: "systemWideMouseDownApps", rect: rectDisabledApps},
	{key: "directAnimationNativeResizeApps", rect: rectDisabledApps},
}

// settingsFieldIndex maps a JSON name to its SettingsSnapshot field.
var settingsFieldIndex = jsonFieldIndex(reflect.TypeOf(SettingsSnapshot{}))

func jsonFieldIndex(typ reflect.Type) map[string]int {
	index := make(map[string]int, typ.NumField())
	for i := range typ.NumField() {
		name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
		index[name] = i
	}
	return index
}

// settingsField returns a pointer to the field of s that holds key. It panics
// for a name that is not a SettingsSnapshot key.
func settingsField(s *SettingsSnapshot, key string) any {
	i, ok := settingsFieldIndex[key]
	if !ok {
		panic("no settings field for " + key)
	}
	return reflect.ValueOf(s).Elem().Field(i).Addr().Interface()
}
