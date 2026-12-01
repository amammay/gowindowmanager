package main

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"io"
	"math"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	rectangleExportDefaultGoldenPath = "testdata/rectangle_export_default.golden.json"
	rectangleExportRichGoldenPath    = "testdata/rectangle_export_rich.golden.json"
	rectangleRichSettingsPath        = "testdata/settings_rich.json"
)

// rectangleExportedShortcut is one decoded shortcuts entry of an export.
type rectangleExportedShortcut struct {
	KeyCode       int    `json:"keyCode"`
	ModifierFlags uint64 `json:"modifierFlags"`
}

func exportRectangleTestDoc(t *testing.T, settings SettingsSnapshot) (map[string]json.RawMessage, []ImportNote) {
	t.Helper()
	data, notes, err := ExportRectangleConfig(settings)
	require.NoError(t, err)
	var doc map[string]json.RawMessage
	{
		err := json.Unmarshal(data, &doc)
		require.NoErrorf(t, err, "export is not JSON: %v\n%s", err, data)
	}
	return doc, notes
}

func exportedRectangleShortcuts(t *testing.T, settings SettingsSnapshot) (map[string]rectangleExportedShortcut, []ImportNote) {
	t.Helper()
	doc, notes := exportRectangleTestDoc(t, settings)
	var shortcuts map[string]rectangleExportedShortcut
	noErr(t, json.Unmarshal(doc["shortcuts"], &shortcuts))
	// The Todo and stack badge shortcuts have their own test.
	for _, key := range []string{"toggleTodo", "reflowTodo", "toggleStackBadge"} {
		delete(shortcuts, key)
	}
	return shortcuts, notes
}

func exportedRectangleDefaults(t *testing.T, settings SettingsSnapshot) map[string]map[string]json.RawMessage {
	t.Helper()
	doc, _ := exportRectangleTestDoc(t, settings)
	var defaults map[string]map[string]json.RawMessage
	noErr(t, json.Unmarshal(doc["defaults"], &defaults))
	return defaults
}

// snapshotWithShortcuts returns the default settings with the given shortcuts.
func snapshotWithShortcuts(shortcuts ...Shortcut) SettingsSnapshot {
	s := DefaultSettings()
	s.Shortcuts = shortcuts
	return s
}

func decodeRectangleTestSettings(t *testing.T, path string) SettingsSnapshot {
	t.Helper()
	f, err := os.Open(path)
	require.NoError(t, err)
	defer f.Close()
	settings, err := DecodeSettings(f)
	require.NoError(t, err)
	return settings
}

func TestRectangleExportGolden(t *testing.T) {
	cases := []struct {
		name, path string
		settings   SettingsSnapshot
	}{
		{"default", rectangleExportDefaultGoldenPath, DefaultSettings()},
		{"rich", rectangleExportRichGoldenPath, decodeRectangleTestSettings(t, rectangleRichSettingsPath)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, _, err := ExportRectangleConfig(tc.settings)
			require.NoError(t, err)
			if *updateRectangleGolden {
				noErr(t, os.WriteFile(tc.path, data, 0o644))
			}
			{
				want := mustReadFile(t, tc.path)
				require.Truef(t, bytes.Equal(data, want), "export differs from %s\n--- got ---\n%s", tc.path, data)
			}
		})
	}
}

func TestRectangleExportGoldenStdout(t *testing.T) {
	var out, errOut bytes.Buffer
	noAction := func(action string, _ SettingsSnapshot) error {
		require.FailNowf(t, "test failure", "export must not run action %q", action)
		return nil
	}
	noListen := func(context.Context, listenerConfig, *listenerReload, listenOptions, func(error)) error {
		require.FailNow(t, "export must not start the listener")
		return nil
	}
	noErr(t, execute([]string{exportRectangleConfigCommand, "--config", rectangleRichSettingsPath}, &out, &errOut, noAction, noListen))
	{
		want := mustReadFile(t, rectangleExportRichGoldenPath)
		require.True(t, bytes.Equal(out.Bytes(), want), "stdout differs from the rich golden document")
	}
	if errOut.Len() != 0 {
		require.FailNowf(t, "test failure", "rich settings have no notes, stderr=%q", errOut.String())
	}
}

