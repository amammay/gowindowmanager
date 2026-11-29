package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
)

// readRectangleExport reads an export and returns its top-level members and
// the "shortcuts" and "defaults" objects, which are empty when absent.
func readRectangleExport(r io.Reader) (top, shortcuts, defaults map[string]json.RawMessage, err error) {
	data, err := io.ReadAll(io.LimitReader(r, rectangleImportMaxBytes+1))
	if err != nil {
		return nil, nil, nil, fmt.Errorf("read Rectangle config: %w", err)
	}
	if len(data) > rectangleImportMaxBytes {
		return nil, nil, nil, fmt.Errorf("read Rectangle config: input exceeds %d bytes", rectangleImportMaxBytes)
	}
	if err := json.Unmarshal(data, &top); err != nil {
		return nil, nil, nil, fmt.Errorf("decode Rectangle config: %w", err)
	}
	if top == nil {
		return nil, nil, nil, fmt.Errorf("decode Rectangle config: top-level value must be a JSON object")
	}
	section := func(name string) (map[string]json.RawMessage, error) {
		raw, ok := top[name]
		if !ok {
			return map[string]json.RawMessage{}, nil
		}
		obj, err := parseRectangleObject(raw, name)
		if err != nil {
			return nil, fmt.Errorf("decode Rectangle config: %w", err)
		}
		return obj, nil
	}
	if shortcuts, err = section("shortcuts"); err != nil {
		return nil, nil, nil, err
	}
	if defaults, err = section("defaults"); err != nil {
		return nil, nil, nil, err
	}
	return top, shortcuts, defaults, nil
}

// parseRectangleObject decodes a JSON object. Null and other non-object values
// are rejected.
func parseRectangleObject(raw json.RawMessage, what string) (map[string]json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, fmt.Errorf("%s must be a JSON object: %w", what, err)
	}
	if obj == nil {
		return nil, fmt.Errorf("%s must be a JSON object", what)
	}
	return obj, nil
}

// rectangleMember returns a value member that is present and not JSON null.
func rectangleMember(value map[string]json.RawMessage, name string) (json.RawMessage, bool) {
	raw, ok := value[name]
	if !ok || bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return nil, false
	}
	return raw, true
}

// rectangleRequired returns the first present member among names.
func rectangleRequired(value map[string]json.RawMessage, names ...string) (json.RawMessage, error) {
	for _, name := range names {
		if raw, ok := rectangleMember(value, name); ok {
			return raw, nil
		}
	}
	return nil, fmt.Errorf("missing %s member", strings.Join(names, " or "))
}

func rectangleIntMember(value map[string]json.RawMessage) (int, error) {
	raw, err := rectangleRequired(value, "int")
	if err != nil {
		return 0, err
	}
	var n int
	if err := json.Unmarshal(raw, &n); err != nil {
		return 0, fmt.Errorf("int member is not an integer: %w", err)
	}
	return n, nil
}

// rectangleStringMember decodes a value member that holds a string.
func rectangleStringMember(raw json.RawMessage) (string, error) {
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return "", fmt.Errorf("string member is not a string: %w", err)
	}
	return s, nil
}

// rectangleOptionalString reads the "string" member. The bool is false when the
// member is absent or null, which is Rectangle's unset value.
func rectangleOptionalString(value map[string]json.RawMessage) (string, bool, error) {
	raw, ok := rectangleMember(value, "string")
	if !ok {
		return "", false, nil
	}
	s, err := rectangleStringMember(raw)
	return s, err == nil, err
}

// rectangleBoolDefault reads a boolean preference that is only used for a
// decision. A missing or malformed value counts as false.
func rectangleBoolDefault(defaults map[string]json.RawMessage, key string) bool {
	raw, ok := defaults[key]
	if !ok {
		return false
	}
	value, err := parseRectangleObject(raw, "defaults."+key)
	if err != nil {
		return false
	}
	member, ok := rectangleMember(value, "bool")
	if !ok {
		return false
	}
	var b bool
	if json.Unmarshal(member, &b) != nil {
		return false
	}
	return b
}

func sortedRawKeys(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
