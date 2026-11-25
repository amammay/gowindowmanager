package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// Cocoa modifier flags and virtual keycodes the recorder sends.
const (
	testFlagShift   = 1 << 17
	testFlagControl = 1 << 18
	testFlagOption  = 1 << 19
	testFlagCommand = 1 << 20
	testCtrlOpt     = testFlagControl | testFlagOption
	testKeyF        = 0x03
	testKeyB        = 0x0B
	testKeyLeft     = 0x7B
	testKeyF20      = 0x5A
)

func recorded(code, flags int) string { return fmt.Sprintf("%d %d", code, flags) }

func TestShortcutDisplay(t *testing.T) {
	withDisplayLanguage(t, "")
	for _, tc := range []struct {
		key  string
		mods []string
		want string
	}{
		{"Left", []string{"Control", "Option"}, "⌃⌥←"},
		{"F20", []string{"Command", "Shift", "Option", "Control"}, "⌃⌥⇧⌘F20"},
		{"Return", nil, "↩"},
		{"Space", []string{"Command"}, "⌘Space"},
		{"Equal", []string{"Control"}, "⌃="},
		{"Keypad1", []string{"Option"}, "⌥Keypad 1"},
		{"KeypadPlus", []string{"Option"}, "⌥Keypad +"},
		{"MiddleButton", nil, "Middle Button"},
		{"Button5", []string{"Shift"}, "⇧Button 5"},
		{"K", []string{"Control"}, "⌃K"},
	} {
		if got := shortcutDisplay(tc.key, tc.mods); got != tc.want {
			t.Errorf("shortcutDisplay(%s, %v) = %q; want %q", tc.key, tc.mods, got, tc.want)
		}
	}
}

func TestSettingsShortcutsTabFollowsUpstream(t *testing.T) {
	withDisplayLanguage(t, "")
	model := settingsWindowModelFor(DefaultSettings(), settingsWindowEnv{HasConfig: true})
	tab := model.Tabs[0]
	if tab.ID != "shortcuts" || tab.Title != "Shortcuts" {
		t.Fatalf("first tab = %s %q", tab.ID, tab.Title)
	}
	var recorders []string
	for _, c := range tab.Controls {
		if c.Kind == settingsControlShortcut {
			recorders = append(recorders, strings.TrimPrefix(c.ID, settingsShortcutPrefix))
		}
	}
	// Upstream's standard group comes first, in its order.
	wantStart := []string{"left-half", "right-half", "center-half", "top-half", "bottom-half", "top-left", "top-right", "bottom-left", "bottom-right", "maximize", "almost-maximize", "maximize-height", "larger", "smaller", "center", "restore", "next-display", "previous-display", "first-third"}
	if !slices.Equal(recorders[:len(wantStart)], wantStart) {
		t.Fatalf("first recorders = %q", recorders[:len(wantStart)])
	}
	// Every action has exactly one recorder in the window: on this tab, or the two
	// stacked-window cycles on Behavior.
	seen := map[string]int{}
	for _, c := range allSettingsControls(model) {
		if action, ok := strings.CutPrefix(c.ID, settingsShortcutPrefix); ok {
			seen[action]++
		}
	}
	for _, def := range ActionList() {
		if seen[def.Name] != 1 {
			t.Errorf("action %s has %d recorders", def.Name, seen[def.Name])
		}
	}
	if seen["restore"] != 1 {
		t.Errorf("restore has %d recorders", seen["restore"])
	}
	for _, name := range settingsBehaviorShortcutActions {
		if slices.Contains(recorders, name) {
			t.Errorf("%s is on the Shortcuts tab; upstream has it on Behavior", name)
		}
	}
	left := settingsControlByID(t, model, "shortcut:left-half")
	if left.Title != "Left" || left.Text != "⌃⌥←" || !left.Enabled || left.Placeholder != "Record Shortcut" || left.Prompt != "Type Shortcut" {
		t.Fatalf("left-half row = %+v", left)
	}
	if got := settingsControlByID(t, model, "shortcut:top-left-ninth").Title; got != "Ninths (3x3)" {
		t.Errorf("top-left-ninth title = %q", got)
	}
	if got := settingsControlByID(t, model, "shortcut:display-one").Title; got != "display-one" {
		t.Errorf("display-one title = %q", got)
	}
	if got := settingsControlByID(t, model, "shortcut:first-third").Text; got != "" {
		t.Errorf("unbound first-third shows %q", got)
	}
	// The gear popover settings follow their rows.
	ids := make([]string, len(tab.Controls))
	for i, c := range tab.Controls {
		ids[i] = c.ID
	}
	if i := slices.Index(ids, "shortcut:tile-columns"); i < 0 || ids[i+1] != settingsIDTileRowsMax || ids[i+2] != settingsIDTileColumnsMax {
		t.Errorf("tile settings do not follow tile-columns: %q", ids)
	}
	if i := slices.Index(ids, "shortcut:smaller-width"); i < 0 || ids[i+1] != settingsIDWidthStepSize {
		t.Errorf("width step does not follow smaller-width")
	}
	if ids[len(ids)-1] != settingsIDRestoreShortcuts {
		t.Errorf("last control = %s", ids[len(ids)-1])
	}
}

