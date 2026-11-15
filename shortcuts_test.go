package main

import (
	"strings"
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
}
