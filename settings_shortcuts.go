package main

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/amammay/gowindowmanager/internal/localize"
)

// Settings window, Shortcuts tab and shortcut recorders (upstream's
// ShortcutsViewController, the MASShortcut recorders on BehaviorSettingsView and
// MASShortcutView itself).
//
// Upstream binds one shortcut per window action, keyed by the action's name. This
// port keeps a list of shortcut entries instead, each a chord with one action or an
// action cycle, so a recorder row edits the action's single-action entries: a new
// chord replaces the first one in place (or is appended), and clearing removes them
// all, as upstream's clear unbinds the action. An action's other single-action
// entries are kept and listed in the row's caption. Action cycles have no recorder;
// they are listed read-only and edited in the configuration file.
//
// The native recorder sends the recorded key's virtual keycode and the Control,
// Option, Shift and Command bits of its Cocoa modifier flags, or "" for clear. Go
// maps them to a chord and validates the whole result with validateSettings, so the
// window accepts exactly what the configuration file accepts (allowAnyShortcut, the
// modifier rule, the 32-entry cap); it also refuses a chord that another shortcut
// or a Todo or window-list binding already uses, as upstream's validators refuse a
// chord Rectangle already uses. While a recorder records, the native side suspends
// the registered global shortcuts, as upstream's ShortcutRecordingObserver does, so
// a chord in use reaches the recorder; recording never registers a shortcut.

// Control ID prefixes. A shortcut row's ID is the prefix and the action name, a
// Todo recorder's the prefix and the settings key, and a snap area picker's the
// prefix, the orientation and the directional key.
const (
	settingsShortcutPrefix     = "shortcut:"
	settingsAppShortcutPrefix  = "appShortcut:"
	settingsSnapAreaPrefix     = "snapArea:"
	settingsIDRestoreShortcuts = "restoreDefaultShortcuts"
	settingsIDRestoreDefaults  = "restoreDefaults"
	settingsIDTileRowsMax      = "tileRowsMaxWindows"
	settingsIDTileColumnsMax   = "tileColumnsMaxWindows"
	settingsIDWidthStepSize    = "widthStepSize"
)

// The internal bindings the Behavior tab records, by settings key.
const (
	settingsAppShortcutToggleTodo       = "toggleTodo"
	settingsAppShortcutReflowTodo       = "reflowTodo"
	settingsAppShortcutToggleStackBadge = "toggleStackBadge"
)

// settingsControlShortcut is a recorder row: Text is the chord shown, empty when
// unbound, and Placeholder and Prompt are what the recorder shows while unbound and
// while recording.
const settingsControlShortcut settingsControlKind = "shortcut"

// The largest values the number fields accept. Upstream's steppers stop at
// Int.max; these stop at values no layout needs.
const (
	settingsTileMaxWindowsMax = 100
	settingsWidthStepMax      = 10000
)

// settingsShortcutGroup is one of upstream's CategoryGroups: a title and its
// categories of upstream action case names. The categories are separated by
// spacers, shown here as separator lines.
type settingsShortcutGroup struct {
	id, title  string
	categories [][]string
}

// settingsShortcutGroups is ShortcutsViewController.setupGroups at commit adbc8a0.
// The Extra group is nested in the ⋯ group upstream; here it follows it.
var settingsShortcutGroups = []settingsShortcutGroup{
	{id: "standard", categories: [][]string{
		{"leftHalf", "rightHalf", "centerHalf", "topHalf", "bottomHalf"},
		{"topLeft", "topRight", "bottomLeft", "bottomRight"},
		{"maximize", "almostMaximize", "maximizeHeight", "larger", "smaller", "center", "restore"},
		{"nextDisplay", "previousDisplay"},
	}},
	{id: "more", title: settingsShortcutEllipsisTitle, categories: [][]string{
		{"firstThird", "centerThird", "lastThird", "firstTwoThirds", "centerTwoThirds", "lastTwoThirds"},
		{"firstFourth", "secondFourth", "thirdFourth", "lastFourth", "firstThreeFourths", "centerThreeFourths", "lastThreeFourths"},
		{"topLeftSixth", "topCenterSixth", "topRightSixth", "bottomLeftSixth", "bottomCenterSixth", "bottomRightSixth"},
		{"moveLeft", "moveRight", "moveUp", "moveDown"},
	}},
	{id: "extra", title: "Extra", categories: [][]string{
		{"tileRows", "tileColumns"},
		{"largerWidth", "smallerWidth"},
		{"topVerticalThird", "middleVerticalThird", "bottomVerticalThird", "topVerticalTwoThirds", "bottomVerticalTwoThirds"},
		{"firstVerticalSixth", "secondVerticalSixth", "thirdVerticalSixth", "fourthVerticalSixth", "fifthVerticalSixth", "lastVerticalSixth"},
		{"topLeftEighth", "topCenterLeftEighth", "topCenterRightEighth", "topRightEighth", "bottomLeftEighth", "bottomCenterLeftEighth", "bottomCenterRightEighth", "bottomRightEighth"},
		{"topLeftNinth", "topLeftTwelfth", "topLeftSixteenth"},
	}},
}

