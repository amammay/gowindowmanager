package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"sort"
	"strings"
	"unicode"
)

// ImportNote reports how one preference or shortcut of a Rectangle export was
// handled. Kind is "imported", "skipped", "unsupported" or "warning". Key names
// the source item: "defaults.<key>", "shortcuts.<upstream action>" or, for a
// combined chord, "shortcuts.<Modifiers+Key>".
type ImportNote struct{ Kind, Key, Message string }

const (
	importNoteImported    = "imported"
	importNoteSkipped     = "skipped"
	importNoteUnsupported = "unsupported"
	importNoteWarning     = "warning"
)

const (
	importRectangleConfigCommand = "import-rectangle-config"
	exportRectangleConfigCommand = "export-rectangle-config"
	rectangleBundleID            = "com.knollsoft.Rectangle"
	rectangleImportMaxBytes      = 1 << 20
	// rectangleMaxShortcuts mirrors the limit enforced by validateShortcuts.
	rectangleMaxShortcuts = 32
	// rectangleMaxCycleActions mirrors the limit on one shortcut's actions.
	rectangleMaxCycleActions = 32
)

// rectangleValueKind is the conversion applied to one upstream preference.
type rectangleValueKind uint8

const (
	// rectBool reads the "bool" member.
	rectBool rectangleValueKind = iota + 1
	// rectOptionalBool reads the "int" member: 0 is unset (the project default
	// applies), 1 is true and 2 is false.
	rectOptionalBool
	// rectFloat reads the "float" member.
	rectFloat
	// rectDouble reads the "double" member, falling back to "float".
	rectDouble
	// rectInt reads the "int" member and passes it through unchanged. Upstream
	// enums with int raw values use the same numbers as this project.
	rectInt
	// rectSubsequentMode reads the "int" member and maps it to a mode name.
	rectSubsequentMode
	// rectDisabledApps reads the "string" member, which holds a JSON array of
	// bundle identifiers.
	rectDisabledApps
	// rectBundleIDList reads the "string" member like rectDisabledApps, for an
	// upstream array whose order is kept on export, as fullIgnoreBundleIds is.
	rectBundleIDList
	// rectCycleSizes reads the "int" member bitmask, but only when
	// cycleSizesIsChanged is true.
	rectCycleSizes
	// rectTitleBarAction reads the "int" member, which holds an upstream
	// WindowAction raw value plus one, with 0 meaning off, and maps it to a CLI
	// action name through titleBarActionName.
	rectTitleBarAction
	// rectNewWindowAction reads the "string" member, which holds an upstream
	// newWindowAction value: a CLI name, an upstream name or the URL form. An
	// empty string is off. Anything else must resolve through newWindowActionName.
	rectNewWindowAction
	// rectString reads the "string" member, which holds a plain string such as
	// a bundle identifier. An empty string keeps this project's default, and a
	// non-empty value is checked by the settings decoder like any other value.
	rectString
	// rectSnapAreas reads the "string" member, which holds the JSON text of an
	// upstream [Directional: SnapAreaConfig] as alternating keys and values. An
	// absent or null member is Rectangle's unset value and keeps the default.
	rectSnapAreas
	// rectFootprintColor reads the "string" member, which holds the JSON text of
	// an upstream CodableColor: red, green and blue, with alpha optional and 1 when
	// absent. An absent or null member is Rectangle's unset value and keeps black.
	rectFootprintColor
	// rectBlurAppearance reads the "int" member, an upstream BlurAppearance raw
	// value: 0 system, 1 light or 2 dark. Any other value is refused, so this
	// project's default applies, as upstream's IntEnumDefault falls back.
	rectBlurAppearance
	// rectEnhancedUI reads the "int" member. An unknown raw value becomes
	// disableEnable, as upstream's invalidValueFallback for enhancedUI does.
	rectEnhancedUI
)

