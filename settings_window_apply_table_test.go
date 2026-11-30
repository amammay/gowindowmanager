package main

import "testing"

// A control resolved by the field tables is never also in settingsSpecialChanges,
// because applySettingsWindowChangeOn checks the tables first and would
// silently shadow the special apply function.
func TestSettingsSpecialChangesDoNotShadowFieldTables(t *testing.T) {
	for id := range settingsSpecialChanges {
		if settingsBoolFields[id] {
			t.Errorf("%s is a bool field and a special change", id)
		}
		if _, ok := settingsNumberFields[id]; ok {
			t.Errorf("%s is a number field and a special change", id)
		}
		if _, ok := settingsChoiceFields[id]; ok {
			t.Errorf("%s is a choice field and a special change", id)
		}
	}
}
