package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"strings"

	"github.com/amammay/gowindowmanager/internal/textutil"
)

// This file holds the versioned form of landscapeSnapAreas and portraitSnapAreas:
// the directional keys, the compound and action names, decoding, validation and
// the document encoding. The conversion to and from Rectangle's raw values is in
// rectangle_snap_areas.go.

// snapDirectionalOrder lists the eight directionals that a snap-area map may
// configure, in upstream raw-value order. Center is never configured.
var snapDirectionalOrder = []snaparea.Directional{
	snaparea.DirTopLeft, snaparea.DirTop, snaparea.DirTopRight, snaparea.DirLeft, snaparea.DirRight, snaparea.DirBottomLeft, snaparea.DirBottom, snaparea.DirBottomRight,
}

// snapDirectionalNames maps the keys of a snap-area map to directionals.
var snapDirectionalNames = map[string]snaparea.Directional{
	"top-left":     snaparea.DirTopLeft,
	"top":          snaparea.DirTop,
	"top-right":    snaparea.DirTopRight,
	"left":         snaparea.DirLeft,
	"right":        snaparea.DirRight,
	"bottom-left":  snaparea.DirBottomLeft,
	"bottom":       snaparea.DirBottom,
	"bottom-right": snaparea.DirBottomRight,
}

// snapDirectionalKeys is the inverse of snapDirectionalNames.
var snapDirectionalKeys = func() map[snaparea.Directional]string {
	m := make(map[snaparea.Directional]string, len(snapDirectionalNames))
	for name, d := range snapDirectionalNames {
		m[d] = name
	}
	return m
}()

// snapCompoundNames maps the kebab-case names of the eleven compound snap areas
// to their values.
var snapCompoundNames = map[string]snaparea.CompoundArea{
	"left-top-bottom-half":       snaparea.CompoundLeftTopBottomHalf,
	"right-top-bottom-half":      snaparea.CompoundRightTopBottomHalf,
	"thirds":                     snaparea.CompoundThirds,
	"portrait-thirds-side":       snaparea.CompoundPortraitThirdsSide,
	"halves":                     snaparea.CompoundHalves,
	"top-sixths":                 snaparea.CompoundTopSixths,
	"bottom-sixths":              snaparea.CompoundBottomSixths,
	"fourths":                    snaparea.CompoundFourths,
	"portrait-top-bottom-halves": snaparea.CompoundPortraitTopBottomHalves,
	"top-eighths":                snaparea.CompoundTopEighths,
	"bottom-eighths":             snaparea.CompoundBottomEighths,
}

// snapCompoundKeys is the inverse of snapCompoundNames.
var snapCompoundKeys = func() map[snaparea.CompoundArea]string {
	m := make(map[snaparea.CompoundArea]string, len(snapCompoundNames))
	for name, c := range snapCompoundNames {
		m[c] = name
	}
	return m
}()

// snapDragExcludedActions are the catalogue actions that upstream's
// WindowAction.isDragSnappable rejects, so the drag-snap settings UI does not
// offer them: the display moves, the resizes that step a window, the multi-window
// and stacked-window actions, the specified size, the vertical eighths and sixths,
// the ninths, the corner thirds, and the specific displays. The Todo actions are
// not excluded. A test compares this set with the upstream file.
var snapDragExcludedActions = func() map[string]bool {
	m := map[string]bool{}
	for _, name := range []string{
		"previous-display", "next-display",
		"move-up", "move-down", "move-left", "move-right",
		"specified", "reverse-all", "tile-all", "tile-rows", "tile-columns", "cascade-all",
		"larger", "smaller", "larger-width", "smaller-width",
		"cascade-active-app", "tile-active-app",
		"cycle-stacked-windows", "cycle-stacked-windows-backward",
		"top-left-third", "top-right-third", "bottom-left-third", "bottom-right-third",
		"top-left-ninth", "top-center-ninth", "top-right-ninth",
		"middle-left-ninth", "middle-center-ninth", "middle-right-ninth",
		"bottom-left-ninth", "bottom-center-ninth", "bottom-right-ninth",
	} {
		m[name] = true
	}
	for _, ordinal := range []string{"first", "second", "third", "fourth", "fifth", "sixth", "seventh", "last"} {
		m[ordinal+"-vertical-eighth"] = true
	}
	for _, ordinal := range []string{"first", "second", "third", "fourth", "fifth", "last"} {
		m[ordinal+"-vertical-sixth"] = true
	}
	for _, word := range []string{"one", "two", "three", "four", "five", "six", "seven", "eight", "nine"} {
		m["display-"+word] = true
	}
	return m
}()

