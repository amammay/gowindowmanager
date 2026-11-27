package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// renameSettingsFile is the rename used to publish a settings temp file. It is
// a variable so tests can force the failure path.
var renameSettingsFile = os.Rename

// versionedSettingsDocument is the on-disk shape emitted by EncodeSettings.
// Field order matches the documented versioned settings layout.
type versionedSettingsDocument struct {
	Version                          int                     `json:"version"`
	Shortcuts                        []Shortcut              `json:"shortcuts"`
	ShortcutPreset                   string                  `json:"shortcutPreset,omitempty"`
	AllowAnyShortcut                 bool                    `json:"allowAnyShortcut"`
	RepeatedMaximizeRestoresPrevious bool                    `json:"repeatedMaximizeRestoresPrevious"`
	SubsequentExecutionMode          SubsequentExecutionMode `json:"subsequentExecutionMode"`
	SpecifiedWidth                   float64                 `json:"specifiedWidth"`
	SpecifiedHeight                  float64                 `json:"specifiedHeight"`
	AlmostMaximizeWidth              float64                 `json:"almostMaximizeWidth"`
	AlmostMaximizeHeight             float64                 `json:"almostMaximizeHeight"`
	SizeOffset                       float64                 `json:"sizeOffset"`
	WidthStepSize                    float64                 `json:"widthStepSize"`
	CascadeAllDeltaSize              float64                 `json:"cascadeAllDeltaSize"`
	HorizontalSplitRatio             float64                 `json:"horizontalSplitRatio"`
	VerticalSplitRatio               float64                 `json:"verticalSplitRatio"`
	MinimumWindowWidth               float64                 `json:"minimumWindowWidth"`
	MinimumWindowHeight              float64                 `json:"minimumWindowHeight"`
	CurtainChangeSize                bool                    `json:"curtainChangeSize"`
	SmallerShrinksMaximizedHeight    bool                    `json:"smallerShrinksMaximizedHeight"`
	CenteredDirectionalMove          bool                    `json:"centeredDirectionalMove"`
	ResizeOnDirectionalMove          bool                    `json:"resizeOnDirectionalMove"`
	CenterHalfCycles                 bool                    `json:"centerHalfCycles"`
	SelectedCycleSizes               int                     `json:"selectedCycleSizes"`
	ThirdsAndFourthsAcrossDisplays   bool                    `json:"thirdsAndFourthsAcrossDisplays"`
	VerticalSixthsCycleTwelfths      bool                    `json:"verticalSixthsCycleTwelfths"`
	HalvesPreserveOtherAxisSize      bool                    `json:"halvesPreserveOtherAxisSize"`
	CornerCycleExpansionAxis         int                     `json:"cornerCycleExpansionAxis"`
	CooperativeCornerResize          bool                    `json:"cooperativeCornerResize"`
	TraverseSingleScreen             bool                    `json:"traverseSingleScreen"`
	AttemptMatchOnNextPrevDisplay    bool                    `json:"attemptMatchOnNextPrevDisplay"`
	CenterAcrossDisplays             bool                    `json:"centerAcrossDisplays"`
	UseCursorScreenDetection         bool                    `json:"useCursorScreenDetection"`
	MoveCursor                       bool                    `json:"moveCursor"`
	MoveCursorAcrossDisplays         bool                    `json:"moveCursorAcrossDisplays"`
	IgnoreShortcutsInMissionControl  bool                    `json:"ignoreShortcutsInMissionControl"`
	AutoMaximize                     bool                    `json:"autoMaximize"`
	CombinedDisplayMode              bool                    `json:"combinedDisplayMode"`
	ScreensOrderedByX                int                     `json:"screensOrderedByX"`
	MoveFixedSizeToEdge              int                     `json:"moveFixedSizeToEdge"`
	EnhancedUI                       int                     `json:"enhancedUI"`
	TileRowsMaxWindows               int                     `json:"tileRowsMaxWindows"`
	TileColumnsMaxWindows            int                     `json:"tileColumnsMaxWindows"`
	ScreenEdgeGapTop                 float64                 `json:"screenEdgeGapTop"`
	ScreenEdgeGapBottom              float64                 `json:"screenEdgeGapBottom"`
	ScreenEdgeGapLeft                float64                 `json:"screenEdgeGapLeft"`
	ScreenEdgeGapRight               float64                 `json:"screenEdgeGapRight"`
	ScreenEdgeGapsOnMainScreenOnly   bool                    `json:"screenEdgeGapsOnMainScreenOnly"`
	ScreenEdgeGapTopNotch            float64                 `json:"screenEdgeGapTopNotch"`
	IgnoreMenuBar                    bool                    `json:"ignoreMenuBar"`
	StageSize                        float64                 `json:"stageSize"`
	AlwaysAccountForStage            bool                    `json:"alwaysAccountForStage"`
	DragFromStage                    bool                    `json:"dragFromStage"`
	GapSize                          float64                 `json:"gapSize"`
	SkipGapTopEdge                   bool                    `json:"skipGapTopEdge"`
	ApplyGapsToMaximize              bool                    `json:"applyGapsToMaximize"`
	ApplyGapsToMaximizeHeight        bool                    `json:"applyGapsToMaximizeHeight"`
	DisabledApps                     []string                `json:"disabledApps"`
	DoubleClickTitleBar              string                  `json:"doubleClickTitleBar"`
	DoubleClickTitleBarRestore       bool                    `json:"doubleClickTitleBarRestore"`
	DoubleClickTitleBarIgnoredApps   []string                `json:"doubleClickTitleBarIgnoredApps"`
	DoubleClickToolBarIgnoredApps    []string                `json:"doubleClickToolBarIgnoredApps"`
	GreenButtonOverride              bool                    `json:"greenButtonOverride"`

	MouseButtonShortcutsUseWindowUnderCursor bool `json:"mouseButtonShortcutsUseWindowUnderCursor"`

	NewWindowAction                                string               `json:"newWindowAction"`
	CyclingOverlapOffsetSize                       float64              `json:"cyclingOverlapOffsetSize"`
	CyclingOverlapMaxCascade                       int                  `json:"cyclingOverlapMaxCascade"`
	StackSameSizeOnly                              bool                 `json:"stackSameSizeOnly"`
	StackBadge                                     bool                 `json:"stackBadge"`
	StackBadgeToggleShortcut                       todoShortcutDocument `json:"toggleStackBadge"`
	ShowMinimumWindowSizeWarning                   bool                 `json:"showMinimumWindowSizeWarning"`
	CyclingOverlapOffset                           bool                 `json:"cyclingOverlapOffset"`
	Todo                                           bool                 `json:"todo"`
	TodoMode                                       bool                 `json:"todoMode"`
	TodoApplication                                string               `json:"todoApplication"`
	TodoSidebarWidth                               float64              `json:"todoSidebarWidth"`
	TodoSidebarWidthUnit                           todoWidthUnit        `json:"todoSidebarWidthUnit"`
	TodoSidebarSide                                todoSide             `json:"todoSidebarSide"`
	TodoToggleShortcut                             todoShortcutDocument `json:"toggleTodo"`
	TodoReflowShortcut                             todoShortcutDocument `json:"reflowTodo"`
	WindowSnapping                                 bool                 `json:"windowSnapping"`
	SnapEdgeMarginTop                              float64              `json:"snapEdgeMarginTop"`
	SnapEdgeMarginBottom                           float64              `json:"snapEdgeMarginBottom"`
	SnapEdgeMarginLeft                             float64              `json:"snapEdgeMarginLeft"`
	SnapEdgeMarginRight                            float64              `json:"snapEdgeMarginRight"`
	CornerSnapAreaSize                             float64              `json:"cornerSnapAreaSize"`
	ShortEdgeSnapAreaSize                          float64              `json:"shortEdgeSnapAreaSize"`
	SnapBeforeReachingEdges                        float64              `json:"snapBeforeReachingEdges"`
	IgnoredSnapAreas                               int                  `json:"ignoredSnapAreas"`
	MissionControlDragging                         bool                 `json:"missionControlDragging"`
	MissionControlDraggingAllowedOffscreenDistance float64              `json:"missionControlDraggingAllowedOffscreenDistance"`
	MissionControlDraggingDisallowedDuration       int                  `json:"missionControlDraggingDisallowedDuration"`
	SixthsSnapArea                                 bool                 `json:"sixthsSnapArea"`
	SnapModifiers                                  int                  `json:"snapModifiers"`
	UnsnapRestore                                  bool                 `json:"unsnapRestore"`
	UnsnapRestoreFromSizeChange                    bool                 `json:"unsnapRestoreFromSizeChange"`
	IgnoreDragSnapToo                              bool                 `json:"ignoreDragSnapToo"`
	FullIgnoreBundleIds                            []string             `json:"fullIgnoreBundleIds"`
	ObtainWindowOnClick                            bool                 `json:"obtainWindowOnClick"`
	HapticFeedbackOnSnap                           bool                 `json:"hapticFeedbackOnSnap"`
	ShowAllActionsInMenu                           bool                 `json:"showAllActionsInMenu"`
	ShowAdditionalSizesInMenu                      bool                 `json:"showAdditionalSizesInMenu"`
	LaunchOnLogin                                  bool                 `json:"launchOnLogin"`
	HideMenubarIcon                                bool                 `json:"hideMenubarIcon"`
	RelaunchOpensMenu                              bool                 `json:"relaunchOpensMenu"`
	WasWelcomeDisplayed                            bool                 `json:"wasWelcomeDisplayed"`
	// The snap-area maps are omitted when unconfigured. A configured empty map is
	// written as {}, which Go's omitempty would drop, so they are raw JSON.
	LandscapeSnapAreas json.RawMessage `json:"landscapeSnapAreas,omitempty"`
	PortraitSnapAreas  json.RawMessage `json:"portraitSnapAreas,omitempty"`
	// The footprint alpha and border width are omitted when unset, as upstream
	// stores no value for them, and so is the footprint color.
	FootprintAlpha       *float64        `json:"footprintAlpha,omitempty"`
	FootprintBorderWidth *float64        `json:"footprintBorderWidth,omitempty"`
	FootprintColor       *footprintColor `json:"footprintColor,omitempty"`
	FootprintFade        bool            `json:"footprintFade"`
	FootprintBlur        bool            `json:"footprintBlur"`
	BlurAppearance       int             `json:"blurAppearance"`
	// SystemWideMouseDown is omitted when not set, which is upstream's notSet.
	SystemWideMouseDown     *bool    `json:"systemWideMouseDown,omitempty"`
	SystemWideMouseDownApps []string `json:"systemWideMouseDownApps"`
	// The window animation settings are written in full, as the other versioned settings are.
	ExperimentalWindowAnimations         bool     `json:"experimentalWindowAnimations"`
	FootprintAnimationDurationMultiplier float64  `json:"footprintAnimationDurationMultiplier"`
	DirectAnimationNativeResizeApps      []string `json:"directAnimationNativeResizeApps"`
}

