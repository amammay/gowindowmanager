package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"io"
	"math"
	"reflect"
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
	for _, k := range settingsKeys {
		if s, ok := settingsField(&valid, k.key).(**Shortcut); ok && *s != nil {
			shortcuts[k.key] = map[string]any{"keyCode": rectangleKeyCode((*s).Key), "modifierFlags": rectangleExportFlags((*s).Modifiers)}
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
	fields := make(map[string]any, len(settingsKeys))
	for _, k := range settingsKeys {
		switch {
		case k.rect == 0:
		case k.export != nil:
			fields[k.key] = k.export(s)
		default:
			fields[k.key] = reflect.ValueOf(settingsField(&s, k.key)).Elem().Interface()
		}
	}
	return fields
}

// Rectangle's codes for an optional bool default, read back by
// convertRectangleOptionalBool.
const (
	rectangleOptionalUnset = 0
	rectangleOptionalTrue  = 1
	rectangleOptionalFalse = 2
)

// rectangleTitleBarOff is the doubleClickTitleBar code for no action. Each
// action is coded as its index plus one, so the codes of actions start at 1.
const rectangleTitleBarOff = 0

// encodeRectangleDefault wraps one value in the single-member object that
// convertRectangleDefault reads for the same kind. A kind's field has a fixed Go
// type; a field of another type is an error, as is a value Rectangle cannot
// represent. A nil result means the value is unset and is left out.
func encodeRectangleDefault(kind rectangleValueKind, field any) (map[string]any, error) {
	switch kind {
	case rectBool:
		if v, ok := field.(bool); ok {
			return map[string]any{"bool": v}, nil
		}
	case rectOptionalBool:
		if code, ok := rectangleOptionalBoolCode(field); ok {
			return map[string]any{"int": code}, nil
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
			return encodeRectangleSubsequentMode(v)
		}
	case rectBundleIDList:
		if v, ok := field.([]string); ok {
			return rectangleStringDefault(compactRectangleArray(v))
		}
	case rectDisabledApps:
		if v, ok := field.([]string); ok {
			return rectangleStringDefault(compactRectangleStrings(v))
		}
	case rectNewWindowAction, rectString:
		if v, ok := field.(string); ok {
			return rectangleStringOrUnset(v), nil
		}
	case rectSnapAreas:
		if v, ok := field.(map[snaparea.Directional]snaparea.Config); ok {
			return encodeRectangleSnapAreas(v)
		}
	case rectFootprintColor:
		if v, ok := field.(*footprintColor); ok {
			return encodeRectangleFootprintColor(v)
		}
	case rectTitleBarAction:
		if v, ok := field.(string); ok {
			return encodeRectangleTitleBarAction(v)
		}
	}
	return nil, fmt.Errorf("no export conversion for kind %d and value %T", kind, field)
}

// rectangleOptionalBoolCode returns Rectangle's code for an optional bool. A
// plain bool is true or false. A nil pointer is notSet, which Rectangle exports
// as 0 and reads back as unset. The second result is false for any other type.
func rectangleOptionalBoolCode(field any) (int, bool) {
	switch v := field.(type) {
	case bool:
		if v {
			return rectangleOptionalTrue, true
		}
		return rectangleOptionalFalse, true
	case *bool:
		switch {
		case v == nil:
			return rectangleOptionalUnset, true
		case *v:
			return rectangleOptionalTrue, true
		}
		return rectangleOptionalFalse, true
	}
	return 0, false
}

// encodeRectangleSubsequentMode returns the number Rectangle uses for a
// subsequent execution mode. It is the inverse of rectangleSubsequentModes.
func encodeRectangleSubsequentMode(mode SubsequentExecutionMode) (map[string]any, error) {
	n, found := rectangleSubsequentNumbers[mode]
	if !found {
		return nil, fmt.Errorf("unknown subsequentExecutionMode %q", mode)
	}
	return map[string]any{"int": n}, nil
}

// rectangleStringDefault wraps the JSON text of a string-valued default, or
// returns the error from encoding it.
func rectangleStringDefault(encoded string, err error) (map[string]any, error) {
	if err != nil {
		return nil, err
	}
	return map[string]any{"string": encoded}, nil
}

// rectangleStringOrUnset wraps a string default. An empty string is unset, which
// Rectangle encodes as an empty object.
func rectangleStringOrUnset(v string) map[string]any {
	if v == "" {
		return map[string]any{}
	}
	return map[string]any{"string": v}
}

// encodeRectangleSnapAreas encodes the snap area map as upstream's JSON text. An
// unconfigured map is unset, which Rectangle encodes as an empty object.
func encodeRectangleSnapAreas(v map[snaparea.Directional]snaparea.Config) (map[string]any, error) {
	if v == nil {
		return map[string]any{}, nil
	}
	return rectangleStringDefault(rectangleSnapAreaJSON(v))
}

// encodeRectangleFootprintColor encodes the footprint color as upstream's
// CodableColor JSON text. An unset color is an empty object.
func encodeRectangleFootprintColor(v *footprintColor) (map[string]any, error) {
	if v == nil {
		return map[string]any{}, nil
	}
	return rectangleStringDefault(rectangleFootprintColorJSON(*v))
}

// encodeRectangleTitleBarAction returns the doubleClickTitleBar code of an
// action name, or the off code for the empty name.
func encodeRectangleTitleBarAction(action string) (map[string]any, error) {
	if action == "" {
		return map[string]any{"int": rectangleTitleBarOff}, nil
	}
	raw, found := titleBarRawForAction(action)
	if !found {
		return nil, fmt.Errorf("doubleClickTitleBar %q has no Rectangle action", action)
	}
	return map[string]any{"int": raw + 1}, nil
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
