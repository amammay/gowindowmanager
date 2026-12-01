package main

import (
	"fmt"
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

// threeShortcutSettings returns the defaults with only the left-half,
// right-half and maximize shortcuts, so the recorder tests can name an unbound
// action and fixed list positions.
func threeShortcutSettings() SettingsSnapshot {
	s := DefaultSettings()
	s.Shortcuts = []Shortcut{
		{Key: "Left", Modifiers: []string{"Control", "Option"}, Action: "left-half"},
		{Key: "Right", Modifiers: []string{"Control", "Option"}, Action: "right-half"},
		{Key: "Return", Modifiers: []string{"Control", "Option"}, Action: "maximize"},
	}
	return s
}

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
		t.Run(tc.key, func(t *testing.T) {
			{
				got := shortcutDisplay(tc.key, tc.mods)
				assert.Equalf(t, tc.want, got, "shortcutDisplay(%s, %v) = %q; want %q", tc.key, tc.mods, got, tc.want)
			}
		})
	}
}

func TestSettingsShortcutsTabFollowsUpstream(t *testing.T) {
	withDisplayLanguage(t, "")
	model := settingsWindowModelFor(DefaultSettings(), settingsWindowEnv{HasConfig: true})
	tab := model.Tabs[0]
	require.Falsef(t, tab.ID != "shortcuts" || tab.Title != "Shortcuts", "first tab = %s %q", tab.ID, tab.Title)
	var recorders []string
	for _, c := range tab.Controls {
		if c.Kind == settingsControlShortcut {
			recorders = append(recorders, strings.TrimPrefix(c.ID, settingsShortcutPrefix))
		}
	}
	// Upstream's standard group comes first, in its order.
	wantStart := []string{"left-half", "right-half", "center-half", "top-half", "bottom-half", "top-left", "top-right", "bottom-left", "bottom-right", "maximize", "almost-maximize", "maximize-height", "larger", "smaller", "center", "restore", "next-display", "previous-display", "first-third"}
	if !slices.Equal(recorders[:len(wantStart)], wantStart) {
		require.FailNowf(t, "test failure", "first recorders = %q", recorders[:len(wantStart)])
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
			assert.Failf(t, "test failure", "action %s has %d recorders", def.Name, seen[def.Name])
		}
	}
	if seen["restore"] != 1 {
		assert.Failf(t, "test failure", "restore has %d recorders", seen["restore"])
	}
	for _, name := range settingsBehaviorShortcutActions {
		assert.Falsef(t, slices.Contains(recorders, name), "%s is on the Shortcuts tab; upstream has it on Behavior", name)
	}
	left := settingsControlByID(t, model, "shortcut:left-half")
	require.Falsef(t, left.Title != "Left" || left.Text != "⌃⌥←" || !left.Enabled || left.Placeholder != "Record Shortcut" || left.Prompt != "Type Shortcut", "left-half row = %+v", left)
	{
		got := settingsControlByID(t, model, "shortcut:top-left-ninth").Title
		assert.Equalf(t, string("Ninths (3x3)"), got, "top-left-ninth title = %q", got)
	}
	{
		got := settingsControlByID(t, model, "shortcut:display-one").Title
		assert.Equalf(t, string("display-one"), got, "display-one title = %q", got)
	}
	{
		got := settingsControlByID(t, model, "shortcut:first-fourth").Text
		assert.Equalf(t, string(""), got, "unbound first-fourth shows %q", got)
	}
	// The gear popover settings follow their rows.
	ids := make([]string, len(tab.Controls))
	for i, c := range tab.Controls {
		ids[i] = c.ID
	}
	{
		i := slices.Index(ids, "shortcut:tile-columns")
		assert.Falsef(t, i < 0 || ids[i+1] != settingsIDTileRowsMax || ids[i+2] != settingsIDTileColumnsMax, "tile settings do not follow tile-columns: %q", ids)
	}
	{
		i := slices.Index(ids, "shortcut:smaller-width")
		assert.Falsef(t, i < 0 || ids[i+1] != settingsIDWidthStepSize, "width step does not follow smaller-width")
	}
	if ids[len(ids)-1] != settingsIDRestoreShortcuts {
		assert.Failf(t, "test failure", "last control = %s", ids[len(ids)-1])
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
	require.Falsef(t, left.Text != "⌃⌥←" || left.Note != "Also bound to ⌃⌥F", "left-half row = %q, note %q", left.Text, left.Note)
	cycle := settingsControlByID(t, model, "shortcuts.cycle.1")
	require.Falsef(t, cycle.Kind != settingsControlLabel || cycle.Title != "Left → Right" || cycle.Text != "⌃⌥G", "cycle row = %+v", cycle)
}