func TestSettingsShortcutsTabShowsExtraBindingsAndCycles(t *testing.T) {
	withDisplayLanguage(t, "")
	settings := DefaultSettings()
	settings.Shortcuts = append(settings.Shortcuts,
		Shortcut{Key: "F", Modifiers: []string{"Control", "Option"}, Action: "left-half"},
		Shortcut{Key: "G", Modifiers: []string{"Control", "Option"}, Actions: []string{"left-half", "right-half"}},
	)
	model := settingsWindowModelFor(settings, settingsWindowEnv{HasConfig: true})
	left := settingsControlByID(t, model, "shortcut:left-half")
	if left.Text != "⌃⌥←" || left.Note != "Also bound to ⌃⌥F" {
		t.Fatalf("left-half row = %q, note %q", left.Text, left.Note)
	}
	cycle := settingsControlByID(t, model, "shortcuts.cycle.1")
	if cycle.Kind != settingsControlLabel || cycle.Title != "Left → Right" || cycle.Text != "⌃⌥G" {
		t.Fatalf("cycle row = %+v", cycle)
	}
}

func TestApplySettingsShortcutChangeRecords(t *testing.T) {
	withDisplayLanguage(t, "")
	apply := func(settings SettingsSnapshot, id, value string) (SettingsSnapshot, bool, error) {
		changed, err := applySettingsWindowChange(&settings, settingsWindowChange{id, value})
		return settings, changed, err
	}

	// A new chord replaces the action's entry in place.
	s, changed, err := apply(DefaultSettings(), "shortcut:left-half", recorded(testKeyF, testCtrlOpt|testFlagCommand))
	if err != nil || !changed {
		t.Fatalf("record: changed=%v err=%v", changed, err)
	}
	if got := s.Shortcuts[0]; got.Key != "F" || !slices.Equal(got.Modifiers, []string{"Control", "Option", "Command"}) || got.Action != "left-half" || len(s.Shortcuts) != 3 {
		t.Fatalf("shortcuts after record = %+v", s.Shortcuts)
	}

	// An unbound action gets a new entry.
	s, changed, err = apply(DefaultSettings(), "shortcut:first-third", recorded(testKeyF20, testCtrlOpt|testFlagShift|testFlagCommand))
	if err != nil || !changed || len(s.Shortcuts) != 4 || s.Shortcuts[3].Action != "first-third" || s.Shortcuts[3].Key != "F20" {
		t.Fatalf("append: changed=%v err=%v shortcuts=%+v", changed, err, s.Shortcuts)
	}

	// The same chord again changes nothing.
	if _, changed, err := apply(DefaultSettings(), "shortcut:left-half", recorded(testKeyLeft, testCtrlOpt)); changed || err != nil {
		t.Fatalf("same chord: changed=%v err=%v", changed, err)
	}

	// Caps lock, fn and the numeric pad bit are not modifiers.
	if s, _, err := apply(DefaultSettings(), "shortcut:first-third", recorded(testKeyLeft, testFlagControl|1<<16|1<<21|1<<23)); err != nil || !slices.Equal(s.Shortcuts[3].Modifiers, []string{"Control"}) {
		t.Fatalf("extra flag bits: err=%v shortcuts=%+v", err, s.Shortcuts)
	}

	// Clearing removes every single-action entry, and keeps cycles.
	withCycle := DefaultSettings()
	withCycle.Shortcuts = append(withCycle.Shortcuts,
		Shortcut{Key: "F", Modifiers: []string{"Control", "Option"}, Action: "left-half"},
		Shortcut{Key: "G", Modifiers: []string{"Control", "Option"}, Actions: []string{"left-half", "right-half"}},
	)
	s, changed, err = apply(withCycle, "shortcut:left-half", "")
	if err != nil || !changed || len(s.Shortcuts) != 3 || s.Shortcuts[0].Action != "right-half" || len(s.Shortcuts[2].Actions) != 2 {
		t.Fatalf("clear: changed=%v err=%v shortcuts=%+v", changed, err, s.Shortcuts)
	}
	if _, changed, err := apply(DefaultSettings(), "shortcut:first-third", ""); changed || err != nil {
		t.Fatalf("clearing an unbound action: changed=%v err=%v", changed, err)
	}
}

