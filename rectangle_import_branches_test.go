package main

import (
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
	"testing/iotest"
)

// Every conversion reports an unusable value as a skipped note, keeps this
// project's default for that setting, and imports the rest of the file.
func TestRectangleImportSkipsMalformedPreferences(t *testing.T) {
	for _, tc := range []struct {
		key, value, message string
	}{
		{"skipGapTopEdge", `{}`, "missing bool member"},
		{"skipGapTopEdge", `{"bool":null}`, "missing bool member"},
		{"skipGapTopEdge", `[true]`, "must be a JSON object"},
		{"skipGapTopEdge", `{"bool":"yes"}`, "skipGapTopEdge"},
		{"screenEdgeGapTopNotch", `{"int":3}`, "missing double or float member"},
		{"enhancedUI", `{}`, "missing int member"},
		{"enhancedUI", `{"int":1.5}`, "int member is not an integer"},
		{"moveCursor", `{}`, "missing int member"},
		{"moveCursor", `{"int":3}`, "optional bool value 3"},
		{"subsequentExecutionMode", `{}`, "missing int member"},
		{"subsequentExecutionMode", `{"int":7}`, "unknown subsequentExecutionMode value 7"},
		{"blurAppearance", `{}`, "missing int member"},
		{"blurAppearance", `{"int":3}`, "blurAppearance value 3"},
		{"doubleClickTitleBar", `{}`, "missing int member"},
		{"doubleClickTitleBar", `{"int":100000}`, "names no action"},
		{"disabledApps", `{}`, "missing string member"},
		{"disabledApps", `{"string":4}`, "string member is not a string"},
		{"disabledApps", `{"string":"null"}`, "JSON array of bundle identifiers"},
		{"disabledApps", `{"string":"{}"}`, "JSON array of bundle identifiers"},
		{"todoApplication", `{"string":4}`, "string member is not a string"},
		{"landscapeSnapAreas", `{"string":4}`, "string member is not a string"},
		{"landscapeSnapAreas", `{"string":"nonsense"}`, "defaults.landscapeSnapAreas"},
		{"footprintColor", `{"string":4}`, "string member is not a string"},
		{"footprintColor", `{"string":"nonsense"}`, "JSON color object"},
		{"footprintColor", `{"string":"{\"red\":1,\"green\":1}"}`, "red, green and blue"},
		{"footprintColor", `{"string":"{\"red\":2,\"green\":0,\"blue\":0}"}`, "red"},
		{"newWindowAction", `{"string":4}`, "string member is not a string"},
		{"newWindowAction", `{"string":"tileAll"}`, "names no single-window action"},
		{"screensOrderedByX", `{"int":9}`, "screensOrderedByX"},
	} {
		t.Run(tc.key+" "+tc.value, func(t *testing.T) {
			settings, notes := importRectangleString(t, rectangleExport("",
				fmt.Sprintf(`%q:%s,"todoMode":{"bool":true}`, tc.key, tc.value)))
			note, ok := findRectangleNote(notes, importNoteSkipped, "defaults."+tc.key)
			if !ok {
				t.Fatalf("no skipped note for %s: %+v", tc.key, notes)
			}
			if tc.key != "landscapeSnapAreas" && !strings.Contains(note.Message, tc.message) {
				t.Errorf("message = %q; want it to contain %q", note.Message, tc.message)
			}
			if !settings.TodoMode {
				t.Error("the valid preference beside the malformed one was not imported")
			}
		})
	}
}

// An unset upstream value keeps this project's default without a skipped note.
func TestRectangleImportUnsetValuesKeepDefaults(t *testing.T) {
	base, _ := importRectangleString(t, rectangleExport("", ""))
	for _, tc := range []struct{ key, value string }{
		{"moveCursor", `{"int":0}`},
		{"doubleClickTitleBar", `{"int":0}`},
		{"todoApplication", `{}`},
		{"todoApplication", `{"string":""}`},
		{"landscapeSnapAreas", `{}`},
		{"footprintColor", `{}`},
		{"newWindowAction", `{}`},
		{"newWindowAction", `{"string":""}`},
	} {
		t.Run(tc.key+" "+tc.value, func(t *testing.T) {
			settings, notes := importRectangleString(t, rectangleExport("", fmt.Sprintf(`%q:%s`, tc.key, tc.value)))
			if note, ok := findRectangleNote(notes, importNoteSkipped, "defaults."+tc.key); ok {
				t.Errorf("unexpected skipped note: %+v", note)
			}
			if !reflect.DeepEqual(settings, base) {
				t.Errorf("settings differ from an import without %s", tc.key)
			}
		})
	}
}