// EncodeSettings validates settings and returns the versioned, indented JSON
// document that DecodeSettings accepts. Invalid snapshots are rejected.
func EncodeSettings(settings SettingsSnapshot) ([]byte, error) {
	valid, err := validateSettings(settings)
	if err != nil {
		return nil, err
	}
	encodedPreset := valid.ShortcutPreset
	if encodedPreset == shortcutPresetGo {
		encodedPreset = "" // Preserve the pre-preset versioned document for standard Go defaults.
	}
	landscapeSnapAreas, err := snapAreaMapJSON(valid.LandscapeSnapAreas)
	if err != nil {
		return nil, err
	}
	portraitSnapAreas, err := snapAreaMapJSON(valid.PortraitSnapAreas)
	if err != nil {
		return nil, err
	}
	doc := versionedSettingsDocument{
		Version:                          CurrentSettingsVersion,
		Shortcuts:                        valid.Shortcuts,
		ShortcutPreset:                   encodedPreset,
		AllowAnyShortcut:                 valid.AllowAnyShortcut,
		RepeatedMaximizeRestoresPrevious: valid.RepeatedMaximizeRestoresPrevious,
		SubsequentExecutionMode:          valid.SubsequentExecutionMode,
		SpecifiedWidth:                   valid.SpecifiedWidth,
		SpecifiedHeight:                  valid.SpecifiedHeight,
		AlmostMaximizeWidth:              valid.AlmostMaximizeWidth,
		AlmostMaximizeHeight:             valid.AlmostMaximizeHeight,
		SizeOffset:                       valid.SizeOffset,
		WidthStepSize:                    valid.WidthStepSize,
		CascadeAllDeltaSize:              valid.CascadeAllDeltaSize,
		HorizontalSplitRatio:             valid.HorizontalSplitRatio,
		VerticalSplitRatio:               valid.VerticalSplitRatio,
		MinimumWindowWidth:               valid.MinimumWindowWidth,
		MinimumWindowHeight:              valid.MinimumWindowHeight,
		CurtainChangeSize:                valid.CurtainChangeSize,
		SmallerShrinksMaximizedHeight:    valid.SmallerShrinksMaximizedHeight,
		CenteredDirectionalMove:          valid.CenteredDirectionalMove,
		ResizeOnDirectionalMove:          valid.ResizeOnDirectionalMove,
		CenterHalfCycles:                 valid.CenterHalfCycles,
		SelectedCycleSizes:               valid.SelectedCycleSizes,
		ThirdsAndFourthsAcrossDisplays:   valid.ThirdsAndFourthsAcrossDisplays,
		VerticalSixthsCycleTwelfths:      valid.VerticalSixthsCycleTwelfths,
		HalvesPreserveOtherAxisSize:      valid.HalvesPreserveOtherAxisSize,
		CornerCycleExpansionAxis:         valid.CornerCycleExpansionAxis,
		CooperativeCornerResize:          valid.CooperativeCornerResize,
		TraverseSingleScreen:             valid.TraverseSingleScreen,
		AttemptMatchOnNextPrevDisplay:    valid.AttemptMatchOnNextPrevDisplay,
		CenterAcrossDisplays:             valid.CenterAcrossDisplays,
		UseCursorScreenDetection:         valid.UseCursorScreenDetection,
		MoveCursor:                       valid.MoveCursor,
		MoveCursorAcrossDisplays:         valid.MoveCursorAcrossDisplays,
		IgnoreShortcutsInMissionControl:  valid.IgnoreShortcutsInMissionControl,
		AutoMaximize:                     valid.AutoMaximize,
		CombinedDisplayMode:              valid.CombinedDisplayMode,
		ScreensOrderedByX:                valid.ScreensOrderedByX,
		MoveFixedSizeToEdge:              valid.MoveFixedSizeToEdge,
		EnhancedUI:                       valid.EnhancedUI,
		TileRowsMaxWindows:               valid.TileRowsMaxWindows,
		TileColumnsMaxWindows:            valid.TileColumnsMaxWindows,
		ScreenEdgeGapTop:                 valid.ScreenEdgeGapTop,
		ScreenEdgeGapBottom:              valid.ScreenEdgeGapBottom,
		ScreenEdgeGapLeft:                valid.ScreenEdgeGapLeft,
		ScreenEdgeGapRight:               valid.ScreenEdgeGapRight,
		ScreenEdgeGapsOnMainScreenOnly:   valid.ScreenEdgeGapsOnMainScreenOnly,
		ScreenEdgeGapTopNotch:            valid.ScreenEdgeGapTopNotch,
		IgnoreMenuBar:                    valid.IgnoreMenuBar,
		StageSize:                        valid.StageSize,
		AlwaysAccountForStage:            valid.AlwaysAccountForStage,
		DragFromStage:                    valid.DragFromStage,
		GapSize:                          valid.GapSize,
		SkipGapTopEdge:                   valid.SkipGapTopEdge,
		ApplyGapsToMaximize:              valid.ApplyGapsToMaximize,
		ApplyGapsToMaximizeHeight:        valid.ApplyGapsToMaximizeHeight,
		DisabledApps:                     valid.DisabledApps,
		DoubleClickTitleBar:              valid.DoubleClickTitleBar,
		DoubleClickTitleBarRestore:       valid.DoubleClickTitleBarRestore,
		DoubleClickTitleBarIgnoredApps:   valid.DoubleClickTitleBarIgnoredApps,
		DoubleClickToolBarIgnoredApps:    valid.DoubleClickToolBarIgnoredApps,
		GreenButtonOverride:              valid.GreenButtonOverride,

		MouseButtonShortcutsUseWindowUnderCursor: valid.MouseButtonShortcutsUseWindowUnderCursor,

		NewWindowAction:              valid.NewWindowAction,
		CyclingOverlapOffsetSize:     valid.CyclingOverlapOffsetSize,
		CyclingOverlapMaxCascade:     valid.CyclingOverlapMaxCascade,
		StackSameSizeOnly:            valid.StackSameSizeOnly,
		StackBadge:                   valid.StackBadge,
		StackBadgeToggleShortcut:     todoShortcutJSON(valid.StackBadgeToggleShortcut),
		ShowMinimumWindowSizeWarning: valid.ShowMinimumWindowSizeWarning,
		CyclingOverlapOffset:         valid.CyclingOverlapOffset,
		Todo:                         valid.Todo,
		TodoMode:                     valid.TodoMode,
		TodoApplication:              valid.TodoApplication,
		TodoSidebarWidth:             valid.TodoSidebarWidth,
		TodoSidebarWidthUnit:         valid.TodoSidebarWidthUnit,
		TodoSidebarSide:              valid.TodoSidebarSide,
		TodoToggleShortcut:           todoShortcutJSON(valid.TodoToggleShortcut),
		TodoReflowShortcut:           todoShortcutJSON(valid.TodoReflowShortcut),
		WindowSnapping:               valid.WindowSnapping,
		SnapEdgeMarginTop:            valid.SnapEdgeMarginTop,
		SnapEdgeMarginBottom:         valid.SnapEdgeMarginBottom,
		SnapEdgeMarginLeft:           valid.SnapEdgeMarginLeft,
		SnapEdgeMarginRight:          valid.SnapEdgeMarginRight,
		CornerSnapAreaSize:           valid.CornerSnapAreaSize,
		ShortEdgeSnapAreaSize:        valid.ShortEdgeSnapAreaSize,
		SnapBeforeReachingEdges:      valid.SnapBeforeReachingEdges,
		IgnoredSnapAreas:             valid.IgnoredSnapAreas,
		MissionControlDragging:       valid.MissionControlDragging,
		MissionControlDraggingAllowedOffscreenDistance: valid.MissionControlDraggingAllowedOffscreenDistance,
		MissionControlDraggingDisallowedDuration:       valid.MissionControlDraggingDisallowedDuration,
		SixthsSnapArea:                                 valid.SixthsSnapArea,
		SnapModifiers:                                  valid.SnapModifiers,
		UnsnapRestore:                                  valid.UnsnapRestore,
		UnsnapRestoreFromSizeChange:                    valid.UnsnapRestoreFromSizeChange,
		IgnoreDragSnapToo:                              valid.IgnoreDragSnapToo,
		FullIgnoreBundleIds:                            valid.FullIgnoreBundleIds,
		ObtainWindowOnClick:                            valid.ObtainWindowOnClick,
		HapticFeedbackOnSnap:                           valid.HapticFeedbackOnSnap,
		ShowAllActionsInMenu:                           valid.ShowAllActionsInMenu,
		ShowAdditionalSizesInMenu:                      valid.ShowAdditionalSizesInMenu,
		LaunchOnLogin:                                  valid.LaunchOnLogin,
		HideMenubarIcon:                                valid.HideMenubarIcon,
		RelaunchOpensMenu:                              valid.RelaunchOpensMenu,
		WasWelcomeDisplayed:                            valid.WasWelcomeDisplayed,
		LandscapeSnapAreas:                             landscapeSnapAreas,
		PortraitSnapAreas:                              portraitSnapAreas,
		FootprintAlpha:                                 valid.FootprintAlpha,
		FootprintBorderWidth:                           valid.FootprintBorderWidth,
		FootprintColor:                                 valid.FootprintColor,
		FootprintFade:                                  valid.FootprintFade,
		FootprintBlur:                                  valid.FootprintBlur,
		BlurAppearance:                                 valid.BlurAppearance,
		SystemWideMouseDown:                            valid.SystemWideMouseDown,
		SystemWideMouseDownApps:                        valid.SystemWideMouseDownApps,
		ExperimentalWindowAnimations:                   valid.ExperimentalWindowAnimations,
		FootprintAnimationDurationMultiplier:           valid.FootprintAnimationDurationMultiplier,
		DirectAnimationNativeResizeApps:                valid.DirectAnimationNativeResizeApps,
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode settings: %w", err)
	}
	return append(data, '\n'), nil
}