func TestApplySettingsShortcutChangeRefuses(t *testing.T) {
	withDisplayLanguage(t, "")
	full := DefaultSettings()
	full.Shortcuts = nil
	for i, def := range ActionList()[:32] {
		full.Shortcuts = append(full.Shortcuts, Shortcut{Key: fmt.Sprintf("F%d", i%20+1), Modifiers: [][]string{{"Control"}, {"Option"}}[i/20], Action: def.Name})
	}
	if _, err := validateSettings(full); err != nil {
		t.Fatal(err)
	}
	only := DefaultSettings()
	only.Shortcuts = only.Shortcuts[:1]
	bare := DefaultSettings()
	bare.AllowAnyShortcut = true

	for _, tc := range []struct {
		name     string
		settings SettingsSnapshot
		id       string
		value    string
		want     string
	}{
		{"used by another action", DefaultSettings(), "shortcut:first-third", recorded(testKeyLeft, testCtrlOpt), "This shortcut is already used by Left."},
		{"used by Toggle Todo", DefaultSettings(), "shortcut:first-third", recorded(testKeyB, testCtrlOpt), "This shortcut is already used by Toggle Todo."},
		{"no modifier", DefaultSettings(), "shortcut:first-third", recorded(testKeyF, 0), "A shortcut needs a modifier key unless Remove keyboard shortcut restrictions is on."},
		{"33rd shortcut", full, "shortcut:" + ActionList()[40].Name, recorded(testKeyF, testCtrlOpt|testFlagCommand), "At most 32 shortcuts can be bound."},
		{"last shortcut", only, "shortcut:left-half", "", "At least one shortcut must stay bound."},
		{"unknown key", DefaultSettings(), "shortcut:first-third", recorded(0x3F, testCtrlOpt), "This key can't be used in a shortcut."},
		{"app shortcut used by an action", DefaultSettings(), "appShortcut:toggleTodo", recorded(testKeyLeft, testCtrlOpt), "This shortcut is already used by Left."},
		{"app shortcut used by another", DefaultSettings(), "appShortcut:toggleTodo", recorded(0x2D, testCtrlOpt), "This shortcut is already used by Reflow Todo."},
	} {
		s := tc.settings
		before := fmt.Sprintf("%+v", s)
		changed, err := applySettingsWindowChange(&s, settingsWindowChange{tc.id, tc.value})
		if changed || err == nil || settingsRowError(err) != tc.want {
			t.Errorf("%s: changed=%v err=%v; want %q", tc.name, changed, err, tc.want)
		}
		if fmt.Sprintf("%+v", s) != before {
			t.Errorf("%s: settings changed on a refusal", tc.name)
		}
	}
	// With allowAnyShortcut a bare key is accepted.
	if changed, err := applySettingsWindowChange(&bare, settingsWindowChange{"shortcut:first-third", recorded(testKeyF, 0)}); err != nil || !changed || len(bare.Shortcuts[3].Modifiers) != 0 {
		t.Fatalf("bare key with allowAnyShortcut: changed=%v err=%v", changed, err)
	}
	// Malformed values and unknown actions are errors the window does not word.
	for _, change := range []settingsWindowChange{
		{"shortcut:first-third", "F"},
		{"shortcut:first-third", "3 x"},
		{"shortcut:no-such-action", recorded(testKeyF, testCtrlOpt)},
		{"shortcut:max", recorded(testKeyF, testCtrlOpt)},
		{"appShortcut:nothing", ""},
	} {
		s := DefaultSettings()
		if changed, err := applySettingsWindowChange(&s, change); changed || err == nil || settingsRowError(err) != "" {
			t.Errorf("%+v: changed=%v err=%v", change, changed, err)
		}
	}
}

