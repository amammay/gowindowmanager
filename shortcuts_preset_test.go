package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVersionedShortcutPresetsAndExplicitPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name     string
		count    int
		action   string
		wantKey  string
		wantMods string
	}{
		{shortcutPresetGo, 22, "top-left", "U", "Control+Option"},
		{shortcutPresetSpectacle, 16, "maximize", "F", "Option+Command"},
		{shortcutPresetRectangleRecommended, 22, "top-left", "U", "Control+Option"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings, err := DecodeSettings(strings.NewReader(`{"version":1,"shortcutPreset":"` + tc.name + `"}`))
			require.NoError(t, err)
			require.Falsef(t, settings.ShortcutPreset != tc.name || len(settings.Shortcuts) != tc.count, "preset=%q shortcuts=%d", settings.ShortcutPreset, len(settings.Shortcuts))
			found := false
			for _, shortcut := range settings.Shortcuts {
				if shortcut.Action == tc.action {
					found = shortcut.Key == tc.wantKey && strings.Join(shortcut.Modifiers, "+") == tc.wantMods
					break
				}
			}
			require.Truef(t, found, "%s binding not found as %s+%s", tc.action, tc.wantMods, tc.wantKey)
		})
	}
	defaultSettings, err := DecodeSettings(strings.NewReader(`{"version":1}`))
	require.NoError(t, err)
	require.Falsef(t, defaultSettings.ShortcutPreset != shortcutPresetGo || !reflect.DeepEqual(defaultSettings.Shortcuts, DefaultSettings().Shortcuts), "omitted preset changed existing defaults: %+v", defaultSettings)

	explicit, err := DecodeSettings(strings.NewReader(`{"version":1,"shortcutPreset":"spectacle","shortcuts":[{"key":"A","modifiers":["Control"],"action":"center"}]}`))
	require.NoError(t, err)
	require.Falsef(t, explicit.ShortcutPreset != shortcutPresetSpectacle || len(explicit.Shortcuts) != 1 || explicit.Shortcuts[0].Key != "A" || explicit.Shortcuts[0].Action != "center", "explicit shortcut list did not take precedence: %+v", explicit)
}

