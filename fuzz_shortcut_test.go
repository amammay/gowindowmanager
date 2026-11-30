package main

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/amammay/gowindowmanager/internal/textutil"
	"github.com/stretchr/testify/require"
)

// Fuzz targets for shortcut and chord strings. Nothing is registered.

// FuzzShortcutStrings validates one shortcut from its strings: key name,
// modifiers and actions.
func FuzzShortcutStrings(f *testing.F) {
	for _, preset := range []string{shortcutPresetGo, shortcutPresetSpectacle, shortcutPresetRectangleRecommended} {
		set, err := shortcutPresetShortcuts(preset)
		require.NoError(f, err)
		for _, s := range set {
			f.Add(s.Key, strings.Join(s.Modifiers, "+"), strings.Join(shortcutActionList(s), ","))
		}
	}
	f.Add(" enter ", "ctrl+CMD+meta", "MAX")
	f.Add("\u017fpace", "control", "maximize")
	f.Add("r\u0131ght", "control", "maximize")
	f.Add("m", "control", "max\u0130mize")
	f.Add("button4", "", "restore,left-half")
	f.Add("MiddleButton", "shift+shift", "tile-all,center")
	f.Add("Button032", "alt", ",")
	f.Add("button+5", "Option", "todo-toggle,reverse-all")
	f.Fuzz(func(t *testing.T, key, modifiers, actions string) {
		in := Shortcut{Key: key}
		if modifiers != "" {
			in.Modifiers = strings.Split(modifiers, "+")
		}
		if list := strings.Split(actions, ","); len(list) > 1 {
			in.Actions = list
		} else {
			in.Action = actions
		}
		out, err := validateShortcuts([]Shortcut{in})
		if err != nil {
			return
		}
		s := out[0]
		// A key is accepted only as its own name, ignoring ASCII case and
		// surrounding space, or as Enter for Return.
		typed := textutil.ASCIILower(strings.TrimSpace(key))
		require.Falsef(t, typed != textutil.ASCIILower(s.Key) && !(typed == "enter" && s.Key == "Return"), "key %q was accepted as %q", key, s.Key)
		{
			_, ok := carbonKeys[s.Key]
			require.Falsef(t, !ok && !isMouseButtonKey(s.Key), "unknown canonical key %q", s.Key)
		}
		{
			code, ok := rectangleKeyName(int64(rectangleKeyCode(s.Key)))
			require.Falsef(t, !ok || code != s.Key, "key %q does not survive its keycode: %q", s.Key, code)
		}
		require.Lenf(t, s.Modifiers, len(in.Modifiers), "modifiers %q became %v", modifiers, s.Modifiers)
		for _, raw := range in.Modifiers {
			name := textutil.ASCIILower(strings.TrimSpace(raw))
			switch name {
			case "ctrl":
				name = "control"
			case "cmd", "meta":
				name = "command"
			}
			require.Truef(t, slices.ContainsFunc(s.Modifiers, func(m string) bool { return textutil.ASCIILower(m) == name }), "modifier %q was accepted as one of %v", raw, s.Modifiers)
		}
		if flags := rectangleExportFlags(s.Modifiers); flags != 0 {
			{
				back, unknown := rectangleModifiers(flags)
				require.Falsef(t, unknown != 0 || !slices.Equal(back, s.Modifiers), "modifiers %v do not survive their flags: %v", s.Modifiers, back)
			}
		}
		given := shortcutActionList(in)
		for i, name := range shortcutActionList(s) {
			typed := textutil.ASCIILower(strings.TrimSpace(given[i]))
			def, ok := LookupAction(typed)
			if !(ok && def.Name == name) && !(typed == "restore" && name == "restore") {
				require.FailNowf(t, "test failure", "action %q was accepted as %q", given[i], name)
			}
		}
		again, err := validateShortcuts(out)
		require.Falsef(t, err != nil || !reflect.DeepEqual(out, again), "validation is not stable: %+v then %+v, %v", out, again, err)
	})
}

// FuzzRecordedChord parses the settings window recorder's "keycode flags" value.
func FuzzRecordedChord(f *testing.F) {
	for _, seed := range []string{"123 786432", "0 0", "36 1179648", "4294967295 18446744073709551615", "4294967296 0", "-1 0", "123", "1 2 3", "  8\t256 ", "0x7B 0", "+1 +2"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		key, mods, err := parseRecordedChord(value)
		if err != nil {
			require.Falsef(t, key != "" || mods != nil, "rejected %q returned %q %v", value, key, mods)
			return
		}
		fields := strings.Fields(value)
		code, err1 := strconv.ParseUint(fields[0], 10, 32)
		flags, err2 := strconv.ParseUint(fields[1], 10, 64)
		require.Falsef(t, len(fields) != 2 || err1 != nil || err2 != nil || carbonKeys[key] != uint32(code) || mods == nil, "%q parsed as %q %v", value, key, mods)
		{
			want, _ := rectangleModifiers(flags)
			require.Truef(t, slices.Equal(mods, want), "%q: modifiers %v, want %v", value, mods, want)
		}
		{
			_, err := validateShortcuts([]Shortcut{{Key: key, Modifiers: mods, Action: "maximize"}})
			require.NoErrorf(t, err, "recorded chord %q does not validate: %v", value, err)
		}
	})
}
