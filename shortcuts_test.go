package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
)

func TestDefaultShortcutsMatchExistingBindings(t *testing.T) {
	s, err := validateShortcuts(defaultShortcuts())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"left-half", "right-half", "maximize"}
	for i := range want {
		if s[i].Action != want[i] || strings.Join(s[i].Modifiers, "+") != "Control+Option" {
			t.Fatalf("shortcut %d = %#v", i, s[i])
		}
	}
}

func TestDecodeAndNormalizeShortcutConfig(t *testing.T) {
	s, err := decodeShortcuts(strings.NewReader(`{"shortcuts":[{"key":"enter","modifiers":["cmd","Shift"],"action":"left"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if len(s) != 1 || s[0].Key != "Return" || s[0].Action != "left-half" || strings.Join(s[0].Modifiers, "+") != "Shift+Command" {
		t.Fatalf("got %#v", s)
	}
	keys, mods := carbonShortcutValues(s)
	if keys[0] != 0x24 || mods[0] != (1<<8|1<<9) {
		t.Fatalf("Carbon values: %v %v", keys, mods)
	}
}

func TestVersionedShortcutActionGroups(t *testing.T) {
	got, err := DecodeSettings(strings.NewReader(`{"version":1,"shortcuts":[{"key":"A","modifiers":["cmd"],"actions":[" left ","RIGHT"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	shortcut := got.Shortcuts[0]
	if shortcut.Action != "" || strings.Join(shortcut.Actions, ",") != "left-half,right-half" {
		t.Fatalf("normalized action group = %+v", shortcut)
	}
	if got := shortcutActionList(shortcut); strings.Join(got, ",") != "left-half,right-half" {
		t.Fatalf("shortcut action list = %v", got)
	}
	encoded, err := EncodeSettings(got)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeSettings(strings.NewReader(string(encoded)))
	if err != nil || strings.Join(decoded.Shortcuts[0].Actions, ",") != "left-half,right-half" {
		t.Fatalf("action group round trip = %+v, err=%v", decoded.Shortcuts, err)
	}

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
		if _, err := DecodeSettings(strings.NewReader(input)); err == nil {
			t.Errorf("DecodeSettings(%s) unexpectedly succeeded", input)
		}
	}
	legacy := `{"shortcuts":[{"key":"A","modifiers":["cmd"],"actions":["left","right"]}]}`
	if _, err := DecodeSettings(strings.NewReader(legacy)); err == nil || !strings.Contains(err.Error(), "versioned settings") {
		t.Fatalf("legacy action group error = %v; want versioned-settings error", err)
	}
	if _, err := DecodeSettings(strings.NewReader(`{"shortcuts":[{"key":"A","modifiers":["cmd"],"action":"left","actions":null}]}`)); err == nil {
		t.Fatal("legacy config accepted an actions field")
	}
	if _, err := validateShortcuts([]Shortcut{
		{Key: "A", Modifiers: []string{"Command"}, Actions: []string{"left-half", "right-half"}},
		{Key: "a", Modifiers: []string{"cmd"}, Actions: []string{"center-half", "maximize"}},
	}); err == nil {
		t.Fatal("two action groups with the same chord were accepted")
	}
}

func TestInvalidActionGroupConfigIsRejectedBeforeListenerStarts(t *testing.T) {
	path := t.TempDir() + "/invalid.json"
	if err := os.WriteFile(path, []byte(`{"version":1,"shortcuts":[{"key":"A","modifiers":["cmd"],"action":"left","actions":["right"]}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	listens := 0
	err := execute([]string{"listen", "--config", path}, io.Discard, io.Discard, func(string, SettingsSnapshot) error { return nil }, func(context.Context, listenerConfig, *listenerReload, listenOptions, func(error)) error {
		listens++
		return nil
	})
	if err == nil || listens != 0 {
		t.Fatalf("error=%v listener starts=%d; want rejected before listener starts", err, listens)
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
			if err != nil {
				t.Fatal(err)
			}
			if got[0].Key != n {
				t.Fatalf("canonical key = %q; want %q", got[0].Key, n)
			}
			keys, _ := carbonShortcutValues(got)
			if keys[0] != wantCode {
				t.Fatalf("Carbon key code = %#x; want %#x", keys[0], wantCode)
			}
		})
	}
	for _, key := range []string{"F0", "F21"} {
		if _, err := validateShortcuts([]Shortcut{{Key: key, Modifiers: []string{"Command"}, Action: "left-half"}}); err == nil {
			t.Errorf("unsupported key %q was accepted", key)
		}
	}
	if _, err := validateShortcuts([]Shortcut{
		{Key: " F12 ", Modifiers: []string{"cmd", "shift"}, Action: "left-half"},
		{Key: "f12", Modifiers: []string{"Shift", "Command"}, Action: "right-half"},
	}); err == nil {
		t.Error("duplicate function key shortcut with normalized names was accepted")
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
			if err != nil {
				t.Fatal(err)
			}
			if got[0].Key != name {
				t.Fatalf("canonical key = %q; want %q", got[0].Key, name)
			}
			keys, _ := carbonShortcutValues(got)
			if keys[0] != wantCode {
				t.Fatalf("Carbon key code = %#x; want %#x", keys[0], wantCode)
			}
		})
	}

	// The top-row 1 and keypad 1 are separate physical keys and may both bind.
	got, err := validateShortcuts([]Shortcut{
		{Key: "1", Modifiers: []string{"Command"}, Action: "left-half"},
		{Key: "Keypad1", Modifiers: []string{"Command"}, Action: "right-half"},
	})
	if err != nil {
		t.Fatalf("top-row and keypad digits should be distinct: %v", err)
	}
	keys, _ := carbonShortcutValues(got)
	if keys[0] != 0x12 || keys[1] != 0x53 {
		t.Fatalf("top-row/keypad codes = %#x/%#x", keys[0], keys[1])
	}

	if _, err := validateShortcuts([]Shortcut{
		{Key: " keypad1 ", Modifiers: []string{"cmd", "shift"}, Action: "left-half"},
		{Key: "Keypad1", Modifiers: []string{"Shift", "Command"}, Action: "right-half"},
	}); err == nil {
		t.Fatal("duplicate keypad shortcut with normalized names was accepted")
	}
}

func TestRepeatedMaximizeSettingDecodes(t *testing.T) {
	c, err := decodeListenerConfig(strings.NewReader(`{"repeatedMaximizeRestoresPrevious":true,"shortcuts":[{"key":"A","modifiers":["Control"],"action":"restore"}]}`))
	if err != nil || !c.RepeatedMaximizeRestoresPrevious {
		t.Fatalf("config=%+v err=%v", c, err)
	}
}

func TestConfigCanOmitShortcutsButRejectNull(t *testing.T) {
	c, err := decodeListenerConfig(strings.NewReader(`{"repeatedMaximizeRestoresPrevious":true}`))
	if err != nil || !c.RepeatedMaximizeRestoresPrevious || len(c.Shortcuts) != 3 || c.SubsequentExecutionMode != SubsequentNone {
		t.Fatalf("config=%+v err=%v", c, err)
	}
	if _, err := decodeListenerConfig(strings.NewReader(`{"shortcuts":null}`)); err == nil {
		t.Fatal("expected null shortcuts to be rejected")
	}
}

func TestLegacyConfigCompatibilityForNullAndEmptyOptionalFields(t *testing.T) {
	for _, input := range []string{
		`null`,
		`{}`,
		`{"repeatedMaximizeRestoresPrevious":null,"subsequentExecutionMode":null}`,
		`{"repeatedMaximizeRestoresPrevious":false,"subsequentExecutionMode":""}`,
	} {
		got, err := DecodeSettings(strings.NewReader(input))
		if err != nil {
			t.Errorf("DecodeSettings(%s): %v", input, err)
			continue
		}
		defaults := DefaultSettings()
		if len(got.Shortcuts) != len(defaults.Shortcuts) || got.RepeatedMaximizeRestoresPrevious || got.SubsequentExecutionMode != SubsequentNone {
			t.Errorf("DecodeSettings(%s) = %+v; want legacy defaults %+v", input, got, defaults)
		}
	}
}

func TestLegacyNestedShortcutPropertiesRemainCompatible(t *testing.T) {
	got, err := DecodeSettings(strings.NewReader(`{"shortcuts":[{"key":"A","modifiers":["Control"],"action":"left-half","futureField":true}]}`))
	if err != nil || len(got.Shortcuts) != 1 || got.Shortcuts[0].Action != "left-half" {
		t.Fatalf("legacy shortcut config = %+v err=%v", got, err)
	}
}

func TestLegacyDuplicateScalarDecodingPreservesGoCompatibility(t *testing.T) {
	if _, err := DecodeSettings(strings.NewReader(`{"subsequentExecutionMode":4,"subsequentExecutionMode":"resize"}`)); err == nil {
		t.Fatal("legacy wrong-typed duplicate scalar was accepted")
	}
	got, err := DecodeSettings(strings.NewReader(`{"subsequentExecutionMode":"resize","subsequentExecutionMode":null}`))
	if err != nil || got.SubsequentExecutionMode != SubsequentResize {
		t.Fatalf("legacy null duplicate = %+v err=%v", got, err)
	}
}

func TestVersionedSettingsDefaultsAndExplicitValues(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
		if err != nil {
			t.Fatal(err)
		}
		defaults := DefaultSettings()
		if got.SubsequentExecutionMode != SubsequentNone || got.RepeatedMaximizeRestoresPrevious || len(got.Shortcuts) != len(defaults.Shortcuts) {
			t.Fatalf("versioned defaults = %+v; want %+v", got, defaults)
		}
	})
	t.Run("normalized values", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1,"shortcuts":[{"key":"enter","modifiers":["cmd"],"action":"left"}],"repeatedMaximizeRestoresPrevious":true,"subsequentExecutionMode":"resize"}`))
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Shortcuts) != 1 || got.Shortcuts[0].Key != "Return" || got.Shortcuts[0].Action != "left-half" || !got.RepeatedMaximizeRestoresPrevious || got.SubsequentExecutionMode != SubsequentResize {
			t.Fatalf("decoded versioned settings = %+v", got)
		}
	})
}

func TestSpecifiedSettingsDecoding(t *testing.T) {
	t.Run("versioned values", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1,"specifiedWidth":1200,"specifiedHeight":0.8}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.SpecifiedWidth != 1200 || got.SpecifiedHeight != 0.8 {
			t.Fatalf("specified = %v x %v", got.SpecifiedWidth, got.SpecifiedHeight)
		}
	})
	t.Run("versioned omitted uses defaults", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.SpecifiedWidth != 1680 || got.SpecifiedHeight != 1050 {
			t.Fatalf("specified defaults = %v x %v", got.SpecifiedWidth, got.SpecifiedHeight)
		}
	})
	t.Run("versioned invalid values", func(t *testing.T) {
		for _, field := range []string{"specifiedWidth", "specifiedHeight"} {
			for _, value := range []string{"null", "0", "-1", `"1680"`, "true", "1e400"} {
				input := `{"version":1,"` + field + `":` + value + `}`
				if _, err := DecodeSettings(strings.NewReader(input)); err == nil {
					t.Errorf("DecodeSettings(%s) unexpectedly succeeded", input)
				} else if !strings.Contains(err.Error(), field) && value != "1e400" {
					t.Errorf("DecodeSettings(%s) error %q does not name %s", input, err, field)
				}
			}
		}
	})
	t.Run("legacy rejects keys and uses defaults without them", func(t *testing.T) {
		for _, input := range []string{`{"specifiedWidth":1200}`, `{"shortcuts":[{"key":"A","modifiers":["Control"],"action":"left"}],"specifiedHeight":1}`} {
			if _, err := DecodeSettings(strings.NewReader(input)); err == nil {
				t.Errorf("legacy DecodeSettings(%s) unexpectedly succeeded", input)
			}
		}
		got, err := DecodeSettings(strings.NewReader(`{"shortcuts":[{"key":"A","modifiers":["Control"],"action":"left"}]}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.SpecifiedWidth != 1680 || got.SpecifiedHeight != 1050 {
			t.Fatalf("legacy specified defaults = %v x %v", got.SpecifiedWidth, got.SpecifiedHeight)
		}
	})
}

func TestAlmostMaximizeSettingsDecoding(t *testing.T) {
	t.Run("versioned values", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1,"almostMaximizeWidth":0.5,"almostMaximizeHeight":0.75}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.AlmostMaximizeWidth != .5 || got.AlmostMaximizeHeight != .75 {
			t.Fatalf("almost-maximize = %v x %v", got.AlmostMaximizeWidth, got.AlmostMaximizeHeight)
		}
	})
	t.Run("versioned omitted uses zero (0.9 fallback)", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.AlmostMaximizeWidth != 0 || got.AlmostMaximizeHeight != 0 {
			t.Fatalf("almost-maximize defaults = %v x %v", got.AlmostMaximizeWidth, got.AlmostMaximizeHeight)
		}
	})
	t.Run("out of range values are accepted as given", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1,"almostMaximizeWidth":0,"almostMaximizeHeight":-1}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.AlmostMaximizeWidth != 0 || got.AlmostMaximizeHeight != -1 {
			t.Fatalf("almost-maximize = %v x %v", got.AlmostMaximizeWidth, got.AlmostMaximizeHeight)
		}
		got, err = DecodeSettings(strings.NewReader(`{"version":1,"almostMaximizeWidth":1.5}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.AlmostMaximizeWidth != 1.5 {
			t.Fatalf("almost-maximize width = %v", got.AlmostMaximizeWidth)
		}
	})
	t.Run("versioned invalid values", func(t *testing.T) {
		for _, field := range []string{"almostMaximizeWidth", "almostMaximizeHeight"} {
			for _, value := range []string{"null", `"0.9"`, "true", "1e400"} {
				input := `{"version":1,"` + field + `":` + value + `}`
				if _, err := DecodeSettings(strings.NewReader(input)); err == nil {
					t.Errorf("DecodeSettings(%s) unexpectedly succeeded", input)
				} else if !strings.Contains(err.Error(), field) && value != "1e400" {
					t.Errorf("DecodeSettings(%s) error %q does not name %s", input, err, field)
				}
			}
		}
	})
	t.Run("legacy rejects keys", func(t *testing.T) {
		for _, input := range []string{`{"almostMaximizeWidth":0.5}`, `{"shortcuts":[{"key":"A","modifiers":["Control"],"action":"left"}],"almostMaximizeHeight":0.5}`} {
			if _, err := DecodeSettings(strings.NewReader(input)); err == nil {
				t.Errorf("legacy DecodeSettings(%s) unexpectedly succeeded", input)
			}
		}
	})
}

func TestVersionedSettingsRejectInvalidVersionsAndFields(t *testing.T) {
	for _, input := range []string{
		`{"version":null}`,
		`{"version":0}`,
		`{"version":2}`,
		`{"version":1.0}`,
		`{"version":"1"}`,
		`{"version":1,"extra":true}`,
		`{"version":1,"shortcuts":null}`,
		`{"version":1,"shortcuts":[]}`,
		`{"version":1,"shortcuts":[{"key":"A","modifiers":["Control"],"action":"left-half","futureField":true}]}`,
		`{"version":1,"repeatedMaximizeRestoresPrevious":null}`,
		`{"version":1,"subsequentExecutionMode":null}`,
		`{"version":1,"subsequentExecutionMode":""}`,
		`{"version":1,"subsequentExecutionMode":"not-a-mode"}`,
		`{"version":1,"repeatedMaximizeRestoresPrevious":"true"}`,
	} {
		if _, err := DecodeSettings(strings.NewReader(input)); err == nil {
			t.Errorf("DecodeSettings(%s) unexpectedly succeeded", input)
		}
	}
}

func TestInvalidConfigDoesNotStartListener(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "settings-*.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString(`{"version":9}`); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	started := false
	err = execute([]string{"listen", "--config", file.Name()}, io.Discard, io.Discard, func(string, SettingsSnapshot) error { return nil }, func(context.Context, listenerConfig, *listenerReload, listenOptions, func(error)) error {
		started = true
		return nil
	})
	if err == nil || started {
		t.Fatalf("invalid config result err=%v listenerStarted=%v", err, started)
	}
}

func TestVersionedSettingsReachListenerSnapshot(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "settings-*.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString(`{"version":1,"shortcuts":[{"key":"A","modifiers":["Control"],"action":"left"}],"subsequentExecutionMode":"resize"}`); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	started := false
	err = execute([]string{"listen", "--config", file.Name()}, io.Discard, io.Discard, func(string, SettingsSnapshot) error { return nil }, func(_ context.Context, settings listenerConfig, _ *listenerReload, _ listenOptions, _ func(error)) error {
		started = true
		if len(settings.Shortcuts) != 1 || settings.Shortcuts[0].Key != "A" || settings.Shortcuts[0].Action != "left-half" || settings.SubsequentExecutionMode != SubsequentResize {
			t.Fatalf("listener received incorrect settings snapshot: %+v", settings)
		}
		return nil
	})
	if err != nil || !started {
		t.Fatalf("execute err=%v listenerStarted=%v", err, started)
	}
}

func TestSubsequentExecutionModeConfigValidation(t *testing.T) {
	for _, mode := range []SubsequentExecutionMode{SubsequentNone, SubsequentResize, SubsequentSwitchSides, SubsequentCycleMonitor, SubsequentResizeAndCycleQuadrants, SubsequentAcrossMonitor, SubsequentAcrossAndResize} {
		c, err := decodeListenerConfig(strings.NewReader(`{"subsequentExecutionMode":"` + string(mode) + `"}`))
		if err != nil || c.SubsequentExecutionMode != mode {
			t.Errorf("mode %q decoded as %+v, err=%v", mode, c, err)
		}
	}
	if _, err := decodeListenerConfig(strings.NewReader(`{"subsequentExecutionMode":"across-and-resize-all"}`)); err == nil {
		t.Fatal("unsupported mode accepted")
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
			if _, err := decodeShortcuts(strings.NewReader(tt.json)); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestParseListenConfigArgs(t *testing.T) {
	cmd, path, help, err := parseCommand([]string{"listen", "--config", "/tmp/keys.json"})
	if err != nil || help || cmd != "listen" || path != "/tmp/keys.json" {
		t.Fatalf("got %q %q %v %v", cmd, path, help, err)
	}
	if _, _, _, err := parseCommand([]string{"listen", "--config"}); err == nil {
		t.Fatal("expected malformed config args to fail")
	}
	cmd, path, help, err = parseCommand([]string{"specified", "--config", "/tmp/settings.json"})
	if err != nil || help || cmd != "specified" || path != "/tmp/settings.json" {
		t.Fatalf("one-shot config got %q %q %v %v", cmd, path, help, err)
	}
	if _, _, _, err := parseCommand([]string{"actions", "--config", "/tmp/settings.json"}); err == nil {
		t.Fatal("actions must not accept a settings file")
	}
}

func TestOneShotConfigRoutingAndValidationBeforeAction(t *testing.T) {
	writeConfig := func(contents string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "settings.json")
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	t.Run("versioned settings reach action", func(t *testing.T) {
		path := writeConfig(`{"version":1,"specifiedWidth":900,"specifiedHeight":700,"subsequentExecutionMode":"resize","screensOrderedByX":1}`)
		called := false
		err := execute([]string{"specified", "--config", path}, io.Discard, io.Discard, func(action string, settings SettingsSnapshot) error {
			called = true
			if action != "specified" || settings.SpecifiedWidth != 900 || settings.SpecifiedHeight != 700 || settings.SubsequentExecutionMode != SubsequentResize || settings.ScreensOrderedByX != screenOrderingMidX {
				t.Fatalf("action=%q settings=%+v", action, settings)
			}
			return nil
		}, nil)
		if err != nil || !called {
			t.Fatalf("execute err=%v actionCalled=%v", err, called)
		}
	})

	t.Run("legacy settings reach action", func(t *testing.T) {
		path := writeConfig(`{"shortcuts":[{"key":"A","modifiers":["Control"],"action":"left"}]}`)
		called := false
		err := execute([]string{"left-half", "--config", path}, io.Discard, io.Discard, func(_ string, settings SettingsSnapshot) error {
			called = true
			if len(settings.Shortcuts) != 1 || settings.Shortcuts[0].Action != "left-half" {
				t.Fatalf("settings=%+v", settings)
			}
			return nil
		}, nil)
		if err != nil || !called {
			t.Fatalf("execute err=%v actionCalled=%v", err, called)
		}
	})

	t.Run("invalid config prevents action", func(t *testing.T) {
		path := writeConfig(`{"version":1,"specifiedWidth":null}`)
		called := false
		err := execute([]string{"specified", "--config", path}, io.Discard, io.Discard, func(string, SettingsSnapshot) error {
			called = true
			return nil
		}, nil)
		if err == nil || called {
			t.Fatalf("execute err=%v actionCalled=%v", err, called)
		}
	})

	t.Run("no config preserves default action settings", func(t *testing.T) {
		called := false
		err := execute([]string{"right"}, io.Discard, io.Discard, func(action string, settings SettingsSnapshot) error {
			called = true
			defaults := DefaultSettings()
			if action != "right" || settings.SpecifiedWidth != defaults.SpecifiedWidth || settings.SizeOffset != defaults.SizeOffset || settings.SubsequentExecutionMode != SubsequentNone {
				t.Fatalf("action=%q settings=%+v defaults=%+v", action, settings, defaults)
			}
			return nil
		}, nil)
		if err != nil || !called {
			t.Fatalf("execute err=%v actionCalled=%v", err, called)
		}
	})
}

func TestMinimumWindowSettingsDecoding(t *testing.T) {
	t.Run("versioned values", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1,"minimumWindowWidth":0.375,"minimumWindowHeight":0.125}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.MinimumWindowWidth != .375 || got.MinimumWindowHeight != .125 {
			t.Fatalf("minimum windows = %v / %v", got.MinimumWindowWidth, got.MinimumWindowHeight)
		}
	})
	t.Run("versioned omitted uses defaults", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.MinimumWindowWidth != .25 || got.MinimumWindowHeight != .25 {
			t.Fatalf("minimum window defaults = %v / %v", got.MinimumWindowWidth, got.MinimumWindowHeight)
		}
	})
	t.Run("out of range values are accepted as given", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1,"minimumWindowWidth":0,"minimumWindowHeight":1.5}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.MinimumWindowWidth != 0 || got.MinimumWindowHeight != 1.5 {
			t.Fatalf("minimum windows = %v / %v", got.MinimumWindowWidth, got.MinimumWindowHeight)
		}
		got, err = DecodeSettings(strings.NewReader(`{"version":1,"minimumWindowWidth":-2}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.MinimumWindowWidth != -2 {
			t.Fatalf("minimumWindowWidth = %v; want -2", got.MinimumWindowWidth)
		}
	})
	t.Run("versioned invalid values", func(t *testing.T) {
		for _, field := range []string{"minimumWindowWidth", "minimumWindowHeight"} {
			for _, value := range []string{"null", `"0.25"`, "true", "1e400"} {
				input := `{"version":1,"` + field + `":` + value + `}`
				if _, err := DecodeSettings(strings.NewReader(input)); err == nil {
					t.Errorf("DecodeSettings(%s) unexpectedly succeeded", input)
				} else if !strings.Contains(err.Error(), field) && value != "1e400" {
					t.Errorf("DecodeSettings(%s) error %q does not name %s", input, err, field)
				}
			}
		}
	})
	t.Run("legacy rejects keys", func(t *testing.T) {
		for _, input := range []string{`{"minimumWindowWidth":0.5}`, `{"shortcuts":[{"key":"A","modifiers":["Control"],"action":"left"}],"minimumWindowHeight":0.5}`} {
			if _, err := DecodeSettings(strings.NewReader(input)); err == nil {
				t.Errorf("legacy DecodeSettings(%s) unexpectedly succeeded", input)
			}
		}
	})
}

func TestResizeStepSettingsDecoding(t *testing.T) {
	t.Run("versioned values", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1,"sizeOffset":45,"widthStepSize":12}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.SizeOffset != 45 || got.WidthStepSize != 12 {
			t.Fatalf("resize steps = %v / %v", got.SizeOffset, got.WidthStepSize)
		}
	})
	t.Run("versioned omitted uses defaults", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.SizeOffset != 0 || got.WidthStepSize != 30 {
			t.Fatalf("resize step defaults = %v / %v", got.SizeOffset, got.WidthStepSize)
		}
	})
	t.Run("out of range values are accepted as given", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1,"sizeOffset":-3,"widthStepSize":0}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.SizeOffset != -3 || got.WidthStepSize != 0 {
			t.Fatalf("resize steps = %v / %v", got.SizeOffset, got.WidthStepSize)
		}
	})
	t.Run("negative widthStepSize is rejected", func(t *testing.T) {
		_, err := DecodeSettings(strings.NewReader(`{"version":1,"widthStepSize":-1}`))
		if err == nil || !strings.Contains(err.Error(), "widthStepSize") {
			t.Fatalf("error = %v; want one naming widthStepSize", err)
		}
	})
	t.Run("versioned invalid values", func(t *testing.T) {
		for _, field := range []string{"sizeOffset", "widthStepSize"} {
			for _, value := range []string{"null", `"30"`, "true", "1e400"} {
				input := `{"version":1,"` + field + `":` + value + `}`
				if _, err := DecodeSettings(strings.NewReader(input)); err == nil {
					t.Errorf("DecodeSettings(%s) unexpectedly succeeded", input)
				} else if !strings.Contains(err.Error(), field) && value != "1e400" {
					t.Errorf("DecodeSettings(%s) error %q does not name %s", input, err, field)
				}
			}
		}
	})
	t.Run("legacy rejects keys", func(t *testing.T) {
		for _, input := range []string{`{"sizeOffset":45}`, `{"shortcuts":[{"key":"A","modifiers":["Control"],"action":"left"}],"widthStepSize":12}`} {
			if _, err := DecodeSettings(strings.NewReader(input)); err == nil {
				t.Errorf("legacy DecodeSettings(%s) unexpectedly succeeded", input)
			}
		}
	})
}

func TestCascadeAllDeltaSizeDecoding(t *testing.T) {
	t.Run("omitted uses 30", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.CascadeAllDeltaSize != 30 || cascadeDelta(got.CascadeAllDeltaSize) != 30 {
			t.Fatalf("cascadeAllDeltaSize = %v, delta = %v; want 30", got.CascadeAllDeltaSize, cascadeDelta(got.CascadeAllDeltaSize))
		}
	})
	t.Run("zero selects 30", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1,"cascadeAllDeltaSize":0}`))
		if err != nil {
			t.Fatal(err)
		}
		if cascadeDelta(got.CascadeAllDeltaSize) != 30 {
			t.Fatalf("delta = %v; want 30", cascadeDelta(got.CascadeAllDeltaSize))
		}
	})
	t.Run("positive value is used", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1,"cascadeAllDeltaSize":45}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.CascadeAllDeltaSize != 45 || cascadeDelta(got.CascadeAllDeltaSize) != 45 {
			t.Fatalf("cascadeAllDeltaSize = %v; want 45", got.CascadeAllDeltaSize)
		}
	})
	t.Run("invalid values are rejected", func(t *testing.T) {
		for _, value := range []string{"-1", "null", `"30"`, "true", "1e400"} {
			input := `{"version":1,"cascadeAllDeltaSize":` + value + `}`
			_, err := DecodeSettings(strings.NewReader(input))
			if err == nil {
				t.Errorf("DecodeSettings(%s) unexpectedly succeeded", input)
			} else if !strings.Contains(err.Error(), "cascadeAllDeltaSize") && value != "1e400" {
				t.Errorf("DecodeSettings(%s) error %q does not name cascadeAllDeltaSize", input, err)
			}
		}
	})
	t.Run("legacy rejects key", func(t *testing.T) {
		if _, err := DecodeSettings(strings.NewReader(`{"cascadeAllDeltaSize":45}`)); err == nil {
			t.Error("legacy document with cascadeAllDeltaSize unexpectedly succeeded")
		}
	})
}

