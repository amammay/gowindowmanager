package main

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const rectangleUpstreamWindowActionPath = "/tmp/rectangle-upstream/Rectangle/WindowAction/WindowAction.swift"

// snapAreaDocument builds a version 1 document with one map set to the given JSON.
func snapAreaDocument(key, value string) string {
	return `{"version":1,"` + key + `":` + value + `}`
}

func TestSnapAreaMapDecodeAndValidate(t *testing.T) {
	defaults, err := DecodeSettings(strings.NewReader(`{"version":1}`))
	require.NoError(t, err)
	require.Falsef(t, defaults.LandscapeSnapAreas != nil || defaults.PortraitSnapAreas != nil, "absent maps must stay unconfigured: %+v %+v", defaults.LandscapeSnapAreas, defaults.PortraitSnapAreas)

	ok := []struct {
		name string
		json string
		want func(SettingsSnapshot) bool
	}{
		{"empty landscape map", snapAreaDocument("landscapeSnapAreas", `{}`), func(s SettingsSnapshot) bool {
			return s.LandscapeSnapAreas != nil && len(s.LandscapeSnapAreas) == 0
		}},
		{"empty portrait map", snapAreaDocument("portraitSnapAreas", `{}`), func(s SettingsSnapshot) bool {
			return s.PortraitSnapAreas != nil && len(s.PortraitSnapAreas) == 0
		}},
		{"mixed landscape map", `{"version":1,"landscapeSnapAreas":{"top-left":{"action":"top-left"},"top":{"action":"maximize"},"left":{"compound":"left-top-bottom-half"},"bottom":{}}}`, func(s SettingsSnapshot) bool {
			m := s.LandscapeSnapAreas
			return len(m) == 4 && m[dirTopLeft] == (snapAreaConfig{action: "top-left"}) &&
				m[dirTop] == (snapAreaConfig{action: "maximize"}) &&
				m[dirLeft] == (snapAreaConfig{compound: compoundLeftTopBottomHalf}) &&
				m[dirBottom] == (snapAreaConfig{})
		}},
		{"alias canonicalized", snapAreaDocument("landscapeSnapAreas", `{"top":{"action":"max"},"left":{"action":"left"},"right":{"action":"Right"}}`), func(s SettingsSnapshot) bool {
			m := s.LandscapeSnapAreas
			return m[dirTop].action == "maximize" && m[dirLeft].action == "left-half" && m[dirRight].action == "right-half"
		}},
		{"portrait compounds", `{"version":1,"portraitSnapAreas":{"left":{"compound":"portrait-thirds-side"},"right":{"compound":"portrait-thirds-side"},"bottom":{"compound":"halves"}}}`, func(s SettingsSnapshot) bool {
			m := s.PortraitSnapAreas
			return m[dirLeft].compound == compoundPortraitThirdsSide && m[dirRight].compound == compoundPortraitThirdsSide && m[dirBottom].compound == compoundHalves
		}},
		{"every landscape compound on its directional", `{"version":1,"landscapeSnapAreas":{"top":{"compound":"top-sixths"},"bottom":{"compound":"fourths"},"right":{"compound":"right-top-bottom-half"}}}`, func(s SettingsSnapshot) bool {
			m := s.LandscapeSnapAreas
			return m[dirTop].compound == compoundTopSixths && m[dirBottom].compound == compoundFourths && m[dirRight].compound == compoundRightTopBottomHalf
		}},
		{"todo action", snapAreaDocument("landscapeSnapAreas", `{"left":{"action":"left-todo"}}`), func(s SettingsSnapshot) bool {
			return s.LandscapeSnapAreas[dirLeft].action == "left-todo"
		}},
	}
	for _, tc := range ok {
		t.Run(tc.name, func(t *testing.T) {
			got, err := DecodeSettings(strings.NewReader(tc.json))
			require.NoErrorf(t, err, "DecodeSettings(%s): %v", tc.json, err)
			require.Truef(t, tc.want(got), "DecodeSettings(%s) = %+v / %+v", tc.json, got.LandscapeSnapAreas, got.PortraitSnapAreas)
		})
	}

	rejected := []struct {
		name string
		json string
		key  string
	}{
		{"explicit null landscape", snapAreaDocument("landscapeSnapAreas", `null`), "landscapeSnapAreas"},
		{"explicit null portrait", snapAreaDocument("portraitSnapAreas", `null`), "portraitSnapAreas"},
		{"array instead of object", snapAreaDocument("landscapeSnapAreas", `[]`), "landscapeSnapAreas"},
		{"center is not configurable", snapAreaDocument("landscapeSnapAreas", `{"center":{"action":"center"}}`), "center"},
		{"unknown directional", snapAreaDocument("landscapeSnapAreas", `{"middle":{}}`), "middle"},
		{"entry not an object", snapAreaDocument("landscapeSnapAreas", `{"top":"maximize"}`), "landscapeSnapAreas.top"},
		{"entry null", snapAreaDocument("landscapeSnapAreas", `{"top":null}`), "landscapeSnapAreas.top"},
		{"unknown entry field", snapAreaDocument("landscapeSnapAreas", `{"top":{"action":"maximize","size":1}}`), "landscapeSnapAreas.top"},
		{"null action", snapAreaDocument("landscapeSnapAreas", `{"top":{"action":null}}`), "landscapeSnapAreas.top.action"},
		{"numeric action", snapAreaDocument("landscapeSnapAreas", `{"top":{"action":2}}`), "landscapeSnapAreas.top.action"},
		{"null compound", snapAreaDocument("landscapeSnapAreas", `{"left":{"compound":null}}`), "landscapeSnapAreas.left.compound"},
		{"unknown compound", snapAreaDocument("landscapeSnapAreas", `{"top":{"compound":"sixths"}}`), "compound"},
		{"unknown action", snapAreaDocument("landscapeSnapAreas", `{"top":{"action":"nope"}}`), "top"},
		{"empty action", snapAreaDocument("landscapeSnapAreas", `{"top":{"action":""}}`), "top"},
		{"action and compound", snapAreaDocument("landscapeSnapAreas", `{"top":{"action":"maximize","compound":"halves"}}`), "top"},
		{"compound on wrong directional", snapAreaDocument("landscapeSnapAreas", `{"left":{"compound":"thirds"}}`), "left"},
		{"portrait compound in landscape", snapAreaDocument("landscapeSnapAreas", `{"left":{"compound":"portrait-thirds-side"}}`), "left"},
		{"landscape compound in portrait", snapAreaDocument("portraitSnapAreas", `{"bottom":{"compound":"thirds"}}`), "bottom"},
		{"multi-window action", snapAreaDocument("landscapeSnapAreas", `{"top":{"action":"tile-all"}}`), "top"},
		{"display move", snapAreaDocument("landscapeSnapAreas", `{"top":{"action":"next-display"}}`), "top"},
		{"resize step", snapAreaDocument("landscapeSnapAreas", `{"top":{"action":"larger"}}`), "top"},
		{"corner third", snapAreaDocument("portraitSnapAreas", `{"top":{"action":"top-left-third"}}`), "top"},
		{"legacy document", `{"landscapeSnapAreas":{}}`, "landscapeSnapAreas"},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			{
				_, err := DecodeSettings(strings.NewReader(tc.json))
				require.Falsef(t, err == nil || !strings.Contains(err.Error(), tc.key), "DecodeSettings(%s) err=%v; want rejection naming %s", tc.json, err, tc.key)
			}
		})
	}
}

