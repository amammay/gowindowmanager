package main

import (
	"encoding/json"
	"reflect"
)

// isRectangleAppShortcut reports whether name is a shortcut upstream exports
// for TodoManager.defaultsKeys or StackBadgeManager.defaultsKeys, which is held
// by the settings key of the same name.
func isRectangleAppShortcut(name string) bool {
	i, ok := settingsFieldIndex[name]
	return ok && reflect.TypeOf(SettingsSnapshot{}).Field(i).Type == reflect.TypeOf((*Shortcut)(nil))
}

// importRectangleAppShortcut decodes one Todo or stack badge shortcut. It
// returns a chord to import, with a warning when modifier bits were ignored, or
// only a note when it is skipped. An unbound shortcut (negative keyCode)
// returns neither, so the default applies.
func importRectangleAppShortcut(label string, raw json.RawMessage, allowAnyShortcut bool) (*rectangleChord, *ImportNote) {
	keyName, flags, bound, err := rectangleBinding(raw)
	if err != nil {
		note := notImportedNote(label, err)
		return nil, &note
	}
	if !bound {
		return nil, nil
	}
	mods, unknown := rectangleModifiers(flags)
	if len(mods) == 0 && !allowAnyShortcut && !isMouseButtonKey(keyName) {
		note := notImportedNote(label, errRectangleNoModifier)
		return nil, &note
	}
	if mods == nil {
		mods = []string{}
	}
	var note *ImportNote
	if unknown != 0 {
		warning := ignoredModifierNote(label, unknown)
		note = &warning
	}
	return &rectangleChord{key: rectangleChordKey(mods, keyName), keyName: keyName, mods: mods}, note
}
