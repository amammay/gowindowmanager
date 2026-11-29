package main

import (
	"bytes"
	"encoding/json"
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
// that this project can represent to its conversion, as settingsKeys declares
// it. The keys are spelled the same here as upstream.
var rectangleImportableKeys = func() map[string]rectangleValueKind {
	kinds := map[string]rectangleValueKind{}
	for _, k := range settingsKeys {
		if k.rect != 0 {
			kinds[k.key] = k.rect
		}
	}
	return kinds
}()

// rectangleNotImportedKeys lists supported or partial upstream preferences that
// are deliberately not imported, with the reason shown in the unsupported note.
var rectangleNotImportedKeys = map[string]string{
	"alternateDefaultShortcuts": "no key of its own in this project; explicit shortcuts are imported instead, and Rectangle's preset binding list is not reproduced",
	"cycleSizesIsChanged":       "no key of its own in this project; it only decides whether selectedCycleSizes is imported, because this project models a changed bitmask as the key being present",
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
			notes = append(notes, notImportedNote(label, err))
			continue
		}
		raw, err := convertRectangleDefault(kind, value, cycleSizesChanged)
		if err != nil {
			notes = append(notes, notImportedNote(label, err))
			continue
		}
		if raw == nil {
			// An unset optional bool keeps this project's default without a note.
			continue
		}
		if err := validateRectangleValue(key, raw); err != nil {
			notes = append(notes, notImportedNote(label, err))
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
