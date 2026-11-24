package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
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
	want := map[directional]snapAreaConfig{
		dirBottomLeft: {},
		dirTop:        {action: actMaximize},
		dirBottom:     {compound: compoundThirds},
		dirTopLeft:    {action: actTopLeft},
		dirLeft:       {compound: compoundLeftTopBottomHalf},
	}
	if !reflect.DeepEqual(settings.LandscapeSnapAreas, want) {
		t.Fatalf("landscape = %+v; want %+v", settings.LandscapeSnapAreas, want)
	}
	if settings.PortraitSnapAreas != nil {
		t.Fatalf("an absent portrait map must stay unconfigured: %+v", settings.PortraitSnapAreas)
	}
	if note, ok := findRectangleNote(notes, importNoteImported, "defaults.landscapeSnapAreas"); !ok {
		t.Fatalf("no imported note: %+v", notes)
	} else if !strings.HasPrefix(note.Message, "imported as ") {
		t.Fatalf("note = %+v", note)
	}
}

func TestRectangleImportSnapAreasEmptyAndUnsetValues(t *testing.T) {
	// An empty dictionary is a configured map with no areas, so nothing snaps.
	settings, _ := importRectangleString(t, rectangleExport("", `"portraitSnapAreas":`+snapAreaRectangleString(`[]`)))
	if settings.PortraitSnapAreas == nil || len(settings.PortraitSnapAreas) != 0 {
		t.Fatalf("empty dictionary must import as configured and empty: %+v", settings.PortraitSnapAreas)
	}

	// A null string is Rectangle's unset value, which keeps this project's default.
	settings, notes := importRectangleString(t, rectangleExport("", `"landscapeSnapAreas":{"string":null}`))
	if settings.LandscapeSnapAreas != nil {
		t.Fatalf("unset map must stay unconfigured: %+v", settings.LandscapeSnapAreas)
	}
	if _, ok := findRectangleNote(notes, importNoteSkipped, "defaults.landscapeSnapAreas"); ok {
		t.Fatalf("an unset map is not skipped: %+v", notes)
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
			if settings.LandscapeSnapAreas != nil {
				t.Fatalf("map kept despite %s: %+v", name, settings.LandscapeSnapAreas)
			}
			if _, ok := findRectangleNote(notes, importNoteSkipped, "defaults.landscapeSnapAreas"); !ok {
				t.Fatalf("expected a skipped note, got %+v", notes)
			}
			if settings.GapSize != 10 {
				t.Fatal("an unrepresentable map must not stop the rest of the import")
			}
		})
	}
	// Explicit ints must be whole numbers; a fraction is not a Rectangle value.
	settings, _ := importRectangleString(t, rectangleExport("", `"portraitSnapAreas":{"string":"[1.5,{}]"}`))
	if settings.PortraitSnapAreas != nil {
		t.Fatalf("fractional directional kept: %+v", settings.PortraitSnapAreas)
	}
}

func TestRectangleExportSnapAreasFormat(t *testing.T) {
	s := DefaultSettings()
	s.LandscapeSnapAreas = map[directional]snapAreaConfig{
		dirBottom:  {},
		dirLeft:    {compound: compoundLeftTopBottomHalf},
		dirTop:     {action: actMaximize},
		dirTopLeft: {action: actTopLeft},
	}
	s.PortraitSnapAreas = map[directional]snapAreaConfig{}
	defaults := exportedRectangleDefaults(t, s)

	stringOf := func(key string) string {
		t.Helper()
		var text string
		if err := json.Unmarshal(defaults[key]["string"], &text); err != nil {
			t.Fatalf("%s has no string member: %v", key, err)
		}
		return text
	}
	// Directionals ascend by raw value, and each value is compact.
	if got, want := stringOf("landscapeSnapAreas"), `[1,{"action":15},2,{"action":2},4,{"compound":-2},7,{}]`; got != want {
		t.Fatalf("landscape = %s; want %s", got, want)
	}
	if got, want := stringOf("portraitSnapAreas"), `[]`; got != want {
		t.Fatalf("empty portrait = %s; want %s", got, want)
	}

	// An unconfigured map is the empty object, as upstream encodes an unset string.
	if member, ok := exportedRectangleDefaults(t, DefaultSettings())["landscapeSnapAreas"]; !ok || len(member) != 0 {
		t.Fatalf("unconfigured landscape map = %v; want {}", member)
	}
}