func TestApplySettingsAppShortcutChange(t *testing.T) {
	withDisplayLanguage(t, "")
	s := DefaultSettings()
	changed, err := applySettingsWindowChange(&s, settingsWindowChange{"appShortcut:toggleStackBadge", recorded(testKeyF20, testCtrlOpt|testFlagShift|testFlagCommand)})
	if err != nil || !changed || s.StackBadgeToggleShortcut == nil || s.StackBadgeToggleShortcut.Key != "F20" || len(s.StackBadgeToggleShortcut.Modifiers) != 4 {
		t.Fatalf("record toggleStackBadge: changed=%v err=%v %+v", changed, err, s.StackBadgeToggleShortcut)
	}
	// Recording the same chord for an action is then refused.
	if _, err := applySettingsWindowChange(&s, settingsWindowChange{"shortcut:first-third", recorded(testKeyF20, testCtrlOpt|testFlagShift|testFlagCommand)}); settingsRowError(err) != "This shortcut is already used by Toggle window list." {
		t.Fatalf("conflict with the window list binding: %v", err)
	}
	if changed, err := applySettingsWindowChange(&s, settingsWindowChange{"appShortcut:toggleTodo", ""}); err != nil || !changed || s.TodoToggleShortcut != nil {
		t.Fatalf("clear toggleTodo: changed=%v err=%v", changed, err)
	}
	if changed, err := applySettingsWindowChange(&s, settingsWindowChange{"appShortcut:toggleTodo", ""}); err != nil || changed {
		t.Fatalf("clear unbound toggleTodo: changed=%v err=%v", changed, err)
	}
	model := settingsWindowModelFor(s, settingsWindowEnv{HasConfig: true})
	if got := settingsControlByID(t, model, "appShortcut:toggleStackBadge").Text; got != "⌃⌥⇧⌘F20" {
		t.Errorf("toggleStackBadge row shows %q", got)
	}
	if row := settingsControlByID(t, model, "appShortcut:reflowTodo"); row.Text != "⌃⌥N" || !row.Hidden {
		t.Errorf("reflowTodo row with todo off = %+v", row)
	}
	s.Todo = true
	if settingsControlByID(t, settingsWindowModelFor(s, settingsWindowEnv{HasConfig: true}), "appShortcut:toggleTodo").Hidden {
		t.Error("toggleTodo row hidden with todo on")
	}
}

func TestApplySettingsRestoreDefaults(t *testing.T) {
	s := DefaultSettings()
	s.ShortcutPreset = shortcutPresetSpectacle
	s.LandscapeSnapAreas = map[directional]snapAreaConfig{dirTop: {action: "left-half"}}
	s.PortraitSnapAreas = map[directional]snapAreaConfig{}
	keep := s
	changed, err := applySettingsWindowChange(&s, settingsWindowChange{settingsIDRestoreShortcuts, ""})
	spectacle, _ := shortcutPresetShortcuts(shortcutPresetSpectacle)
	if err != nil || !changed || len(s.Shortcuts) != len(spectacle) || s.LandscapeSnapAreas == nil {
		t.Fatalf("restore shortcuts: changed=%v err=%v %d shortcuts, landscape %v", changed, err, len(s.Shortcuts), s.LandscapeSnapAreas)
	}
	if changed, _ := applySettingsWindowChange(&s, settingsWindowChange{settingsIDRestoreShortcuts, ""}); changed {
		t.Error("restoring defaults twice changed again")
	}
	changed, err = applySettingsWindowChange(&keep, settingsWindowChange{settingsIDRestoreDefaults, ""})
	if err != nil || !changed || keep.LandscapeSnapAreas != nil || keep.PortraitSnapAreas != nil || len(keep.Shortcuts) != len(spectacle) {
		t.Fatalf("restore all: changed=%v err=%v %+v %+v", changed, err, keep.LandscapeSnapAreas, keep.PortraitSnapAreas)
	}
}

