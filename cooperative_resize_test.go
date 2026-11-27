package main

import (
	"bytes"
	"strings"
	"testing"
)

// coopFractions is the default cycle in cycle order: 1/2, 2/3, 1/3.
var coopFractions = cycleSizeFractions(defaultCycleSizeBits)

// coopIdentityGap leaves a cycle frame unchanged, as a session with no gaps does.
func coopIdentityGap(r Rect) Rect { return r }

func TestCooperativeCycleSettingDecodeAndEncode(t *testing.T) {
	if DefaultSettings().CooperativeCornerResize {
		t.Fatal("DefaultSettings cooperativeCornerResize = true; want false")
	}
	got, err := DecodeSettings(strings.NewReader(`{"version":1,"cooperativeCornerResize":true}`))
	if err != nil {
		t.Fatal(err)
	}
	if !got.CooperativeCornerResize {
		t.Fatal("cooperativeCornerResize = false; want true")
	}
	got, err = DecodeSettings(strings.NewReader(`{"version":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.CooperativeCornerResize {
		t.Fatal("omitted cooperativeCornerResize = true; want false")
	}
	if _, err := DecodeSettings(strings.NewReader(`{"cooperativeCornerResize":true}`)); err == nil {
		t.Fatal("legacy cooperativeCornerResize succeeded; want legacy rejection")
	}
	for _, input := range []string{`{"version":1,"cooperativeCornerResize":null}`, `{"version":1,"cooperativeCornerResize":"yes"}`, `{"version":1,"cooperativeCornerResize":1}`} {
		_, err := DecodeSettings(strings.NewReader(input))
		if err == nil || !strings.Contains(err.Error(), "cooperativeCornerResize") {
			t.Fatalf("DecodeSettings(%s) error = %v; want error mentioning cooperativeCornerResize", input, err)
		}
	}
	custom := DefaultSettings()
	custom.CooperativeCornerResize = true
	data, err := EncodeSettings(custom)
	if err != nil {
		t.Fatal(err)
	}
	got, err = DecodeSettings(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if !got.CooperativeCornerResize {
		t.Fatal("custom round trip cooperativeCornerResize = false; want true")
	}
}

func TestCooperativeCycleRectImportAndExport(t *testing.T) {
	settings, _ := importRectangleString(t, rectangleExport("", `"cooperativeCornerResize":{"bool":true}`))
	if !settings.CooperativeCornerResize {
		t.Fatal("Rectangle cooperativeCornerResize did not import as true")
	}
	if rectangleExportFields(settings)["cooperativeCornerResize"] != true {
		t.Fatal("export does not carry cooperativeCornerResize")
	}
}

// A window manually resized to the 2/3 corner frame advances to the next size
// after 2/3, where the stored index alone would have stepped to 2/3 again.
func TestCooperativeCycleAdvancesFromManualTwoThirdsFrame(t *testing.T) {
	bounds := Rect{0, 0, 900, 600}
	sizeRect := func(f float64) Rect {
		return cornerCycleTarget(Rect{}, bounds, "top-left", f, cornerCycleExpansionHorizontal, defaultSideSplit)
	}
	manual := sizeRect(2.0 / 3)
	if manual != (Rect{0, 0, 600, 300}) {
		t.Fatalf("2/3 corner frame = %+v; want {0 0 600 300}", manual)
	}
	match := cycleFrameMatch{action: "top-left", axis: cornerCycleExpansionHorizontal, gapped: coopIdentityGap}

	fraction, next := cooperativeCycleStep(manual, coopFractions, 0, false, sizeRect, match)
	if fraction != 1.0/3 || next != 2 {
		t.Fatalf("cooperative step from manual 2/3 = (%v, %d); want (1/3, 2)", fraction, next)
	}

	s := &actionSession{cooperativeCornerResize: true, cornerCycleExpansionAxis: cornerCycleExpansionHorizontal}
	fraction, next, ok := s.repeatCycleStep(manual, Rect{0, 0, 1600, 900}, coopFractions, 0, false, "top-left", sizeRect, coopIdentityGap)
	if !ok || fraction != 1.0/3 || next != 2 {
		t.Fatalf("session repeatCycleStep on = (%v, %d, %v); want (1/3, 2, true)", fraction, next, ok)
	}

	off := &actionSession{cornerCycleExpansionAxis: cornerCycleExpansionHorizontal}
	fraction, next, ok = off.repeatCycleStep(manual, Rect{0, 0, 1600, 900}, coopFractions, 0, false, "top-left", sizeRect, coopIdentityGap)
	if !ok || fraction != 2.0/3 || next != 1 {
		t.Fatalf("repeatCycleStep off = (%v, %d, %v); want the stored-index step (2/3, 1, true)", fraction, next, ok)
	}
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
		fraction, next := cooperativeCycleStep(tc.current, coopFractions, 0, false, sizeRect, match(tc.gapSize))
		if fraction != tc.fraction || next != tc.next {
			t.Errorf("%s: got (%v, %d); want (%v, %d)", tc.name, fraction, next, tc.fraction, tc.next)
		}
	}
}

func TestCooperativeCycleNonCornerMatchesOnlyExactFrames(t *testing.T) {
	bounds := Rect{0, 0, 900, 600}
	sizeRect := func(f float64) Rect { return centerHalfCycleRect(bounds, f) }
	exact := sizeRect(2.0 / 3)
	if exact != (Rect{150, 0, 600, 600}) {
		t.Fatalf("center 2/3 = %+v; want {150 0 600 600}", exact)
	}
	match := cycleFrameMatch{action: "center-half", gapped: coopIdentityGap}

	if fraction, next := cooperativeCycleStep(exact, coopFractions, 0, false, sizeRect, match); fraction != 1.0/3 || next != 2 {
		t.Fatalf("exact center 2/3 = (%v, %d); want (1/3, 2)", fraction, next)
	}
	off := Rect{151, 0, 600, 600}
	if fraction, next := cooperativeCycleStep(off, coopFractions, 0, false, sizeRect, match); fraction != 2.0/3 || next != 1 {
		t.Fatalf("off-by-one center frame = (%v, %d); want stored-index fallback (2/3, 1)", fraction, next)
	}
}

func TestCooperativeCycleHalfSkipsSizeTheWindowAlreadyHas(t *testing.T) {
	bounds := Rect{0, 0, 900, 600}
	sizeRect := func(f float64) Rect { return halfCycleRect(Rect{}, bounds, "left-half", f, defaultSideSplit) }
	current := sizeRect(2.0 / 3)

	fraction, next := cooperativeCycleStep(current, coopFractions, 0, true, sizeRect, cycleFrameMatch{})
	if fraction != 1.0/3 || next != 2 {
		t.Fatalf("half past a window already at 2/3 = (%v, %d); want (1/3, 2)", fraction, next)
	}
	// Every size equal to the current frame falls back to the 1/2 base.
	fraction, next = cooperativeCycleStep(sizeRect(.5), []float64{.5}, 0, true, sizeRect, cycleFrameMatch{})
	if fraction != .5 || next != 0 {
		t.Fatalf("all sizes equal = (%v, %d); want the 1/2 base (.5, 0)", fraction, next)
	}
}

func TestCooperativeCycleEmptySizesAndInvalidIndex(t *testing.T) {
	sizeRect := func(f float64) Rect { return Rect{} }
	if fraction, next := cooperativeCycleStep(Rect{}, nil, 0, true, sizeRect, cycleFrameMatch{}); fraction != .5 || next != -1 {
		t.Fatalf("empty sizes = (%v, %d); want (.5, -1)", fraction, next)
	}
	for _, tc := range []struct{ last, n, want int }{{-1, 3, 0}, {3, 3, 0}, {0, 3, 1}, {2, 3, 0}, {1, 1, 0}} {
		if got := cycleNextIndex(tc.last, tc.n); got != tc.want {
			t.Errorf("cycleNextIndex(%d, %d) = %d; want %d", tc.last, tc.n, got, tc.want)
		}
	}
}

func TestActiveSideSplitRecordsPerDisplay(t *testing.T) {
	cfg := splitPercents{horizontal: 50, vertical: 50}
	store := newActiveSideSplitRatios(cfg)
	a := Rect{0, 0, 1000, 800}
	b := Rect{1000, 0, 1000, 800}

	store.recordSideAction("left-half", Rect{0, 0, 600, 800}, a, cfg)
	if got := store.horizontalRatio(a, cfg); got != .6 {
		t.Fatalf("display A learned horizontal = %v; want .6", got)
	}
	if got := store.horizontalRatio(b, cfg); got != .5 {
		t.Fatalf("display B horizontal = %v; want the configured .5", got)
	}

	store.recordSideAction("bottom-half", Rect{0, 500, 1000, 300}, a, cfg)
	if got := store.verticalRatio(a, cfg); got != 1-300.0/800 {
		t.Fatalf("display A bottom-half learned vertical = %v; want %v", got, 1-300.0/800)
	}
	if got := store.verticalRatio(b, cfg); got != .5 {
		t.Fatalf("display B vertical = %v; want the configured .5", got)
	}

	store.recordSideAction("right-half", Rect{400, 0, 600, 800}, b, cfg)
	if got := store.horizontalRatio(b, cfg); got != 1-600.0/1000 {
		t.Fatalf("display B right-half learned horizontal = %v; want %v", got, 1-600.0/1000)
	}
	if got := store.horizontalRatio(a, cfg); got != .6 {
		t.Fatalf("display A horizontal changed to %v after recording on B", got)
	}

	// Other actions learn nothing.
	store.recordSideAction("maximize", Rect{0, 0, 100, 100}, a, cfg)
	if got := store.horizontalRatio(a, cfg); got != .6 {
		t.Fatalf("maximize changed display A horizontal to %v", got)
	}
}

func TestActiveSideSplitResetsWhenConfiguredRatioChanges(t *testing.T) {
	cfg := splitPercents{horizontal: 50, vertical: 50}
	store := newActiveSideSplitRatios(cfg)
	a := Rect{0, 0, 1000, 800}
	store.recordSideAction("left-half", Rect{0, 0, 300, 800}, a, cfg)
	store.recordSideAction("top-half", Rect{0, 0, 1000, 200}, a, cfg)

	// A changed tolerance-sized difference does not reset.
	if got := store.horizontalRatio(a, splitPercents{horizontal: 50.0005, vertical: 50}); got != .3 {
		t.Fatalf("sub-tolerance change horizontal = %v; want the learned .3", got)
	}
	changed := splitPercents{horizontal: 60, vertical: 50}
	if got := store.horizontalRatio(a, changed); got != .6 {
		t.Fatalf("after configured horizontal change = %v; want the configured .6", got)
	}
	if got := store.verticalRatio(a, changed); got != .25 {
		t.Fatalf("unchanged vertical after horizontal change = %v; want the learned .25", got)
	}
}

func TestSessionSplitForUsesLearnedRatioOnlyWhenCooperative(t *testing.T) {
	a := Rect{0, 0, 1000, 800}
	b := Rect{1000, 0, 1000, 800}

	off := newActionSession(splitSettings(50, 50))
	off.sideRatioStore().recordSideAction("left-half", Rect{0, 0, 600, 800}, a, off.configuredSplitPercents())
	if got := off.splitFor(a); got != (sideSplit{horizontal: .5, vertical: .5}) {
		t.Fatalf("cooperative off splitFor = %+v; want the configured split", got)
	}

	on := newActionSession(splitSettings(50, 50))
	on.cooperativeCornerResize = true
	on.sideRatioStore().recordSideAction("left-half", Rect{0, 0, 600, 800}, a, on.configuredSplitPercents())
	if got := on.splitFor(a); got.horizontal != .6 || got.vertical != .5 {
		t.Fatalf("cooperative on splitFor(A) = %+v; want horizontal .6, vertical .5", got)
	}
	if got := on.splitFor(b); got.horizontal != .5 {
		t.Fatalf("cooperative on splitFor(B) = %+v; want the configured .5", got)
	}
}

func TestSessionLearnedRatiosSurviveUpdateSettings(t *testing.T) {
	a := Rect{0, 0, 1000, 800}
	on := splitSettings(50, 50)
	on.CooperativeCornerResize = true
	s := newActionSession(on)
	s.sideRatioStore().recordSideAction("left-half", Rect{0, 0, 300, 800}, a, s.configuredSplitPercents())

	s.UpdateSettings(on)
	if got := s.splitFor(a).horizontal; got != .3 {
		t.Fatalf("learned ratio after unchanged UpdateSettings = %v; want .3", got)
	}

	changed := splitSettings(60, 50)
	changed.CooperativeCornerResize = true
	s.UpdateSettings(changed)
	if got := s.splitFor(a).horizontal; got != .6 {
		t.Fatalf("learned ratio after configured change = %v; want the configured .6", got)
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
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a"}, displayList: display}
		s := newFakeSession(backend, false)
		s.subsequentExecutionMode = SubsequentResize
		s.cooperativeCornerResize = coop
		t.Cleanup(s.Close)
		var frames []Rect
		for _, action := range actions {
			if err := s.Perform(action); err != nil {
				t.Fatal(err)
			}
			frames = append(frames, a.frame)
		}
		return frames, s
	}

	frames, s := run(t, false)
	want := []Rect{{0, 0, 500, 800}, {0, 0, 666, 800}, {500, 0, 500, 800}}
	for i := range want {
		if frames[i] != want[i] {
			t.Fatalf("cooperative off frame %d = %+v; want %+v", i, frames[i], want[i])
		}
	}
	if s.sideRatios != nil && len(s.sideRatios.ratiosByScreen) != 0 {
		t.Fatalf("cooperative off learned ratios: %+v", s.sideRatios.ratiosByScreen)
	}

	frames, s = run(t, true)
	want[2] = Rect{666, 0, 334, 800}
	for i := range want {
		if frames[i] != want[i] {
			t.Fatalf("cooperative on frame %d = %+v; want %+v", i, frames[i], want[i])
		}
	}
	if s.sideRatios == nil || len(s.sideRatios.ratiosByScreen) == 0 {
		t.Fatal("cooperative on learned no ratios")
	}
}