// A malformed value that only steers a decision counts as false.
func TestRectangleImportBoolDecisionFailsClosed(t *testing.T) {
	for _, value := range []string{`7`, `{}`, `{"bool":"true"}`, `{"bool":null}`} {
		settings, _ := importRectangleString(t, rectangleExport(
			`"leftHalf":{"keyCode":123,"modifierFlags":0}`, `"allowAnyShortcut":`+value))
		if settings.AllowAnyShortcut {
			t.Errorf("allowAnyShortcut %s imported as true", value)
		}
		if !reflect.DeepEqual(settings.Shortcuts, DefaultSettings().Shortcuts) {
			t.Errorf("allowAnyShortcut %s let a modifier-less shortcut in", value)
		}
	}
}

func TestRectangleImportAppShortcutBranches(t *testing.T) {
	const controlOption = 1<<18 | 1<<19
	for _, tc := range []struct {
		name, shortcut, defaults string
		kind, message            string
		want                     *Shortcut
	}{
		{name: "not an object", shortcut: `7`, kind: importNoteSkipped, message: "must be an object"},
		{name: "missing flags", shortcut: `{"keyCode":11}`, kind: importNoteSkipped, message: "integer keyCode and modifierFlags"},
		{name: "key without a name", shortcut: `{"keyCode":200,"modifierFlags":786432}`, kind: importNoteSkipped, message: "keyCode 200 has no key name"},
		{name: "no modifier", shortcut: `{"keyCode":11,"modifierFlags":0}`, kind: importNoteSkipped, message: "no Shift, Control, Option or Command"},
		{name: "no modifier allowed", shortcut: `{"keyCode":11,"modifierFlags":0}`,
			defaults: `"allowAnyShortcut":{"bool":true}`, kind: importNoteImported,
			want: &Shortcut{Key: "B", Modifiers: []string{}}},
		{name: "bare mouse button", shortcut: fmt.Sprintf(`{"keyCode":%d,"modifierFlags":0}`, mouseButtonKeyCodeBase+3),
			kind: importNoteImported, want: &Shortcut{Key: "Button4", Modifiers: []string{}}},
		{name: "bound", shortcut: fmt.Sprintf(`{"keyCode":46,"modifierFlags":%d}`, controlOption), kind: importNoteImported,
			want: &Shortcut{Key: "M", Modifiers: []string{"Control", "Option"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings, notes := importRectangleString(t, rectangleExport(`"toggleTodo":`+tc.shortcut, tc.defaults))
			note, ok := findRectangleNote(notes, tc.kind, "shortcuts.toggleTodo")
			if !ok || !strings.Contains(note.Message, tc.message) {
				t.Fatalf("want a %s note containing %q; notes %+v", tc.kind, tc.message, notes)
			}
			want := tc.want
			if want == nil {
				want = DefaultSettings().TodoToggleShortcut
			}
			if !reflect.DeepEqual(settings.TodoToggleShortcut, want) {
				t.Errorf("toggleTodo = %+v; want %+v", settings.TodoToggleShortcut, want)
			}
		})
	}
}

// Modifier bits this project cannot bind are reported for an app shortcut just
// as they are for an action shortcut, so an import never drops one silently.
func TestRectangleImportWarnsOnIgnoredModifierBits(t *testing.T) {
	const flags = 1<<18 | 1<<19 | 1<<23 // Control, Option and Fn.
	for _, name := range []string{"leftHalf", "toggleTodo", "reflowTodo", "toggleStackBadge"} {
		t.Run(name, func(t *testing.T) {
			_, notes := importRectangleString(t, rectangleExport(
				fmt.Sprintf(`%q:{"keyCode":46,"modifierFlags":%d}`, name, flags), ""))
			note, ok := findRectangleNote(notes, importNoteWarning, "shortcuts."+name)
			if !ok || !strings.Contains(note.Message, "0x800000") {
				t.Fatalf("no warning naming the ignored bits: %+v", notes)
			}
		})
	}
}

func TestRectangleImportCommandErrors(t *testing.T) {
	_, _, err := ImportRectangleConfig(iotest.ErrReader(io.ErrUnexpectedEOF))
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("read error = %v", err)
	}
	for _, input := range []string{`null`, `[]`, `{"shortcuts":null}`, `{"defaults":3}`, `{} {}`} {
		if _, notes, err := ImportRectangleConfig(strings.NewReader(input)); err == nil || notes != nil {
			t.Errorf("input %s: notes %v, error %v; want an error and no notes", input, notes, err)
		}
	}
	if err := runRectangleImport(t.TempDir()+"/missing.json", io.Discard, io.Discard); err == nil {
		t.Error("a missing file was imported")
	}
	err = runRectangleImport("testdata/rectangle_config_basic.json", failingWriter{}, io.Discard)
	if !errors.Is(err, io.ErrClosedPipe) {
		t.Errorf("write error = %v", err)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }
