package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

func TestDecodeSettingsRejectsMalformedDocuments(t *testing.T) {
	versioned := func(member string) string { return `{"version":1,` + member + `}` }
	for _, tc := range []struct{ input, want string }{
		{``, "decode settings"},
		{`{"version":1} {}`, "multiple JSON values"},
		{`{"version":1} x`, "decode settings"},
		{`{"shortcuts":[]} {}`, "multiple JSON values"},
		{versioned(`"subsequentExecutionMode":null`), "subsequentExecutionMode must be a string"},
		{versioned(`"subsequentExecutionMode":3`), "invalid subsequentExecutionMode"},
		{versioned(`"subsequentExecutionMode":""`), "must not be empty"},
		{versioned(`"specifiedWidth":"3"`), "specifiedWidth"},
		{versioned(`"stackSameSizeOnly":1`), "stackSameSizeOnly"},
		{versioned(`"ignoreMenuBar":"no"`), "ignoreMenuBar"},
		{versioned(`"disabledApps":null`), "disabledApps must be an array"},
		{versioned(`"disabledApps":"a"`), "invalid disabledApps"},
		{versioned(`"doubleClickTitleBar":null`), "doubleClickTitleBar must be a string"},
		{versioned(`"doubleClickTitleBar":1`), "invalid doubleClickTitleBar"},
		{versioned(`"todoSidebarSide":"left"`), "todoSidebarSide"},
		{versioned(`"directAnimationNativeResizeApps":null`), "directAnimationNativeResizeApps"},
		{versioned(`"directAnimationNativeResizeApps":[1]`), "invalid directAnimationNativeResizeApps"},
		{versioned(`"footprintColor":{"red":"1","green":0,"blue":0,"alpha":1}`), "footprintColor.red"},
		{versioned(`"toggleTodo":null`), "toggleTodo must be an object"},
		{versioned(`"toggleTodo":[]`), "invalid toggleTodo"},
		{versioned(`"toggleTodo":{"key":"B","action":"left-half"}`), "invalid toggleTodo"},
		{versioned(`"toggleTodo":{"key":"nope","modifiers":["Control"]}`), "unsupported key"},
		{versioned(`"reflowTodo":{"key":"B","modifiers":["Hyper"]}`), "unsupported modifier"},
		{versioned(`"toggleStackBadge":{"key":"B"}`), "at least one modifier"},
		{versioned(`"shortcuts":{}`), "decode shortcut list"},
		{versioned(`"shortcuts":null`), "shortcut"},
		{versioned(`"shortcuts":[{"key":"A","modifiers":["cmd"],"action":null}]`), "action must not be null"},
		{versioned(`"shortcuts":[{"key":"A","modifiers":["cmd"],"actions":null}]`), "actions must not be null"},
		{versioned(`"shortcuts":[{"key":"A","modifiers":["cmd"]}]`), "exactly one of action or actions"},
		{versioned(`"shortcuts":[{"key":"A","modifiers":["cmd"],"action":"left-half","extra":1}]`), "decode shortcut list"},
	} {
		if _, err := DecodeSettings(strings.NewReader(tc.input)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error = %v; want it to contain %q", tc.input, err, tc.want)
		}
	}
	if _, err := DecodeSettings(iotest.ErrReader(io.ErrUnexpectedEOF)); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("read error = %v", err)
	}
}

func TestValidateShortcutsActionFields(t *testing.T) {
	for _, tc := range []struct {
		shortcut Shortcut
		want     string
	}{
		{Shortcut{Action: "left-half", Actions: []string{"left-half", "right-half"}}, "mutually exclusive"},
		{Shortcut{}, "action is required"},
		{Shortcut{Action: " \t"}, "action is required"},
		{Shortcut{Actions: []string{}}, "between 2 and 32"},
		{Shortcut{Actions: []string{"left-half"}}, "between 2 and 32"},
		{Shortcut{Actions: []string{"left-half", " LEFT-HALF "}}, "duplicate action"},
		{Shortcut{Actions: []string{"left-half", ""}}, "invalid action"},
	} {
		tc.shortcut.Key, tc.shortcut.Modifiers = "A", []string{"cmd"}
		if _, err := validateShortcuts([]Shortcut{tc.shortcut}); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: error = %v; want %q", tc.shortcut, err, tc.want)
		}
	}
}

