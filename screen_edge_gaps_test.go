package main

import (
	"math"
	"strings"
	"testing"
)

// gapTestSettings insets the 1000x800 singleDisplay by top 10, bottom 20,
// left 30 and right 40, leaving the usable frame at {30, 10, 930, 770}.
func gapTestSettings() SettingsSnapshot {
	s := DefaultSettings()
	s.ScreenEdgeGapTop, s.ScreenEdgeGapBottom, s.ScreenEdgeGapLeft, s.ScreenEdgeGapRight = 10, 20, 30, 40
	return s
}

var gapInset = Rect{30, 10, 930, 770}

func TestApplyScreenEdgeGapsZeroReturnsSameSlice(t *testing.T) {
	displays := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}}
	got := applyScreenEdgeGaps(displays, 0, screenEdgeGaps{TopNotch: -1, MainScreenOnly: true})
	if len(got) != 1 || &got[0] != &displays[0] {
		t.Fatal("zero gaps did not return the input slice")
	}
	if got[0].Visible != (Rect{0, 0, 1000, 800}) {
		t.Fatalf("zero gaps changed Visible to %+v", got[0].Visible)
	}
}

func TestApplyScreenEdgeGapsEachEdgeAndAllTogether(t *testing.T) {
	origin := Display{Frame: Rect{1000, -200, 1000, 800}, Visible: Rect{1000, -180, 1000, 760}}
	for _, tc := range []struct {
		name string
		g    screenEdgeGaps
		want Rect
	}{
		{"top", screenEdgeGaps{Top: 15}, Rect{1000, -165, 1000, 745}},
		{"bottom", screenEdgeGaps{Bottom: 25}, Rect{1000, -180, 1000, 735}},
		{"left", screenEdgeGaps{Left: 35}, Rect{1035, -180, 965, 760}},
		{"right", screenEdgeGaps{Right: 45}, Rect{1000, -180, 955, 760}},
		{"all", screenEdgeGaps{Top: 10, Bottom: 20, Left: 30, Right: 40}, Rect{1030, -170, 930, 730}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := applyScreenEdgeGaps([]Display{origin}, 0, tc.g)
			if got[0].Visible != tc.want {
				t.Fatalf("Visible = %+v; want %+v", got[0].Visible, tc.want)
			}
		})
	}
}

func TestApplyScreenEdgeGapsNegativeExtendsUsableFrame(t *testing.T) {
	displays := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}}
	got := applyScreenEdgeGaps(displays, 0, screenEdgeGaps{Top: -5, Bottom: -5.5, Left: -10, Right: -2.25})
	want := Rect{-10, -5, 1012.25, 810.5}
	if got[0].Visible != want {
		t.Fatalf("Visible = %+v; want %+v", got[0].Visible, want)
	}
}

func TestApplyScreenEdgeGapsLeavesFrameAndInputUntouched(t *testing.T) {
	frame := Rect{0, 0, 1000, 800}
	visible := Rect{0, 25, 1000, 775}
	displays := []Display{{Frame: frame, Visible: visible}}
	got := applyScreenEdgeGaps(displays, 0, screenEdgeGaps{Top: 10, Bottom: 20, Left: 30, Right: 40})
	if got[0].Frame != frame {
		t.Fatalf("Frame = %+v; want unchanged %+v", got[0].Frame, frame)
	}
	if got[0].Visible != (Rect{30, 35, 930, 745}) {
		t.Fatalf("Visible = %+v", got[0].Visible)
	}
	if displays[0].Visible != visible {
		t.Fatalf("input slice mutated: %+v", displays[0].Visible)
	}
	if &got[0] == &displays[0] {
		t.Fatal("non-zero gaps returned the input backing array")
	}
}

func TestApplyScreenEdgeGapsMainScreenOnly(t *testing.T) {
	displays := []Display{
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
	}
	g := screenEdgeGaps{Top: 10, Bottom: 20, Left: 30, Right: 40, MainScreenOnly: true}
	for _, tc := range []struct {
		primary int
		want    [2]Rect
	}{
		{0, [2]Rect{{30, 10, 930, 770}, {1000, 0, 1000, 800}}},
		{1, [2]Rect{{0, 0, 1000, 800}, {1030, 10, 930, 770}}},
	} {
		got := applyScreenEdgeGaps(displays, tc.primary, g)
		if got[0].Visible != tc.want[0] || got[1].Visible != tc.want[1] {
			t.Fatalf("primary %d: Visible = %+v, %+v; want %+v", tc.primary, got[0].Visible, got[1].Visible, tc.want)
		}
	}
	all := applyScreenEdgeGaps(displays, 0, screenEdgeGaps{Top: 10, Bottom: 20, Left: 30, Right: 40})
	if all[1].Visible != (Rect{1030, 10, 930, 770}) {
		t.Fatalf("without main-only the secondary Visible = %+v", all[1].Visible)
	}
}

