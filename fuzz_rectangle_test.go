package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Fuzz targets for the Rectangle import and the export that mirrors it. Rectangle
// exports are JSON; there is no property-list import. Only bytes are converted.

func rectangleSeeds(f *testing.F) []string {
	f.Helper()
	seeds := []string{
		`{}`,
		`{"bundleId":"com.knollsoft.Rectangle","shortcuts":{},"defaults":{}}`,
		`{"shortcuts":{"leftHalf":{"keyCode":123,"modifierFlags":786432},"leftSide":{"keyCode":124,"modifierFlags":786432},"toggleTodo":{"keyCode":123,"modifierFlags":786432},"reflowTodo":{"keyCode":45,"modifierFlags":786432}}}`,
		`{"shortcuts":{"maximize":{"keyCode":36,"modifierFlags":0},"center":{"keyCode":-1,"modifierFlags":0}},"defaults":{"allowAnyShortcut":{"bool":true}}}`,
		`{"defaults":{"landscapeSnapAreas":{"string":"[1,{\"action\":15},4,{\"compound\":-2}]"},"footprintColor":{"string":"{\"red\":1,\"green\":0,\"blue\":0}"},"newWindowAction":{"string":"leftHalf"},"doubleClickTitleBar":{"int":3}}}`,
	}
	paths, err := filepath.Glob("testdata/rectangle_*.json")
	require.NoError(f, err)
	for _, path := range paths {
		data, err := os.ReadFile(path)
		require.NoError(f, err)
		seeds = append(seeds, string(data))
	}
	return seeds
}

// rectangleLossyFields are the settings an export and import may change: the
// importer orders shortcuts by catalogue, Rectangle has no preset, unset
// footprint numbers export their effective values, and an unchanged cycle bitmask
// is not imported.
var rectangleLossyFields = []string{"Shortcuts", "ShortcutPreset", "FootprintAlpha", "FootprintBorderWidth"}

// rectangleSameSet reports that a preference Rectangle stores as a set, which the
// export writes sorted, holds the same identifiers.
func rectangleSameSet(field string, a, b any) bool {
	key := strings.ToLower(field[:1]) + field[1:]
	before, ok1 := a.([]string)
	after, ok2 := b.([]string)
	return ok1 && ok2 && rectangleImportableKeys[key] == rectDisabledApps && slices.Equal(slices.Sorted(slices.Values(before)), after)
}

// checkRectangleExport requires that valid settings export, that the export
// imports, that only documented fields differ unless a note says otherwise, and
// that a second export and import changes nothing more.
func checkRectangleExport(t *testing.T, settings SettingsSnapshot) {
	t.Helper()
	data, exportNotes, err := ExportRectangleConfig(settings)
	require.NoErrorf(t, err, "valid settings do not export: %v", err)
	if len(data) > rectangleImportMaxBytes {
		return
	}
	first, importNotes, err := ImportRectangleConfig(bytes.NewReader(data))
	require.NoErrorf(t, err, "export does not import: %v\n%s", err, data)
	// Fields a note reports as not carried over.
	reported := map[string]bool{}
	for _, note := range append(append([]ImportNote{}, exportNotes...), importNotes...) {
		if note.Kind == importNoteImported || note.Key == "defaults.cycleSizesIsChanged" {
			continue
		}
		if key, ok := strings.CutPrefix(note.Key, "defaults."); ok {
			reported[strings.ToLower(key)] = true
		} else {
			// A shortcut that is dropped or merged may be a Todo or badge one.
			for _, name := range []string{"shortcuts", "todotoggleshortcut", "todoreflowshortcut", "stackbadgetoggleshortcut"} {
				reported[name] = true
			}
		}
	}
	for _, field := range rectangleSettingsDiff(settings, first) {
		if slices.Contains(rectangleLossyFields, field) || reported[strings.ToLower(field)] {
			continue
		}
		// An unbound Todo shortcut is omitted, so the importer keeps the default.
		value := reflect.ValueOf(settings).FieldByName(field)
		if rectangleSameSet(field, value.Interface(), reflect.ValueOf(first).FieldByName(field).Interface()) {
			continue
		}
		if (field == "TodoToggleShortcut" || field == "TodoReflowShortcut") && value.IsNil() {
			continue
		}
		require.FailNowf(t, "test failure", "export and import changed %s without a note: %#v became %#v\n%s", field, value.Interface(), reflect.ValueOf(first).FieldByName(field).Interface(), data)
	}
	checkSettingsRoundTrip(t, first)

	again, _, err := ExportRectangleConfig(first)
	require.NoErrorf(t, err, "imported settings do not export: %v", err)
	second, _, err := ImportRectangleConfig(bytes.NewReader(again))
	require.NoErrorf(t, err, "second export does not import: %v\n%s", err, again)
	third, _, err := ExportRectangleConfig(second)
	require.NoError(t, err)
	fourth, _, err := ImportRectangleConfig(bytes.NewReader(third))
	require.NoError(t, err)
	if !reflect.DeepEqual(second, fourth) {
		require.FailNowf(t, "test failure", "import is not stable: fields %v changed\n%s\n%s", rectangleSettingsDiff(second, fourth), again, third)
	}
}