func TestApplySettingsTileAndWidthNumbers(t *testing.T) {
	s := DefaultSettings()
	for _, change := range []settingsWindowChange{{settingsIDTileRowsMax, "5"}, {settingsIDTileColumnsMax, "2"}, {settingsIDWidthStepSize, "45"}} {
		if changed, err := applySettingsWindowChange(&s, change); err != nil || !changed {
			t.Fatalf("%+v: changed=%v err=%v", change, changed, err)
		}
	}
	if s.TileRowsMaxWindows != 5 || s.TileColumnsMaxWindows != 2 || s.WidthStepSize != 45 {
		t.Fatalf("rows=%d columns=%d step=%v", s.TileRowsMaxWindows, s.TileColumnsMaxWindows, s.WidthStepSize)
	}
	for _, change := range []settingsWindowChange{{settingsIDTileRowsMax, "0"}, {settingsIDTileColumnsMax, "x"}, {settingsIDWidthStepSize, "0"}} {
		if changed, err := applySettingsWindowChange(&s, change); err == nil || changed {
			t.Errorf("%+v accepted", change)
		}
	}
	model := settingsWindowModelFor(s, settingsWindowEnv{HasConfig: true})
	if got := settingsControlByID(t, model, settingsIDTileRowsMax).Number; got != 5 {
		t.Errorf("tile rows field = %v", got)
	}
}

func TestSettingsSnapAreaPickersFollowUpstream(t *testing.T) {
	withDisplayLanguage(t, "")
	settings := DefaultSettings()
	model := settingsWindowModelFor(settings, settingsWindowEnv{HasConfig: true})
	// The default map is shown until one is configured.
	for id, want := range map[string]string{
		"snapArea:landscape:top-left": "action:top-left",
		"snapArea:landscape:top":      "action:maximize",
		"snapArea:landscape:left":     "compound:left-top-bottom-half",
		"snapArea:landscape:bottom":   "compound:thirds",
		"snapArea:portrait:left":      "compound:portrait-thirds-side",
		"snapArea:portrait:bottom":    "compound:halves",
	} {
		if got := settingsControlByID(t, model, id).Selected; got != want {
			t.Errorf("%s selected %q; want %q", id, got, want)
		}
	}
	if got := settingsControlByID(t, model, "snapAreas.landscape").Title; got != "Snap Areas" {
		t.Errorf("landscape heading without a portrait display = %q", got)
	}
	if !settingsControlByID(t, model, "snapArea:portrait:top").Hidden || !settingsControlByID(t, model, "snapAreas.portrait").Hidden {
		t.Error("portrait pickers shown without a portrait display")
	}
	portrait := settingsWindowModelFor(settings, settingsWindowEnv{HasConfig: true, PortraitConnected: true})
	if settingsControlByID(t, portrait, "snapArea:portrait:top").Hidden || settingsControlByID(t, portrait, "snapAreas.landscape").Title != "Landscape Snap Areas" {
		t.Error("portrait pickers hidden with a portrait display")
	}

	// The options: none, the compounds for the directional and orientation, then
	// the drag-snappable actions.
	bottom := settingsControlByID(t, model, "snapArea:landscape:bottom")
	var values []string
	for _, o := range bottom.Options {
		values = append(values, o.Value)
	}
	wantStart := []string{"", "compound:thirds", "compound:halves", "compound:bottom-sixths", "compound:fourths", "compound:bottom-eighths", "action:left-half"}
	if !slices.Equal(values[:len(wantStart)], wantStart) {
		t.Fatalf("bottom options start %q", values[:len(wantStart)])
	}
	for _, v := range values {
		name := strings.TrimPrefix(v, "action:")
		if snapDragExcludedActions[name] || name == "restore" || v == "action:left-todo" {
			t.Errorf("bottom offers %s", v)
		}
	}
	if bottom.Options[1].Title != "Thirds, drag toward center for two thirds" || bottom.Options[6].Title != "Left" {
		t.Errorf("titles %q %q", bottom.Options[1].Title, bottom.Options[6].Title)
	}
	left := settingsControlByID(t, model, "snapArea:portrait:left")
	if !containsOptionValue(left.Options, "compound:portrait-thirds-side") || containsOptionValue(left.Options, "compound:thirds") {
		t.Errorf("portrait left options = %+v", left.Options)
	}

	// The sixths migration shows in the default landscape map.
	settings.SixthsSnapArea = true
	if got := settingsControlByID(t, settingsWindowModelFor(settings, settingsWindowEnv{HasConfig: true}), "snapArea:landscape:top").Selected; got != "compound:top-sixths" {
		t.Errorf("top with sixthsSnapArea = %q", got)
	}
}

