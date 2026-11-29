package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const allowAnyF13Maximize = `{"key":"F13","modifiers":[],"action":"maximize"}`

func allowAnyDoc(allow string, shortcuts string) string {
	return `{"version":1,"allowAnyShortcut":` + allow + `,"shortcuts":[` + shortcuts + `]}`
}

func TestAllowAnyShortcutDecodeRejectsModifierlessByDefault(t *testing.T) {
	for _, input := range []string{
		`{"version":1,"shortcuts":[` + allowAnyF13Maximize + `]}`,
		allowAnyDoc("false", allowAnyF13Maximize),
	} {
		_, err := DecodeSettings(strings.NewReader(input))
		require.Falsef(t, err == nil || !strings.Contains(err.Error(), "shortcut 1: at least one modifier is required"), "DecodeSettings(%s) error = %v; want the modifier requirement", input, err)
	}
}

func TestAllowAnyShortcutDecodeAcceptsModifierless(t *testing.T) {
	got, err := DecodeSettings(strings.NewReader(allowAnyDoc("true", allowAnyF13Maximize)))
	require.NoErrorf(t, err, "DecodeSettings: %v", err)
	require.True(t, got.AllowAnyShortcut, "AllowAnyShortcut = false; want true")
	require.Falsef(t, len(got.Shortcuts) != 1 || got.Shortcuts[0].Key != "F13" || len(got.Shortcuts[0].Modifiers) != 0 || got.Shortcuts[0].Action != "maximize", "Shortcuts = %+v; want one F13 maximize with no modifiers", got.Shortcuts)
}

func TestAllowAnyShortcutKeepsOtherRules(t *testing.T) {
	var many []string
	for c := 'A'; c <= 'Z'; c++ {
		many = append(many, fmt.Sprintf(`{"key":"%c","modifiers":[],"action":"maximize"}`, c))
	}
	for i := 1; i <= 7; i++ {
		many = append(many, fmt.Sprintf(`{"key":"F%d","modifiers":[],"action":"maximize"}`, i))
	}
	tests := []struct {
		name, input, want string
	}{
		{"unknown key", allowAnyDoc("true", `{"key":"NoSuchKey","modifiers":[],"action":"maximize"}`), "unsupported key"},
		{"duplicate chord", allowAnyDoc("true", allowAnyF13Maximize+","+allowAnyF13Maximize), "duplicate shortcut"},
		{"bad modifier name", allowAnyDoc("true", `{"key":"F13","modifiers":["Fn"],"action":"maximize"}`), "unsupported modifier"},
		{"bad action", allowAnyDoc("true", `{"key":"F13","modifiers":[],"action":"wat"}`), "invalid action"},
		{"over the shortcut cap", allowAnyDoc("true", strings.Join(many, ",")), "between 1 and 32"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := DecodeSettings(strings.NewReader(tc.input))
			require.Falsef(t, err == nil || !strings.Contains(err.Error(), tc.want), "error = %v; want one containing %q", err, tc.want)
		})
	}
}

func TestAllowAnyShortcutChordsWithAndWithoutModifiersAreDistinct(t *testing.T) {
	input := allowAnyDoc("true", allowAnyF13Maximize+`,{"key":"F13","modifiers":["Control"],"action":"left-half"}`)
	got, err := DecodeSettings(strings.NewReader(input))
	require.NoErrorf(t, err, "DecodeSettings reported %v; want distinct chords accepted", err)
	require.Lenf(t, got.Shortcuts, 2, "Shortcuts = %+v; want 2", got.Shortcuts)
}

func TestAllowAnyShortcutSettingRejectsNonBoolean(t *testing.T) {
	for _, value := range []string{`null`, `"yes"`, `1`} {
		input := allowAnyDoc(value, `{"key":"Left","modifiers":["Control"],"action":"left-half"}`)
		_, err := DecodeSettings(strings.NewReader(input))
		require.Falsef(t, err == nil || !strings.Contains(err.Error(), "allowAnyShortcut"), "allowAnyShortcut=%s error = %v; want error naming allowAnyShortcut", value, err)
	}
}

func TestAllowAnyShortcutLegacyDocumentRejected(t *testing.T) {
	input := `{"allowAnyShortcut":true,"shortcuts":[` + allowAnyF13Maximize + `]}`
	{
		_, err := DecodeSettings(strings.NewReader(input))
		require.Error(t, err, "legacy document with allowAnyShortcut succeeded; want rejection like other versioned-only booleans")
	}
}

func TestAllowAnyShortcutEncodeRoundTrip(t *testing.T) {
	s := DefaultSettings()
	s.AllowAnyShortcut = true
	s.Shortcuts = []Shortcut{
		{Key: "F13", Modifiers: []string{}, Action: "maximize"},
		{Key: "Left", Modifiers: []string{"Control", "Option"}, Action: "left-half"},
	}
	data := mustEncode(t, s)
	require.Falsef(t, !strings.Contains(string(data), `"allowAnyShortcut": true`) || !strings.Contains(string(data), `"modifiers": []`), "encoded settings missing the flag or an empty modifier list:\n%s", data)
	got, err := DecodeSettings(bytes.NewReader(data))
	require.NoErrorf(t, err, "DecodeSettings(EncodeSettings) error = %v", err)
	require.True(t, got.AllowAnyShortcut, "round trip lost allowAnyShortcut")
	require.Falsef(t, len(got.Shortcuts) != 2 || got.Shortcuts[0].Key != "F13" || len(got.Shortcuts[0].Modifiers) != 0, "round trip Shortcuts = %+v; want the modifier-less F13 preserved", got.Shortcuts)
}

