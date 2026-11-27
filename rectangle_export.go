package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
)

// rectangleExportVersion is the constant "version" member of every export.
// Upstream decodes the member as a required string but never interprets it on
// load, so this project writes a fixed value instead of a Rectangle build number.
const rectangleExportVersion = "0"

// rectangleFloat formats a finite number in plain decimal notation, so integral
// values print as 10 rather than 1e+01 and no exponent is ever written.
type rectangleFloat float64

func (f rectangleFloat) MarshalJSON() ([]byte, error) {
	v := float64(f)
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil, fmt.Errorf("non-finite number %v cannot be exported", v)
	}
	if v == 0 {
		v = 0 // Normalize negative zero.
	}
	return []byte(strconv.FormatFloat(v, 'f', -1, 64)), nil
}

// rectangleSubsequentNumbers is the inverse of rectangleSubsequentModes.
var rectangleSubsequentNumbers = func() map[SubsequentExecutionMode]int {
	m := make(map[SubsequentExecutionMode]int, len(rectangleSubsequentModes))
	for n, mode := range rectangleSubsequentModes {
		m[mode] = n
	}
	return m
}()

// ExportRectangleConfig converts settings into a Rectangle RectangleConfig.json
// document. It only computes bytes and never writes a file. The settings are
// validated first; on error the bytes and notes are nil. The document has
// sorted object keys, two-space indentation and a trailing newline, so identical
// input gives identical bytes. Notes use only the warning and skipped kinds.
func ExportRectangleConfig(settings SettingsSnapshot) ([]byte, []ImportNote, error) {
	valid, err := validateSettings(settings)
	if err != nil {
		return nil, nil, fmt.Errorf("export Rectangle config: %w", err)
	}
	defaults, notes, err := exportRectangleDefaults(valid)
	if err != nil {
		return nil, nil, fmt.Errorf("export Rectangle config: %w", err)
	}
	shortcuts, shortcutNotes := exportRectangleShortcuts(valid.Shortcuts)
	// Upstream exports the Todo and stack badge shortcuts beside the actions
	// and omits them when unbound.
	for upstream, s := range map[string]*Shortcut{
		"toggleTodo":       valid.TodoToggleShortcut,
		"reflowTodo":       valid.TodoReflowShortcut,
		"toggleStackBadge": valid.StackBadgeToggleShortcut,
	} {
		if s != nil {
			shortcuts[upstream] = map[string]any{"keyCode": rectangleKeyCode(s.Key), "modifierFlags": rectangleExportFlags(s.Modifiers)}
		}
	}
	notes = append(notes, shortcutNotes...)
	if valid.ShortcutPreset != shortcutPresetGo {
		notes = append(notes, ImportNote{importNoteWarning, "shortcutPreset", fmt.Sprintf("preset %q has no Rectangle equivalent; only its resolved shortcut list is exported", valid.ShortcutPreset)})
	}
	doc := map[string]any{
		"bundleId":  rectangleBundleID,
		"defaults":  defaults,
		"shortcuts": shortcuts,
		"version":   rectangleExportVersion,
	}
	data, err := encodeRectangleJSON(doc)
	if err != nil {
		return nil, nil, fmt.Errorf("encode Rectangle config: %w", err)
	}
	sortImportNotes(notes)
	return data, notes, nil
}

// exportRectangleDefaults returns one value object per importable key, plus the
// cycleSizesIsChanged companion. This project cannot tell an explicit bitmask
// from the default, so the companion is true exactly when the bitmask differs
// from defaultCycleSizeBits. An unconfigured snap-area map is left out, since
// Rectangle stores nothing for it. A map that names an action Rectangle has no
// case for is left out with a skipped note, so Rectangle's default map applies.
func exportRectangleDefaults(s SettingsSnapshot) (map[string]any, []ImportNote, error) {
	fields := rectangleExportFields(s)
	out := make(map[string]any, len(rectangleImportableKeys)+1)
	var notes []ImportNote
	for key, kind := range rectangleImportableKeys {
		field, ok := fields[key]
		if !ok {
			return nil, nil, fmt.Errorf("no exported value for defaults.%s", key)
		}
		value, err := encodeRectangleDefault(kind, field)
		if errors.Is(err, errRectangleNotExportable) {
			notes = append(notes, ImportNote{importNoteSkipped, "defaults." + key, "not exported: " + err.Error() + "; Rectangle's default applies"})
			continue
		}
		if err != nil {
			return nil, nil, fmt.Errorf("defaults.%s: %w", key, err)
		}
		if value == nil {
			continue // An unconfigured value is absent from the document.
		}
		out[key] = value
	}
	out["cycleSizesIsChanged"] = map[string]any{"bool": s.SelectedCycleSizes != defaultCycleSizeBits}
	return out, notes, nil
}

