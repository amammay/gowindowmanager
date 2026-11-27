package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// updateRectangleGolden rewrites testdata/rectangle_config_basic.golden.json from
// the importer output. Run `go test -run TestRectangleImportGolden -update` and
// review the diff by hand; the notes in the test are not regenerated.
var updateRectangleGolden = flag.Bool("update", false, "rewrite the Rectangle import golden file")

const rectangleGoldenPath = "testdata/rectangle_config_basic.golden.json"
const rectangleBasicPath = "testdata/rectangle_config_basic.json"

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func importRectangleBasic(t *testing.T) (SettingsSnapshot, []ImportNote) {
	t.Helper()
	f, err := os.Open(rectangleBasicPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	settings, notes, err := ImportRectangleConfig(f)
	if err != nil {
		t.Fatal(err)
	}
	return settings, notes
}

// rectangleExport wraps shortcut and default members in a Rectangle export.
func rectangleExport(shortcuts, defaults string) string {
	return fmt.Sprintf(`{"bundleId":"com.knollsoft.Rectangle","version":"95","shortcuts":{%s},"defaults":{%s}}`, shortcuts, defaults)
}

func importRectangleString(t *testing.T, input string) (SettingsSnapshot, []ImportNote) {
	t.Helper()
	settings, notes, err := ImportRectangleConfig(strings.NewReader(input))
	if err != nil {
		t.Fatalf("import failed: %v", err)
	}
	return settings, notes
}

func findRectangleNote(notes []ImportNote, kind, key string) (ImportNote, bool) {
	for _, note := range notes {
		if note.Kind == kind && note.Key == key {
			return note, true
		}
	}
	return ImportNote{}, false
}

func sortRectangleNotes(notes []ImportNote) []ImportNote {
	out := append([]ImportNote(nil), notes...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		if a.Key != b.Key {
			return a.Key < b.Key
		}
		return a.Message < b.Message
	})
	return out
}