func TestRectangleExportSnapAreasRejectsActionWithoutRectangleCase(t *testing.T) {
	// Validation admits only snap-eligible catalogue actions, and every one of
	// them has a Rectangle case, so an unknown name reaches the encoder only when
	// called directly. The encoder must report it rather than write a guess.
	_, err := rectangleSnapAreaJSON(map[directional]snapAreaConfig{dirTop: {action: "no-such-action"}})
	if !errors.Is(err, errRectangleNotExportable) {
		t.Fatalf("err = %v; want errRectangleNotExportable", err)
	}
	// Every snap-eligible catalogue action must have a Rectangle case, or the
	// export would drop a configured map.
	for _, def := range ActionList() {
		if snapDragExcludedActions[def.Name] {
			continue
		}
		if _, ok := rectangleWindowActionRaw[rectangleUpstreamName(def.Name)]; !ok {
			t.Errorf("snap-eligible action %s has no Rectangle case", def.Name)
		}
	}
}

func TestRectangleSnapAreasRoundTrip(t *testing.T) {
	s := DefaultSettings()
	s.LandscapeSnapAreas = map[directional]snapAreaConfig{
		dirTopLeft:     {action: actTopLeft},
		dirTop:         {action: actMaximize},
		dirTopRight:    {action: actTopRight},
		dirLeft:        {compound: compoundLeftTopBottomHalf},
		dirRight:       {compound: compoundRightTopBottomHalf},
		dirBottomLeft:  {},
		dirBottom:      {compound: compoundBottomEighths},
		dirBottomRight: {action: actLeftTodo},
	}
	s.PortraitSnapAreas = map[directional]snapAreaConfig{
		dirLeft:   {compound: compoundPortraitThirdsSide},
		dirRight:  {compound: compoundPortraitThirdsSide},
		dirBottom: {compound: compoundHalves},
	}
	data, _, err := ExportRectangleConfig(s)
	if err != nil {
		t.Fatal(err)
	}
	got, _, err := ImportRectangleConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.LandscapeSnapAreas, mustValidated(t, s).LandscapeSnapAreas) {
		t.Fatalf("landscape round trip = %+v; want %+v", got.LandscapeSnapAreas, s.LandscapeSnapAreas)
	}
	if !reflect.DeepEqual(got.PortraitSnapAreas, s.PortraitSnapAreas) {
		t.Fatalf("portrait round trip = %+v; want %+v", got.PortraitSnapAreas, s.PortraitSnapAreas)
	}

	// Import then export of a Swift-shaped map gives the same map back.
	settings, _ := importRectangleString(t, rectangleExport("", `"landscapeSnapAreas":`+snapAreaRectangleString(swiftEncodedSnapAreas)))
	data, _, err = ExportRectangleConfig(settings)
	if err != nil {
		t.Fatal(err)
	}
	again, _, err := ImportRectangleConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(again.LandscapeSnapAreas, settings.LandscapeSnapAreas) {
		t.Fatalf("second round trip = %+v; want %+v", again.LandscapeSnapAreas, settings.LandscapeSnapAreas)
	}
}

// The raw-value table must match the pinned upstream WindowAction enum exactly.
// The test reads the upstream checkout when it is present.
func TestRectangleWindowActionCasesMatchUpstream(t *testing.T) {
	data, err := os.ReadFile(rectangleUpstreamWindowActionPath)
	if err != nil {
		t.Skipf("upstream checkout not present: %v", err)
	}
	body := strings.SplitN(string(data), "enum WindowAction: Int, Codable {", 2)
	if len(body) != 2 {
		t.Fatal("WindowAction enum not found")
	}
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
	if len(found) != 143 {
		t.Fatalf("parsed %d upstream cases, want 143", len(found))
	}
	upstream := map[int]string{}
	for _, m := range found {
		raw, err := strconv.Atoi(m[2])
		if err != nil {
			t.Fatal(err)
		}
		upstream[raw] = m[1]
	}
	if !reflect.DeepEqual(upstream, rectangleWindowActionCases) {
		t.Fatal("rectangleWindowActionCases differs from the upstream WindowAction enum")
	}
	if len(rectangleWindowActionRaw) != len(rectangleWindowActionCases) {
		t.Fatal("inverse table is not a bijection")
	}
}
