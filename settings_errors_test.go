package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
		t.Run(tc.input, func(t *testing.T) {
			{
				_, err := DecodeSettings(strings.NewReader(tc.input))
				assert.Falsef(t, err == nil || !strings.Contains(err.Error(), tc.want), "%s: error = %v; want it to contain %q", tc.input, err, tc.want)
			}
		})
	}
	{
		_, err := DecodeSettings(iotest.ErrReader(io.ErrUnexpectedEOF))
		assert.ErrorIsf(t, err, io.ErrUnexpectedEOF, "read error = %v", err)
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
		t.Run(tc.want, func(t *testing.T) {
			tc.shortcut.Key, tc.shortcut.Modifiers = "A", []string{"cmd"}
			{
				_, err := validateShortcuts([]Shortcut{tc.shortcut})
				assert.Falsef(t, err == nil || !strings.Contains(err.Error(), tc.want), "%+v: error = %v; want %q", tc.shortcut, err, tc.want)
			}
		})
	}
}

func TestShortcutChangeIDsAndPresetName(t *testing.T) {
	for id, want := range map[string]bool{
		settingsShortcutPrefix + "left-half":     true,
		settingsAppShortcutPrefix + "toggleTodo": true,
		"gapSize":                                false,
		"":                                       false,
	} {
		{
			got := isShortcutChangeID(id)
			assert.Equalf(t, want, got, "isShortcutChangeID(%q) = %v", id, got)
		}
	}
	{
		got := settingsPresetName(SettingsSnapshot{})
		assert.Equalf(t, string(shortcutPresetGo), got, "empty preset = %q", got)
	}
	settings := SettingsSnapshot{ShortcutPreset: "unknown", Shortcuts: DefaultSettings().Shortcuts}
	{
		changed, err := restoreDefaultShortcuts(&settings, true)
		assert.Falsef(t, err == nil || changed, "restore with an unknown preset = %v, %v", changed, err)
	}
	assert.Len(t, settings.Shortcuts, len(DefaultSettings().Shortcuts), "a failed restore changed the shortcuts")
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
				noErr(t, os.Mkdir(dir, 0o700))
			}
			target := filepath.Join(dotfiles, "settings.json")
			if tc.targetExists {
				noErr(t, os.WriteFile(target, []byte("old"), 0o640))
			}
			destination := target
			if tc.relative {
				destination = filepath.Join("..", "dotfiles", "settings.json")
			}
			link := filepath.Join(configDir, "settings.json")
			if tc.chain {
				middle := filepath.Join(configDir, "middle.json")
				noErr(t, os.Symlink(destination, middle))
				destination = "middle.json"
			}
			noErr(t, os.Symlink(destination, link))
			settings := DefaultSettings()
			settings.GapSize = 7

			noErr(t, WriteSettingsFile(link, settings))

			{
				info, err := os.Lstat(link)
				require.Falsef(t, err != nil || info.Mode()&os.ModeSymlink == 0, "the link was replaced: %v, %v", info, err)
			}
			info, err := os.Lstat(target)
			require.Falsef(t, err != nil || !info.Mode().IsRegular(), "target = %v, %v", info, err)
			if tc.targetExists && info.Mode().Perm() != 0o640 {
				assert.Failf(t, "test failure", "target mode = %v; want it preserved", info.Mode().Perm())
			}
			got, err := loadListenerConfig(target)
			assert.Falsef(t, err != nil || got.GapSize != 7, "target holds gapSize %v, %v", got.GapSize, err)
		})
	}
}

func TestWriteSettingsFileUnusablePaths(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	noErr(t, os.WriteFile(file, []byte("keep"), 0o600))
	loop := filepath.Join(dir, "loop")
	noErr(t, os.Symlink("loop", loop))
	for _, path := range []string{filepath.Join(file, "settings.json"), loop, dir} {
		{
			err := WriteSettingsFile(path, DefaultSettings())
			assert.Falsef(t, err == nil || !strings.Contains(err.Error(), "write settings"), "%s: error = %v", path, err)
		}
	}
	{
		data, err := os.ReadFile(file)
		assert.Falsef(t, err != nil || string(data) != "keep", "unrelated file = %q, %v", data, err)
	}
	entries, err := os.ReadDir(dir)
	assert.Falsef(t, err != nil || len(entries) != 2, "leftover files: %v, %v", entries, err)
}

// A link whose target steps through ".." after another link leads where the system
// resolves it, which is not where cleaning the path as text would put it.
func TestWriteSettingsFileDotDotThroughLink(t *testing.T) {
	for _, relative := range []bool{true, false} {
		root := t.TempDir()
		configDir, inner := filepath.Join(root, "config"), filepath.Join(root, "dotfiles", "inner")
		for _, dir := range []string{configDir, inner} {
			noErr(t, os.MkdirAll(dir, 0o700))
		}
		target := filepath.Join(root, "dotfiles", "settings.json")
		noErr(t, os.WriteFile(target, []byte("old"), 0o600))
		noErr(t, os.Symlink(inner, filepath.Join(configDir, "dir")))
		destination := "dir/../settings.json"
		if !relative {
			destination = configDir + "/" + destination
		}
		link := filepath.Join(configDir, "settings.json")
		noErr(t, os.Symlink(destination, link))
		settings := DefaultSettings()
		settings.GapSize = 7

		noErr(t, WriteSettingsFile(link, settings))

		{
			got, err := loadListenerConfig(link)
			assert.Falsef(t, err != nil || got.GapSize != 7, "relative=%v: the link reads gapSize %v, %v", relative, got.GapSize, err)
		}
		{
			entries, err := os.ReadDir(configDir)
			assert.Falsef(t, err != nil || len(entries) != 2, "relative=%v: stray files beside the link: %v, %v", relative, entries, err)
		}
	}
}