func TestApplySettingsSnapAreaChange(t *testing.T) {
	s := DefaultSettings()
	changed, err := applySettingsWindowChange(&s, settingsWindowChange{"snapArea:landscape:top", "action:left-half"})
	if err != nil || !changed {
		t.Fatalf("set top: changed=%v err=%v", changed, err)
	}
	// The whole map in effect is written, with top changed.
	want := defaultSnapLandscape()
	want[dirTop] = snapAreaConfig{action: "left-half"}
	if fmt.Sprint(s.LandscapeSnapAreas) != fmt.Sprint(want) || s.PortraitSnapAreas != nil {
		t.Fatalf("landscape = %v portrait = %v", s.LandscapeSnapAreas, s.PortraitSnapAreas)
	}
	if changed, err := applySettingsWindowChange(&s, settingsWindowChange{"snapArea:landscape:top", "action:left-half"}); changed || err != nil {
		t.Fatalf("same choice: changed=%v err=%v", changed, err)
	}
	if changed, err := applySettingsWindowChange(&s, settingsWindowChange{"snapArea:landscape:bottom-left", ""}); !changed || err != nil {
		t.Fatalf("none: changed=%v err=%v", changed, err)
	}
	if _, ok := s.LandscapeSnapAreas[dirBottomLeft]; ok {
		t.Fatal("bottom-left still configured after choosing none")
	}
	if changed, err := applySettingsWindowChange(&s, settingsWindowChange{"snapArea:portrait:right", "compound:portrait-top-bottom-halves"}); !changed || err != nil || s.PortraitSnapAreas[dirRight].compound != compoundPortraitTopBottomHalves {
		t.Fatalf("portrait right: changed=%v err=%v %v", changed, err, s.PortraitSnapAreas)
	}
	before := fmt.Sprint(s.LandscapeSnapAreas, s.PortraitSnapAreas)
	for _, change := range []settingsWindowChange{
		{"snapArea:landscape:top", "compound:left-top-bottom-half"},
		{"snapArea:landscape:left", "compound:portrait-thirds-side"},
		{"snapArea:landscape:top", "action:next-display"},
		{"snapArea:landscape:top", "action:nothing"},
		{"snapArea:landscape:top", "compound:nothing"},
		{"snapArea:landscape:top", "maximize"},
		{"snapArea:landscape:center", ""},
		{"snapArea:sideways:top", ""},
	} {
		if changed, err := applySettingsWindowChange(&s, change); changed || err == nil {
			t.Errorf("%+v: changed=%v err=%v", change, changed, err)
		}
	}
	if fmt.Sprint(s.LandscapeSnapAreas, s.PortraitSnapAreas) != before {
		t.Fatal("a refused choice changed the maps")
	}
}

func TestPortraitDisplayConnected(t *testing.T) {
	landscape := Display{Frame: Rect{Width: 1920, Height: 1080}}
	portrait := Display{Frame: Rect{X: 1920, Width: 1080, Height: 1920}}
	if portraitDisplayConnected([]Display{landscape}) || !portraitDisplayConnected([]Display{landscape, portrait}) {
		t.Fatal("portrait detection")
	}
	// Upstream's test is !frame.isLandscape, and the snap areas of a square display
	// use the portrait map (snapFrame.isLandscape), so its pickers must show.
	square := Display{Frame: Rect{Width: 1920, Height: 1920}}
	if !portraitDisplayConnected([]Display{landscape, square}) {
		t.Fatal("a square display does not show the portrait pickers that apply to it")
	}
}