func TestSnapAreaMapEncodeRoundTrip(t *testing.T) {
	// Unconfigured maps are absent from the document, so a default save writes no key.
	{
		data := string(mustEncode(t, DefaultSettings()))
		require.Falsef(t, strings.Contains(data, `"landscapeSnapAreas"`) || strings.Contains(data, `"portraitSnapAreas"`), "unconfigured maps were written:\n%s", data)
	}
	{
		got := decodeBytes(t, mustEncode(t, DefaultSettings()))
		require.Falsef(t, got.LandscapeSnapAreas != nil || got.PortraitSnapAreas != nil, "absent maps must load as unconfigured: %+v %+v", got.LandscapeSnapAreas, got.PortraitSnapAreas)
	}

	// A configured empty map is written as {} and loads back as configured, which
	// means nothing snaps. It is not the same as an absent map.
	empty := DefaultSettings()
	empty.LandscapeSnapAreas = map[directional]snapAreaConfig{}
	empty.PortraitSnapAreas = map[directional]snapAreaConfig{}
	data := mustEncode(t, empty)
	for _, want := range []string{`"landscapeSnapAreas": {}`, `"portraitSnapAreas": {}`} {
		require.Truef(t, bytes.Contains(data, []byte(want)), "encoded document lacks %s:\n%s", want, data)
	}
	{
		got := decodeBytes(t, data)
		require.Falsef(t, got.LandscapeSnapAreas == nil || len(got.LandscapeSnapAreas) != 0 || got.PortraitSnapAreas == nil, "configured empty maps must stay configured: %+v %+v", got.LandscapeSnapAreas, got.PortraitSnapAreas)
	}

	configured := DefaultSettings()
	configured.LandscapeSnapAreas = map[directional]snapAreaConfig{
		dirTopLeft:    {action: actTopLeft},
		dirTop:        {action: actMaximize},
		dirLeft:       {compound: compoundLeftTopBottomHalf},
		dirBottomLeft: {},
		dirBottom:     {compound: compoundBottomSixths},
	}
	configured.PortraitSnapAreas = map[directional]snapAreaConfig{
		dirLeft:   {compound: compoundPortraitThirdsSide},
		dirRight:  {compound: compoundPortraitThirdsSide},
		dirBottom: {compound: compoundHalves},
		dirTop:    {action: actLeftTodo},
	}
	data = mustEncode(t, configured)
	{
		got := decodeBytes(t, data)
		require.Equalf(t, mustValidated(t, configured), got, "round trip = %+v; want %+v", got, configured)
	}

	// Aliases are stored under their canonical names, and the file keeps sorted keys.
	aliased := DefaultSettings()
	aliased.LandscapeSnapAreas = map[directional]snapAreaConfig{dirTop: {action: "max"}}
	{
		got := decodeBytes(t, mustEncode(t, aliased))
		require.Equalf(t, string("maximize"), got.LandscapeSnapAreas[dirTop].action, "alias not canonicalized: %+v", got.LandscapeSnapAreas)
	}
	var doc struct {
		Landscape map[string]json.RawMessage `json:"landscapeSnapAreas"`
	}
	noErr(t, json.Unmarshal(mustEncode(t, configured), &doc))
	var topLeft, bottomLeft map[string]any
	noErr(t, json.Unmarshal(doc.Landscape["top-left"], &topLeft))
	noErr(t, json.Unmarshal(doc.Landscape["bottom-left"], &bottomLeft))
	require.Falsef(t, !reflect.DeepEqual(topLeft, map[string]any{"action": "top-left"}) || len(bottomLeft) != 0, "entries encoded as %v and %v", topLeft, bottomLeft)
}