// rectangleImportableKeys maps each supported or partial upstream preference
// that this project can represent to its conversion. The keys are spelled the
// same here as upstream.
var rectangleImportableKeys = map[string]rectangleValueKind{
	"skipGapTopEdge":                   rectBool,
	"resizeOnDirectionalMove":          rectBool,
	"halvesPreserveOtherAxisSize":      rectBool,
	"cooperativeCornerResize":          rectBool,
	"repeatedMaximizeRestoresPrevious": rectBool,
	"smallerShrinksMaximizedHeight":    rectBool,
	"screenEdgeGapsOnMainScreenOnly":   rectBool,
	"useCursorScreenDetection":         rectBool,
	"allowAnyShortcut":                 rectBool,
	"ignoreShortcutsInMissionControl":  rectBool,
	"greenButtonOverride":              rectBool,

	"mouseButtonShortcutsUseWindowUnderCursor": rectBool,

	"launchOnLogin": rectBool,

	"hideMenubarIcon":   rectBool,
	"relaunchOpensMenu": rectBool,

	"wasWelcomeDisplayed": rectBool,

	"centeredDirectionalMove":        rectOptionalBool,
	"traverseSingleScreen":           rectOptionalBool,
	"thirdsAndFourthsAcrossDisplays": rectOptionalBool,
	"attemptMatchOnNextPrevDisplay":  rectOptionalBool,
	"centerAcrossDisplays":           rectOptionalBool,
	"combinedDisplayMode":            rectOptionalBool,
	"centerHalfCycles":               rectOptionalBool,
	"ignoreMenuBar":                  rectOptionalBool,
	"alwaysAccountForStage":          rectOptionalBool,
	"dragFromStage":                  rectOptionalBool,
	"moveCursor":                     rectOptionalBool,
	"moveCursorAcrossDisplays":       rectOptionalBool,
	"autoMaximize":                   rectOptionalBool,
	"curtainChangeSize":              rectOptionalBool,
	"applyGapsToMaximize":            rectOptionalBool,
	"applyGapsToMaximizeHeight":      rectOptionalBool,

	"almostMaximizeHeight":  rectFloat,
	"almostMaximizeWidth":   rectFloat,
	"gapSize":               rectFloat,
	"sizeOffset":            rectFloat,
	"widthStepSize":         rectFloat,
	"screenEdgeGapTop":      rectFloat,
	"screenEdgeGapBottom":   rectFloat,
	"screenEdgeGapLeft":     rectFloat,
	"screenEdgeGapRight":    rectFloat,
	"screenEdgeGapTopNotch": rectDouble,
	"specifiedWidth":        rectFloat,
	"specifiedHeight":       rectFloat,
	"cascadeAllDeltaSize":   rectFloat,
	"stageSize":             rectFloat,
	"horizontalSplitRatio":  rectFloat,
	"verticalSplitRatio":    rectFloat,
	"minimumWindowWidth":    rectDouble,
	"minimumWindowHeight":   rectDouble,

	"cornerCycleExpansionAxis": rectInt,
	"screensOrderedByX":        rectInt,
	"moveFixedSizeToEdge":      rectInt,
	"enhancedUI":               rectEnhancedUI,
	"tileRowsMaxWindows":       rectInt,
	"tileColumnsMaxWindows":    rectInt,

	"subsequentExecutionMode":              rectSubsequentMode,
	"selectedCycleSizes":                   rectCycleSizes,
	"disabledApps":                         rectDisabledApps,
	"fullIgnoreBundleIds":                  rectBundleIDList,
	"systemWideMouseDownApps":              rectDisabledApps,
	"experimentalWindowAnimations":         rectBool,
	"footprintAnimationDurationMultiplier": rectFloat,
	"directAnimationNativeResizeApps":      rectDisabledApps,

	"doubleClickTitleBar":            rectTitleBarAction,
	"doubleClickTitleBarRestore":     rectOptionalBool,
	"doubleClickTitleBarIgnoredApps": rectDisabledApps,
	"doubleClickToolBarIgnoredApps":  rectDisabledApps,

	"newWindowAction": rectNewWindowAction,

	"cyclingOverlapOffsetSize":     rectFloat,
	"cyclingOverlapMaxCascade":     rectInt,
	"stackSameSizeOnly":            rectOptionalBool,
	"stackBadge":                   rectOptionalBool,
	"showMinimumWindowSizeWarning": rectOptionalBool,
	"cyclingOverlapOffset":         rectOptionalBool,
	"showAllActionsInMenu":         rectOptionalBool,
	"showAdditionalSizesInMenu":    rectOptionalBool,

	"todo":                 rectOptionalBool,
	"todoMode":             rectBool,
	"todoApplication":      rectString,
	"todoSidebarWidth":     rectFloat,
	"todoSidebarWidthUnit": rectInt,
	"todoSidebarSide":      rectInt,

	"windowSnapping":                                 rectOptionalBool,
	"obtainWindowOnClick":                            rectOptionalBool,
	"hapticFeedbackOnSnap":                           rectOptionalBool,
	"snapEdgeMarginTop":                              rectFloat,
	"snapEdgeMarginBottom":                           rectFloat,
	"snapEdgeMarginLeft":                             rectFloat,
	"snapEdgeMarginRight":                            rectFloat,
	"cornerSnapAreaSize":                             rectFloat,
	"shortEdgeSnapAreaSize":                          rectFloat,
	"snapBeforeReachingEdges":                        rectDouble,
	"ignoredSnapAreas":                               rectInt,
	"missionControlDragging":                         rectOptionalBool,
	"missionControlDraggingAllowedOffscreenDistance": rectFloat,
	"missionControlDraggingDisallowedDuration":       rectInt,
	"sixthsSnapArea":                                 rectOptionalBool,
	"snapModifiers":                                  rectInt,
	"unsnapRestore":                                  rectOptionalBool,
	"unsnapRestoreFromSizeChange":                    rectOptionalBool,
	"ignoreDragSnapToo":                              rectOptionalBool,
	"landscapeSnapAreas":                             rectSnapAreas,
	"portraitSnapAreas":                              rectSnapAreas,
	"footprintAlpha":                                 rectDouble,
	"footprintBorderWidth":                           rectFloat,
	"footprintColor":                                 rectFootprintColor,
	"footprintFade":                                  rectOptionalBool,
	"footprintBlur":                                  rectBool,
	"blurAppearance":                                 rectBlurAppearance,
	"systemWideMouseDown":                            rectOptionalBool,
}

