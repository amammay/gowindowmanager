package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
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

// notImportedNote reports an item that is skipped because of err.
func notImportedNote(label string, err error) ImportNote {
	return ImportNote{importNoteSkipped, label, "not imported: " + err.Error()}
}

// ignoredModifierNote warns that a shortcut carries modifier flag bits that are
// not imported.
func ignoredModifierNote(label string, unknown uint64) ImportNote {
	return ImportNote{importNoteWarning, label, fmt.Sprintf("ignored modifier flag bits 0x%x; this project supports only Shift, Control, Option and Command", unknown)}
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

func compactRectangleJSON(raw json.RawMessage) string {
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		return string(raw)
	}
	return b.String()
}
