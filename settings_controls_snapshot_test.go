package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestSettingsControlsSnapshot pins the exact control lists the Shortcuts and
// Behavior tabs build, so that restructuring the builders cannot change their
// order, types, keys, labels or values. Run with UPDATE_GOLDEN=1 to rewrite the
// golden file after an intended change.
func TestSettingsControlsSnapshot(t *testing.T) {
	withDisplayLanguage(t, "")

	base := DefaultSettings()
	todo := DefaultSettings()
	todo.Todo = true
	todo.TodoSidebarWidthUnit = todoWidthPercent
	todo.TodoSidebarSide = todoSideRight
	todo.SubsequentExecutionMode = SubsequentResize
	todo.CooperativeCornerResize = true
	todo.GapSize = 0
	todo.SelectedCycleSizes = 0
	todo.DoubleClickTitleBar = "maximize"
	todo.Shortcuts = append(todo.Shortcuts, Shortcut{Key: "f", Modifiers: []string{"control", "option"}, Actions: []string{"left-half", "right-half", "maximize"}})
	unknownMode := DefaultSettings()
	unknownMode.SubsequentExecutionMode = SubsequentExecutionMode("not-a-mode")

	cases := []struct {
		name     string
		settings SettingsSnapshot
		env      settingsWindowEnv
	}{
		{"default-editable", base, settingsWindowEnv{HasConfig: true, SeparateSpaces: true}},
		{"default-read-only", base, settingsWindowEnv{}},
		{"todo-and-cycles", todo, settingsWindowEnv{HasConfig: true, ConfigDir: "/tmp/x"}},
		{"unknown-mode", unknownMode, settingsWindowEnv{HasConfig: true, SeparateSpaces: true}},
	}

	type snapshot struct {
		Case      string            `json:"case"`
		Shortcuts []settingsControl `json:"shortcuts"`
		Behavior  []settingsControl `json:"behavior"`
	}
	var got []snapshot
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got = append(got, snapshot{
				Case:      c.name,
				Shortcuts: settingsShortcutControls(c.settings, c.env.HasConfig),
				Behavior:  settingsBehaviorControls(c.settings, c.env),
			})
		})
	}
	data, err := json.MarshalIndent(got, "", "  ")
	require.NoError(t, err)
	data = append(data, '\n')

	golden := filepath.Join("testdata", "settings_controls.golden.json")
	if os.Getenv("UPDATE_GOLDEN") != "" {
		require.NoError(t, os.MkdirAll(filepath.Dir(golden), 0o755))
		require.NoError(t, os.WriteFile(golden, data, 0o644))
	}
	want, err := os.ReadFile(golden)
	require.NoError(t, err)
	if !bytes.Equal(want, data) {
		t.Fatalf("settings control lists changed; if intended, run UPDATE_GOLDEN=1 go test -run TestSettingsControlsSnapshot")
	}
}
