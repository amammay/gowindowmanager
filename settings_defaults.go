package main

// defaultTodoSidebarWidth is upstream's todoSidebarWidth default, in pixels.
const defaultTodoSidebarWidth = 400

// Upstream's snap-edge defaults, in points, from Config/Defaults.swift.
const (
	defaultSnapEdgeMargin         = 5
	defaultCornerSnapAreaSize     = 20
	defaultShortEdgeSnapAreaSize  = 145
	deviceIndependentModifierMask = 0xffff0000 // NSEventModifierFlagDeviceIndependentFlagsMask
)

// DefaultSettings is the single source of defaults for legacy and versioned
// settings documents, as well as the listener's built-in configuration.
func DefaultSettings() SettingsSnapshot {
	return SettingsSnapshot{
		Shortcuts:                       []Shortcut{{"Left", []string{"Control", "Option"}, "left-half", nil}, {"Right", []string{"Control", "Option"}, "right-half", nil}, {"Return", []string{"Control", "Option"}, "maximize", nil}},
		ShortcutPreset:                  shortcutPresetGo,
		SubsequentExecutionMode:         SubsequentNone,
		SelectedCycleSizes:              defaultCycleSizeBits,
		SpecifiedWidth:                  1680,
		SpecifiedHeight:                 1050,
		WidthStepSize:                   resizeWidthStep,
		CascadeAllDeltaSize:             defaultCascadeDelta,
		HorizontalSplitRatio:            defaultSplitPercent,
		VerticalSplitRatio:              defaultSplitPercent,
		MinimumWindowWidth:              defaultMinimumWindowFraction,
		MinimumWindowHeight:             defaultMinimumWindowFraction,
		CurtainChangeSize:               true,
		StageSize:                       defaultStageSize,
		DragFromStage:                   true,
		CenteredDirectionalMove:         true,
		AutoMaximize:                    true,
		IgnoreShortcutsInMissionControl: true,
		ApplyGapsToMaximize:             true,
		ApplyGapsToMaximizeHeight:       true,
		ScreenEdgeGapTopNotch:           -1,
		ScreensOrderedByX:               screenOrderingYThenMinX,
		MoveFixedSizeToEdge:             int(defaultEdgeAlignment),
		EnhancedUI:                      int(enhancedUIAutomatic),
		TileRowsMaxWindows:              defaultTileMaxWindows,
		TileColumnsMaxWindows:           defaultTileMaxWindows,
		DisabledApps:                    []string{},
		DoubleClickTitleBarRestore:      true,
		DoubleClickTitleBarIgnoredApps:  []string{},
		DoubleClickToolBarIgnoredApps:   []string{"epp.package.java"},
		CyclingOverlapOffsetSize:        defaultCyclingOverlapOffsetSize,
		CyclingOverlapMaxCascade:        defaultCyclingOverlapMaxCascade,
		TodoSidebarWidth:                defaultTodoSidebarWidth,
		TodoSidebarWidthUnit:            todoWidthPixels,
		TodoSidebarSide:                 todoSideRight,
		TodoToggleShortcut:              &Shortcut{Key: "B", Modifiers: []string{"Control", "Option"}},
		TodoReflowShortcut:              &Shortcut{Key: "N", Modifiers: []string{"Control", "Option"}},
		WindowSnapping:                  true,
		MissionControlDragging:          true,
		MissionControlDraggingAllowedOffscreenDistance: 25,
		MissionControlDraggingDisallowedDuration:       250,
		SnapEdgeMarginTop:                              defaultSnapEdgeMargin,
		SnapEdgeMarginBottom:                           defaultSnapEdgeMargin,
		SnapEdgeMarginLeft:                             defaultSnapEdgeMargin,
		SnapEdgeMarginRight:                            defaultSnapEdgeMargin,
		CornerSnapAreaSize:                             defaultCornerSnapAreaSize,
		ShortEdgeSnapAreaSize:                          defaultShortEdgeSnapAreaSize,
		UnsnapRestore:                                  true,
		UnsnapRestoreFromSizeChange:                    true,
		IgnoreDragSnapToo:                              true,
		FullIgnoreBundleIds:                            defaultFullIgnoreBundleIds(),
		ObtainWindowOnClick:                            true,
		FootprintFade:                                  true,
		BlurAppearance:                                 blurAppearanceSystem,
		SystemWideMouseDownApps:                        defaultSystemWideMouseDownApps(),
		DirectAnimationNativeResizeApps:                defaultDirectAnimationNativeResizeApps(),
	}
}

// defaultDirectAnimationNativeResizeApps is upstream's directAnimationNativeResizeApps
// default. Each call returns a new slice.
func defaultDirectAnimationNativeResizeApps() []string {
	return []string{"com.colliderli.iina"}
}

// defaultSystemWideMouseDownApps is upstream's systemWideMouseDownApps default. It
// is a set, so it is kept in the sorted order that Rectangle stores it in, which
// makes an export and import round trip exact. Each call returns a new slice.
func defaultSystemWideMouseDownApps() []string {
	return []string{"com.microsoft.teams2", "org.languagetool.desktop"}
}

// defaultFullIgnoreBundleIds is upstream's fullIgnoreBundleIds default, in
// upstream's order. Each call returns a new slice.
func defaultFullIgnoreBundleIds() []string {
	return []string{
		"com.install4j",
		"com.mathworks.matlab",
		"com.live2d.cubism.CECubismEditorApp",
		"com.aquafold.datastudio.DataStudio",
		"com.adobe.illustrator",
		"com.adobe.AfterEffects",
	}
}

// defaultCyclingOverlapOffsetSize and defaultCyclingOverlapMaxCascade are
// upstream's cyclingOverlapOffsetSize and cyclingOverlapMaxCascade defaults.
const (
	defaultCyclingOverlapOffsetSize = 11
	defaultCyclingOverlapMaxCascade = 1
)

// defaultTileMaxWindows is the default tileRowsMaxWindows and
// tileColumnsMaxWindows value, as upstream's PositiveIntDefault.
const defaultTileMaxWindows = 3