func checkRectangleImport(t *testing.T, input []byte) {
	t.Helper()
	settings, notes, err := ImportRectangleConfig(bytes.NewReader(input))
	if err != nil {
		require.Falsef(t, !reflect.DeepEqual(settings, SettingsSnapshot{}) || notes != nil, "a rejected import returned settings or notes: %v", err)
		return
	}
	checkSettingsRoundTrip(t, settings)
	checkRectangleExport(t, settings)
}

// FuzzRectangleImport feeds whole documents to the importer.
func FuzzRectangleImport(f *testing.F) {
	for _, seed := range rectangleSeeds(f) {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		checkRectangleImport(t, data)
	})
}

// FuzzRectangleDefault puts one arbitrary value under one preference. A bad
// preference is skipped with a note; it must never fail the whole import.
func FuzzRectangleDefault(f *testing.F) {
	for _, seed := range rectangleSeeds(f) {
		var doc struct {
			Defaults map[string]json.RawMessage `json:"defaults"`
		}
		if json.Unmarshal([]byte(seed), &doc) != nil {
			continue
		}
		for _, key := range sortedRawKeys(doc.Defaults) {
			f.Add(key, string(doc.Defaults[key]))
		}
	}
	f.Fuzz(func(t *testing.T, key, value string) {
		if !json.Valid([]byte(value)) || len(key)+len(value) > rectangleImportMaxBytes/8 {
			return
		}
		quoted, err := json.Marshal(key)
		require.NoError(t, err)
		input := []byte(`{"bundleId":"com.knollsoft.Rectangle","defaults":{` + string(quoted) + ":" + value + `}}`)
		{
			_, _, err := ImportRectangleConfig(bytes.NewReader(input))
			require.NoErrorf(t, err, "one preference failed the whole import: %v\n%s", err, input)
		}
		checkRectangleImport(t, input)
	})
}

// FuzzRectangleShortcuts binds up to three entries. A shortcut that cannot be
// represented is skipped with a note; it must never fail the whole import.
func FuzzRectangleShortcuts(f *testing.F) {
	f.Add("leftHalf", int64(123), int64(786432), "rightHalf", int64(124), int64(786432), "toggleTodo", int64(11), int64(786432), false)
	f.Add("leftHalf", int64(123), int64(786432), "left-half", int64(123), int64(786432), "leftSide", int64(123), int64(786432), false)
	f.Add("maximize", int64(36), int64(0), "max", int64(36), int64(0), "reflowTodo", int64(36), int64(0), true)
	f.Add("tileAll", int64(17), int64(1835008), "restore", int64(17), int64(1835008), "toggleStackBadge", int64(17), int64(-1), true)
	for _, def := range ActionList() {
		f.Add(rectangleUpstreamName(def.Name), int64(0x10003), int64(0), def.Name, int64(0x10003), int64(0), "centerSection", int64(8), int64(786432), true)
	}
	f.Fuzz(func(t *testing.T, a string, aCode, aFlags int64, b string, bCode, bFlags int64, c string, cCode, cFlags int64, allowAny bool) {
		if len(a)+len(b)+len(c) > 4096 {
			return
		}
		entry := func(code, flags int64) map[string]int64 {
			return map[string]int64{"keyCode": code, "modifierFlags": flags}
		}
		input, err := json.Marshal(map[string]any{
			"bundleId":  rectangleBundleID,
			"defaults":  map[string]any{"allowAnyShortcut": map[string]bool{"bool": allowAny}},
			"shortcuts": map[string]any{a: entry(aCode, aFlags), b: entry(bCode, bFlags), c: entry(cCode, cFlags)},
		})
		require.NoError(t, err)
		{
			_, _, err := ImportRectangleConfig(bytes.NewReader(input))
			require.NoErrorf(t, err, "shortcuts failed the whole import: %v\n%s", err, input)
		}
		checkRectangleImport(t, input)
	})
}

// FuzzRectangleExport exports whatever the settings decoder accepts, which
// reaches settings that no Rectangle document would produce.
func FuzzRectangleExport(f *testing.F) {
	for _, seed := range settingsSeeds(f) {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		settings, err := DecodeSettings(bytes.NewReader(data))
		if err != nil {
			return
		}
		checkRectangleExport(t, settings)
	})
}