func TestRectangleExportDefaultValues(t *testing.T) {
	defaults := exportedRectangleDefaults(t, DefaultSettings())
	want := map[string]string{
		"gapSize":                     `{"float":0}`,
		"subsequentExecutionMode":     `{"int":2}`,
		"selectedCycleSizes":          `{"int":7}`,
		"cycleSizesIsChanged":         `{"bool":false}`,
		"centeredDirectionalMove":     `{"int":1}`,
		"centerAcrossDisplays":        `{"int":2}`,
		"disabledApps":                `{"string":"[]"}`,
		"specifiedWidth":              `{"float":1680}`,
		"specifiedHeight":             `{"float":1050}`,
		"minimumWindowWidth":          `{"double":0.25}`,
		"screensOrderedByX":           `{"int":3}`,
		"cornerCycleExpansionAxis":    `{"int":0}`,
		"almostMaximizeWidth":         `{"float":0}`,
		"applyGapsToMaximize":         `{"int":1}`,
		"applyGapsToMaximizeHeight":   `{"int":1}`,
		"ignoreMenuBar":               `{"int":2}`,
		"screenEdgeGapTopNotch":       `{"double":-1}`,
		"windowSnapping":              `{"int":1}`,
		"snapEdgeMarginTop":           `{"float":5}`,
		"cornerSnapAreaSize":          `{"float":20}`,
		"shortEdgeSnapAreaSize":       `{"float":145}`,
		"snapBeforeReachingEdges":     `{"double":0}`,
		"ignoredSnapAreas":            `{"int":0}`,
		"sixthsSnapArea":              `{"int":2}`,
		"snapModifiers":               `{"int":0}`,
		"unsnapRestore":               `{"int":1}`,
		"unsnapRestoreFromSizeChange": `{"int":1}`,
		"ignoreDragSnapToo":           `{"int":1}`,
		"footprintAlpha":              `{"double":0.3}`,
		"footprintBorderWidth":        `{"float":2}`,
		"systemWideMouseDownApps":     `{"string":"[\"com.microsoft.teams2\",\"org.languagetool.desktop\"]"}`,
	}
	for key, wantJSON := range want {
		member, ok := defaults[key]
		if !ok {
			assert.Failf(t, "test failure", "%s missing from export", key)
			continue
		}
		got, err := json.Marshal(member)
		require.NoError(t, err)
		assert.JSONEqf(t, wantJSON, string(got), "%s = %s, want %s", key, got, wantJSON)
	}
	// An unconfigured JSON-string value has no Rectangle value, which upstream
	// exports as the empty object {}. An unset optional bool exports as 0.
	unconfigured := map[string]bool{"landscapeSnapAreas": true, "portraitSnapAreas": true, "footprintColor": true, "newWindowAction": true, "todoApplication": true}
	for key := range rectangleImportableKeys {
		member, ok := defaults[key]
		if !ok {
			assert.Failf(t, "test failure", "importable key %s not exported", key)
		} else {
			assert.Falsef(t, unconfigured[key] && len(member) != 0, "unconfigured %s = %v; want {}", key, member)
		}
	}
	{
		want := len(rectangleImportableKeys) + 1
		assert.Lenf(t, defaults, want, "exported %d defaults, want %d importable keys plus cycleSizesIsChanged", len(defaults), want)
	}
}

// TestRectangleExportSystemWideMouseDownTriState checks the notSet state of
// systemWideMouseDown, and that true and false are
// exported as Rectangle's 1 and 2, and notSet as 0, as upstream exports it.
func TestRectangleExportSystemWideMouseDownTriState(t *testing.T) {
	yes, no := true, false
	cases := []struct {
		name  string
		value *bool
		want  string // empty means absent
	}{
		{"not set is 0", nil, `{"int":0}`},
		{"true is 1", &yes, `{"int":1}`},
		{"false is 2", &no, `{"int":2}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := DefaultSettings()
			s.SystemWideMouseDown = tc.value
			defaults := exportedRectangleDefaults(t, s)
			member, ok := defaults["systemWideMouseDown"]
			require.True(t, ok, "systemWideMouseDown is absent; Rectangle always exports it")
			got, err := json.Marshal(member)
			require.NoError(t, err)
			require.Equalf(t, tc.want, string(got), "systemWideMouseDown = %s; want %s", got, tc.want)
		})
	}
}

func TestRectangleExportOptionalBoolsAreAlwaysExplicit(t *testing.T) {
	for _, settings := range []SettingsSnapshot{DefaultSettings(), decodeRectangleTestSettings(t, rectangleRichSettingsPath)} {
		defaults := exportedRectangleDefaults(t, settings)
		for key, kind := range rectangleImportableKeys {
			if kind != rectOptionalBool {
				continue
			}
			var got struct {
				Int int `json:"int"`
			}
			noErr(t, json.Unmarshal(encodeRectangleTestMember(t, defaults[key]), &got))
			assert.Falsef(t, got.Int < 0 || got.Int > 2, "%s encoded as int %d; optional bools must be 0, 1 or 2", key, got.Int)
		}
	}
}

func encodeRectangleTestMember(t *testing.T, member map[string]json.RawMessage) []byte {
	t.Helper()
	data, err := json.Marshal(member)
	require.NoError(t, err)
	return data
}

func TestRectangleExportValueEncoding(t *testing.T) {
	cases := []struct {
		name  string
		kind  rectangleValueKind
		field any
		want  string
	}{
		{"bool true", rectBool, true, `{"bool":true}`},
		{"bool false", rectBool, false, `{"bool":false}`},
		{"optional bool true is 1", rectOptionalBool, true, `{"int":1}`},
		{"optional bool false is 2", rectOptionalBool, false, `{"int":2}`},
		{"float integral", rectFloat, 10.0, `{"float":10}`},
		{"float fractional", rectFloat, 0.5, `{"float":0.5}`},
		{"float negative", rectFloat, -2.25, `{"float":-2.25}`},
		{"double", rectDouble, 0.25, `{"double":0.25}`},
		{"int", rectInt, 3, `{"int":3}`},
		{"cycle sizes bitmask", rectCycleSizes, 5, `{"int":5}`},
		{"disabled apps empty", rectDisabledApps, []string{}, `{"string":"[]"}`},
		{"disabled apps sorted", rectDisabledApps, []string{"com.b", "com.a"}, `{"string":"[\"com.a\",\"com.b\"]"}`},
		{"footprint color", rectFootprintColor, &footprintColor{Red: 0.1, Green: 0.5, Blue: 0.9, Alpha: 1}, `{"string":"{\"red\":0.1,\"green\":0.5,\"blue\":0.9,\"alpha\":1}"}`},
		{"footprint color unset", rectFootprintColor, (*footprintColor)(nil), `{}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			member, err := encodeRectangleDefault(tc.kind, tc.field)
			require.NoError(t, err)
			got, err := json.Marshal(member)
			require.NoError(t, err)
			require.Equalf(t, tc.want, string(got), "got %s, want %s", got, tc.want)
		})
	}

	for mode, n := range rectangleSubsequentNumbers {
		member, err := encodeRectangleDefault(rectSubsequentMode, mode)
		require.NoError(t, err)
		if member["int"] != n {
			require.FailNowf(t, "test failure", "%s encoded as %v, want %d", mode, member["int"], n)
		}
		require.Equalf(t, mode, rectangleSubsequentModes[n], "%s does not invert through rectangleSubsequentModes", mode)
	}
	require.Lenf(t, rectangleSubsequentNumbers, len(rectangleSubsequentModes), "subsequent mode inverse has %d entries, want %d", len(rectangleSubsequentNumbers), len(rectangleSubsequentModes))

	{
		_, err := encodeRectangleDefault(rectBool, 1)
		require.Error(t, err, "a value of the wrong Go type must be rejected")
	}
	{
		_, err := encodeRectangleDefault(rectSubsequentMode, SubsequentExecutionMode("bogus"))
		require.Error(t, err, "an unknown subsequent mode must be rejected")
	}
}

