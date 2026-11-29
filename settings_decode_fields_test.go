package main

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A legacy (unversioned) document that sets nothing this file tests.
const legacyShortcutsDoc = `{"shortcuts":[{"key":"A","modifiers":["Control"],"action":"left"}]}`

func mustDecode(t *testing.T, document string) SettingsSnapshot {
	t.Helper()
	got, err := DecodeSettings(strings.NewReader(document))
	require.NoErrorf(t, err, "DecodeSettings(%s): %v", document, err)
	return got
}

// wantRejected requires every document to be refused with an error naming the
// given text; empty accepts any error.
func wantRejected(t *testing.T, naming string, documents ...string) {
	t.Helper()
	for _, document := range documents {
		if _, err := DecodeSettings(strings.NewReader(document)); err == nil {
			assert.Failf(t, "test failure", "DecodeSettings(%s) unexpectedly succeeded", document)
		} else {
			assert.Containsf(t, err.Error(), naming, "DecodeSettings(%s) error %q does not name %q", document, err, naming)
		}
	}
}

func TestBooleanSettingsDecoding(t *testing.T) {
	for _, tc := range []struct {
		key      string
		fallback bool
		field    func(*SettingsSnapshot) *bool
	}{
		{"curtainChangeSize", true, func(s *SettingsSnapshot) *bool { return &s.CurtainChangeSize }},
		{"smallerShrinksMaximizedHeight", false, func(s *SettingsSnapshot) *bool { return &s.SmallerShrinksMaximizedHeight }},
		{"resizeOnDirectionalMove", false, func(s *SettingsSnapshot) *bool { return &s.ResizeOnDirectionalMove }},
		{"halvesPreserveOtherAxisSize", false, func(s *SettingsSnapshot) *bool { return &s.HalvesPreserveOtherAxisSize }},
		{"centerHalfCycles", false, func(s *SettingsSnapshot) *bool { return &s.CenterHalfCycles }},
		{"thirdsAndFourthsAcrossDisplays", false, func(s *SettingsSnapshot) *bool { return &s.ThirdsAndFourthsAcrossDisplays }},
		{"centeredDirectionalMove", true, func(s *SettingsSnapshot) *bool { return &s.CenteredDirectionalMove }},
	} {
		t.Run(tc.key, func(t *testing.T) {
			want := func(t *testing.T, got SettingsSnapshot, value bool) {
				t.Helper()
				require.Truef(t, (*tc.field(&got)) == (value), "%s = %v; want %v", tc.key, !value, value)
			}
			doc := func(value string) string { return `{"version":1,"` + tc.key + `":` + value + `}` }
			t.Run("versioned non-default", func(t *testing.T) {
				want(t, mustDecode(t, doc(strconv.FormatBool(!tc.fallback))), !tc.fallback)
			})
			t.Run("versioned omitted uses default", func(t *testing.T) {
				want(t, mustDecode(t, `{"version":1}`), tc.fallback)
			})
			t.Run("legacy omitted uses default", func(t *testing.T) {
				want(t, mustDecode(t, legacyShortcutsDoc), tc.fallback)
			})
			t.Run("null and non-boolean values are rejected", func(t *testing.T) {
				wantRejected(t, tc.key, doc("null"), doc(`"yes"`), doc("1"))
			})
			t.Run("legacy document containing the key is rejected", func(t *testing.T) {
				wantRejected(t, tc.key, `{"`+tc.key+`":`+strconv.FormatBool(!tc.fallback)+`}`)
			})
			t.Run("defaults", func(t *testing.T) {
				want(t, DefaultSettings(), tc.fallback)
			})
			t.Run("round trip", func(t *testing.T) {
				settings := DefaultSettings()
				*tc.field(&settings) = !tc.fallback
				encoded, err := EncodeSettings(settings)
				require.NoError(t, err)
				want(t, mustDecode(t, string(encoded)), !tc.fallback)
			})
		})
	}
}