// WriteSettingsFile atomically replaces path with the encoded settings. The
// encoding is validated before the filesystem is touched. An existing file keeps
// its permission bits; a new file is created with 0o600. When path is a symbolic
// link, the file it leads to is replaced and the link is left in place.
func WriteSettingsFile(path string, settings SettingsSnapshot) error {
	data, err := EncodeSettings(settings)
	if err != nil {
		return err
	}
	path, err = settingsWriteTarget(path)
	if err != nil {
		return fmt.Errorf("write settings: %w", err)
	}
	mode := fs.FileMode(0o600)
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("write settings: %w", err)
	}
	dir, base := filepath.Dir(path), filepath.Base(path)
	tmp, err := os.CreateTemp(dir, "."+base+".*.tmp")
	if err != nil {
		return fmt.Errorf("write settings: %w", err)
	}
	tmpName := tmp.Name()
	committed := false
	defer func() {
		if !committed {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("write settings: %w", err)
	}
	if err := tmp.Chmod(mode); err != nil {
		return fmt.Errorf("write settings: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("write settings: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("write settings: %w", err)
	}
	if err := renameSettingsFile(tmpName, path); err != nil {
		return fmt.Errorf("write settings: %w", err)
	}
	committed = true
	syncSettingsDir(dir)
	return nil
}

// maxSettingsLinks bounds the symbolic links followed to a settings file.
const maxSettingsLinks = 40

// settingsWriteTarget returns the file that a write to path must replace: path
// itself, or the end of its chain of symbolic links, which need not exist yet.
// Renaming over the link would detach a configuration kept elsewhere.
func settingsWriteTarget(path string) (string, error) {
	for followed := range maxSettingsLinks {
		info, err := os.Lstat(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if err != nil || info.Mode()&fs.ModeSymlink == 0 {
			if followed == 0 {
				return path, nil
			}
			// A link's target may step through ".." after another link, so its
			// directory is resolved as the system does, not cleaned as text.
			dir, base := filepath.Split(path)
			dir, err := filepath.EvalSymlinks(dir)
			if err != nil {
				return "", err
			}
			return filepath.Join(dir, base), nil
		}
		next, err := os.Readlink(path)
		if err != nil {
			return "", err
		}
		if !filepath.IsAbs(next) {
			// A relative link starts at the directory that holds it. The two are
			// not joined with filepath.Join, which would cancel ".." lexically.
			dir, _ := filepath.Split(path)
			next = dir + next
		}
		path = next
	}
	return "", fmt.Errorf("%s: too many levels of symbolic links", path)
}

// editSettingsFile loads the settings file at path, applies edit to the loaded
// settings, and writes the file back with write when edit reports a change. It
// returns whether the file changed. A file that does not load, or that does not
// write, is left as it was.
func editSettingsFile(path string, write func(string, SettingsSnapshot) error, edit func(*SettingsSnapshot) bool) (bool, error) {
	settings, err := loadListenerConfig(path)
	if err != nil {
		return false, err
	}
	if !edit(&settings) {
		return false, nil
	}
	if err := write(path, settings); err != nil {
		return false, err
	}
	return true, nil
}

// syncSettingsDir makes the rename durable on a best-effort basis.
func syncSettingsDir(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	defer d.Close()
	_ = d.Sync()
}