func TestRectangleExportFloatFormatting(t *testing.T) {
	negativeZero := 0.0
	negativeZero = -negativeZero
	tenth, fifth := 0.1, 0.2 // Variables avoid exact constant folding of 0.1 + 0.2.
	cases := []struct {
		value float64
		want  string
	}{
		{10, "10"},
		{0, "0"},
		{negativeZero, "0"},
		{0.5, "0.5"},
		{-2.25, "-2.25"},
		{1e21, "1000000000000000000000"},
		{1e-7, "0.0000001"},
		{tenth + fifth, "0.30000000000000004"},
	}
	for _, tc := range cases {
		t.Run(tc.want, func(t *testing.T) {
			got, err := json.Marshal(rectangleFloat(tc.value))
			require.NoError(t, err)
			assert.Equalf(t, tc.want, string(got), "%v formatted as %s, want %s", tc.value, got, tc.want)
		})
	}
	{
		_, err := json.Marshal(rectangleFloat(math.NaN()))
		require.Error(t, err, "NaN must not be exported")
	}
}

func TestRectangleExportDisabledAppsCompact(t *testing.T) {
	cases := []struct {
		name string
		apps []string
		want string
	}{
		{"empty", nil, "[]"},
		{"one", []string{"com.example.app"}, `["com.example.app"]`},
		{"several sorted", []string{"com.z", "com.a", "com.m"}, `["com.a","com.m","com.z"]`},
		{"html characters not escaped", []string{"com.x<&>y"}, `["com.x<&>y"]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := compactRectangleStrings(tc.apps)
			require.NoError(t, err)
			require.Equalf(t, tc.want, got, "got %s, want %s", got, tc.want)
		})
	}
	settings := DefaultSettings()
	settings.DisabledApps = []string{"com.z", "com.a"}
	data, _, err := ExportRectangleConfig(settings)
	require.NoError(t, err)
	require.Containsf(t, string(data), `"string": "[\"com.a\",\"com.z\"]"`, "disabledApps not sorted in export:\n%s", data)
}

func TestRectangleExportModifierFlags(t *testing.T) {
	cases := []struct {
		name      string
		modifiers []string
		want      uint64
	}{
		{"control", []string{"Control"}, 1 << 18},
		{"option", []string{"Option"}, 1 << 19},
		{"shift", []string{"Shift"}, 1 << 17},
		{"command", []string{"Command"}, 1 << 20},
		{"control and option", []string{"Control", "Option"}, 786432},
		{"control and command", []string{"Control", "Command"}, 1<<18 | 1<<20},
		{"shift and command", []string{"Shift", "Command"}, 1<<17 | 1<<20},
		{"all four", []string{"Control", "Option", "Shift", "Command"}, 1<<17 | 1<<18 | 1<<19 | 1<<20},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			shortcuts, _ := exportedRectangleShortcuts(t, snapshotWithShortcuts(Shortcut{Key: "Left", Modifiers: tc.modifiers, Action: "left-half"}))
			got := shortcuts["leftHalf"]
			require.Falsef(t, got.ModifierFlags != tc.want || got.KeyCode != 123, "leftHalf=%+v, want flags %d and keyCode 123", got, tc.want)
		})
	}
}

func TestRectangleExportKeyCodesMatchCarbonKeys(t *testing.T) {
	for key, code := range carbonKeys {
		shortcuts, _ := exportedRectangleShortcuts(t, snapshotWithShortcuts(Shortcut{Key: key, Modifiers: []string{"Control"}, Action: "left-half"}))
		{
			got := shortcuts["leftHalf"].KeyCode
			require.Equalf(t, int(code), got, "%s exported as keyCode %d, want %d", key, got, code)
		}
	}
}

func TestRectangleExportActionGroupEmitsOneEntryPerAction(t *testing.T) {
	shortcuts, notes := exportedRectangleShortcuts(t, snapshotWithShortcuts(Shortcut{
		Key: "E", Modifiers: []string{"Control", "Option"}, Actions: []string{"center-two-thirds", "first-two-thirds"},
	}))
	want := map[string]rectangleExportedShortcut{
		"centerTwoThirds": {KeyCode: 14, ModifierFlags: 786432},
		"firstTwoThirds":  {KeyCode: 14, ModifierFlags: 786432},
	}
	require.Equalf(t, want, shortcuts, "shortcuts=%+v, want %+v", shortcuts, want)
	require.Emptyf(t, notes, "group export must add no notes, got %+v", notes)
}

func TestRectangleExportDuplicateActionFirstWins(t *testing.T) {
	shortcuts, notes := exportedRectangleShortcuts(t, snapshotWithShortcuts(
		Shortcut{Key: "Left", Modifiers: []string{"Control", "Option"}, Action: "left-half"},
		Shortcut{Key: "Right", Modifiers: []string{"Control", "Option"}, Action: "left-half"},
	))
	{
		got := shortcuts["leftHalf"]
		require.Equalf(t, 123, got.KeyCode, "leftHalf=%+v, want the first binding (Left, keyCode 123)", got)
	}
	found := false
	for _, note := range notes {
		if note.Kind == importNoteWarning && note.Key == "shortcuts.leftHalf" {
			found = true
		}
	}
	require.Truef(t, found, "expected a warning for the duplicate action, got %+v", notes)
}

func TestRectangleExportOmitsUnboundActions(t *testing.T) {
	settings := DefaultSettings()
	settings.Shortcuts = settings.Shortcuts[:2]
	settings.Shortcuts = append(settings.Shortcuts, Shortcut{Key: "Return", Modifiers: []string{"Control", "Option"}, Action: "maximize"})
	shortcuts, _ := exportedRectangleShortcuts(t, settings)
	want := map[string]rectangleExportedShortcut{
		"leftHalf":  {KeyCode: 123, ModifierFlags: 786432},
		"rightHalf": {KeyCode: 124, ModifierFlags: 786432},
		"maximize":  {KeyCode: 36, ModifierFlags: 786432},
	}
	require.Equalf(t, want, shortcuts, "default shortcuts=%+v, want %+v", shortcuts, want)
}

func TestRectangleExportPresetNoteAndResolvedShortcuts(t *testing.T) {
	settings, err := DecodeSettings(strings.NewReader(`{"version":1,"shortcutPreset":"spectacle"}`))
	require.NoError(t, err)
	shortcuts, notes := exportedRectangleShortcuts(t, settings)
	{
		got := shortcuts["maximizeHeight"]
		require.Equalf(t, 0x7E, got.KeyCode, "spectacle resolved list not exported: %+v", shortcuts)
	}
	found := false
	for _, note := range notes {
		if note.Kind == importNoteWarning && note.Key == "shortcutPreset" {
			found = true
		}
	}
	require.Truef(t, found, "expected a shortcutPreset warning: %+v", notes)
}

func TestRectangleUpstreamNameRoundTripsEveryAction(t *testing.T) {
	names := []string{"restore"}
	for _, def := range ActionList() {
		names = append(names, def.Name)
	}
	for _, name := range names {
		upstream := rectangleUpstreamName(name)
		{
			back := rectangleActionName(upstream)
			assert.Equalf(t, name, back, "%s -> %s -> %s", name, upstream, back)
		}
		resolved, _, _, ok := rectangleActionFor(upstream)
		assert.Falsef(t, !ok || resolved != name, "importer does not accept %s (upstream %s): resolved %q ok=%v", name, upstream, resolved, ok)
	}
	{
		got := rectangleUpstreamName("left-half")
		require.Equalf(t, string("leftHalf"), got, "left-half -> %s", got)
	}
}

func TestRectangleExportFormat(t *testing.T) {
	settings := decodeRectangleTestSettings(t, rectangleRichSettingsPath)
	data, _, err := ExportRectangleConfig(settings)
	require.NoError(t, err)
	var doc map[string]json.RawMessage
	noErr(t, json.Unmarshal(data, &doc))
	gotKeys := make([]string, 0, len(doc))
	for k := range doc {
		gotKeys = append(gotKeys, k)
	}
	sort.Strings(gotKeys)
	{
		want := []string{"bundleId", "defaults", "shortcuts", "version"}
		require.Equalf(t, want, gotKeys, "top-level keys %v, want %v", gotKeys, want)
	}
	var bundle, version string
	{
		err := json.Unmarshal(doc["bundleId"], &bundle)
		require.Falsef(t, err != nil || bundle != rectangleBundleID, "bundleId=%q err=%v", bundle, err)
	}
	{
		err := json.Unmarshal(doc["version"], &version)
		require.Falsef(t, err != nil || version != "0" || rectangleExportVersion != "0", "version=%q err=%v", version, err)
	}
	var defaults map[string]map[string]json.RawMessage
	noErr(t, json.Unmarshal(doc["defaults"], &defaults))
	for key, member := range defaults {
		assert.LessOrEqualf(t, len(member), 1, "defaults.%s has %d members, want at most one", key, len(member))
	}
	var shortcuts map[string]map[string]json.RawMessage
	noErr(t, json.Unmarshal(doc["shortcuts"], &shortcuts))
	for action, entry := range shortcuts {
		assert.Falsef(t, len(entry) != 2 || entry["keyCode"] == nil || entry["modifierFlags"] == nil, "shortcuts.%s must have exactly keyCode and modifierFlags, got %v", action, entry)
	}

	// Re-encoding the decoded document with sorted keys must reproduce the bytes.
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var generic any
	noErr(t, dec.Decode(&generic))
	reencoded, err := encodeRectangleJSON(generic)
	require.NoError(t, err)
	require.Truef(t, bytes.Equal(reencoded, data), "keys are not sorted or indentation differs:\n%s", data)
	require.True(t, bytes.HasSuffix(data, []byte("}\n")), "document must end with a single newline")
	require.Containsf(t, string(data), `"string": "[\"com.example.alpha\",\"com.example.beta\"]"`, "disabledApps missing or unformatted:\n%s", data)
}

func TestRectangleExportIsDeterministic(t *testing.T) {
	settings := decodeRectangleTestSettings(t, rectangleRichSettingsPath)
	first, firstNotes, err := ExportRectangleConfig(settings)
	require.NoError(t, err)
	for i := 0; i < 5; i++ {
		again, notes, err := ExportRectangleConfig(settings)
		require.NoError(t, err)
		require.False(t, !bytes.Equal(first, again) || !reflect.DeepEqual(firstNotes, notes), "repeated export differs")
	}
}

func TestRectangleExportInvalidSnapshotReturnsNothing(t *testing.T) {
	badAxis := DefaultSettings()
	badAxis.CornerCycleExpansionAxis = 7
	badMode := DefaultSettings()
	badMode.SubsequentExecutionMode = "bogus"
	cases := map[string]SettingsSnapshot{
		"zero snapshot":        {},
		"unknown axis":         badAxis,
		"unknown mode":         badMode,
		"duplicate app":        func() SettingsSnapshot { s := DefaultSettings(); s.DisabledApps = []string{"a", "a"}; return s }(),
		"non-finite gap value": func() SettingsSnapshot { s := DefaultSettings(); s.GapSize = math.Inf(1); return s }(),
	}
	for name, settings := range cases {
		t.Run(name, func(t *testing.T) {
			data, notes, err := ExportRectangleConfig(settings)
			require.Error(t, err, "expected error")
			require.Falsef(t, data != nil || notes != nil, "error must return nil bytes and notes, got %q %v", data, notes)
		})
	}
}

// rectangleSettingsDiff lists the SettingsSnapshot fields that differ.
func rectangleSettingsDiff(a, b SettingsSnapshot) []string {
	va, vb := reflect.ValueOf(a), reflect.ValueOf(b)
	var names []string
	for i := 0; i < va.NumField(); i++ {
		if !reflect.DeepEqual(va.Field(i).Interface(), vb.Field(i).Interface()) {
			names = append(names, va.Type().Field(i).Name)
		}
	}
	return names
}

// importerShortcutOrder sorts shortcuts the way the importer does: by the
// catalogue position of the earliest action in each chord, then by chord text.
func importerShortcutOrder(shortcuts []Shortcut) []Shortcut {
	out := append([]Shortcut(nil), shortcuts...)
	position := func(s Shortcut) int {
		best := -1
		for _, action := range shortcutActionList(s) {
			_, _, pos, _ := rectangleActionFor(rectangleUpstreamName(action))
			if best < 0 || pos < best {
				best = pos
			}
		}
		return best
	}
	chord := func(s Shortcut) string { return strings.Join(s.Modifiers, "+") + "+" + s.Key }
	sort.SliceStable(out, func(i, j int) bool {
		if pi, pj := position(out[i]), position(out[j]); pi != pj {
			return pi < pj
		}
		return chord(out[i]) < chord(out[j])
	})
	return out
}

type rectangleRoundTripCase struct {
	name     string
	settings SettingsSnapshot
	// fields lists the SettingsSnapshot fields that legitimately differ.
	fields []string
	// notes lists the importer's skipped and unsupported notes as "kind key".
	notes []string
}

func TestRectangleExportRoundTrip(t *testing.T) {
	basic, _ := importRectangleBasic(t)
	spectacle, err := DecodeSettings(strings.NewReader(`{"version":1,"shortcutPreset":"spectacle"}`))
	require.NoError(t, err)
	cases := []rectangleRoundTripCase{
		{
			name:     "default",
			settings: DefaultSettings(),
			// The importer orders shortcuts by catalogue position, so the default
			// Left, Right, Return order becomes Left, Return, Right. Settings
			// without a changed cycle bitmask also make the importer skip it.
			// An unset footprint alpha and border export their effective values, which
			// import as set, so they differ too.
			fields: []string{"Shortcuts", "FootprintAlpha", "FootprintBorderWidth"},
			notes:  []string{"skipped defaults.selectedCycleSizes", "unsupported defaults.cycleSizesIsChanged"},
		},
		{
			name:     "rich",
			settings: decodeRectangleTestSettings(t, rectangleRichSettingsPath),
			notes:    []string{"unsupported defaults.cycleSizesIsChanged"},
		},
		{
			name:     "basic import",
			settings: basic,
			notes:    []string{"unsupported defaults.cycleSizesIsChanged"},
		},
		{
			name:     "resolved preset",
			settings: spectacle,
			// Rectangle has no shortcut preset, so only the resolved list is
			// written and the import reports the project default "go".
			fields: []string{"Shortcuts", "ShortcutPreset", "FootprintAlpha", "FootprintBorderWidth"},
			notes:  []string{"skipped defaults.selectedCycleSizes", "unsupported defaults.cycleSizesIsChanged"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, _, err := ExportRectangleConfig(tc.settings)
			require.NoError(t, err)
			got, notes, err := ImportRectangleConfig(bytes.NewReader(data))
			require.NoError(t, err)
			{
				diff := rectangleSettingsDiff(tc.settings, got)
				require.Equalf(t, tc.fields, diff, "differing fields %v, want %v", diff, tc.fields)
			}
			require.Falsef(t, containsString(tc.fields, "Shortcuts") && !reflect.DeepEqual(importerShortcutOrder(tc.settings.Shortcuts), importerShortcutOrder(got.Shortcuts)), "shortcuts differ beyond order:\n%+v\n%+v", tc.settings.Shortcuts, got.Shortcuts)

			var problems []string
			for _, note := range notes {
				if note.Kind == importNoteSkipped || note.Kind == importNoteUnsupported {
					problems = append(problems, note.Kind+" "+note.Key)
				}
			}
			sort.Strings(problems)
			want := append([]string(nil), tc.notes...)
			sort.Strings(want)
			require.Equalf(t, want, problems, "skipped or unsupported notes %v, want %v", problems, want)

			again, _, err := ExportRectangleConfig(got)
			require.NoError(t, err)
			require.True(t, bytes.Equal(data, again), "export, import, export is not byte-identical")
		})
	}
}

func containsString(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}

func TestRectangleExportRoundTripRichValues(t *testing.T) {
	settings := decodeRectangleTestSettings(t, rectangleRichSettingsPath)
	data, _, err := ExportRectangleConfig(settings)
	require.NoError(t, err)
	got, _, err := ImportRectangleConfig(bytes.NewReader(data))
	require.NoError(t, err)
	require.Falsef(t, got.SelectedCycleSizes != 5 || got.SubsequentExecutionMode != SubsequentAcrossAndResize, "cycle sizes or mode lost: %d %q", got.SelectedCycleSizes, got.SubsequentExecutionMode)
	require.Equalf(t, []string{"com.example.alpha", "com.example.beta"}, got.DisabledApps, "disabledApps=%v", got.DisabledApps)
	require.Falsef(t, got.ScreenEdgeGapBottom != -2 || got.ScreenEdgeGapRight != 6.5, "negative or fractional gaps lost: %v %v", got.ScreenEdgeGapBottom, got.ScreenEdgeGapRight)
}

func TestRectangleExportCommandParsing(t *testing.T) {
	cmd, path, help, err := parseCommand([]string{exportRectangleConfigCommand})
	require.Falsef(t, err != nil || help || cmd != exportRectangleConfigCommand || path != "", "no config: got %q %q %v %v", cmd, path, help, err)
	cmd, path, help, err = parseCommand([]string{exportRectangleConfigCommand, "--config", "settings.json"})
	require.Falsef(t, err != nil || help || cmd != exportRectangleConfigCommand || path != "settings.json", "with config: got %q %q %v %v", cmd, path, help, err)
	for _, args := range [][]string{
		{exportRectangleConfigCommand, "--config"},
		{exportRectangleConfigCommand, "--config", ""},
		{exportRectangleConfigCommand, "settings.json"},
		{exportRectangleConfigCommand, "--stdin"},
		{exportRectangleConfigCommand, "--config", "a.json", "b.json"},
		{exportRectangleConfigCommand, "--config", "a.json", "--config", "b.json"},
	} {
		{
			_, _, _, err := parseCommand(args)
			require.Errorf(t, err, "expected %v to be rejected", args)
		}
	}
	require.False(t, IsAction(exportRectangleConfigCommand), "export command must not be an action name")
	{
		_, ok := LookupAction(exportRectangleConfigCommand)
		require.False(t, ok, "export command must not resolve as an action")
	}
	require.Contains(t, usage, "export-rectangle-config [--config file.json]", "usage must list the export command")
}

func TestRectangleExportLeavesExistingCommandsUnchanged(t *testing.T) {
	for _, def := range ActionList() {
		cmd, path, help, err := parseCommand([]string{def.Name, "--config", "s.json"})
		require.Falsef(t, err != nil || help || cmd != def.Name || path != "s.json", "%s: got %q %q %v %v", def.Name, cmd, path, help, err)
	}
	cmd, _, _, err := parseCommand([]string{"actions"})
	require.Falsef(t, err != nil || cmd != "actions", "actions: %q %v", cmd, err)
}

func TestRectangleExportCommandWritesDocumentAndNotes(t *testing.T) {
	var out, errOut bytes.Buffer
	noAction := func(action string, _ SettingsSnapshot) error {
		require.FailNowf(t, "test failure", "export must not run action %q", action)
		return nil
	}
	noListen := func(context.Context, listenerConfig, *listenerReload, listenOptions, func(error)) error {
		require.FailNow(t, "export must not start the listener")
		return nil
	}
	noErr(t, execute([]string{exportRectangleConfigCommand}, &out, &errOut, noAction, noListen))
	{
		want := mustReadFile(t, rectangleExportDefaultGoldenPath)
		require.True(t, bytes.Equal(out.Bytes(), want), "stdout differs from the default golden document")
	}
	if errOut.Len() != 0 {
		require.FailNowf(t, "test failure", "default settings have no notes, stderr=%q", errOut.String())
	}

	dir := t.TempDir()
	path := dir + "/duplicate.json"
	duplicate := `{"version":1,"shortcuts":[` +
		`{"key":"Left","modifiers":["Control","Option"],"action":"left-half"},` +
		`{"key":"Right","modifiers":["Control","Option"],"action":"left-half"}]}`
	noErr(t, os.WriteFile(path, []byte(duplicate), 0o600))
	entriesBefore := dirEntryCount(t, dir)
	out.Reset()
	errOut.Reset()
	noErr(t, execute([]string{exportRectangleConfigCommand, "--config", path}, &out, &errOut, noAction, noListen))
	lines := strings.Split(strings.TrimSuffix(errOut.String(), "\n"), "\n")
	if !contains(lines, `warning: shortcuts.leftHalf: action "left-half" is bound to more than one shortcut; the first binding is exported`) {
		require.FailNowf(t, "test failure", "stderr missing duplicate warning:\n%s", errOut.String())
	}
	if !strings.Contains(out.String(), `"keyCode": 123`) {
		require.FailNowf(t, "test failure", "stdout must hold the document:\n%s", out.String())
	}
	require.Equal(t, entriesBefore, dirEntryCount(t, dir), "export must not create files")

	{
		err := execute([]string{exportRectangleConfigCommand, dir + "/missing.json"}, io.Discard, io.Discard, noAction, noListen)
		require.Error(t, err, "missing config must fail")
	}
	invalid := dir + "/invalid.json"
	noErr(t, os.WriteFile(invalid, []byte(`{"version":1,"selectedCycleSizes":99}`), 0o600))
	out.Reset()
	{
		err := execute([]string{exportRectangleConfigCommand, "--config", invalid}, &out, io.Discard, noAction, noListen)
		require.Error(t, err, "invalid config must fail")
	}
	require.Equal(t, 0, out.Len(), "a failed export must print nothing to stdout")
}

func dirEntryCount(t *testing.T, dir string) int {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	return len(entries)
}

func TestRectangleExportSnapping(t *testing.T) {
	s := DefaultSettings()
	s.WindowSnapping = false
	s.SnapEdgeMarginBottom = 4.5
	s.CornerSnapAreaSize = 30
	s.SnapBeforeReachingEdges = 2.5
	s.IgnoredSnapAreas = int(snaparea.OptTop | snaparea.OptBottom)
	s.SixthsSnapArea = true
	s.SnapModifiers = 0x60000
	s.UnsnapRestoreFromSizeChange = false
	s.IgnoreDragSnapToo = false
	defaults := exportedRectangleDefaults(t, s)
	want := map[string]string{
		"windowSnapping":              `{"int":2}`,
		"snapEdgeMarginBottom":        `{"float":4.5}`,
		"cornerSnapAreaSize":          `{"float":30}`,
		"snapBeforeReachingEdges":     `{"double":2.5}`,
		"ignoredSnapAreas":            `{"int":3}`,
		"sixthsSnapArea":              `{"int":1}`,
		"snapModifiers":               `{"int":393216}`,
		"unsnapRestore":               `{"int":1}`,
		"unsnapRestoreFromSizeChange": `{"int":2}`,
		"ignoreDragSnapToo":           `{"int":2}`,
	}
	for key, wantJSON := range want {
		{
			got := string(encodeRectangleTestMember(t, defaults[key]))
			assert.JSONEqf(t, wantJSON, got, "%s = %s, want %s", key, got, wantJSON)
		}
	}
}

func TestRectangleExportSnappingRoundTrip(t *testing.T) {
	settings := DefaultSettings()
	settings.WindowSnapping = false
	settings.SnapEdgeMarginTop = 0
	settings.SnapEdgeMarginBottom = 7.5
	settings.SnapEdgeMarginLeft = 12
	settings.SnapEdgeMarginRight = 3
	settings.CornerSnapAreaSize = 40
	settings.ShortEdgeSnapAreaSize = 0
	settings.SnapBeforeReachingEdges = 9
	settings.IgnoredSnapAreas = int(snaparea.OptTop | snaparea.OptBottomLeftShort)
	settings.SixthsSnapArea = true
	settings.SnapModifiers = 0x60000
	settings.UnsnapRestore = false
	settings.UnsnapRestoreFromSizeChange = false
	settings.IgnoreDragSnapToo = false
	data, _, err := ExportRectangleConfig(settings)
	require.NoError(t, err)
	got, _, err := ImportRectangleConfig(bytes.NewReader(data))
	require.NoError(t, err)
	if !reflect.DeepEqual(snapFieldsOf(got), snapFieldsOf(mustValidated(t, settings))) {
		require.FailNowf(t, "test failure", "snapping round trip = %+v; want %+v", snapFieldsOf(got), snapFieldsOf(settings))
	}
}

// snapFields holds the snapping settings for comparison.
type snapFields struct {
	WindowSnapping, SixthsSnapArea, UnsnapRestore, UnsnapRestoreFromSizeChange, IgnoreDragSnapToo bool
	SnapEdgeMarginTop, SnapEdgeMarginBottom, SnapEdgeMarginLeft, SnapEdgeMarginRight              float64
	CornerSnapAreaSize, ShortEdgeSnapAreaSize, SnapBeforeReachingEdges                            float64
	IgnoredSnapAreas, SnapModifiers                                                               int
}

func snapFieldsOf(s SettingsSnapshot) snapFields {
	return snapFields{
		WindowSnapping: s.WindowSnapping, SixthsSnapArea: s.SixthsSnapArea, UnsnapRestore: s.UnsnapRestore,
		UnsnapRestoreFromSizeChange: s.UnsnapRestoreFromSizeChange, IgnoreDragSnapToo: s.IgnoreDragSnapToo,
		SnapEdgeMarginTop: s.SnapEdgeMarginTop, SnapEdgeMarginBottom: s.SnapEdgeMarginBottom,
		SnapEdgeMarginLeft: s.SnapEdgeMarginLeft, SnapEdgeMarginRight: s.SnapEdgeMarginRight,
		CornerSnapAreaSize: s.CornerSnapAreaSize, ShortEdgeSnapAreaSize: s.ShortEdgeSnapAreaSize,
		SnapBeforeReachingEdges: s.SnapBeforeReachingEdges, IgnoredSnapAreas: s.IgnoredSnapAreas,
		SnapModifiers: s.SnapModifiers,
	}
}

func TestRectangleExportFootprint(t *testing.T) {
	s := DefaultSettings()
	s.FootprintAlpha = footprintFloat(0.25)
	s.FootprintBorderWidth = footprintFloat(4.5)
	s.FootprintColor = &footprintColor{Red: 0.1, Green: 0.5, Blue: 0.9, Alpha: 0.4}
	s.FootprintFade = false
	s.FootprintBlur = true
	s.BlurAppearance = blurAppearanceDark
	defaults := exportedRectangleDefaults(t, s)
	want := map[string]string{
		"footprintAlpha":       `{"double":0.25}`,
		"footprintBorderWidth": `{"float":4.5}`,
		"footprintColor":       `{"string":"{\"red\":0.1,\"green\":0.5,\"blue\":0.9,\"alpha\":0.4}"}`,
		"footprintFade":        `{"int":2}`,
		"footprintBlur":        `{"bool":true}`,
		"blurAppearance":       `{"int":2}`,
	}
	for key, wantJSON := range want {
		{
			got := string(encodeRectangleTestMember(t, defaults[key]))
			assert.JSONEqf(t, wantJSON, got, "%s = %s, want %s", key, got, wantJSON)
		}
	}

	// An unset color is the empty object, as upstream encodes an unset string.
	{
		got, ok := exportedRectangleDefaults(t, DefaultSettings())["footprintColor"]
		require.Falsef(t, !ok || string(got["string"]) != "" || len(got) != 0, "unset footprintColor = %v; want {}", got)
	}
}

// TestRectangleExportFootprintUnsetUsesEffectiveValues checks that an unset
// alpha and border are exported as upstream's effective values, which depend on
// footprintBlur: 0.3 and 2 without blur, and 0 and 1 with it.
func TestRectangleExportFootprintUnsetUsesEffectiveValues(t *testing.T) {
	cases := []struct {
		name   string
		blur   bool
		alpha  string
		border string
	}{
		{"without blur", false, `{"double":0.3}`, `{"float":2}`},
		{"with blur", true, `{"double":0}`, `{"float":1}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := DefaultSettings()
			s.FootprintBlur = c.blur
			defaults := exportedRectangleDefaults(t, s)
			{
				got := string(encodeRectangleTestMember(t, defaults["footprintAlpha"]))
				assert.Equalf(t, c.alpha, got, "%s: footprintAlpha = %s, want %s", c.name, got, c.alpha)
			}
			{
				got := string(encodeRectangleTestMember(t, defaults["footprintBorderWidth"]))
				assert.Equalf(t, c.border, got, "%s: footprintBorderWidth = %s, want %s", c.name, got, c.border)
			}
		})
	}
}