// rectangleNotImportedKeys lists supported or partial upstream preferences that
// are deliberately not imported, with the reason shown in the unsupported note.
var rectangleNotImportedKeys = map[string]string{
	"alternateDefaultShortcuts":   "no key of its own in this project; explicit shortcuts are imported instead, and Rectangle's preset binding list is not reproduced",
	"cycleSizesIsChanged":         "no key of its own in this project; it only decides whether selectedCycleSizes is imported, because this project models a changed bitmask as the key being present",
	"verticalSixthsCycleTwelfths": "upstream 2.0.5 change pending: the vertical sixths twelfths cycle (upstream 5bf3a33) is not ported yet",
}

// rectangleSubsequentModes maps upstream SubsequentExecutionMode raw values to
// this project's mode names.
var rectangleSubsequentModes = map[int]SubsequentExecutionMode{
	0: SubsequentResize,
	1: SubsequentAcrossMonitor,
	2: SubsequentNone,
	3: SubsequentAcrossAndResize,
	4: SubsequentCycleMonitor,
	5: SubsequentResizeAndCycleQuadrants,
	6: SubsequentSwitchSides,
}

// rectangleModifierFlags lists the NSEvent modifier bits this project imports,
// in the modifier order validateShortcuts emits.
var rectangleModifierFlags = []struct {
	flag uint64
	name string
}{
	{1 << 18, "Control"},
	{1 << 19, "Option"},
	{1 << 17, "Shift"},
	{1 << 20, "Command"},
}

// carbonKeyNames is the reverse of carbonKeys. When two names share a virtual
// keycode the lexically first name wins; a test asserts there are no such pairs.
var carbonKeyNames = func() map[uint32]string {
	names := make([]string, 0, len(carbonKeys))
	for name := range carbonKeys {
		names = append(names, name)
	}
	sort.Strings(names)
	m := make(map[uint32]string, len(names))
	for _, name := range names {
		if _, dup := m[carbonKeys[name]]; !dup {
			m[carbonKeys[name]] = name
		}
	}
	return m
}()

// ImportRectangleConfig converts a RectangleConfig.json export into this
// project's versioned settings. It only reads r. Keys that are not imported
// keep this project's defaults. On error the snapshot and notes are zero.
func ImportRectangleConfig(r io.Reader) (SettingsSnapshot, []ImportNote, error) {
	data, err := io.ReadAll(io.LimitReader(r, rectangleImportMaxBytes+1))
	if err != nil {
		return SettingsSnapshot{}, nil, fmt.Errorf("read Rectangle config: %w", err)
	}
	if len(data) > rectangleImportMaxBytes {
		return SettingsSnapshot{}, nil, fmt.Errorf("read Rectangle config: input exceeds %d bytes", rectangleImportMaxBytes)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return SettingsSnapshot{}, nil, fmt.Errorf("decode Rectangle config: %w", err)
	}
	if top == nil {
		return SettingsSnapshot{}, nil, fmt.Errorf("decode Rectangle config: top-level value must be a JSON object")
	}
	shortcutObjects := map[string]json.RawMessage{}
	if raw, ok := top["shortcuts"]; ok {
		shortcutObjects, err = parseRectangleObject(raw, "shortcuts")
		if err != nil {
			return SettingsSnapshot{}, nil, fmt.Errorf("decode Rectangle config: %w", err)
		}
	}
	defaults := map[string]json.RawMessage{}
	if raw, ok := top["defaults"]; ok {
		defaults, err = parseRectangleObject(raw, "defaults")
		if err != nil {
			return SettingsSnapshot{}, nil, fmt.Errorf("decode Rectangle config: %w", err)
		}
	}

	var notes []ImportNote
	var bundle string
	if raw, ok := top["bundleId"]; !ok || json.Unmarshal(raw, &bundle) != nil || bundle != rectangleBundleID {
		notes = append(notes, ImportNote{importNoteWarning, "bundleId", fmt.Sprintf("expected %s; this file may not be a Rectangle export", rectangleBundleID)})
	}

	doc := map[string]json.RawMessage{"version": json.RawMessage("1")}
	prefNotes := importRectangleDefaults(defaults, doc)
	notes = append(notes, prefNotes...)
	// A modifier-less shortcut is importable only when the file's own
	// allowAnyShortcut default is on; the converted document then carries the
	// same flag, so DecodeSettings accepts it.
	allowAnyShortcut := rectangleBoolDefault(defaults, "allowAnyShortcut")
	shortcutNotes := importRectangleShortcuts(shortcutObjects, doc, allowAnyShortcut)
	notes = append(notes, shortcutNotes...)

	data, err = json.Marshal(doc)
	if err != nil {
		return SettingsSnapshot{}, nil, fmt.Errorf("encode converted Rectangle config: %w", err)
	}
	settings, err := DecodeSettings(bytes.NewReader(data))
	if err != nil {
		return SettingsSnapshot{}, nil, fmt.Errorf("converted Rectangle config is invalid: %w", err)
	}
	sortImportNotes(notes)
	return settings, notes, nil
}

