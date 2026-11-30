package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/amammay/gowindowmanager/internal/snaparea"
)

// decodeSettingsField decodes the raw value of key into the field that target
// points to. Explicit null is rejected for every type. Ranges are checked by
// validateSettings.
func decodeSettingsField(key string, raw json.RawMessage, target any) (err error) {
	switch p := target.(type) {
	case *bool:
		*p, err = decodeBool(key, raw)
	case *float64:
		*p, err = decodeNumber(key, raw)
	case *int:
		*p, err = decodePositiveInt(key, raw)
	case *todoWidthUnit, *todoSide:
		// Unmarshalled into the named type, which the error message names.
		err = decodeNonNull(key, raw, "an integer", p)
	case *string:
		err = decodeNonNull(key, raw, "a string", p)
	case *[]string:
		*p, err = decodeBundleIDList(key, raw)
	case **bool:
		*p, err = decodeOptional(key, raw, decodeBool)
	case **float64:
		*p, err = decodeOptional(key, raw, decodeNumber)
	case **footprintColor:
		*p, err = decodeFootprintColor(key, raw)
	case **Shortcut:
		*p, err = decodeTodoShortcut(key, raw)
	case *map[snaparea.Directional]snaparea.Config:
		*p, err = decodeSnapAreaMap(key, raw)
	default:
		err = fmt.Errorf("%s has no decoder for %T", key, target)
	}
	return err
}

// decodeNonNull unmarshals raw into target, rejecting explicit null with a
// message naming what the key must be.
func decodeNonNull(key string, raw json.RawMessage, what string, target any) error {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return fmt.Errorf("%s must be %s", key, what)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return fmt.Errorf("invalid %s: %w", key, err)
	}
	return nil
}

func decodeOptional[T any](key string, raw json.RawMessage, decode func(string, json.RawMessage) (T, error)) (*T, error) {
	value, err := decode(key, raw)
	if err != nil {
		return nil, err
	}
	return &value, nil
}

// decodeScalar is decodeNonNull for a value returned by itself. It returns the
// zero value with an error.
func decodeScalar[T any](name string, raw json.RawMessage, what string) (T, error) {
	var value T
	if err := decodeNonNull(name, raw, what, &value); err != nil {
		var zero T
		return zero, err
	}
	return value, nil
}

func decodeSubsequentModeKey(s *SettingsSnapshot, raw json.RawMessage) error {
	// A plain string, which the error message names.
	var mode string
	if err := decodeNonNull("subsequentExecutionMode", raw, "a string", &mode); err != nil {
		return err
	}
	if mode == "" {
		return fmt.Errorf("subsequentExecutionMode must not be empty")
	}
	s.SubsequentExecutionMode = SubsequentExecutionMode(mode)
	return nil
}

func decodeCycleSizesKey(s *SettingsSnapshot, raw json.RawMessage) error {
	return decodeNonNull("selectedCycleSizes", raw, "a non-negative integer bitmask", &s.SelectedCycleSizes)
}

// decodeFootprintColor requires an object with red, green, blue and alpha, each
// a number, and no other member. Explicit null is rejected, and omitting the key
// leaves the footprint color unset. Ranges are checked by validateSettings.
func decodeFootprintColor(name string, raw json.RawMessage) (*footprintColor, error) {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, fmt.Errorf("%s must be an object", name)
	}
	var members map[string]json.RawMessage
	if err := json.Unmarshal(raw, &members); err != nil || members == nil {
		return nil, fmt.Errorf("%s must be an object with red, green, blue and alpha", name)
	}
	for _, key := range sortedRawKeys(members) {
		switch key {
		case "red", "green", "blue", "alpha":
		default:
			return nil, fmt.Errorf("%s: %q is not a color component; use red, green, blue and alpha", name, key)
		}
	}
	var color footprintColor
	for _, component := range []struct {
		name  string
		field *float64
	}{
		{"red", &color.Red},
		{"green", &color.Green},
		{"blue", &color.Blue},
		{"alpha", &color.Alpha},
	} {
		member, ok := members[component.name]
		if !ok {
			return nil, fmt.Errorf("%s.%s is required", name, component.name)
		}
		value, err := decodeNumber(name+"."+component.name, member)
		if err != nil {
			return nil, err
		}
		*component.field = value
	}
	return &color, nil
}

// decodeBundleIDList requires a JSON array of strings. Explicit null is rejected;
// omitting the key selects the default. Entries are checked by validateBundleIDList.
func decodeBundleIDList(name string, raw json.RawMessage) ([]string, error) {
	ids, err := decodeScalar[[]string](name, raw, "an array of bundle identifiers")
	if err != nil {
		return nil, err
	}
	if ids == nil {
		ids = []string{}
	}
	return ids, nil
}

// decodeBool requires a JSON boolean. Explicit null is rejected; omitting the
// key selects the default.
func decodeBool(name string, raw json.RawMessage) (bool, error) {
	return decodeScalar[bool](name, raw, "a boolean")
}

// decodePositiveInt requires a JSON integer. Explicit null, fractions and other
// non-integer values are rejected naming the key; omitting the key selects the default.
func decodePositiveInt(name string, raw json.RawMessage) (int, error) {
	return decodeScalar[int](name, raw, "an integer")
}

// decodeNumber requires a JSON number. Explicit null is rejected,
// matching the other versioned scalar fields; omitting the key selects the default.
func decodeNumber(name string, raw json.RawMessage) (float64, error) {
	return decodeScalar[float64](name, raw, "a number")
}