func TestRectangleExportFootprintRoundTrip(t *testing.T) {
	for _, color := range []*footprintColor{nil, {Red: 0.1, Green: 0.5, Blue: 0.9, Alpha: 1}} {
		settings := DefaultSettings()
		settings.FootprintAlpha = footprintFloat(0.6)
		settings.FootprintBorderWidth = footprintFloat(0)
		settings.FootprintColor = color
		settings.FootprintFade = false
		settings.FootprintBlur = true
		settings.BlurAppearance = blurAppearanceLight
		data, _, err := ExportRectangleConfig(settings)
		require.NoError(t, err)
		got, _, err := ImportRectangleConfig(bytes.NewReader(data))
		require.NoError(t, err)
		require.Falsef(t, got.FootprintAlpha == nil || *got.FootprintAlpha != 0.6 || got.FootprintBorderWidth == nil || *got.FootprintBorderWidth != 0 ||
			!reflect.DeepEqual(got.FootprintColor, color), "footprint round trip = alpha %v border %v color %+v; want alpha 0.6 border 0 color %+v", got.FootprintAlpha, got.FootprintBorderWidth, got.FootprintColor, color)
		require.Falsef(t, got.FootprintFade || !got.FootprintBlur || got.BlurAppearance != blurAppearanceLight, "blur round trip = fade %v blur %v appearance %v", got.FootprintFade, got.FootprintBlur, got.BlurAppearance)
	}
}

