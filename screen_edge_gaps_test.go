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
	got := applyScreenEdgeGaps(displays, 0, screenEdgeGaps{MainScreenOnly: true})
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

func TestScreenEdgeGapsFromSettingsProjection(t *testing.T) {
	s := DefaultSettings()
	if !screenEdgeGapsFromSettings(s).isZero() {
		t.Fatal("default settings produced non-zero gaps")
	}
	s = gapTestSettings()
	s.ScreenEdgeGapsOnMainScreenOnly = true
	want := screenEdgeGaps{Top: 10, Bottom: 20, Left: 30, Right: 40, MainScreenOnly: true}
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
	if !screenEdgeGapsFromSettings(s).isZero() || s.ScreenEdgeGapsOnMainScreenOnly {
		t.Fatalf("omitted gap keys decoded to %+v", s)
	}
}

func TestDecodeScreenEdgeGapsValues(t *testing.T) {
	s, err := DecodeSettings(strings.NewReader(`{"version":1,"screenEdgeGapTop":-5.5,"screenEdgeGapBottom":0.25,"screenEdgeGapLeft":12,"screenEdgeGapRight":0,"screenEdgeGapsOnMainScreenOnly":true}`))
	if err != nil {
		t.Fatal(err)
	}
	want := screenEdgeGaps{Top: -5.5, Bottom: 0.25, Left: 12, Right: 0, MainScreenOnly: true}
	if got := screenEdgeGapsFromSettings(s); got != want {
		t.Fatalf("decoded gaps = %+v; want %+v", got, want)
	}
}

func TestDecodeScreenEdgeGapsRejectsInvalidValues(t *testing.T) {
	for _, key := range []string{"screenEdgeGapTop", "screenEdgeGapBottom", "screenEdgeGapLeft", "screenEdgeGapRight"} {
		for _, value := range []string{`1e400`, `null`, `"10"`, `true`} {
			input := `{"version":1,"` + key + `":` + value + `}`
			_, err := DecodeSettings(strings.NewReader(input))
			if err == nil || !strings.Contains(err.Error(), key) {
				t.Fatalf("DecodeSettings(%s) error = %v; want error naming %s", input, err, key)
			}
		}
	}
	for _, input := range []string{`{"version":1,"screenEdgeGapsOnMainScreenOnly":null}`, `{"version":1,"screenEdgeGapsOnMainScreenOnly":"yes"}`, `{"version":1,"screenEdgeGapsOnMainScreenOnly":1}`} {
		_, err := DecodeSettings(strings.NewReader(input))
		if err == nil || !strings.Contains(err.Error(), "screenEdgeGapsOnMainScreenOnly") {
			t.Fatalf("DecodeSettings(%s) error = %v; want error naming screenEdgeGapsOnMainScreenOnly", input, err)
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
