package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// coopFractions is the default cycle in cycle order: 1/2, 2/3, 1/3.
var coopFractions = cycleSizeFractions(defaultCycleSizeBits)

// coopIdentityGap leaves a cycle frame unchanged, as a session with no gaps does.
func coopIdentityGap(r Rect) Rect { return r }

func TestCooperativeCycleSettingDecodeAndEncode(t *testing.T) {
	require.False(t, DefaultSettings().CooperativeCornerResize, "DefaultSettings cooperativeCornerResize = true; want false")
	got, err := DecodeSettings(strings.NewReader(`{"version":1,"cooperativeCornerResize":true}`))
	require.NoError(t, err)
	require.True(t, got.CooperativeCornerResize, "cooperativeCornerResize = false; want true")
	got, err = DecodeSettings(strings.NewReader(`{"version":1}`))
	require.NoError(t, err)
	require.False(t, got.CooperativeCornerResize, "omitted cooperativeCornerResize = true; want false")
	{
		_, err := DecodeSettings(strings.NewReader(`{"cooperativeCornerResize":true}`))
		require.Error(t, err, "legacy cooperativeCornerResize succeeded; want legacy rejection")
	}
	for _, input := range []string{`{"version":1,"cooperativeCornerResize":null}`, `{"version":1,"cooperativeCornerResize":"yes"}`, `{"version":1,"cooperativeCornerResize":1}`} {
		_, err := DecodeSettings(strings.NewReader(input))
		require.Falsef(t, err == nil || !strings.Contains(err.Error(), "cooperativeCornerResize"), "DecodeSettings(%s) error = %v; want error mentioning cooperativeCornerResize", input, err)
	}
	custom := DefaultSettings()
	custom.CooperativeCornerResize = true
	data, err := EncodeSettings(custom)
	require.NoError(t, err)
	got, err = DecodeSettings(bytes.NewReader(data))
	require.NoError(t, err)
	require.True(t, got.CooperativeCornerResize, "custom round trip cooperativeCornerResize = false; want true")
}

func TestCooperativeCycleRectImportAndExport(t *testing.T) {
	settings, _ := importRectangleString(t, rectangleExport("", `"cooperativeCornerResize":{"bool":true}`))
	require.True(t, settings.CooperativeCornerResize, "Rectangle cooperativeCornerResize did not import as true")
	require.Equal(t, true, rectangleExportFields(settings)["cooperativeCornerResize"], "export does not carry cooperativeCornerResize")
}

// A window manually resized to the 2/3 corner frame advances to the next size
// after 2/3, where the stored index alone would have stepped to 2/3 again.
func TestCooperativeCycleAdvancesFromManualTwoThirdsFrame(t *testing.T) {
	bounds := Rect{0, 0, 900, 600}
	sizeRect := func(f float64) Rect {
		return cornerCycleTarget(Rect{}, bounds, "top-left", f, cornerCycleExpansionHorizontal, defaultSideSplit)
	}
	manual := sizeRect(2.0 / 3)
	require.Equalf(t, Rect{0, 0, 600, 300}, manual, "2/3 corner frame = %+v; want {0 0 600 300}", manual)
	match := cycleFrameMatch{action: "top-left", axis: cornerCycleExpansionHorizontal, gapped: coopIdentityGap}

	fraction, next := cooperativeCycleStep(manual, cycleTable{fractions: coopFractions, sizeRect: sizeRect}, false, match)
	require.Falsef(t, fraction != 1.0/3 || next != 2, "cooperative step from manual 2/3 = (%v, %d); want (1/3, 2)", fraction, next)

	s := &actionSession{cooperativeCornerResize: true, cornerCycleExpansionAxis: cornerCycleExpansionHorizontal}
	fraction, next, ok := s.repeatCycleStep(repeatCycleRequest{current: manual, bounds: Rect{0, 0, 1600, 900}, table: cycleTable{fractions: coopFractions, sizeRect: sizeRect}, action: "top-left", gapped: coopIdentityGap})
	require.Falsef(t, !ok || fraction != 1.0/3 || next != 2, "session repeatCycleStep on = (%v, %d, %v); want (1/3, 2, true)", fraction, next, ok)

	off := &actionSession{cornerCycleExpansionAxis: cornerCycleExpansionHorizontal}
	fraction, next, ok = off.repeatCycleStep(repeatCycleRequest{current: manual, bounds: Rect{0, 0, 1600, 900}, table: cycleTable{fractions: coopFractions, sizeRect: sizeRect}, action: "top-left", gapped: coopIdentityGap})
	require.Falsef(t, !ok || fraction != 2.0/3 || next != 1, "repeatCycleStep off = (%v, %d, %v); want the stored-index step (2/3, 1, true)", fraction, next, ok)
}