func TestResizeCurtainSettingsDecoding(t *testing.T) {
	t.Run("versioned values", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1,"curtainChangeSize":false,"smallerShrinksMaximizedHeight":true}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.CurtainChangeSize || !got.SmallerShrinksMaximizedHeight {
			t.Fatalf("curtain/flag = %v / %v; want false / true", got.CurtainChangeSize, got.SmallerShrinksMaximizedHeight)
		}
	})
	t.Run("versioned omitted uses defaults", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
		if err != nil {
			t.Fatal(err)
		}
		if !got.CurtainChangeSize || got.SmallerShrinksMaximizedHeight {
			t.Fatalf("curtain/flag defaults = %v / %v; want true / false", got.CurtainChangeSize, got.SmallerShrinksMaximizedHeight)
		}
	})
	t.Run("legacy omitted uses defaults", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"shortcuts":[{"key":"Left","modifiers":["Control","Option"],"action":"left-half"}]}`))
		if err != nil {
			t.Fatal(err)
		}
		if !got.CurtainChangeSize || got.SmallerShrinksMaximizedHeight {
			t.Fatalf("legacy curtain/flag defaults = %v / %v; want true / false", got.CurtainChangeSize, got.SmallerShrinksMaximizedHeight)
		}
	})
	t.Run("null and non-boolean values are rejected", func(t *testing.T) {
		for _, tc := range []struct{ input, field string }{
			{`{"version":1,"curtainChangeSize":null}`, "curtainChangeSize"},
			{`{"version":1,"smallerShrinksMaximizedHeight":null}`, "smallerShrinksMaximizedHeight"},
			{`{"version":1,"curtainChangeSize":"yes"}`, "curtainChangeSize"},
			{`{"version":1,"smallerShrinksMaximizedHeight":1}`, "smallerShrinksMaximizedHeight"},
		} {
			_, err := DecodeSettings(strings.NewReader(tc.input))
			if err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("DecodeSettings(%s) error = %v; want error mentioning %q", tc.input, err, tc.field)
			}
		}
	})
	t.Run("legacy documents containing the keys are rejected", func(t *testing.T) {
		for _, input := range []string{`{"curtainChangeSize":false}`, `{"smallerShrinksMaximizedHeight":true}`} {
			if _, err := DecodeSettings(strings.NewReader(input)); err == nil {
				t.Fatalf("DecodeSettings(%s) succeeded; want legacy rejection", input)
			}
		}
	})
	t.Run("defaults", func(t *testing.T) {
		d := DefaultSettings()
		if !d.CurtainChangeSize || d.SmallerShrinksMaximizedHeight {
			t.Fatalf("DefaultSettings curtain/flag = %v / %v; want true / false", d.CurtainChangeSize, d.SmallerShrinksMaximizedHeight)
		}
	})
}

func TestResizeOnDirectionalMoveSettingDecoding(t *testing.T) {
	t.Run("versioned true", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1,"resizeOnDirectionalMove":true}`))
		if err != nil {
			t.Fatal(err)
		}
		if !got.ResizeOnDirectionalMove {
			t.Fatal("resizeOnDirectionalMove = false; want true")
		}
	})
	t.Run("versioned omitted uses default", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.ResizeOnDirectionalMove {
			t.Fatal("resizeOnDirectionalMove omitted = true; want false")
		}
	})
	t.Run("legacy omitted uses default", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"shortcuts":[{"key":"Left","modifiers":["Control","Option"],"action":"left-half"}]}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.ResizeOnDirectionalMove {
			t.Fatal("legacy resizeOnDirectionalMove = true; want false")
		}
	})
	t.Run("null and non-boolean values are rejected", func(t *testing.T) {
		for _, input := range []string{`{"version":1,"resizeOnDirectionalMove":null}`, `{"version":1,"resizeOnDirectionalMove":"yes"}`, `{"version":1,"resizeOnDirectionalMove":1}`} {
			_, err := DecodeSettings(strings.NewReader(input))
			if err == nil || !strings.Contains(err.Error(), "resizeOnDirectionalMove") {
				t.Fatalf("DecodeSettings(%s) error = %v; want error mentioning resizeOnDirectionalMove", input, err)
			}
		}
	})
	t.Run("legacy document containing the key is rejected", func(t *testing.T) {
		if _, err := DecodeSettings(strings.NewReader(`{"resizeOnDirectionalMove":true}`)); err == nil {
			t.Fatal("legacy resizeOnDirectionalMove succeeded; want legacy rejection")
		}
	})
	t.Run("defaults", func(t *testing.T) {
		if DefaultSettings().ResizeOnDirectionalMove {
			t.Fatal("DefaultSettings resizeOnDirectionalMove = true; want false")
		}
	})
}