func TestRectangleExportFullIgnoreAndHapticKeys(t *testing.T) {
	s := DefaultSettings()
	s.FullIgnoreBundleIDs = []string{"com.zeta", "com.alpha"}
	s.ObtainWindowOnClick = false
	s.HapticFeedbackOnSnap = true
	defaults := exportedRectangleDefaults(t, s)
	// The list keeps its order, unlike disabledApps, which Rectangle stores sorted.
	want := map[string]string{
		"fullIgnoreBundleIds":  `{"string":"[\"com.zeta\",\"com.alpha\"]"}`,
		"obtainWindowOnClick":  `{"int":2}`,
		"hapticFeedbackOnSnap": `{"int":1}`,
	}
	for key, wantJSON := range want {
		{
			got := string(encodeRectangleTestMember(t, defaults[key]))
			assert.JSONEqf(t, wantJSON, got, "%s = %s, want %s", key, got, wantJSON)
		}
	}

	s.FullIgnoreBundleIDs = []string{}
	defaults = exportedRectangleDefaults(t, s)
	{
		got := string(encodeRectangleTestMember(t, defaults["fullIgnoreBundleIds"]))
		assert.JSONEqf(t, `{"string":"[]"}`, got, "empty fullIgnoreBundleIds = %s, want an empty array string", got)
	}
}

