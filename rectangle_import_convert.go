package main

import (
	"encoding/json"
	"fmt"
)

// rectangleSubsequentModes maps upstream SubsequentExecutionMode raw values to
// this project's mode names.
var rectangleSubsequentModes = map[int]SubsequentExecutionMode{
	0: SubsequentResize,
	1: SubsequentAcrossMonitor,
	2: SubsequentNone,
	3: SubsequentAcrossAndResize,
	4: SubsequentCycleMonitor,
	5: SubsequentResizeAndCycleQuadrants,
	6: SubsequentSwitchSides,
}

// convertRectangleDefault returns the value in this project's representation.
// A nil value with a nil error means the preference is left at its default.
func convertRectangleDefault(kind rectangleValueKind, value map[string]json.RawMessage, cycleSizesChanged bool) (json.RawMessage, error) {
	switch kind {
	case rectBool:
		return rectangleRequired(value, "bool")
	case rectFloat:
		return rectangleRequired(value, "float")
	case rectDouble:
		return rectangleRequired(value, "double", "float")
	case rectInt:
		return rectangleRequired(value, "int")
	case rectCycleSizes:
		if !cycleSizesChanged {
			return nil, fmt.Errorf("cycleSizesIsChanged is not true, so this project's default cycle sizes apply")
		}
		return rectangleRequired(value, "int")
	case rectDisabledApps, rectBundleIDList:
		return convertRectangleBundleIDs(value)
	}
	if convert, ok := rectangleIntConversions[kind]; ok {
		n, err := rectangleIntMember(value)
		if err != nil {
			return nil, err
		}
		return convert(n)
	}
	if convert, ok := rectangleStringConversions[kind]; ok {
		// Rectangle's unset value is {}, so this project's default applies.
		encoded, present, err := rectangleOptionalString(value)
		if !present {
			return nil, err
		}
		return convert(encoded)
	}
	return nil, fmt.Errorf("no conversion defined")
}

// rectangleIntConversions converts the "int" member of each kind that maps it.
var rectangleIntConversions = map[rectangleValueKind]func(int) (json.RawMessage, error){
	rectEnhancedUI:     convertRectangleEnhancedUI,
	rectOptionalBool:   convertRectangleOptionalBool,
	rectSubsequentMode: convertRectangleSubsequentMode,
	rectBlurAppearance: convertRectangleBlurAppearance,
	rectTitleBarAction: convertRectangleTitleBarAction,
}

// rectangleStringConversions converts the "string" member of each kind that may
// be unset.
var rectangleStringConversions = map[rectangleValueKind]func(string) (json.RawMessage, error){
	rectString:          convertRectangleString,
	rectSnapAreas:       convertRectangleSnapAreas,
	rectFootprintColor:  rectangleFootprintColorDocument,
	rectNewWindowAction: convertRectangleNewWindowAction,
}

func convertRectangleEnhancedUI(n int) (json.RawMessage, error) {
	switch enhancedUIMode(n) {
	case enhancedUIDisableEnable, enhancedUIDisableOnly, enhancedUIFrontmostDisable, enhancedUIAutomatic:
	default:
		// Upstream's IntEnumDefault loads an unknown raw value as the
		// configured invalidValueFallback, which is disableEnable.
		n = int(enhancedUIDisableEnable)
	}
	return json.Marshal(n)
}

func convertRectangleOptionalBool(n int) (json.RawMessage, error) {
	switch n {
	case 0:
		return nil, nil
	case 1:
		return json.RawMessage("true"), nil
	case 2:
		return json.RawMessage("false"), nil
	}
	return nil, fmt.Errorf("optional bool value %d must be 0 (unset), 1 (true) or 2 (false)", n)
}

func convertRectangleSubsequentMode(n int) (json.RawMessage, error) {
	mode, ok := rectangleSubsequentModes[n]
	if !ok {
		return nil, fmt.Errorf("unknown subsequentExecutionMode value %d", n)
	}
	return json.Marshal(string(mode))
}

func convertRectangleBlurAppearance(n int) (json.RawMessage, error) {
	switch n {
	case blurAppearanceSystem, blurAppearanceLight, blurAppearanceDark:
		return json.Marshal(n)
	}
	return nil, fmt.Errorf("blurAppearance value %d must be 0 (system), 1 (light) or 2 (dark)", n)
}

func convertRectangleTitleBarAction(n int) (json.RawMessage, error) {
	if n == 0 {
		return nil, nil // Off is this project's default.
	}
	name, ok := titleBarActionName(n - 1)
	if !ok {
		return nil, fmt.Errorf("doubleClickTitleBar value %d names no action in this project", n)
	}
	return json.Marshal(name)
}

func convertRectangleBundleIDs(value map[string]json.RawMessage) (json.RawMessage, error) {
	raw, err := rectangleRequired(value, "string")
	if err != nil {
		return nil, err
	}
	encoded, err := rectangleStringMember(raw)
	if err != nil {
		return nil, err
	}
	var apps []string
	if err := json.Unmarshal([]byte(encoded), &apps); err != nil || apps == nil {
		return nil, fmt.Errorf("string member must hold a JSON array of bundle identifiers")
	}
	return json.Marshal(apps)
}

func convertRectangleString(encoded string) (json.RawMessage, error) {
	if encoded == "" {
		return nil, nil // An empty string is this project's default.
	}
	return json.Marshal(encoded)
}

func convertRectangleSnapAreas(encoded string) (json.RawMessage, error) {
	doc, err := rectangleSnapAreaDocument(encoded)
	if err != nil {
		return nil, err
	}
	return json.Marshal(doc)
}

func convertRectangleNewWindowAction(encoded string) (json.RawMessage, error) {
	if encoded == "" {
		return nil, nil // Off is this project's default.
	}
	name, ok := newWindowActionName(encoded)
	if !ok {
		return nil, fmt.Errorf("newWindowAction %q names no single-window action in this project", encoded)
	}
	return json.Marshal(name)
}

// rectangleFootprintColorDocument converts the JSON text of an upstream
// CodableColor into this project's footprintColor object. Alpha is optional and
// is 1 when absent, as CodableColor's nil alpha is. The components are checked
// by the settings decoder.
func rectangleFootprintColorDocument(encoded string) (json.RawMessage, error) {
	var members struct {
		Red   *float64 `json:"red"`
		Green *float64 `json:"green"`
		Blue  *float64 `json:"blue"`
		Alpha *float64 `json:"alpha"`
	}
	if err := json.Unmarshal([]byte(encoded), &members); err != nil {
		return nil, fmt.Errorf("string member must hold a JSON color object: %w", err)
	}
	if members.Red == nil || members.Green == nil || members.Blue == nil {
		return nil, fmt.Errorf("string member must hold red, green and blue components")
	}
	alpha := 1.0
	if members.Alpha != nil {
		alpha = *members.Alpha
	}
	return json.Marshal(footprintColor{Red: *members.Red, Green: *members.Green, Blue: *members.Blue, Alpha: alpha})
}