func TestCooperativeCycleMatchesGapAndTolerance(t *testing.T) {
	bounds := Rect{0, 0, 900, 600}
	sizeRect := func(f float64) Rect {
		return cornerCycleTarget(Rect{}, bounds, "top-left", f, cornerCycleExpansionHorizontal, defaultSideSplit)
	}
	gapped := func(r Rect) Rect { return Rect{r.X + 4, r.Y + 4, r.Width - 8, r.Height - 8} }
	match := func(gapSize float64) cycleFrameMatch {
		return cycleFrameMatch{action: "top-left", axis: cornerCycleExpansionHorizontal, gapSize: gapSize, gapped: gapped}
	}
	for _, tc := range []struct {
		name     string
		current  Rect
		gapSize  float64
		fraction float64
		next     int
	}{
		{"gap-inset frame of 2/3 matches", Rect{4, 4, 592, 292}, 0, 1.0 / 3, 2},
		{"width within tolerance matches", Rect{0, 0, 603, 300}, 0, 1.0 / 3, 2},
		{"width outside tolerance falls back to stored index", Rect{0, 0, 620, 300}, 0, 2.0 / 3, 1},
		{"larger gap widens the tolerance", Rect{0, 0, 620, 300}, 20, 1.0 / 3, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fraction, next := cooperativeCycleStep(tc.current, cycleTable{fractions: coopFractions, sizeRect: sizeRect}, false, match(tc.gapSize))
			assert.Falsef(t, fraction != tc.fraction || next != tc.next, "%s: got (%v, %d); want (%v, %d)", tc.name, fraction, next, tc.fraction, tc.next)
		})
	}
}

func TestCooperativeCycleNonCornerMatchesOnlyExactFrames(t *testing.T) {
	bounds := Rect{0, 0, 900, 600}
	sizeRect := func(f float64) Rect { return centerHalfCycleRect(bounds, f) }
	exact := sizeRect(2.0 / 3)
	require.Equalf(t, Rect{150, 0, 600, 600}, exact, "center 2/3 = %+v; want {150 0 600 600}", exact)
	match := cycleFrameMatch{action: "center-half", gapped: coopIdentityGap}

	{
		fraction, next := cooperativeCycleStep(exact, cycleTable{fractions: coopFractions, sizeRect: sizeRect}, false, match)
		require.Falsef(t, fraction != 1.0/3 || next != 2, "exact center 2/3 = (%v, %d); want (1/3, 2)", fraction, next)
	}
	off := Rect{151, 0, 600, 600}
	{
		fraction, next := cooperativeCycleStep(off, cycleTable{fractions: coopFractions, sizeRect: sizeRect}, false, match)
		require.Falsef(t, fraction != 2.0/3 || next != 1, "off-by-one center frame = (%v, %d); want stored-index fallback (2/3, 1)", fraction, next)
	}
}

func TestCooperativeCycleHalfSkipsSizeTheWindowAlreadyHas(t *testing.T) {
	bounds := Rect{0, 0, 900, 600}
	sizeRect := func(f float64) Rect { return halfCycleRect(Rect{}, bounds, "left-half", f, defaultSideSplit) }
	current := sizeRect(2.0 / 3)

	fraction, next := cooperativeCycleStep(current, cycleTable{fractions: coopFractions, sizeRect: sizeRect}, true, cycleFrameMatch{})
	require.Falsef(t, fraction != 1.0/3 || next != 2, "half past a window already at 2/3 = (%v, %d); want (1/3, 2)", fraction, next)
	// Every size equal to the current frame falls back to the 1/2 base.
	fraction, next = cooperativeCycleStep(sizeRect(.5), cycleTable{fractions: []float64{.5}, sizeRect: sizeRect}, true, cycleFrameMatch{})
	require.Falsef(t, fraction != .5 || next != 0, "all sizes equal = (%v, %d); want the 1/2 base (.5, 0)", fraction, next)
}