// rectangleExportFields returns the Go value of every key in
// rectangleImportableKeys. Each value's type matches its conversion kind.
func rectangleExportFields(s SettingsSnapshot) map[string]any {
	return map[string]any{
		"skipGapTopEdge":                   s.SkipGapTopEdge,
		"resizeOnDirectionalMove":          s.ResizeOnDirectionalMove,
		"halvesPreserveOtherAxisSize":      s.HalvesPreserveOtherAxisSize,
		"cooperativeCornerResize":          s.CooperativeCornerResize,
		"repeatedMaximizeRestoresPrevious": s.RepeatedMaximizeRestoresPrevious,
		"smallerShrinksMaximizedHeight":    s.SmallerShrinksMaximizedHeight,
		"screenEdgeGapsOnMainScreenOnly":   s.ScreenEdgeGapsOnMainScreenOnly,
		"allowAnyShortcut":                 s.AllowAnyShortcut,
		"ignoreShortcutsInMissionControl":  s.IgnoreShortcutsInMissionControl,
		"greenButtonOverride":              s.GreenButtonOverride,

		"mouseButtonShortcutsUseWindowUnderCursor": s.MouseButtonShortcutsUseWindowUnderCursor,

		"launchOnLogin": s.LaunchOnLogin,

		"hideMenubarIcon":   s.HideMenubarIcon,
		"relaunchOpensMenu": s.RelaunchOpensMenu,

		"wasWelcomeDisplayed": s.WasWelcomeDisplayed,

		"centeredDirectionalMove":        s.CenteredDirectionalMove,
		"traverseSingleScreen":           s.TraverseSingleScreen,
		"thirdsAndFourthsAcrossDisplays": s.ThirdsAndFourthsAcrossDisplays,
		"verticalSixthsCycleTwelfths":    s.VerticalSixthsCycleTwelfths,
		"attemptMatchOnNextPrevDisplay":  s.AttemptMatchOnNextPrevDisplay,
		"centerAcrossDisplays":           s.CenterAcrossDisplays,
		"combinedDisplayMode":            s.CombinedDisplayMode,
		"useCursorScreenDetection":       s.UseCursorScreenDetection,
		"moveCursor":                     s.MoveCursor,
		"moveCursorAcrossDisplays":       s.MoveCursorAcrossDisplays,
		"centerHalfCycles":               s.CenterHalfCycles,
		"autoMaximize":                   s.AutoMaximize,
		"curtainChangeSize":              s.CurtainChangeSize,
		"applyGapsToMaximize":            s.ApplyGapsToMaximize,
		"applyGapsToMaximizeHeight":      s.ApplyGapsToMaximizeHeight,
		"ignoreMenuBar":                  s.IgnoreMenuBar,
		"alwaysAccountForStage":          s.AlwaysAccountForStage,
		"dragFromStage":                  s.DragFromStage,

		"almostMaximizeHeight":  s.AlmostMaximizeHeight,
		"almostMaximizeWidth":   s.AlmostMaximizeWidth,
		"gapSize":               s.GapSize,
		"sizeOffset":            s.SizeOffset,
		"widthStepSize":         s.WidthStepSize,
		"screenEdgeGapTop":      s.ScreenEdgeGapTop,
		"screenEdgeGapBottom":   s.ScreenEdgeGapBottom,
		"screenEdgeGapLeft":     s.ScreenEdgeGapLeft,
		"screenEdgeGapRight":    s.ScreenEdgeGapRight,
		"screenEdgeGapTopNotch": s.ScreenEdgeGapTopNotch,
		"specifiedWidth":        s.SpecifiedWidth,
		"specifiedHeight":       s.SpecifiedHeight,
		"cascadeAllDeltaSize":   s.CascadeAllDeltaSize,
		"stageSize":             s.StageSize,
		"horizontalSplitRatio":  s.HorizontalSplitRatio,
		"verticalSplitRatio":    s.VerticalSplitRatio,
		"minimumWindowWidth":    s.MinimumWindowWidth,
		"minimumWindowHeight":   s.MinimumWindowHeight,

		"cornerCycleExpansionAxis": s.CornerCycleExpansionAxis,
		"screensOrderedByX":        s.ScreensOrderedByX,
		"moveFixedSizeToEdge":      s.MoveFixedSizeToEdge,
		"enhancedUI":               s.EnhancedUI,
		"tileRowsMaxWindows":       s.TileRowsMaxWindows,
		"tileColumnsMaxWindows":    s.TileColumnsMaxWindows,

		"subsequentExecutionMode": s.SubsequentExecutionMode,
		"selectedCycleSizes":      s.SelectedCycleSizes,
		"disabledApps":            s.DisabledApps,
		"fullIgnoreBundleIds":     s.FullIgnoreBundleIds,

		"doubleClickTitleBar":            s.DoubleClickTitleBar,
		"doubleClickTitleBarRestore":     s.DoubleClickTitleBarRestore,
		"doubleClickTitleBarIgnoredApps": s.DoubleClickTitleBarIgnoredApps,
		"doubleClickToolBarIgnoredApps":  s.DoubleClickToolBarIgnoredApps,

		"newWindowAction": s.NewWindowAction,

		"cyclingOverlapOffsetSize":     s.CyclingOverlapOffsetSize,
		"cyclingOverlapMaxCascade":     s.CyclingOverlapMaxCascade,
		"stackSameSizeOnly":            s.StackSameSizeOnly,
		"stackBadge":                   s.StackBadge,
		"showMinimumWindowSizeWarning": s.ShowMinimumWindowSizeWarning,
		"cyclingOverlapOffset":         s.CyclingOverlapOffset,

		"showAllActionsInMenu":      s.ShowAllActionsInMenu,
		"showAdditionalSizesInMenu": s.ShowAdditionalSizesInMenu,

		"todo":                 s.Todo,
		"todoMode":             s.TodoMode,
		"todoApplication":      s.TodoApplication,
		"todoSidebarWidth":     s.TodoSidebarWidth,
		"todoSidebarWidthUnit": int(s.TodoSidebarWidthUnit),
		"todoSidebarSide":      int(s.TodoSidebarSide),

		"windowSnapping":                                 s.WindowSnapping,
		"obtainWindowOnClick":                            s.ObtainWindowOnClick,
		"hapticFeedbackOnSnap":                           s.HapticFeedbackOnSnap,
		"snapEdgeMarginTop":                              s.SnapEdgeMarginTop,
		"snapEdgeMarginBottom":                           s.SnapEdgeMarginBottom,
		"snapEdgeMarginLeft":                             s.SnapEdgeMarginLeft,
		"snapEdgeMarginRight":                            s.SnapEdgeMarginRight,
		"cornerSnapAreaSize":                             s.CornerSnapAreaSize,
		"shortEdgeSnapAreaSize":                          s.ShortEdgeSnapAreaSize,
		"snapBeforeReachingEdges":                        s.SnapBeforeReachingEdges,
		"ignoredSnapAreas":                               s.IgnoredSnapAreas,
		"missionControlDragging":                         s.MissionControlDragging,
		"missionControlDraggingAllowedOffscreenDistance": s.MissionControlDraggingAllowedOffscreenDistance,
		"missionControlDraggingDisallowedDuration":       s.MissionControlDraggingDisallowedDuration,
		"sixthsSnapArea":                                 s.SixthsSnapArea,
		"snapModifiers":                                  s.SnapModifiers,
		"unsnapRestore":                                  s.UnsnapRestore,
		"unsnapRestoreFromSizeChange":                    s.UnsnapRestoreFromSizeChange,
		"ignoreDragSnapToo":                              s.IgnoreDragSnapToo,
		"landscapeSnapAreas":                             s.LandscapeSnapAreas,
		"portraitSnapAreas":                              s.PortraitSnapAreas,
		// Upstream stores the effective values, which depend on footprintBlur when unset.
		"footprintAlpha":                       effectiveFootprintAlpha(s, s.FootprintBlur),
		"footprintBorderWidth":                 effectiveFootprintBorderWidth(s, s.FootprintBlur),
		"footprintColor":                       s.FootprintColor,
		"footprintFade":                        s.FootprintFade,
		"footprintBlur":                        s.FootprintBlur,
		"blurAppearance":                       s.BlurAppearance,
		"systemWideMouseDown":                  s.SystemWideMouseDown,
		"systemWideMouseDownApps":              s.SystemWideMouseDownApps,
		"experimentalWindowAnimations":         s.ExperimentalWindowAnimations,
		"footprintAnimationDurationMultiplier": s.FootprintAnimationDurationMultiplier,
		"directAnimationNativeResizeApps":      s.DirectAnimationNativeResizeApps,
	}
}