func TestHalvesPreserveOtherAxisSizeSettingDecoding(t *testing.T) {
	t.Run("versioned true", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1,"halvesPreserveOtherAxisSize":true}`))
		if err != nil {
			t.Fatal(err)
		}
		if !got.HalvesPreserveOtherAxisSize {
			t.Fatal("halvesPreserveOtherAxisSize = false; want true")
		}
	})
	t.Run("versioned omitted uses default", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.HalvesPreserveOtherAxisSize {
			t.Fatal("halvesPreserveOtherAxisSize omitted = true; want false")
		}
	})
	t.Run("legacy omitted uses default", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"shortcuts":[{"key":"Left","modifiers":["Control","Option"],"action":"left-half"}]}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.HalvesPreserveOtherAxisSize {
			t.Fatal("legacy halvesPreserveOtherAxisSize = true; want false")
		}
	})
	t.Run("null and non-boolean values are rejected", func(t *testing.T) {
		for _, input := range []string{`{"version":1,"halvesPreserveOtherAxisSize":null}`, `{"version":1,"halvesPreserveOtherAxisSize":"yes"}`, `{"version":1,"halvesPreserveOtherAxisSize":1}`} {
			_, err := DecodeSettings(strings.NewReader(input))
			if err == nil || !strings.Contains(err.Error(), "halvesPreserveOtherAxisSize") {
				t.Fatalf("DecodeSettings(%s) error = %v; want error mentioning halvesPreserveOtherAxisSize", input, err)
			}
		}
	})
	t.Run("legacy document containing the key is rejected", func(t *testing.T) {
		if _, err := DecodeSettings(strings.NewReader(`{"halvesPreserveOtherAxisSize":true}`)); err == nil {
			t.Fatal("legacy halvesPreserveOtherAxisSize succeeded; want legacy rejection")
		}
	})
	t.Run("defaults", func(t *testing.T) {
		if DefaultSettings().HalvesPreserveOtherAxisSize {
			t.Fatal("DefaultSettings halvesPreserveOtherAxisSize = true; want false")
		}
	})
}

func TestCenterHalfCyclesSettingDecoding(t *testing.T) {
	t.Run("versioned true", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1,"centerHalfCycles":true}`))
		if err != nil {
			t.Fatal(err)
		}
		if !got.CenterHalfCycles {
			t.Fatal("centerHalfCycles = false; want true")
		}
	})
	t.Run("versioned omitted uses default", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.CenterHalfCycles {
			t.Fatal("centerHalfCycles omitted = true; want false")
		}
	})
	t.Run("legacy omitted uses default", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"shortcuts":[{"key":"Left","modifiers":["Control","Option"],"action":"left-half"}]}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.CenterHalfCycles {
			t.Fatal("legacy centerHalfCycles = true; want false")
		}
	})
	t.Run("null and non-boolean values are rejected", func(t *testing.T) {
		for _, input := range []string{`{"version":1,"centerHalfCycles":null}`, `{"version":1,"centerHalfCycles":"yes"}`, `{"version":1,"centerHalfCycles":1}`} {
			_, err := DecodeSettings(strings.NewReader(input))
			if err == nil || !strings.Contains(err.Error(), "centerHalfCycles") {
				t.Fatalf("DecodeSettings(%s) error = %v; want error mentioning centerHalfCycles", input, err)
			}
		}
	})
	t.Run("legacy document containing the key is rejected", func(t *testing.T) {
		if _, err := DecodeSettings(strings.NewReader(`{"centerHalfCycles":true}`)); err == nil {
			t.Fatal("legacy centerHalfCycles succeeded; want legacy rejection")
		}
	})
	t.Run("defaults", func(t *testing.T) {
		if DefaultSettings().CenterHalfCycles {
			t.Fatal("DefaultSettings centerHalfCycles = true; want false")
		}
	})
}

