package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Fuzz targets for the settings decoder. They decode bytes only: nothing here
// touches a window, a hotkey, a login item or a configuration file.

// settingsSeeds are the JSON fixtures in testdata plus documents that cover the
// legacy shape, presets and the object-valued settings.
func settingsSeeds(f *testing.F) []string {
	f.Helper()
	seeds := []string{
		`{}`,
		`null`,
		`{"version":1}`,
		`{"version":1,"shortcutPreset":"spectacle"}`,
		`{"version":1,"shortcutPreset":"rectangle-recommended","allowAnyShortcut":true}`,
		`{"version":1,"allowAnyShortcut":true,"shortcuts":[{"key":"button4","modifiers":[],"action":"max"},{"key":"enter","modifiers":null,"actions":["left-half","restore"]}]}`,
		`{"version":1,"toggleTodo":{},"reflowTodo":{"key":"n","modifiers":["ctrl","cmd"]},"toggleStackBadge":{"key":"MiddleButton"}}`,
		`{"version":1,"todo":true,"todoApplication":"com.example.todo","todoSidebarWidth":30,"todoSidebarWidthUnit":2,"todoSidebarSide":2}`,
		`{"version":1,"landscapeSnapAreas":{},"portraitSnapAreas":{"top":{"action":"max"},"left":{"compound":"portrait-thirds-side"},"bottom":{}}}`,
		`{"version":1,"footprintAlpha":0,"footprintBorderWidth":0,"footprintColor":{"red":0,"green":1,"blue":0.5,"alpha":1},"systemWideMouseDown":false}`,
		`{"version":1,"doubleClickTitleBar":"max","newWindowAction":"leftSide","disabledApps":["com.example.a"],"moveFixedSizeToEdge":0,"enhancedUI":0,"tileRowsMaxWindows":-1}`,
		`{"shortcuts":[{"key":"Left","modifiers":["Control","Option"],"action":"left-half"}],"repeatedMaximizeRestoresPrevious":true,"subsequentExecutionMode":"across-monitor"}`,
		`{"shortcuts":[{"key":"Left","modifiers":["Control"],"action":"left-half","extra":1}],"subsequentExecutionMode":""}`,
	}
	for _, pattern := range []string{"testdata/settings*.json", "testdata/rectangle_*.json"} {
		paths, err := filepath.Glob(pattern)
		require.NoError(f, err)
		for _, path := range paths {
			data, err := os.ReadFile(path)
			require.NoError(f, err)
			seeds = append(seeds, string(data))
		}
	}
	return seeds
}

// checkSettingsRoundTrip requires that an accepted snapshot can be written, that
// the written document decodes to the same snapshot, and that writing it again
// gives the same bytes.
func checkSettingsRoundTrip(t *testing.T, s SettingsSnapshot) []byte {
	t.Helper()
	encoded, err := EncodeSettings(s)
	require.NoErrorf(t, err, "accepted settings do not encode: %v", err)
	again, err := DecodeSettings(bytes.NewReader(encoded))
	require.NoErrorf(t, err, "written settings do not decode: %v\n%s", err, encoded)
	if !reflect.DeepEqual(s, again) {
		require.FailNowf(t, "test failure", "round trip changed fields %v\n%s", rectangleSettingsDiff(s, again), encoded)
	}
	second, err := EncodeSettings(again)
	require.Falsef(t, err != nil || !bytes.Equal(encoded, second), "second write differs (%v)\n%s\n%s", err, encoded, second)
	return encoded
}

// settingsValueRewritten reports whether the documented rules store a value
// other than the one the document gave.
func settingsValueRewritten(key string, value any) bool {
	number, _ := value.(float64)
	switch key {
	case "moveFixedSizeToEdge", "enhancedUI", "todoSidebarWidthUnit", "todoSidebarSide":
		return number == 0 // Zero selects the default.
	case "tileRowsMaxWindows", "tileColumnsMaxWindows":
		return number < 1 // Raised to 1.
	case "newWindowAction":
		return true // Stored in its CLI form.
	case "doubleClickTitleBar":
		// An alias is stored under its canonical name.
		name, _ := value.(string)
		def, ok := LookupAction(name)
		return ok && def.Name != name
	case "shortcutPreset":
		return value == shortcutPresetGo // Omitted from the document.
	}
	return false
}

// checkNoSilentDefaults requires that an accepted versioned document holds no
// null setting, and that every number, boolean, string and string list it gives
// is the value that is written back.
func checkNoSilentDefaults(t *testing.T, input, encoded []byte) {
	t.Helper()
	var given, written map[string]any
	{
		err := json.Unmarshal(input, &given)
		require.NoErrorf(t, err, "accepted input is not a JSON object: %v\n%q", err, input)
	}
	noErr(t, json.Unmarshal(encoded, &written))
	canonical := map[string]string{}
	for name := range jsonFieldNames(reflect.TypeOf(settingsDocument{})) {
		canonical[strings.ToLower(name)] = name
	}
	// Keys match regardless of case, so a document may spell one setting twice;
	// the later one wins and the values cannot be compared from a map.
	spellings := map[string]int{}
	for key := range given {
		spellings[strings.ToLower(key)]++
	}
	for key, value := range given {
		name, ok := canonical[strings.ToLower(key)]
		if !ok || spellings[strings.ToLower(key)] > 1 {
			continue
		}
		require.Truef(t, (value) != (nil), "null %q was accepted\n%q", key, input)
		switch v := value.(type) {
		case bool, float64, string:
		case []any:
			if name == "shortcuts" {
				continue
			}
			_ = v
		default:
			continue
		}
		if settingsValueRewritten(name, value) {
			continue
		}
		if !reflect.DeepEqual(written[name], value) {
			require.FailNowf(t, "test failure", "%q was given as %#v and written as %#v\n%q", name, value, written[name], input)
		}
	}
}

