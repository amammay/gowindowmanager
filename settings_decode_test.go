package main

import (
	"strings"
	"testing"
)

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
