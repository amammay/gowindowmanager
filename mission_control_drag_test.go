package main

import (
	"bytes"
	"github.com/amammay/gowindowmanager/internal/snapdrag"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mcDragCase is one event of the Mission Control drag filter, with the y the
// filter keeps and whether it moved the event. A case with reset starts a new
// scenario with the upstream parameters, 25 points and 250 milliseconds. The
// parity test runs the same table through the C copy.
type mcDragCase struct {
	name      string
	reset     bool
	kind      snapdrag.EventKind
	y         float64
	deltaY    float64
	minY      float64
	nowMs     uint64
	wantY     float64
	wantMoved bool
}

// mcDragSequence is written against the main screen's flipped minY of 0, except the
// case that checks a screen whose top sits above the primary screen's.
var mcDragSequence = []mcDragCase{
	// A drag that is not at the top edge is unchanged, and is remembered.
	{name: "not at top", reset: true, kind: snapdrag.KindDragged, y: 500, deltaY: -100, minY: 0, nowMs: 0, wantY: 500},
	// The first drag at the top is unchanged even with a strong push, because there
	// is no previous drag at the top to compare with. The restriction stays unset.
	{name: "first at top, strong push", reset: true, kind: snapdrag.KindDragged, y: 0, deltaY: -100, minY: 0, nowMs: 1000, wantY: 0},
	{name: "not restricted after a first push", kind: snapdrag.KindDragged, y: 0, deltaY: -10, minY: 0, nowMs: 1100, wantY: 0},
	// A second drag at the top with a small upward delta is unchanged while no
	// restriction is active.
	{name: "second at top, small delta, no restriction", reset: true, kind: snapdrag.KindDragged, y: 0, minY: 0, nowMs: 1000, wantY: 0},
	{name: "small delta without restriction", kind: snapdrag.KindDragged, y: 0, deltaY: -10, minY: 0, nowMs: 1010, wantY: 0},
	// A strong upward push past the allowed distance is held one point below the
	// edge, and starts the restriction until 1000 + 250 ms.
	{name: "strong push clamps", reset: true, kind: snapdrag.KindDragged, y: 0, minY: 0, nowMs: 1000, wantY: 0},
	{name: "strong push held", kind: snapdrag.KindDragged, y: 0, deltaY: -30, minY: 0, nowMs: 1010, wantY: 1, wantMoved: true},
	// The clamp leaves the previous y at minY + 1, so the next drag at the edge does
	// not match it and is unchanged. The drag after it, at the edge again, matches
	// and is held while the restriction is active.
	{name: "edge after clamp is unchanged", kind: snapdrag.KindDragged, y: 0, deltaY: 0, minY: 0, nowMs: 1100, wantY: 0},
	{name: "small delta held during restriction", kind: snapdrag.KindDragged, y: 0, deltaY: -10, minY: 0, nowMs: 1100, wantY: 1, wantMoved: true},
	// Past the expiry at 1260 ms a small delta is no longer held.
	{name: "edge again, prev reset", kind: snapdrag.KindDragged, y: 0, deltaY: 0, minY: 0, nowMs: 1200, wantY: 0},
	{name: "small delta after expiry", kind: snapdrag.KindDragged, y: 0, deltaY: -10, minY: 0, nowMs: 1300, wantY: 0},
	// A strong push from the edge after the expiry starts a new restriction, which
	// runs to 1310 + 250 ms.
	{name: "strong push after expiry", kind: snapdrag.KindDragged, y: 0, deltaY: -40, minY: 0, nowMs: 1310, wantY: 1, wantMoved: true},
	// A mouse-up clears the previous y, so the next drag at the edge is unchanged even
	// after a clamp, until a drag at the edge is seen again.
	{name: "mouse up clears previous", reset: true, kind: snapdrag.KindDragged, y: 0, minY: 0, nowMs: 2000, wantY: 0},
	{name: "mouse up", kind: snapdrag.KindUp, y: 0, minY: 0, nowMs: 2010, wantY: 0},
	{name: "drag after mouse up", kind: snapdrag.KindDragged, y: 0, deltaY: -40, minY: 0, nowMs: 2020, wantY: 0},
	// Other event kinds pass through and do not change the state.
	{name: "key down passes", reset: true, kind: snapdrag.KindKeyDown, y: 0, deltaY: -40, minY: 0, nowMs: 3000, wantY: 0},
	{name: "drag after key down", kind: snapdrag.KindDragged, y: 0, minY: 0, nowMs: 3010, wantY: 0},
	// The edge is the main screen's flipped minY, which need not be zero.
	{name: "edge above primary", reset: true, kind: snapdrag.KindDragged, y: -1000, minY: -1000, nowMs: 4000, wantY: -1000},
	{name: "strong push at offset edge", kind: snapdrag.KindDragged, y: -1000, deltaY: -26, minY: -1000, nowMs: 4010, wantY: -999, wantMoved: true},
	// A move that is not at the edge is never held, whatever the delta.
	{name: "away from edge", reset: true, kind: snapdrag.KindDragged, y: 0, minY: 0, nowMs: 5000, wantY: 0},
	{name: "not at edge, strong push", kind: snapdrag.KindDragged, y: 3, deltaY: -100, minY: 0, nowMs: 5010, wantY: 3},
}

func TestMCDragFilterSequences(t *testing.T) {
	var f *mcDragFilter
	for _, c := range mcDragSequence {
		if c.reset {
			f = newMCDragFilter(25, 250)
		}
		y, moved := f.Step(c.kind, c.y, c.deltaY, c.minY, c.nowMs)
		assert.Falsef(t, y != c.wantY || moved != c.wantMoved, "%s: Step = (%v, %v); want (%v, %v)", c.name, y, moved, c.wantY, c.wantMoved)
	}
}

// TestMCDragFilterStrictBoundaries pins the comparisons upstream makes: a delta
// equal to the allowed distance is not a strong push, and the restriction is still
// active at its expiry instant.
func TestMCDragFilterStrictBoundaries(t *testing.T) {
	f := newMCDragFilter(25, 250)
	f.Step(snapdrag.KindDragged, 0, 0, 0, 0)
	{
		y, moved := f.Step(snapdrag.KindDragged, 0, -25, 0, 10)
		require.Falsef(t, moved || y != 0, "a delta equal to the allowed distance is not a push: (%v, %v)", y, moved)
	}
	{
		_, moved := f.Step(snapdrag.KindDragged, 0, -26, 0, 10)
		require.True(t, moved, "a delta beyond the allowed distance is a push")
	}
	// The restriction expires at 10 + 250 ms. The clamp left the previous y at 1, so
	// an edge drag comes first to make the previous y the edge again.
	f.Step(snapdrag.KindDragged, 0, 0, 0, 20)
	{
		_, moved := f.Step(snapdrag.KindDragged, 0, -1, 0, 260)
		require.True(t, moved, "the restriction is still active at its expiry instant")
	}
	f.Step(snapdrag.KindDragged, 0, 0, 0, 261)
	{
		_, moved := f.Step(snapdrag.KindDragged, 0, -1, 0, 261)
		require.False(t, moved, "the restriction has expired after its expiry instant")
	}
}

func TestMCDragSettingsDefaultsAndTapConfig(t *testing.T) {
	defaults := DefaultSettings()
	require.Falsef(t, !defaults.MissionControlDragging || defaults.MissionControlDraggingAllowedOffscreenDistance != 25 || defaults.MissionControlDraggingDisallowedDuration != 250, "defaults = %+v", defaults)
	{
		mc := snapMissionControlFor(defaults)
		require.Equalf(t, snapMissionControl{}, mc, "default tap config = %+v; want passive listening", mc)
	}
	// The numbers are kept only when the filter is on, so changing them while the
	// tap listens does not restart it.
	passive := snapSettings(func(s *SettingsSnapshot) { s.MissionControlDraggingAllowedOffscreenDistance = 40 })
	{
		mc := snapMissionControlFor(passive)
		require.Equalf(t, snapMissionControl{}, mc, "passive tap config = %+v; the numbers must not apply", mc)
	}
	filtering := snapSettings(func(s *SettingsSnapshot) {
		s.MissionControlDragging = false
		s.MissionControlDraggingAllowedOffscreenDistance = 40
		s.MissionControlDraggingDisallowedDuration = 500
	})
	{
		mc := snapMissionControlFor(filtering)
		require.Equalf(t, snapMissionControl{Filter: true, AllowedOffscreen: 40, DisallowedMs: 500}, mc, "filtering tap config = %+v", mc)
	}
}

func TestMCDragSettingsRoundTrip(t *testing.T) {
	settings := snapSettings(func(s *SettingsSnapshot) {
		s.MissionControlDragging = false
		s.MissionControlDraggingAllowedOffscreenDistance = 12.5
		s.MissionControlDraggingDisallowedDuration = 400
	})
	data, err := EncodeSettings(settings)
	require.NoError(t, err)
	back, err := DecodeSettings(bytes.NewReader(data))
	require.NoErrorf(t, err, "decode %s: %v", data, err)
	require.Falsef(t, back.MissionControlDragging || back.MissionControlDraggingAllowedOffscreenDistance != 12.5 || back.MissionControlDraggingDisallowedDuration != 400, "round trip = %+v", back)
}

func TestMCDragSettingsValidation(t *testing.T) {
	ok := []struct {
		name string
		json string
		want func(SettingsSnapshot) bool
	}{
		{"prevent dragging", `{"version":1,"missionControlDragging":false}`, func(s SettingsSnapshot) bool { return !s.MissionControlDragging }},
		{"zero distance", `{"version":1,"missionControlDraggingAllowedOffscreenDistance":0}`, func(s SettingsSnapshot) bool { return s.MissionControlDraggingAllowedOffscreenDistance == 0 }},
		{"zero duration", `{"version":1,"missionControlDraggingDisallowedDuration":0}`, func(s SettingsSnapshot) bool { return s.MissionControlDraggingDisallowedDuration == 0 }},
	}
	for _, c := range ok {
		t.Run(c.name, func(t *testing.T) {
			s, err := DecodeSettings(strings.NewReader(c.json))
			assert.Falsef(t, err != nil || !c.want(s), "%s: err %v settings %+v", c.name, err, s)
		})
	}
	for _, c := range []struct{ json, key string }{
		{`{"version":1,"missionControlDragging":null}`, "missionControlDragging"},
		{`{"version":1,"missionControlDragging":"no"}`, "missionControlDragging"},
		{`{"version":1,"missionControlDraggingAllowedOffscreenDistance":-1}`, "missionControlDraggingAllowedOffscreenDistance"},
		{`{"version":1,"missionControlDraggingAllowedOffscreenDistance":null}`, "missionControlDraggingAllowedOffscreenDistance"},
		{`{"version":1,"missionControlDraggingDisallowedDuration":-1}`, "missionControlDraggingDisallowedDuration"},
		{`{"version":1,"missionControlDraggingDisallowedDuration":1.5}`, "missionControlDraggingDisallowedDuration"},
		{`{"version":1,"missionControlDraggingDisallowedDuration":null}`, "missionControlDraggingDisallowedDuration"},
	} {
		t.Run(c.key, func(t *testing.T) {
			_, err := DecodeSettings(strings.NewReader(c.json))
			assert.Falsef(t, err == nil || !strings.Contains(err.Error(), c.key), "%s: err %v; want one naming %s", c.json, err, c.key)
		})
	}
}

func TestRectangleImportMissionControlDragging(t *testing.T) {
	settings, _ := importRectangleString(t, rectangleExport("", `
		"missionControlDragging":{"int":2},
		"missionControlDraggingAllowedOffscreenDistance":{"float":30},
		"missionControlDraggingDisallowedDuration":{"int":400}`))
	require.Falsef(t, settings.MissionControlDragging || settings.MissionControlDraggingAllowedOffscreenDistance != 30 || settings.MissionControlDraggingDisallowedDuration != 400, "imported = %+v", settings)
	// An unset optional bool keeps the default, which allows dragging.
	settings, _ = importRectangleString(t, rectangleExport("", `"missionControlDragging":{"int":0}`))
	require.True(t, settings.MissionControlDragging, "an unset missionControlDragging must keep dragging allowed")
}

// fakeSnapTap restarts: the tap is installed again only when its configuration
// changes, and the number changes count only while the filter is on.
func TestSnapControllerMissionControlChanges(t *testing.T) {
	tap := &fakeSnapTap{}
	c, _ := newSnapTestController(t, tap, singleScreenBackend(), nil)
	noErr(t, c.Sync(snapSettings(nil)))
	if tap.starts != 1 || tap.lastStart != (snapMissionControl{}) {
		require.FailNowf(t, "test failure", "starts = %d last = %+v; the default is a passive tap", tap.starts, tap.lastStart)
	}
	filtering := snapSettings(func(s *SettingsSnapshot) { s.MissionControlDragging = false })
	noErr(t, c.Sync(filtering))
	if tap.starts != 2 || tap.stops != 1 || !tap.lastStart.Filter || !c.started {
		require.FailNowf(t, "test failure", "starts %d stops %d last %+v; switching to the filter restarts the tap", tap.starts, tap.stops, tap.lastStart)
	}
	if err := c.Sync(filtering); err != nil || tap.starts != 2 {
		require.FailNowf(t, "test failure", "a repeated sync must not restart: starts %d err %v", tap.starts, err)
	}
	wider := snapSettings(func(s *SettingsSnapshot) {
		s.MissionControlDragging = false
		s.MissionControlDraggingAllowedOffscreenDistance = 40
	})
	noErr(t, c.Sync(wider))
	if tap.starts != 2 || tap.stops != 1 || tap.mcSets != 1 || tap.lastStart.AllowedOffscreen != 40 {
		require.FailNowf(t, "test failure", "starts %d stops %d sets %d last %+v; a changed distance updates the running tap", tap.starts, tap.stops, tap.mcSets, tap.lastStart)
	}
	longer := snapSettings(func(s *SettingsSnapshot) {
		s.MissionControlDragging = false
		s.MissionControlDraggingAllowedOffscreenDistance = 40
		s.MissionControlDraggingDisallowedDuration = 500
	})
	noErr(t, c.Sync(longer))
	if tap.starts != 2 || tap.mcSets != 2 || tap.lastStart.DisallowedMs != 500 || tap.lastStart.AllowedOffscreen != 40 {
		require.FailNowf(t, "test failure", "starts %d sets %d last %+v; a changed duration updates the running tap", tap.starts, tap.mcSets, tap.lastStart)
	}
	// Back to passive listening restarts the tap once. Then a change of the numbers
	// alone does not, since they are not in use.
	noErr(t, c.Sync(snapSettings(nil)))
	if tap.starts != 3 || tap.lastStart != (snapMissionControl{}) {
		require.FailNowf(t, "test failure", "starts %d last %+v; allowing dragging again restarts the tap", tap.starts, tap.lastStart)
	}
	passiveNumbers := snapSettings(func(s *SettingsSnapshot) { s.MissionControlDraggingAllowedOffscreenDistance = 99 })
	if err := c.Sync(passiveNumbers); err != nil || tap.starts != 3 || tap.mcSets != 2 {
		require.FailNowf(t, "test failure", "a passive tap must not restart on the numbers: starts %d err %v", tap.starts, err)
	}
}
