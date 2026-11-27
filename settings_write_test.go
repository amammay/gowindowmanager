package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

var errInjectedRename = errors.New("injected rename failure")

func mustValidated(t *testing.T, s SettingsSnapshot) SettingsSnapshot {
	t.Helper()
	v, err := validateSettings(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func mustEncode(t *testing.T, s SettingsSnapshot) []byte {
	t.Helper()
	data, err := EncodeSettings(s)
	if err != nil {
		t.Fatalf("EncodeSettings: %v", err)
	}
	return data
}

func decodeBytes(t *testing.T, data []byte) SettingsSnapshot {
	t.Helper()
	got, err := DecodeSettings(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("DecodeSettings(%s): %v", data, err)
	}
	return got
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func customSettings() SettingsSnapshot {
	return SettingsSnapshot{
		Shortcuts: []Shortcut{
			{"Tab", []string{"Shift", "Control"}, "restore", nil},
			{"enter", []string{"cmd"}, "left", nil},
		},
		RepeatedMaximizeRestoresPrevious: true,
		SubsequentExecutionMode:          SubsequentResize,
		SpecifiedWidth:                   1200,
		SpecifiedHeight:                  .75,
		AlmostMaximizeWidth:              .8,
		AlmostMaximizeHeight:             .7,
		SizeOffset:                       45,
		WidthStepSize:                    12,
		MinimumWindowWidth:               .375,
		MinimumWindowHeight:              .125,
		CurtainChangeSize:                false,
		SmallerShrinksMaximizedHeight:    true,
		CenteredDirectionalMove:          false,
		ResizeOnDirectionalMove:          true,
		CenterHalfCycles:                 true,
		ThirdsAndFourthsAcrossDisplays:   true,
		HalvesPreserveOtherAxisSize:      true,
		CornerCycleExpansionAxis:         cornerCycleExpansionVertical,
		TraverseSingleScreen:             true,
		ScreensOrderedByX:                screenOrderingMinX,
	}
}

func TestEncodeSettingsRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings SettingsSnapshot
	}{
		{"defaults", DefaultSettings()},
		{"custom", customSettings()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := mustValidated(t, tc.settings)
			got := decodeBytes(t, mustEncode(t, tc.settings))
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("round trip = %+v; want %+v", got, want)
			}
		})
	}
}

func TestEncodeSettingsMigratesLegacyDocument(t *testing.T) {
	legacy := `{"shortcuts":[{"key":"enter","modifiers":["cmd"],"action":"left"}],"repeatedMaximizeRestoresPrevious":true,"subsequentExecutionMode":"resize"}`
	want, err := DecodeSettings(strings.NewReader(legacy))
	if err != nil {
		t.Fatal(err)
	}
	data := mustEncode(t, want)
	if !strings.Contains(string(data), `"version": 1`) {
		t.Fatalf("encoded legacy settings lack version: %s", data)
	}
	if got := decodeBytes(t, data); !reflect.DeepEqual(got, want) {
		t.Fatalf("migrated = %+v; want %+v", got, want)
	}
}

func TestSelectedCycleSizesDefaultsAndValidation(t *testing.T) {
	for _, tc := range []struct {
		name string
		json string
		want int
	}{
		{"omitted versioned field", `{"version":1}`, defaultCycleSizeBits},
		{"explicit zero", `{"version":1,"selectedCycleSizes":0}`, 0},
		{"explicit custom bits", `{"version":1,"selectedCycleSizes":25}`, cycleTwoThirds | cycleOneQuarter | cycleThreeQuarters},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DecodeSettings(strings.NewReader(tc.json))
			if err != nil || got.SelectedCycleSizes != tc.want {
				t.Fatalf("decoded selectedCycleSizes=%d, err=%v; want %d", got.SelectedCycleSizes, err, tc.want)
			}
		})
	}
	for _, raw := range []string{`{"version":1,"selectedCycleSizes":-1}`, `{"version":1,"selectedCycleSizes":32}`, `{"version":1,"selectedCycleSizes":1.5}`, `{"version":1,"selectedCycleSizes":null}`} {
		if _, err := DecodeSettings(strings.NewReader(raw)); err == nil {
			t.Errorf("DecodeSettings(%s) succeeded; want validation error", raw)
		}
	}
}

func TestEncodeSettingsEncodedForm(t *testing.T) {
	data := mustEncode(t, DefaultSettings())
	if !bytes.HasSuffix(data, []byte("\n")) {
		t.Fatalf("encoded settings do not end with newline: %q", data)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(data, &keys); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"version", "shortcuts", "allowAnyShortcut", "cooperativeCornerResize", "repeatedMaximizeRestoresPrevious", "subsequentExecutionMode", "specifiedWidth", "specifiedHeight", "almostMaximizeWidth", "almostMaximizeHeight", "sizeOffset", "widthStepSize", "cascadeAllDeltaSize", "horizontalSplitRatio", "verticalSplitRatio", "minimumWindowWidth", "minimumWindowHeight", "curtainChangeSize", "smallerShrinksMaximizedHeight", "centeredDirectionalMove", "resizeOnDirectionalMove", "centerHalfCycles", "selectedCycleSizes", "thirdsAndFourthsAcrossDisplays", "verticalSixthsCycleTwelfths", "halvesPreserveOtherAxisSize", "cornerCycleExpansionAxis", "traverseSingleScreen", "attemptMatchOnNextPrevDisplay", "centerAcrossDisplays", "useCursorScreenDetection", "moveCursor", "moveCursorAcrossDisplays", "ignoreShortcutsInMissionControl", "autoMaximize", "combinedDisplayMode", "screensOrderedByX", "moveFixedSizeToEdge", "tileRowsMaxWindows", "tileColumnsMaxWindows", "screenEdgeGapTop", "screenEdgeGapBottom", "screenEdgeGapLeft", "screenEdgeGapRight", "screenEdgeGapsOnMainScreenOnly", "screenEdgeGapTopNotch", "ignoreMenuBar", "gapSize", "skipGapTopEdge", "applyGapsToMaximize", "applyGapsToMaximizeHeight", "disabledApps", "doubleClickTitleBar", "doubleClickTitleBarRestore", "doubleClickTitleBarIgnoredApps", "doubleClickToolBarIgnoredApps", "greenButtonOverride", "mouseButtonShortcutsUseWindowUnderCursor", "newWindowAction", "cyclingOverlapOffset", "todo", "todoMode", "todoApplication", "todoSidebarWidth", "todoSidebarWidthUnit", "todoSidebarSide", "toggleTodo", "reflowTodo", "stackBadge", "toggleStackBadge", "showMinimumWindowSizeWarning", "windowSnapping", "snapEdgeMarginTop", "snapEdgeMarginBottom", "snapEdgeMarginLeft", "snapEdgeMarginRight", "cornerSnapAreaSize", "shortEdgeSnapAreaSize", "snapBeforeReachingEdges", "ignoredSnapAreas", "missionControlDragging", "missionControlDraggingAllowedOffscreenDistance", "missionControlDraggingDisallowedDuration", "sixthsSnapArea", "snapModifiers", "unsnapRestore", "unsnapRestoreFromSizeChange", "ignoreDragSnapToo", "footprintFade", "footprintBlur", "blurAppearance", "fullIgnoreBundleIds", "obtainWindowOnClick", "hapticFeedbackOnSnap", "launchOnLogin", "hideMenubarIcon", "relaunchOpensMenu", "systemWideMouseDownApps", "enhancedUI", "stageSize", "alwaysAccountForStage", "dragFromStage", "experimentalWindowAnimations", "footprintAnimationDurationMultiplier", "directAnimationNativeResizeApps"} {
		if _, ok := keys[k]; !ok {
			t.Errorf("encoded settings missing key %q: %s", k, data)
		}
	}
	if len(keys) != 111 {
		t.Errorf("encoded settings have %d keys; want 111: %s", len(keys), data)
	}
	if _, ok := keys["footprintColor"]; ok {
		t.Errorf("unset footprintColor was written: %s", data)
	}
	// Unset alpha and border are omitted, as upstream stores no value for them.
	for _, k := range []string{"footprintAlpha", "footprintBorderWidth"} {
		if _, ok := keys[k]; ok {
			t.Errorf("unset %s was written: %s", k, data)
		}
	}
	if _, ok := keys["systemWideMouseDown"]; ok {
		t.Errorf("notSet systemWideMouseDown was written: %s", data)
	}
	if string(keys["shortcuts"]) == "null" {
		t.Errorf("shortcuts encoded as null")
	}
	if _, ok := keys["shortcutPreset"]; ok {
		t.Errorf("Go-default encoding changed by adding shortcutPreset: %s", data)
	}
	if !strings.Contains(string(data), "\n  \"version\": 1,") {
		t.Errorf("encoded settings not 2-space indented: %s", data)
	}
}

