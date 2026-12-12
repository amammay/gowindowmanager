package main

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/amammay/gowindowmanager/internal/textutil"
)

// Shortcut is one Carbon global keyboard shortcut.
type Shortcut struct {
	Key       string   `json:"key"`
	Modifiers []string `json:"modifiers"`
	Action    string   `json:"action,omitempty"`
	Actions   []string `json:"actions,omitempty"`
}

type SubsequentExecutionMode string

const (
	SubsequentNone                    SubsequentExecutionMode = "none"
	SubsequentResize                  SubsequentExecutionMode = "resize"
	SubsequentSwitchSides             SubsequentExecutionMode = "switch-sides"
	SubsequentCycleMonitor            SubsequentExecutionMode = "cycle-monitor"
	SubsequentResizeAndCycleQuadrants SubsequentExecutionMode = "resize-and-cycle-quadrants"
	SubsequentAcrossMonitor           SubsequentExecutionMode = "across-monitor"
	SubsequentAcrossAndResize         SubsequentExecutionMode = "across-and-resize"
)

type listenerConfig = SettingsSnapshot

const (
	shortcutPresetGo                   = "go"
	shortcutPresetSpectacle            = "spectacle"
	shortcutPresetRectangleRecommended = "rectangle-recommended"
)

// shortcutPresetShortcuts returns a validated copy of one built-in preset.
// Rectangle presets intentionally include only actions with unconditional
// pinned defaults and supported local actions/physical key names.
func shortcutPresetShortcuts(name string) ([]Shortcut, error) {
	var shortcuts []Shortcut
	switch name {
	case shortcutPresetGo:
		shortcuts = rectangleRecommendedShortcuts()
	case shortcutPresetSpectacle:
		shortcuts = []Shortcut{
			{Key: "Left", Modifiers: []string{"Command", "Option"}, Action: "left-half"},
			{Key: "Right", Modifiers: []string{"Command", "Option"}, Action: "right-half"},
			{Key: "F", Modifiers: []string{"Command", "Option"}, Action: "maximize"},
			{Key: "Up", Modifiers: []string{"Control", "Option", "Shift"}, Action: "maximize-height"},
			{Key: "Left", Modifiers: []string{"Control", "Option", "Command"}, Action: "previous-display"},
			{Key: "Right", Modifiers: []string{"Control", "Option", "Command"}, Action: "next-display"},
			{Key: "Right", Modifiers: []string{"Control", "Option", "Shift"}, Action: "larger"},
			{Key: "Left", Modifiers: []string{"Control", "Option", "Shift"}, Action: "smaller"},
			{Key: "Down", Modifiers: []string{"Command", "Option"}, Action: "bottom-half"},
			{Key: "Up", Modifiers: []string{"Command", "Option"}, Action: "top-half"},
			{Key: "M", Modifiers: []string{"Command", "Option"}, Action: "center"},
			{Key: "Left", Modifiers: []string{"Command", "Control", "Shift"}, Action: "bottom-left"},
			{Key: "Right", Modifiers: []string{"Command", "Control", "Shift"}, Action: "bottom-right"},
			{Key: "Left", Modifiers: []string{"Control", "Command"}, Action: "top-left"},
			{Key: "Right", Modifiers: []string{"Control", "Command"}, Action: "top-right"},
			{Key: "Delete", Modifiers: []string{"Control", "Option"}, Action: "restore"},
		}
	case shortcutPresetRectangleRecommended:
		shortcuts = rectangleRecommendedShortcuts()
	default:
		return nil, fmt.Errorf("unsupported shortcutPreset %q (supported: go, spectacle, rectangle-recommended)", name)
	}
	return validateShortcuts(shortcuts)
}