func TestRectangleImportGolden(t *testing.T) {
	settings, notes := importRectangleBasic(t)
	encoded, err := EncodeSettings(settings)
	if err != nil {
		t.Fatal(err)
	}
	if *updateRectangleGolden {
		if err := os.WriteFile(rectangleGoldenPath, encoded, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if want := mustReadFile(t, rectangleGoldenPath); !bytes.Equal(encoded, want) {
		t.Fatalf("encoded settings differ from %s\n--- got ---\n%s", rectangleGoldenPath, encoded)
	}

	wantNotes := []ImportNote{
		{importNoteImported, "defaults.almostMaximizeHeight", "imported as 0"},
		{importNoteImported, "defaults.almostMaximizeWidth", "imported as 0.9"},
		{importNoteImported, "defaults.applyGapsToMaximizeHeight", "imported as false"},
		{importNoteImported, "defaults.autoMaximize", "imported as true"},
		{importNoteImported, "defaults.centerAcrossDisplays", "imported as true"},
		{importNoteImported, "defaults.centeredDirectionalMove", "imported as false"},
		{importNoteImported, "defaults.cornerCycleExpansionAxis", "imported as 1"},
		{importNoteImported, "defaults.disabledApps", `imported as ["com.example.app"]`},
		{importNoteImported, "defaults.gapSize", "imported as 10"},
		{importNoteImported, "defaults.ignoreMenuBar", "imported as true"},
		{importNoteImported, "defaults.launchOnLogin", "imported as true"},
		{importNoteImported, "defaults.landscapeSnapAreas", `imported as {"bottom":{},"left":{"compound":"left-top-bottom-half"},"top":{"action":"maximize"}}`},
		{importNoteImported, "defaults.minimumWindowHeight", "imported as 0.2"},
		{importNoteImported, "defaults.minimumWindowWidth", "imported as 0.3"},
		{importNoteImported, "defaults.moveFixedSizeToEdge", "imported as 3"},
		{importNoteImported, "defaults.screenEdgeGapTop", "imported as 4"},
		{importNoteImported, "defaults.screenEdgeGapTopNotch", "imported as 6"},
		{importNoteImported, "defaults.screensOrderedByX", "imported as 3"},
		{importNoteImported, "defaults.selectedCycleSizes", "imported as 3"},
		{importNoteImported, "defaults.sizeOffset", "imported as 30"},
		{importNoteImported, "defaults.skipGapTopEdge", "imported as false"},
		{importNoteImported, "defaults.specifiedHeight", "imported as 1050"},
		{importNoteImported, "defaults.specifiedWidth", "imported as 1680"},
		{importNoteImported, "defaults.subsequentExecutionMode", `imported as "across-monitor"`},
		{importNoteImported, "defaults.traverseSingleScreen", "imported as true"},
		{importNoteImported, "defaults.widthStepSize", "imported as 30"},
		{importNoteImported, "shortcuts.Control+Option+C", "imported as center"},
		{importNoteImported, "shortcuts.Control+Option+Command+Left", "imported as previous-display"},
		{importNoteImported, "shortcuts.Control+Option+Command+Right", "imported as next-display"},
		{importNoteImported, "shortcuts.Control+Option+Command+T", "imported as tile-all"},
		{importNoteImported, "shortcuts.Control+Option+D", "imported as first-third"},
		{importNoteImported, "shortcuts.Control+Option+Delete", "imported as restore"},
		{importNoteImported, "shortcuts.Control+Option+Down", "imported as bottom-half"},
		{importNoteImported, "shortcuts.Control+Option+E", "imported as center-two-thirds, first-two-thirds"},
		{importNoteImported, "shortcuts.Control+Option+Equal", "imported as larger"},
		{importNoteImported, "shortcuts.Control+Option+G", "imported as last-third"},
		{importNoteImported, "shortcuts.Control+Option+Left", "imported as left-half"},
		{importNoteImported, "shortcuts.Control+Option+Minus", "imported as smaller"},
		{importNoteImported, "shortcuts.Control+Option+Return", "imported as maximize"},
		{importNoteImported, "shortcuts.Control+Option+Right", "imported as right-half"},
		{importNoteImported, "shortcuts.Control+Option+Up", "imported as top-half"},
		{importNoteUnsupported, "defaults.alternateDefaultShortcuts", rectangleNotImportedKeys["alternateDefaultShortcuts"]},
		{importNoteUnsupported, "defaults.cycleSizesIsChanged", rectangleNotImportedKeys["cycleSizesIsChanged"]},
		{importNoteImported, "defaults.footprintAlpha", "imported as 0.5"},
		{importNoteImported, "defaults.footprintBorderWidth", "imported as 3"},
		{importNoteImported, "defaults.footprintColor", `imported as {"red":0.2,"green":0.4,"blue":0.6,"alpha":1}`},
		{importNoteImported, "defaults.hideMenubarIcon", "imported as false"},
		{importNoteUnsupported, "defaults.installVersion", "no equivalent in this project"},
		{importNoteUnsupported, "defaults.lastVersion", "no equivalent in this project"},
		{importNoteImported, "defaults.tileColumnsMaxWindows", "imported as 4"},
		{importNoteImported, "defaults.tileRowsMaxWindows", "imported as 2"},
		{importNoteImported, "shortcuts.Control+Option+Command+C", "imported as tile-columns"},
		{importNoteImported, "shortcuts.Control+Option+Command+R", "imported as tile-rows"},
		{importNoteImported, "defaults.todoMode", "imported as false"},
		{importNoteWarning, "shortcuts.Control+Option+E", "shares one key combination with several actions; they are imported as one action cycle in this project's catalogue order"},
		{importNoteWarning, "shortcuts.lastThird", "ignored modifier flag bits 0x800000; this project supports only Shift, Control, Option and Command"},
	}
	if got, want := sortRectangleNotes(notes), sortRectangleNotes(wantNotes); !reflect.DeepEqual(got, want) {
		t.Fatalf("notes differ\ngot:  %#v\nwant: %#v", got, want)
	}
	if !reflect.DeepEqual(notes, sortRectangleNotes(notes)) {
		t.Fatal("notes are not in Kind, Key order")
	}
}

func TestRectangleImportGoldenValues(t *testing.T) {
	settings, _ := importRectangleBasic(t)
	if settings.SubsequentExecutionMode != SubsequentAcrossMonitor {
		t.Fatalf("subsequentExecutionMode=%q", settings.SubsequentExecutionMode)
	}
	if !reflect.DeepEqual(settings.DisabledApps, []string{"com.example.app"}) {
		t.Fatalf("disabledApps=%v", settings.DisabledApps)
	}
	if settings.SelectedCycleSizes != 3 {
		t.Fatalf("selectedCycleSizes=%d", settings.SelectedCycleSizes)
	}
	if settings.CenteredDirectionalMove {
		t.Fatal("centeredDirectionalMove int 2 must import as false")
	}
	if !settings.ApplyGapsToMaximize {
		t.Fatal("applyGapsToMaximize int 0 must keep this project's default (true)")
	}
	if settings.ApplyGapsToMaximizeHeight {
		t.Fatal("applyGapsToMaximizeHeight int 2 must import as false")
	}
	if settings.MinimumWindowWidth != 0.3 || settings.MinimumWindowHeight != 0.2 {
		t.Fatalf("minimum window fractions %v %v", settings.MinimumWindowWidth, settings.MinimumWindowHeight)
	}
	if len(settings.Shortcuts) != 17 {
		t.Fatalf("got %d shortcuts, want 17", len(settings.Shortcuts))
	}
	var cycle Shortcut
	for _, s := range settings.Shortcuts {
		if s.Key == "E" {
			cycle = s
		}
	}
	if !reflect.DeepEqual(cycle.Actions, []string{"center-two-thirds", "first-two-thirds"}) || cycle.Action != "" {
		t.Fatalf("shared chord = %+v", cycle)
	}
}

func TestRectangleImportErrorsReturnZeroResult(t *testing.T) {
	oversized := `{"bundleId":"` + strings.Repeat("x", rectangleImportMaxBytes) + `"}`
	cases := map[string]string{
		"malformed JSON":     `{"shortcuts":`,
		"trailing value":     `{} {}`,
		"top-level array":    `[]`,
		"top-level null":     `null`,
		"shortcuts array":    `{"shortcuts":[]}`,
		"shortcuts null":     `{"shortcuts":null}`,
		"defaults array":     `{"defaults":[]}`,
		"defaults null":      `{"defaults":null}`,
		"input over one MiB": oversized,
		"empty input":        ``,
	}
	for name, input := range cases {
		t.Run(name, func(t *testing.T) {
			settings, notes, err := ImportRectangleConfig(strings.NewReader(input))
			if err == nil {
				t.Fatal("expected error")
			}
			if !reflect.DeepEqual(settings, SettingsSnapshot{}) || notes != nil {
				t.Fatalf("error must return zero snapshot and nil notes, got %+v %v", settings, notes)
			}
		})
	}
}

func TestRectangleImportAcceptsExactlyOneMiB(t *testing.T) {
	base := `{"bundleId":"com.knollsoft.Rectangle","shortcuts":{},"defaults":{}}`
	padded := base + strings.Repeat(" ", rectangleImportMaxBytes-len(base))
	if len(padded) != rectangleImportMaxBytes {
		t.Fatalf("fixture is %d bytes", len(padded))
	}
	if _, _, err := ImportRectangleConfig(strings.NewReader(padded)); err != nil {
		t.Fatalf("1 MiB input rejected: %v", err)
	}
}

func TestRectangleImportWarnsOnOtherBundleAndMissingShortcuts(t *testing.T) {
	settings, notes, err := ImportRectangleConfig(strings.NewReader(`{"bundleId":"com.example.Other","shortcuts":{},"defaults":{}}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := findRectangleNote(notes, importNoteWarning, "bundleId"); !ok {
		t.Fatalf("missing bundleId warning: %+v", notes)
	}
	if _, ok := findRectangleNote(notes, importNoteWarning, "shortcuts"); !ok {
		t.Fatalf("missing no-shortcuts warning: %+v", notes)
	}
	if !reflect.DeepEqual(settings.Shortcuts, DefaultSettings().Shortcuts) {
		t.Fatalf("project default shortcuts must apply, got %+v", settings.Shortcuts)
	}
}

func TestRectangleImportModifierFlags(t *testing.T) {
	cases := []struct {
		name  string
		flags uint64
		want  []string
		warn  bool
	}{
		{"shift", 1 << 17, []string{"Shift"}, false},
		{"control", 1 << 18, []string{"Control"}, false},
		{"option", 1 << 19, []string{"Option"}, false},
		{"command", 1 << 20, []string{"Command"}, false},
		{"all four in project order", 1<<17 | 1<<18 | 1<<19 | 1<<20, []string{"Control", "Option", "Shift", "Command"}, false},
		{"shift and command", 1<<17 | 1<<20, []string{"Shift", "Command"}, false},
		{"caps lock bit ignored", 1<<18 | 1<<16, []string{"Control"}, true},
		{"function bit ignored", 1<<18 | 1<<19 | 1<<23, []string{"Control", "Option"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			input := rectangleExport(fmt.Sprintf(`"leftHalf":{"keyCode":123,"modifierFlags":%d}`, tc.flags), "")
			settings, notes := importRectangleString(t, input)
			if len(settings.Shortcuts) != 1 || !reflect.DeepEqual(settings.Shortcuts[0].Modifiers, tc.want) {
				t.Fatalf("shortcuts=%+v", settings.Shortcuts)
			}
			if settings.Shortcuts[0].Key != "Left" || settings.Shortcuts[0].Action != "left-half" {
				t.Fatalf("shortcut=%+v", settings.Shortcuts[0])
			}
			_, warned := findRectangleNote(notes, importNoteWarning, "shortcuts.leftHalf")
			if warned != tc.warn {
				t.Fatalf("warning=%v notes=%+v", warned, notes)
			}
		})
	}
}

func TestRectangleImportSkipsUnusableShortcuts(t *testing.T) {
	cases := []struct {
		name     string
		shortcut string
	}{
		{"no modifiers", `"leftHalf":{"keyCode":123,"modifierFlags":0}`},
		{"only unknown modifier bits", `"leftHalf":{"keyCode":123,"modifierFlags":8388608}`},
		{"unknown keycode", `"leftHalf":{"keyCode":200,"modifierFlags":786432}`},
		{"keycode above UInt16", `"leftHalf":{"keyCode":70000,"modifierFlags":786432}`},
		{"missing keyCode", `"leftHalf":{"modifierFlags":786432}`},
		{"non-object value", `"leftHalf":"left"`},
		{"fractional keyCode", `"leftHalf":{"keyCode":123.5,"modifierFlags":786432}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			settings, notes := importRectangleString(t, rectangleExport(tc.shortcut, ""))
			if _, ok := findRectangleNote(notes, importNoteSkipped, "shortcuts.leftHalf"); !ok {
				t.Fatalf("expected skipped note, got %+v", notes)
			}
			if !reflect.DeepEqual(settings.Shortcuts, DefaultSettings().Shortcuts) {
				t.Fatalf("skipped shortcut must not appear: %+v", settings.Shortcuts)
			}
		})
	}
}

func TestRectangleImportUnboundAndUnsupportedShortcuts(t *testing.T) {
	settings, notes := importRectangleString(t, rectangleExport(
		`"almostMaximize":{"keyCode":-1,"modifierFlags":0},"noSuchUpstreamAction":{"keyCode":-1,"modifierFlags":786432}`, ""))
	if _, ok := findRectangleNote(notes, importNoteUnsupported, "shortcuts.noSuchUpstreamAction"); !ok {
		t.Fatalf("unmatched action must be unsupported: %+v", notes)
	}
	for _, note := range notes {
		if strings.HasPrefix(note.Key, "shortcuts.almostMaximize") {
			t.Fatalf("unbound action must add no note, got %+v", notes)
		}
	}
	if _, ok := findRectangleNote(notes, importNoteWarning, "shortcuts"); !ok {
		t.Fatalf("expected no-shortcuts warning: %+v", notes)
	}
	if !reflect.DeepEqual(settings.Shortcuts, DefaultSettings().Shortcuts) {
		t.Fatal("no surviving shortcut must keep project defaults")
	}
}

func TestRectangleImportRestoreIsAccepted(t *testing.T) {
	settings, _ := importRectangleString(t, rectangleExport(`"restore":{"keyCode":51,"modifierFlags":786432}`, ""))
	if len(settings.Shortcuts) != 1 || settings.Shortcuts[0].Action != "restore" {
		t.Fatalf("restore not imported: %+v", settings.Shortcuts)
	}
}

func TestRectangleImportSharedChordDropsMultiWindowAction(t *testing.T) {
	settings, notes := importRectangleString(t, rectangleExport(
		`"leftHalf":{"keyCode":123,"modifierFlags":786432},"tileActiveApp":{"keyCode":123,"modifierFlags":786432}`, ""))
	if len(settings.Shortcuts) != 1 || settings.Shortcuts[0].Action != "left-half" || len(settings.Shortcuts[0].Actions) != 0 {
		t.Fatalf("shortcuts=%+v", settings.Shortcuts)
	}
	if _, ok := findRectangleNote(notes, importNoteSkipped, "shortcuts.tileActiveApp"); !ok {
		t.Fatalf("expected skipped multi-window note: %+v", notes)
	}
}

func TestRectangleImportCapsShortcutsAtValidatorLimit(t *testing.T) {
	codes := make([]uint32, 0, len(carbonKeyNames))
	for code := range carbonKeyNames {
		codes = append(codes, code)
	}
	sort.Slice(codes, func(i, j int) bool { return codes[i] < codes[j] })
	var entries []string
	for _, def := range ActionList() {
		if def.kind == kindMultiWindow {
			continue
		}
		if len(entries) == rectangleMaxShortcuts+1 {
			break
		}
		entries = append(entries, fmt.Sprintf(`%q:{"keyCode":%d,"modifierFlags":786432}`, rectangleUpstreamName(def.Name), codes[len(entries)]))
	}
	settings, notes := importRectangleString(t, rectangleExport(strings.Join(entries, ","), ""))
	if len(settings.Shortcuts) != rectangleMaxShortcuts {
		t.Fatalf("got %d shortcuts", len(settings.Shortcuts))
	}
	skipped := 0
	for _, note := range notes {
		if note.Kind == importNoteSkipped && strings.Contains(note.Message, "at most 32") {
			skipped++
		}
	}
	if skipped != 1 {
		t.Fatalf("expected one overflow note, got %+v", notes)
	}
}

func TestRectangleImportSubsequentExecutionModes(t *testing.T) {
	want := map[int]SubsequentExecutionMode{
		0: SubsequentResize,
		1: SubsequentAcrossMonitor,
		2: SubsequentNone,
		3: SubsequentAcrossAndResize,
		4: SubsequentCycleMonitor,
		5: SubsequentResizeAndCycleQuadrants,
		6: SubsequentSwitchSides,
	}
	for n, mode := range want {
		settings, notes := importRectangleString(t, rectangleExport("", fmt.Sprintf(`"subsequentExecutionMode":{"int":%d}`, n)))
		if settings.SubsequentExecutionMode != mode {
			t.Fatalf("int %d imported as %q, want %q", n, settings.SubsequentExecutionMode, mode)
		}
		if _, ok := findRectangleNote(notes, importNoteImported, "defaults.subsequentExecutionMode"); !ok {
			t.Fatalf("int %d: missing imported note: %+v", n, notes)
		}
	}

	settings, notes := importRectangleString(t, rectangleExport("", `"subsequentExecutionMode":{"int":7}`))
	if _, ok := findRectangleNote(notes, importNoteSkipped, "defaults.subsequentExecutionMode"); !ok {
		t.Fatalf("unknown mode must be skipped: %+v", notes)
	}
	if settings.SubsequentExecutionMode != SubsequentNone {
		t.Fatalf("skipped mode must keep project default, got %q", settings.SubsequentExecutionMode)
	}
}

func TestRectangleImportAbsentSubsequentModeUsesUpstreamDefault(t *testing.T) {
	settings, notes := importRectangleString(t, rectangleExport("", ""))
	if settings.SubsequentExecutionMode != SubsequentResize {
		t.Fatalf("absent mode imported as %q, want resize", settings.SubsequentExecutionMode)
	}
	note, ok := findRectangleNote(notes, importNoteWarning, "defaults.subsequentExecutionMode")
	if !ok || !strings.Contains(note.Message, "resize") {
		t.Fatalf("expected resize warning, got %+v", notes)
	}
}

func TestRectangleImportSelectedCycleSizesRequiresChangedFlag(t *testing.T) {
	defaultBits := DefaultSettings().SelectedCycleSizes
	cases := []struct {
		name     string
		defaults string
		want     int
		note     string
		kind     string
	}{
		{"changed true imports bitmask", `"cycleSizesIsChanged":{"bool":true},"selectedCycleSizes":{"int":5}`, 5, "", importNoteImported},
		{"changed true and zero disables repeats", `"cycleSizesIsChanged":{"bool":true},"selectedCycleSizes":{"int":0}`, 0, "", importNoteImported},
		{"changed absent ignores bitmask", `"selectedCycleSizes":{"int":5}`, defaultBits, "defaults.selectedCycleSizes", importNoteSkipped},
		{"changed false ignores bitmask", `"cycleSizesIsChanged":{"bool":false},"selectedCycleSizes":{"int":5}`, defaultBits, "defaults.selectedCycleSizes", importNoteSkipped},
		{"changed true without bitmask warns", `"cycleSizesIsChanged":{"bool":true}`, defaultBits, "defaults.selectedCycleSizes", importNoteWarning},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			settings, notes := importRectangleString(t, rectangleExport("", tc.defaults))
			if settings.SelectedCycleSizes != tc.want {
				t.Fatalf("selectedCycleSizes=%d, want %d", settings.SelectedCycleSizes, tc.want)
			}
			if tc.note != "" {
				if _, ok := findRectangleNote(notes, tc.kind, tc.note); !ok {
					t.Fatalf("expected %s note for %s: %+v", tc.kind, tc.note, notes)
				}
			}
		})
	}
}

