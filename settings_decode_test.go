package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRepeatedMaximizeSettingDecodes(t *testing.T) {
	c, err := decodeListenerConfig(strings.NewReader(`{"repeatedMaximizeRestoresPrevious":true,"shortcuts":[{"key":"A","modifiers":["Control"],"action":"restore"}]}`))
	require.Falsef(t, err != nil || !c.RepeatedMaximizeRestoresPrevious, "config=%+v err=%v", c, err)
}

func TestConfigCanOmitShortcutsButRejectNull(t *testing.T) {
	c, err := decodeListenerConfig(strings.NewReader(`{"repeatedMaximizeRestoresPrevious":true}`))
	require.Falsef(t, err != nil || !c.RepeatedMaximizeRestoresPrevious || len(c.Shortcuts) != len(DefaultSettings().Shortcuts) || c.SubsequentExecutionMode != SubsequentNone, "config=%+v err=%v", c, err)
	{
		_, err := decodeListenerConfig(strings.NewReader(`{"shortcuts":null}`))
		require.Error(t, err, "expected null shortcuts to be rejected")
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
			assert.Failf(t, "test failure", "DecodeSettings(%s): %v", input, err)
			continue
		}
		defaults := DefaultSettings()
		assert.Falsef(t, len(got.Shortcuts) != len(defaults.Shortcuts) || got.RepeatedMaximizeRestoresPrevious || got.SubsequentExecutionMode != SubsequentNone, "DecodeSettings(%s) = %+v; want legacy defaults %+v", input, got, defaults)
	}
}

func TestLegacyNestedShortcutPropertiesRemainCompatible(t *testing.T) {
	got, err := DecodeSettings(strings.NewReader(`{"shortcuts":[{"key":"A","modifiers":["Control"],"action":"left-half","futureField":true}]}`))
	require.Falsef(t, err != nil || len(got.Shortcuts) != 1 || got.Shortcuts[0].Action != "left-half", "legacy shortcut config = %+v err=%v", got, err)
}

func TestLegacyDuplicateScalarDecodingPreservesGoCompatibility(t *testing.T) {
	{
		_, err := DecodeSettings(strings.NewReader(`{"subsequentExecutionMode":4,"subsequentExecutionMode":"resize"}`))
		require.Error(t, err, "legacy wrong-typed duplicate scalar was accepted")
	}
	got, err := DecodeSettings(strings.NewReader(`{"subsequentExecutionMode":"resize","subsequentExecutionMode":null}`))
	require.Falsef(t, err != nil || got.SubsequentExecutionMode != SubsequentResize, "legacy null duplicate = %+v err=%v", got, err)
}

func TestVersionedSettingsDefaultsAndExplicitValues(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
		require.NoError(t, err)
		defaults := DefaultSettings()
		require.Falsef(t, got.SubsequentExecutionMode != SubsequentNone || got.RepeatedMaximizeRestoresPrevious || len(got.Shortcuts) != len(defaults.Shortcuts), "versioned defaults = %+v; want %+v", got, defaults)
	})
	t.Run("normalized values", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1,"shortcuts":[{"key":"enter","modifiers":["cmd"],"action":"left"}],"repeatedMaximizeRestoresPrevious":true,"subsequentExecutionMode":"resize"}`))
		require.NoError(t, err)
		require.Falsef(t, len(got.Shortcuts) != 1 || got.Shortcuts[0].Key != "Return" || got.Shortcuts[0].Action != "left-half" || !got.RepeatedMaximizeRestoresPrevious || got.SubsequentExecutionMode != SubsequentResize, "decoded versioned settings = %+v", got)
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
		{
			_, err := DecodeSettings(strings.NewReader(input))
			assert.Errorf(t, err, "DecodeSettings(%s) unexpectedly succeeded", input)
		}
	}
}

func TestSubsequentExecutionModeConfigValidation(t *testing.T) {
	for _, mode := range []SubsequentExecutionMode{SubsequentNone, SubsequentResize, SubsequentSwitchSides, SubsequentCycleMonitor, SubsequentResizeAndCycleQuadrants, SubsequentAcrossMonitor, SubsequentAcrossAndResize} {
		c, err := decodeListenerConfig(strings.NewReader(`{"subsequentExecutionMode":"` + string(mode) + `"}`))
		assert.Falsef(t, err != nil || c.SubsequentExecutionMode != mode, "mode %q decoded as %+v, err=%v", mode, c, err)
	}
	{
		_, err := decodeListenerConfig(strings.NewReader(`{"subsequentExecutionMode":"across-and-resize-all"}`))
		require.Error(t, err, "unsupported mode accepted")
	}
}
