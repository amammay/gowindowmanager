package main

import (
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDefaultShortcutsMatchExistingBindings(t *testing.T) {
	s, err := validateShortcuts(defaultShortcuts())
	require.NoError(t, err)
	want := []string{"left-half", "right-half", "maximize"}
	for i := range want {
		if s[i].Action != want[i] || strings.Join(s[i].Modifiers, "+") != "Control+Option" {
			require.FailNowf(t, "test failure", "shortcut %d = %#v", i, s[i])
		}
	}
}

func TestDecodeAndNormalizeShortcutConfig(t *testing.T) {
	s, err := decodeShortcuts(strings.NewReader(`{"shortcuts":[{"key":"enter","modifiers":["cmd","Shift"],"action":"left"}]}`))
	require.NoError(t, err)
	require.Falsef(t, len(s) != 1 || s[0].Key != "Return" || s[0].Action != "left-half" || strings.Join(s[0].Modifiers, "+") != "Shift+Command", "got %#v", s)
	keys, mods := carbonShortcutValues(s)
	require.Falsef(t, keys[0] != 0x24 || mods[0] != (1<<8|1<<9), "Carbon values: %v %v", keys, mods)
}

func TestVersionedShortcutActionGroups(t *testing.T) {
	got, err := DecodeSettings(strings.NewReader(`{"version":1,"shortcuts":[{"key":"A","modifiers":["cmd"],"actions":[" left ","RIGHT"]}]}`))
	require.NoError(t, err)
	shortcut := got.Shortcuts[0]
	require.Falsef(t, shortcut.Action != "" || strings.Join(shortcut.Actions, ",") != "left-half,right-half", "normalized action group = %+v", shortcut)
	{
		got := shortcutActionList(shortcut)
		require.Truef(t, (strings.Join(got, ",")) == ("left-half,right-half"), "shortcut action list = %v", got)
	}
	encoded, err := EncodeSettings(got)
	require.NoError(t, err)
	decoded, err := DecodeSettings(strings.NewReader(string(encoded)))
	require.Falsef(t, err != nil || strings.Join(decoded.Shortcuts[0].Actions, ",") != "left-half,right-half", "action group round trip = %+v, err=%v", decoded.Shortcuts, err)

	for _, input := range []string{
		`{"version":1,"shortcuts":[{"key":"A","modifiers":["cmd"]}]}`,
		`{"version":1,"shortcuts":[{"key":"A","modifiers":["cmd"],"action":null,"actions":["left","right"]}]}`,
		`{"version":1,"shortcuts":[{"key":"A","modifiers":["cmd"],"action":"","actions":["left","right"]}]}`,
		`{"version":1,"shortcuts":[{"key":"A","modifiers":["cmd"],"action":"left","actions":null}]}`,
		`{"version":1,"shortcuts":[{"key":"A","modifiers":["cmd"],"actions":null}]}`,
		`{"version":1,"shortcuts":[{"key":"A","modifiers":["cmd"],"action":"left","actions":["right"]}]}`,
		`{"version":1,"shortcuts":[{"key":"A","modifiers":["cmd"],"action":"left","actions":[]}]}`,
		`{"version":1,"shortcuts":[{"key":"A","modifiers":["cmd"],"actions":["left"]}]}`,
		`{"version":1,"shortcuts":[{"key":"A","modifiers":["cmd"],"actions":[]}]}`,
		`{"version":1,"shortcuts":[{"key":"A","modifiers":["cmd"],"actions":["left","left-half"]}]}`,
		`{"version":1,"shortcuts":[{"key":"A","modifiers":["cmd"],"actions":["left","unknown"]}]}`,
	} {
		{
			_, err := DecodeSettings(strings.NewReader(input))
			assert.Errorf(t, err, "DecodeSettings(%s) unexpectedly succeeded", input)
		}
	}
	legacy := `{"shortcuts":[{"key":"A","modifiers":["cmd"],"actions":["left","right"]}]}`
	{
		_, err := DecodeSettings(strings.NewReader(legacy))
		require.Falsef(t, err == nil || !strings.Contains(err.Error(), "versioned settings"), "legacy action group error = %v; want versioned-settings error", err)
	}
	{
		_, err := DecodeSettings(strings.NewReader(`{"shortcuts":[{"key":"A","modifiers":["cmd"],"action":"left","actions":null}]}`))
		require.Error(t, err, "legacy config accepted an actions field")
	}
	{
		_, err := validateShortcuts([]Shortcut{
			{Key: "A", Modifiers: []string{"Command"}, Actions: []string{"left-half", "right-half"}},
			{Key: "a", Modifiers: []string{"cmd"}, Actions: []string{"center-half", "maximize"}},
		})
		require.Error(t, err, "two action groups with the same chord were accepted")
	}
}

func TestFunctionKeyShortcutVocabulary(t *testing.T) {
	for n, wantCode := range map[string]uint32{
		"F1": 0x7A, "F2": 0x78, "F3": 0x63, "F4": 0x76, "F5": 0x60,
		"F6": 0x61, "F7": 0x62, "F8": 0x64, "F9": 0x65, "F10": 0x6D,
		"F11": 0x67, "F12": 0x6F, "F13": 0x69, "F14": 0x6B, "F15": 0x71,
		"F16": 0x6A, "F17": 0x40, "F18": 0x4F, "F19": 0x50, "F20": 0x5A,
	} {
		t.Run(n, func(t *testing.T) {
			got, err := validateShortcuts([]Shortcut{{Key: strings.ToLower(n), Modifiers: []string{"Command"}, Action: "left-half"}})
			require.NoError(t, err)
			if got[0].Key != n {
				require.FailNowf(t, "test failure", "canonical key = %q; want %q", got[0].Key, n)
			}
			keys, _ := carbonShortcutValues(got)
			if keys[0] != wantCode {
				require.FailNowf(t, "test failure", "Carbon key code = %#x; want %#x", keys[0], wantCode)
			}
		})
	}
	for _, key := range []string{"F0", "F21"} {
		{
			_, err := validateShortcuts([]Shortcut{{Key: key, Modifiers: []string{"Command"}, Action: "left-half"}})
			assert.Errorf(t, err, "unsupported key %q was accepted", key)
		}
	}
	{
		_, err := validateShortcuts([]Shortcut{
			{Key: " F12 ", Modifiers: []string{"cmd", "shift"}, Action: "left-half"},
			{Key: "f12", Modifiers: []string{"Shift", "Command"}, Action: "right-half"},
		})
		assert.Error(t, err, "duplicate function key shortcut with normalized names was accepted")
	}
}

func TestANSIAndKeypadShortcutVocabulary(t *testing.T) {
	wantCodes := map[string]uint32{
		"0": 0x1D, "1": 0x12, "2": 0x13, "3": 0x14, "4": 0x15,
		"5": 0x17, "6": 0x16, "7": 0x1A, "8": 0x1C, "9": 0x19,
		"Equal": 0x18, "Minus": 0x1B, "RightBracket": 0x1E, "LeftBracket": 0x21,
		"Quote": 0x27, "Semicolon": 0x29, "Backslash": 0x2A, "Comma": 0x2B,
		"Slash": 0x2C, "Period": 0x2F, "Grave": 0x32,
		"KeypadDecimal": 0x41, "KeypadMultiply": 0x43, "KeypadPlus": 0x45,
		"KeypadClear": 0x47, "KeypadDivide": 0x4B, "KeypadEnter": 0x4C,
		"KeypadMinus": 0x4E, "KeypadEquals": 0x51, "Keypad0": 0x52,
		"Keypad1": 0x53, "Keypad2": 0x54, "Keypad3": 0x55, "Keypad4": 0x56,
		"Keypad5": 0x57, "Keypad6": 0x58, "Keypad7": 0x59, "Keypad8": 0x5B,
		"Keypad9": 0x5C,
	}
	for name, wantCode := range wantCodes {
		t.Run(name, func(t *testing.T) {
			got, err := validateShortcuts([]Shortcut{{Key: strings.ToLower(name), Modifiers: []string{"Command"}, Action: "left-half"}})
			require.NoError(t, err)
			if got[0].Key != name {
				require.FailNowf(t, "test failure", "canonical key = %q; want %q", got[0].Key, name)
			}
			keys, _ := carbonShortcutValues(got)
			if keys[0] != wantCode {
				require.FailNowf(t, "test failure", "Carbon key code = %#x; want %#x", keys[0], wantCode)
			}
		})
	}

	// The top-row 1 and keypad 1 are separate physical keys and may both bind.
	got, err := validateShortcuts([]Shortcut{
		{Key: "1", Modifiers: []string{"Command"}, Action: "left-half"},
		{Key: "Keypad1", Modifiers: []string{"Command"}, Action: "right-half"},
	})
	require.NoErrorf(t, err, "top-row and keypad digits should be distinct: %v", err)
	keys, _ := carbonShortcutValues(got)
	if keys[0] != 0x12 || keys[1] != 0x53 {
		require.FailNowf(t, "test failure", "top-row/keypad codes = %#x/%#x", keys[0], keys[1])
	}

	{
		_, err := validateShortcuts([]Shortcut{
			{Key: " keypad1 ", Modifiers: []string{"cmd", "shift"}, Action: "left-half"},
			{Key: "Keypad1", Modifiers: []string{"Shift", "Command"}, Action: "right-half"},
		})
		require.Error(t, err, "duplicate keypad shortcut with normalized names was accepted")
	}
}

func TestShortcutConfigRejectsInvalidAndDuplicateBindings(t *testing.T) {
	tests := []struct{ name, json string }{
		{"empty", `{"shortcuts":[]}`},
		{"invalid key", `{"shortcuts":[{"key":"NoSuchKey","modifiers":["Control"],"action":"left-half"}]}`},
		{"invalid modifier", `{"shortcuts":[{"key":"A","modifiers":["Fn"],"action":"left-half"}]}`},
		{"no modifiers", `{"shortcuts":[{"key":"A","modifiers":[],"action":"left-half"}]}`},
		{"invalid action", `{"shortcuts":[{"key":"A","modifiers":["Control"],"action":"wat"}]}`},
		{"duplicate alias action combo", `{"shortcuts":[{"key":"Left","modifiers":["Control","Option"],"action":"left"},{"key":"Left","modifiers":["Option","Control"],"action":"right"}]}`},
		{"unknown field", `{"shortcuts":[],"extra":true}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			{
				_, err := decodeShortcuts(strings.NewReader(tt.json))
				require.Error(t, err, "expected validation error")
			}
		})
	}
}

func TestMultiWindowActionCannotJoinHistoryActionCycle(t *testing.T) {
	for _, action := range []string{"tile-active-app", "cascade-active-app"} {
		_, err := validateShortcuts([]Shortcut{{Key: "A", Modifiers: []string{"Control"}, Actions: []string{action, "left-half"}}})
		require.Falsef(t, err == nil || !strings.Contains(err.Error(), "cannot be used in an action cycle"), "expected %s cycle rejection, got %v", action, err)
		{
			_, err := validateShortcuts([]Shortcut{{Key: "A", Modifiers: []string{"Control"}, Action: action}})
			require.NoErrorf(t, err, "single %s action rejected: %v", action, err)
		}
	}
}

func defaultShortcuts() []Shortcut {
	return DefaultSettings().Shortcuts
}

func decodeShortcuts(r io.Reader) ([]Shortcut, error) {
	c, err := decodeListenerConfig(r)
	return c.Shortcuts, err
}