// sortImportNotes orders notes by Kind, then Key, then Message. The import and
// export commands share this order.
func sortImportNotes(notes []ImportNote) {
	sort.SliceStable(notes, func(i, j int) bool {
		a, b := notes[i], notes[j]
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		if a.Key != b.Key {
			return a.Key < b.Key
		}
		return a.Message < b.Message
	})
}

// importRectangleDefaults converts each upstream preference into doc and returns
// the notes for them. Keys that cannot be converted are left out of doc.
func importRectangleDefaults(defaults map[string]json.RawMessage, doc map[string]json.RawMessage) []ImportNote {
	var notes []ImportNote
	cycleSizesChanged := rectangleBoolDefault(defaults, "cycleSizesIsChanged")
	for _, key := range sortedRawKeys(defaults) {
		label := "defaults." + key
		if reason, ok := rectangleNotImportedKeys[key]; ok {
			notes = append(notes, ImportNote{importNoteUnsupported, label, reason})
			continue
		}
		kind, ok := rectangleImportableKeys[key]
		if !ok {
			notes = append(notes, ImportNote{importNoteUnsupported, label, "no equivalent in this project"})
			continue
		}
		value, err := parseRectangleObject(defaults[key], label)
		if err != nil {
			notes = append(notes, ImportNote{importNoteSkipped, label, "not imported: " + err.Error()})
			continue
		}
		raw, err := convertRectangleDefault(kind, value, cycleSizesChanged)
		if err != nil {
			notes = append(notes, ImportNote{importNoteSkipped, label, "not imported: " + err.Error()})
			continue
		}
		if raw == nil {
			// An unset optional bool keeps this project's default without a note.
			continue
		}
		if err := validateRectangleValue(key, raw); err != nil {
			notes = append(notes, ImportNote{importNoteSkipped, label, "not imported: " + err.Error()})
			continue
		}
		doc[key] = raw
		notes = append(notes, ImportNote{importNoteImported, label, "imported as " + compactRectangleJSON(raw)})
	}

	if _, present := defaults["subsequentExecutionMode"]; !present {
		doc["subsequentExecutionMode"] = json.RawMessage(`"resize"`)
		notes = append(notes, ImportNote{importNoteWarning, "defaults.subsequentExecutionMode", "absent from the export, so Rectangle's default resize is applied (this project's default is none)"})
	}
	if cycleSizesChanged {
		if _, present := defaults["selectedCycleSizes"]; !present {
			notes = append(notes, ImportNote{importNoteWarning, "defaults.selectedCycleSizes", "cycleSizesIsChanged is true but selectedCycleSizes is absent; this project's default cycle sizes apply"})
		}
	}
	return notes
}