// settingsShortcutDisplayNames is upstream's WindowAction.settingsDisplayName, which
// the Shortcuts tab shows in place of the menu title.
var settingsShortcutDisplayNames = map[string]string{
	"topLeftNinth":     "Ninths (3x3)",
	"topLeftTwelfth":   "Twelfths (3x4)",
	"topLeftSixteenth": "Sixteenths (4x4)",
}

// settingsBehaviorShortcutActions are the window actions whose recorders upstream
// puts on the Behavior tab, so the Shortcuts tab leaves them out.
var settingsBehaviorShortcutActions = []string{"cycle-stacked-windows", "cycle-stacked-windows-backward"}

// settingsActionTitles maps this project's action names to upstream's menu titles,
// for the actions upstream names.
var settingsActionTitles = func() map[string]string {
	m := map[string]string{}
	for _, row := range windowMenuActionRows {
		name, _, _, ok := rectangleActionFor(row.upstream)
		if !ok || row.display == "" {
			continue
		}
		m[name] = row.display
	}
	return m
}()

// settingsActionTitle is the localized title of an action, or its name when
// upstream has no title for it.
func settingsActionTitle(name string) string {
	if title, ok := settingsActionTitles[name]; ok {
		return localize.Text(title)
	}
	return name
}

// shortcutKeyGlyphs are the symbols MASShortcut shows for keys that have one.
var shortcutKeyGlyphs = map[string]string{
	"Left": "←", "Right": "→", "Up": "↑", "Down": "↓",
	"Return": "↩", "Tab": "⇥", "Escape": "⎋", "Delete": "⌫",
	"Equal": "=", "Minus": "-", "RightBracket": "]", "LeftBracket": "[",
	"Quote": "'", "Semicolon": ";", "Backslash": "\\", "Comma": ",",
	"Slash": "/", "Period": ".", "Grave": "`",
	"KeypadClear": "⌧", "KeypadEnter": "⌤",
}

var shortcutModifierGlyphs = []struct{ name, glyph string }{
	{"Control", "⌃"}, {"Option", "⌥"}, {"Shift", "⇧"}, {"Command", "⌘"},
}

// shortcutDisplay is a chord as a recorder shows it: the modifier symbols in
// Control, Option, Shift, Command order, then the key.
func shortcutDisplay(key string, mods []string) string {
	var b strings.Builder
	for _, m := range shortcutModifierGlyphs {
		if slices.Contains(mods, m.name) {
			b.WriteString(m.glyph)
		}
	}
	switch {
	case key == "Space":
		b.WriteString(localize.Text("Space"))
	case shortcutKeyGlyphs[key] != "":
		b.WriteString(shortcutKeyGlyphs[key])
	case strings.HasPrefix(key, "Keypad"):
		rest := strings.TrimPrefix(key, "Keypad")
		symbols := map[string]string{"Decimal": ".", "Multiply": "*", "Plus": "+", "Divide": "/", "Minus": "-", "Equals": "="}
		if s, ok := symbols[rest]; ok {
			rest = s
		}
		b.WriteString(localize.Text("Keypad") + " " + rest)
	case key == mouseButtonMiddleName:
		b.WriteString(localize.Text("Middle Button"))
	case isMouseButtonKey(key):
		b.WriteString(localize.Text("Button") + " " + strings.TrimPrefix(key, "Button"))
	default:
		b.WriteString(key)
	}
	return b.String()
}

