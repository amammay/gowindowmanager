package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
)

type settingsDocument struct {
	Version                          json.RawMessage `json:"version"`
	Shortcuts                        json.RawMessage `json:"shortcuts"`
	ShortcutPreset                   json.RawMessage `json:"shortcutPreset"`
	AllowAnyShortcut                 json.RawMessage `json:"allowAnyShortcut"`
	RepeatedMaximizeRestoresPrevious json.RawMessage `json:"repeatedMaximizeRestoresPrevious"`
	SubsequentExecutionMode          json.RawMessage `json:"subsequentExecutionMode"`
	SpecifiedWidth                   json.RawMessage `json:"specifiedWidth"`
	SpecifiedHeight                  json.RawMessage `json:"specifiedHeight"`
	AlmostMaximizeWidth              json.RawMessage `json:"almostMaximizeWidth"`
	AlmostMaximizeHeight             json.RawMessage `json:"almostMaximizeHeight"`
	SizeOffset                       json.RawMessage `json:"sizeOffset"`
	WidthStepSize                    json.RawMessage `json:"widthStepSize"`
	CascadeAllDeltaSize              json.RawMessage `json:"cascadeAllDeltaSize"`
	HorizontalSplitRatio             json.RawMessage `json:"horizontalSplitRatio"`
	VerticalSplitRatio               json.RawMessage `json:"verticalSplitRatio"`
	MinimumWindowWidth               json.RawMessage `json:"minimumWindowWidth"`
	MinimumWindowHeight              json.RawMessage `json:"minimumWindowHeight"`
	CurtainChangeSize                json.RawMessage `json:"curtainChangeSize"`
	SmallerShrinksMaximizedHeight    json.RawMessage `json:"smallerShrinksMaximizedHeight"`
	CenteredDirectionalMove          json.RawMessage `json:"centeredDirectionalMove"`
	ResizeOnDirectionalMove          json.RawMessage `json:"resizeOnDirectionalMove"`
	CenterHalfCycles                 json.RawMessage `json:"centerHalfCycles"`
	SelectedCycleSizes               json.RawMessage `json:"selectedCycleSizes"`
	ThirdsAndFourthsAcrossDisplays   json.RawMessage `json:"thirdsAndFourthsAcrossDisplays"`
	VerticalSixthsCycleTwelfths      json.RawMessage `json:"verticalSixthsCycleTwelfths"`
	HalvesPreserveOtherAxisSize      json.RawMessage `json:"halvesPreserveOtherAxisSize"`
	CornerCycleExpansionAxis         json.RawMessage `json:"cornerCycleExpansionAxis"`
	CooperativeCornerResize          json.RawMessage `json:"cooperativeCornerResize"`
	TraverseSingleScreen             json.RawMessage `json:"traverseSingleScreen"`
	AttemptMatchOnNextPrevDisplay    json.RawMessage `json:"attemptMatchOnNextPrevDisplay"`
	CenterAcrossDisplays             json.RawMessage `json:"centerAcrossDisplays"`
	UseCursorScreenDetection         json.RawMessage `json:"useCursorScreenDetection"`
	MoveCursor                       json.RawMessage `json:"moveCursor"`
	MoveCursorAcrossDisplays         json.RawMessage `json:"moveCursorAcrossDisplays"`
	IgnoreShortcutsInMissionControl  json.RawMessage `json:"ignoreShortcutsInMissionControl"`
	AutoMaximize                     json.RawMessage `json:"autoMaximize"`
	CombinedDisplayMode              json.RawMessage `json:"combinedDisplayMode"`
	ScreensOrderedByX                json.RawMessage `json:"screensOrderedByX"`
	MoveFixedSizeToEdge              json.RawMessage `json:"moveFixedSizeToEdge"`
	EnhancedUI                       json.RawMessage `json:"enhancedUI"`
	TileRowsMaxWindows               json.RawMessage `json:"tileRowsMaxWindows"`
	TileColumnsMaxWindows            json.RawMessage `json:"tileColumnsMaxWindows"`
	ScreenEdgeGapTop                 json.RawMessage `json:"screenEdgeGapTop"`
	ScreenEdgeGapBottom              json.RawMessage `json:"screenEdgeGapBottom"`
	ScreenEdgeGapLeft                json.RawMessage `json:"screenEdgeGapLeft"`
	ScreenEdgeGapRight               json.RawMessage `json:"screenEdgeGapRight"`
	ScreenEdgeGapsOnMainScreenOnly   json.RawMessage `json:"screenEdgeGapsOnMainScreenOnly"`
	ScreenEdgeGapTopNotch            json.RawMessage `json:"screenEdgeGapTopNotch"`
	IgnoreMenuBar                    json.RawMessage `json:"ignoreMenuBar"`
	StageSize                        json.RawMessage `json:"stageSize"`
	AlwaysAccountForStage            json.RawMessage `json:"alwaysAccountForStage"`
	DragFromStage                    json.RawMessage `json:"dragFromStage"`
	GapSize                          json.RawMessage `json:"gapSize"`
	SkipGapTopEdge                   json.RawMessage `json:"skipGapTopEdge"`
	ApplyGapsToMaximize              json.RawMessage `json:"applyGapsToMaximize"`
	ApplyGapsToMaximizeHeight        json.RawMessage `json:"applyGapsToMaximizeHeight"`
	DisabledApps                     json.RawMessage `json:"disabledApps"`
	DoubleClickTitleBar              json.RawMessage `json:"doubleClickTitleBar"`
	DoubleClickTitleBarRestore       json.RawMessage `json:"doubleClickTitleBarRestore"`
	DoubleClickTitleBarIgnoredApps   json.RawMessage `json:"doubleClickTitleBarIgnoredApps"`
	DoubleClickToolBarIgnoredApps    json.RawMessage `json:"doubleClickToolBarIgnoredApps"`
	GreenButtonOverride              json.RawMessage `json:"greenButtonOverride"`

	MouseButtonShortcutsUseWindowUnderCursor json.RawMessage `json:"mouseButtonShortcutsUseWindowUnderCursor"`

	NewWindowAction                                json.RawMessage `json:"newWindowAction"`
	CyclingOverlapOffsetSize                       json.RawMessage `json:"cyclingOverlapOffsetSize"`
	CyclingOverlapMaxCascade                       json.RawMessage `json:"cyclingOverlapMaxCascade"`
	StackSameSizeOnly                              json.RawMessage `json:"stackSameSizeOnly"`
	StackBadge                                     json.RawMessage `json:"stackBadge"`
	ToggleStackBadge                               json.RawMessage `json:"toggleStackBadge"`
	ShowMinimumWindowSizeWarning                   json.RawMessage `json:"showMinimumWindowSizeWarning"`
	CyclingOverlapOffset                           json.RawMessage `json:"cyclingOverlapOffset"`
	Todo                                           json.RawMessage `json:"todo"`
	TodoMode                                       json.RawMessage `json:"todoMode"`
	TodoApplication                                json.RawMessage `json:"todoApplication"`
	TodoSidebarWidth                               json.RawMessage `json:"todoSidebarWidth"`
	TodoSidebarWidthUnit                           json.RawMessage `json:"todoSidebarWidthUnit"`
	TodoSidebarSide                                json.RawMessage `json:"todoSidebarSide"`
	ToggleTodo                                     json.RawMessage `json:"toggleTodo"`
	ReflowTodo                                     json.RawMessage `json:"reflowTodo"`
	WindowSnapping                                 json.RawMessage `json:"windowSnapping"`
	SnapEdgeMarginTop                              json.RawMessage `json:"snapEdgeMarginTop"`
	SnapEdgeMarginBottom                           json.RawMessage `json:"snapEdgeMarginBottom"`
	SnapEdgeMarginLeft                             json.RawMessage `json:"snapEdgeMarginLeft"`
	SnapEdgeMarginRight                            json.RawMessage `json:"snapEdgeMarginRight"`
	CornerSnapAreaSize                             json.RawMessage `json:"cornerSnapAreaSize"`
	ShortEdgeSnapAreaSize                          json.RawMessage `json:"shortEdgeSnapAreaSize"`
	SnapBeforeReachingEdges                        json.RawMessage `json:"snapBeforeReachingEdges"`
	IgnoredSnapAreas                               json.RawMessage `json:"ignoredSnapAreas"`
	MissionControlDragging                         json.RawMessage `json:"missionControlDragging"`
	MissionControlDraggingAllowedOffscreenDistance json.RawMessage `json:"missionControlDraggingAllowedOffscreenDistance"`
	MissionControlDraggingDisallowedDuration       json.RawMessage `json:"missionControlDraggingDisallowedDuration"`
	SixthsSnapArea                                 json.RawMessage `json:"sixthsSnapArea"`
	SnapModifiers                                  json.RawMessage `json:"snapModifiers"`
	UnsnapRestore                                  json.RawMessage `json:"unsnapRestore"`
	UnsnapRestoreFromSizeChange                    json.RawMessage `json:"unsnapRestoreFromSizeChange"`
	IgnoreDragSnapToo                              json.RawMessage `json:"ignoreDragSnapToo"`
	FullIgnoreBundleIds                            json.RawMessage `json:"fullIgnoreBundleIds"`
	ObtainWindowOnClick                            json.RawMessage `json:"obtainWindowOnClick"`
	HapticFeedbackOnSnap                           json.RawMessage `json:"hapticFeedbackOnSnap"`
	ShowAllActionsInMenu                           json.RawMessage `json:"showAllActionsInMenu"`
	ShowAdditionalSizesInMenu                      json.RawMessage `json:"showAdditionalSizesInMenu"`
	LaunchOnLogin                                  json.RawMessage `json:"launchOnLogin"`
	HideMenubarIcon                                json.RawMessage `json:"hideMenubarIcon"`
	RelaunchOpensMenu                              json.RawMessage `json:"relaunchOpensMenu"`
	WasWelcomeDisplayed                            json.RawMessage `json:"wasWelcomeDisplayed"`
	LandscapeSnapAreas                             json.RawMessage `json:"landscapeSnapAreas"`
	PortraitSnapAreas                              json.RawMessage `json:"portraitSnapAreas"`
	FootprintAlpha                                 json.RawMessage `json:"footprintAlpha"`
	FootprintBorderWidth                           json.RawMessage `json:"footprintBorderWidth"`
	FootprintColor                                 json.RawMessage `json:"footprintColor"`
	FootprintFade                                  json.RawMessage `json:"footprintFade"`
	FootprintBlur                                  json.RawMessage `json:"footprintBlur"`
	BlurAppearance                                 json.RawMessage `json:"blurAppearance"`
	SystemWideMouseDown                            json.RawMessage `json:"systemWideMouseDown"`
	SystemWideMouseDownApps                        json.RawMessage `json:"systemWideMouseDownApps"`
	ExperimentalWindowAnimations                   json.RawMessage `json:"experimentalWindowAnimations"`
	FootprintAnimationDurationMultiplier           json.RawMessage `json:"footprintAnimationDurationMultiplier"`
	DirectAnimationNativeResizeApps                json.RawMessage `json:"directAnimationNativeResizeApps"`
}