// convertRectangleDefault returns the value in this project's representation.
// A nil value with a nil error means the preference is left at its default.
func convertRectangleDefault(kind rectangleValueKind, value map[string]json.RawMessage, cycleSizesChanged bool) (json.RawMessage, error) {
	switch kind {
	case rectBool:
		return rectangleRequired(value, "bool")
	case rectFloat:
		return rectangleRequired(value, "float")
	case rectDouble:
		return rectangleRequired(value, "double", "float")
	case rectInt:
		return rectangleRequired(value, "int")
	case rectEnhancedUI:
		n, err := rectangleIntMember(value)
		if err != nil {
			return nil, err
		}
		switch enhancedUIMode(n) {
		case enhancedUIDisableEnable, enhancedUIDisableOnly, enhancedUIFrontmostDisable, enhancedUIAutomatic:
		default:
			// Upstream's IntEnumDefault loads an unknown raw value as the
			// configured invalidValueFallback, which is disableEnable.
			n = int(enhancedUIDisableEnable)
		}
		return json.Marshal(n)
	case rectOptionalBool:
		n, err := rectangleIntMember(value)
		if err != nil {
			return nil, err
		}
		switch n {
		case 0:
			return nil, nil
		case 1:
			return json.RawMessage("true"), nil
		case 2:
			return json.RawMessage("false"), nil
		}
		return nil, fmt.Errorf("optional bool value %d must be 0 (unset), 1 (true) or 2 (false)", n)
	case rectSubsequentMode:
		n, err := rectangleIntMember(value)
		if err != nil {
			return nil, err
		}
		mode, ok := rectangleSubsequentModes[n]
		if !ok {
			return nil, fmt.Errorf("unknown subsequentExecutionMode value %d", n)
		}
		return json.Marshal(string(mode))
	case rectDisabledApps, rectBundleIDList:
		raw, err := rectangleRequired(value, "string")
		if err != nil {
			return nil, err
		}
		var encoded string
		if err := json.Unmarshal(raw, &encoded); err != nil {
			return nil, fmt.Errorf("string member is not a string: %w", err)
		}
		var apps []string
		if err := json.Unmarshal([]byte(encoded), &apps); err != nil || apps == nil {
			return nil, fmt.Errorf("string member must hold a JSON array of bundle identifiers")
		}
		return json.Marshal(apps)
	case rectCycleSizes:
		if !cycleSizesChanged {
			return nil, fmt.Errorf("cycleSizesIsChanged is not true, so this project's default cycle sizes apply")
		}
		return rectangleRequired(value, "int")
	case rectBlurAppearance:
		n, err := rectangleIntMember(value)
		if err != nil {
			return nil, err
		}
		switch n {
		case 0, 1, 2:
			return json.Marshal(n)
		}
		return nil, fmt.Errorf("blurAppearance value %d must be 0 (system), 1 (light) or 2 (dark)", n)
	case rectTitleBarAction:
		n, err := rectangleIntMember(value)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			return nil, nil // Off is this project's default.
		}
		name, ok := titleBarActionName(n - 1)
		if !ok {
			return nil, fmt.Errorf("doubleClickTitleBar value %d names no action in this project", n)
		}
		return json.Marshal(name)
	case rectString:
		raw, ok := rectangleMember(value, "string")
		if !ok {
			return nil, nil // Rectangle's unset string is {}; the default applies.
		}
		var encoded string
		if err := json.Unmarshal(raw, &encoded); err != nil {
			return nil, fmt.Errorf("string member is not a string: %w", err)
		}
		if encoded == "" {
			return nil, nil // An empty string is this project's default.
		}
		return json.Marshal(encoded)
	case rectSnapAreas:
		raw, ok := rectangleMember(value, "string")
		if !ok {
			return nil, nil // Rectangle stores no value, so this project's default applies.
		}
		var encoded string
		if err := json.Unmarshal(raw, &encoded); err != nil {
			return nil, fmt.Errorf("string member is not a string: %w", err)
		}
		doc, err := rectangleSnapAreaDocument(encoded)
		if err != nil {
			return nil, err
		}
		return json.Marshal(doc)
	case rectFootprintColor:
		raw, ok := rectangleMember(value, "string")
		if !ok {
			return nil, nil // Rectangle stores no value, so black applies.
		}
		var encoded string
		if err := json.Unmarshal(raw, &encoded); err != nil {
			return nil, fmt.Errorf("string member is not a string: %w", err)
		}
		return rectangleFootprintColorDocument(encoded)
	case rectNewWindowAction:
		raw, ok := rectangleMember(value, "string")
		if !ok {
			return nil, nil // Rectangle's unset string is {}; off is the default.
		}
		var encoded string
		if err := json.Unmarshal(raw, &encoded); err != nil {
			return nil, fmt.Errorf("string member is not a string: %w", err)
		}
		if encoded == "" {
			return nil, nil // Off is this project's default.
		}
		name, ok := newWindowActionName(encoded)
		if !ok {
			return nil, fmt.Errorf("newWindowAction %q names no single-window action in this project", encoded)
		}
		return json.Marshal(name)
	}
	return nil, fmt.Errorf("no conversion defined")
}

// rectangleFootprintColorDocument converts the JSON text of an upstream
// CodableColor into this project's footprintColor object. Alpha is optional and
// is 1 when absent, as CodableColor's nil alpha is. The components are checked
// by the settings decoder.
func rectangleFootprintColorDocument(encoded string) (json.RawMessage, error) {
	var members struct {
		Red   *float64 `json:"red"`
		Green *float64 `json:"green"`
		Blue  *float64 `json:"blue"`
		Alpha *float64 `json:"alpha"`
	}
	if err := json.Unmarshal([]byte(encoded), &members); err != nil {
		return nil, fmt.Errorf("string member must hold a JSON color object: %w", err)
	}
	if members.Red == nil || members.Green == nil || members.Blue == nil {
		return nil, fmt.Errorf("string member must hold red, green and blue components")
	}
	alpha := 1.0
	if members.Alpha != nil {
		alpha = *members.Alpha
	}
	return json.Marshal(footprintColor{Red: *members.Red, Green: *members.Green, Blue: *members.Blue, Alpha: alpha})
}

// validateRectangleValue checks one converted value with this project's
// settings decoder, using a minimal versioned document.
func validateRectangleValue(key string, raw json.RawMessage) error {
	data, err := json.Marshal(map[string]json.RawMessage{"version": json.RawMessage("1"), key: raw})
	if err != nil {
		return err
	}
	_, err = DecodeSettings(bytes.NewReader(data))
	return err
}

