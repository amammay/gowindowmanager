package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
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
		if err == nil || !strings.Contains(err.Error(), "shortcut 1: at least one modifier is required") {
			t.Fatalf("DecodeSettings(%s) error = %v; want the modifier requirement", input, err)
		}
	}
}

func TestAllowAnyShortcutDecodeAcceptsModifierless(t *testing.T) {
	got, err := DecodeSettings(strings.NewReader(allowAnyDoc("true", allowAnyF13Maximize)))
	if err != nil {
		t.Fatalf("DecodeSettings: %v", err)
	}
	if !got.AllowAnyShortcut {
		t.Fatal("AllowAnyShortcut = false; want true")
	}
	if len(got.Shortcuts) != 1 || got.Shortcuts[0].Key != "F13" || len(got.Shortcuts[0].Modifiers) != 0 || got.Shortcuts[0].Action != "maximize" {
		t.Fatalf("Shortcuts = %+v; want one F13 maximize with no modifiers", got.Shortcuts)
	}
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
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v; want one containing %q", err, tc.want)
			}
		})
	}
}

func TestAllowAnyShortcutChordsWithAndWithoutModifiersAreDistinct(t *testing.T) {
	input := allowAnyDoc("true", allowAnyF13Maximize+`,{"key":"F13","modifiers":["Control"],"action":"left-half"}`)
	got, err := DecodeSettings(strings.NewReader(input))
	if err != nil {
		t.Fatalf("DecodeSettings reported %v; want distinct chords accepted", err)
	}
	if len(got.Shortcuts) != 2 {
		t.Fatalf("Shortcuts = %+v; want 2", got.Shortcuts)
	}
}

func TestAllowAnyShortcutSettingRejectsNonBoolean(t *testing.T) {
	for _, value := range []string{`null`, `"yes"`, `1`} {
		input := allowAnyDoc(value, `{"key":"Left","modifiers":["Control"],"action":"left-half"}`)
		_, err := DecodeSettings(strings.NewReader(input))
		if err == nil || !strings.Contains(err.Error(), "allowAnyShortcut") {
			t.Fatalf("allowAnyShortcut=%s error = %v; want error naming allowAnyShortcut", value, err)
		}
	}
}