func TestRectangleImportDisabledApps(t *testing.T) {
	cases := []struct {
		name    string
		value   string
		want    []string
		skipped bool
	}{
		{"valid list", `"disabledApps":{"string":"[\"com.a\",\"com.b\"]"}`, []string{"com.a", "com.b"}, false},
		{"empty list", `"disabledApps":{"string":"[]"}`, []string{}, false},
		{"malformed inner JSON", `"disabledApps":{"string":"[\"com.a\""}`, nil, true},
		{"inner null", `"disabledApps":{"string":"null"}`, nil, true},
		{"inner non-string entry", `"disabledApps":{"string":"[1]"}`, nil, true},
		{"empty bundle identifier", `"disabledApps":{"string":"[\"\"]"}`, nil, true},
		{"duplicate bundle identifier", `"disabledApps":{"string":"[\"com.a\",\"com.a\"]"}`, nil, true},
		{"wrong member", `"disabledApps":{"int":1}`, nil, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			settings, notes := importRectangleString(t, rectangleExport("", tc.value))
			if tc.skipped {
				if _, ok := findRectangleNote(notes, importNoteSkipped, "defaults.disabledApps"); !ok {
					t.Fatalf("expected skipped note: %+v", notes)
				}
				if len(settings.DisabledApps) != 0 {
					t.Fatalf("skipped disabledApps must keep default, got %v", settings.DisabledApps)
				}
				return
			}
			if !reflect.DeepEqual(settings.DisabledApps, tc.want) {
				t.Fatalf("disabledApps=%#v, want %#v", settings.DisabledApps, tc.want)
			}
		})
	}
}

