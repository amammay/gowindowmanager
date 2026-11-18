package main

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestSystemWideMouseDownDefaults(t *testing.T) {
	s := DefaultSettings()
	if s.SystemWideMouseDown != nil {
		t.Fatalf("default systemWideMouseDown = %v; want not set", *s.SystemWideMouseDown)
	}
	want := []string{"com.microsoft.teams2", "org.languagetool.desktop"}
	if !reflect.DeepEqual(s.SystemWideMouseDownApps, want) {
		t.Fatalf("default apps = %v; want %v", s.SystemWideMouseDownApps, want)
	}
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
			if err != nil {
				t.Fatal(err)
			}
			if (got.SystemWideMouseDown != nil) != tt.wantSet {
				t.Fatalf("set = %v; want %v", got.SystemWideMouseDown != nil, tt.wantSet)
			}
			if tt.wantSet && *got.SystemWideMouseDown != tt.want {
				t.Fatalf("value = %v; want %v", *got.SystemWideMouseDown, tt.want)
			}
		})
	}
	// Explicit null and non-boolean values are refused, as the other booleans are.
	for _, input := range []string{`{"version":1,"systemWideMouseDown":null}`, `{"version":1,"systemWideMouseDown":"yes"}`, `{"version":1,"systemWideMouseDown":1}`} {
		if _, err := DecodeSettings(strings.NewReader(input)); err == nil || !strings.Contains(err.Error(), "systemWideMouseDown") {
			t.Fatalf("%s: err = %v; want a systemWideMouseDown error", input, err)
		}
	}
}

func TestSystemWideMouseDownAppsDecodeValidation(t *testing.T) {
	got, err := DecodeSettings(strings.NewReader(`{"version":1,"systemWideMouseDownApps":["com.example.a"]}`))
	if err != nil || !reflect.DeepEqual(got.SystemWideMouseDownApps, []string{"com.example.a"}) {
		t.Fatalf("apps = %v, err %v", got.SystemWideMouseDownApps, err)
	}
	empty, err := DecodeSettings(strings.NewReader(`{"version":1,"systemWideMouseDownApps":[]}`))
	if err != nil || len(empty.SystemWideMouseDownApps) != 0 {
		t.Fatalf("empty list = %v, err %v; want an empty list", empty.SystemWideMouseDownApps, err)
	}
	for _, input := range []string{
		`{"version":1,"systemWideMouseDownApps":null}`,
		`{"version":1,"systemWideMouseDownApps":"com.example.a"}`,
		`{"version":1,"systemWideMouseDownApps":[""]}`,
		`{"version":1,"systemWideMouseDownApps":[" com.example.a"]}`,
		`{"version":1,"systemWideMouseDownApps":["com.example.a","com.example.a"]}`,
	} {
		if _, err := DecodeSettings(strings.NewReader(input)); err == nil || !strings.Contains(err.Error(), "systemWideMouseDownApps") {
			t.Fatalf("%s: err = %v; want a systemWideMouseDownApps error", input, err)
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
			if err != nil {
				t.Fatal(err)
			}
			var keys map[string]json.RawMessage
			if err := json.Unmarshal(data, &keys); err != nil {
				t.Fatal(err)
			}
			_, present := keys["systemWideMouseDown"]
			if present != (tc.value != nil) {
				t.Fatalf("key present = %v; want %v in %s", present, tc.value != nil, data)
			}
			got, err := DecodeSettings(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			if (got.SystemWideMouseDown == nil) != (tc.value == nil) || (tc.value != nil && *got.SystemWideMouseDown != *tc.value) {
				t.Fatalf("decoded %v; want %v", got.SystemWideMouseDown, tc.value)
			}
			// The list keeps the order it was given, as the versioned document does.
			if !reflect.DeepEqual(got.SystemWideMouseDownApps, []string{"com.example.b", "com.example.a"}) {
				t.Fatalf("apps = %v", got.SystemWideMouseDownApps)
			}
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
			if err != nil {
				t.Fatal(err)
			}
			if tc.value == nil {
				if strings.Contains(string(data), `"systemWideMouseDown"`) {
					t.Fatalf("notSet exported: %s", data)
				}
			} else if !strings.Contains(string(data), `"systemWideMouseDown": {`+"\n"+`      "int": `+tc.int+"\n") {
				t.Fatalf("export lacks int %s: %s", tc.int, data)
			}
			got, _, err := ImportRectangleConfig(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			if (got.SystemWideMouseDown == nil) != (tc.value == nil) || (tc.value != nil && *got.SystemWideMouseDown != *tc.value) {
				t.Fatalf("imported %v; want %v", got.SystemWideMouseDown, tc.value)
			}
		})
	}
}

// TestRectangleImportZeroIsNotSet checks that a Rectangle 0 imports as notSet, not
// false, as the optional bool it is.
func TestRectangleImportZeroIsNotSet(t *testing.T) {
	doc := `{"bundleId":"com.knollsoft.Rectangle","version":"0","defaults":{"systemWideMouseDown":{"int":0}},"shortcuts":{}}`
	got, notes, err := ImportRectangleConfig(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	if got.SystemWideMouseDown != nil {
		t.Fatalf("int 0 imported as %v; want not set", *got.SystemWideMouseDown)
	}
	for _, n := range notes {
		if n.Key == "defaults.systemWideMouseDown" && n.Kind == importNoteSkipped {
			t.Fatalf("notSet was skipped: %+v", n)
		}
	}
}
