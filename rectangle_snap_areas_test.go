package main

import (
	"bytes"
	"encoding/json"
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// swiftEncodedSnapAreas is the landscape map as Swift's JSONEncoder writes a
// [Directional: SnapAreaConfig] with sortedKeys, verified with swiftc 6.4.2. The
// dictionary's own order is arbitrary, so this order is one of several.
const swiftEncodedSnapAreas = `[6,{},2,{"action":2},7,{"compound":-4},1,{"action":15},4,{"compound":-2}]`

// snapAreaRectangleString returns the "string" member for a Rectangle snap map,
// escaping the JSON text as the export stores it.
func snapAreaRectangleString(text string) string {
	data, _ := json.Marshal(text)
	return `{"string":` + string(data) + `}`
}

func TestRectangleImportSnapAreasFromSwiftEncoding(t *testing.T) {
	settings, notes := importRectangleString(t, rectangleExport("", `"landscapeSnapAreas":`+snapAreaRectangleString(swiftEncodedSnapAreas)))
	want := map[snaparea.Directional]snaparea.Config{
		snaparea.DirBottomLeft: {},
		snaparea.DirTop:        {Action: snaparea.ActMaximize},
		snaparea.DirBottom:     {Compound: snaparea.CompoundThirds},
		snaparea.DirTopLeft:    {Action: snaparea.ActTopLeft},
		snaparea.DirLeft:       {Compound: snaparea.CompoundLeftTopBottomHalf},
	}
	require.Equalf(t, want, settings.LandscapeSnapAreas, "landscape = %+v; want %+v", settings.LandscapeSnapAreas, want)
	require.Nilf(t, settings.PortraitSnapAreas, "an absent portrait map must stay unconfigured: %+v", settings.PortraitSnapAreas)
	if note, ok := findRectangleNote(notes, importNoteImported, "defaults.landscapeSnapAreas"); !ok {
		require.FailNowf(t, "test failure", "no imported note: %+v", notes)
	} else {
		require.Truef(t, strings.HasPrefix(note.Message, "imported as "), "note = %+v", note)
	}
}

func TestRectangleImportSnapAreasEmptyAndUnsetValues(t *testing.T) {
	// An empty dictionary is a configured map with no areas, so nothing snaps.
	settings, _ := importRectangleString(t, rectangleExport("", `"portraitSnapAreas":`+snapAreaRectangleString(`[]`)))
	require.Falsef(t, settings.PortraitSnapAreas == nil || len(settings.PortraitSnapAreas) != 0, "empty dictionary must import as configured and empty: %+v", settings.PortraitSnapAreas)

	// A null string is Rectangle's unset value, which keeps this project's default.
	settings, notes := importRectangleString(t, rectangleExport("", `"landscapeSnapAreas":{"string":null}`))
	require.Nilf(t, settings.LandscapeSnapAreas, "unset map must stay unconfigured: %+v", settings.LandscapeSnapAreas)
	{
		_, ok := findRectangleNote(notes, importNoteSkipped, "defaults.landscapeSnapAreas")
		require.Falsef(t, ok, "an unset map is not skipped: %+v", notes)
	}
}

// Values the project cannot represent leave the whole map at its default, with a
// skipped note, and the rest of the import is kept.
func TestRectangleImportSnapAreasSkipsUnrepresentableMaps(t *testing.T) {
	tileAll := rectangleWindowActionRaw["tileAll"]
	bad := map[string]string{
		"unknown action":        `[1,{"action":999}]`,
		"excluded action":       `[1,{"action":` + strconv.Itoa(tileAll) + `}]`,
		"action and compound":   `[1,{"action":2,"compound":-6}]`,
		"duplicate directional": `[1,{},1,{}]`,
		"odd length":            `[1,{}, 2]`,
		"center":                `[9,{}]`,
		"unknown compound":      `[1,{"compound":-99}]`,
		"incompatible compound": `[4,{"compound":-4}]`,
		"not an array":          `{}`,
		"non-object value":      `[1,2]`,
		"bad directional type":  `["top",{}]`,
	}
	for name, text := range bad {
		t.Run(name, func(t *testing.T) {
			settings, notes := importRectangleString(t, rectangleExport(
				"",
				`"landscapeSnapAreas":`+snapAreaRectangleString(text)+`,"gapSize":{"float":10}`))
			require.Nilf(t, settings.LandscapeSnapAreas, "map kept despite %s: %+v", name, settings.LandscapeSnapAreas)
			{
				_, ok := findRectangleNote(notes, importNoteSkipped, "defaults.landscapeSnapAreas")
				require.Truef(t, ok, "expected a skipped note, got %+v", notes)
			}
			require.Equal(t, float64(10), settings.GapSize, "an unrepresentable map must not stop the rest of the import")
		})
	}
	// Explicit ints must be whole numbers; a fraction is not a Rectangle value.
	settings, _ := importRectangleString(t, rectangleExport("", `"portraitSnapAreas":{"string":"[1.5,{}]"}`))
	require.Nilf(t, settings.PortraitSnapAreas, "fractional directional kept: %+v", settings.PortraitSnapAreas)
}

func TestRectangleExportSnapAreasFormat(t *testing.T) {
	s := DefaultSettings()
	s.LandscapeSnapAreas = map[snaparea.Directional]snaparea.Config{
		snaparea.DirBottom:  {},
		snaparea.DirLeft:    {Compound: snaparea.CompoundLeftTopBottomHalf},
		snaparea.DirTop:     {Action: snaparea.ActMaximize},
		snaparea.DirTopLeft: {Action: snaparea.ActTopLeft},
	}
	s.PortraitSnapAreas = map[snaparea.Directional]snaparea.Config{}
	defaults := exportedRectangleDefaults(t, s)

	stringOf := func(key string) string {
		t.Helper()
		var text string
		{
			err := json.Unmarshal(defaults[key]["string"], &text)
			require.NoErrorf(t, err, "%s has no string member: %v", key, err)
		}
		return text
	}
	// Directionals ascend by raw value, and each value is compact.
	{
		got, want := stringOf("landscapeSnapAreas"), `[1,{"action":15},2,{"action":2},4,{"compound":-2},7,{}]`
		require.Equalf(t, want, got, "landscape = %s; want %s", got, want)
	}
	{
		got, want := stringOf("portraitSnapAreas"), `[]`
		require.Equalf(t, want, got, "empty portrait = %s; want %s", got, want)
	}

	// An unconfigured map is the empty object, as upstream encodes an unset string.
	{
		member, ok := exportedRectangleDefaults(t, DefaultSettings())["landscapeSnapAreas"]
		require.Falsef(t, !ok || len(member) != 0, "unconfigured landscape map = %v; want {}", member)
	}
}

func TestRectangleExportSnapAreasRejectsActionWithoutRectangleCase(t *testing.T) {
	// Validation admits only snap-eligible catalogue actions, and every one of
	// them has a Rectangle case, so an unknown name reaches the encoder only when
	// called directly. The encoder must report it rather than write a guess.
	_, err := rectangleSnapAreaJSON(map[snaparea.Directional]snaparea.Config{snaparea.DirTop: {Action: "no-such-action"}})
	require.ErrorIsf(t, err, errRectangleNotExportable, "err = %v; want errRectangleNotExportable", err)
	// Every snap-eligible catalogue action must have a Rectangle case, or the
	// export would drop a configured map.
	for _, def := range ActionList() {
		if snapDragExcludedActions[def.Name] {
			continue
		}
		{
			_, ok := rectangleWindowActionRaw[rectangleUpstreamName(def.Name)]
			assert.Truef(t, ok, "snap-eligible action %s has no Rectangle case", def.Name)
		}
	}
}

func TestRectangleSnapAreasRoundTrip(t *testing.T) {
	s := DefaultSettings()
	s.LandscapeSnapAreas = map[snaparea.Directional]snaparea.Config{
		snaparea.DirTopLeft:     {Action: snaparea.ActTopLeft},
		snaparea.DirTop:         {Action: snaparea.ActMaximize},
		snaparea.DirTopRight:    {Action: snaparea.ActTopRight},
		snaparea.DirLeft:        {Compound: snaparea.CompoundLeftTopBottomHalf},
		snaparea.DirRight:       {Compound: snaparea.CompoundRightTopBottomHalf},
		snaparea.DirBottomLeft:  {},
		snaparea.DirBottom:      {Compound: snaparea.CompoundBottomEighths},
		snaparea.DirBottomRight: {Action: snaparea.ActLeftTodo},
	}
	s.PortraitSnapAreas = map[snaparea.Directional]snaparea.Config{
		snaparea.DirLeft:   {Compound: snaparea.CompoundPortraitThirdsSide},
		snaparea.DirRight:  {Compound: snaparea.CompoundPortraitThirdsSide},
		snaparea.DirBottom: {Compound: snaparea.CompoundHalves},
	}
	data, _, err := ExportRectangleConfig(s)
	require.NoError(t, err)
	got, _, err := ImportRectangleConfig(bytes.NewReader(data))
	require.NoError(t, err)
	require.Equalf(t, mustValidated(t, s).LandscapeSnapAreas, got.LandscapeSnapAreas, "landscape round trip = %+v; want %+v", got.LandscapeSnapAreas, s.LandscapeSnapAreas)
	require.Equalf(t, s.PortraitSnapAreas, got.PortraitSnapAreas, "portrait round trip = %+v; want %+v", got.PortraitSnapAreas, s.PortraitSnapAreas)

	// Import then export of a Swift-shaped map gives the same map back.
	settings, _ := importRectangleString(t, rectangleExport("", `"landscapeSnapAreas":`+snapAreaRectangleString(swiftEncodedSnapAreas)))
	data, _, err = ExportRectangleConfig(settings)
	require.NoError(t, err)
	again, _, err := ImportRectangleConfig(bytes.NewReader(data))
	require.NoError(t, err)
	require.Equalf(t, settings.LandscapeSnapAreas, again.LandscapeSnapAreas, "second round trip = %+v; want %+v", again.LandscapeSnapAreas, settings.LandscapeSnapAreas)
}

// The raw-value table must match the pinned upstream WindowAction enum exactly.
// The test reads the upstream checkout when it is present.
func TestRectangleWindowActionCasesMatchUpstream(t *testing.T) {
	data, err := os.ReadFile(rectangleUpstreamWindowActionPath)
	if err != nil {
		t.Skipf("upstream checkout not present: %v", err)
	}
	body := strings.SplitN(string(data), "enum WindowAction: Int, Codable {", 2)
	require.Len(t, body, 2, "WindowAction enum not found")
	// The case declaration continues on lines ending in a comma.
	var decl []string
	for _, line := range strings.Split(body[1], "\n")[1:] {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			break
		}
		decl = append(decl, trimmed)
		if !strings.HasSuffix(trimmed, ",") {
			break
		}
	}
	found := regexp.MustCompile(`(?:case\s+)?(\w+)\s*=\s*(-?\d+)`).FindAllStringSubmatch(strings.Join(decl, " "), -1)
	require.Lenf(t, found, 143, "parsed %d upstream cases, want 143", len(found))
	upstream := map[int]string{}
	for _, m := range found {
		raw, err := strconv.Atoi(m[2])
		require.NoError(t, err)
		upstream[raw] = m[1]
	}
	require.Equal(t, rectangleWindowActionCases, upstream, "rectangleWindowActionCases differs from the upstream WindowAction enum")
	require.Len(t, rectangleWindowActionRaw, len(rectangleWindowActionCases), "inverse table is not a bijection")
}