type legacySettingsValues struct {
	Shortcuts                        json.RawMessage `json:"shortcuts"`
	RepeatedMaximizeRestoresPrevious bool            `json:"repeatedMaximizeRestoresPrevious,omitempty"`
	SubsequentExecutionMode          string          `json:"subsequentExecutionMode,omitempty"`
}

// DecodeSettings accepts the historic listener JSON shape and the flat,
// versioned settings shape. Omitting version selects legacy compatibility.
func DecodeSettings(r io.Reader) (SettingsSnapshot, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return SettingsSnapshot{}, fmt.Errorf("read settings: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var doc settingsDocument
	if err := dec.Decode(&doc); err != nil {
		return SettingsSnapshot{}, fmt.Errorf("decode settings: %w", err)
	}
	if err := ensureJSONEOF(dec); err != nil {
		return SettingsSnapshot{}, err
	}
	if len(doc.Version) == 0 {
		return decodeLegacySettings(data)
	}
	return decodeVersionedSettings(doc)
}

func decodeVersionedSettings(doc settingsDocument) (SettingsSnapshot, error) {
	if bytes.Equal(bytes.TrimSpace(doc.Version), []byte("null")) {
		return SettingsSnapshot{}, fmt.Errorf("settings version is required")
	}
	var version int
	if err := json.Unmarshal(doc.Version, &version); err != nil {
		return SettingsSnapshot{}, fmt.Errorf("invalid settings version: %w", err)
	}
	if version != CurrentSettingsVersion {
		return SettingsSnapshot{}, fmt.Errorf("unsupported settings version %d", version)
	}
	settings := DefaultSettings()
	if err := decodeSettingsShortcuts(doc, &settings); err != nil {
		return SettingsSnapshot{}, err
	}
	values := reflect.ValueOf(doc)
	index := jsonFieldIndex(values.Type())
	for _, k := range settingsKeys {
		raw := values.Field(index[k.key]).Interface().(json.RawMessage)
		if k.manual || len(raw) == 0 {
			continue
		}
		var err error
		if k.decode != nil {
			err = k.decode(&settings, raw)
		} else {
			err = decodeSettingsField(k.key, raw, settingsField(&settings, k.key))
		}
		if err != nil {
			return SettingsSnapshot{}, err
		}
	}
	return validateSettings(settings)
}

func decodeLegacySettings(data []byte) (SettingsSnapshot, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var values legacySettingsValues
	if err := dec.Decode(&values); err != nil {
		return SettingsSnapshot{}, fmt.Errorf("decode shortcut config: %w", err)
	}
	if err := ensureJSONEOF(dec); err != nil {
		return SettingsSnapshot{}, err
	}
	settings := DefaultSettings()
	if len(values.Shortcuts) > 0 {
		shortcuts, err := decodeShortcutList(values.Shortcuts, false)
		if err != nil {
			return SettingsSnapshot{}, err
		}
		settings.Shortcuts = shortcuts
	}
	// Typed Go JSON decoding preserves historic behavior: explicit null scalar
	// values act like omitted values, and an empty mode selects the default.
	settings.RepeatedMaximizeRestoresPrevious = values.RepeatedMaximizeRestoresPrevious
	if values.SubsequentExecutionMode != "" {
		settings.SubsequentExecutionMode = SubsequentExecutionMode(values.SubsequentExecutionMode)
	}
	return validateSettings(settings)
}

func ensureJSONEOF(dec *json.Decoder) error {
	var extra any
	if err := dec.Decode(&extra); err == io.EOF {
		return nil
	} else if err != nil {
		return fmt.Errorf("decode settings: %w", err)
	}
	return fmt.Errorf("decode settings: multiple JSON values")
}