// snapAreaConfigDocument is the document form of one snap area. Exactly one of
// Action and Compound is set, or neither for an empty object, which means no snap.
type snapAreaConfigDocument struct {
	Action   string `json:"action,omitempty"`
	Compound string `json:"compound,omitempty"`
}

// decodeSnapAreaMap decodes landscapeSnapAreas or portraitSnapAreas. Explicit
// null is rejected, as is an unknown directional key. An empty object is a
// configured map with no areas, which means nothing snaps. The result is not
// yet validated; validateSnapAreaMap checks the actions and compounds.
func decodeSnapAreaMap(name string, raw json.RawMessage) (map[snaparea.Directional]snaparea.Config, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, fmt.Errorf("%s must be an object", name)
	}
	var entries map[string]json.RawMessage
	if err := json.Unmarshal(raw, &entries); err != nil {
		return nil, fmt.Errorf("invalid %s: %w", name, err)
	}
	if entries == nil {
		return nil, fmt.Errorf("%s must be an object", name)
	}
	out := make(map[snaparea.Directional]snaparea.Config, len(entries))
	for _, key := range sortedRawKeys(entries) {
		d, ok := snapDirectionalNames[key]
		if !ok {
			return nil, fmt.Errorf("%s: %q is not a snap area; use top-left, top, top-right, left, right, bottom-left, bottom or bottom-right", name, key)
		}
		config, err := decodeSnapAreaConfig(name+"."+key, entries[key])
		if err != nil {
			return nil, err
		}
		out[d] = config
	}
	return out, nil
}

// decodeSnapAreaConfig decodes one snap area object with optional action and
// compound string members. Unknown fields and explicit null members are rejected.
func decodeSnapAreaConfig(what string, raw json.RawMessage) (snaparea.Config, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return snaparea.Config{}, fmt.Errorf("%s must be an object", what)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var fields struct {
		Action   json.RawMessage `json:"action"`
		Compound json.RawMessage `json:"compound"`
	}
	if err := dec.Decode(&fields); err != nil {
		return snaparea.Config{}, fmt.Errorf("invalid %s: %w", what, err)
	}
	if err := ensureJSONEOF(dec); err != nil {
		return snaparea.Config{}, err
	}
	var config snaparea.Config
	if len(fields.Action) > 0 {
		if bytes.Equal(bytes.TrimSpace(fields.Action), []byte("null")) {
			return snaparea.Config{}, fmt.Errorf("%s.action must be a string", what)
		}
		if err := json.Unmarshal(fields.Action, &config.Action); err != nil {
			return snaparea.Config{}, fmt.Errorf("invalid %s.action: %w", what, err)
		}
		if strings.TrimSpace(config.Action) == "" {
			return snaparea.Config{}, fmt.Errorf("%s.action must not be empty; omit the action or use {} for no snap", what)
		}
	}
	if len(fields.Compound) > 0 {
		if bytes.Equal(bytes.TrimSpace(fields.Compound), []byte("null")) {
			return snaparea.Config{}, fmt.Errorf("%s.compound must be a string", what)
		}
		var name string
		if err := json.Unmarshal(fields.Compound, &name); err != nil {
			return snaparea.Config{}, fmt.Errorf("invalid %s.compound: %w", what, err)
		}
		c, ok := snapCompoundNames[name]
		if !ok {
			return snaparea.Config{}, fmt.Errorf("%s.compound %q is not a compound snap area", what, name)
		}
		config.Compound = c
	}
	return config, nil
}

