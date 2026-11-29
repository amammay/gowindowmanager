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
)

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
			noErr(t, json.Unmarshal(encoded, &encodedDoc))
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
	noErr(t, os.WriteFile(path, []byte(`{"version":1,"shortcutPreset":"spectacle"}`), 0600))
	var applied SettingsSnapshot
	var listenerErr error
	var registered []Shortcut
	err := execute([]string{"listen", "--config", path}, io.Discard, io.Discard, func(string, SettingsSnapshot) error { return nil }, func(ctx context.Context, settings listenerConfig, reload *listenerReload, _ listenOptions, _ func(error)) error {
		if len(settings.Shortcuts) != 16 {
			t.Fatalf("initial preset shortcuts=%d", len(settings.Shortcuts))
		}
		noErr(t, os.WriteFile(path, []byte(`{"version":1,"shortcutPreset":"rectangle-recommended"}`), 0600))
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
	noErr(t, os.WriteFile(path, []byte(`{"version":1,"shortcutPreset":"unknown"}`), 0600))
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