func TestApplyScreenEdgeGapsGuardLeavesTinyDisplayUnadjusted(t *testing.T) {
	displays := []Display{
		{Frame: Rect{0, 0, 10, 10}, Visible: Rect{0, 0, 10, 10}},
		{Frame: Rect{100, 0, 1000, 800}, Visible: Rect{100, 0, 1000, 800}},
	}
	// Width 10 - 5 - 5 = 0 on the first display: below 1 point, so unadjusted.
	// The second display keeps a 980-point width and is adjusted.
	g := screenEdgeGaps{Left: 5, Right: 5, Top: 1, Bottom: 1}
	got := applyScreenEdgeGaps(displays, 0, g)
	if got[0].Visible != (Rect{0, 0, 10, 10}) {
		t.Fatalf("guarded display Visible = %+v; want unadjusted", got[0].Visible)
	}
	if got[1].Visible != (Rect{105, 1, 990, 798}) {
		t.Fatalf("second display Visible = %+v", got[1].Visible)
	}
	height := applyScreenEdgeGaps([]Display{{Frame: Rect{0, 0, 800, 10}, Visible: Rect{0, 0, 800, 10}}}, 0, screenEdgeGaps{Top: 5, Bottom: 5})
	if height[0].Visible != (Rect{0, 0, 800, 10}) {
		t.Fatalf("height-guarded Visible = %+v; want unadjusted", height[0].Visible)
	}
}

// withoutStage clears the Stage Manager reservation, which the default stageSize
// sets, so a test can check the other gaps alone.
func withoutStage(g screenEdgeGaps) screenEdgeGaps {
	g.Stage = stageReservation{}
	return g
}

func TestScreenEdgeGapsFromSettingsProjection(t *testing.T) {
	s := DefaultSettings()
	if !withoutStage(screenEdgeGapsFromSettings(s)).isZero() {
		t.Fatal("default settings produced non-zero gaps apart from the Stage Manager reservation")
	}
	s = gapTestSettings()
	s.ScreenEdgeGapsOnMainScreenOnly = true
	want := screenEdgeGaps{Top: 10, Bottom: 20, Left: 30, Right: 40, TopNotch: -1, MainScreenOnly: true, Stage: stageReservation{Size: defaultStageSize}}
	if got := screenEdgeGapsFromSettings(s); got != want {
		t.Fatalf("projection = %+v; want %+v", got, want)
	}
}

// gapListenerSession builds a listener session with the given settings and a
// single window at frame. The window's ids are all "w".
func gapListenerSession(settings SettingsSnapshot, displayList []Display, primary int, frame Rect) (*actionSession, *fakeWindowState, *fakeHistoryBackend) {
	w := fakeState("w", frame)
	next := make([]string, 16)
	for i := range next {
		next[i] = "w"
	}
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": w}, next: next, displayList: displayList, primary: primary}
	s := newActionSession(settings)
	s.open, s.displays = b.open, b.displays
	return s, w, b
}

func TestScreenEdgeGapsListenerPlacementsUseInsetFrame(t *testing.T) {
	display := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}}
	for _, tc := range []struct {
		action string
		want   Rect
	}{
		{"left-half", Rect{30, 10, 465, 770}},
		{"maximize", gapInset},
		{"top-left-sixth", Rect{30, 10, 310, 385}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			s, w, _ := gapListenerSession(gapTestSettings(), display, 0, Rect{100, 100, 200, 200})
			defer s.Close()
			if err := s.Perform(tc.action); err != nil {
				t.Fatal(err)
			}
			if w.frame != tc.want {
				t.Fatalf("%s = %+v; want %+v", tc.action, w.frame, tc.want)
			}
		})
	}
}