// validateSnapAreaMap checks a configured map for the given orientation and
// returns a canonical copy, or nil for an unconfigured map. Each directional must
// be one of the eight snap areas. An entry sets at most one of action and
// compound. An action must be a catalogue action that drag snapping may use, and
// it is stored under its canonical name, so aliases such as max become maximize.
// A compound must apply to its directional and to the orientation, as upstream's
// settings picker offers only those. Upstream does not check this when it reads
// the map, so the check here is what keeps the resolver from computing an area
// that the picker could never have produced.
func validateSnapAreaMap(name string, m map[snaparea.Directional]snaparea.Config, orientation snaparea.Orientation) (map[snaparea.Directional]snaparea.Config, error) {
	if m == nil {
		return nil, nil
	}
	for d := range m {
		if _, ok := snapDirectionalKeys[d]; !ok {
			return nil, fmt.Errorf("%s has directional %d, which is not a snap area", name, int(d))
		}
	}
	out := make(map[snaparea.Directional]snaparea.Config, len(m))
	for _, d := range snapDirectionalOrder {
		config, ok := m[d]
		if !ok {
			continue
		}
		where := name + "." + snapDirectionalKeys[d]
		if config.Action != "" && config.Compound != 0 {
			return nil, fmt.Errorf("%s: set either action or compound, not both", where)
		}
		var canonical snaparea.Config
		switch {
		case config.Action != "":
			def, ok := LookupAction(textutil.ASCIILower(strings.TrimSpace(config.Action)))
			if !ok {
				return nil, fmt.Errorf("%s: invalid action %q", where, config.Action)
			}
			if snapDragExcludedActions[def.Name] {
				return nil, fmt.Errorf("%s: action %q cannot be used for drag snapping", where, def.Name)
			}
			canonical.Action = def.Name
		case config.Compound != 0:
			if err := checkSnapCompound(where, config.Compound, d, orientation); err != nil {
				return nil, err
			}
			canonical.Compound = config.Compound
		}
		out[d] = canonical
	}
	return out, nil
}

// checkSnapCompound reports whether compound may be configured for d in the
// orientation, as upstream's CompoundSnapArea.CompatibleDirectionals and
// compatibleOrientation describe.
func checkSnapCompound(where string, c snaparea.CompoundArea, d snaparea.Directional, orientation snaparea.Orientation) error {
	key, ok := snapCompoundKeys[c]
	if !ok {
		return fmt.Errorf("%s: unknown compound %d", where, int(c))
	}
	if !containsDirectional(c.CompatibleDirectionals(), d) {
		return fmt.Errorf("%s: compound %q cannot be used for this snap area", where, key)
	}
	if !containsOrientation(c.CompatibleOrientations(), orientation) {
		return fmt.Errorf("%s: compound %q cannot be used for %s displays", where, key, orientationName(orientation))
	}
	return nil
}

func containsDirectional(list []snaparea.Directional, d snaparea.Directional) bool {
	for _, x := range list {
		if x == d {
			return true
		}
	}
	return false
}

func containsOrientation(list []snaparea.Orientation, o snaparea.Orientation) bool {
	for _, x := range list {
		if x == o {
			return true
		}
	}
	return false
}

func orientationName(o snaparea.Orientation) string {
	if o == snaparea.OrientationPortrait {
		return "portrait"
	}
	return "landscape"
}

// snapAreaMapJSON returns the versioned document form of a configured map. A nil
// map is unconfigured and returns nil, so the caller omits the key. The map must
// already be validated.
func snapAreaMapJSON(m map[snaparea.Directional]snaparea.Config) (json.RawMessage, error) {
	if m == nil {
		return nil, nil
	}
	doc := make(map[string]snapAreaConfigDocument, len(m))
	for d, config := range m {
		doc[snapDirectionalKeys[d]] = snapAreaConfigDocument{
			Action:   config.Action,
			Compound: snapCompoundKeys[config.Compound],
		}
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return nil, fmt.Errorf("encode snap areas: %w", err)
	}
	return data, nil
}