func TestValidateSettingsMinimumWindowFractions(t *testing.T) {
	withMinimums := func(width, height float64) SettingsSnapshot {
		s := DefaultSettings()
		s.MinimumWindowWidth, s.MinimumWindowHeight = width, height
		return s
	}
	for _, tc := range []struct {
		field    string
		settings SettingsSnapshot
	}{
		{"minimumWindowWidth", withMinimums(math.NaN(), .25)},
		{"minimumWindowHeight", withMinimums(.25, math.Inf(1))},
	} {
		if _, err := validateSettings(tc.settings); err == nil || !strings.Contains(err.Error(), tc.field) {
			t.Errorf("validateSettings(%+v) error = %v; want mention of %s", tc.settings, err, tc.field)
		}
		if _, err := EncodeSettings(tc.settings); err == nil {
			t.Errorf("EncodeSettings(%+v) unexpectedly succeeded", tc.settings)
		}
	}
	if _, err := validateSettings(withMinimums(-1, 2)); err != nil {
		t.Errorf("validateSettings with out-of-range minimums: %v; want accepted", err)
	}
}

func withSpecified(s SettingsSnapshot, width, height float64) SettingsSnapshot {
	s.SpecifiedWidth, s.SpecifiedHeight = width, height
	return s
}

func TestValidateSettingsNamesInvalidSpecifiedField(t *testing.T) {
	for _, tc := range []struct {
		field    string
		settings SettingsSnapshot
	}{
		{"specifiedWidth", withSpecified(DefaultSettings(), 0, 1050)},
		{"specifiedHeight", withSpecified(DefaultSettings(), 1680, -1)},
		{"specifiedWidth", withSpecified(DefaultSettings(), math.NaN(), 1050)},
		{"specifiedHeight", withSpecified(DefaultSettings(), 1680, math.Inf(-1))},
	} {
		_, err := validateSettings(tc.settings)
		if err == nil || !strings.Contains(err.Error(), tc.field) {
			t.Errorf("validateSettings(%+v) error = %v; want mention of %s", tc.settings, err, tc.field)
		}
	}
}

func TestEncodeSettingsRejectsInvalidSnapshots(t *testing.T) {
	for _, tc := range []struct {
		name     string
		settings SettingsSnapshot
	}{
		{"empty shortcuts", SettingsSnapshot{SubsequentExecutionMode: SubsequentNone, ScreensOrderedByX: screenOrderingYThenMinX}},
		{"unsupported mode", SettingsSnapshot{Shortcuts: DefaultSettings().Shortcuts, SubsequentExecutionMode: "bogus", ScreensOrderedByX: screenOrderingYThenMinX}},
		{"unsupported key", SettingsSnapshot{Shortcuts: []Shortcut{{"Q?", []string{"Control"}, "maximize", nil}}, SubsequentExecutionMode: SubsequentNone, ScreensOrderedByX: screenOrderingYThenMinX}},
		{"no modifiers", SettingsSnapshot{Shortcuts: []Shortcut{{"A", nil, "maximize", nil}}, SubsequentExecutionMode: SubsequentNone, ScreensOrderedByX: screenOrderingYThenMinX}},
		{"zero width", withSpecified(DefaultSettings(), 0, 1050)},
		{"negative height", withSpecified(DefaultSettings(), 1680, -1)},
		{"infinite width", withSpecified(DefaultSettings(), math.Inf(1), 1050)},
		{"NaN height", withSpecified(DefaultSettings(), 1680, math.NaN())},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := EncodeSettings(tc.settings); err == nil {
				t.Fatal("EncodeSettings unexpectedly succeeded")
			}
		})
	}
}

func TestWriteSettingsFileRejectsInvalidSnapshotWithoutTouchingFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	original := []byte("original contents\n")
	if err := os.WriteFile(path, original, 0o644); err != nil {
		t.Fatal(err)
	}
	invalid := SettingsSnapshot{Shortcuts: DefaultSettings().Shortcuts, SubsequentExecutionMode: "bogus", ScreensOrderedByX: screenOrderingYThenMinX}
	if err := WriteSettingsFile(path, invalid); err == nil {
		t.Fatal("WriteSettingsFile unexpectedly succeeded")
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, original) {
		t.Fatalf("existing file changed: %q, err=%v", got, err)
	}
	if names := dirNames(t, dir); len(names) != 1 || names[0] != "settings.json" {
		t.Fatalf("directory contents = %v; want only settings.json", names)
	}
}

func TestWriteSettingsFileNewFileMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	want := customSettings()
	if err := WriteSettingsFile(path, want); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("new file mode = %o; want 600", perm)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, err := DecodeSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, mustValidated(t, want)) {
		t.Fatalf("written settings = %+v", got)
	}
}

