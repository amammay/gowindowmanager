package main

import (
	"fmt"
	"strings"
)

// Settings window, snap area pickers (upstream's SnapAreaGridView and
// SnapAreaPicker on SnapAreaSettingsView). Each of the eight directionals of the
// landscape map, and of the portrait map while a portrait display is connected, has
// a popup: no snap, the compounds that fit the directional and orientation, then the
// drag-snappable actions that have a title, in upstream's WindowAction order. The
// popup shows the map in effect, which is the default (migrated) map until one is
// configured, and a choice writes the whole map with that directional changed, as
// upstream's SnapAreaModel.setConfig does. Upstream lays the popups out around a
// picture of a display; here they are rows titled by their directional.

// settingsSnapCompoundOrder is upstream's CompoundSnapArea.all.
var settingsSnapCompoundOrder = []compoundSnapArea{
	compoundLeftTopBottomHalf, compoundRightTopBottomHalf, compoundThirds, compoundPortraitThirdsSide,
	compoundHalves, compoundTopSixths, compoundBottomSixths, compoundFourths,
	compoundPortraitTopBottomHalves, compoundTopEighths, compoundBottomEighths,
}

// settingsSnapCompoundTitles is upstream's CompoundSnapArea.displayName.
var settingsSnapCompoundTitles = map[compoundSnapArea]string{
	compoundLeftTopBottomHalf:       "Left side, top/bottom side near corners",
	compoundRightTopBottomHalf:      "Right side, top/bottom side near corners",
	compoundThirds:                  "Thirds, drag toward center for two thirds",
	compoundPortraitThirdsSide:      "Thirds, top/bottom side near corners",
	compoundHalves:                  "Left or right side",
	compoundTopSixths:               "Top sixths from corners; maximize",
	compoundBottomSixths:            "Bottom sixths from corners; thirds",
	compoundFourths:                 "Fourths columns",
	compoundPortraitTopBottomHalves: "Top/bottoms",
	compoundTopEighths:              "Top eighths from corners; maximize",
	compoundBottomEighths:           "Bottom eighths from corners; thirds",
}

// settingsSnapDirectionalTitles are the row titles, upstream's menu titles of the
// matching halves and corners.
var settingsSnapDirectionalTitles = map[directional]string{
	dirTopLeft: "Top Left", dirTop: "Top", dirTopRight: "Top Right",
	dirLeft: "Left", dirRight: "Right",
	dirBottomLeft: "Bottom Left", dirBottom: "Bottom", dirBottomRight: "Bottom Right",
}

// settingsSnapOrientations names the orientations in control IDs.
var settingsSnapOrientations = map[string]displayOrientation{
	"landscape": orientationLandscape,
	"portrait":  orientationPortrait,
}

// settingsSnapAreaActions are the drag-snappable actions upstream's picker lists:
// WindowAction.active with a display name, minus those isDragSnappable rejects.
var settingsSnapAreaActions = func() []string {
	var out []string
	for _, row := range windowMenuActionRows {
		if row.display == "" {
			continue
		}
		name, _, _, ok := rectangleActionFor(row.upstream)
		if !ok || name == "restore" || snapDragExcludedActions[name] {
			continue
		}
		out = append(out, name)
	}
	return out
}()

func settingsSnapValue(config snapAreaConfig, ok bool) string {
	switch {
	case !ok:
		return ""
	case config.action != "":
		return "action:" + config.action
	case config.compound != 0:
		return "compound:" + snapCompoundKeys[config.compound]
	}
	return ""
}