func TestCooperativeCycleEmptySizesAndInvalidIndex(t *testing.T) {
	sizeRect := func(f float64) Rect { return Rect{} }
	{
		fraction, next := cooperativeCycleStep(Rect{}, cycleTable{sizeRect: sizeRect}, true, cycleFrameMatch{})
		require.Falsef(t, fraction != .5 || next != -1, "empty sizes = (%v, %d); want (.5, -1)", fraction, next)
	}
	for _, tc := range []struct {
		name          string
		last, n, want int
	}{{"no previous index", -1, 3, 0}, {"previous index past the end", 3, 3, 0}, {"advances", 0, 3, 1}, {"wraps after the last", 2, 3, 0}, {"single size", 1, 1, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			got := cycleNextIndex(tc.last, tc.n)
			assert.Equalf(t, tc.want, got, "cycleNextIndex(%d, %d) = %d; want %d", tc.last, tc.n, got, tc.want)
		})
	}
}

func TestActiveSideSplitRecordsPerDisplay(t *testing.T) {
	cfg := splitPercents{horizontal: 50, vertical: 50}
	store := newActiveSideSplitRatios(cfg)
	a := Rect{0, 0, 1000, 800}
	b := Rect{1000, 0, 1000, 800}

	store.recordSideAction("left-half", Rect{0, 0, 600, 800}, a, cfg)
	{
		got := store.horizontalRatio(a, cfg)
		require.Equalf(t, float64(.6), got, "display A learned horizontal = %v; want .6", got)
	}
	{
		got := store.horizontalRatio(b, cfg)
		require.Equalf(t, float64(.5), got, "display B horizontal = %v; want the configured .5", got)
	}

	store.recordSideAction("bottom-half", Rect{0, 500, 1000, 300}, a, cfg)
	{
		got := store.verticalRatio(a, cfg)
		require.Equalf(t, float64(1-300.0/800), got, "display A bottom-half learned vertical = %v; want %v", got, 1-300.0/800)
	}
	{
		got := store.verticalRatio(b, cfg)
		require.Equalf(t, float64(.5), got, "display B vertical = %v; want the configured .5", got)
	}

	store.recordSideAction("right-half", Rect{400, 0, 600, 800}, b, cfg)
	{
		got := store.horizontalRatio(b, cfg)
		require.Equalf(t, float64(1-600.0/1000), got, "display B right-half learned horizontal = %v; want %v", got, 1-600.0/1000)
	}
	{
		got := store.horizontalRatio(a, cfg)
		require.Equalf(t, float64(.6), got, "display A horizontal changed to %v after recording on B", got)
	}

	// Other actions learn nothing.
	store.recordSideAction("maximize", Rect{0, 0, 100, 100}, a, cfg)
	{
		got := store.horizontalRatio(a, cfg)
		require.Equalf(t, float64(.6), got, "maximize changed display A horizontal to %v", got)
	}
}

func TestActiveSideSplitResetsWhenConfiguredRatioChanges(t *testing.T) {
	cfg := splitPercents{horizontal: 50, vertical: 50}
	store := newActiveSideSplitRatios(cfg)
	a := Rect{0, 0, 1000, 800}
	store.recordSideAction("left-half", Rect{0, 0, 300, 800}, a, cfg)
	store.recordSideAction("top-half", Rect{0, 0, 1000, 200}, a, cfg)

	// A changed tolerance-sized difference does not reset.
	{
		got := store.horizontalRatio(a, splitPercents{horizontal: 50.0005, vertical: 50})
		require.Equalf(t, float64(.3), got, "sub-tolerance change horizontal = %v; want the learned .3", got)
	}
	changed := splitPercents{horizontal: 60, vertical: 50}
	{
		got := store.horizontalRatio(a, changed)
		require.Equalf(t, float64(.6), got, "after configured horizontal change = %v; want the configured .6", got)
	}
	{
		got := store.verticalRatio(a, changed)
		require.Equalf(t, float64(.25), got, "unchanged vertical after horizontal change = %v; want the learned .25", got)
	}
}