func TestRectangleImportSkipsInvalidValuesAndKeepsTheRest(t *testing.T) {
	settings, notes := importRectangleString(t, rectangleExport("", `
		"screensOrderedByX":{"int":9},
		"cornerCycleExpansionAxis":{"int":5},
		"gapSize":{"float":10},
		"skipGapTopEdge":{"int":1},
		"centerHalfCycles":{"int":3},
		"sizeOffset":{"int":30},
		"specifiedWidth":"1680",
		"minimumWindowWidth":{"float":0.4},
		"minimumWindowHeight":{"double":"x"}`))
	for _, key := range []string{"screensOrderedByX", "cornerCycleExpansionAxis", "skipGapTopEdge", "centerHalfCycles", "sizeOffset", "specifiedWidth", "minimumWindowHeight"} {
		if _, ok := findRectangleNote(notes, importNoteSkipped, "defaults."+key); !ok {
			t.Fatalf("%s: expected skipped note, got %+v", key, notes)
		}
	}
	if settings.GapSize != 10 {
		t.Fatalf("valid gapSize must still import, got %v", settings.GapSize)
	}
	if settings.ScreensOrderedByX != DefaultSettings().ScreensOrderedByX {
		t.Fatal("rejected screensOrderedByX must keep default")
	}
	if settings.MinimumWindowWidth != 0.4 {
		t.Fatalf("double with float fallback must import, got %v", settings.MinimumWindowWidth)
	}
	if settings.MinimumWindowHeight != DefaultSettings().MinimumWindowHeight {
		t.Fatal("malformed double must keep default")
	}
}

func TestRectangleImportAlternateDefaultShortcutsIsUnsupported(t *testing.T) {
	_, notes := importRectangleString(t, rectangleExport("", `"alternateDefaultShortcuts":{"bool":true}`))
	if _, ok := findRectangleNote(notes, importNoteUnsupported, "defaults.alternateDefaultShortcuts"); !ok {
		t.Fatalf("alternateDefaultShortcuts must be unsupported: %+v", notes)
	}
}

func TestRectangleImportDeterministic(t *testing.T) {
	first, firstNotes := importRectangleBasic(t)
	second, secondNotes := importRectangleBasic(t)
	if !reflect.DeepEqual(first, second) || !reflect.DeepEqual(firstNotes, secondNotes) {
		t.Fatal("repeated import differs")
	}

	// Re-marshalling a map sorts every object's keys, which reorders the input.
	var generic map[string]any
	if err := json.Unmarshal(mustReadFile(t, rectangleBasicPath), &generic); err != nil {
		t.Fatal(err)
	}
	reordered, err := json.Marshal(generic)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(reordered, mustReadFile(t, rectangleBasicPath)) {
		t.Fatal("reordered input must differ from the fixture bytes")
	}
	third, thirdNotes, err := ImportRectangleConfig(bytes.NewReader(reordered))
	if err != nil {
		t.Fatal(err)
	}
	encodedFirst, _ := EncodeSettings(first)
	encodedThird, _ := EncodeSettings(third)
	if !bytes.Equal(encodedFirst, encodedThird) || !reflect.DeepEqual(firstNotes, thirdNotes) {
		t.Fatal("key order changed the output")
	}
}