func TestThirdsAndFourthsAcrossDisplaysSettingDecoding(t *testing.T) {
	got, err := DecodeSettings(strings.NewReader("{\"version\":1,\"thirdsAndFourthsAcrossDisplays\":true}"))
	if err != nil || !got.ThirdsAndFourthsAcrossDisplays {
		t.Fatalf("enabled setting = %v err=%v", got.ThirdsAndFourthsAcrossDisplays, err)
	}
	if DefaultSettings().ThirdsAndFourthsAcrossDisplays {
		t.Fatal("default thirdsAndFourthsAcrossDisplays = true; want false")
	}
	for _, input := range []string{
		"{\"version\":1,\"thirdsAndFourthsAcrossDisplays\":null}",
		"{\"version\":1,\"thirdsAndFourthsAcrossDisplays\":\"yes\"}",
		"{\"version\":1,\"thirdsAndFourthsAcrossDisplays\":1}",
		"{\"thirdsAndFourthsAcrossDisplays\":true}",
	} {
		if _, err := DecodeSettings(strings.NewReader(input)); err == nil || !strings.Contains(err.Error(), "thirdsAndFourthsAcrossDisplays") {
			t.Errorf("DecodeSettings(%s) err=%v; want setting validation error", input, err)
		}
	}
	settings := DefaultSettings()
	settings.ThirdsAndFourthsAcrossDisplays = true
	encoded, err := EncodeSettings(settings)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeSettings(strings.NewReader(string(encoded)))
	if err != nil || !decoded.ThirdsAndFourthsAcrossDisplays {
		t.Fatalf("round trip = %v err=%v", decoded.ThirdsAndFourthsAcrossDisplays, err)
	}
}