// importRectangleShortcuts converts the upstream shortcuts into doc["shortcuts"].
// importRectangleShortcuts converts the bound shortcuts. Chords that share a key
// and modifiers become one action cycle. When allowAnyShortcut is set, a
// shortcut without modifiers imports with an empty modifier list; otherwise it
// is skipped with a note.
func importRectangleShortcuts(objects map[string]json.RawMessage, doc map[string]json.RawMessage, allowAnyShortcut bool) []ImportNote {
	var notes []ImportNote
	chords := map[string]*rectangleChord{}
	appShortcuts := map[string]*rectangleChord{}
	for _, member := range sortedRawKeys(objects) {
		upstream := member
		label := "shortcuts." + member
		if field, isApp := rectangleAppShortcutFields[upstream]; isApp {
			chord, note := importRectangleAppShortcut(label, objects[member], allowAnyShortcut)
			if note != nil {
				notes = append(notes, *note)
			}
			if chord != nil {
				chord.field = field
				appShortcuts[upstream] = chord
			}
			continue
		}
		if primary, isAlias := rectangleShortcutAliases[upstream]; isAlias {
			// Upstream reads shortcuts[action.name] ?? shortcuts[aliasName], so an
			// alias counts only when the action's own name is absent.
			if _, named := objects[primary]; named {
				notes = append(notes, ImportNote{importNoteSkipped, label, fmt.Sprintf("not imported: %s is also present and takes precedence, as in Rectangle", primary)})
				continue
			}
			upstream = primary
		}
		name, rejectedInCycle, pos, ok := rectangleActionFor(upstream)
		if !ok {
			notes = append(notes, ImportNote{importNoteUnsupported, label, "no matching action in this project"})
			continue
		}
		keyCode, flags, err := decodeRectangleShortcut(objects[member])
		if err != nil {
			notes = append(notes, ImportNote{importNoteSkipped, label, "not imported: " + err.Error()})
			continue
		}
		if keyCode < 0 {
			continue // keyCode < 0 means the action is unbound in Rectangle.
		}
		keyName, ok := rectangleKeyName(keyCode)
		if !ok {
			notes = append(notes, ImportNote{importNoteSkipped, label, fmt.Sprintf("not imported: keyCode %d has no key name in this project", keyCode)})
			continue
		}
		mods, unknown := rectangleModifiers(flags)
		if unknown != 0 {
			notes = append(notes, ignoredModifierNote(label, unknown))
		}
		if len(mods) == 0 {
			if !allowAnyShortcut && !isMouseButtonKey(keyName) {
				notes = append(notes, ImportNote{importNoteSkipped, label, "not imported: shortcut has no Shift, Control, Option or Command modifier"})
				continue
			}
			mods = []string{} // Encode as [] rather than null.
		}
		chordKey := strings.Join(mods, "+") + "+" + keyName
		chord := chords[chordKey]
		if chord == nil {
			chord = &rectangleChord{key: chordKey, keyName: keyName, mods: mods}
			chords[chordKey] = chord
		}
		chord.actions = append(chord.actions, rectangleChordAction{upstream: member, name: name, rejectedInCycle: rejectedInCycle, pos: pos})
	}

	var kept []*rectangleChord
	for _, chord := range chords {
		sort.Slice(chord.actions, func(i, j int) bool { return chord.actions[i].pos < chord.actions[j].pos })
		if len(chord.actions) > 1 {
			var remaining []rectangleChordAction
			for _, action := range chord.actions {
				if action.rejectedInCycle {
					notes = append(notes, ImportNote{importNoteSkipped, "shortcuts." + action.upstream, fmt.Sprintf("not imported: action %q cannot be part of an action cycle", action.name)})
					continue
				}
				remaining = append(remaining, action)
			}
			chord.actions = remaining
		}
		if len(chord.actions) > rectangleMaxCycleActions {
			for _, action := range chord.actions[rectangleMaxCycleActions:] {
				notes = append(notes, ImportNote{importNoteSkipped, "shortcuts." + action.upstream, fmt.Sprintf("not imported: an action cycle holds at most %d actions", rectangleMaxCycleActions)})
			}
			chord.actions = chord.actions[:rectangleMaxCycleActions]
		}
		if len(chord.actions) > 0 {
			kept = append(kept, chord)
		}
	}
	sort.Slice(kept, func(i, j int) bool {
		if kept[i].actions[0].pos != kept[j].actions[0].pos {
			return kept[i].actions[0].pos < kept[j].actions[0].pos
		}
		return kept[i].key < kept[j].key
	})

	for _, upstream := range slices.Sorted(maps.Keys(appShortcuts)) {
		chord := appShortcuts[upstream]
		label := "shortcuts." + upstream
		conflict := ""
		if _, taken := chords[chord.key]; taken {
			conflict = "an action"
		} else {
			for _, other := range slices.Sorted(maps.Keys(appShortcuts)) {
				if o := appShortcuts[other]; o != nil && other < upstream && o.key == chord.key {
					conflict = other
				}
			}
		}
		if conflict != "" {
			notes = append(notes, ImportNote{importNoteSkipped, label, "not imported: shares its key combination with " + conflict + "; this project's default applies"})
			delete(appShortcuts, upstream)
			continue
		}
		raw, err := json.Marshal(todoShortcutDocument{Key: chord.keyName, Modifiers: chord.mods})
		if err != nil {
			notes = append(notes, ImportNote{importNoteSkipped, label, "not imported: " + err.Error()})
			continue
		}
		doc[chord.field] = raw
		notes = append(notes, ImportNote{importNoteImported, label, "imported as " + chord.key})
	}

	var shortcuts []Shortcut
	for i, chord := range kept {
		label := "shortcuts." + chord.key
		if i >= rectangleMaxShortcuts {
			notes = append(notes, ImportNote{importNoteSkipped, label, fmt.Sprintf("not imported: this project accepts at most %d shortcuts", rectangleMaxShortcuts)})
			continue
		}
		names := make([]string, len(chord.actions))
		for j, action := range chord.actions {
			names[j] = action.name
		}
		shortcut := Shortcut{Key: chord.keyName, Modifiers: chord.mods, Action: names[0]}
		if len(names) > 1 {
			shortcut = Shortcut{Key: chord.keyName, Modifiers: chord.mods, Actions: names}
			notes = append(notes, ImportNote{importNoteWarning, label, "shares one key combination with several actions; they are imported as one action cycle in this project's catalogue order"})
		}
		shortcuts = append(shortcuts, shortcut)
		notes = append(notes, ImportNote{importNoteImported, label, "imported as " + strings.Join(names, ", ")})
	}

	if len(shortcuts) == 0 {
		notes = append(notes, ImportNote{importNoteWarning, "shortcuts", "no shortcuts were imported; this project's default shortcuts apply"})
		return notes
	}
	data, err := json.Marshal(shortcuts)
	if err != nil {
		// Shortcut contains only strings, so this cannot fail in practice.
		notes = append(notes, ImportNote{importNoteSkipped, "shortcuts", "not imported: " + err.Error()})
		return notes
	}
	doc["shortcuts"] = data
	return notes
}