func TestMenuBarSettingsShortcutRefusalShownOnRow(t *testing.T) {
	withDisplayLanguage(t, "")
	r, window := newSettingsRig(t, true, menuTestSettings())
	before, err := os.ReadFile(r.path)
	if err != nil {
		t.Fatal(err)
	}
	var conflict Shortcut
	for _, s := range r.c.settings.Shortcuts {
		if s.Action != "" {
			conflict = s
			break
		}
	}
	code := carbonKeys[conflict.Key]
	flags := 0
	for _, m := range rectangleModifierFlags {
		if slices.Contains(conflict.Modifiers, m.name) {
			flags |= int(m.flag)
		}
	}
	window.changes = []settingsWindowChange{{"shortcut:first-third", recorded(int(code), flags)}}
	if err := r.c.Poll(); err == nil {
		t.Fatal("a chord in use was accepted")
	}
	after, _ := os.ReadFile(r.path)
	if string(after) != string(before) || r.reloads != 0 {
		t.Fatalf("file changed=%v reloads=%d", string(after) != string(before), r.reloads)
	}
	note := settingsControlByID(t, window.last(t), "shortcut:first-third").Note
	if !strings.HasPrefix(note, "This shortcut is already used by") {
		t.Fatalf("row note = %q", note)
	}
	// The row's next change clears it, and the chord reaches the file.
	window.changes = []settingsWindowChange{{"shortcut:first-third", recorded(testKeyF20, testCtrlOpt|testFlagShift|testFlagCommand)}}
	if err := r.c.Poll(); err != nil {
		t.Fatal(err)
	}
	file := r.fileSettings(t)
	r.c.Sync(file)
	row := settingsControlByID(t, window.last(t), "shortcut:first-third")
	if row.Note != "" || row.Text != "⌃⌥⇧⌘F20" || r.reloads != 1 {
		t.Fatalf("row after recording = %+v reloads=%d", row, r.reloads)
	}
	if got := singleActionShortcuts(file.Shortcuts, "first-third"); len(got) != 1 || got[0].Key != "F20" {
		t.Fatalf("file shortcuts = %+v", file.Shortcuts)
	}
}

func TestMenuBarSettingsSnapPickerWritesFile(t *testing.T) {
	r, window := newSettingsRig(t, true, menuTestSettings())
	r.c.displays = func() ([]Display, int, error) {
		return []Display{{Frame: Rect{Width: 1080, Height: 1920}}}, 0, nil
	}
	window.changes = []settingsWindowChange{{"snapArea:portrait:top", "action:top-half"}}
	if err := r.c.Poll(); err != nil {
		t.Fatal(err)
	}
	file := r.fileSettings(t)
	if file.PortraitSnapAreas[dirTop].action != "top-half" || len(file.PortraitSnapAreas) != 8 || file.LandscapeSnapAreas != nil {
		t.Fatalf("file portrait=%v landscape=%v", file.PortraitSnapAreas, file.LandscapeSnapAreas)
	}
	r.c.Sync(file)
	model := window.last(t)
	if row := settingsControlByID(t, model, "snapArea:portrait:top"); row.Hidden || row.Selected != "action:top-half" {
		t.Fatalf("portrait top row = %+v", row)
	}
}

// As upstream's restoreDefaults, which removes only the window actions' keys, a
// restore leaves the Todo and window list bindings alone even when the restored
// preset takes one of their chords. The configured shortcut is then registered and
// the internal binding is not, as upstream's isTodoShortcutBindable and
// isToggleShortcutBindable decide.
func TestRestoreDefaultShortcutsOutranksInternalBindings(t *testing.T) {
	for _, preset := range []string{shortcutPresetGo, shortcutPresetRectangleRecommended, shortcutPresetSpectacle} {
		defaults, err := shortcutPresetShortcuts(preset)
		if err != nil {
			t.Fatal(err)
		}
		settings := DefaultSettings()
		settings.ShortcutPreset = preset
		settings.Shortcuts = []Shortcut{{Key: "f20", Modifiers: []string{"control"}, Action: "maximize"}}
		settings.Todo, settings.TodoMode = true, true
		internal := func(i int) *Shortcut {
			return &Shortcut{Key: defaults[i].Key, Modifiers: defaults[i].Modifiers}
		}
		settings.TodoToggleShortcut, settings.TodoReflowShortcut, settings.StackBadgeToggleShortcut = internal(0), internal(1), internal(2)
		if _, err := restoreDefaultShortcuts(&settings, false); err != nil {
			t.Fatal(err)
		}
		validated, err := validateSettings(settings)
		if err != nil {
			t.Fatalf("%s: %v", preset, err)
		}
		if validated.TodoToggleShortcut == nil || validated.TodoReflowShortcut == nil || validated.StackBadgeToggleShortcut == nil {
			t.Fatalf("%s: an internal binding was cleared", preset)
		}
		set, skipped := listenerShortcutSet(validated, true)
		if len(set) != len(defaults) || len(skipped) != 3 {
			t.Fatalf("%s: registered %d of %d, skipped %q", preset, len(set), len(defaults), skipped)
		}
	}
}