func checkSettingsDocument(t *testing.T, input []byte) {
	t.Helper()
	s, err := DecodeSettings(bytes.NewReader(input))
	if err != nil {
		require.Equalf(t, SettingsSnapshot{}, s, "a rejected document returned settings: %v", err)
		return
	}
	encoded := checkSettingsRoundTrip(t, s)
	if string(bytes.TrimSpace(input)) == "null" {
		return // A legacy null document selects the defaults, as it always has.
	}
	var top map[string]json.RawMessage
	{
		err := json.Unmarshal(input, &top)
		require.Falsef(t, err != nil || top == nil, "accepted input is not a JSON object (%v): %q", err, input)
	}
	for key := range top {
		if strings.EqualFold(key, "version") {
			checkNoSilentDefaults(t, input, encoded)
			return
		}
	}
	// A legacy document accepts only the three historic keys.
	for key := range top {
		require.Falsef(t, !strings.EqualFold(key, "shortcuts") && !strings.EqualFold(key, "repeatedMaximizeRestoresPrevious") && !strings.EqualFold(key, "subsequentExecutionMode"), "legacy document with key %q was accepted: %q", key, input)
	}
}

// FuzzSettingsDecode feeds whole documents to the settings decoder.
func FuzzSettingsDecode(f *testing.F) {
	for _, seed := range settingsSeeds(f) {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		checkSettingsDocument(t, data)
	})
}

// FuzzSettingsValue puts one arbitrary value under one setting of a versioned
// document, so that every key's validation is reached.
func FuzzSettingsValue(f *testing.F) {
	for _, seed := range settingsSeeds(f) {
		var doc map[string]json.RawMessage
		if json.Unmarshal([]byte(seed), &doc) != nil {
			continue
		}
		for _, key := range sortedRawKeys(doc) {
			f.Add(key, string(doc[key]), false)
		}
	}
	for name := range jsonFieldNames(reflect.TypeOf(settingsDocument{})) {
		for _, value := range []string{`null`, `0`, `-1`, `1e308`, `""`, `[]`, `{}`, `true`, `[null]`} {
			f.Add(name, value, false)
		}
	}
	f.Fuzz(func(t *testing.T, key, value string, legacy bool) {
		if !json.Valid([]byte(value)) {
			return
		}
		quoted, err := json.Marshal(key)
		require.NoError(t, err)
		prefix := `{"version":1,`
		if legacy {
			prefix = `{`
		}
		checkSettingsDocument(t, []byte(prefix+string(quoted)+":"+value+"}"))
	})
}

// FuzzLegacySettings builds unversioned documents from the three historic keys.
func FuzzLegacySettings(f *testing.F) {
	f.Add(`[{"key":"Left","modifiers":["Control","Option"],"action":"left-half"}]`, `true`, `"across-monitor"`)
	f.Add(`[{"key":"enter","modifiers":["cmd"],"action":" MAX "}]`, `null`, `""`)
	f.Add(`[{"key":"F5","modifiers":[],"action":"restore"}]`, `false`, `null`)
	f.Add(`null`, `1`, `"bogus"`)
	f.Fuzz(func(t *testing.T, shortcuts, repeated, mode string) {
		if !json.Valid([]byte(shortcuts)) || !json.Valid([]byte(repeated)) || !json.Valid([]byte(mode)) {
			return
		}
		input := []byte(`{"shortcuts":` + shortcuts + `,"repeatedMaximizeRestoresPrevious":` + repeated + `,"subsequentExecutionMode":` + mode + `}`)
		checkSettingsDocument(t, input)
		s, err := DecodeSettings(bytes.NewReader(input))
		if err != nil {
			return
		}
		var wantRepeated bool
		var wantMode string
		require.Falsef(t, json.Unmarshal([]byte(repeated), &wantRepeated) != nil || json.Unmarshal([]byte(mode), &wantMode) != nil, "mistyped legacy scalar was accepted: %s", input)
		if wantMode == "" {
			wantMode = string(SubsequentNone)
		}
		require.Falsef(t, s.RepeatedMaximizeRestoresPrevious != wantRepeated || string(s.SubsequentExecutionMode) != wantMode, "legacy values changed: %v %q from %s", s.RepeatedMaximizeRestoresPrevious, s.SubsequentExecutionMode, input)
		var entries []json.RawMessage
		{
			err := json.Unmarshal([]byte(shortcuts), &entries)
			require.Falsef(t, err != nil || len(entries) != len(s.Shortcuts), "legacy shortcuts were replaced (%v): %s", err, input)
		}
	})
}