func TestNumericPairSettingsDecoding(t *testing.T) {
	type accepted struct {
		document string
		want     [2]float64
	}
	for _, tc := range []struct {
		name     string
		fields   [2]string
		get      func(SettingsSnapshot) [2]float64
		defaults [2]float64
		accepted []accepted // explicit values, in or out of range
		invalid  []string   // values neither field accepts
		rejected []struct{ field, value string }
		legacy   []string
	}{
		{
			name:     "specified",
			fields:   [2]string{"specifiedWidth", "specifiedHeight"},
			get:      func(s SettingsSnapshot) [2]float64 { return [2]float64{s.SpecifiedWidth, s.SpecifiedHeight} },
			defaults: [2]float64{1680, 1050},
			accepted: []accepted{{`{"version":1,"specifiedWidth":1200,"specifiedHeight":0.8}`, [2]float64{1200, 0.8}}},
			invalid:  []string{"null", "0", "-1", `"1680"`, "true", "1e400"},
			legacy:   []string{`{"specifiedWidth":1200}`, `{"shortcuts":[{"key":"A","modifiers":["Control"],"action":"left"}],"specifiedHeight":1}`},
		},
		{
			// Omitted fractions stay zero, which selects the 0.9 fallback.
			name:   "almost maximize",
			fields: [2]string{"almostMaximizeWidth", "almostMaximizeHeight"},
			get:    func(s SettingsSnapshot) [2]float64 { return [2]float64{s.AlmostMaximizeWidth, s.AlmostMaximizeHeight} },
			accepted: []accepted{
				{`{"version":1,"almostMaximizeWidth":0.5,"almostMaximizeHeight":0.75}`, [2]float64{.5, .75}},
				{`{"version":1,"almostMaximizeWidth":0,"almostMaximizeHeight":-1}`, [2]float64{0, -1}},
				{`{"version":1,"almostMaximizeWidth":1.5}`, [2]float64{1.5, 0}},
			},
			invalid: []string{"null", `"0.9"`, "true", "1e400"},
			legacy:  []string{`{"almostMaximizeWidth":0.5}`, `{"shortcuts":[{"key":"A","modifiers":["Control"],"action":"left"}],"almostMaximizeHeight":0.5}`},
		},
		{
			name:     "minimum window",
			fields:   [2]string{"minimumWindowWidth", "minimumWindowHeight"},
			get:      func(s SettingsSnapshot) [2]float64 { return [2]float64{s.MinimumWindowWidth, s.MinimumWindowHeight} },
			defaults: [2]float64{.25, .25},
			accepted: []accepted{
				{`{"version":1,"minimumWindowWidth":0.375,"minimumWindowHeight":0.125}`, [2]float64{.375, .125}},
				{`{"version":1,"minimumWindowWidth":0,"minimumWindowHeight":1.5}`, [2]float64{0, 1.5}},
				{`{"version":1,"minimumWindowWidth":-2}`, [2]float64{-2, .25}},
			},
			invalid: []string{"null", `"0.25"`, "true", "1e400"},
			legacy:  []string{`{"minimumWindowWidth":0.5}`, `{"shortcuts":[{"key":"A","modifiers":["Control"],"action":"left"}],"minimumWindowHeight":0.5}`},
		},
		{
			name:     "resize step",
			fields:   [2]string{"sizeOffset", "widthStepSize"},
			get:      func(s SettingsSnapshot) [2]float64 { return [2]float64{s.SizeOffset, s.WidthStepSize} },
			defaults: [2]float64{0, 30},
			accepted: []accepted{
				{`{"version":1,"sizeOffset":45,"widthStepSize":12}`, [2]float64{45, 12}},
				{`{"version":1,"sizeOffset":-3,"widthStepSize":0}`, [2]float64{-3, 0}},
			},
			invalid:  []string{"null", `"30"`, "true", "1e400"},
			rejected: []struct{ field, value string }{{"widthStepSize", "-1"}},
			legacy:   []string{`{"sizeOffset":45}`, `{"shortcuts":[{"key":"A","modifiers":["Control"],"action":"left"}],"widthStepSize":12}`},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := func(t *testing.T, document string, values [2]float64) {
				t.Helper()
				{
					got := tc.get(mustDecode(t, document))
					require.Equalf(t, values, got, "%v from %s = %v; want %v", tc.fields, document, got, values)
				}
			}
			t.Run("versioned values", func(t *testing.T) {
				for _, a := range tc.accepted {
					want(t, a.document, a.want)
				}
			})
			t.Run("versioned omitted uses defaults", func(t *testing.T) {
				want(t, `{"version":1}`, tc.defaults)
			})
			t.Run("versioned invalid values", func(t *testing.T) {
				for _, field := range tc.fields {
					for _, value := range tc.invalid {
						// An overflowing number fails before any field is known.
						naming := field
						if value == "1e400" {
							naming = ""
						}
						wantRejected(t, naming, `{"version":1,"`+field+`":`+value+`}`)
					}
				}
				for _, r := range tc.rejected {
					wantRejected(t, r.field, `{"version":1,"`+r.field+`":`+r.value+`}`)
				}
			})
			t.Run("legacy rejects keys and uses defaults without them", func(t *testing.T) {
				wantRejected(t, "", tc.legacy...)
				want(t, legacyShortcutsDoc, tc.defaults)
			})
		})
	}
}