func TestScreenEdgeGapsMainScreenOnlyLeavesSecondaryPlacements(t *testing.T) {
	displays := []Display{
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
	}
	settings := gapTestSettings()
	settings.ScreenEdgeGapsOnMainScreenOnly = true
	s, w, _ := gapListenerSession(settings, displays, 0, Rect{1100, 100, 200, 200})
	defer s.Close()
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{1000, 0, 500, 800}); w.frame != want {
		t.Fatalf("secondary left-half = %+v; want unchanged %+v", w.frame, want)
	}
	if err := s.Perform("top-left-sixth"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{1000, 0, 333, 400}); w.frame != want {
		t.Fatalf("secondary top-left-sixth = %+v; want unchanged %+v", w.frame, want)
	}
}

func TestScreenEdgeGapsNextDisplayTransfersBetweenInsetFrames(t *testing.T) {
	displays := []Display{
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
	}
	s, w, _ := gapListenerSession(gapTestSettings(), displays, 0, Rect{100, 100, 200, 200})
	defer s.Close()
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if w.frame != (Rect{30, 10, 465, 770}) {
		t.Fatalf("left-half = %+v", w.frame)
	}
	if err := s.Perform("next-display"); err != nil {
		t.Fatal(err)
	}
	inside := Rect{1030, 10, 930, 770}
	if w.frame.X < inside.X || w.frame.Y < inside.Y || w.frame.X+w.frame.Width > inside.X+inside.Width || w.frame.Y+w.frame.Height > inside.Y+inside.Height {
		t.Fatalf("next-display = %+v; want inside destination inset %+v", w.frame, inside)
	}
	if w.frame.Y != 10 || w.frame.Height != 770 {
		t.Fatalf("next-display vertical extent = %+v; want the inset 10..780", w.frame)
	}
}

func TestScreenEdgeGapsSettingsReloadChangesSubsequentPlacements(t *testing.T) {
	display := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}}
	s, w, _ := gapListenerSession(DefaultSettings(), display, 0, Rect{100, 100, 200, 200})
	defer s.Close()
	if err := s.Perform("maximize"); err != nil {
		t.Fatal(err)
	}
	if w.frame != (Rect{0, 0, 1000, 800}) {
		t.Fatalf("default maximize = %+v", w.frame)
	}
	s.UpdateSettings(gapTestSettings())
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if w.frame != (Rect{30, 10, 465, 770}) {
		t.Fatalf("reloaded left-half = %+v; want inset placement", w.frame)
	}
	s.UpdateSettings(DefaultSettings())
	if err := s.Perform("maximize"); err != nil {
		t.Fatal(err)
	}
	if w.frame != (Rect{0, 0, 1000, 800}) {
		t.Fatalf("maximize after reload to defaults = %+v", w.frame)
	}
}

func TestScreenEdgeGapsOneShotPlacesWithinInset(t *testing.T) {
	display := singleDisplay
	state := fakeState("w", Rect{100, 100, 200, 200})
	window := &fakeWindow{state: state, snapshot: state.frame}
	if err := performOneShotAction("left-half", gapTestSettings(), func() (historyWindow, error) { return window, nil }, func() ([]Display, int, error) {
		return display, 0, nil
	}); err != nil {
		t.Fatal(err)
	}
	if state.frame != (Rect{30, 10, 465, 770}) {
		t.Fatalf("configured one-shot left-half = %+v", state.frame)
	}

	state = fakeState("w", Rect{100, 100, 200, 200})
	window = &fakeWindow{state: state, snapshot: state.frame}
	if err := performOneShotAction("left-half", DefaultSettings(), func() (historyWindow, error) { return window, nil }, func() ([]Display, int, error) {
		return display, 0, nil
	}); err != nil {
		t.Fatal(err)
	}
	if state.frame != (Rect{0, 0, 500, 800}) {
		t.Fatalf("default one-shot left-half = %+v; want unchanged", state.frame)
	}
}