// rectangleRecommendedShortcuts returns a new copy of upstream's
// alternateDefault shortcuts, the set Rectangle ships with as its recommended
// defaults. It is the listener's built-in shortcut list and the shortcuts of
// both the go and rectangle-recommended presets.
func rectangleRecommendedShortcuts() []Shortcut {
	return []Shortcut{
		{Key: "Left", Modifiers: []string{"Control", "Option"}, Action: "left-half"},
		{Key: "Right", Modifiers: []string{"Control", "Option"}, Action: "right-half"},
		{Key: "Down", Modifiers: []string{"Control", "Option"}, Action: "bottom-half"},
		{Key: "Up", Modifiers: []string{"Control", "Option"}, Action: "top-half"},
		{Key: "J", Modifiers: []string{"Control", "Option"}, Action: "bottom-left"},
		{Key: "K", Modifiers: []string{"Control", "Option"}, Action: "bottom-right"},
		{Key: "U", Modifiers: []string{"Control", "Option"}, Action: "top-left"},
		{Key: "I", Modifiers: []string{"Control", "Option"}, Action: "top-right"},
		{Key: "Return", Modifiers: []string{"Control", "Option"}, Action: "maximize"},
		{Key: "Up", Modifiers: []string{"Control", "Option", "Shift"}, Action: "maximize-height"},
		{Key: "Left", Modifiers: []string{"Control", "Option", "Command"}, Action: "previous-display"},
		{Key: "Right", Modifiers: []string{"Control", "Option", "Command"}, Action: "next-display"},
		{Key: "Equal", Modifiers: []string{"Control", "Option"}, Action: "larger"},
		{Key: "Minus", Modifiers: []string{"Control", "Option"}, Action: "smaller"},
		{Key: "M", Modifiers: []string{"Control", "Option"}, Action: "center"},
		{Key: "A", Modifiers: []string{"Control", "Option"}, Action: "almost-maximize"},
		{Key: "Delete", Modifiers: []string{"Control", "Option"}, Action: "restore"},
		{Key: "D", Modifiers: []string{"Control", "Option"}, Action: "first-third"},
		{Key: "E", Modifiers: []string{"Control", "Option"}, Action: "first-two-thirds"},
		{Key: "F", Modifiers: []string{"Control", "Option"}, Action: "center-third"},
		{Key: "T", Modifiers: []string{"Control", "Option"}, Action: "last-two-thirds"},
		{Key: "G", Modifiers: []string{"Control", "Option"}, Action: "last-third"},
		// Upstream binds centerTwoThirds only when installVersion > 94. This
		// port has no install marker and is a fresh install of a current
		// build, so the condition always holds.
		{Key: "R", Modifiers: []string{"Control", "Option"}, Action: "center-two-thirds"},
	}
}

func loadListenerConfig(path string) (listenerConfig, error) {
	if path == "" {
		return validateSettings(DefaultSettings())
	}
	f, err := os.Open(path)
	if err != nil {
		return listenerConfig{}, &classifiedDiagnosticError{diagnosticConfigRead, fmt.Errorf("open shortcut config: %w", err)}
	}
	defer f.Close()
	settings, err := decodeListenerConfig(f)
	if err != nil {
		return listenerConfig{}, &classifiedDiagnosticError{diagnosticInvalidConfig, err}
	}
	return settings, nil
}

func decodeListenerConfig(r io.Reader) (listenerConfig, error) {
	return DecodeSettings(r)
}