// settingsShortcutRecorder is a recorder row for id.
func settingsShortcutRecorder(id, title string, chords []Shortcut, editable bool) settingsControl {
	control := settingsControl{
		ID: id, Kind: settingsControlShortcut, Title: title, Enabled: editable,
		Placeholder: localize.Text("Record Shortcut"), Prompt: localize.Text("Type Shortcut"),
	}
	if len(chords) > 0 {
		control.Text = shortcutDisplay(chords[0].Key, chords[0].Modifiers)
	}
	if len(chords) > 1 {
		others := make([]string, 0, len(chords)-1)
		for _, s := range chords[1:] {
			others = append(others, shortcutDisplay(s.Key, s.Modifiers))
		}
		control.Note = localize.Format(localize.Text("Also bound to %@"), strings.Join(others, ", "))
	}
	return control
}

// singleActionShortcuts returns the entries that run only action, in list order.
func singleActionShortcuts(shortcuts []Shortcut, action string) []Shortcut {
	var out []Shortcut
	for _, s := range shortcuts {
		if s.Action == action && len(s.Actions) == 0 {
			out = append(out, s)
		}
	}
	return out
}

// settingsShortcutRow is the recorder row of one window action.
func settingsShortcutRow(settings SettingsSnapshot, action, title string, editable bool) settingsControl {
	return settingsShortcutRecorder(settingsShortcutPrefix+action, title, singleActionShortcuts(settings.Shortcuts, action), editable)
}

// settingsShortcutEllipsisTitle is the title of upstream's ⋯ group. It is a
// symbol, so it is shown as it is rather than localized.
const settingsShortcutEllipsisTitle = "⋯"

// settingsActionCycleSeparator joins the action titles of an action cycle.
const settingsActionCycleSeparator = " → "

// settingsMinCount is the smallest value a count or step field accepts.
const settingsMinCount = 1

// settingsShortcutControls builds the Shortcuts tab in upstream's order: the
// category groups, the other actions, the action cycles and the restore button.
func settingsShortcutControls(settings SettingsSnapshot, editable bool) []settingsControl {
	listed := map[string]bool{}
	for _, name := range settingsBehaviorShortcutActions {
		listed[name] = true
	}
	controls := settingsShortcutGroupControls(settings, editable, listed)
	controls = append(controls, settingsOtherShortcutControls(settings, editable, listed)...)
	controls = append(controls, settingsActionCycleControls(settings)...)
	return append(controls, settingsRestoreShortcutControls(editable)...)
}

// settingsShortcutGroupControls lists the category groups: each group's title,
// its rows, and a separator between its categories. Every action it lists is
// marked in listed, so the other-actions section leaves it out.
func settingsShortcutGroupControls(settings SettingsSnapshot, editable bool, listed map[string]bool) []settingsControl {
	var controls []settingsControl
	separators := 0
	for _, group := range settingsShortcutGroups {
		if group.title != "" {
			controls = append(controls, settingsControl{ID: "shortcuts." + group.id, Kind: settingsControlSection, Title: settingsShortcutGroupTitle(group.title), Enabled: true})
		}
		for i, category := range group.categories {
			if i > 0 {
				separators++
				controls = append(controls, settingsSection(fmt.Sprintf("shortcuts.separator.%d", separators), "", ""))
			}
			for _, upstream := range category {
				name, _, _, ok := rectangleActionFor(upstream)
				if !ok {
					continue
				}
				title := settingsActionTitle(name)
				if display, ok := settingsShortcutDisplayNames[upstream]; ok {
					title = localize.Text(display)
				}
				listed[name] = true
				controls = append(controls, settingsShortcutRow(settings, name, title, editable))
				controls = append(controls, settingsShortcutCompanionControls(settings, name, editable)...)
			}
		}
	}
	return controls
}

// settingsShortcutGroupTitle returns the localized title of a group, except the
// ellipsis, which is a symbol.
func settingsShortcutGroupTitle(title string) string {
	if title == settingsShortcutEllipsisTitle {
		return title
	}
	return localize.Text(title)
}

