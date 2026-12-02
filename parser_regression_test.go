package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Regression tests for defects the fuzz targets found in the input parsers.

func TestTitleBarActionAliasStoredCanonicallyAndExports(t *testing.T) {
	s, err := DecodeSettings(strings.NewReader(`{"version":1,"doubleClickTitleBar":"max"}`))
	require.NoError(t, err)
	require.Equalf(t, string("maximize"), s.DoubleClickTitleBar, "doubleClickTitleBar=%q", s.DoubleClickTitleBar)
	{
		_, _, err := ExportRectangleConfig(s)
		require.NoErrorf(t, err, "export: %v", err)
	}
}

func TestRectangleImportIgnoresOtherSpellingsOfAnAction(t *testing.T) {
	chord := `{"keyCode":123,"modifierFlags":786432}`
	settings, notes := importRectangleString(t, rectangleExport(
		`"leftHalf":`+chord+`,"left-half":`+chord+`,"LeftHalf":`+chord+`,"max":`+chord+`,"Restore":`+chord, ""))
	if len(settings.Shortcuts) != 1 || settings.Shortcuts[0].Action != "left-half" {
		t.Fatalf("shortcuts=%+v", settings.Shortcuts)
	}
	for _, name := range []string{"left-half", "LeftHalf", "max", "Restore"} {
		{
			_, ok := findRectangleNote(notes, importNoteUnsupported, "shortcuts."+name)
			assert.Truef(t, ok, "no unsupported note for %s: %+v", name, notes)
		}
	}
}

func TestRectangleActionForAcceptsEveryUpstreamSpelling(t *testing.T) {
	for _, u := range upstreamWindowActions {
		if u.CLI == "" {
			continue
		}
		{
			name, _, _, ok := rectangleActionFor(u.Upstream)
			if !ok || name != u.CLI {
				t.Errorf("%s resolved to %q, %v; want %q", u.Upstream, name, ok, u.CLI)
			}
		}
	}
}

func TestRectangleImportCapsOneActionCycle(t *testing.T) {
	var entries []string
	for _, def := range ActionList() {
		if def.kind == kindMultiWindow || def.kind == kindStackCycle || def.kind == kindTodo {
			continue
		}
		if len(entries) == rectangleMaxCycleActions+2 {
			break
		}
		entries = append(entries, fmt.Sprintf(`%q:{"keyCode":123,"modifierFlags":786432}`, rectangleUpstreamName(def.Name)))
	}
	settings, notes := importRectangleString(t, rectangleExport(strings.Join(entries, ","), ""))
	if len(settings.Shortcuts) != 1 || len(settings.Shortcuts[0].Actions) != rectangleMaxCycleActions {
		t.Fatalf("shortcuts=%+v", settings.Shortcuts)
	}
	skipped := 0
	for _, note := range notes {
		if note.Kind == importNoteSkipped && strings.Contains(note.Message, "action cycle holds at most") {
			skipped++
		}
	}
	require.Equalf(t, 2, skipped, "skipped %d actions: %+v", skipped, notes)
}

func TestNamesIgnoreCaseForASCIIOnly(t *testing.T) {
	for _, doc := range []string{
		`{"version":1,"shortcuts":[{"key":"ſpace","modifiers":["control"],"action":"maximize"}]}`,
		`{"version":1,"shortcuts":[{"key":"rıght","modifiers":["control"],"action":"maximize"}]}`,
		`{"version":1,"shortcuts":[{"key":"M","modifiers":["control"],"action":"maxİmize"}]}`,
		`{"version":1,"newWindowAction":"maxİmize"}`,
		`{"version":1,"landscapeSnapAreas":{"top":{"action":"maxİmize"}}}`,
	} {
		{
			_, err := DecodeSettings(strings.NewReader(doc))
			require.Errorf(t, err, "accepted %s", doc)
		}
	}
	{
		_, err := ParseURL("rectangle://execute-taſk?name=ignore-app")
		require.Error(t, err, "accepted a look-alike URL host")
	}
	{
		_, err := ParseURL("rectangle://EXECUTE-Task?name=ignore-app")
		assert.NoErrorf(t, err, "ASCII case: %v", err)
	}
}

func TestExportSinceZeroTimeStillFilters(t *testing.T) {
	f, err := parseExportFilter([]string{"--since", "0001-01-01T00:00:00Z"}, time.Now())
	if err != nil || !f.active() {
		t.Fatalf("filter=%+v err=%v", f, err)
	}
	data := []byte(`{"time":"2026-01-02T03:04:05Z","status":"failed"}` + "\nnot a record\n")
	{
		got := filterDiagnostics(data, f)
		if bytes.Contains(got, []byte("not a record")) || !bytes.Contains(got, []byte("failed")) {
			t.Fatalf("filtered %q", got)
		}
	}
}

func TestLoginItemPlistKeepsCarriageReturns(t *testing.T) {
	const program = "/tmp/a\r\nb\rc"
	data, err := encodeLoginItemPlist("com.example.label", []string{program}, "/tmp/out", "/tmp/err")
	require.NoError(t, err)
	{
		got, err := loginItemProgram(data)
		if err != nil || got != program {
			t.Fatalf("program %q, %v", got, err)
		}
	}
}