// settingsSnapAreaPicker is the popup of one directional.
func settingsSnapAreaPicker(orientationKey string, current map[directional]snapAreaConfig, d directional, editable bool) settingsControl {
	orientation := settingsSnapOrientations[orientationKey]
	options := []settingsOption{{Value: "", Title: "-"}}
	for _, c := range settingsSnapCompoundOrder {
		if containsDirectional(c.compatibleDirectionals(), d) && containsOrientation(c.compatibleOrientations(), orientation) {
			options = append(options, settingsOption{Value: "compound:" + snapCompoundKeys[c], Title: localize(settingsSnapCompoundTitles[c])})
		}
	}
	for _, name := range settingsSnapAreaActions {
		options = append(options, settingsOption{Value: "action:" + name, Title: settingsActionTitle(name)})
	}
	config, ok := current[d]
	selected := settingsSnapValue(config, ok)
	if !containsOptionValue(options, selected) {
		// A configured action upstream's picker does not list stays shown as itself.
		options = append(options, settingsOption{Value: selected, Title: config.action, Disabled: true})
	}
	return settingsControl{
		ID: settingsSnapAreaPrefix + orientationKey + ":" + snapDirectionalKeys[d], Kind: settingsControlPopup,
		Title: localize(settingsSnapDirectionalTitles[d]), Enabled: editable, Options: options, Selected: selected,
	}
}

func containsOptionValue(options []settingsOption, value string) bool {
	for _, o := range options {
		if o.Value == value {
			return true
		}
	}
	return false
}

// settingsSnapAreaPickerControls are the landscape pickers, and the portrait ones
// while a portrait display is connected (hidden otherwise, as upstream).
func settingsSnapAreaPickerControls(settings SettingsSnapshot, portraitConnected, editable bool) []settingsControl {
	effective := snapAreaOptionsFor(settings)
	landscapeTitle := "Snap Areas"
	if portraitConnected {
		landscapeTitle = "Landscape Snap Areas"
	}
	controls := []settingsControl{settingsSection("snapAreas.landscape", landscapeTitle, "rectangle.inset.filled")}
	for _, d := range snapDirectionalOrder {
		controls = append(controls, settingsSnapAreaPicker("landscape", effective.Landscape, d, editable))
	}
	controls = append(controls, hiddenUnless(settingsSection("snapAreas.portrait", "Portrait Snap Areas", "rectangle.portrait.inset.filled"), portraitConnected))
	for _, d := range snapDirectionalOrder {
		controls = append(controls, hiddenUnless(settingsSnapAreaPicker("portrait", effective.Portrait, d, editable), portraitConnected))
	}
	return controls
}

// applySettingsSnapAreaChange sets one directional of a map, starting from the map
// in effect, and validates the result as the configuration file is validated.
func applySettingsSnapAreaChange(settings *SettingsSnapshot, rest, value string) (bool, error) {
	orientationKey, key, _ := strings.Cut(rest, ":")
	orientation, ok := settingsSnapOrientations[orientationKey]
	d, dok := snapDirectionalNames[key]
	if !ok || !dok {
		return false, fmt.Errorf("settings window: unknown snap area %q", rest)
	}
	effective := snapAreaOptionsFor(*settings)
	current := effective.Landscape
	if orientation == orientationPortrait {
		current = effective.Portrait
	}
	before, had := current[d]
	if settingsSnapValue(before, had) == value {
		return false, nil
	}
	next := cloneSnapMap(current)
	if next == nil {
		next = map[directional]snapAreaConfig{}
	}
	kind, name, _ := strings.Cut(value, ":")
	switch {
	case value == "":
		delete(next, d)
	case kind == "action":
		next[d] = snapAreaConfig{action: name}
	case kind == "compound":
		c, ok := snapCompoundNames[name]
		if !ok {
			return false, fmt.Errorf("settings window: unknown compound snap area %q", name)
		}
		next[d] = snapAreaConfig{compound: c}
	default:
		return false, fmt.Errorf("settings window: unknown snap area choice %q", value)
	}
	field := "landscapeSnapAreas"
	if orientation == orientationPortrait {
		field = "portraitSnapAreas"
	}
	validated, err := validateSnapAreaMap(field, next, orientation)
	if err != nil {
		return false, err
	}
	if orientation == orientationPortrait {
		settings.PortraitSnapAreas = validated
	} else {
		settings.LandscapeSnapAreas = validated
	}
	return true, nil
}

// portraitDisplayConnected reports whether a display is not landscape (not wider
// than it is tall, so a square display counts), as upstream's
// NSScreen.portraitDisplayConnected. Snap areas pick their map the same way.
func portraitDisplayConnected(displays []Display) bool {
	for _, d := range displays {
		if !(snapFrame{W: d.Frame.Width, H: d.Frame.Height}).isLandscape() {
			return true
		}
	}
	return false
}
