package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// richRoundTripSettings loads the rich fixture and sets the fields it does not
// cover, so the round trip exercises every persisted group of settings.
func richRoundTripSettings(t *testing.T) SettingsSnapshot {
	t.Helper()
	f, err := os.Open(rectangleRichSettingsPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	s, err := DecodeSettings(f)
	if err != nil {
		t.Fatalf("decode %s: %v", rectangleRichSettingsPath, err)
	}
	s.AllowAnyShortcut = true
	s.DoubleClickTitleBar = "maximize"
	s.DoubleClickTitleBarRestore = true
	s.DoubleClickTitleBarIgnoredApps = []string{"com.example.gamma"}
	s.DoubleClickToolBarIgnoredApps = []string{"com.example.delta"}
	s.GreenButtonOverride = true
	s.NewWindowAction = "left-half"
	s.CyclingOverlapOffsetSize = 12
	s.CyclingOverlapMaxCascade = 3
	s.StackSameSizeOnly = true
	s.Todo = true
	s.TodoMode = true
	s.TodoApplication = "com.example.todo"
	s.TodoSidebarWidth = 30
	s.TodoSidebarWidthUnit = todoWidthPercent
	s.TodoSidebarSide = todoSideLeft
	s.TodoToggleShortcut = &Shortcut{Key: "T", Modifiers: []string{"Control", "Option"}}
	s.TodoReflowShortcut = &Shortcut{Key: "R", Modifiers: []string{"Control", "Option", "Shift"}}
	return mustValidated(t, s)
}

// jsonFieldNames returns the JSON keys of a struct type's exported fields.
func jsonFieldNames(typ reflect.Type) map[string]bool {
	names := make(map[string]bool)
	for i := 0; i < typ.NumField(); i++ {
		tag := strings.Split(typ.Field(i).Tag.Get("json"), ",")[0]
		if tag != "" && tag != "-" {
			names[tag] = true
		}
	}
	return names
}

// Every SettingsSnapshot key must be written by the versioned document, or a
// save through WriteSettingsFile would silently drop it.
func TestVersionedDocumentCarriesEverySnapshotField(t *testing.T) {
	doc := jsonFieldNames(reflect.TypeOf(versionedSettingsDocument{}))
	for name := range jsonFieldNames(reflect.TypeOf(SettingsSnapshot{})) {
		if !doc[name] {
			t.Errorf("SettingsSnapshot key %q is not written by versionedSettingsDocument", name)
		}
	}
}

// load -> change disabledApps -> WriteSettingsFile -> load must change nothing
// except disabledApps.
func TestDisabledAppsWriteRoundTripKeepsOtherFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	initial := richRoundTripSettings(t)
	if err := WriteSettingsFile(path, initial); err != nil {
		t.Fatal(err)
	}
	loaded, err := loadListenerConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(loaded, initial) {
		t.Fatalf("first round trip changed settings:\n got %+v\nwant %+v", loaded, initial)
	}

	changed := loaded
	changed.DisabledApps = []string{"com.example.alpha", "com.example.new"}
	if err := WriteSettingsFile(path, changed); err != nil {
		t.Fatal(err)
	}
	reloaded, err := loadListenerConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	want := initial
	want.DisabledApps = changed.DisabledApps
	if !reflect.DeepEqual(reloaded, want) {
		t.Fatalf("disabledApps write changed other fields:\n got %+v\nwant %+v", reloaded, want)
	}
}

// A legacy (unversioned) document loads, and saving it writes the versioned
// form, which is the documented migration. Its values must survive intact.
func TestDisabledAppsWriteMigratesLegacyDocument(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.json")
	legacy := `{
  "shortcuts": [{"key": "Left", "modifiers": ["Control", "Option"], "action": "left-half"}],
  "repeatedMaximizeRestoresPrevious": true,
  "subsequentExecutionMode": "across-monitor"
}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := loadListenerConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	changed := before
	changed.DisabledApps = []string{"com.example.legacy"}
	if err := WriteSettingsFile(path, changed); err != nil {
		t.Fatal(err)
	}
	after, err := loadListenerConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(after, changed) {
		t.Fatalf("legacy migration changed settings:\n got %+v\nwant %+v", after, changed)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"version": 1`) {
		t.Fatalf("saved document is not versioned:\n%s", data)
	}
}