func TestCenteredDirectionalMoveSettingDecoding(t *testing.T) {
	t.Run("versioned false", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1,"centeredDirectionalMove":false}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.CenteredDirectionalMove {
			t.Fatal("centeredDirectionalMove = true; want false")
		}
	})
	t.Run("versioned omitted uses default", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
		if err != nil {
			t.Fatal(err)
		}
		if !got.CenteredDirectionalMove {
			t.Fatal("centeredDirectionalMove omitted = false; want true")
		}
	})
	t.Run("legacy omitted uses default", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"shortcuts":[{"key":"Left","modifiers":["Control","Option"],"action":"left-half"}]}`))
		if err != nil {
			t.Fatal(err)
		}
		if !got.CenteredDirectionalMove {
			t.Fatal("legacy centeredDirectionalMove = false; want true")
		}
	})
	t.Run("null and non-boolean values are rejected", func(t *testing.T) {
		for _, input := range []string{`{"version":1,"centeredDirectionalMove":null}`, `{"version":1,"centeredDirectionalMove":"yes"}`, `{"version":1,"centeredDirectionalMove":1}`} {
			_, err := DecodeSettings(strings.NewReader(input))
			if err == nil || !strings.Contains(err.Error(), "centeredDirectionalMove") {
				t.Fatalf("DecodeSettings(%s) error = %v; want error mentioning centeredDirectionalMove", input, err)
			}
		}
	})
	t.Run("legacy document containing the key is rejected", func(t *testing.T) {
		if _, err := DecodeSettings(strings.NewReader(`{"centeredDirectionalMove":false}`)); err == nil {
			t.Fatal("legacy centeredDirectionalMove succeeded; want legacy rejection")
		}
	})
	t.Run("defaults", func(t *testing.T) {
		if !DefaultSettings().CenteredDirectionalMove {
			t.Fatal("DefaultSettings centeredDirectionalMove = false; want true")
		}
	})
}

func TestScreensOrderedByXSettingsDecoding(t *testing.T) {
	for _, value := range []int{1, 2, 3} {
		got, err := DecodeSettings(strings.NewReader(fmt.Sprintf(`{"version":1,"screensOrderedByX":%d}`, value)))
		if err != nil || got.ScreensOrderedByX != value {
			t.Errorf("screensOrderedByX %d decoded as %d, err=%v", value, got.ScreensOrderedByX, err)
		}
	}
	defaults, err := DecodeSettings(strings.NewReader(`{"version":1}`))
	if err != nil || defaults.ScreensOrderedByX != screenOrderingYThenMinX {
		t.Fatalf("default screensOrderedByX = %d, err=%v", defaults.ScreensOrderedByX, err)
	}
	for _, input := range []string{
		`{"version":1,"screensOrderedByX":null}`,
		`{"version":1,"screensOrderedByX":0}`,
		`{"version":1,"screensOrderedByX":4}`,
		`{"version":1,"screensOrderedByX":1.0}`,
		`{"version":1,"screensOrderedByX":"midX"}`,
		`{"screensOrderedByX":1}`,
	} {
		if _, err := DecodeSettings(strings.NewReader(input)); err == nil {
			t.Errorf("DecodeSettings(%s) unexpectedly accepted", input)
		}
	}
}

func TestDisabledAppsSettingsRoundTripAndValidation(t *testing.T) {
	settings := DefaultSettings()
	settings.DisabledApps = []string{"com.example.editor", "org.example.viewer"}
	encoded, err := EncodeSettings(settings)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeSettings(strings.NewReader(string(encoded)))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(decoded.DisabledApps, ",") != "com.example.editor,org.example.viewer" {
		t.Fatalf("round trip disabledApps = %v", decoded.DisabledApps)
	}
	for _, input := range []string{
		`{"version":1,"disabledApps":null}`,
		`{"version":1,"disabledApps":"com.example.editor"}`,
		`{"version":1,"disabledApps":[1]}`,
		`{"version":1,"disabledApps":[""]}`,
		`{"version":1,"disabledApps":[" com.example.editor"]}`,
		`{"version":1,"disabledApps":["com.example.editor","com.example.editor"]}`,
		`{"disabledApps":["com.example.editor"]}`,
	} {
		if _, err := DecodeSettings(strings.NewReader(input)); err == nil {
			t.Errorf("expected rejection for %s", input)
		}
	}
}

func TestExecuteEnablesReloadOnlyForExplicitConfig(t *testing.T) {
	var defaultReload *listenerReload
	err := execute([]string{"listen"}, io.Discard, io.Discard, func(string, SettingsSnapshot) error { return nil }, func(_ context.Context, _ listenerConfig, reload *listenerReload, _ listenOptions, _ func(error)) error {
		defaultReload = reload
		return nil
	})
	if err != nil || defaultReload != nil {
		t.Fatalf("default listener reload=%+v err=%v", defaultReload, err)
	}
	path := t.TempDir() + "/config.json"
	if err := os.WriteFile(path, []byte(`{"shortcuts":[{"key":"A","modifiers":["Control"],"action":"left"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	var configReload *listenerReload
	err = execute([]string{"listen", "--config", path}, io.Discard, io.Discard, func(string, SettingsSnapshot) error { return nil }, func(_ context.Context, _ listenerConfig, reload *listenerReload, _ listenOptions, _ func(error)) error {
		configReload = reload
		return nil
	})
	if err != nil || configReload == nil || configReload.load == nil || configReload.signals == nil {
		t.Fatalf("explicit-config reload=%+v err=%v", configReload, err)
	}
	loaded, err := configReload.load()
	if err != nil || len(loaded.Shortcuts) != 1 || loaded.Shortcuts[0].Key != "A" {
		t.Fatalf("reload loader returned %+v, err=%v", loaded, err)
	}
}

func TestMultiWindowActionCannotJoinHistoryActionCycle(t *testing.T) {
	for _, action := range []string{"tile-active-app", "cascade-active-app"} {
		_, err := validateShortcuts([]Shortcut{{Key: "A", Modifiers: []string{"Control"}, Actions: []string{action, "left-half"}}})
		if err == nil || !strings.Contains(err.Error(), "cannot be used in an action cycle") {
			t.Fatalf("expected %s cycle rejection, got %v", action, err)
		}
		if _, err := validateShortcuts([]Shortcut{{Key: "A", Modifiers: []string{"Control"}, Action: action}}); err != nil {
			t.Fatalf("single %s action rejected: %v", action, err)
		}
	}
}

func TestVersionedShortcutPresetsAndExplicitPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name     string
		count    int
		action   string
		wantKey  string
		wantMods string
	}{
		{shortcutPresetGo, 3, "left-half", "Left", "Control+Option"},
		{shortcutPresetSpectacle, 16, "maximize", "F", "Option+Command"},
		{shortcutPresetRectangleRecommended, 22, "top-left", "U", "Control+Option"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings, err := DecodeSettings(strings.NewReader(`{"version":1,"shortcutPreset":"` + tc.name + `"}`))
			if err != nil {
				t.Fatal(err)
			}
			if settings.ShortcutPreset != tc.name || len(settings.Shortcuts) != tc.count {
				t.Fatalf("preset=%q shortcuts=%d", settings.ShortcutPreset, len(settings.Shortcuts))
			}
			found := false
			for _, shortcut := range settings.Shortcuts {
				if shortcut.Action == tc.action {
					found = shortcut.Key == tc.wantKey && strings.Join(shortcut.Modifiers, "+") == tc.wantMods
					break
				}
			}
			if !found {
				t.Fatalf("%s binding not found as %s+%s", tc.action, tc.wantMods, tc.wantKey)
			}
		})
	}
	defaultSettings, err := DecodeSettings(strings.NewReader(`{"version":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if defaultSettings.ShortcutPreset != shortcutPresetGo || !reflect.DeepEqual(defaultSettings.Shortcuts, DefaultSettings().Shortcuts) {
		t.Fatalf("omitted preset changed existing defaults: %+v", defaultSettings)
	}

	explicit, err := DecodeSettings(strings.NewReader(`{"version":1,"shortcutPreset":"spectacle","shortcuts":[{"key":"A","modifiers":["Control"],"action":"center"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if explicit.ShortcutPreset != shortcutPresetSpectacle || len(explicit.Shortcuts) != 1 || explicit.Shortcuts[0].Key != "A" || explicit.Shortcuts[0].Action != "center" {
		t.Fatalf("explicit shortcut list did not take precedence: %+v", explicit)
	}
}

func TestShortcutPresetEncodeDecodeAndValidation(t *testing.T) {
	for _, preset := range []string{shortcutPresetGo, shortcutPresetSpectacle, shortcutPresetRectangleRecommended} {
		settings, err := DecodeSettings(strings.NewReader(`{"version":1,"shortcutPreset":"` + preset + `"}`))
		if err != nil {
			t.Fatal(err)
		}
		encoded, err := EncodeSettings(settings)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := DecodeSettings(strings.NewReader(string(encoded)))
		if err != nil {
			t.Fatal(err)
		}
		if decoded.ShortcutPreset != settings.ShortcutPreset || !reflect.DeepEqual(decoded.Shortcuts, settings.Shortcuts) {
			t.Fatalf("%s round-trip changed: %+v", preset, decoded)
		}
		if preset != shortcutPresetGo {
			var encodedDoc map[string]json.RawMessage
			if err := json.Unmarshal(encoded, &encodedDoc); err != nil {
				t.Fatal(err)
			}
			if _, ok := encodedDoc["shortcuts"]; !ok {
				t.Fatalf("%s encoding dropped resolved explicit shortcuts", preset)
			}
			if _, ok := encodedDoc["shortcutPreset"]; !ok {
				t.Fatalf("%s encoding dropped preset selector", preset)
			}
		}
	}
	for _, input := range []string{
		`{"version":1,"shortcutPreset":"bogus"}`,
		`{"version":1,"shortcutPreset":"bogus","shortcuts":[{"key":"A","modifiers":["Control"],"action":"center"}]}`,
		`{"version":1,"shortcutPreset":""}`,
		`{"version":1,"shortcutPreset":null}`,
		`{"version":1,"shortcutPreset":7}`,
		`{"shortcutPreset":"spectacle"}`,
	} {
		if _, err := DecodeSettings(strings.NewReader(input)); err == nil {
			t.Errorf("DecodeSettings(%s) unexpectedly succeeded", input)
		}
	}
}

func TestEncodedPresetKeepsResolvedBindingsWhenTagChanges(t *testing.T) {
	settings, err := DecodeSettings(strings.NewReader(`{"version":1,"shortcutPreset":"spectacle"}`))
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := EncodeSettings(settings)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(encoded), `"shortcutPreset": "spectacle"`, `"shortcutPreset": "rectangle-recommended"`, 1)
	if edited == string(encoded) {
		t.Fatal("preset tag was not present in encoded document")
	}
	got, err := DecodeSettings(strings.NewReader(edited))
	if err != nil || got.ShortcutPreset != shortcutPresetRectangleRecommended || !reflect.DeepEqual(got.Shortcuts, settings.Shortcuts) {
		t.Fatalf("edited snapshot = %+v err=%v", got, err)
	}
}

func TestShortcutPresetReloadReadsUpdatedResolvedBindings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"shortcutPreset":"spectacle"}`), 0600); err != nil {
		t.Fatal(err)
	}
	var applied SettingsSnapshot
	var listenerErr error
	var registered []Shortcut
	err := execute([]string{"listen", "--config", path}, io.Discard, io.Discard, func(string, SettingsSnapshot) error { return nil }, func(ctx context.Context, settings listenerConfig, reload *listenerReload, _ listenOptions, _ func(error)) error {
		if len(settings.Shortcuts) != 16 {
			t.Fatalf("initial preset shortcuts=%d", len(settings.Shortcuts))
		}
		if err := os.WriteFile(path, []byte(`{"version":1,"shortcutPreset":"rectangle-recommended"}`), 0600); err != nil {
			t.Fatal(err)
		}
		reload.apply = func(updated listenerConfig) { applied = updated }
		signalChan := make(chan os.Signal, 1)
		reload.signals = signalChan
		signalChan <- syscall.SIGHUP
		source := &fakeReconfigurableHotkeys{}
		listenerErr = runListener(ctx, source, func(Shortcut) error { return nil }, func(error) {}, reload)
		registered = source.registered
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if listenerErr == nil || listenerErr.Error() != "test end" {
		t.Fatalf("listener error=%v; want fake poll completion", listenerErr)
	}
	if len(registered) != 22 || registered[4].Key != "J" || applied.ShortcutPreset != shortcutPresetRectangleRecommended {
		t.Fatalf("reload did not update preset bindings/settings: registered=%d applied=%q", len(registered), applied.ShortcutPreset)
	}
}

func TestInvalidShortcutPresetRejectedBeforeListenerStarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"shortcutPreset":"unknown"}`), 0600); err != nil {
		t.Fatal(err)
	}
	started := false
	err := execute([]string{"listen", "--config", path}, io.Discard, io.Discard, func(string, SettingsSnapshot) error { return nil }, func(context.Context, listenerConfig, *listenerReload, listenOptions, func(error)) error {
		started = true
		return nil
	})
	if err == nil || started {
		t.Fatalf("error=%v listenerStarted=%v", err, started)
	}
}