func TestShortcutChangeIDsAndPresetName(t *testing.T) {
	for id, want := range map[string]bool{
		settingsShortcutPrefix + "left-half":     true,
		settingsAppShortcutPrefix + "toggleTodo": true,
		"gapSize":                                false,
		"":                                       false,
	} {
		if got := isShortcutChangeID(id); got != want {
			t.Errorf("isShortcutChangeID(%q) = %v", id, got)
		}
	}
	if got := settingsPresetName(SettingsSnapshot{}); got != shortcutPresetGo {
		t.Errorf("empty preset = %q", got)
	}
	settings := SettingsSnapshot{ShortcutPreset: "unknown", Shortcuts: DefaultSettings().Shortcuts}
	if changed, err := restoreDefaultShortcuts(&settings, true); err == nil || changed {
		t.Errorf("restore with an unknown preset = %v, %v", changed, err)
	}
	if len(settings.Shortcuts) != len(DefaultSettings().Shortcuts) {
		t.Error("a failed restore changed the shortcuts")
	}
}

// A configuration kept elsewhere and linked into place, as dotfile managers do,
// is updated where it lives; the link stays a link.
func TestWriteSettingsFileFollowsSymlinks(t *testing.T) {
	for _, tc := range []struct {
		name         string
		relative     bool
		chain        bool
		targetExists bool
	}{
		{name: "absolute", targetExists: true},
		{name: "relative", relative: true, targetExists: true},
		{name: "chain", relative: true, chain: true, targetExists: true},
		{name: "dangling", relative: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			configDir, dotfiles := filepath.Join(root, "config"), filepath.Join(root, "dotfiles")
			for _, dir := range []string{configDir, dotfiles} {
				if err := os.Mkdir(dir, 0o700); err != nil {
					t.Fatal(err)
				}
			}
			target := filepath.Join(dotfiles, "settings.json")
			if tc.targetExists {
				if err := os.WriteFile(target, []byte("old"), 0o640); err != nil {
					t.Fatal(err)
				}
			}
			destination := target
			if tc.relative {
				destination = filepath.Join("..", "dotfiles", "settings.json")
			}
			link := filepath.Join(configDir, "settings.json")
			if tc.chain {
				middle := filepath.Join(configDir, "middle.json")
				if err := os.Symlink(destination, middle); err != nil {
					t.Fatal(err)
				}
				destination = "middle.json"
			}
			if err := os.Symlink(destination, link); err != nil {
				t.Fatal(err)
			}
			settings := DefaultSettings()
			settings.GapSize = 7

			if err := WriteSettingsFile(link, settings); err != nil {
				t.Fatal(err)
			}

			if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
				t.Fatalf("the link was replaced: %v, %v", info, err)
			}
			info, err := os.Lstat(target)
			if err != nil || !info.Mode().IsRegular() {
				t.Fatalf("target = %v, %v", info, err)
			}
			if tc.targetExists && info.Mode().Perm() != 0o640 {
				t.Errorf("target mode = %v; want it preserved", info.Mode().Perm())
			}
			got, err := loadListenerConfig(target)
			if err != nil || got.GapSize != 7 {
				t.Errorf("target holds gapSize %v, %v", got.GapSize, err)
			}
		})
	}
}

func TestWriteSettingsFileUnusablePaths(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	loop := filepath.Join(dir, "loop")
	if err := os.Symlink("loop", loop); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(file, "settings.json"), loop, dir} {
		if err := WriteSettingsFile(path, DefaultSettings()); err == nil || !strings.Contains(err.Error(), "write settings") {
			t.Errorf("%s: error = %v", path, err)
		}
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != "keep" {
		t.Errorf("unrelated file = %q, %v", data, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 2 {
		t.Errorf("leftover files: %v, %v", entries, err)
	}
}

// A link whose target steps through ".." after another link leads where the system
// resolves it, which is not where cleaning the path as text would put it.
func TestWriteSettingsFileDotDotThroughLink(t *testing.T) {
	for _, relative := range []bool{true, false} {
		root := t.TempDir()
		configDir, inner := filepath.Join(root, "config"), filepath.Join(root, "dotfiles", "inner")
		for _, dir := range []string{configDir, inner} {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		target := filepath.Join(root, "dotfiles", "settings.json")
		if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(inner, filepath.Join(configDir, "dir")); err != nil {
			t.Fatal(err)
		}
		destination := "dir/../settings.json"
		if !relative {
			destination = configDir + "/" + destination
		}
		link := filepath.Join(configDir, "settings.json")
		if err := os.Symlink(destination, link); err != nil {
			t.Fatal(err)
		}
		settings := DefaultSettings()
		settings.GapSize = 7

		if err := WriteSettingsFile(link, settings); err != nil {
			t.Fatal(err)
		}

		if got, err := loadListenerConfig(link); err != nil || got.GapSize != 7 {
			t.Errorf("relative=%v: the link reads gapSize %v, %v", relative, got.GapSize, err)
		}
		if entries, err := os.ReadDir(configDir); err != nil || len(entries) != 2 {
			t.Errorf("relative=%v: stray files beside the link: %v, %v", relative, entries, err)
		}
	}
}
