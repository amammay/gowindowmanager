package main

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// Shortcut is one Carbon global keyboard shortcut.
type Shortcut struct {
	Key       string   `json:"key"`
	Modifiers []string `json:"modifiers"`
	Action    string   `json:"action"`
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

func defaultShortcuts() []Shortcut {
	return DefaultSettings().Shortcuts
}

func loadShortcuts(path string) ([]Shortcut, error) {
	c, err := loadListenerConfig(path)
	return c.Shortcuts, err
}

func loadListenerConfig(path string) (listenerConfig, error) {
	if path == "" {
		return validateSettings(DefaultSettings())
	}
	f, err := os.Open(path)
	if err != nil {
		return listenerConfig{}, fmt.Errorf("open shortcut config: %w", err)
	}
	defer f.Close()
	return decodeListenerConfig(f)
}

func decodeShortcuts(r io.Reader) ([]Shortcut, error) {
	c, err := decodeListenerConfig(r)
	return c.Shortcuts, err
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
	letters := map[string]uint32{"A": 0x00, "S": 0x01, "D": 0x02, "F": 0x03, "H": 0x04, "G": 0x05, "Z": 0x06, "X": 0x07, "C": 0x08, "V": 0x09, "B": 0x0B, "Q": 0x0C, "W": 0x0D, "E": 0x0E, "R": 0x0F, "Y": 0x10, "T": 0x11, "O": 0x1F, "U": 0x20, "I": 0x22, "P": 0x23, "L": 0x25, "J": 0x26, "K": 0x28, "N": 0x2D, "M": 0x2E}
	for k, v := range letters {
		m[k] = v
	}
	return m
}()

func validateShortcuts(in []Shortcut) ([]Shortcut, error) {
	if len(in) == 0 || len(in) > 32 {
		return nil, fmt.Errorf("shortcuts must contain between 1 and 32 entries")
	}
	seen := map[string]bool{}
	out := make([]Shortcut, len(in))
	for i, s := range in {
		key := strings.ToUpper(strings.TrimSpace(s.Key))
		if key == "ENTER" {
			key = "RETURN"
		}
		var canonical string
		for k := range carbonKeys {
			if strings.ToUpper(k) == key {
				canonical = k
				break
			}
		}
		if canonical == "" {
			return nil, fmt.Errorf("shortcut %d: unsupported key %q", i+1, s.Key)
		}
		mods := map[string]bool{}
		for _, raw := range s.Modifiers {
			m := strings.ToLower(strings.TrimSpace(raw))
			if m == "cmd" || m == "meta" {
				m = "command"
			}
			if m == "ctrl" {
				m = "control"
			}
			switch m {
			case "control", "option", "shift", "command":
			default:
				return nil, fmt.Errorf("shortcut %d: unsupported modifier %q", i+1, raw)
			}
			if mods[m] {
				return nil, fmt.Errorf("shortcut %d: duplicate modifier %q", i+1, raw)
			}
			mods[m] = true
		}
		if len(mods) == 0 {
			return nil, fmt.Errorf("shortcut %d: at least one modifier is required", i+1)
		}
		ordered := []string{}
		for _, m := range []string{"Control", "Option", "Shift", "Command"} {
			if mods[strings.ToLower(m)] {
				ordered = append(ordered, m)
			}
		}
		action := strings.ToLower(strings.TrimSpace(s.Action))
		def, ok := LookupAction(action)
		if action == "restore" {
			ok = true
			def.Name = "restore"
		}
		if !ok {
			return nil, fmt.Errorf("shortcut %d: invalid action %q", i+1, s.Action)
		}
		action = def.Name
		combo := strings.Join(ordered, "+") + "+" + canonical
		if seen[combo] {
			return nil, fmt.Errorf("shortcut %d: duplicate shortcut %s", i+1, combo)
		}
		seen[combo] = true
		out[i] = Shortcut{Key: canonical, Modifiers: ordered, Action: action}
	}
	return out, nil
}

func carbonShortcutValues(shortcuts []Shortcut) ([]uint32, []uint32) {
	keys, mods := make([]uint32, len(shortcuts)), make([]uint32, len(shortcuts))
	for i, s := range shortcuts {
		keys[i] = carbonKeys[s.Key]
		for _, m := range s.Modifiers {
			switch m {
			case "Control":
				mods[i] |= 1 << 12
			case "Option":
				mods[i] |= 1 << 11
			case "Shift":
				mods[i] |= 1 << 9
			case "Command":
				mods[i] |= 1 << 8
			}
		}
	}
	return keys, mods
}