func TestScreenEdgeGapsMultiWindowUsesInsetBounds(t *testing.T) {
	display := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}}
	states, windows := cascadeTestWindows()
	focus := &fakeWindow{state: states[0], snapshot: states[0].frame, applicationWindows: windows}
	err := performActiveAppMultiWindow("tile-active-app", nil, defaultCascadeDelta, gapTestSettingsGaps(), func() (historyWindow, error) { return focus, nil }, func() ([]Display, int, error) {
		return display, 0, nil
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i, st := range states {
		if len(st.applied) == 0 {
			t.Fatalf("window %d was not tiled", i)
		}
		got := st.applied[len(st.applied)-1]
		if got.X < gapInset.X || got.Y < gapInset.Y || got.X+got.Width > gapInset.X+gapInset.Width || got.Y+got.Height > gapInset.Y+gapInset.Height {
			t.Fatalf("window %d tiled to %+v; want inside inset %+v", i, got, gapInset)
		}
	}
}

func gapTestSettingsGaps() screenEdgeGaps {
	return screenEdgeGapsFromSettings(gapTestSettings())
}

func TestScreenEdgeGapsCascadeListenerPathReceivesGaps(t *testing.T) {
	settings := gapTestSettings()
	s := newActionSession(settings)
	var got screenEdgeGaps
	s.activeAppArrangement = func(_ string, _ []string, _ float64, gaps screenEdgeGaps) error { got = gaps; return nil }
	if err := s.Perform("cascade-active-app"); err != nil {
		t.Fatal(err)
	}
	if got != gapTestSettingsGaps() {
		t.Fatalf("multi-window gaps = %+v; want %+v", got, gapTestSettingsGaps())
	}
}

func TestDecodeScreenEdgeGapsDefaults(t *testing.T) {
	s, err := DecodeSettings(strings.NewReader(`{"version":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if !withoutStage(screenEdgeGapsFromSettings(s)).isZero() || s.ScreenEdgeGapsOnMainScreenOnly {
		t.Fatalf("omitted gap keys decoded to %+v", s)
	}
}

func TestDecodeScreenEdgeGapsValues(t *testing.T) {
	s, err := DecodeSettings(strings.NewReader(`{"version":1,"screenEdgeGapTop":-5.5,"screenEdgeGapBottom":0.25,"screenEdgeGapLeft":12,"screenEdgeGapRight":0,"screenEdgeGapsOnMainScreenOnly":true}`))
	if err != nil {
		t.Fatal(err)
	}
	want := screenEdgeGaps{Top: -5.5, Bottom: 0.25, Left: 12, Right: 0, TopNotch: -1, MainScreenOnly: true, Stage: stageReservation{Size: defaultStageSize}}
	if got := screenEdgeGapsFromSettings(s); got != want {
		t.Fatalf("decoded gaps = %+v; want %+v", got, want)
	}
}

func TestDecodeScreenEdgeGapsRejectsInvalidValues(t *testing.T) {
	for _, key := range []string{"screenEdgeGapTop", "screenEdgeGapBottom", "screenEdgeGapLeft", "screenEdgeGapRight", "screenEdgeGapTopNotch"} {
		for _, value := range []string{`1e400`, `null`, `"10"`, `true`} {
			input := `{"version":1,"` + key + `":` + value + `}`
			_, err := DecodeSettings(strings.NewReader(input))
			if err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("DecodeSettings(%s) error = %v; want error naming %s", input, err, key)
			}
		}
	}
	for _, key := range []string{"screenEdgeGapsOnMainScreenOnly", "ignoreMenuBar"} {
		for _, value := range []string{`null`, `"yes"`, `1`} {
			input := `{"version":1,"` + key + `":` + value + `}`
			_, err := DecodeSettings(strings.NewReader(input))
			if err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("DecodeSettings(%s) error = %v; want error naming %s", input, err, key)
			}
		}
	}
}

func TestValidateScreenEdgeGapsRejectsNonFiniteNamingKey(t *testing.T) {
	for _, tc := range []struct {
		field string
		set   func(*SettingsSnapshot, float64)
	}{
		{"screenEdgeGapTop", func(s *SettingsSnapshot, v float64) { s.ScreenEdgeGapTop = v }},
		{"screenEdgeGapBottom", func(s *SettingsSnapshot, v float64) { s.ScreenEdgeGapBottom = v }},
		{"screenEdgeGapLeft", func(s *SettingsSnapshot, v float64) { s.ScreenEdgeGapLeft = v }},
		{"screenEdgeGapRight", func(s *SettingsSnapshot, v float64) { s.ScreenEdgeGapRight = v }},
		{"screenEdgeGapTopNotch", func(s *SettingsSnapshot, v float64) { s.ScreenEdgeGapTopNotch = v }},
	} {
		for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
			s := DefaultSettings()
			tc.set(&s, v)
			if _, err := validateSettings(s); err == nil || !strings.Contains(err.Error(), tc.field) {
				t.Fatalf("validateSettings(%s=%v) error = %v; want error naming %s", tc.field, v, err, tc.field)
			}
		}
	}
	s := DefaultSettings()
	s.ScreenEdgeGapTop = -40
	if _, err := validateSettings(s); err != nil {
		t.Fatalf("negative screenEdgeGapTop rejected: %v", err)
	}
}

func TestScreenEdgeGapsLegacyDocumentRejected(t *testing.T) {
	if _, err := DecodeSettings(strings.NewReader(`{"screenEdgeGapTop":10}`)); err == nil {
		t.Fatal("legacy document with screenEdgeGapTop succeeded; want rejection")
	}
	if _, err := DecodeSettings(strings.NewReader(`{"screenEdgeGapsOnMainScreenOnly":true}`)); err == nil {
		t.Fatal("legacy document with screenEdgeGapsOnMainScreenOnly succeeded; want rejection")
	}
	if _, err := DecodeSettings(strings.NewReader(`{"screenEdgeGapTopNotch":10}`)); err == nil {
		t.Fatal("legacy document with screenEdgeGapTopNotch succeeded; want rejection")
	}
	if _, err := DecodeSettings(strings.NewReader(`{"ignoreMenuBar":true}`)); err == nil {
		t.Fatal("legacy document with ignoreMenuBar succeeded; want rejection")
	}
}

func TestScreenEdgeGapsEncodeRoundTrip(t *testing.T) {
	want := gapTestSettings()
	want.ScreenEdgeGapTop = -2.5
	want.ScreenEdgeGapsOnMainScreenOnly = true
	data := mustEncode(t, want)
	got, err := DecodeSettings(strings.NewReader(string(data)))
	if err != nil {
		t.Fatalf("decode encoded settings: %v\n%s", err, data)
	}
	if screenEdgeGapsFromSettings(got) != screenEdgeGapsFromSettings(want) {
		t.Fatalf("round trip gaps = %+v; want %+v\n%s", screenEdgeGapsFromSettings(got), screenEdgeGapsFromSettings(want), data)
	}
}

// notchedDisplay is a 1000x800 display whose top safe-area inset is 32 points,
// with the usable frame starting below a 37-point menu bar strip.
func notchedDisplay() Display {
	return Display{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 37, 1000, 763}, TopInset: 32}
}

func TestIgnoreMenuBarExtendsToTopWithoutNotch(t *testing.T) {
	displays := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 25, 1000, 775}}}
	got := applyScreenEdgeGaps(displays, 0, screenEdgeGaps{TopNotch: -1, IgnoreMenuBar: true})
	if want := (Rect{0, 0, 1000, 800}); got[0].Visible != want {
		t.Fatalf("Visible = %+v; want %+v", got[0].Visible, want)
	}
	if displays[0].Visible != (Rect{0, 25, 1000, 775}) {
		t.Fatalf("input slice mutated: %+v", displays[0].Visible)
	}
}

func TestIgnoreMenuBarStopsBelowNotch(t *testing.T) {
	got := applyScreenEdgeGaps([]Display{notchedDisplay()}, 0, screenEdgeGaps{TopNotch: -1, IgnoreMenuBar: true})
	if want := (Rect{0, 32, 1000, 768}); got[0].Visible != want {
		t.Fatalf("Visible = %+v; want %+v", got[0].Visible, want)
	}
}

func TestIgnoreMenuBarLeavesFrameThatAlreadyReachesLimit(t *testing.T) {
	full := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}}
	// Both frames already reach the limit, so the extension is a no-op.
	if got := applyScreenEdgeGaps(full, 0, screenEdgeGaps{TopNotch: -1, IgnoreMenuBar: true}); got[0].Visible != full[0].Visible {
		t.Fatalf("full-height Visible = %+v; want unchanged", got[0].Visible)
	}
	notch := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 32, 1000, 768}, TopInset: 32}}
	if got := applyScreenEdgeGaps(notch, 0, screenEdgeGaps{TopNotch: -1, IgnoreMenuBar: true}); got[0].Visible != notch[0].Visible {
		t.Fatalf("notch-limited Visible = %+v; want unchanged", got[0].Visible)
	}
}

func TestIgnoreMenuBarAppliesToSecondaryWithMainScreenOnly(t *testing.T) {
	displays := []Display{
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 25, 1000, 775}},
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 25, 1000, 775}},
	}
	g := screenEdgeGaps{TopNotch: -1, IgnoreMenuBar: true, MainScreenOnly: true}
	got := applyScreenEdgeGaps(displays, 0, g)
	if got[1].Visible != (Rect{1000, 0, 1000, 800}) {
		t.Fatalf("secondary Visible = %+v; want extended to the top", got[1].Visible)
	}
	if got[0].Visible != (Rect{0, 0, 1000, 800}) {
		t.Fatalf("primary Visible = %+v; want extended to the top", got[0].Visible)
	}
}

func TestIgnoreMenuBarRunsBeforeGaps(t *testing.T) {
	// The extension moves the top to Y=32 and the 5-point top gap then applies
	// from there, giving Y=37 and height 763.
	got := applyScreenEdgeGaps([]Display{notchedDisplay()}, 0, screenEdgeGaps{Top: 5, TopNotch: -1, IgnoreMenuBar: true})
	if want := (Rect{0, 37, 1000, 763}); got[0].Visible != want {
		t.Fatalf("Visible = %+v; want %+v", got[0].Visible, want)
	}
}

func TestIgnoreMenuBarKeptWhenGapGuardSkipsInset(t *testing.T) {
	// The extension makes the usable frame {0, 0, 100, 21}; a 25-point top gap
	// would leave 1 point less than nothing, so the gap is skipped but the
	// extension stays.
	display := []Display{{Frame: Rect{0, 0, 100, 100}, Visible: Rect{0, 20, 100, 1}}}
	got := applyScreenEdgeGaps(display, 0, screenEdgeGaps{Top: 25, TopNotch: -1, IgnoreMenuBar: true})
	if want := (Rect{0, 0, 100, 21}); got[0].Visible != want {
		t.Fatalf("Visible = %+v; want %+v", got[0].Visible, want)
	}
}

func TestNotchGapReplacesTopGapOnlyOnNotchedDisplays(t *testing.T) {
	displays := []Display{
		notchedDisplay(),
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 25, 1000, 775}},
	}
	got := applyScreenEdgeGaps(displays, 0, screenEdgeGaps{Top: 10, TopNotch: 50, MainScreenOnly: false})
	if want := (Rect{0, 87, 1000, 713}); got[0].Visible != want {
		t.Fatalf("notched Visible = %+v; want %+v", got[0].Visible, want)
	}
	if want := (Rect{1000, 35, 1000, 765}); got[1].Visible != want {
		t.Fatalf("plain Visible = %+v; want %+v", got[1].Visible, want)
	}
}

func TestNotchGapNegativeKeepsRegularTopGap(t *testing.T) {
	got := applyScreenEdgeGaps([]Display{notchedDisplay()}, 0, screenEdgeGaps{Top: 10, TopNotch: -1})
	if want := (Rect{0, 47, 1000, 753}); got[0].Visible != want {
		t.Fatalf("Visible = %+v; want regular top gap %+v", got[0].Visible, want)
	}
}

func TestNotchGapZeroMeansNoTopGapOnNotchedDisplay(t *testing.T) {
	displays := []Display{notchedDisplay(), {Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 25, 1000, 775}}}
	got := applyScreenEdgeGaps(displays, 0, screenEdgeGaps{Top: 10, TopNotch: 0})
	if want := (Rect{0, 37, 1000, 763}); got[0].Visible != want {
		t.Fatalf("notched Visible = %+v; want no top gap %+v", got[0].Visible, want)
	}
	if want := (Rect{1000, 35, 1000, 765}); got[1].Visible != want {
		t.Fatalf("plain Visible = %+v; want regular top gap %+v", got[1].Visible, want)
	}
}

func TestNotchGapMainScreenOnlySkipsSecondary(t *testing.T) {
	secondary := notchedDisplay()
	secondary.Frame.X, secondary.Visible.X = 1000, 1000
	displays := []Display{notchedDisplay(), secondary}
	got := applyScreenEdgeGaps(displays, 0, screenEdgeGaps{TopNotch: 50, MainScreenOnly: true})
	if want := (Rect{0, 87, 1000, 713}); got[0].Visible != want {
		t.Fatalf("primary Visible = %+v; want %+v", got[0].Visible, want)
	}
	if got[1].Visible != displays[1].Visible {
		t.Fatalf("secondary Visible = %+v; want unchanged %+v", got[1].Visible, displays[1].Visible)
	}
}

func TestIgnoreMenuBarAndNotchGapAreNotZero(t *testing.T) {
	if (screenEdgeGaps{TopNotch: -1, IgnoreMenuBar: true}).isZero() {
		t.Fatal("ignoreMenuBar alone reported zero gaps")
	}
	if (screenEdgeGaps{TopNotch: 0}).isZero() {
		t.Fatal("a notch gap of 0 reported zero gaps")
	}
	if !(screenEdgeGaps{TopNotch: -1}).isZero() {
		t.Fatal("unset notch gap with no other gap reported non-zero")
	}
}

func TestDecodeNotchAndMenuBarDefaults(t *testing.T) {
	s, err := DecodeSettings(strings.NewReader(`{"version":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if s.ScreenEdgeGapTopNotch != -1 || s.IgnoreMenuBar {
		t.Fatalf("omitted keys decoded to TopNotch=%v IgnoreMenuBar=%v; want -1 and false", s.ScreenEdgeGapTopNotch, s.IgnoreMenuBar)
	}
	if got := screenEdgeGapsFromSettings(s); got.TopNotch != -1 || got.IgnoreMenuBar {
		t.Fatalf("projection = %+v", got)
	}
}

func TestDecodeNotchAndMenuBarValues(t *testing.T) {
	for _, tc := range []struct {
		json  string
		notch float64
		menu  bool
	}{
		{`{"version":1,"screenEdgeGapTopNotch":0,"ignoreMenuBar":true}`, 0, true},
		{`{"version":1,"screenEdgeGapTopNotch":-3.5,"ignoreMenuBar":false}`, -3.5, false},
		{`{"version":1,"screenEdgeGapTopNotch":37.25}`, 37.25, false},
	} {
		s, err := DecodeSettings(strings.NewReader(tc.json))
		if err != nil {
			t.Fatalf("DecodeSettings(%s): %v", tc.json, err)
		}
		if s.ScreenEdgeGapTopNotch != tc.notch || s.IgnoreMenuBar != tc.menu {
			t.Fatalf("DecodeSettings(%s) = TopNotch %v IgnoreMenuBar %v; want %v %v", tc.json, s.ScreenEdgeGapTopNotch, s.IgnoreMenuBar, tc.notch, tc.menu)
		}
	}
}

func TestNotchAndMenuBarEncodeRoundTrip(t *testing.T) {
	want := DefaultSettings()
	want.ScreenEdgeGapTopNotch = 7
	want.IgnoreMenuBar = true
	data := mustEncode(t, want)
	got := decodeBytes(t, data)
	if got.ScreenEdgeGapTopNotch != 7 || !got.IgnoreMenuBar {
		t.Fatalf("round trip = TopNotch %v IgnoreMenuBar %v\n%s", got.ScreenEdgeGapTopNotch, got.IgnoreMenuBar, data)
	}
	defaults := decodeBytes(t, mustEncode(t, DefaultSettings()))
	if defaults.ScreenEdgeGapTopNotch != -1 || defaults.IgnoreMenuBar {
		t.Fatalf("default round trip = TopNotch %v IgnoreMenuBar %v", defaults.ScreenEdgeGapTopNotch, defaults.IgnoreMenuBar)
	}
}

func todoReservationGaps(display int, width float64, unit todoWidthUnit, side todoSide) screenEdgeGaps {
	return screenEdgeGaps{TopNotch: -1, Todo: todoReservation{Active: true, Display: display, Width: width, Unit: unit, Side: side}}
}

func TestTodoReservationNarrowsRightSide(t *testing.T) {
	displays := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}}
	got := applyScreenEdgeGaps(displays, 0, todoReservationGaps(0, 400, todoWidthPixels, todoSideRight))
	if got[0].Visible != (Rect{0, 0, 600, 800}) {
		t.Fatalf("Visible = %+v; want the left 600 points", got[0].Visible)
	}
	if got[0].Frame != displays[0].Frame {
		t.Fatalf("Frame changed to %+v", got[0].Frame)
	}
}

func TestTodoReservationNarrowsLeftSide(t *testing.T) {
	displays := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}}
	got := applyScreenEdgeGaps(displays, 0, todoReservationGaps(0, 400, todoWidthPixels, todoSideLeft))
	if got[0].Visible != (Rect{400, 0, 600, 800}) {
		t.Fatalf("Visible = %+v; want the right 600 points", got[0].Visible)
	}
}