func TestApplySettingsShortcutChangeRecords(t *testing.T) {
	withDisplayLanguage(t, "")
	apply := func(settings SettingsSnapshot, id, value string) (SettingsSnapshot, bool, error) {
		changed, err := applySettingsWindowChange(&settings, settingsWindowChange{id, value})
		return settings, changed, err
	}

	// A new chord replaces the action's entry in place.
	s, changed, err := apply(threeShortcutSettings(), "shortcut:left-half", recorded(testKeyF, testCtrlOpt|testFlagCommand))
	require.Falsef(t, err != nil || !changed, "record: changed=%v err=%v", changed, err)
	{
		got := s.Shortcuts[0]
		require.Falsef(t, got.Key != "F" || !slices.Equal(got.Modifiers, []string{"Control", "Option", "Command"}) || got.Action != "left-half" || len(s.Shortcuts) != 3, "shortcuts after record = %+v", s.Shortcuts)
	}

	// An unbound action gets a new entry.
	s, changed, err = apply(threeShortcutSettings(), "shortcut:first-third", recorded(testKeyF20, testCtrlOpt|testFlagShift|testFlagCommand))
	require.Falsef(t, err != nil || !changed || len(s.Shortcuts) != 4 || s.Shortcuts[3].Action != "first-third" || s.Shortcuts[3].Key != "F20", "append: changed=%v err=%v shortcuts=%+v", changed, err, s.Shortcuts)

	// The same chord again changes nothing.
	{
		_, changed, err := apply(threeShortcutSettings(), "shortcut:left-half", recorded(testKeyLeft, testCtrlOpt))
		require.Falsef(t, changed || err != nil, "same chord: changed=%v err=%v", changed, err)
	}

	// Caps lock, fn and the numeric pad bit are not modifiers.
	{
		s, _, err := apply(threeShortcutSettings(), "shortcut:first-third", recorded(testKeyLeft, testFlagControl|1<<16|1<<21|1<<23))
		require.Falsef(t, err != nil || !slices.Equal(s.Shortcuts[3].Modifiers, []string{"Control"}), "extra flag bits: err=%v shortcuts=%+v", err, s.Shortcuts)
	}

	// Clearing removes every single-action entry, and keeps cycles.
	withCycle := threeShortcutSettings()
	withCycle.Shortcuts = append(withCycle.Shortcuts,
		Shortcut{Key: "F", Modifiers: []string{"Control", "Option"}, Action: "left-half"},
		Shortcut{Key: "G", Modifiers: []string{"Control", "Option"}, Actions: []string{"left-half", "right-half"}},
	)
	s, changed, err = apply(withCycle, "shortcut:left-half", "")
	require.Falsef(t, err != nil || !changed || len(s.Shortcuts) != 3 || s.Shortcuts[0].Action != "right-half" || len(s.Shortcuts[2].Actions) != 2, "clear: changed=%v err=%v shortcuts=%+v", changed, err, s.Shortcuts)
	{
		_, changed, err := apply(threeShortcutSettings(), "shortcut:first-third", "")
		require.Falsef(t, changed || err != nil, "clearing an unbound action: changed=%v err=%v", changed, err)
	}
}