func TestAllowAnyShortcutEncodeRejectsModifierlessWhenDisallowed(t *testing.T) {
	s := DefaultSettings()
	s.Shortcuts = []Shortcut{{Key: "F13", Modifiers: []string{}, Action: "maximize"}}
	{
		_, err := EncodeSettings(s)
		require.Falsef(t, err == nil || !strings.Contains(err.Error(), "at least one modifier is required"), "EncodeSettings error = %v; want the modifier requirement", err)
	}
}

func TestAllowAnyShortcutListenerReloadRegistersModifierless(t *testing.T) {
	old := []Shortcut{{Key: "Left", Modifiers: []string{"Control", "Option"}, Action: "left-half"}}
	cfg, err := DecodeSettings(strings.NewReader(allowAnyDoc("true", allowAnyF13Maximize)))
	require.NoErrorf(t, err, "DecodeSettings: %v", err)
	f := &fakeReconfigurableHotkeys{}
	{
		err := replaceShortcutBindings(f, old, cfg.Shortcuts)
		require.NoErrorf(t, err, "replaceShortcutBindings: %v", err)
	}
	if len(f.registered) != 1 || f.registered[0].Key != "F13" || len(f.registered[0].Modifiers) != 0 {
		require.FailNowf(t, "test failure", "registered = %+v; want one modifier-less F13", f.registered)
	}
	keys, mods := carbonShortcutValues(f.registered)
	if keys[0] != carbonKeys["F13"] || mods[0] != 0 {
		require.FailNowf(t, "test failure", "carbon key/mask = %#x/%#x; want F13 with mask 0", keys[0], mods[0])
	}
}

func TestAllowAnyShortcutPerformShortcutAcceptsModifierless(t *testing.T) {
	s, a := modeSession(t, SubsequentNone, Rect{20, 20, 100, 100}, 1, singleDisplay)
	{
		err := s.PerformShortcut(Shortcut{Key: "F13", Modifiers: []string{}, Action: "maximize"})
		require.NoErrorf(t, err, "PerformShortcut: %v", err)
	}
	wantFrame(t, a, Rect{0, 0, 1000, 800})
}

func TestAllowAnyShortcutImporterSkipsWithoutFlag(t *testing.T) {
	settings, notes := importRectangleString(t, rectangleExport(`"maximize":{"keyCode":105,"modifierFlags":0}`, ""))
	{
		_, ok := findRectangleNote(notes, importNoteSkipped, "shortcuts.maximize")
		require.Truef(t, ok, "notes = %+v; want a skip note for the modifier-less shortcut", notes)
	}
	require.False(t, settings.AllowAnyShortcut, "AllowAnyShortcut = true; want false without the flag")
	for _, s := range settings.Shortcuts {
		require.NotEqualf(t, string("F13"), s.Key, "modifier-less shortcut imported without the flag: %+v", s)
	}
}

func TestAllowAnyShortcutImporterImportsWithFlag(t *testing.T) {
	input := rectangleExport(`"maximize":{"keyCode":105,"modifierFlags":0}`, `"allowAnyShortcut":{"bool":true}`)
	settings, notes := importRectangleString(t, input)
	{
		_, ok := findRectangleNote(notes, importNoteSkipped, "shortcuts.maximize")
		require.Falsef(t, ok, "notes = %+v; want no skip note when allowAnyShortcut is on", notes)
	}
	require.True(t, settings.AllowAnyShortcut, "AllowAnyShortcut = false; want true from the imported default")
	found := false
	for _, s := range settings.Shortcuts {
		if s.Key == "F13" && len(s.Modifiers) == 0 && s.Action == "maximize" {
			found = true
		}
	}
	require.Truef(t, found, "Shortcuts = %+v; want the modifier-less F13 maximize", settings.Shortcuts)
}

func TestAllowAnyShortcutExporterWritesZeroFlagsAndRoundTrips(t *testing.T) {
	s := DefaultSettings()
	s.AllowAnyShortcut = true
	s.Shortcuts = []Shortcut{{Key: "F13", Modifiers: []string{}, Action: "maximize"}}

	shortcuts, _ := exportedRectangleShortcuts(t, s)
	got := shortcuts["maximize"]
	require.Falsef(t, got.ModifierFlags != 0 || got.KeyCode != 105, "maximize = %+v; want keyCode 105 and modifierFlags 0", got)
	if defaults := exportedRectangleDefaults(t, s); string(defaults["allowAnyShortcut"]["bool"]) != "true" {
		require.FailNowf(t, "test failure", "allowAnyShortcut default = %v; want bool true", defaults["allowAnyShortcut"])
	}

	data, _, err := ExportRectangleConfig(s)
	require.NoErrorf(t, err, "ExportRectangleConfig: %v", err)
	back, _, err := ImportRectangleConfig(bytes.NewReader(data))
	require.NoErrorf(t, err, "ImportRectangleConfig(export): %v", err)
	require.Falsef(t, !back.AllowAnyShortcut || len(back.Shortcuts) != 1 || back.Shortcuts[0].Key != "F13" || len(back.Shortcuts[0].Modifiers) != 0, "round trip = allow %v shortcuts %+v; want the modifier-less F13 preserved", back.AllowAnyShortcut, back.Shortcuts)
}