func TestTodoReservationPercentAndFractionWidths(t *testing.T) {
	displays := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}}
	percent := applyScreenEdgeGaps(displays, 0, todoReservationGaps(0, 25, todoWidthPercent, todoSideRight))
	if percent[0].Visible.Width != 750 {
		t.Fatalf("25 percent reserved width = %v; want 750", percent[0].Visible.Width)
	}
	fraction := applyScreenEdgeGaps(displays, 0, todoReservationGaps(0, 0.2, todoWidthPixels, todoSideRight))
	if fraction[0].Visible.Width != 800 {
		t.Fatalf("0.2 fraction reserved width = %v; want 800", fraction[0].Visible.Width)
	}
}

func TestTodoReservationOnlyOnItsDisplay(t *testing.T) {
	displays := []Display{
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
	}
	got := applyScreenEdgeGaps(displays, 0, todoReservationGaps(1, 400, todoWidthPixels, todoSideRight))
	if got[0].Visible != displays[0].Visible {
		t.Fatalf("display 0 changed to %+v", got[0].Visible)
	}
	if got[1].Visible != (Rect{1000, 0, 600, 800}) {
		t.Fatalf("display 1 Visible = %+v", got[1].Visible)
	}
}

func TestTodoReservationRunsBeforeGapsOnSameDisplay(t *testing.T) {
	// The sidebar width is 10 percent of the usable width at its step. Reserving
	// first gives 100 of 1000 points; gaps first would give 93 of 930.
	displays := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}}
	g := todoReservationGaps(0, 10, todoWidthPercent, todoSideRight)
	g.Left, g.Right = 30, 40
	got := applyScreenEdgeGaps(displays, 0, g)
	if got[0].Visible != (Rect{30, 0, 830, 800}) {
		t.Fatalf("Visible = %+v; want {30 0 830 800}", got[0].Visible)
	}
}