// rectangleChord is one key combination with the actions bound to it.
type rectangleChord struct {
	field   string
	key     string
	keyName string
	mods    []string
	actions []rectangleChordAction
}

type rectangleChordAction struct {
	upstream string
	name     string
	// rejectedInCycle marks an action that cannot be part of an action cycle:
	// a multi-window or stacked-window action.
	rejectedInCycle bool
	pos             int
}

// rectangleActionFor maps an upstream camelCase action to this project's action
// name and its position in the action catalogue. The bool reports whether the
// action may not be part of an action cycle (multi-window and stacked-window
// actions). restore is session-only and is placed after the catalogue, as the
// actions command lists it.
func rectangleActionFor(upstream string) (name string, rejectedInCycle bool, pos int, ok bool) {
	action := rectangleActionName(upstream)
	// Rectangle reads shortcuts by its own spelling only. A kebab-case name or one
	// of this project's aliases is not that spelling, and accepting it would bind
	// one action twice.
	if action == "restore" && upstream != "restore" {
		return "", false, 0, false
	}
	catalogue := ActionList()
	if action == "restore" {
		return "restore", false, len(catalogue), true
	}
	def, found := LookupAction(action)
	if !found || rectangleUpstreamName(def.Name) != upstream {
		return "", false, 0, false
	}
	for i, d := range catalogue {
		if d.Name == def.Name {
			return def.Name, def.kind == kindMultiWindow || def.kind == kindStackCycle || def.kind == kindTodo, i, true
		}
	}
	return "", false, 0, false
}

// rectangleActionName converts an upstream camelCase name to this project's
// kebab-case spelling, as scripts/check_action_parity.py does.
func rectangleActionName(upstream string) string {
	var b strings.Builder
	for i, r := range upstream {
		if i > 0 && unicode.IsUpper(r) {
			b.WriteByte('-')
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// rectangleKeyName maps a macOS virtual keycode to this project's key name.
func rectangleKeyName(code int64) (string, bool) {
	if code < 0 || code > 0xFFFF {
		return "", false
	}
	if name, ok := mouseButtonForKeyCode(code); ok {
		return name, true
	}
	name, ok := carbonKeyNames[uint32(code)]
	return name, ok
}

// rectangleModifiers returns the supported modifiers in validateShortcuts order
// and the flag bits this project does not support.
func rectangleModifiers(flags uint64) ([]string, uint64) {
	var mods []string
	var known uint64
	for _, m := range rectangleModifierFlags {
		known |= m.flag
		if flags&m.flag != 0 {
			mods = append(mods, m.name)
		}
	}
	return mods, flags &^ known
}

// decodeRectangleShortcut reads the keyCode and modifierFlags of one upstream
// shortcut.
func decodeRectangleShortcut(raw json.RawMessage) (int64, uint64, error) {
	var entry struct {
		KeyCode       *int64 `json:"keyCode"`
		ModifierFlags *int64 `json:"modifierFlags"`
	}
	if err := json.Unmarshal(raw, &entry); err != nil {
		return 0, 0, fmt.Errorf("shortcut must be an object: %w", err)
	}
	if entry.KeyCode == nil || entry.ModifierFlags == nil {
		return 0, 0, fmt.Errorf("shortcut must have integer keyCode and modifierFlags")
	}
	return *entry.KeyCode, uint64(*entry.ModifierFlags), nil
}

// parseRectangleObject decodes a JSON object. Null and other non-object values
// are rejected.
func parseRectangleObject(raw json.RawMessage, what string) (map[string]json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, fmt.Errorf("%s must be a JSON object: %w", what, err)
	}
	if obj == nil {
		return nil, fmt.Errorf("%s must be a JSON object", what)
	}
	return obj, nil
}

// rectangleMember returns a value member that is present and not JSON null.
func rectangleMember(value map[string]json.RawMessage, name string) (json.RawMessage, bool) {
	raw, ok := value[name]
	if !ok || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, false
	}
	return raw, true
}

// rectangleRequired returns the first present member among names.
func rectangleRequired(value map[string]json.RawMessage, names ...string) (json.RawMessage, error) {
	for _, name := range names {
		if raw, ok := rectangleMember(value, name); ok {
			return raw, nil
		}
	}
	return nil, fmt.Errorf("missing %s member", strings.Join(names, " or "))
}

func rectangleIntMember(value map[string]json.RawMessage) (int, error) {
	raw, err := rectangleRequired(value, "int")
	if err != nil {
		return 0, err
	}
	var n int
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, fmt.Errorf("int member is not an integer: %w", err)
	}
	return n, nil
}

