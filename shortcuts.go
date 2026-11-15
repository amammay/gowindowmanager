package main

import (
	"encoding/json"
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

type shortcutConfig struct {
	Shortcuts                        json.RawMessage `json:"shortcuts"`
	RepeatedMaximizeRestoresPrevious bool            `json:"repeatedMaximizeRestoresPrevious,omitempty"`
	SubsequentExecutionMode          string          `json:"subsequentExecutionMode,omitempty"`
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

type listenerConfig struct {
	Shortcuts                        []Shortcut
	RepeatedMaximizeRestoresPrevious bool
	SubsequentExecutionMode          SubsequentExecutionMode
}

func defaultShortcuts() []Shortcut {
	return []Shortcut{{"Left", []string{"Control", "Option"}, "left-half"}, {"Right", []string{"Control", "Option"}, "right-half"}, {"Return", []string{"Control", "Option"}, "maximize"}}
}

func loadShortcuts(path string) ([]Shortcut, error) {
	c, err := loadListenerConfig(path)
	return c.Shortcuts, err
}

func loadListenerConfig(path string) (listenerConfig, error) {
	if path == "" {
		s, err := validateShortcuts(defaultShortcuts())
		return listenerConfig{Shortcuts: s, SubsequentExecutionMode: SubsequentNone}, err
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
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var c shortcutConfig
	if err := dec.Decode(&c); err != nil {
		return listenerConfig{}, fmt.Errorf("decode shortcut config: %w", err)
	}
	if err := ensureJSONEOF(dec); err != nil {
		return listenerConfig{}, err
	}
	mode := SubsequentNone
	if c.SubsequentExecutionMode != "" {
		mode = SubsequentExecutionMode(c.SubsequentExecutionMode)
	}
	switch mode {
	case SubsequentNone, SubsequentResize, SubsequentSwitchSides, SubsequentCycleMonitor, SubsequentResizeAndCycleQuadrants, SubsequentAcrossMonitor, SubsequentAcrossAndResize:
	default:
		return listenerConfig{}, fmt.Errorf("unsupported subsequentExecutionMode %q", c.SubsequentExecutionMode)
	}
	var configured []Shortcut
	if len(c.Shortcuts) == 0 {
		configured = defaultShortcuts()
	} else {
		if err := json.Unmarshal(c.Shortcuts, &configured); err != nil {
			return listenerConfig{}, fmt.Errorf("decode shortcut list: %w", err)
		}
		if configured == nil {
			return listenerConfig{}, fmt.Errorf("shortcut list must be an array")
		}
	}
	s, err := validateShortcuts(configured)
	return listenerConfig{Shortcuts: s, RepeatedMaximizeRestoresPrevious: c.RepeatedMaximizeRestoresPrevious, SubsequentExecutionMode: mode}, err
}

func ensureJSONEOF(dec *json.Decoder) error {
	var extra any
	if err := dec.Decode(&extra); err == io.EOF {
		return nil
	} else if err != nil {
		return fmt.Errorf("decode shortcut config: %w", err)
	}
	return fmt.Errorf("decode shortcut config: multiple JSON values")
}

var carbonKeys = func() map[string]uint32 {
	m := map[string]uint32{"Left": 0x7B, "Right": 0x7C, "Down": 0x7D, "Up": 0x7E, "Return": 0x24, "Tab": 0x30, "Space": 0x31, "Escape": 0x35, "Delete": 0x33}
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