func TestSnapAreaMapValidateRejectsInvalidSnapshots(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*SettingsSnapshot)
		key    string
	}{
		{"center key", func(s *SettingsSnapshot) { s.LandscapeSnapAreas = map[directional]snapAreaConfig{dirCenter: {}} }, "landscapeSnapAreas"},
		{"invalid directional", func(s *SettingsSnapshot) { s.PortraitSnapAreas = map[directional]snapAreaConfig{42: {}} }, "portraitSnapAreas"},
		{"both set", func(s *SettingsSnapshot) {
			s.LandscapeSnapAreas = map[directional]snapAreaConfig{dirTop: {action: "maximize", compound: compoundHalves}}
		}, "landscapeSnapAreas.top"},
		{"unknown compound value", func(s *SettingsSnapshot) {
			s.LandscapeSnapAreas = map[directional]snapAreaConfig{dirTop: {compound: 99}}
		}, "landscapeSnapAreas.top"},
		{"unknown action", func(s *SettingsSnapshot) {
			s.PortraitSnapAreas = map[directional]snapAreaConfig{dirTop: {action: "nope"}}
		}, "portraitSnapAreas.top"},
		{"incompatible compound", func(s *SettingsSnapshot) {
			s.PortraitSnapAreas = map[directional]snapAreaConfig{dirTop: {compound: compoundHalves}, dirLeft: {compound: compoundThirds}}
		}, "portraitSnapAreas"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bad := DefaultSettings()
			tc.mutate(&bad)
			{
				_, err := EncodeSettings(bad)
				require.Falsef(t, err == nil || !strings.Contains(err.Error(), tc.key), "EncodeSettings err=%v; want rejection naming %s", err, tc.key)
			}
		})
	}

	// Validation returns a copy, so the caller's map keeps its alias.
	in := map[directional]snapAreaConfig{dirTop: {action: "max"}}
	out, err := validateSnapAreaMap("landscapeSnapAreas", in, orientationLandscape)
	require.NoError(t, err)
	require.Falsef(t, in[dirTop].action != "max" || out[dirTop].action != "maximize", "validation mutated its input: in=%+v out=%+v", in, out)
}