// rectangleBoolDefault reads a boolean preference that is only used for a
// decision. A missing or malformed value counts as false.
func rectangleBoolDefault(defaults map[string]json.RawMessage, key string) bool {
	raw, ok := defaults[key]
	if !ok {
		return false
	}
	value, err := parseRectangleObject(raw, "defaults."+key)
	if err != nil {
		return false
	}
	member, ok := rectangleMember(value, "bool")
	if !ok {
		return false
	}
	var b bool
	if json.Unmarshal(member, &b) != nil {
		return false
	}
	return b
}

func sortedRawKeys(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func compactRectangleJSON(raw json.RawMessage) string {
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		return string(raw)
	}
	return b.String()
}

// runRectangleImport prints the converted settings document to out and one
// line per note to errOut. It only reads the input file.
func runRectangleImport(path string, out, errOut io.Writer) error {
	settings, notes, err := importRectangleConfigFile(path)
	if err != nil {
		return err
	}
	data, err := EncodeSettings(settings)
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

// rectangleAppShortcutFields maps the shortcut keys upstream exports for
// TodoManager.defaultsKeys and StackBadgeManager.defaultsKeys to the top-level
// settings member that holds each one.
var rectangleAppShortcutFields = map[string]string{
	"toggleTodo":       "toggleTodo",
	"reflowTodo":       "reflowTodo",
	"toggleStackBadge": "toggleStackBadge",
}

// rectangleShortcutAliases maps upstream WindowAction.aliasName values to the
// action name whose shortcut they stand in for.
var rectangleShortcutAliases = func() map[string]string {
	m := make(map[string]string, len(newWindowAliases))
	for name, alias := range newWindowAliases {
		m[alias] = name
	}
	return m
}()

// ignoredModifierNote warns that a shortcut carries modifier flag bits that are
// not imported.
func ignoredModifierNote(label string, unknown uint64) ImportNote {
	return ImportNote{importNoteWarning, label, fmt.Sprintf("ignored modifier flag bits 0x%x; this project supports only Shift, Control, Option and Command", unknown)}
}

// importRectangleAppShortcut decodes one Todo or stack badge shortcut. It
// returns a chord to import, with a warning when modifier bits were ignored, or
// only a note when it is skipped. An unbound shortcut (negative keyCode)
// returns neither, so the default applies.
func importRectangleAppShortcut(label string, raw json.RawMessage, allowAnyShortcut bool) (*rectangleChord, *ImportNote) {
	keyCode, flags, err := decodeRectangleShortcut(raw)
	if err != nil {
		return nil, &ImportNote{importNoteSkipped, label, "not imported: " + err.Error()}
	}
	if keyCode < 0 {
		return nil, nil
	}
	keyName, ok := rectangleKeyName(keyCode)
	if !ok {
		return nil, &ImportNote{importNoteSkipped, label, fmt.Sprintf("not imported: keyCode %d has no key name in this project", keyCode)}
	}
	mods, unknown := rectangleModifiers(flags)
	if len(mods) == 0 && !allowAnyShortcut && !isMouseButtonKey(keyName) {
		return nil, &ImportNote{importNoteSkipped, label, "not imported: shortcut has no Shift, Control, Option or Command modifier"}
	}
	if mods == nil {
		mods = []string{}
	}
	var note *ImportNote
	if unknown != 0 {
		warning := ignoredModifierNote(label, unknown)
		note = &warning
	}
	return &rectangleChord{key: strings.Join(mods, "+") + "+" + keyName, keyName: keyName, mods: mods}, note
}