var carbonKeys = func() map[string]uint32 {
	m := map[string]uint32{"Left": 0x7B, "Right": 0x7C, "Down": 0x7D, "Up": 0x7E, "Return": 0x24, "Tab": 0x30, "Space": 0x31, "Escape": 0x35, "Delete": 0x33}
	// Function key codes follow Apple's Carbon HIToolbox/Events.h values.
	functionKeys := map[string]uint32{
		"F1": 0x7A, "F2": 0x78, "F3": 0x63, "F4": 0x76, "F5": 0x60,
		"F6": 0x61, "F7": 0x62, "F8": 0x64, "F9": 0x65, "F10": 0x6D,
		"F11": 0x67, "F12": 0x6F, "F13": 0x69, "F14": 0x6B, "F15": 0x71,
		"F16": 0x6A, "F17": 0x40, "F18": 0x4F, "F19": 0x50, "F20": 0x5A,
	}
	for k, v := range functionKeys {
		m[k] = v
	}
	// ANSI names identify physical US keyboard positions, independent of the
	// character produced by the active keyboard layout.
	ansiKeys := map[string]uint32{
		"1": 0x12, "2": 0x13, "3": 0x14, "4": 0x15, "5": 0x17,
		"6": 0x16, "7": 0x1A, "8": 0x1C, "9": 0x19, "0": 0x1D,
		"Equal": 0x18, "Minus": 0x1B, "RightBracket": 0x1E, "LeftBracket": 0x21,
		"Quote": 0x27, "Semicolon": 0x29, "Backslash": 0x2A, "Comma": 0x2B,
		"Slash": 0x2C, "Period": 0x2F, "Grave": 0x32,
	}
	for k, v := range ansiKeys {
		m[k] = v
	}
	keypadKeys := map[string]uint32{
		"KeypadDecimal": 0x41, "KeypadMultiply": 0x43, "KeypadPlus": 0x45,
		"KeypadClear": 0x47, "KeypadDivide": 0x4B, "KeypadEnter": 0x4C,
		"KeypadMinus": 0x4E, "KeypadEquals": 0x51, "Keypad0": 0x52,
		"Keypad1": 0x53, "Keypad2": 0x54, "Keypad3": 0x55, "Keypad4": 0x56,
		"Keypad5": 0x57, "Keypad6": 0x58, "Keypad7": 0x59, "Keypad8": 0x5B,
		"Keypad9": 0x5C,
	}
	for k, v := range keypadKeys {
		m[k] = v
	}
	letters := map[string]uint32{"A": 0x00, "S": 0x01, "D": 0x02, "F": 0x03, "H": 0x04, "G": 0x05, "Z": 0x06, "X": 0x07, "C": 0x08, "V": 0x09, "B": 0x0B, "Q": 0x0C, "W": 0x0D, "E": 0x0E, "R": 0x0F, "Y": 0x10, "T": 0x11, "O": 0x1F, "U": 0x20, "I": 0x22, "P": 0x23, "L": 0x25, "J": 0x26, "K": 0x28, "N": 0x2D, "M": 0x2E}
	for k, v := range letters {
		m[k] = v
	}
	return m
}()

// validateShortcuts is the structural check shared by every shortcut consumer:
// key names, actions, modifier names, duplicate chords and the 32-entry cap. It
// accepts a shortcut with no modifiers. The modifier requirement is a policy
// that only validateSettings applies, because it depends on allowAnyShortcut.
func validateShortcuts(in []Shortcut) ([]Shortcut, error) {
	if len(in) == 0 || len(in) > 32 {
		return nil, fmt.Errorf("shortcuts must contain between 1 and 32 entries")
	}
	seen := map[string]bool{}
	out := make([]Shortcut, len(in))
	for i, s := range in {
		prefix := fmt.Sprintf("shortcut %d", i+1)
		canonical, err := shortcutKeyName(s.Key, prefix)
		if err != nil {
			return nil, err
		}
		actions, err := normalizeShortcutActions(s, i+1)
		if err != nil {
			return nil, err
		}
		ordered, err := shortcutModifierList(s.Modifiers, prefix)
		if err != nil {
			return nil, err
		}
		combo := shortcutChord(canonical, ordered)
		if seen[combo] {
			return nil, fmt.Errorf("shortcut %d: duplicate shortcut %s", i+1, combo)
		}
		seen[combo] = true
		if len(actions) == 1 {
			out[i] = Shortcut{Key: canonical, Modifiers: ordered, Action: actions[0]}
		} else {
			out[i] = Shortcut{Key: canonical, Modifiers: ordered, Actions: actions}
		}
	}
	return out, nil
}

// shortcutKeyName returns the canonical key name for raw. Names are
// case-insensitive, and Enter is accepted for Return. A mouse-button name
// (MiddleButton, Button4 to Button32) is accepted too; see mouse_button_shortcut.go.
// Errors use prefix.
func shortcutKeyName(raw, prefix string) (string, error) {
	key := textutil.ASCIIUpper(strings.TrimSpace(raw))
	if key == "ENTER" {
		key = "RETURN"
	}
	for k := range carbonKeys {
		if strings.ToUpper(k) == key {
			return k, nil
		}
	}
	if button, ok := mouseButtonNumber(key); ok {
		name, _ := mouseButtonName(button)
		return name, nil
	}
	return "", fmt.Errorf("%s: unsupported key %q", prefix, raw)
}