// TestRectangleExportTodoAndStackBadgeShortcuts checks that the Todo and stack
// badge shortcuts are exported beside the actions, as upstream does for
// TodoManager.defaultsKeys and StackBadgeManager.defaultsKeys, and that they
// import back.
func TestRectangleExportTodoAndStackBadgeShortcuts(t *testing.T) {
	s := DefaultSettings()
	s.StackBadgeToggleShortcut = &Shortcut{Key: "S", Modifiers: []string{"Control", "Option", "Shift"}}
	s.TodoReflowShortcut = nil
	doc, _ := exportRectangleTestDoc(t, s)
	var shortcuts map[string]rectangleExportedShortcut
	noErr(t, json.Unmarshal(doc["shortcuts"], &shortcuts))
	{
		got, want := shortcuts["toggleTodo"], (rectangleExportedShortcut{KeyCode: 11, ModifierFlags: 786432})
		assert.Equalf(t, want, got, "toggleTodo = %+v; want %+v", got, want)
	}
	{
		got, want := shortcuts["toggleStackBadge"], (rectangleExportedShortcut{KeyCode: 1, ModifierFlags: 786432 | 131072})
		assert.Equalf(t, want, got, "toggleStackBadge = %+v; want %+v", got, want)
	}
	{
		_, ok := shortcuts["reflowTodo"]
		assert.False(t, ok, "unbound reflowTodo was exported")
	}
	data, _, err := ExportRectangleConfig(s)
	require.NoError(t, err)
	got, _, err := ImportRectangleConfig(bytes.NewReader(data))
	require.NoError(t, err)
	assert.Falsef(t, !reflect.DeepEqual(got.TodoToggleShortcut, s.TodoToggleShortcut) || !reflect.DeepEqual(got.StackBadgeToggleShortcut, s.StackBadgeToggleShortcut), "round trip: toggleTodo %+v, toggleStackBadge %+v", got.TodoToggleShortcut, got.StackBadgeToggleShortcut)
	// An absent reflowTodo imports as the default, as in Rectangle where an unbound
	// key is registered again at its default.
	assert.Equalf(t, DefaultSettings().TodoReflowShortcut, got.TodoReflowShortcut, "reflowTodo = %+v; want the default", got.TodoReflowShortcut)
}