func TestAllowAnyShortcutLegacyDocumentRejected(t *testing.T) {
	input := `{"allowAnyShortcut":true,"shortcuts":[` + allowAnyF13Maximize + `]}`
	if _, err := DecodeSettings(strings.NewReader(input)); err == nil {
		t.Fatal("legacy document with allowAnyShortcut succeeded; want rejection like other versioned-only booleans")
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
	if !strings.Contains(string(data), `"allowAnyShortcut": true`) || !strings.Contains(string(data), `"modifiers": []`) {
		t.Fatalf("encoded settings missing the flag or an empty modifier list:\n%s", data)
	}
	got, err := DecodeSettings(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("DecodeSettings(EncodeSettings) error = %v", err)
	}
	if !got.AllowAnyShortcut {
		t.Fatal("round trip lost allowAnyShortcut")
	}
	if len(got.Shortcuts) != 2 || got.Shortcuts[0].Key != "F13" || len(got.Shortcuts[0].Modifiers) != 0 {
		t.Fatalf("round trip Shortcuts = %+v; want the modifier-less F13 preserved", got.Shortcuts)
	}
}

func TestAllowAnyShortcutEncodeRejectsModifierlessWhenDisallowed(t *testing.T) {
	s := DefaultSettings()
	s.Shortcuts = []Shortcut{{Key: "F13", Modifiers: []string{}, Action: "maximize"}}
	if _, err := EncodeSettings(s); err == nil || !strings.Contains(err.Error(), "at least one modifier is required") {
		t.Fatalf("EncodeSettings error = %v; want the modifier requirement", err)
	}
}

func TestAllowAnyShortcutListenerReloadRegistersModifierless(t *testing.T) {
	old := []Shortcut{{Key: "Left", Modifiers: []string{"Control", "Option"}, Action: "left-half"}}
	cfg, err := DecodeSettings(strings.NewReader(allowAnyDoc("true", allowAnyF13Maximize)))
	if err != nil {
		t.Fatalf("DecodeSettings: %v", err)
	}
	f := &fakeReconfigurableHotkeys{}
	if err := replaceShortcutBindings(f, old, cfg.Shortcuts); err != nil {
		t.Fatalf("replaceShortcutBindings: %v", err)
	}
	if len(f.registered) != 1 || f.registered[0].Key != "F13" || len(f.registered[0].Modifiers) != 0 {
		t.Fatalf("registered = %+v; want one modifier-less F13", f.registered)
	}
	keys, mods := carbonShortcutValues(f.registered)
	if keys[0] != carbonKeys["F13"] || mods[0] != 0 {
		t.Fatalf("carbon key/mask = %#x/%#x; want F13 with mask 0", keys[0], mods[0])
	}
}

func TestAllowAnyShortcutPerformShortcutAcceptsModifierless(t *testing.T) {
	a := fakeState("a", Rect{20, 20, 100, 100})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a"}, displayList: singleDisplay}
	s := newFakeSession(backend, false)
	defer s.Close()
	if err := s.PerformShortcut(Shortcut{Key: "F13", Modifiers: []string{}, Action: "maximize"}); err != nil {
		t.Fatalf("PerformShortcut: %v", err)
	}
	if a.frame != (Rect{0, 0, 1000, 800}) {
		t.Fatalf("frame = %+v; want maximized", a.frame)
	}
}

func TestAllowAnyShortcutImporterSkipsWithoutFlag(t *testing.T) {
	settings, notes := importRectangleString(t, rectangleExport(`"maximize":{"keyCode":105,"modifierFlags":0}`, ""))
	if _, ok := findRectangleNote(notes, importNoteSkipped, "shortcuts.maximize"); !ok {
		t.Fatalf("notes = %+v; want a skip note for the modifier-less shortcut", notes)
	}
	if settings.AllowAnyShortcut {
		t.Fatal("AllowAnyShortcut = true; want false without the flag")
	}
	for _, s := range settings.Shortcuts {
		if s.Key == "F13" {
			t.Fatalf("modifier-less shortcut imported without the flag: %+v", s)
		}
	}
}

func TestAllowAnyShortcutImporterImportsWithFlag(t *testing.T) {
	input := rectangleExport(`"maximize":{"keyCode":105,"modifierFlags":0}`, `"allowAnyShortcut":{"bool":true}`)
	settings, notes := importRectangleString(t, input)
	if _, ok := findRectangleNote(notes, importNoteSkipped, "shortcuts.maximize"); ok {
		t.Fatalf("notes = %+v; want no skip note when allowAnyShortcut is on", notes)
	}
	if !settings.AllowAnyShortcut {
		t.Fatal("AllowAnyShortcut = false; want true from the imported default")
	}
	found := false
	for _, s := range settings.Shortcuts {
		if s.Key == "F13" && len(s.Modifiers) == 0 && s.Action == "maximize" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Shortcuts = %+v; want the modifier-less F13 maximize", settings.Shortcuts)
	}
}

func TestAllowAnyShortcutExporterWritesZeroFlagsAndRoundTrips(t *testing.T) {
	s := DefaultSettings()
	s.AllowAnyShortcut = true
	s.Shortcuts = []Shortcut{{Key: "F13", Modifiers: []string{}, Action: "maximize"}}

	shortcuts, _ := exportedRectangleShortcuts(t, s)
	got := shortcuts["maximize"]
	if got.ModifierFlags != 0 || got.KeyCode != 105 {
		t.Fatalf("maximize = %+v; want keyCode 105 and modifierFlags 0", got)
	}
	if defaults := exportedRectangleDefaults(t, s); string(defaults["allowAnyShortcut"]["bool"]) != "true" {
		t.Fatalf("allowAnyShortcut default = %v; want bool true", defaults["allowAnyShortcut"])
	}

	data, _, err := ExportRectangleConfig(s)
	if err != nil {
		t.Fatalf("ExportRectangleConfig: %v", err)
	}
	back, _, err := ImportRectangleConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("ImportRectangleConfig(export): %v", err)
	}
	if !back.AllowAnyShortcut || len(back.Shortcuts) != 1 || back.Shortcuts[0].Key != "F13" || len(back.Shortcuts[0].Modifiers) != 0 {
		t.Fatalf("round trip = allow %v shortcuts %+v; want the modifier-less F13 preserved", back.AllowAnyShortcut, back.Shortcuts)
	}
}