func TestApplySettingsShortcutChangeRefuses(t *testing.T) {
	withDisplayLanguage(t, "")
	full := threeShortcutSettings()
	full.Shortcuts = nil
	for i, def := range ActionList()[:32] {
		full.Shortcuts = append(full.Shortcuts, Shortcut{Key: fmt.Sprintf("F%d", i%20+1), Modifiers: [][]string{{"Control"}, {"Option"}}[i/20], Action: def.Name})
	}
	{
		_, err := validateSettings(full)
		require.NoError(t, err)
	}
	only := threeShortcutSettings()
	only.Shortcuts = only.Shortcuts[:1]
	bare := threeShortcutSettings()
	bare.AllowAnyShortcut = true

	for _, tc := range []struct {
		name     string
		settings SettingsSnapshot
		id       string
		value    string
		want     string
	}{
		{"used by another action", threeShortcutSettings(), "shortcut:first-third", recorded(testKeyLeft, testCtrlOpt), "This shortcut is already used by Left."},
		{"used by Toggle Todo", threeShortcutSettings(), "shortcut:first-third", recorded(testKeyB, testCtrlOpt), "This shortcut is already used by Toggle Todo."},
		{"no modifier", threeShortcutSettings(), "shortcut:first-third", recorded(testKeyF, 0), "A shortcut needs a modifier key unless Remove keyboard shortcut restrictions is on."},
		{"33rd shortcut", full, "shortcut:" + ActionList()[40].Name, recorded(testKeyF, testCtrlOpt|testFlagCommand), "At most 32 shortcuts can be bound."},
		{"last shortcut", only, "shortcut:left-half", "", "At least one shortcut must stay bound."},
		{"unknown key", threeShortcutSettings(), "shortcut:first-third", recorded(0x3F, testCtrlOpt), "This key can't be used in a shortcut."},
		{"app shortcut used by an action", threeShortcutSettings(), "appShortcut:toggleTodo", recorded(testKeyLeft, testCtrlOpt), "This shortcut is already used by Left."},
		{"app shortcut used by another", threeShortcutSettings(), "appShortcut:toggleTodo", recorded(0x2D, testCtrlOpt), "This shortcut is already used by Reflow Todo."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := tc.settings
			before := fmt.Sprintf("%+v", s)
			changed, err := applySettingsWindowChange(&s, settingsWindowChange{tc.id, tc.value})
			assert.Falsef(t, changed || err == nil || settingsRowError(err) != tc.want, "%s: changed=%v err=%v; want %q", tc.name, changed, err, tc.want)
			assert.Equalf(t, before, fmt.Sprintf("%+v", s), "%s: settings changed on a refusal", tc.name)
		})
	}
	// With allowAnyShortcut a bare key is accepted.
	{
		changed, err := applySettingsWindowChange(&bare, settingsWindowChange{"shortcut:first-third", recorded(testKeyF, 0)})
		require.Falsef(t, err != nil || !changed || len(bare.Shortcuts[3].Modifiers) != 0, "bare key with allowAnyShortcut: changed=%v err=%v", changed, err)
	}
	// Malformed values and unknown actions are errors the window does not word.
	for _, change := range []settingsWindowChange{
		{"shortcut:first-third", "F"},
		{"shortcut:first-third", "3 x"},
		{"shortcut:no-such-action", recorded(testKeyF, testCtrlOpt)},
		{"shortcut:max", recorded(testKeyF, testCtrlOpt)},
		{"appShortcut:nothing", ""},
	} {
		s := threeShortcutSettings()
		{
			changed, err := applySettingsWindowChange(&s, change)
			assert.Falsef(t, changed || err == nil || settingsRowError(err) != "", "%+v: changed=%v err=%v", change, changed, err)
		}
	}
}

func TestApplySettingsAppShortcutChange(t *testing.T) {
	withDisplayLanguage(t, "")
	s := DefaultSettings()
	changed, err := applySettingsWindowChange(&s, settingsWindowChange{"appShortcut:toggleStackBadge", recorded(testKeyF20, testCtrlOpt|testFlagShift|testFlagCommand)})
	require.Falsef(t, err != nil || !changed || s.StackBadgeToggleShortcut == nil || s.StackBadgeToggleShortcut.Key != "F20" || len(s.StackBadgeToggleShortcut.Modifiers) != 4, "record toggleStackBadge: changed=%v err=%v %+v", changed, err, s.StackBadgeToggleShortcut)
	// Recording the same chord for an action is then refused.
	{
		_, err := applySettingsWindowChange(&s, settingsWindowChange{"shortcut:first-third", recorded(testKeyF20, testCtrlOpt|testFlagShift|testFlagCommand)})
		require.Equalf(t, "This shortcut is already used by Toggle window list.", settingsRowError(err), "conflict with the window list binding: %v", err)
	}
	{
		changed, err := applySettingsWindowChange(&s, settingsWindowChange{"appShortcut:toggleTodo", ""})
		require.Falsef(t, err != nil || !changed || s.TodoToggleShortcut != nil, "clear toggleTodo: changed=%v err=%v", changed, err)
	}
	{
		changed, err := applySettingsWindowChange(&s, settingsWindowChange{"appShortcut:toggleTodo", ""})
		require.Falsef(t, err != nil || changed, "clear unbound toggleTodo: changed=%v err=%v", changed, err)
	}
	model := settingsWindowModelFor(s, settingsWindowEnv{HasConfig: true})
	{
		got := settingsControlByID(t, model, "appShortcut:toggleStackBadge").Text
		assert.Equalf(t, string("⌃⌥⇧⌘F20"), got, "toggleStackBadge row shows %q", got)
	}
	{
		row := settingsControlByID(t, model, "appShortcut:reflowTodo")
		assert.Falsef(t, row.Text != "⌃⌥N" || !row.Hidden, "reflowTodo row with todo off = %+v", row)
	}
	s.Todo = true
	assert.False(t, settingsControlByID(t, settingsWindowModelFor(s, settingsWindowEnv{HasConfig: true}), "appShortcut:toggleTodo").Hidden, "toggleTodo row hidden with todo on")
}