func TestTodoReservationIgnoresMainScreenOnly(t *testing.T) {
	displays := []Display{
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
	}
	g := todoReservationGaps(1, 400, todoWidthPixels, todoSideRight)
	g.Left = 30
	g.MainScreenOnly = true
	got := applyScreenEdgeGaps(displays, 0, g)
	if got[1].Visible != (Rect{1000, 0, 600, 800}) {
		t.Fatalf("secondary display with MainScreenOnly = %+v; want the reservation alone", got[1].Visible)
	}
	if got[0].Visible != (Rect{30, 0, 970, 800}) {
		t.Fatalf("primary display = %+v; want the left gap alone", got[0].Visible)
	}
}

func TestTodoReservationInactiveAndNotZero(t *testing.T) {
	displays := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}}
	inactive := screenEdgeGaps{TopNotch: -1, Todo: todoReservation{Display: 0, Width: 400, Side: todoSideRight}}
	if got := applyScreenEdgeGaps(displays, 0, inactive); &got[0] != &displays[0] {
		t.Fatal("inactive reservation did not return the input slice")
	}
	active := todoReservationGaps(0, 400, todoWidthPixels, todoSideRight)
	if active.isZero() {
		t.Fatal("active reservation reported as zero")
	}
	if got := applyScreenEdgeGaps(displays, 0, active); &got[0] == &displays[0] {
		t.Fatal("active reservation returned the input backing array")
	}
}

func TestTodoReservationOutOfRangeDisplayIsIgnored(t *testing.T) {
	displays := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}}
	for _, index := range []int{-1, 1} {
		got := applyScreenEdgeGaps(displays, 0, todoReservationGaps(index, 400, todoWidthPixels, todoSideRight))
		if got[0].Visible != displays[0].Visible {
			t.Fatalf("display %d reservation changed display 0 to %+v", index, got[0].Visible)
		}
	}
}

// Upstream extends each screen past its menu bar before the combined union is
// taken, so every display sees the extended union, not a union re-extended
// against each display's own frame.
func TestIgnoreMenuBarExtendsBeforeCombining(t *testing.T) {
	ds := []Display{
		{Frame: Rect{0, 0, 100, 100}, Visible: Rect{0, 25, 100, 75}},
		{Frame: Rect{100, 0, 100, 100}, Visible: Rect{100, 25, 100, 75}},
	}
	out := applyScreenEdgeGaps(ds, 0, screenEdgeGaps{IgnoreMenuBar: true, CombinedDisplays: true})
	want := Rect{0, 0, 200, 100}
	for i, d := range out {
		if d.Visible != want {
			t.Errorf("display %d visible %+v, want %+v", i, d.Visible, want)
		}
	}
}