// encodeRectangleDefault wraps one value in the single-member object that
// convertRectangleDefault reads for the same kind.
func encodeRectangleDefault(kind rectangleValueKind, field any) (map[string]any, error) {
	switch kind {
	case rectBool:
		if v, ok := field.(bool); ok {
			return map[string]any{"bool": v}, nil
		}
	case rectOptionalBool:
		if v, ok := field.(bool); ok {
			if v {
				return map[string]any{"int": 1}, nil
			}
			return map[string]any{"int": 2}, nil
		}
		if v, ok := field.(*bool); ok {
			// Nil is notSet, which Rectangle exports as 0 and reads back as unset.
			switch {
			case v == nil:
				return map[string]any{"int": 0}, nil
			case *v:
				return map[string]any{"int": 1}, nil
			}
			return map[string]any{"int": 2}, nil
		}
	case rectFloat:
		if v, ok := field.(float64); ok {
			return map[string]any{"float": rectangleFloat(v)}, nil
		}
	case rectDouble:
		if v, ok := field.(float64); ok {
			return map[string]any{"double": rectangleFloat(v)}, nil
		}
	case rectInt, rectCycleSizes, rectBlurAppearance, rectEnhancedUI:
		if v, ok := field.(int); ok {
			return map[string]any{"int": v}, nil
		}
	case rectSubsequentMode:
		if v, ok := field.(SubsequentExecutionMode); ok {
			n, found := rectangleSubsequentNumbers[v]
			if !found {
				return nil, fmt.Errorf("unknown subsequentExecutionMode %q", v)
			}
			return map[string]any{"int": n}, nil
		}
	case rectBundleIDList:
		if v, ok := field.([]string); ok {
			encoded, err := compactRectangleArray(v)
			if err != nil {
				return nil, err
			}
			return map[string]any{"string": encoded}, nil
		}
	case rectDisabledApps:
		if v, ok := field.([]string); ok {
			encoded, err := compactRectangleStrings(v)
			if err != nil {
				return nil, err
			}
			return map[string]any{"string": encoded}, nil
		}
	case rectNewWindowAction, rectString:
		if v, ok := field.(string); ok {
			if v == "" {
				return map[string]any{}, nil // Rectangle's unset string encodes as {}.
			}
			return map[string]any{"string": v}, nil
		}
	case rectSnapAreas:
		if v, ok := field.(map[directional]snapAreaConfig); ok {
			if v == nil {
				return map[string]any{}, nil // Unconfigured: Rectangle encodes the unset string as {}.
			}
			encoded, err := rectangleSnapAreaJSON(v)
			if err != nil {
				return nil, err
			}
			return map[string]any{"string": encoded}, nil
		}
	case rectFootprintColor:
		if v, ok := field.(*footprintColor); ok {
			if v == nil {
				return map[string]any{}, nil // Unset: Rectangle encodes the unset string as {}.
			}
			encoded, err := rectangleFootprintColorJSON(*v)
			if err != nil {
				return nil, err
			}
			return map[string]any{"string": encoded}, nil
		}
	case rectTitleBarAction:
		if v, ok := field.(string); ok {
			if v == "" {
				return map[string]any{"int": 0}, nil
			}
			raw, found := titleBarRawForAction(v)
			if !found {
				return nil, fmt.Errorf("doubleClickTitleBar %q has no Rectangle action", v)
			}
			return map[string]any{"int": raw + 1}, nil
		}
	}
	return nil, fmt.Errorf("no export conversion for kind %d and value %T", kind, field)
}