func TestApplySettingsRestoreDefaults(t *testing.T) {
	s := DefaultSettings()
	s.ShortcutPreset = shortcutPresetSpectacle
	s.LandscapeSnapAreas = map[snaparea.Directional]snaparea.Config{snaparea.DirTop: {Action: "left-half"}}
	s.PortraitSnapAreas = map[snaparea.Directional]snaparea.Config{}
	keep := s
	changed, err := applySettingsWindowChange(&s, settingsWindowChange{settingsIDRestoreShortcuts, ""})
	spectacle, _ := shortcutPresetShortcuts(shortcutPresetSpectacle)
	require.Falsef(t, err != nil || !changed || len(s.Shortcuts) != len(spectacle) || s.LandscapeSnapAreas == nil, "restore shortcuts: changed=%v err=%v %d shortcuts, landscape %v", changed, err, len(s.Shortcuts), s.LandscapeSnapAreas)
	{
		changed, _ := applySettingsWindowChange(&s, settingsWindowChange{settingsIDRestoreShortcuts, ""})
		assert.False(t, changed, "restoring defaults twice changed again")
	}
	changed, err = applySettingsWindowChange(&keep, settingsWindowChange{settingsIDRestoreDefaults, ""})
	require.Falsef(t, err != nil || !changed || keep.LandscapeSnapAreas != nil || keep.PortraitSnapAreas != nil || len(keep.Shortcuts) != len(spectacle), "restore all: changed=%v err=%v %+v %+v", changed, err, keep.LandscapeSnapAreas, keep.PortraitSnapAreas)
}

func TestApplySettingsTileAndWidthNumbers(t *testing.T) {
	s := DefaultSettings()
	for _, change := range []settingsWindowChange{{settingsIDTileRowsMax, "5"}, {settingsIDTileColumnsMax, "2"}, {settingsIDWidthStepSize, "45"}} {
		{
			changed, err := applySettingsWindowChange(&s, change)
			require.Falsef(t, err != nil || !changed, "%+v: changed=%v err=%v", change, changed, err)
		}
	}
	require.Falsef(t, s.TileRowsMaxWindows != 5 || s.TileColumnsMaxWindows != 2 || s.WidthStepSize != 45, "rows=%d columns=%d step=%v", s.TileRowsMaxWindows, s.TileColumnsMaxWindows, s.WidthStepSize)
	for _, change := range []settingsWindowChange{{settingsIDTileRowsMax, "0"}, {settingsIDTileColumnsMax, "x"}, {settingsIDWidthStepSize, "0"}} {
		{
			changed, err := applySettingsWindowChange(&s, change)
			assert.Falsef(t, err == nil || changed, "%+v accepted", change)
		}
	}
	model := settingsWindowModelFor(s, settingsWindowEnv{HasConfig: true})
	{
		got := settingsControlByID(t, model, settingsIDTileRowsMax).Number
		assert.Equalf(t, float64(5), got, "tile rows field = %v", got)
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
		{
			got := settingsControlByID(t, model, id).Selected
			assert.Equalf(t, want, got, "%s selected %q; want %q", id, got, want)
		}
	}
	{
		got := settingsControlByID(t, model, "snapAreas.landscape").Title
		assert.Equalf(t, string("Snap Areas"), got, "landscape heading without a portrait display = %q", got)
	}
	assert.False(t, !settingsControlByID(t, model, "snapArea:portrait:top").Hidden || !settingsControlByID(t, model, "snapAreas.portrait").Hidden, "portrait pickers shown without a portrait display")
	portrait := settingsWindowModelFor(settings, settingsWindowEnv{HasConfig: true, PortraitConnected: true})
	assert.False(t, settingsControlByID(t, portrait, "snapArea:portrait:top").Hidden || settingsControlByID(t, portrait, "snapAreas.landscape").Title != "Landscape Snap Areas", "portrait pickers hidden with a portrait display")

	// The options: none, the compounds for the directional and orientation, then
	// the drag-snappable actions.
	bottom := settingsControlByID(t, model, "snapArea:landscape:bottom")
	var values []string
	for _, o := range bottom.Options {
		values = append(values, o.Value)
	}
	wantStart := []string{"", "compound:thirds", "compound:halves", "compound:bottom-sixths", "compound:fourths", "compound:bottom-eighths", "action:left-half"}
	if !slices.Equal(values[:len(wantStart)], wantStart) {
		require.FailNowf(t, "test failure", "bottom options start %q", values[:len(wantStart)])
	}
	for _, v := range values {
		name := strings.TrimPrefix(v, "action:")
		assert.Falsef(t, snapDragExcludedActions[name] || name == "restore" || v == "action:left-todo", "bottom offers %s", v)
	}
	if bottom.Options[1].Title != "Thirds, drag toward center for two thirds" || bottom.Options[6].Title != "Left" {
		assert.Failf(t, "test failure", "titles %q %q", bottom.Options[1].Title, bottom.Options[6].Title)
	}
	left := settingsControlByID(t, model, "snapArea:portrait:left")
	assert.Falsef(t, !containsOptionValue(left.Options, "compound:portrait-thirds-side") || containsOptionValue(left.Options, "compound:thirds"), "portrait left options = %+v", left.Options)

	// The sixths migration shows in the default landscape map.
	settings.SixthsSnapArea = true
	{
		got := settingsControlByID(t, settingsWindowModelFor(settings, settingsWindowEnv{HasConfig: true}), "snapArea:landscape:top").Selected
		assert.Equalf(t, string("compound:top-sixths"), got, "top with sixthsSnapArea = %q", got)
	}
}