func TestBuiltInPresetBindingsMatchPinnedShortcutSubsets(t *testing.T) {
	want := map[string][]string{
		shortcutPresetGo: {
			"left-half|Left|Control+Option", "right-half|Right|Control+Option", "maximize|Return|Control+Option",
		},
		shortcutPresetSpectacle: {
			"left-half|Left|Option+Command", "right-half|Right|Option+Command", "maximize|F|Option+Command",
			"maximize-height|Up|Control+Option+Shift", "previous-display|Left|Control+Option+Command", "next-display|Right|Control+Option+Command",
			"larger|Right|Control+Option+Shift", "smaller|Left|Control+Option+Shift", "bottom-half|Down|Option+Command",
			"top-half|Up|Option+Command", "center|C|Option+Command", "bottom-left|Left|Control+Shift+Command",
			"bottom-right|Right|Control+Shift+Command", "top-left|Left|Control+Command", "top-right|Right|Control+Command",
			"restore|Delete|Control+Option",
		},
		shortcutPresetRectangleRecommended: {
			"left-half|Left|Control+Option", "right-half|Right|Control+Option", "bottom-half|Down|Control+Option", "top-half|Up|Control+Option",
			"bottom-left|J|Control+Option", "bottom-right|K|Control+Option", "top-left|U|Control+Option", "top-right|I|Control+Option",
			"maximize|Return|Control+Option", "maximize-height|Up|Control+Option+Shift", "previous-display|Left|Control+Option+Command", "next-display|Right|Control+Option+Command",
			"larger|Equal|Control+Option", "smaller|Minus|Control+Option", "center|C|Control+Option", "restore|Delete|Control+Option",
			"first-third|D|Control+Option", "first-two-thirds|E|Control+Option", "center-third|F|Control+Option",
			"last-two-thirds|T|Control+Option", "last-third|G|Control+Option", "center-two-thirds|R|Control+Option",
		},
	}
	for name, expected := range want {
		shortcuts, err := shortcutPresetShortcuts(name)
		if err != nil {
			t.Fatal(err)
		}
		got := make([]string, len(shortcuts))
		for i, shortcut := range shortcuts {
			got[i] = shortcut.Action + "|" + shortcut.Key + "|" + strings.Join(shortcut.Modifiers, "+")
		}
		if strings.Join(got, "\n") != strings.Join(expected, "\n") {
			t.Errorf("%s preset bindings differ:\n got %s\nwant %s", name, strings.Join(got, "\n"), strings.Join(expected, "\n"))
		}
	}
}

// The recommended preset is upstream's alternateDefault set, including the
// centerTwoThirds binding that upstream gates on installVersion > 94.
func TestRecommendedPresetBindsCenterTwoThirds(t *testing.T) {
	set, err := shortcutPresetShortcuts(shortcutPresetRectangleRecommended)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, s := range set {
		if s.Action == "center-two-thirds" {
			found = s.Key == "R" && reflect.DeepEqual(s.Modifiers, []string{"Control", "Option"})
		}
	}
	if !found {
		t.Fatal("rectangle-recommended lacks Control+Option+R for center-two-thirds")
	}
	spec, err := shortcutPresetShortcuts(shortcutPresetSpectacle)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range spec {
		if s.Action == "center-two-thirds" {
			t.Fatal("spectacleDefault has no centerTwoThirds binding")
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
