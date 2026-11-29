package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// decodeSettingsShortcuts decodes shortcutPreset and shortcuts. A document
// without shortcuts takes those of its preset.
func decodeSettingsShortcuts(doc settingsDocument, settings *SettingsSnapshot) error {
	if len(doc.ShortcutPreset) > 0 {
		if err := decodeNonNull("shortcutPreset", doc.ShortcutPreset, "a string", &settings.ShortcutPreset); err != nil {
			return err
		}
		if settings.ShortcutPreset == "" {
			return fmt.Errorf("shortcutPreset must not be empty")
		}
	}
	if len(doc.Shortcuts) > 0 {
		shortcuts, err := decodeShortcutList(doc.Shortcuts, true)
		if err != nil {
			return err
		}
		settings.Shortcuts = shortcuts
	} else if settings.ShortcutPreset != shortcutPresetGo {
		shortcuts, err := shortcutPresetShortcuts(settings.ShortcutPreset)
		if err != nil {
			return err
		}
		settings.Shortcuts = shortcuts
	}
	return nil
}

func decodeShortcutList(raw json.RawMessage, strict bool) ([]Shortcut, error) {
	var shortcuts []Shortcut
	var err error
	if strict {
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		err = dec.Decode(&shortcuts)
		if err == nil {
			err = ensureJSONEOF(dec)
		}
	} else {
		err = json.Unmarshal(raw, &shortcuts)
	}
	if err != nil {
		return nil, fmt.Errorf("decode shortcut list: %w", err)
	}
	if shortcuts == nil {
		return nil, fmt.Errorf("shortcut list must be an array")
	}
	var entries []map[string]json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("decode shortcut list: %w", err)
	}
	for i, entry := range entries {
		var hasAction, hasActions bool
		for key, value := range entry {
			if strings.EqualFold(key, "action") {
				hasAction = true
				if strict && bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
					return nil, fmt.Errorf("shortcut %d: action must not be null", i+1)
				}
			}
			if strings.EqualFold(key, "actions") {
				hasActions = true
				if !strict {
					return nil, fmt.Errorf("shortcut %d: action groups require versioned settings", i+1)
				}
				if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
					return nil, fmt.Errorf("shortcut %d: actions must not be null", i+1)
				}
			}
		}
		if strict && hasAction == hasActions {
			return nil, fmt.Errorf("shortcut %d: exactly one of action or actions is required", i+1)
		}
	}
	return shortcuts, nil
}