func TestSessionSplitForUsesLearnedRatioOnlyWhenCooperative(t *testing.T) {
	a := Rect{0, 0, 1000, 800}
	b := Rect{1000, 0, 1000, 800}

	off := newActionSession(splitSettings(50, 50))
	off.sideRatioStore().recordSideAction("left-half", Rect{0, 0, 600, 800}, a, off.configuredSplitPercents())
	{
		got := off.splitFor(a)
		require.Equalf(t, sideSplit{horizontal: .5, vertical: .5}, got, "cooperative off splitFor = %+v; want the configured split", got)
	}

	on := newActionSession(splitSettings(50, 50))
	on.cooperativeCornerResize = true
	on.sideRatioStore().recordSideAction("left-half", Rect{0, 0, 600, 800}, a, on.configuredSplitPercents())
	{
		got := on.splitFor(a)
		require.Falsef(t, got.horizontal != .6 || got.vertical != .5, "cooperative on splitFor(A) = %+v; want horizontal .6, vertical .5", got)
	}
	{
		got := on.splitFor(b)
		require.Equalf(t, float64(.5), got.horizontal, "cooperative on splitFor(B) = %+v; want the configured .5", got)
	}
}

func TestSessionLearnedRatiosSurviveUpdateSettings(t *testing.T) {
	a := Rect{0, 0, 1000, 800}
	on := splitSettings(50, 50)
	on.CooperativeCornerResize = true
	s := newActionSession(on)
	s.sideRatioStore().recordSideAction("left-half", Rect{0, 0, 300, 800}, a, s.configuredSplitPercents())

	s.UpdateSettings(on)
	{
		got := s.splitFor(a).horizontal
		require.Equalf(t, float64(.3), got, "learned ratio after unchanged UpdateSettings = %v; want .3", got)
	}

	changed := splitSettings(60, 50)
	changed.CooperativeCornerResize = true
	s.UpdateSettings(changed)
	{
		got := s.splitFor(a).horizontal
		require.Equalf(t, float64(.6), got, "learned ratio after configured change = %v; want the configured .6", got)
	}
}

// With cooperative resize on, the left half repeated to 2/3 learns that split,
// and a right half placed afterwards uses it. With it off, the configured
// even split applies and nothing is learned.
func TestCooperativeResizeLearnedSplitDrivesHalfPlacement(t *testing.T) {
	display := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}}
	run := func(t *testing.T, coop bool) ([]Rect, *actionSession) {
		t.Helper()
		a := fakeState("a", Rect{100, 100, 300, 200})
		actions := []string{"left-half", "left-half", "right-half"}
		backend := windowBackend(a, 3, display)
		s := newFakeSession(backend, false)
		s.subsequentExecutionMode = SubsequentResize
		s.cooperativeCornerResize = coop
		t.Cleanup(s.Close)
		var frames []Rect
		for _, action := range actions {
			mustPerform(t, s, action)
			frames = append(frames, a.frame)
		}
		return frames, s
	}

	frames, s := run(t, false)
	want := []Rect{{0, 0, 500, 800}, {0, 0, 666, 800}, {500, 0, 500, 800}}
	for i := range want {
		if frames[i] != want[i] {
			require.FailNowf(t, "test failure", "cooperative off frame %d = %+v; want %+v", i, frames[i], want[i])
		}
	}
	if s.sideRatios != nil && len(s.sideRatios.ratiosByScreen) != 0 {
		require.FailNowf(t, "test failure", "cooperative off learned ratios: %+v", s.sideRatios.ratiosByScreen)
	}

	frames, s = run(t, true)
	want[2] = Rect{666, 0, 334, 800}
	for i := range want {
		if frames[i] != want[i] {
			require.FailNowf(t, "test failure", "cooperative on frame %d = %+v; want %+v", i, frames[i], want[i])
		}
	}
	require.False(t, s.sideRatios == nil || len(s.sideRatios.ratiosByScreen) == 0, "cooperative on learned no ratios")
}