func TestApplySettingsSnapAreaChange(t *testing.T) {
	s := DefaultSettings()
	changed, err := applySettingsWindowChange(&s, settingsWindowChange{"snapArea:landscape:top", "action:left-half"})
	require.Falsef(t, err != nil || !changed, "set top: changed=%v err=%v", changed, err)
	// The whole map in effect is written, with top changed.
	want := snaparea.DefaultLandscape()
	want[snaparea.DirTop] = snaparea.Config{Action: "left-half"}
	require.Falsef(t, fmt.Sprint(s.LandscapeSnapAreas) != fmt.Sprint(want) || s.PortraitSnapAreas != nil, "landscape = %v portrait = %v", s.LandscapeSnapAreas, s.PortraitSnapAreas)
	{
		changed, err := applySettingsWindowChange(&s, settingsWindowChange{"snapArea:landscape:top", "action:left-half"})
		require.Falsef(t, changed || err != nil, "same choice: changed=%v err=%v", changed, err)
	}
	{
		changed, err := applySettingsWindowChange(&s, settingsWindowChange{"snapArea:landscape:bottom-left", ""})
		require.Falsef(t, !changed || err != nil, "none: changed=%v err=%v", changed, err)
	}
	{
		_, ok := s.LandscapeSnapAreas[snaparea.DirBottomLeft]
		require.False(t, ok, "bottom-left still configured after choosing none")
	}
	{
		changed, err := applySettingsWindowChange(&s, settingsWindowChange{"snapArea:portrait:right", "compound:portrait-top-bottom-halves"})
		require.Falsef(t, !changed || err != nil || s.PortraitSnapAreas[snaparea.DirRight].Compound != snaparea.CompoundPortraitTopBottomHalves, "portrait right: changed=%v err=%v %v", changed, err, s.PortraitSnapAreas)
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
		{
			changed, err := applySettingsWindowChange(&s, change)
			assert.Falsef(t, changed || err == nil, "%+v: changed=%v err=%v", change, changed, err)
		}
	}
	require.Equal(t, before, fmt.Sprint(s.LandscapeSnapAreas, s.PortraitSnapAreas), "a refused choice changed the maps")
}