func TestWriteSettingsFileReplacesExistingPreservingMode(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte(`{"version":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	want := customSettings()
	if err := WriteSettingsFile(path, want); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o644 {
		t.Fatalf("mode after overwrite = %o; want 644", perm)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := decodeBytes(t, data); !reflect.DeepEqual(got, mustValidated(t, want)) {
		t.Fatalf("content after overwrite = %+v", got)
	}
	if names := dirNames(t, dir); len(names) != 1 {
		t.Fatalf("leftover files after success: %v", names)
	}
}

func TestWriteSettingsFileRenameFailureKeepsOriginal(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	original := []byte("{\"version\":1}\n")
	if err := os.WriteFile(path, original, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	prev := renameSettingsFile
	renameSettingsFile = func(string, string) error { return errInjectedRename }
	t.Cleanup(func() { renameSettingsFile = prev })

	err := WriteSettingsFile(path, customSettings())
	if !errors.Is(err, errInjectedRename) {
		t.Fatalf("WriteSettingsFile error = %v; want wrapped rename failure", err)
	}
	if !strings.HasPrefix(err.Error(), "write settings: ") {
		t.Fatalf("error %q lacks write settings prefix", err)
	}
	got, readErr := os.ReadFile(path)
	if readErr != nil || !bytes.Equal(got, original) {
		t.Fatalf("original file changed: %q, err=%v", got, readErr)
	}
	if names := dirNames(t, dir); len(names) != 1 || names[0] != "settings.json" {
		t.Fatalf("leftover temp files: %v", names)
	}
}

func TestCascadeAllDeltaSizeWriteRoundTrip(t *testing.T) {
	s := DefaultSettings()
	s.CascadeAllDeltaSize = 45
	data, err := EncodeSettings(s)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"cascadeAllDeltaSize": 45`) {
		t.Fatalf("encoded settings missing configured cascadeAllDeltaSize: %s", data)
	}
	got, err := DecodeSettings(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if got.CascadeAllDeltaSize != 45 || cascadeDelta(got.CascadeAllDeltaSize) != 45 {
		t.Fatalf("round trip cascadeAllDeltaSize = %v; want 45", got.CascadeAllDeltaSize)
	}
	s.CascadeAllDeltaSize = -1
	if _, err := EncodeSettings(s); err == nil || !strings.Contains(err.Error(), "cascadeAllDeltaSize") {
		t.Fatalf("EncodeSettings(-1) error = %v; want one naming cascadeAllDeltaSize", err)
	}
}

func TestValidateSettingsRejectsInvalidResizeSteps(t *testing.T) {
	with := func(size, width float64) SettingsSnapshot {
		s := DefaultSettings()
		s.SizeOffset, s.WidthStepSize = size, width
		return s
	}
	for _, tc := range []struct {
		name     string
		settings SettingsSnapshot
		field    string
	}{
		{"NaN sizeOffset", with(math.NaN(), 30), "sizeOffset"},
		{"infinite widthStepSize", with(0, math.Inf(1)), "widthStepSize"},
		{"negative widthStepSize", with(0, -1), "widthStepSize"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := validateSettings(tc.settings); err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("validateSettings error = %v; want one naming %s", err, tc.field)
			}
			if _, err := EncodeSettings(tc.settings); err == nil {
				t.Fatal("EncodeSettings unexpectedly succeeded")
			}
		})
	}
	if _, err := validateSettings(with(-1, 0)); err != nil {
		t.Fatalf("validateSettings(sizeOffset -1, widthStepSize 0) error = %v; want accepted", err)
	}
}

func TestValidateSettingsRejectsNonFiniteAlmostMaximize(t *testing.T) {
	withAlmost := func(w, h float64) SettingsSnapshot {
		s := DefaultSettings()
		s.AlmostMaximizeWidth, s.AlmostMaximizeHeight = w, h
		return s
	}
	for _, tc := range []struct {
		name     string
		settings SettingsSnapshot
		field    string
	}{
		{"NaN width", withAlmost(math.NaN(), 0), "almostMaximizeWidth"},
		{"infinite height", withAlmost(0, math.Inf(1)), "almostMaximizeHeight"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := validateSettings(tc.settings); err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("validateSettings error = %v; want one naming %s", err, tc.field)
			}
			if _, err := EncodeSettings(tc.settings); err == nil {
				t.Fatal("EncodeSettings unexpectedly succeeded")
			}
		})
	}
	if _, err := validateSettings(withAlmost(-1, 2)); err != nil {
		t.Fatalf("validateSettings rejected out-of-range almost-maximize values: %v", err)
	}
}

func TestWriteSettingsFileMissingDirectoryFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "missing", "settings.json")
	if err := WriteSettingsFile(path, DefaultSettings()); err == nil {
		t.Fatal("WriteSettingsFile unexpectedly succeeded")
	}
	if _, err := os.Stat(filepath.Join(dir, "missing")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing directory was created or stat failed: %v", err)
	}
}