// shortcutModifierList returns the modifiers in the canonical order Control,
// Option, Shift, Command. It rejects unknown and duplicate names. Errors use prefix.
func shortcutModifierList(raw []string, prefix string) ([]string, error) {
	mods := map[string]bool{}
	for _, r := range raw {
		m := textutil.ASCIILower(strings.TrimSpace(r))
		if m == "cmd" || m == "meta" {
			m = "command"
		}
		if m == "ctrl" {
			m = "control"
		}
		switch m {
		case "control", "option", "shift", "command":
		default:
			return nil, fmt.Errorf("%s: unsupported modifier %q", prefix, r)
		}
		if mods[m] {
			return nil, fmt.Errorf("%s: duplicate modifier %q", prefix, r)
		}
		mods[m] = true
	}
	ordered := []string{}
	for _, m := range []string{"Control", "Option", "Shift", "Command"} {
		if mods[strings.ToLower(m)] {
			ordered = append(ordered, m)
		}
	}
	return ordered, nil
}

// shortcutChord is the identity of a key and modifier set, with the modifiers in
// canonical order. Two shortcuts with the same chord cannot both be bound.
func shortcutChord(key string, mods []string) string {
	ordered := []string{}
	for _, m := range []string{"Control", "Option", "Shift", "Command"} {
		if slices.Contains(mods, m) {
			ordered = append(ordered, m)
		}
	}
	return strings.Join(ordered, "+") + "+" + key
}

// requireShortcutModifiers is the modifier policy applied to validated shortcuts
// unless allowAnyShortcut is set. Shortcuts are numbered from 1 as in
// validateShortcuts errors. A mouse-button shortcut needs no modifier, as upstream's
// recorder accepts a bare button press.
func requireShortcutModifiers(validated []Shortcut) error {
	for i, s := range validated {
		if len(s.Modifiers) == 0 && !isMouseButtonKey(s.Key) {
			return fmt.Errorf("shortcut %d: at least one modifier is required", i+1)
		}
	}
	return nil
}

func normalizeShortcutActions(s Shortcut, shortcutNumber int) ([]string, error) {
	if s.Action != "" && s.Actions != nil {
		return nil, fmt.Errorf("shortcut %d: action and actions are mutually exclusive", shortcutNumber)
	}
	rawActions := s.Actions
	if rawActions == nil {
		if strings.TrimSpace(s.Action) == "" {
			return nil, fmt.Errorf("shortcut %d: action is required", shortcutNumber)
		}
		rawActions = []string{s.Action}
	} else if len(rawActions) < 2 || len(rawActions) > 32 {
		return nil, fmt.Errorf("shortcut %d: actions must contain between 2 and 32 entries", shortcutNumber)
	}
	seen := map[string]bool{}
	actions := make([]string, len(rawActions))
	for i, raw := range rawActions {
		action := textutil.ASCIILower(strings.TrimSpace(raw))
		def, ok := LookupAction(action)
		if action == "restore" {
			ok = true
			def.Name = "restore"
		}
		if !ok {
			return nil, fmt.Errorf("shortcut %d: invalid action %q", shortcutNumber, raw)
		}
		if len(rawActions) > 1 && def.kind == kindMultiWindow {
			return nil, fmt.Errorf("shortcut %d: multi-window action %q cannot be used in an action cycle", shortcutNumber, def.Name)
		}
		if len(rawActions) > 1 && def.kind == kindStackCycle {
			return nil, fmt.Errorf("shortcut %d: stacked-window action %q cannot be used in an action cycle", shortcutNumber, def.Name)
		}
		if len(rawActions) > 1 && def.kind == kindTodo {
			return nil, fmt.Errorf("shortcut %d: Todo action %q cannot be used in an action cycle", shortcutNumber, def.Name)
		}
		if seen[def.Name] {
			return nil, fmt.Errorf("shortcut %d: duplicate action %q in cycle", shortcutNumber, def.Name)
		}
		seen[def.Name] = true
		actions[i] = def.Name
	}
	return actions, nil
}

func shortcutActionList(s Shortcut) []string {
	if len(s.Actions) > 0 {
		return append([]string(nil), s.Actions...)
	}
	return []string{s.Action}
}

func carbonShortcutValues(shortcuts []Shortcut) ([]uint32, []uint32) {
	keys, mods := make([]uint32, len(shortcuts)), make([]uint32, len(shortcuts))
	for i, s := range shortcuts {
		// A mouse-button shortcut has no Carbon key; the listener never registers one.
		keys[i] = carbonKeys[s.Key]
		mods[i] = carbonModifierMask(s.Modifiers)
	}
	return keys, mods
}