func TestRectangleImportRoundTrip(t *testing.T) {
	settings, _ := importRectangleBasic(t)
	encoded, err := EncodeSettings(settings)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeSettings(bytes.NewReader(encoded))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(settings, decoded) {
		t.Fatalf("round trip changed settings\n%+v\n%+v", settings, decoded)
	}
}

func TestRectangleKeyNamesAreUnique(t *testing.T) {
	codes := map[uint32]bool{}
	for _, code := range carbonKeys {
		codes[code] = true
	}
	if len(codes) != len(carbonKeys) {
		t.Fatal("carbonKeys has two names for one keycode; the reverse lookup would be ambiguous")
	}
	if len(carbonKeyNames) != len(carbonKeys) {
		t.Fatalf("reverse map has %d entries, want %d", len(carbonKeyNames), len(carbonKeys))
	}
}

func TestRectangleImportTablesMatchPreferenceInventory(t *testing.T) {
	expectedKind := func(typ string) rectangleValueKind {
		switch {
		case typ == "BoolDefault":
			return rectBool
		case typ == "OptionalBoolDefault":
			return rectOptionalBool
		case typ == "FloatDefault":
			return rectFloat
		case typ == "DoubleDefault":
			return rectDouble
		case typ == "IntDefault" || typ == "PositiveIntDefault" || strings.HasPrefix(typ, "IntEnumDefault<"):
			return rectInt
		case typ == "SubsequentExecutionDefault":
			return rectSubsequentMode
		case typ == "CycleSizesDefault":
			return rectCycleSizes
		case strings.HasPrefix(typ, "JSONDefault<Set<String>>"), strings.HasPrefix(typ, "JSONDefault<[String]>"):
			return rectDisabledApps
		case strings.HasPrefix(typ, "JSONDefault<[Directional:SnapAreaConfig]>"):
			return rectSnapAreas
		case strings.HasPrefix(typ, "JSONDefault<CodableColor>"):
			return rectFootprintColor
		}
		return 0
	}
	// doubleClickTitleBar is an IntDefault in upstream, but its int member is
	// an action selector, so it has its own kind rather than rectInt.
	expectedKindFor := func(key, typ string) rectangleValueKind {
		if key == "doubleClickTitleBar" {
			return rectTitleBarAction
		}
		// newWindowAction is a StringDefault whose string member is a resolved action name.
		if key == "newWindowAction" {
			return rectNewWindowAction
		}
		// todoApplication is a StringDefault whose string member is a bundle identifier.
		if key == "todoApplication" {
			return rectString
		}
		// fullIgnoreBundleIds is a JSON array of bundle identifiers that keeps its order on export.
		if key == "fullIgnoreBundleIds" {
			return rectBundleIDList
		}
		// blurAppearance is an IntEnumDefault whose out-of-range values are refused, not passed through.
		if key == "blurAppearance" {
			return rectBlurAppearance
		}
		// enhancedUI is an IntEnumDefault whose unknown values load as disableEnable.
		if key == "enhancedUI" {
			return rectEnhancedUI
		}
		return expectedKind(typ)
	}

	lines := strings.Split(strings.TrimSpace(string(mustReadFile(t, "docs/preference-inventory.tsv"))), "\n")
	rows := map[string][3]string{}
	for _, line := range lines[1:] {
		fields := strings.Split(line, "\t")
		if len(fields) < 4 {
			t.Fatalf("short inventory row: %q", line)
		}
		rows[fields[0]] = [3]string{fields[1], fields[2], fields[3]}
	}

	for key, row := range rows {
		typ, status := row[0], row[2]
		_, importable := rectangleImportableKeys[key]
		_, notImported := rectangleNotImportedKeys[key]
		switch status {
		case "supported", "partial":
			if importable == notImported {
				t.Errorf("%s (%s) must be in exactly one static table", key, status)
			}
			if importable && rectangleImportableKeys[key] != expectedKindFor(key, typ) {
				t.Errorf("%s has type %s but the importer converts it as kind %d", key, typ, rectangleImportableKeys[key])
			}
		default:
			if importable || notImported {
				t.Errorf("%s is %s and must not be imported", key, status)
			}
		}
	}
	for key := range rectangleImportableKeys {
		if _, ok := rows[key]; !ok {
			t.Errorf("importable key %s is not in the inventory", key)
		}
	}
	for key := range rectangleNotImportedKeys {
		if _, ok := rows[key]; !ok {
			t.Errorf("not-imported key %s is not in the inventory", key)
		}
	}
}

func TestImportRectangleConfigCommandParsing(t *testing.T) {
	cmd, path, help, err := parseCommand([]string{importRectangleConfigCommand, "/tmp/RectangleConfig.json"})
	if err != nil || help || cmd != importRectangleConfigCommand || path != "/tmp/RectangleConfig.json" {
		t.Fatalf("got %q %q %v %v", cmd, path, help, err)
	}
	for _, args := range [][]string{
		{importRectangleConfigCommand},
		{importRectangleConfigCommand, ""},
		{importRectangleConfigCommand, "--config", "x.json"},
		{importRectangleConfigCommand, "a.json", "b.json"},
		{importRectangleConfigCommand, "--stdin"},
	} {
		if _, _, _, err := parseCommand(args); err == nil {
			t.Fatalf("expected %v to be rejected", args)
		}
	}
	if IsAction(importRectangleConfigCommand) {
		t.Fatal("import command must not be an action name")
	}
	if _, ok := LookupAction(importRectangleConfigCommand); ok {
		t.Fatal("import command must not resolve as an action")
	}
}

func TestExistingCommandsParseUnchanged(t *testing.T) {
	cases := []struct {
		args            []string
		cmd, path       string
		help, wantError bool
	}{
		{args: nil, help: true},
		{args: []string{"help"}, help: true},
		{args: []string{"actions"}, cmd: "actions"},
		{args: []string{"right"}, cmd: "right"},
		{args: []string{"left-half", "--config", "s.json"}, cmd: "left-half", path: "s.json"},
		{args: []string{"restore"}, cmd: "restore"},
		{args: []string{"restore", "--config", "s.json"}, cmd: "restore", path: "s.json"},
		{args: []string{"listen"}, cmd: "listen"},
		{args: []string{"listen", "--config", "k.json"}, cmd: "listen", path: "k.json"},
		{args: []string{"typo"}, wantError: true},
		{args: []string{"actions", "--config", "s.json"}, wantError: true},
		{args: []string{"listen", "--config"}, wantError: true},
	}
	for _, tc := range cases {
		cmd, path, help, err := parseCommand(tc.args)
		if tc.wantError {
			if err == nil {
				t.Fatalf("%v: expected error", tc.args)
			}
			continue
		}
		if err != nil || help != tc.help || cmd != tc.cmd || path != tc.path {
			t.Fatalf("%v: got %q %q %v %v", tc.args, cmd, path, help, err)
		}
	}
}