// settingsShortcutCompanionControls returns the number fields upstream's gear
// popover on a shortcut row holds: the tile limits on tile-columns and the step
// size on smaller-width. Other rows have none.
func settingsShortcutCompanionControls(settings SettingsSnapshot, name string, editable bool) []settingsControl {
	switch name {
	case "tile-columns":
		return []settingsControl{
			{ID: settingsIDTileRowsMax, Kind: settingsControlNumber, Title: localize.Text("Maximum windows per row"), Enabled: editable, Min: settingsMinCount, Max: settingsTileMaxWindowsMax, Number: float64(settings.TileRowsMaxWindows)},
			{ID: settingsIDTileColumnsMax, Kind: settingsControlNumber, Title: localize.Text("Maximum windows per column"), Enabled: editable, Min: settingsMinCount, Max: settingsTileMaxWindowsMax, Number: float64(settings.TileColumnsMaxWindows)},
		}
	case "smaller-width":
		return []settingsControl{{ID: settingsIDWidthStepSize, Kind: settingsControlNumber, Title: localize.Text("Width Step (px)"), Enabled: editable, Min: settingsMinCount, Max: settingsWidthStepMax, Number: settings.WidthStepSize}}
	}
	return nil
}

// settingsOtherShortcutControls lists the actions no group shows. They follow
// upstream's WindowAction order where upstream has the action, then this port's
// own actions by name.
func settingsOtherShortcutControls(settings SettingsSnapshot, editable bool, listed map[string]bool) []settingsControl {
	var others []string
	for _, row := range windowMenuActionRows {
		if name, _, _, ok := rectangleActionFor(row.upstream); ok && !listed[name] && !slices.Contains(others, name) {
			others = append(others, name)
		}
	}
	for _, def := range ActionList() {
		if !listed[def.Name] && !slices.Contains(others, def.Name) {
			others = append(others, def.Name)
		}
	}
	controls := []settingsControl{settingsSection("shortcuts.other", "Other Actions", "")}
	for _, name := range others {
		controls = append(controls, settingsShortcutRow(settings, name, settingsActionTitle(name), editable))
	}
	return controls
}

// settingsActionCycleControls lists each shortcut with two or more actions as a
// read-only row. A heading with a note, which says cycles are edited in the file,
// comes before the first one.
func settingsActionCycleControls(settings SettingsSnapshot) []settingsControl {
	var controls []settingsControl
	cycles := 0
	for _, s := range settings.Shortcuts {
		if len(s.Actions) < 2 {
			continue
		}
		if cycles == 0 {
			controls = append(controls, withNote(settingsSection("shortcuts.cycles", "Action Cycles", ""), "Action cycles are edited in the configuration file."))
		}
		cycles++
		titles := make([]string, len(s.Actions))
		for i, a := range s.Actions {
			titles[i] = settingsActionTitle(a)
		}
		controls = append(controls, settingsControl{
			ID: fmt.Sprintf("shortcuts.cycle.%d", cycles), Kind: settingsControlLabel, Enabled: true,
			Title: strings.Join(titles, settingsActionCycleSeparator), Text: shortcutDisplay(s.Key, s.Modifiers),
		})
	}
	return controls
}

// settingsRestoreShortcutControls is the closing section: the restore button,
// which confirms before every shortcut is replaced by the defaults.
func settingsRestoreShortcutControls(editable bool) []settingsControl {
	return []settingsControl{
		settingsSection("shortcuts.restore", "", ""),
		{
			ID: settingsIDRestoreShortcuts, Kind: settingsControlButton, Title: localize.Text("Restore Default Shortcuts"), Enabled: editable,
			Confirm: &settingsConfirm{
				Message: localize.Text("Default Shortcuts"),
				Info:    localize.Text("Every shortcut is replaced by the defaults of the selected set."),
				OK:      localize.Text("Restore"),
				Cancel:  localize.Text("Cancel"),
			},
		},
	}
}

// settingsAppShortcut returns the settings field of an internal binding.
func settingsAppShortcut(settings *SettingsSnapshot, key string) (**Shortcut, bool) {
	switch key {
	case settingsAppShortcutToggleTodo:
		return &settings.TodoToggleShortcut, true
	case settingsAppShortcutReflowTodo:
		return &settings.TodoReflowShortcut, true
	case settingsAppShortcutToggleStackBadge:
		return &settings.StackBadgeToggleShortcut, true
	}
	return nil, false
}

