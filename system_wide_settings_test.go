package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSystemWideMouseDownDefaults(t *testing.T) {
	s := DefaultSettings()
	if s.SystemWideMouseDown != nil {
		require.FailNowf(t, "test failure", "default systemWideMouseDown = %v; want not set", *s.SystemWideMouseDown)
	}
	want := []string{"com.microsoft.teams2", "org.languagetool.desktop"}
	require.Equalf(t, want, s.SystemWideMouseDownApps, "default apps = %v; want %v", s.SystemWideMouseDownApps, want)
}

func TestSystemWideMouseDownDecode(t *testing.T) {
	tests := []struct {
		name    string
		json    string
		wantSet bool
		want    bool
	}{
		{"absent is not set", `{"version":1}`, false, false},
		{"true", `{"version":1,"systemWideMouseDown":true}`, true, true},
		{"false", `{"version":1,"systemWideMouseDown":false}`, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := DecodeSettings(strings.NewReader(tt.json))
			require.NoError(t, err)
			require.Equalf(t, tt.wantSet, got.SystemWideMouseDown != nil, "set = %v; want %v", got.SystemWideMouseDown != nil, tt.wantSet)
			if tt.wantSet && *got.SystemWideMouseDown != tt.want {
				require.FailNowf(t, "test failure", "value = %v; want %v", *got.SystemWideMouseDown, tt.want)
			}
		})
	}
	// Explicit null and non-boolean values are refused, as the other booleans are.
	for _, input := range []string{`{"version":1,"systemWideMouseDown":null}`, `{"version":1,"systemWideMouseDown":"yes"}`, `{"version":1,"systemWideMouseDown":1}`} {
		{
			_, err := DecodeSettings(strings.NewReader(input))
			require.Falsef(t, err == nil || !strings.Contains(err.Error(), "systemWideMouseDown"), "%s: err = %v; want a systemWideMouseDown error", input, err)
		}
	}
}

func TestSystemWideMouseDownAppsDecodeValidation(t *testing.T) {
	got, err := DecodeSettings(strings.NewReader(`{"version":1,"systemWideMouseDownApps":["com.example.a"]}`))
	require.Falsef(t, err != nil || !reflect.DeepEqual(got.SystemWideMouseDownApps, []string{"com.example.a"}), "apps = %v, err %v", got.SystemWideMouseDownApps, err)
	empty, err := DecodeSettings(strings.NewReader(`{"version":1,"systemWideMouseDownApps":[]}`))
	require.Falsef(t, err != nil || len(empty.SystemWideMouseDownApps) != 0, "empty list = %v, err %v; want an empty list", empty.SystemWideMouseDownApps, err)
	for _, input := range []string{
		`{"version":1,"systemWideMouseDownApps":null}`,
		`{"version":1,"systemWideMouseDownApps":"com.example.a"}`,
		`{"version":1,"systemWideMouseDownApps":[""]}`,
		`{"version":1,"systemWideMouseDownApps":[" com.example.a"]}`,
		`{"version":1,"systemWideMouseDownApps":["com.example.a","com.example.a"]}`,
	} {
		{
			_, err := DecodeSettings(strings.NewReader(input))
			require.Falsef(t, err == nil || !strings.Contains(err.Error(), "systemWideMouseDownApps"), "%s: err = %v; want a systemWideMouseDownApps error", input, err)
		}
	}
}

func TestSystemWideMouseDownEncodeRoundTrip(t *testing.T) {
	yes, no := true, false
	for _, tc := range []struct {
		name  string
		value *bool
	}{{"not set", nil}, {"true", &yes}, {"false", &no}} {
		t.Run(tc.name, func(t *testing.T) {
			s := DefaultSettings()
			s.SystemWideMouseDown = tc.value
			s.SystemWideMouseDownApps = []string{"com.example.b", "com.example.a"}
			data, err := EncodeSettings(s)
			require.NoError(t, err)
			var keys map[string]json.RawMessage
			noErr(t, json.Unmarshal(data, &keys))
			_, present := keys["systemWideMouseDown"]
			require.Equalf(t, tc.value != nil, present, "key present = %v; want %v in %s", present, tc.value != nil, data)
			got, err := DecodeSettings(bytes.NewReader(data))
			require.NoError(t, err)
			require.Falsef(t, (got.SystemWideMouseDown == nil) != (tc.value == nil) || (tc.value != nil && *got.SystemWideMouseDown != *tc.value), "decoded %v; want %v", got.SystemWideMouseDown, tc.value)
			// The list keeps the order it was given, as the versioned document does.
			require.Equalf(t, []string{"com.example.b", "com.example.a"}, got.SystemWideMouseDownApps, "apps = %v", got.SystemWideMouseDownApps)
		})
	}
}

func TestSystemWideMouseDownRectangleRoundTrip(t *testing.T) {
	yes, no := true, false
	for _, tc := range []struct {
		name  string
		value *bool
		int   string // the Rectangle member
	}{{"not set", nil, "0"}, {"true", &yes, "1"}, {"false", &no, "2"}} {
		t.Run(tc.name, func(t *testing.T) {
			s := DefaultSettings()
			s.SystemWideMouseDown = tc.value
			data, _, err := ExportRectangleConfig(s)
			require.NoError(t, err)
			require.Containsf(t, string(data), `"systemWideMouseDown": {`+"\n"+`      "int": `+tc.int+"\n", "export lacks int %s: %s", tc.int, data)
			got, _, err := ImportRectangleConfig(bytes.NewReader(data))
			require.NoError(t, err)
			require.Falsef(t, (got.SystemWideMouseDown == nil) != (tc.value == nil) || (tc.value != nil && *got.SystemWideMouseDown != *tc.value), "imported %v; want %v", got.SystemWideMouseDown, tc.value)
		})
	}
}

// TestRectangleImportZeroIsNotSet checks that a Rectangle 0 imports as notSet, not
// false, as the optional bool it is.
func TestRectangleImportZeroIsNotSet(t *testing.T) {
	doc := `{"bundleId":"com.knollsoft.Rectangle","version":"0","defaults":{"systemWideMouseDown":{"int":0}},"shortcuts":{}}`
	got, notes, err := ImportRectangleConfig(strings.NewReader(doc))
	require.NoError(t, err)
	if got.SystemWideMouseDown != nil {
		require.FailNowf(t, "test failure", "int 0 imported as %v; want not set", *got.SystemWideMouseDown)
	}
	for _, n := range notes {
		require.Falsef(t, n.Key == "defaults.systemWideMouseDown" && n.Kind == importNoteSkipped, "notSet was skipped: %+v", n)
	}
}