// rectangleFootprintColorJSON encodes a footprint color as upstream's
// CodableColor JSON text, with all four components in Swift's key order.
func rectangleFootprintColorJSON(c footprintColor) (string, error) {
	data, err := json.Marshal(struct {
		Red   rectangleFloat `json:"red"`
		Green rectangleFloat `json:"green"`
		Blue  rectangleFloat `json:"blue"`
		Alpha rectangleFloat `json:"alpha"`
	}{rectangleFloat(c.Red), rectangleFloat(c.Green), rectangleFloat(c.Blue), rectangleFloat(c.Alpha)})
	if err != nil {
		return "", fmt.Errorf("encode footprint color: %w", err)
	}
	return string(data), nil
}

// compactRectangleStrings returns a compact JSON array of the strings in
// ascending order, as Rectangle stores disabledApps.
func compactRectangleStrings(values []string) (string, error) {
	sorted := append([]string{}, values...)
	sort.Strings(sorted)
	return compactRectangleArray(sorted)
}

// compactRectangleArray returns a compact JSON array of the strings in the
// given order, as Rectangle stores an upstream array such as fullIgnoreBundleIds.
func compactRectangleArray(values []string) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(values); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

// exportRectangleShortcuts maps each bound action to its upstream name and the
// chord it is bound to. Actions in one group share a chord, which Rectangle
// treats as an action cycle. An action bound more than once keeps its first
// binding in list order. Unbound actions are omitted, and Rectangle unbinds them
// when the file is loaded.
func exportRectangleShortcuts(shortcuts []Shortcut) (map[string]any, []ImportNote) {
	out := map[string]any{}
	var notes []ImportNote
	for _, s := range shortcuts {
		flags := rectangleExportFlags(s.Modifiers)
		keyCode := rectangleKeyCode(s.Key)
		for _, action := range shortcutActionList(s) {
			upstream := rectangleUpstreamName(action)
			label := "shortcuts." + upstream
			if _, _, _, ok := rectangleActionFor(upstream); !ok {
				notes = append(notes, ImportNote{importNoteSkipped, label, fmt.Sprintf("not exported: the importer does not accept action %q", action)})
				continue
			}
			if _, bound := out[upstream]; bound {
				notes = append(notes, ImportNote{importNoteWarning, label, fmt.Sprintf("action %q is bound to more than one shortcut; the first binding is exported", action)})
				continue
			}
			out[upstream] = map[string]any{"keyCode": keyCode, "modifierFlags": flags}
		}
	}
	return out, notes
}