// settingsAppShortcutRow is the recorder row of an internal binding.
func settingsAppShortcutRow(settings SettingsSnapshot, key, title string, editable bool) settingsControl {
	field, _ := settingsAppShortcut(&settings, key)
	var chords []Shortcut
	if *field != nil {
		chords = []Shortcut{**field}
	}
	return settingsShortcutRecorder(settingsAppShortcutPrefix+key, localize.Text(title), chords, editable)
}

// settingsShortcutError is a refused recording, worded for the window.
type settingsShortcutError struct{ message string }

func (e *settingsShortcutError) Error() string { return e.message }

// parseRecordedChord maps the recorder's value, a virtual keycode and the Cocoa
// modifier flags, to a key name and modifiers.
func parseRecordedChord(value string) (string, []string, error) {
	fields := strings.Fields(value)
	if len(fields) != 2 {
		return "", nil, fmt.Errorf("settings window: a recorded shortcut must be a keycode and modifier flags, got %q", value)
	}
	code, err1 := strconv.ParseUint(fields[0], 10, 32)
	flags, err2 := strconv.ParseUint(fields[1], 10, 64)
	if err1 != nil || err2 != nil {
		return "", nil, fmt.Errorf("settings window: a recorded shortcut must be a keycode and modifier flags, got %q", value)
	}
	key, ok := carbonKeyNames[uint32(code)]
	if !ok {
		return "", nil, &settingsShortcutError{localize.Text("This key can't be used in a shortcut.")}
	}
	mods, _ := rectangleModifiers(flags)
	if mods == nil {
		mods = []string{}
	}
	return key, mods, nil
}

// shortcutChordOwner names what already uses a chord, other than the entries
// skip reports true for, or returns "".
func shortcutChordOwner(settings SettingsSnapshot, key string, mods []string, skipEntry func(Shortcut) bool, skipApp string) string {
	chord := shortcutChord(key, mods)
	for _, s := range settings.Shortcuts {
		if skipEntry != nil && skipEntry(s) {
			continue
		}
		if shortcutChord(s.Key, s.Modifiers) == chord {
			titles := make([]string, 0, len(shortcutActionList(s)))
			for _, a := range shortcutActionList(s) {
				titles = append(titles, settingsActionTitle(a))
			}
			return strings.Join(titles, " → ")
		}
	}
	for _, app := range []struct{ key, title string }{
		{settingsAppShortcutToggleTodo, "Toggle Todo"},
		{settingsAppShortcutReflowTodo, "Reflow Todo"},
		{settingsAppShortcutToggleStackBadge, "Toggle window list"},
	} {
		if app.key == skipApp {
			continue
		}
		field, _ := settingsAppShortcut(&settings, app.key)
		if s := *field; s != nil && shortcutChord(s.Key, s.Modifiers) == chord {
			return localize.Text(app.title)
		}
	}
	return ""
}

// settingsShortcutValidate validates next as the configuration file is
// validated, and words the common refusals for the window.
func settingsShortcutValidate(next SettingsSnapshot) (SettingsSnapshot, error) {
	validated, err := validateSettings(next)
	if err == nil {
		return validated, nil
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "at least one modifier is required"):
		return SettingsSnapshot{}, &settingsShortcutError{localize.Text("A shortcut needs a modifier key unless Remove keyboard shortcut restrictions is on.")}
	case strings.Contains(msg, "shortcuts must contain between 1 and 32 entries"):
		if len(next.Shortcuts) == 0 {
			return SettingsSnapshot{}, &settingsShortcutError{localize.Text("At least one shortcut must stay bound.")}
		}
		return SettingsSnapshot{}, &settingsShortcutError{localize.Text("At most 32 shortcuts can be bound.")}
	}
	return SettingsSnapshot{}, err
}

func usedByError(owner string) error {
	return &settingsShortcutError{localize.Format(localize.Text("This shortcut is already used by %@."), owner)}
}