func TestImportRectangleConfigCommandPrintsDocumentAndNotes(t *testing.T) {
	var out, errOut bytes.Buffer
	noAction := func(action string, _ SettingsSnapshot) error {
		t.Fatalf("import must not run action %q", action)
		return nil
	}
	noListen := func(context.Context, listenerConfig, *listenerReload, listenOptions, func(error)) error {
		t.Fatal("import must not start the listener")
		return nil
	}
	if err := execute([]string{importRectangleConfigCommand, rectangleBasicPath}, &out, &errOut, noAction, noListen); err != nil {
		t.Fatal(err)
	}
	if want := mustReadFile(t, rectangleGoldenPath); !bytes.Equal(out.Bytes(), want) {
		t.Fatal("stdout differs from the golden document")
	}
	lines := strings.Split(strings.TrimSuffix(errOut.String(), "\n"), "\n")
	for _, want := range []string{
		"imported: defaults.gapSize: imported as 10",
		"imported: defaults.launchOnLogin: imported as true",
		"warning: shortcuts.lastThird: ignored modifier flag bits 0x800000; this project supports only Shift, Control, Option and Command",
	} {
		if !contains(lines, want) {
			t.Fatalf("stderr missing %q in:\n%s", want, errOut.String())
		}
	}

	if err := execute([]string{importRectangleConfigCommand, t.TempDir() + "/missing.json"}, io.Discard, io.Discard, noAction, noListen); err == nil {
		t.Fatal("missing file must fail")
	}
}

func contains(lines []string, want string) bool {
	for _, line := range lines {
		if line == want {
			return true
		}
	}
	return false
}

func TestRectangleImportNewWindowAction(t *testing.T) {
	cases := []struct {
		name    string
		value   string
		want    string
		skipped bool
	}{
		{"upstream case name", `{"string":"leftHalf"}`, "left-half", false},
		{"URL form", `{"string":"left-side"}`, "left-half", false},
		{"empty is off", `{"string":""}`, "", false},
		{"multi-window action", `{"string":"tile-all"}`, "", true},
		{"display transfer", `{"string":"next-display"}`, "", true},
		{"unknown name", `{"string":"no-such-action"}`, "", true},
		{"wrong member reads as unset, as upstream loads nil", `{"int":1}`, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			settings, notes := importRectangleString(t, rectangleExport("", `"newWindowAction":`+tc.value))
			if settings.NewWindowAction != tc.want {
				t.Fatalf("NewWindowAction = %q; want %q", settings.NewWindowAction, tc.want)
			}
			skipped := false
			for _, note := range notes {
				if note.Key == "defaults.newWindowAction" && note.Kind == importNoteSkipped {
					skipped = true
				}
			}
			if skipped != tc.skipped {
				t.Fatalf("skipped note = %v; want %v (notes %+v)", skipped, tc.skipped, notes)
			}
		})
	}
}