func TestResizeCurtainSettingsEncodeDecode(t *testing.T) {
	data, err := EncodeSettings(DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeSettings(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if !got.CurtainChangeSize || got.SmallerShrinksMaximizedHeight {
		t.Fatalf("default round trip curtain/flag = %v / %v; want true / false", got.CurtainChangeSize, got.SmallerShrinksMaximizedHeight)
	}
	custom := DefaultSettings()
	custom.CurtainChangeSize, custom.SmallerShrinksMaximizedHeight = false, true
	data, err = EncodeSettings(custom)
	if err != nil {
		t.Fatal(err)
	}
	got, err = DecodeSettings(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if got.CurtainChangeSize || !got.SmallerShrinksMaximizedHeight {
		t.Fatalf("custom round trip curtain/flag = %v / %v; want false / true", got.CurtainChangeSize, got.SmallerShrinksMaximizedHeight)
	}
}

func TestCenteredDirectionalMoveSettingEncodeDecode(t *testing.T) {
	data, err := EncodeSettings(DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeSettings(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if !got.CenteredDirectionalMove {
		t.Fatalf("default round trip centeredDirectionalMove = %v; want true", got.CenteredDirectionalMove)
	}
	custom := DefaultSettings()
	custom.CenteredDirectionalMove = false
	data, err = EncodeSettings(custom)
	if err != nil {
		t.Fatal(err)
	}
	got, err = DecodeSettings(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if got.CenteredDirectionalMove {
		t.Fatalf("custom round trip centeredDirectionalMove = %v; want false", got.CenteredDirectionalMove)
	}
}

func TestResizeOnDirectionalMoveSettingEncodeDecode(t *testing.T) {
	data, err := EncodeSettings(DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeSettings(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if got.ResizeOnDirectionalMove {
		t.Fatalf("default round trip resizeOnDirectionalMove = %v; want false", got.ResizeOnDirectionalMove)
	}
	custom := DefaultSettings()
	custom.ResizeOnDirectionalMove = true
	data, err = EncodeSettings(custom)
	if err != nil {
		t.Fatal(err)
	}
	got, err = DecodeSettings(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if !got.ResizeOnDirectionalMove {
		t.Fatalf("custom round trip resizeOnDirectionalMove = %v; want true", got.ResizeOnDirectionalMove)
	}
}

func TestHalvesPreserveOtherAxisSizeSettingEncodeDecode(t *testing.T) {
	data, err := EncodeSettings(DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeSettings(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if got.HalvesPreserveOtherAxisSize {
		t.Fatalf("default round trip halvesPreserveOtherAxisSize = %v; want false", got.HalvesPreserveOtherAxisSize)
	}
	custom := DefaultSettings()
	custom.HalvesPreserveOtherAxisSize = true
	data, err = EncodeSettings(custom)
	if err != nil {
		t.Fatal(err)
	}
	got, err = DecodeSettings(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if !got.HalvesPreserveOtherAxisSize {
		t.Fatalf("custom round trip halvesPreserveOtherAxisSize = %v; want true", got.HalvesPreserveOtherAxisSize)
	}
}

func TestCenterHalfCyclesSettingEncodeDecode(t *testing.T) {
	data, err := EncodeSettings(DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeSettings(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if got.CenterHalfCycles {
		t.Fatalf("default round trip centerHalfCycles = %v; want false", got.CenterHalfCycles)
	}
	custom := DefaultSettings()
	custom.CenterHalfCycles = true
	data, err = EncodeSettings(custom)
	if err != nil {
		t.Fatal(err)
	}
	got, err = DecodeSettings(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if !got.CenterHalfCycles {
		t.Fatalf("custom round trip centerHalfCycles = %v; want true", got.CenterHalfCycles)
	}
}

func TestMoveFixedSizeToEdgeDecode(t *testing.T) {
	ok := []struct {
		json string
		want int
	}{
		{`{"version":1}`, 1},
		{`{"version":1,"moveFixedSizeToEdge":0}`, 1},
		{`{"version":1,"moveFixedSizeToEdge":1}`, 1},
		{`{"version":1,"moveFixedSizeToEdge":2}`, 2},
		{`{"version":1,"moveFixedSizeToEdge":3}`, 3},
		{`{"version":1,"moveFixedSizeToEdge":4}`, 4},
	}
	for _, tc := range ok {
		got, err := DecodeSettings(strings.NewReader(tc.json))
		if err != nil {
			t.Fatalf("DecodeSettings(%s): %v", tc.json, err)
		}
		if got.MoveFixedSizeToEdge != tc.want {
			t.Fatalf("DecodeSettings(%s) moveFixedSizeToEdge = %d; want %d", tc.json, got.MoveFixedSizeToEdge, tc.want)
		}
	}
	rejected := []string{
		`{"version":1,"moveFixedSizeToEdge":5}`,
		`{"version":1,"moveFixedSizeToEdge":-1}`,
		`{"version":1,"moveFixedSizeToEdge":null}`,
		`{"version":1,"moveFixedSizeToEdge":1.5}`,
		`{"version":1,"moveFixedSizeToEdge":"2"}`,
		`{"moveFixedSizeToEdge":2}`,
	}
	for _, doc := range rejected {
		_, err := DecodeSettings(strings.NewReader(doc))
		if err == nil || !strings.Contains(err.Error(), "moveFixedSizeToEdge") {
			t.Fatalf("DecodeSettings(%s) err=%v; want rejection naming moveFixedSizeToEdge", doc, err)
		}
	}
}

func TestMoveFixedSizeToEdgeEncodeRoundTrip(t *testing.T) {
	defaults := mustEncode(t, DefaultSettings())
	if got := decodeBytes(t, defaults).MoveFixedSizeToEdge; got != 1 {
		t.Fatalf("default round trip moveFixedSizeToEdge = %d; want 1", got)
	}
	s := DefaultSettings()
	s.MoveFixedSizeToEdge = 4
	data := mustEncode(t, s)
	if !strings.Contains(string(data), `"moveFixedSizeToEdge": 4`) {
		t.Fatalf("encoded settings omit moveFixedSizeToEdge 4:\n%s", data)
	}
	if got := decodeBytes(t, data).MoveFixedSizeToEdge; got != 4 {
		t.Fatalf("round trip moveFixedSizeToEdge = %d; want 4", got)
	}
	// A zero-valued snapshot, as built in code, encodes the default.
	zero := DefaultSettings()
	zero.MoveFixedSizeToEdge = 0
	if got := decodeBytes(t, mustEncode(t, zero)).MoveFixedSizeToEdge; got != 1 {
		t.Fatalf("zero snapshot round trip = %d; want 1", got)
	}
	if _, err := validateSettings(withMoveFixedSizeToEdge(5)); err == nil || !strings.Contains(err.Error(), "moveFixedSizeToEdge") {
		t.Fatalf("validateSettings(5) err=%v; want rejection naming moveFixedSizeToEdge", err)
	}
}

func withMoveFixedSizeToEdge(v int) SettingsSnapshot {
	s := DefaultSettings()
	s.MoveFixedSizeToEdge = v
	return s
}

func TestTileMaxWindowsDecode(t *testing.T) {
	defaults := decodeBytes(t, []byte(`{"version":1}`))
	if defaults.TileRowsMaxWindows != 3 || defaults.TileColumnsMaxWindows != 3 {
		t.Fatalf("omitted tile limits rows=%d columns=%d; want 3", defaults.TileRowsMaxWindows, defaults.TileColumnsMaxWindows)
	}
	tests := []struct {
		json               string
		wantRows, wantCols int
	}{
		{`{"version":1,"tileRowsMaxWindows":2,"tileColumnsMaxWindows":4}`, 2, 4},
		{`{"version":1,"tileRowsMaxWindows":0,"tileColumnsMaxWindows":-5}`, 1, 1},
		{`{"version":1,"tileRowsMaxWindows":1}`, 1, 3},
	}
	for _, tc := range tests {
		got := decodeBytes(t, []byte(tc.json))
		if got.TileRowsMaxWindows != tc.wantRows || got.TileColumnsMaxWindows != tc.wantCols {
			t.Errorf("DecodeSettings(%s) rows=%d columns=%d; want %d and %d", tc.json, got.TileRowsMaxWindows, got.TileColumnsMaxWindows, tc.wantRows, tc.wantCols)
		}
	}
	rejected := []string{
		`{"version":1,"tileRowsMaxWindows":null}`,
		`{"version":1,"tileColumnsMaxWindows":null}`,
		`{"version":1,"tileRowsMaxWindows":1.5}`,
		`{"version":1,"tileColumnsMaxWindows":2.0}`,
		`{"version":1,"tileRowsMaxWindows":"2"}`,
		`{"tileRowsMaxWindows":2}`,
		`{"tileColumnsMaxWindows":2}`,
	}
	for _, doc := range rejected {
		_, err := DecodeSettings(strings.NewReader(doc))
		if err == nil || !(strings.Contains(err.Error(), "tileRowsMaxWindows") || strings.Contains(err.Error(), "tileColumnsMaxWindows")) {
			t.Errorf("DecodeSettings(%s) err=%v; want rejection naming the key", doc, err)
		}
	}
}

func TestTileMaxWindowsEncodeRoundTrip(t *testing.T) {
	s := DefaultSettings()
	s.TileRowsMaxWindows, s.TileColumnsMaxWindows = 5, 2
	data := mustEncode(t, s)
	if !strings.Contains(string(data), `"tileRowsMaxWindows": 5`) || !strings.Contains(string(data), `"tileColumnsMaxWindows": 2`) {
		t.Fatalf("encoded settings omit tile limits:\n%s", data)
	}
	got := decodeBytes(t, data)
	if got.TileRowsMaxWindows != 5 || got.TileColumnsMaxWindows != 2 {
		t.Fatalf("round trip rows=%d columns=%d", got.TileRowsMaxWindows, got.TileColumnsMaxWindows)
	}
	zero := DefaultSettings()
	zero.TileRowsMaxWindows = 0
	if got := decodeBytes(t, mustEncode(t, zero)).TileRowsMaxWindows; got != 1 {
		t.Fatalf("zero tile limit encoded as %d; want clamp to 1", got)
	}
}

func TestTodoSettingsDecodeAndValidate(t *testing.T) {
	defaults, err := DecodeSettings(strings.NewReader(`{"version":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if defaults.Todo || defaults.TodoMode || defaults.TodoApplication != "" ||
		defaults.TodoSidebarWidth != 400 || defaults.TodoSidebarWidthUnit != todoWidthPixels || defaults.TodoSidebarSide != todoSideRight {
		t.Fatalf("todo defaults = %+v", defaults)
	}

	ok := []struct {
		name string
		json string
		want func(SettingsSnapshot) bool
	}{
		{"enabled and on", `{"version":1,"todo":true,"todoMode":true}`, func(s SettingsSnapshot) bool { return s.Todo && s.TodoMode }},
		{"explicit false", `{"version":1,"todo":false}`, func(s SettingsSnapshot) bool { return !s.Todo }},
		{"application", `{"version":1,"todoApplication":"com.example.todo"}`, func(s SettingsSnapshot) bool { return s.TodoApplication == "com.example.todo" }},
		{"zero width", `{"version":1,"todoSidebarWidth":0}`, func(s SettingsSnapshot) bool { return s.TodoSidebarWidth == 0 }},
		{"fractional width", `{"version":1,"todoSidebarWidth":0.25}`, func(s SettingsSnapshot) bool { return s.TodoSidebarWidth == 0.25 }},
		{"percent unit", `{"version":1,"todoSidebarWidthUnit":2}`, func(s SettingsSnapshot) bool { return s.TodoSidebarWidthUnit == todoWidthPercent }},
		{"pixel unit", `{"version":1,"todoSidebarWidthUnit":1}`, func(s SettingsSnapshot) bool { return s.TodoSidebarWidthUnit == todoWidthPixels }},
		{"zero unit selects pixels", `{"version":1,"todoSidebarWidthUnit":0}`, func(s SettingsSnapshot) bool { return s.TodoSidebarWidthUnit == todoWidthPixels }},
		{"left side", `{"version":1,"todoSidebarSide":2}`, func(s SettingsSnapshot) bool { return s.TodoSidebarSide == todoSideLeft }},
		{"right side", `{"version":1,"todoSidebarSide":1}`, func(s SettingsSnapshot) bool { return s.TodoSidebarSide == todoSideRight }},
		{"zero side selects right", `{"version":1,"todoSidebarSide":0}`, func(s SettingsSnapshot) bool { return s.TodoSidebarSide == todoSideRight }},
	}
	// An empty application is the valid "none" value.
	if got, err := DecodeSettings(strings.NewReader(`{"version":1,"todoApplication":""}`)); err != nil || got.TodoApplication != "" {
		t.Fatalf("empty todoApplication = %q, err=%v; want none", got.TodoApplication, err)
	}
	for _, tc := range ok {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DecodeSettings(strings.NewReader(tc.json))
			if err != nil {
				t.Fatalf("DecodeSettings(%s): %v", tc.json, err)
			}
			if !tc.want(got) {
				t.Fatalf("DecodeSettings(%s) = %+v", tc.json, got)
			}
		})
	}

	rejected := []struct {
		json string
		key  string
	}{
		{`{"version":1,"todoApplication":" com.example.todo"}`, "todoApplication"},
		{`{"version":1,"todoApplication":null}`, "todoApplication"},
		{`{"version":1,"todoApplication":42}`, "todoApplication"},
		{`{"version":1,"todoSidebarWidth":-1}`, "todoSidebarWidth"},
		{`{"version":1,"todoSidebarWidth":null}`, "todoSidebarWidth"},
		{`{"version":1,"todoSidebarWidth":"400"}`, "todoSidebarWidth"},
		{`{"version":1,"todoSidebarWidthUnit":3}`, "todoSidebarWidthUnit"},
		{`{"version":1,"todoSidebarWidthUnit":-1}`, "todoSidebarWidthUnit"},
		{`{"version":1,"todoSidebarWidthUnit":null}`, "todoSidebarWidthUnit"},
		{`{"version":1,"todoSidebarWidthUnit":1.5}`, "todoSidebarWidthUnit"},
		{`{"version":1,"todoSidebarSide":3}`, "todoSidebarSide"},
		{`{"version":1,"todoSidebarSide":null}`, "todoSidebarSide"},
		{`{"version":1,"todoMode":"yes"}`, "todoMode"},
		{`{"version":1,"todo":null}`, "todo"},
	}
	for _, tc := range rejected {
		if _, err := DecodeSettings(strings.NewReader(tc.json)); err == nil || !strings.Contains(err.Error(), tc.key) {
			t.Errorf("DecodeSettings(%s) err=%v; want rejection naming %s", tc.json, err, tc.key)
		}
	}
}

func TestTodoSettingsEncodeRoundTrip(t *testing.T) {
	s := DefaultSettings()
	s.Todo = true
	s.TodoMode = true
	s.TodoApplication = "com.example.todo"
	s.TodoSidebarWidth = 30
	s.TodoSidebarWidthUnit = todoWidthPercent
	s.TodoSidebarSide = todoSideLeft
	data := mustEncode(t, s)
	if got := decodeBytes(t, data); !reflect.DeepEqual(got, mustValidated(t, s)) {
		t.Fatalf("round trip = %+v; want %+v", got, s)
	}

	// A zero-valued enum in a snapshot built in code encodes the default.
	zero := DefaultSettings()
	zero.TodoSidebarWidthUnit = 0
	zero.TodoSidebarSide = 0
	got := decodeBytes(t, mustEncode(t, zero))
	if got.TodoSidebarWidthUnit != todoWidthPixels || got.TodoSidebarSide != todoSideRight {
		t.Fatalf("zero enum round trip = unit %d, side %d; want pixels and right", got.TodoSidebarWidthUnit, got.TodoSidebarSide)
	}

	bad := DefaultSettings()
	bad.TodoSidebarSide = 9
	if _, err := EncodeSettings(bad); err == nil || !strings.Contains(err.Error(), "todoSidebarSide") {
		t.Fatalf("EncodeSettings(side 9) err=%v; want rejection naming todoSidebarSide", err)
	}
}

func TestSnapSettingsDecodeAndValidate(t *testing.T) {
	defaults, err := DecodeSettings(strings.NewReader(`{"version":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if !defaults.WindowSnapping || defaults.SnapEdgeMarginTop != 5 || defaults.SnapEdgeMarginBottom != 5 ||
		defaults.SnapEdgeMarginLeft != 5 || defaults.SnapEdgeMarginRight != 5 || defaults.CornerSnapAreaSize != 20 ||
		defaults.ShortEdgeSnapAreaSize != 145 || defaults.SnapBeforeReachingEdges != 0 || defaults.IgnoredSnapAreas != 0 ||
		defaults.SixthsSnapArea || defaults.SnapModifiers != 0 || !defaults.UnsnapRestore ||
		!defaults.UnsnapRestoreFromSizeChange || !defaults.IgnoreDragSnapToo {
		t.Fatalf("snap defaults = %+v", defaults)
	}

	ok := []struct {
		name string
		json string
		want func(SettingsSnapshot) bool
	}{
		{"snapping off", `{"version":1,"windowSnapping":false}`, func(s SettingsSnapshot) bool { return !s.WindowSnapping }},
		{"snapping on", `{"version":1,"windowSnapping":true}`, func(s SettingsSnapshot) bool { return s.WindowSnapping }},
		{"zero margins", `{"version":1,"snapEdgeMarginTop":0,"snapEdgeMarginBottom":0,"snapEdgeMarginLeft":0,"snapEdgeMarginRight":0}`, func(s SettingsSnapshot) bool {
			return s.SnapEdgeMarginTop == 0 && s.SnapEdgeMarginBottom == 0 && s.SnapEdgeMarginLeft == 0 && s.SnapEdgeMarginRight == 0
		}},
		{"fractional margins", `{"version":1,"snapEdgeMarginLeft":2.5}`, func(s SettingsSnapshot) bool { return s.SnapEdgeMarginLeft == 2.5 }},
		{"zero corner and short edge", `{"version":1,"cornerSnapAreaSize":0,"shortEdgeSnapAreaSize":0}`, func(s SettingsSnapshot) bool {
			return s.CornerSnapAreaSize == 0 && s.ShortEdgeSnapAreaSize == 0
		}},
		{"early distance", `{"version":1,"snapBeforeReachingEdges":12.5}`, func(s SettingsSnapshot) bool { return s.SnapBeforeReachingEdges == 12.5 }},
		{"all twelve areas ignored", `{"version":1,"ignoredSnapAreas":4095}`, func(s SettingsSnapshot) bool { return s.IgnoredSnapAreas == 4095 }},
		{"one ignored area", `{"version":1,"ignoredSnapAreas":1}`, func(s SettingsSnapshot) bool { return s.IgnoredSnapAreas == 1 }},
		{"sixths", `{"version":1,"sixthsSnapArea":true}`, func(s SettingsSnapshot) bool { return s.SixthsSnapArea }},
		{"shift and control", `{"version":1,"snapModifiers":393216}`, func(s SettingsSnapshot) bool { return s.SnapModifiers == 393216 }},
		{"caps lock bit", `{"version":1,"snapModifiers":65536}`, func(s SettingsSnapshot) bool { return s.SnapModifiers == 65536 }},
		{"whole device-independent mask", `{"version":1,"snapModifiers":4294901760}`, func(s SettingsSnapshot) bool { return s.SnapModifiers == 0xffff0000 }},
		{"restore off", `{"version":1,"unsnapRestore":false,"unsnapRestoreFromSizeChange":false}`, func(s SettingsSnapshot) bool {
			return !s.UnsnapRestore && !s.UnsnapRestoreFromSizeChange
		}},
		{"drag snap too off", `{"version":1,"ignoreDragSnapToo":false}`, func(s SettingsSnapshot) bool { return !s.IgnoreDragSnapToo }},
		{"full ignore empty", `{"version":1,"fullIgnoreBundleIds":[]}`, func(s SettingsSnapshot) bool {
			return s.FullIgnoreBundleIds != nil && len(s.FullIgnoreBundleIds) == 0
		}},
		{"full ignore custom", `{"version":1,"fullIgnoreBundleIds":["com.example.app","com.example.tool"]}`, func(s SettingsSnapshot) bool {
			return reflect.DeepEqual(s.FullIgnoreBundleIds, []string{"com.example.app", "com.example.tool"})
		}},
		{"obtain window off", `{"version":1,"obtainWindowOnClick":false}`, func(s SettingsSnapshot) bool { return !s.ObtainWindowOnClick }},
		{"haptic on", `{"version":1,"hapticFeedbackOnSnap":true}`, func(s SettingsSnapshot) bool { return s.HapticFeedbackOnSnap }},
	}
	for _, tc := range ok {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DecodeSettings(strings.NewReader(tc.json))
			if err != nil {
				t.Fatalf("DecodeSettings(%s): %v", tc.json, err)
			}
			if !tc.want(got) {
				t.Fatalf("DecodeSettings(%s) = %+v", tc.json, got)
			}
		})
	}

	rejected := []struct {
		json string
		key  string
	}{
		{`{"version":1,"windowSnapping":null}`, "windowSnapping"},
		{`{"version":1,"windowSnapping":"yes"}`, "windowSnapping"},
		{`{"version":1,"sixthsSnapArea":null}`, "sixthsSnapArea"},
		{`{"version":1,"unsnapRestore":null}`, "unsnapRestore"},
		{`{"version":1,"unsnapRestoreFromSizeChange":1}`, "unsnapRestoreFromSizeChange"},
		{`{"version":1,"ignoreDragSnapToo":null}`, "ignoreDragSnapToo"},
		{`{"version":1,"fullIgnoreBundleIds":null}`, "fullIgnoreBundleIds"},
		{`{"version":1,"fullIgnoreBundleIds":"com.example"}`, "fullIgnoreBundleIds"},
		{`{"version":1,"fullIgnoreBundleIds":[1]}`, "fullIgnoreBundleIds"},
		{`{"version":1,"fullIgnoreBundleIds":[""]}`, "fullIgnoreBundleIds"},
		{`{"version":1,"fullIgnoreBundleIds":[" com.example"]}`, "fullIgnoreBundleIds"},
		{`{"version":1,"fullIgnoreBundleIds":["com.example","com.example"]}`, "fullIgnoreBundleIds"},
		{`{"version":1,"obtainWindowOnClick":null}`, "obtainWindowOnClick"},
		{`{"version":1,"hapticFeedbackOnSnap":"yes"}`, "hapticFeedbackOnSnap"},
		{`{"version":1,"snapEdgeMarginTop":-1}`, "snapEdgeMarginTop"},
		{`{"version":1,"snapEdgeMarginBottom":null}`, "snapEdgeMarginBottom"},
		{`{"version":1,"snapEdgeMarginLeft":"5"}`, "snapEdgeMarginLeft"},
		{`{"version":1,"snapEdgeMarginRight":-0.5}`, "snapEdgeMarginRight"},
		{`{"version":1,"cornerSnapAreaSize":-1}`, "cornerSnapAreaSize"},
		{`{"version":1,"cornerSnapAreaSize":null}`, "cornerSnapAreaSize"},
		{`{"version":1,"shortEdgeSnapAreaSize":-20}`, "shortEdgeSnapAreaSize"},
		{`{"version":1,"shortEdgeSnapAreaSize":"145"}`, "shortEdgeSnapAreaSize"},
		{`{"version":1,"snapBeforeReachingEdges":-1}`, "snapBeforeReachingEdges"},
		{`{"version":1,"snapBeforeReachingEdges":null}`, "snapBeforeReachingEdges"},
		{`{"version":1,"ignoredSnapAreas":4096}`, "ignoredSnapAreas"},
		{`{"version":1,"ignoredSnapAreas":-1}`, "ignoredSnapAreas"},
		{`{"version":1,"ignoredSnapAreas":1.5}`, "ignoredSnapAreas"},
		{`{"version":1,"ignoredSnapAreas":null}`, "ignoredSnapAreas"},
		{`{"version":1,"snapModifiers":1}`, "snapModifiers"},
		{`{"version":1,"snapModifiers":131073}`, "snapModifiers"},
		{`{"version":1,"snapModifiers":-65536}`, "snapModifiers"},
		{`{"version":1,"snapModifiers":null}`, "snapModifiers"},
	}
	for _, tc := range rejected {
		if _, err := DecodeSettings(strings.NewReader(tc.json)); err == nil || !strings.Contains(err.Error(), tc.key) {
			t.Errorf("DecodeSettings(%s) err=%v; want rejection naming %s", tc.json, err, tc.key)
		}
	}

	// These keys are versioned-only, so a legacy document that contains one is rejected.
	for _, key := range []string{"windowSnapping", "snapEdgeMarginTop", "ignoredSnapAreas", "unsnapRestore"} {
		if _, err := DecodeSettings(strings.NewReader(`{"` + key + `":1}`)); err == nil {
			t.Errorf("legacy document with %s was accepted", key)
		}
	}
}

func TestSnapSettingsEncodeRoundTrip(t *testing.T) {
	s := DefaultSettings()
	s.WindowSnapping = false
	s.SnapEdgeMarginTop = 0
	s.SnapEdgeMarginBottom = 7.5
	s.SnapEdgeMarginLeft = 12
	s.SnapEdgeMarginRight = 3
	s.CornerSnapAreaSize = 40
	s.ShortEdgeSnapAreaSize = 0
	s.SnapBeforeReachingEdges = 9
	s.IgnoredSnapAreas = int(snapOptTop | snapOptBottomLeftShort)
	s.SixthsSnapArea = true
	s.SnapModifiers = 0x60000 // Shift and Control
	s.UnsnapRestore = false
	s.UnsnapRestoreFromSizeChange = false
	s.IgnoreDragSnapToo = false
	data := mustEncode(t, s)
	if got := decodeBytes(t, data); !reflect.DeepEqual(got, mustValidated(t, s)) {
		t.Fatalf("round trip = %+v; want %+v", got, s)
	}
	if got := decodeBytes(t, mustEncode(t, DefaultSettings())); !reflect.DeepEqual(got, mustValidated(t, DefaultSettings())) {
		t.Fatalf("default round trip = %+v", got)
	}

	for _, tc := range []struct {
		name   string
		mutate func(*SettingsSnapshot)
		key    string
	}{
		{"negative margin", func(s *SettingsSnapshot) { s.SnapEdgeMarginLeft = -1 }, "snapEdgeMarginLeft"},
		{"NaN corner", func(s *SettingsSnapshot) { s.CornerSnapAreaSize = math.NaN() }, "cornerSnapAreaSize"},
		{"infinite early distance", func(s *SettingsSnapshot) { s.SnapBeforeReachingEdges = math.Inf(1) }, "snapBeforeReachingEdges"},
		{"unknown area bit", func(s *SettingsSnapshot) { s.IgnoredSnapAreas = 1 << 12 }, "ignoredSnapAreas"},
		{"negative snap modifiers", func(s *SettingsSnapshot) { s.SnapModifiers = -1 }, "snapModifiers"},
		{"device-dependent modifier bit", func(s *SettingsSnapshot) { s.SnapModifiers = 1 }, "snapModifiers"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := DefaultSettings()
			tc.mutate(&bad)
			if _, err := EncodeSettings(bad); err == nil || !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("EncodeSettings err=%v; want rejection naming %s", err, tc.key)
			}
		})
	}
}

func TestFootprintSettingsDecodeValidateEncode(t *testing.T) {
	defaults, err := DecodeSettings(strings.NewReader(`{"version":1}`))
	if err != nil {
		t.Fatal(err)
	}
	// Alpha and border are unset, so their effective values come from footprintBlur.
	if defaults.FootprintAlpha != nil || defaults.FootprintBorderWidth != nil || defaults.FootprintColor != nil ||
		!defaults.FootprintFade || defaults.FootprintBlur || defaults.BlurAppearance != blurAppearanceSystem {
		t.Fatalf("footprint defaults = %+v", defaults)
	}

	ok := []struct {
		name string
		json string
		want func(SettingsSnapshot) bool
	}{
		{"alpha zero", `{"version":1,"footprintAlpha":0}`, func(s SettingsSnapshot) bool { return s.FootprintAlpha != nil && *s.FootprintAlpha == 0 }},
		{"alpha one", `{"version":1,"footprintAlpha":1}`, func(s SettingsSnapshot) bool { return s.FootprintAlpha != nil && *s.FootprintAlpha == 1 }},
		{"border zero", `{"version":1,"footprintBorderWidth":0}`, func(s SettingsSnapshot) bool {
			return s.FootprintBorderWidth != nil && *s.FootprintBorderWidth == 0
		}},
		{"blur keys", `{"version":1,"footprintFade":false,"footprintBlur":true,"blurAppearance":1}`, func(s SettingsSnapshot) bool {
			return !s.FootprintFade && s.FootprintBlur && s.BlurAppearance == blurAppearanceLight
		}},
		{"blur appearance dark", `{"version":1,"blurAppearance":2}`, func(s SettingsSnapshot) bool { return s.BlurAppearance == blurAppearanceDark }},
		{"color", `{"version":1,"footprintColor":{"red":0.2,"green":0.4,"blue":0.6,"alpha":1}}`, func(s SettingsSnapshot) bool {
			return s.FootprintColor != nil && *s.FootprintColor == footprintColor{Red: 0.2, Green: 0.4, Blue: 0.6, Alpha: 1}
		}},
	}
	for _, tc := range ok {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DecodeSettings(strings.NewReader(tc.json))
			if err != nil {
				t.Fatalf("DecodeSettings(%s): %v", tc.json, err)
			}
			if !tc.want(got) {
				t.Fatalf("DecodeSettings(%s) = %+v", tc.json, got)
			}
		})
	}

	rejected := []struct {
		json string
		key  string
	}{
		{`{"version":1,"footprintAlpha":1.5}`, "footprintAlpha"},
		{`{"version":1,"footprintAlpha":-0.1}`, "footprintAlpha"},
		{`{"version":1,"footprintAlpha":null}`, "footprintAlpha"},
		{`{"version":1,"footprintAlpha":"0.3"}`, "footprintAlpha"},
		{`{"version":1,"footprintBorderWidth":-1}`, "footprintBorderWidth"},
		{`{"version":1,"footprintBorderWidth":null}`, "footprintBorderWidth"},
		{`{"version":1,"footprintColor":null}`, "footprintColor"},
		{`{"version":1,"footprintFade":null}`, "footprintFade"},
		{`{"version":1,"footprintBlur":"yes"}`, "footprintBlur"},
		{`{"version":1,"blurAppearance":3}`, "blurAppearance"},
		{`{"version":1,"blurAppearance":-1}`, "blurAppearance"},
		{`{"version":1,"blurAppearance":null}`, "blurAppearance"},
		{`{"version":1,"footprintColor":[]}`, "footprintColor"},
		{`{"version":1,"footprintColor":{"red":0,"green":0,"blue":0}}`, "footprintColor.alpha"},
		{`{"version":1,"footprintColor":{"red":0,"green":0,"alpha":1}}`, "footprintColor.blue"},
		{`{"version":1,"footprintColor":{"red":1.5,"green":0,"blue":0,"alpha":1}}`, "footprintColor.red"},
		{`{"version":1,"footprintColor":{"red":0,"green":0,"blue":0,"alpha":-1}}`, "footprintColor.alpha"},
		{`{"version":1,"footprintColor":{"red":0,"green":0,"blue":0,"alpha":1,"hue":1}}`, "hue"},
	}
	for _, tc := range rejected {
		if _, err := DecodeSettings(strings.NewReader(tc.json)); err == nil || !strings.Contains(err.Error(), tc.key) {
			t.Errorf("DecodeSettings(%s) err=%v; want rejection naming %s", tc.json, err, tc.key)
		}
	}
	for _, key := range []string{"footprintAlpha", "footprintBorderWidth", "footprintColor", "footprintFade", "footprintBlur", "blurAppearance"} {
		if _, err := DecodeSettings(strings.NewReader(`{"` + key + `":1}`)); err == nil {
			t.Errorf("legacy document with %s was accepted", key)
		}
	}

	s := DefaultSettings()
	s.FootprintAlpha = footprintFloat(0.75)
	s.FootprintBorderWidth = footprintFloat(0)
	s.FootprintColor = &footprintColor{Red: 0.1, Green: 0.5, Blue: 1, Alpha: 0.5}
	s.FootprintFade = false
	s.FootprintBlur = true
	s.BlurAppearance = blurAppearanceDark
	data := mustEncode(t, s)
	if got := decodeBytes(t, data); !reflect.DeepEqual(got, mustValidated(t, s)) {
		t.Fatalf("footprint round trip = %+v; want %+v", got, s)
	}
	if got := decodeBytes(t, mustEncode(t, DefaultSettings())); !reflect.DeepEqual(got, mustValidated(t, DefaultSettings())) {
		t.Fatalf("default round trip = %+v", got)
	}

	// Unset alpha and border are omitted, as upstream stores no value for them.
	if strings.Contains(string(mustEncode(t, DefaultSettings())), `"footprintAlpha"`) {
		t.Fatal("unset footprintAlpha was written")
	}

	for _, tc := range []struct {
		name   string
		mutate func(*SettingsSnapshot)
		key    string
	}{
		{"alpha above one", func(s *SettingsSnapshot) { s.FootprintAlpha = footprintFloat(1.01) }, "footprintAlpha"},
		{"NaN alpha", func(s *SettingsSnapshot) { s.FootprintAlpha = footprintFloat(math.NaN()) }, "footprintAlpha"},
		{"negative border", func(s *SettingsSnapshot) { s.FootprintBorderWidth = footprintFloat(-1) }, "footprintBorderWidth"},
		{"infinite border", func(s *SettingsSnapshot) { s.FootprintBorderWidth = footprintFloat(math.Inf(1)) }, "footprintBorderWidth"},
		{"blur appearance 3", func(s *SettingsSnapshot) { s.BlurAppearance = 3 }, "blurAppearance"},
		{"red above one", func(s *SettingsSnapshot) { s.FootprintColor = &footprintColor{Red: 2, Alpha: 1} }, "footprintColor.red"},
		{"NaN blue", func(s *SettingsSnapshot) { s.FootprintColor = &footprintColor{Blue: math.NaN(), Alpha: 1} }, "footprintColor.blue"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := DefaultSettings()
			tc.mutate(&bad)
			if _, err := EncodeSettings(bad); err == nil || !strings.Contains(err.Error(), tc.key) {
				t.Fatalf("EncodeSettings err=%v; want rejection naming %s", err, tc.key)
			}
		})
	}
}

func TestFullIgnoreBundleIdsDefaults(t *testing.T) {
	want := []string{"com.install4j", "com.mathworks.matlab", "com.live2d.cubism.CECubismEditorApp", "com.aquafold.datastudio.DataStudio", "com.adobe.illustrator", "com.adobe.AfterEffects"}
	if got := DefaultSettings().FullIgnoreBundleIds; !reflect.DeepEqual(got, want) {
		t.Fatalf("default fullIgnoreBundleIds = %v; want upstream's list in upstream's order", got)
	}
	got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.FullIgnoreBundleIds, want) || !got.ObtainWindowOnClick || got.HapticFeedbackOnSnap {
		t.Fatalf("absent keys = %v obtain %v haptic %v; want the upstream list, obtain on, haptic off",
			got.FullIgnoreBundleIds, got.ObtainWindowOnClick, got.HapticFeedbackOnSnap)
	}
	// Each default is a fresh slice, so one snapshot cannot change another.
	a := DefaultSettings()
	a.FullIgnoreBundleIds[0] = "changed"
	if DefaultSettings().FullIgnoreBundleIds[0] != "com.install4j" {
		t.Fatal("DefaultSettings shares its fullIgnoreBundleIds slice")
	}
}

func TestFullIgnoreBundleIdsEncodeKeepsEmptyAndOrder(t *testing.T) {
	s := DefaultSettings()
	s.FullIgnoreBundleIds = []string{}
	data := mustEncode(t, s)
	if !strings.Contains(string(data), `"fullIgnoreBundleIds": []`) {
		t.Fatalf("empty list not encoded as []: %s", data)
	}
	if got := decodeBytes(t, data).FullIgnoreBundleIds; got == nil || len(got) != 0 {
		t.Fatalf("empty list decoded as %v; want a non-nil empty list", got)
	}

	s.FullIgnoreBundleIds = []string{"com.zeta", "com.alpha"}
	s.ObtainWindowOnClick = false
	s.HapticFeedbackOnSnap = true
	if got := decodeBytes(t, mustEncode(t, s)); !reflect.DeepEqual(got, mustValidated(t, s)) {
		t.Fatalf("round trip = %+v; want %+v", got, s)
	}
}