// applySettingsShortcutChange applies a recorder's value for a window action.
func applySettingsShortcutChange(settings *SettingsSnapshot, action, value string) (bool, error) {
	def, ok := LookupAction(action)
	if action == "restore" {
		def, ok = ActionDefinition{Name: "restore"}, true
	}
	if !ok || def.Name != action {
		return false, fmt.Errorf("settings window: unknown action %q", action)
	}
	isEntry := func(s Shortcut) bool { return s.Action == action && len(s.Actions) == 0 }
	next := *settings
	next.Shortcuts = nil
	if value == "" {
		for _, s := range settings.Shortcuts {
			if !isEntry(s) {
				next.Shortcuts = append(next.Shortcuts, s)
			}
		}
		if len(next.Shortcuts) == len(settings.Shortcuts) {
			return false, nil
		}
	} else {
		key, mods, err := parseRecordedChord(value)
		if err != nil {
			return false, err
		}
		existing := singleActionShortcuts(settings.Shortcuts, action)
		if len(existing) > 0 && shortcutChord(existing[0].Key, existing[0].Modifiers) == shortcutChord(key, mods) {
			return false, nil
		}
		first := true
		if owner := shortcutChordOwner(*settings, key, mods, func(s Shortcut) bool {
			// The entry the new chord replaces does not conflict with it.
			if first && isEntry(s) {
				first = false
				return true
			}
			return false
		}, ""); owner != "" {
			return false, usedByError(owner)
		}
		replaced := false
		for _, s := range settings.Shortcuts {
			if !replaced && isEntry(s) {
				s = Shortcut{Key: key, Modifiers: mods, Action: action}
				replaced = true
			}
			next.Shortcuts = append(next.Shortcuts, s)
		}
		if !replaced {
			next.Shortcuts = append(next.Shortcuts, Shortcut{Key: key, Modifiers: mods, Action: action})
		}
	}
	validated, err := settingsShortcutValidate(next)
	if err != nil {
		return false, err
	}
	*settings = validated
	return true, nil
}

// applySettingsAppShortcutChange applies a recorder's value for an internal binding.
func applySettingsAppShortcutChange(settings *SettingsSnapshot, key, value string) (bool, error) {
	if _, ok := settingsAppShortcut(settings, key); !ok {
		return false, fmt.Errorf("settings window: unknown shortcut %q", key)
	}
	next := *settings
	field, _ := settingsAppShortcut(&next, key)
	if value == "" {
		if *field == nil {
			return false, nil
		}
		*field = nil
	} else {
		k, mods, err := parseRecordedChord(value)
		if err != nil {
			return false, err
		}
		if *field != nil && shortcutChord((*field).Key, (*field).Modifiers) == shortcutChord(k, mods) {
			return false, nil
		}
		if owner := shortcutChordOwner(*settings, k, mods, nil, key); owner != "" {
			return false, usedByError(owner)
		}
		*field = &Shortcut{Key: k, Modifiers: mods}
	}
	validated, err := settingsShortcutValidate(next)
	if err != nil {
		return false, err
	}
	*settings = validated
	return true, nil
}

// settingsPresetName is the preset the settings select.
func settingsPresetName(settings SettingsSnapshot) string {
	if settings.ShortcutPreset == "" {
		return shortcutPresetGo
	}
	return settings.ShortcutPreset
}

// restoreDefaultShortcuts replaces the shortcut list with the selected preset's
// defaults. With snapAreas it also clears the snap area maps, as upstream's
// Restore Default Shortcuts & Snap Areas does.
func restoreDefaultShortcuts(settings *SettingsSnapshot, snapAreas bool) (bool, error) {
	shortcuts, err := shortcutPresetShortcuts(settingsPresetName(*settings))
	if err != nil {
		return false, err
	}
	changed := !slices.EqualFunc(shortcuts, settings.Shortcuts, func(a, b Shortcut) bool {
		return shortcutChord(a.Key, a.Modifiers) == shortcutChord(b.Key, b.Modifiers) && slices.Equal(shortcutActionList(a), shortcutActionList(b))
	})
	settings.Shortcuts = shortcuts
	if snapAreas {
		changed = changed || settings.LandscapeSnapAreas != nil || settings.PortraitSnapAreas != nil
		settings.LandscapeSnapAreas = nil
		settings.PortraitSnapAreas = nil
	}
	return changed, nil
}

// isShortcutChangeID reports whether id is a recorder, whose refusals the
// window shows on the row.
func isShortcutChangeID(id string) bool {
	return strings.HasPrefix(id, settingsShortcutPrefix) || strings.HasPrefix(id, settingsAppShortcutPrefix)
}

// settingsRowError is the window caption of a refused change, or "" when err
// is not one the window words itself.
func settingsRowError(err error) string {
	var refused *settingsShortcutError
	if errors.As(err, &refused) {
		return refused.message
	}
	return ""
}
