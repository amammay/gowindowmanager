package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"
)

// rectangleModifierFlags lists the NSEvent modifier bits this project imports,
// in the modifier order validateShortcuts emits.
var rectangleModifierFlags = []struct {
	flag uint64
	name string
}{
	{1 << 18, "Control"},
	{1 << 19, "Option"},
	{1 << 17, "Shift"},
	{1 << 20, "Command"},
}

// carbonKeyNames is the reverse of carbonKeys. When two names share a virtual
// keycode the lexically first name wins; a test asserts there are no such pairs.
var carbonKeyNames = func() map[uint32]string {
	names := make([]string, 0, len(carbonKeys))
	for name := range carbonKeys {
		names = append(names, name)
	}
	sort.Strings(names)
	m := make(map[uint32]string, len(names))
	for _, name := range names {
		if _, dup := m[carbonKeys[name]]; !dup {
			m[carbonKeys[name]] = name
		}
	}
	return m
}()

// rectangleActionFor maps an upstream camelCase action to this project's action
// name and its position in the action catalogue. The bool reports whether the
// action may not be part of an action cycle (multi-window and stacked-window
// actions). restore is session-only and is placed after the catalogue, as the
// actions command lists it.
func rectangleActionFor(upstream string) (name string, rejectedInCycle bool, pos int, ok bool) {
	action := rectangleActionName(upstream)
	// Rectangle reads shortcuts by its own spelling only. A kebab-case name or one
	// of this project's aliases is not that spelling, and accepting it would bind
	// one action twice.
	if action == "restore" && upstream != "restore" {
		return "", false, 0, false
	}
	catalogue := ActionList()
	if action == "restore" {
		return "restore", false, len(catalogue), true
	}
	def, found := LookupAction(action)
	if !found || rectangleUpstreamName(def.Name) != upstream {
		return "", false, 0, false
	}
	for i, d := range catalogue {
		if d.Name == def.Name {
			return def.Name, def.kind == kindMultiWindow || def.kind == kindStackCycle || def.kind == kindTodo, i, true
		}
	}
	return "", false, 0, false
}

// rectangleActionName converts an upstream camelCase name to this project's
// kebab-case spelling, as scripts/check_action_parity.py does.
func rectangleActionName(upstream string) string {
	var b strings.Builder
	for i, r := range upstream {
		if i > 0 && unicode.IsUpper(r) {
			b.WriteByte('-')
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// rectangleKeyName maps a macOS virtual keycode to this project's key name.
func rectangleKeyName(code int64) (string, bool) {
	if code < 0 || code > 0xFFFF {
		return "", false
	}
	if name, ok := mouseButtonForKeyCode(code); ok {
		return name, true
	}
	name, ok := carbonKeyNames[uint32(code)]
	return name, ok
}

// rectangleModifiers returns the supported modifiers in validateShortcuts order
// and the flag bits this project does not support.
func rectangleModifiers(flags uint64) ([]string, uint64) {
	var mods []string
	var known uint64
	for _, m := range rectangleModifierFlags {
		known |= m.flag
		if flags&m.flag != 0 {
			mods = append(mods, m.name)
		}
	}
	return mods, flags &^ known
}

// decodeRectangleShortcut reads the keyCode and modifierFlags of one upstream
// shortcut.
func decodeRectangleShortcut(raw json.RawMessage) (int64, uint64, error) {
	var entry struct {
		KeyCode       *int64 `json:"keyCode"`
		ModifierFlags *int64 `json:"modifierFlags"`
	}
	if err := json.Unmarshal(raw, &entry); err != nil {
		return 0, 0, fmt.Errorf("shortcut must be an object: %w", err)
	}
	if entry.KeyCode == nil || entry.ModifierFlags == nil {
		return 0, 0, fmt.Errorf("shortcut must have integer keyCode and modifierFlags")
	}
	return *entry.KeyCode, uint64(*entry.ModifierFlags), nil
}

// errRectangleNoModifier skips a shortcut that allowAnyShortcut would permit.
var errRectangleNoModifier = errors.New("shortcut has no Shift, Control, Option or Command modifier")

// rectangleBinding reads one upstream shortcut as a key name and modifier flags.
// bound is false without an error when keyCode is negative, which means the
// action is unbound in Rectangle.
func rectangleBinding(raw json.RawMessage) (keyName string, flags uint64, bound bool, err error) {
	keyCode, flags, err := decodeRectangleShortcut(raw)
	if err != nil || keyCode < 0 {
		return "", 0, false, err
	}
	keyName, ok := rectangleKeyName(keyCode)
	if !ok {
		return "", 0, false, fmt.Errorf("keyCode %d has no key name in this project", keyCode)
	}
	return keyName, flags, true, nil
}

// rectangleChordKey names a key combination, as in "Control+Option+A".
func rectangleChordKey(mods []string, keyName string) string {
	return strings.Join(mods, "+") + "+" + keyName
}