func TestShortcutPresetEncodeDecodeAndValidation(t *testing.T) {
	for _, preset := range []string{shortcutPresetGo, shortcutPresetSpectacle, shortcutPresetRectangleRecommended} {
		settings, err := DecodeSettings(strings.NewReader(`{"version":1,"shortcutPreset":"` + preset + `"}`))
		require.NoError(t, err)
		encoded, err := EncodeSettings(settings)
		require.NoError(t, err)
		decoded, err := DecodeSettings(strings.NewReader(string(encoded)))
		require.NoError(t, err)
		require.Falsef(t, decoded.ShortcutPreset != settings.ShortcutPreset || !reflect.DeepEqual(decoded.Shortcuts, settings.Shortcuts), "%s round-trip changed: %+v", preset, decoded)
		if preset != shortcutPresetGo {
			var encodedDoc map[string]json.RawMessage
			noErr(t, json.Unmarshal(encoded, &encodedDoc))
			{
				_, ok := encodedDoc["shortcuts"]
				require.Truef(t, ok, "%s encoding dropped resolved explicit shortcuts", preset)
			}
			{
				_, ok := encodedDoc["shortcutPreset"]
				require.Truef(t, ok, "%s encoding dropped preset selector", preset)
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
		{
			_, err := DecodeSettings(strings.NewReader(input))
			assert.Errorf(t, err, "DecodeSettings(%s) unexpectedly succeeded", input)
		}
	}
}

func TestEncodedPresetKeepsResolvedBindingsWhenTagChanges(t *testing.T) {
	settings, err := DecodeSettings(strings.NewReader(`{"version":1,"shortcutPreset":"spectacle"}`))
	require.NoError(t, err)
	encoded, err := EncodeSettings(settings)
	require.NoError(t, err)
	edited := strings.Replace(string(encoded), `"shortcutPreset": "spectacle"`, `"shortcutPreset": "rectangle-recommended"`, 1)
	require.NotEqual(t, string(encoded), edited, "preset tag was not present in encoded document")
	got, err := DecodeSettings(strings.NewReader(edited))
	require.Falsef(t, err != nil || got.ShortcutPreset != shortcutPresetRectangleRecommended || !reflect.DeepEqual(got.Shortcuts, settings.Shortcuts), "edited snapshot = %+v err=%v", got, err)
}

func TestShortcutPresetReloadReadsUpdatedResolvedBindings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	noErr(t, os.WriteFile(path, []byte(`{"version":1,"shortcutPreset":"spectacle"}`), 0600))
	var applied SettingsSnapshot
	var listenerErr error
	var registered []Shortcut
	err := execute([]string{"listen", "--config", path}, io.Discard, io.Discard, func(string, SettingsSnapshot) error { return nil }, func(ctx context.Context, settings listenerConfig, reload *listenerReload, _ listenOptions, _ func(error)) error {
		require.Lenf(t, settings.Shortcuts, 16, "initial preset shortcuts=%d", len(settings.Shortcuts))
		noErr(t, os.WriteFile(path, []byte(`{"version":1,"shortcutPreset":"rectangle-recommended"}`), 0600))
		reload.apply = func(updated listenerConfig) { applied = updated }
		signalChan := make(chan os.Signal, 1)
		reload.signals = signalChan
		signalChan <- syscall.SIGHUP
		source := &fakeReconfigurableHotkeys{}
		listenerErr = runListener(ctx, source, listenerLoop{action: func(Shortcut) error { return nil }, report: func(error) {}, reload: reload})
		registered = source.registered
		return nil
	})
	require.NoError(t, err)
	require.Falsef(t, listenerErr == nil || listenerErr.Error() != "test end", "listener error=%v; want fake poll completion", listenerErr)
	require.Falsef(t, len(registered) != 22 || registered[4].Key != "J" || applied.ShortcutPreset != shortcutPresetRectangleRecommended, "reload did not update preset bindings/settings: registered=%d applied=%q", len(registered), applied.ShortcutPreset)
}

func TestInvalidShortcutPresetRejectedBeforeListenerStarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	noErr(t, os.WriteFile(path, []byte(`{"version":1,"shortcutPreset":"unknown"}`), 0600))
	started := false
	err := execute([]string{"listen", "--config", path}, io.Discard, io.Discard, func(string, SettingsSnapshot) error { return nil }, func(context.Context, listenerConfig, *listenerReload, listenOptions, func(error)) error {
		started = true
		return nil
	})
	require.Falsef(t, err == nil || started, "error=%v listenerStarted=%v", err, started)
}

func TestBuiltInPresetBindingsMatchPinnedShortcutSubsets(t *testing.T) {
	want := map[string][]string{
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
	// The go preset, the built-in default, is Rectangle's recommended set.
	want[shortcutPresetGo] = want[shortcutPresetRectangleRecommended]
	for name, expected := range want {
		shortcuts, err := shortcutPresetShortcuts(name)
		require.NoError(t, err)
		got := make([]string, len(shortcuts))
		for i, shortcut := range shortcuts {
			got[i] = shortcut.Action + "|" + shortcut.Key + "|" + strings.Join(shortcut.Modifiers, "+")
		}
		if strings.Join(got, "\n") != strings.Join(expected, "\n") {
			assert.Failf(t, "test failure", "%s preset bindings differ:\n got %s\nwant %s", name, strings.Join(got, "\n"), strings.Join(expected, "\n"))
		}
	}
}

// The recommended preset is upstream's alternateDefault set, including the
// centerTwoThirds binding that upstream gates on installVersion > 94.
func TestRecommendedPresetBindsCenterTwoThirds(t *testing.T) {
	set, err := shortcutPresetShortcuts(shortcutPresetRectangleRecommended)
	require.NoError(t, err)
	var found bool
	for _, s := range set {
		if s.Action == "center-two-thirds" {
			found = s.Key == "R" && reflect.DeepEqual(s.Modifiers, []string{"Control", "Option"})
		}
	}
	require.True(t, found, "rectangle-recommended lacks Control+Option+R for center-two-thirds")
	spec, err := shortcutPresetShortcuts(shortcutPresetSpectacle)
	require.NoError(t, err)
	for _, s := range spec {
		require.NotEqual(t, string("center-two-thirds"), s.Action, "spectacleDefault has no centerTwoThirds binding")
	}
}