// rectangleKeyCode returns the macOS virtual keycode of a key name.
func rectangleKeyCode(key string) int {
	if code, ok := mouseButtonKeyCode(key); ok {
		return int(code)
	}
	return int(carbonKeys[key])
}

// rectangleExportFlags returns the NSEvent modifier bits for canonical modifier
// names.
func rectangleExportFlags(modifiers []string) uint64 {
	var flags uint64
	for _, name := range modifiers {
		for _, known := range rectangleModifierFlags {
			if known.name == name {
				flags |= known.flag
			}
		}
	}
	return flags
}

// rectangleUpstreamName is the inverse of rectangleActionName: it converts a
// kebab-case action name to upstream camelCase, so left-half becomes leftHalf.
func rectangleUpstreamName(action string) string {
	parts := strings.Split(action, "-")
	for i := 1; i < len(parts); i++ {
		if parts[i] != "" {
			parts[i] = strings.ToUpper(parts[i][:1]) + parts[i][1:]
		}
	}
	return strings.Join(parts, "")
}

// encodeRectangleJSON writes doc with sorted keys, two-space indentation, a
// trailing newline and no HTML escaping.
func encodeRectangleJSON(doc any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// runRectangleExport prints the Rectangle document for the settings at
// configPath to out and one line per note to errOut. It does not touch the
// system and writes no file.
func runRectangleExport(configPath string, out, errOut io.Writer) error {
	settings, err := loadListenerConfig(configPath)
	if err != nil {
		return err
	}
	data, notes, err := ExportRectangleConfig(settings)
	if err != nil {
		return err
	}
	if _, err := out.Write(data); err != nil {
		return err
	}
	for _, note := range notes {
		fmt.Fprintf(errOut, "%s: %s: %s\n", note.Kind, note.Key, note.Message)
	}
	return nil
}
