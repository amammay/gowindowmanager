package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/amammay/gowindowmanager/internal/snaparea"
)

// errRectangleNotExportable marks a setting that has no Rectangle equivalent. The
// exporter reports it as a skipped note and leaves the key out of the document.
var errRectangleNotExportable = errors.New("no Rectangle equivalent")

// rectangleDirectionalNames maps upstream Directional raw values to the keys of
// a snap-area map. Upstream's center (9) is never configured, so it has no name.
var rectangleDirectionalNames = map[int]snaparea.Directional{
	1: snaparea.DirTopLeft,
	2: snaparea.DirTop,
	3: snaparea.DirTopRight,
	4: snaparea.DirLeft,
	5: snaparea.DirRight,
	6: snaparea.DirBottomLeft,
	7: snaparea.DirBottom,
	8: snaparea.DirBottomRight,
}

// rectangleSnapAreaDocument converts the JSON text of an upstream
// [Directional: SnapAreaConfig] into the versioned snap-area map. Swift's
// JSONEncoder writes a dictionary whose key is a Directional, which is neither
// String nor Int, as an unkeyed array that alternates key and value, for example
// [1,{"action":15},4,{"compound":-2}]. An empty array is a configured map with no
// areas. Each key is converted through the raw-value tables, and an unknown
// value, a duplicate key, or an entry with both action and compound is an error,
// so the whole map is left at the default by the caller. Actions the project
// cannot represent are rejected by validateSnapAreaMap at the settings boundary.
func rectangleSnapAreaDocument(encoded string) (map[string]snapAreaConfigDocument, error) {
	var items []json.RawMessage
	if err := json.Unmarshal([]byte(encoded), &items); err != nil || items == nil {
		return nil, fmt.Errorf("string member must hold a JSON array of directional and snap area pairs")
	}
	if len(items)%2 != 0 {
		return nil, fmt.Errorf("string member must alternate directional keys and snap area values")
	}
	doc := make(map[string]snapAreaConfigDocument, len(items)/2)
	for i := 0; i < len(items); i += 2 {
		var raw int
		if err := json.Unmarshal(items[i], &raw); err != nil {
			return nil, fmt.Errorf("directional key must be an integer: %w", err)
		}
		d, ok := rectangleDirectionalNames[raw]
		if !ok {
			return nil, fmt.Errorf("directional %d is not a snap area", raw)
		}
		name := snapDirectionalKeys[d]
		if _, dup := doc[name]; dup {
			return nil, fmt.Errorf("directional %d appears more than once", raw)
		}
		var value struct {
			Action   *int `json:"action"`
			Compound *int `json:"compound"`
		}
		if err := json.Unmarshal(items[i+1], &value); err != nil {
			return nil, fmt.Errorf("snap area for directional %d must be an object: %w", raw, err)
		}
		if value.Action != nil && value.Compound != nil {
			return nil, fmt.Errorf("snap area for directional %d sets both action and compound", raw)
		}
		var entry snapAreaConfigDocument
		if value.Action != nil {
			camel, ok := rectangleWindowActionCases[*value.Action]
			if !ok {
				return nil, fmt.Errorf("action %d is not a Rectangle window action", *value.Action)
			}
			action, _, _, found := rectangleActionFor(camel)
			if !found {
				return nil, fmt.Errorf("action %s has no equivalent in this project", camel)
			}
			entry.Action = action
		}
		if value.Compound != nil {
			key, ok := snapCompoundKeys[snaparea.CompoundArea(*value.Compound)]
			if !ok {
				return nil, fmt.Errorf("compound %d is not a Rectangle compound snap area", *value.Compound)
			}
			entry.Compound = key
		}
		doc[name] = entry
	}
	return doc, nil
}

// rectangleSnapAreaJSON is the inverse of rectangleSnapAreaDocument. It returns
// the compact JSON text of upstream's dictionary for m, with the directionals in
// ascending raw-value order so identical input gives identical text. An action
// with no Rectangle case name returns errRectangleNotExportable.
func rectangleSnapAreaJSON(m map[snaparea.Directional]snaparea.Config) (string, error) {
	items := []any{}
	for _, d := range snapDirectionalOrder {
		config, ok := m[d]
		if !ok {
			continue
		}
		value := map[string]any{}
		switch {
		case config.Action != "":
			raw, found := rectangleWindowActionRaw[rectangleUpstreamName(config.Action)]
			if !found {
				return "", fmt.Errorf("action %q: %w", config.Action, errRectangleNotExportable)
			}
			value["action"] = raw
		case config.Compound != 0:
			value["compound"] = int(config.Compound)
		}
		items = append(items, int(d), value)
	}
	data, err := json.Marshal(items)
	if err != nil {
		return "", fmt.Errorf("encode snap areas: %w", err)
	}
	return string(data), nil
}