// Every catalogue action that upstream's isDragSnappable rejects must be excluded
// from snap areas, and every other one accepted. The test reads the pinned
// upstream checkout when it is present.
func TestSnapDragExcludedActionsMatchUpstream(t *testing.T) {
	data, err := os.ReadFile(rectangleUpstreamWindowActionPath)
	if err != nil {
		t.Skipf("upstream checkout not present: %v", err)
	}
	src := string(data)
	active := between(t, src, "static let active = [", "\n    ]")
	dragSwitch := between(t, src, "var isDragSnappable: Bool {", "default:")
	notSnappable := map[string]bool{}
	for _, name := range regexp.MustCompile(`\.(\w+)`).FindAllStringSubmatch(dragSwitch, -1) {
		notSnappable[kebabCase(name[1])] = true
	}
	require.Falsef(t, len(notSnappable) < 50, "parsed only %d non-snappable upstream cases", len(notSnappable))
	for _, name := range regexp.MustCompile(`\b([A-Za-z][A-Za-z0-9]*)\b`).FindAllStringSubmatch(active, -1) {
		project := kebabCase(name[1])
		if _, ok := LookupAction(project); !ok {
			continue
		}
		if snapDragExcludedActions[project] != notSnappable[project] {
			assert.Failf(t, "test failure", "%s: excluded=%v but upstream isDragSnappable=%v", project, snapDragExcludedActions[project], !notSnappable[project])
		}
	}
	for name := range snapDragExcludedActions {
		{
			_, ok := LookupAction(name)
			assert.Truef(t, ok, "excluded action %s is not in the catalogue; the entry is stale", name)
		}
	}
}

// between returns the text after the first start marker up to the next end marker.
func between(t *testing.T, src, start, end string) string {
	t.Helper()
	i := strings.Index(src, start)
	require.Falsef(t, i < 0, "marker %q not found", start)
	rest := src[i+len(start):]
	j := strings.Index(rest, end)
	require.Falsef(t, j < 0, "marker %q not found after %q", end, start)
	return rest[:j]
}

// kebabCase converts an upstream camelCase case name to this project's spelling.
func kebabCase(name string) string {
	var b strings.Builder
	for i, r := range name {
		if i > 0 && r >= 'A' && r <= 'Z' {
			b.WriteByte('-')
		}
		b.WriteRune(r | 0x20)
	}
	return b.String()
}