func TestCascadeAllDeltaSizeDecoding(t *testing.T) {
	for _, tc := range []struct {
		name, document string
		stored, delta  float64
	}{
		{"omitted uses 30", `{"version":1}`, 30, 30},
		{"zero selects 30", `{"version":1,"cascadeAllDeltaSize":0}`, 0, 30},
		{"positive value is used", `{"version":1,"cascadeAllDeltaSize":45}`, 45, 45},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := mustDecode(t, tc.document)
			if got.CascadeAllDeltaSize != tc.stored || cascadeDelta(got.CascadeAllDeltaSize) != tc.delta {
				require.FailNowf(t, "test failure", "cascadeAllDeltaSize = %v, delta = %v; want %v, %v", got.CascadeAllDeltaSize, cascadeDelta(got.CascadeAllDeltaSize), tc.stored, tc.delta)
			}
		})
	}
	t.Run("invalid values are rejected", func(t *testing.T) {
		for _, value := range []string{"-1", "null", `"30"`, "true"} {
			wantRejected(t, "cascadeAllDeltaSize", `{"version":1,"cascadeAllDeltaSize":`+value+`}`)
		}
		wantRejected(t, "", `{"version":1,"cascadeAllDeltaSize":1e400}`)
	})
	t.Run("legacy rejects key", func(t *testing.T) {
		wantRejected(t, "", `{"cascadeAllDeltaSize":45}`)
	})
}

func TestScreensOrderedByXSettingsDecoding(t *testing.T) {
	for _, value := range []int{1, 2, 3} {
		got, err := DecodeSettings(strings.NewReader(fmt.Sprintf(`{"version":1,"screensOrderedByX":%d}`, value)))
		assert.Falsef(t, err != nil || got.ScreensOrderedByX != value, "screensOrderedByX %d decoded as %d, err=%v", value, got.ScreensOrderedByX, err)
	}
	defaults, err := DecodeSettings(strings.NewReader(`{"version":1}`))
	require.Falsef(t, err != nil || defaults.ScreensOrderedByX != screenOrderingYThenMinX, "default screensOrderedByX = %d, err=%v", defaults.ScreensOrderedByX, err)
	for _, input := range []string{
		`{"version":1,"screensOrderedByX":null}`,
		`{"version":1,"screensOrderedByX":0}`,
		`{"version":1,"screensOrderedByX":4}`,
		`{"version":1,"screensOrderedByX":1.0}`,
		`{"version":1,"screensOrderedByX":"midX"}`,
		`{"screensOrderedByX":1}`,
	} {
		{
			_, err := DecodeSettings(strings.NewReader(input))
			assert.Errorf(t, err, "DecodeSettings(%s) unexpectedly accepted", input)
		}
	}
}

func TestDisabledAppsSettingsRoundTripAndValidation(t *testing.T) {
	settings := DefaultSettings()
	settings.DisabledApps = []string{"com.example.editor", "org.example.viewer"}
	encoded, err := EncodeSettings(settings)
	require.NoError(t, err)
	decoded, err := DecodeSettings(strings.NewReader(string(encoded)))
	require.NoError(t, err)
	require.Truef(t, (strings.Join(decoded.DisabledApps, ",")) == ("com.example.editor,org.example.viewer"), "round trip disabledApps = %v", decoded.DisabledApps)
	for _, input := range []string{
		`{"version":1,"disabledApps":null}`,
		`{"version":1,"disabledApps":"com.example.editor"}`,
		`{"version":1,"disabledApps":[1]}`,
		`{"version":1,"disabledApps":[""]}`,
		`{"version":1,"disabledApps":[" com.example.editor"]}`,
		`{"version":1,"disabledApps":["com.example.editor","com.example.editor"]}`,
		`{"disabledApps":["com.example.editor"]}`,
	} {
		{
			_, err := DecodeSettings(strings.NewReader(input))
			assert.Errorf(t, err, "expected rejection for %s", input)
		}
	}
}