func TestRectangleExportNewWindowActionRoundTrip(t *testing.T) {
	s := DefaultSettings()
	s.NewWindowAction = "right-half"
	data, _, err := ExportRectangleConfig(s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"newWindowAction": {`) || !strings.Contains(string(data), `"string": "right-half"`) {
		t.Fatalf("export lacks the CLI name: %s", data)
	}
	back, _, err := ImportRectangleConfig(strings.NewReader(string(data)))
	if err != nil || back.NewWindowAction != "right-half" {
		t.Fatalf("round trip = %q, err %v; want right-half", back.NewWindowAction, err)
	}
}

func TestRectangleImportSnapping(t *testing.T) {
	defaults := DefaultSettings()
	settings, notes := importRectangleString(t, rectangleExport("", `
		"windowSnapping":{"int":2},
		"snapEdgeMarginTop":{"float":10},
		"snapBeforeReachingEdges":{"float":2},
		"ignoredSnapAreas":{"int":5},
		"sixthsSnapArea":{"int":1},
		"snapModifiers":{"int":393216},
		"unsnapRestore":{"int":2},
		"ignoreDragSnapToo":{"int":2}`))
	if settings.WindowSnapping || settings.SnapEdgeMarginTop != 10 || settings.SnapBeforeReachingEdges != 2 ||
		settings.IgnoredSnapAreas != 5 || !settings.SixthsSnapArea || settings.SnapModifiers != 393216 ||
		settings.UnsnapRestore || settings.IgnoreDragSnapToo {
		t.Fatalf("snapping values not imported: %+v", settings)
	}
	if settings.UnsnapRestoreFromSizeChange != defaults.UnsnapRestoreFromSizeChange || settings.SnapEdgeMarginLeft != defaults.SnapEdgeMarginLeft {
		t.Fatal("keys absent from the export must keep this project's defaults")
	}

	// An unset optional bool keeps this project's effective default without a note.
	settings, notes = importRectangleString(t, rectangleExport("", `"windowSnapping":{"int":0},"unsnapRestore":{"int":0}`))
	if !settings.WindowSnapping || !settings.UnsnapRestore {
		t.Fatalf("unset optional bools must keep the default on: %+v", settings)
	}
	if _, ok := findRectangleNote(notes, importNoteSkipped, "defaults.windowSnapping"); ok {
		t.Fatalf("unset optional bool should not be skipped: %+v", notes)
	}

	// Values outside the settings rules are skipped and keep the default.
	settings, notes = importRectangleString(t, rectangleExport("", `
		"ignoredSnapAreas":{"int":4096},
		"snapModifiers":{"int":1},
		"cornerSnapAreaSize":{"float":-1},
		"shortEdgeSnapAreaSize":{"int":145}`))
	for _, key := range []string{"ignoredSnapAreas", "snapModifiers", "cornerSnapAreaSize", "shortEdgeSnapAreaSize"} {
		if _, ok := findRectangleNote(notes, importNoteSkipped, "defaults."+key); !ok {
			t.Fatalf("%s: expected skipped note, got %+v", key, notes)
		}
	}
	if settings.IgnoredSnapAreas != 0 || settings.SnapModifiers != 0 || settings.CornerSnapAreaSize != defaults.CornerSnapAreaSize || settings.ShortEdgeSnapAreaSize != defaults.ShortEdgeSnapAreaSize {
		t.Fatalf("rejected snapping values must keep defaults: %+v", settings)
	}
}

func TestRectangleImportFootprint(t *testing.T) {
	settings, notes := importRectangleString(t, rectangleExport("", `
		"footprintAlpha":{"double":0.5},
		"footprintBorderWidth":{"float":0},
		"footprintColor":{"string":"{\"red\":1,\"green\":0.5,\"blue\":0}"}`))
	if settings.FootprintAlpha == nil || *settings.FootprintAlpha != 0.5 || settings.FootprintBorderWidth == nil || *settings.FootprintBorderWidth != 0 ||
		settings.FootprintColor == nil || *settings.FootprintColor != (footprintColor{Red: 1, Green: 0.5, Blue: 0, Alpha: 1}) {
		t.Fatalf("footprint values not imported: %+v", settings)
	}
	for _, key := range []string{"footprintAlpha", "footprintBorderWidth", "footprintColor"} {
		if _, ok := findRectangleNote(notes, importNoteImported, "defaults."+key); !ok {
			t.Fatalf("%s: expected an imported note, got %+v", key, notes)
		}
	}

	// An unset color keeps black, without a note, and absent keys keep their defaults.
	settings, notes = importRectangleString(t, rectangleExport("", `"footprintColor":{"string":null}`))
	if settings.FootprintColor != nil || settings.FootprintAlpha != nil || settings.FootprintBorderWidth != nil {
		t.Fatalf("unset footprint color must keep black and the defaults: %+v", settings)
	}
	if _, ok := findRectangleNote(notes, importNoteSkipped, "defaults.footprintColor"); ok {
		t.Fatalf("unset footprint color should not be skipped: %+v", notes)
	}

	// Values outside the settings rules are skipped and keep the default.
	settings, notes = importRectangleString(t, rectangleExport("", `
		"footprintAlpha":{"double":1.5},
		"footprintBorderWidth":{"float":-1},
		"footprintColor":{"string":"{\"red\":2,\"green\":0,\"blue\":0}"}`))
	for _, key := range []string{"footprintAlpha", "footprintBorderWidth", "footprintColor"} {
		if _, ok := findRectangleNote(notes, importNoteSkipped, "defaults."+key); !ok {
			t.Fatalf("%s: expected skipped note, got %+v", key, notes)
		}
	}
	if settings.FootprintAlpha != nil || settings.FootprintBorderWidth != nil || settings.FootprintColor != nil {
		t.Fatalf("rejected footprint values must keep defaults: %+v", settings)
	}

	// CodableColor's alpha is optional and is 1 when absent. A color without
	// red, green or blue, or one that is not JSON, is skipped.
	settings, _ = importRectangleString(t, rectangleExport("", `"footprintColor":{"string":"{\"red\":0.3,\"green\":0.3,\"blue\":0.3}"}`))
	if settings.FootprintColor == nil || settings.FootprintColor.Alpha != 1 {
		t.Fatalf("absent alpha must import as 1: %+v", settings.FootprintColor)
	}
	settings, notes = importRectangleString(t, rectangleExport("", `"footprintColor":{"string":"{\"red\":0.3,\"green\":0.3}"}`))
	if _, ok := findRectangleNote(notes, importNoteSkipped, "defaults.footprintColor"); !ok || settings.FootprintColor != nil {
		t.Fatalf("a color without blue must be skipped: %+v %+v", settings.FootprintColor, notes)
	}
	settings, notes = importRectangleString(t, rectangleExport("", `"footprintColor":{"string":"not json"}`))
	if _, ok := findRectangleNote(notes, importNoteSkipped, "defaults.footprintColor"); !ok || settings.FootprintColor != nil {
		t.Fatalf("a color that is not JSON must be skipped: %+v %+v", settings.FootprintColor, notes)
	}
}

// TestRectangleImportBlurKeys checks footprintFade (an optional bool, unset
// keeps on), footprintBlur and blurAppearance, which an out-of-range value
// refuses so that the default applies with a skipped note.
func TestRectangleImportBlurKeys(t *testing.T) {
	defaults := DefaultSettings()
	settings, notes := importRectangleString(t, rectangleExport("", `
		"footprintFade":{"int":2},
		"footprintBlur":{"bool":true},
		"blurAppearance":{"int":2}`))
	if settings.FootprintFade || !settings.FootprintBlur || settings.BlurAppearance != blurAppearanceDark {
		t.Fatalf("blur keys not imported: fade %v blur %v appearance %v", settings.FootprintFade, settings.FootprintBlur, settings.BlurAppearance)
	}
	for _, key := range []string{"footprintFade", "footprintBlur", "blurAppearance"} {
		if _, ok := findRectangleNote(notes, importNoteImported, "defaults."+key); !ok {
			t.Fatalf("%s: expected an imported note, got %+v", key, notes)
		}
	}

	// Unset footprintFade keeps the default, on, without a note.
	settings, notes = importRectangleString(t, rectangleExport("", `"footprintFade":{"int":0}`))
	if !settings.FootprintFade || settings.FootprintFade != defaults.FootprintFade {
		t.Fatalf("unset footprintFade must keep on: %+v", settings)
	}
	if _, ok := findRectangleNote(notes, importNoteSkipped, "defaults.footprintFade"); ok {
		t.Fatalf("unset footprintFade should not be skipped: %+v", notes)
	}

	// An unknown blurAppearance is skipped and the default, system, applies.
	settings, notes = importRectangleString(t, rectangleExport("", `"blurAppearance":{"int":7}`))
	if settings.BlurAppearance != blurAppearanceSystem {
		t.Fatalf("out-of-range blurAppearance must keep the default: %+v", settings)
	}
	if _, ok := findRectangleNote(notes, importNoteSkipped, "defaults.blurAppearance"); !ok {
		t.Fatalf("out-of-range blurAppearance: expected skipped note, got %+v", notes)
	}
}

func TestRectangleImportFullIgnoreAndHapticKeys(t *testing.T) {
	settings, _ := importRectangleString(t, rectangleExport("", `
		"fullIgnoreBundleIds":{"string":"[\"com.zeta\",\"com.alpha\"]"},
		"obtainWindowOnClick":{"int":2},
		"hapticFeedbackOnSnap":{"int":1}`))
	if !reflect.DeepEqual(settings.FullIgnoreBundleIds, []string{"com.zeta", "com.alpha"}) ||
		settings.ObtainWindowOnClick || !settings.HapticFeedbackOnSnap {
		t.Fatalf("values not imported: list %v obtain %v haptic %v",
			settings.FullIgnoreBundleIds, settings.ObtainWindowOnClick, settings.HapticFeedbackOnSnap)
	}

	// An explicit empty array is kept as empty, not replaced by the default list.
	settings, _ = importRectangleString(t, rectangleExport("", `"fullIgnoreBundleIds":{"string":"[]"}`))
	if settings.FullIgnoreBundleIds == nil || len(settings.FullIgnoreBundleIds) != 0 {
		t.Fatalf("empty list imported as %v; want an empty list", settings.FullIgnoreBundleIds)
	}

	// Unset optional bools keep this project's effective defaults.
	settings, _ = importRectangleString(t, rectangleExport("", `"obtainWindowOnClick":{"int":0},"hapticFeedbackOnSnap":{"int":0}`))
	if !settings.ObtainWindowOnClick || settings.HapticFeedbackOnSnap {
		t.Fatalf("unset optional bools: obtain %v haptic %v; want on and off", settings.ObtainWindowOnClick, settings.HapticFeedbackOnSnap)
	}

	// A list that fails validation keeps the default list and is reported as a note.
	settings, notes := importRectangleString(t, rectangleExport("", `"fullIgnoreBundleIds":{"string":"[\" com.zeta\"]"}`))
	if !reflect.DeepEqual(settings.FullIgnoreBundleIds, defaultFullIgnoreBundleIds()) || len(notes) == 0 {
		t.Fatalf("invalid list: got %v notes %v; want the default list and a note", settings.FullIgnoreBundleIds, notes)
	}
}

// TestRectangleImportAliasAndAppShortcuts checks the shortcut keys that
// upstream's load reads besides the action names: aliasName values when the
// action's own name is absent, and the Todo and stack badge defaults keys.
func TestRectangleImportAliasAndAppShortcuts(t *testing.T) {
	const ctrlOpt = 786432
	t.Run("alias stands in for an absent name", func(t *testing.T) {
		settings, _ := importRectangleString(t, fmt.Sprintf(`{"bundleId":"com.knollsoft.Rectangle","version":"1","defaults":{},"shortcuts":{"leftSide":{"keyCode":123,"modifierFlags":%d},"centerSection":{"keyCode":8,"modifierFlags":%d}}}`, ctrlOpt, ctrlOpt))
		got := map[string]string{}
		for _, s := range settings.Shortcuts {
			got[s.Action] = s.Key
		}
		if got["left-half"] != "Left" || got["center-half"] != "C" || len(got) != 2 {
			t.Fatalf("shortcuts = %+v", settings.Shortcuts)
		}
	})
	t.Run("own name wins over alias", func(t *testing.T) {
		settings, notes := importRectangleString(t, fmt.Sprintf(`{"bundleId":"com.knollsoft.Rectangle","version":"1","defaults":{},"shortcuts":{"leftHalf":{"keyCode":123,"modifierFlags":%d},"leftSide":{"keyCode":124,"modifierFlags":%d}}}`, ctrlOpt, ctrlOpt))
		if len(settings.Shortcuts) != 1 || settings.Shortcuts[0].Key != "Left" {
			t.Fatalf("shortcuts = %+v", settings.Shortcuts)
		}
		if _, ok := findRectangleNote(notes, importNoteSkipped, "shortcuts.leftSide"); !ok {
			t.Fatalf("notes = %+v", notes)
		}
	})
	t.Run("todo and stack badge", func(t *testing.T) {
		settings, _ := importRectangleString(t, fmt.Sprintf(`{"bundleId":"com.knollsoft.Rectangle","version":"1","defaults":{},"shortcuts":{"toggleTodo":{"keyCode":1,"modifierFlags":%d},"reflowTodo":{"keyCode":-1,"modifierFlags":0},"toggleStackBadge":{"keyCode":2,"modifierFlags":%d}}}`, ctrlOpt, ctrlOpt))
		if s := settings.TodoToggleShortcut; s == nil || s.Key != "S" || !reflect.DeepEqual(s.Modifiers, []string{"Control", "Option"}) {
			t.Fatalf("toggleTodo = %+v", s)
		}
		if !reflect.DeepEqual(settings.TodoReflowShortcut, DefaultSettings().TodoReflowShortcut) {
			t.Fatalf("unbound reflowTodo = %+v; want the default", settings.TodoReflowShortcut)
		}
		if s := settings.StackBadgeToggleShortcut; s == nil || s.Key != "D" {
			t.Fatalf("toggleStackBadge = %+v", s)
		}
	})
	t.Run("conflicts are skipped", func(t *testing.T) {
		settings, notes := importRectangleString(t, fmt.Sprintf(`{"bundleId":"com.knollsoft.Rectangle","version":"1","defaults":{},"shortcuts":{"leftHalf":{"keyCode":1,"modifierFlags":%d},"toggleTodo":{"keyCode":1,"modifierFlags":%d}}}`, ctrlOpt, ctrlOpt))
		if !reflect.DeepEqual(settings.TodoToggleShortcut, DefaultSettings().TodoToggleShortcut) {
			t.Fatalf("toggleTodo = %+v; want the default", settings.TodoToggleShortcut)
		}
		if _, ok := findRectangleNote(notes, importNoteSkipped, "shortcuts.toggleTodo"); !ok {
			t.Fatalf("notes = %+v", notes)
		}
	})
}

// TestRectangleImportSwiftFormatting checks a document laid out as upstream's
// JSONEncoder writes it with prettyPrinted and sortedKeys: a space before each
// colon, escaped slashes, float members with a float32 spelling, unknown keys
// and a JSON-string member.
func TestRectangleImportSwiftFormatting(t *testing.T) {
	doc := `{
  "bundleId" : "com.knollsoft.Rectangle",
  "defaults" : {
    "disabledApps" : {
      "string" : "[\"com.apple.Safari\",\"com.example\\/app\"]"
    },
    "footprintAlpha" : {
      "double" : 0.29999999999999999
    },
    "gapSize" : {
      "float" : 12.5
    },
    "futureSetting" : {
      "int" : 7
    },
    "windowSnapping" : {
      "int" : 2
    }
  },
  "shortcuts" : {
    "maximize" : {
      "keyCode" : 36,
      "modifierFlags" : 786432
    }
  },
  "version" : "99"
}`
	settings, notes := importRectangleString(t, doc)
	if settings.GapSize != 12.5 || settings.WindowSnapping {
		t.Fatalf("gapSize %v windowSnapping %v", settings.GapSize, settings.WindowSnapping)
	}
	if !reflect.DeepEqual(settings.DisabledApps, []string{"com.apple.Safari", "com.example/app"}) {
		t.Fatalf("disabledApps = %q", settings.DisabledApps)
	}
	if _, ok := findRectangleNote(notes, importNoteUnsupported, "defaults.futureSetting"); !ok {
		t.Fatalf("unknown key must be reported, notes = %+v", notes)
	}
	if len(settings.Shortcuts) != 1 || settings.Shortcuts[0].Action != "maximize" {
		t.Fatalf("shortcuts = %+v", settings.Shortcuts)
	}
}
