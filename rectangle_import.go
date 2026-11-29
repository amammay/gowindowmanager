package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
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

// ImportRectangleConfig converts a RectangleConfig.json export into this
// project's versioned settings. It only reads r. Keys that are not imported
// keep this project's defaults. On error the snapshot and notes are zero.
func ImportRectangleConfig(r io.Reader) (SettingsSnapshot, []ImportNote, error) {
	top, shortcutObjects, defaults, err := readRectangleExport(r)
	if err != nil {
		return SettingsSnapshot{}, nil, err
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

	data, err := json.Marshal(doc)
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