func TestPortraitDisplayConnected(t *testing.T) {
	landscape := Display{Frame: Rect{Width: 1920, Height: 1080}}
	portrait := Display{Frame: Rect{X: 1920, Width: 1080, Height: 1920}}
	require.False(t, portraitDisplayConnected([]Display{landscape}) || !portraitDisplayConnected([]Display{landscape, portrait}), "portrait detection")
	// Upstream's test is !frame.isLandscape, and the snap areas of a square display
	// use the portrait map (snaparea.Frame.IsLandscape), so its pickers must show.
	square := Display{Frame: Rect{Width: 1920, Height: 1920}}
	require.True(t, portraitDisplayConnected([]Display{landscape, square}), "a square display does not show the portrait pickers that apply to it")
}

func TestMenuBarSettingsShortcutRefusalShownOnRow(t *testing.T) {
	withDisplayLanguage(t, "")
	r, window := newSettingsRig(t, true, menuTestSettings())
	before, err := os.ReadFile(r.path)
	require.NoError(t, err)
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
	{
		err := r.c.Poll()
		require.Error(t, err, "a chord in use was accepted")
	}
	after, _ := os.ReadFile(r.path)
	if string(after) != string(before) || r.reloads != 0 {
		require.FailNowf(t, "test failure", "file changed=%v reloads=%d", string(after) != string(before), r.reloads)
	}
	note := settingsControlByID(t, window.last(t), "shortcut:first-third").Note
	require.Truef(t, strings.HasPrefix(note, "This shortcut is already used by"), "row note = %q", note)
	// The row's next change clears it, and the chord reaches the file.
	window.changes = []settingsWindowChange{{"shortcut:first-third", recorded(testKeyF20, testCtrlOpt|testFlagShift|testFlagCommand)}}
	noErr(t, r.c.Poll())
	file := r.fileSettings(t)
	r.c.Sync(file)
	row := settingsControlByID(t, window.last(t), "shortcut:first-third")
	if row.Note != "" || row.Text != "⌃⌥⇧⌘F20" || r.reloads != 1 {
		require.FailNowf(t, "test failure", "row after recording = %+v reloads=%d", row, r.reloads)
	}
	{
		got := singleActionShortcuts(file.Shortcuts, "first-third")
		require.Falsef(t, len(got) != 1 || got[0].Key != "F20", "file shortcuts = %+v", file.Shortcuts)
	}
}

func TestMenuBarSettingsSnapPickerWritesFile(t *testing.T) {
	r, window := newSettingsRig(t, true, menuTestSettings())
	r.c.displays = func() ([]Display, int, error) {
		return []Display{{Frame: Rect{Width: 1080, Height: 1920}}}, 0, nil
	}
	window.changes = []settingsWindowChange{{"snapArea:portrait:top", "action:top-half"}}
	noErr(t, r.c.Poll())
	file := r.fileSettings(t)
	require.Falsef(t, file.PortraitSnapAreas[snaparea.DirTop].Action != "top-half" || len(file.PortraitSnapAreas) != 8 || file.LandscapeSnapAreas != nil, "file portrait=%v landscape=%v", file.PortraitSnapAreas, file.LandscapeSnapAreas)
	r.c.Sync(file)
	model := window.last(t)
	{
		row := settingsControlByID(t, model, "snapArea:portrait:top")
		require.Falsef(t, row.Hidden || row.Selected != "action:top-half", "portrait top row = %+v", row)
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
		require.NoError(t, err)
		settings := DefaultSettings()
		settings.ShortcutPreset = preset
		settings.Shortcuts = []Shortcut{{Key: "f20", Modifiers: []string{"control"}, Action: "maximize"}}
		settings.Todo, settings.TodoMode = true, true
		internal := func(i int) *Shortcut {
			return &Shortcut{Key: defaults[i].Key, Modifiers: defaults[i].Modifiers}
		}
		settings.TodoToggleShortcut, settings.TodoReflowShortcut, settings.StackBadgeToggleShortcut = internal(0), internal(1), internal(2)
		{
			_, err := restoreDefaultShortcuts(&settings, false)
			require.NoError(t, err)
		}
		validated, err := validateSettings(settings)
		require.NoErrorf(t, err, "%s: %v", preset, err)
		require.Falsef(t, validated.TodoToggleShortcut == nil || validated.TodoReflowShortcut == nil || validated.StackBadgeToggleShortcut == nil, "%s: an internal binding was cleared", preset)
		set, skipped := listenerShortcutSet(validated, true)
		require.Falsef(t, len(set) != len(defaults) || len(skipped) != 3, "%s: registered %d of %d, skipped %q", preset, len(set), len(defaults), skipped)
	}
}
