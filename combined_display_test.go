package main

import (
	"strings"
	"testing"
)

// combinedSideBySide has A on the left with a menu bar strip on its top edge,
// and B on the right with its full height usable.
var combinedSideBySide = []Display{
	{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 25, 1000, 775}},
	{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
}

// combinedUnion is the union of combinedSideBySide's usable frames.
var combinedUnion = Rect{0, 0, 2000, 800}

// withSeparateSpaces replaces the native Spaces query for the duration of a
// test and restores it afterwards.
func withSeparateSpaces(t *testing.T, separate bool) *int {
	t.Helper()
	calls := new(int)
	original := screensHaveSeparateSpacesFunc
	screensHaveSeparateSpacesFunc = func() bool {
		*calls++
		return separate
	}
	t.Cleanup(func() { screensHaveSeparateSpacesFunc = original })
	return calls
}

func TestCombinedDisplaysSideBySideUsesUnion(t *testing.T) {
	got := applyScreenEdgeGaps(combinedSideBySide, 0, screenEdgeGaps{CombinedDisplays: true})
	for i, d := range got {
		if d.Visible != combinedUnion {
			t.Fatalf("display %d Visible = %+v; want union %+v", i, d.Visible, combinedUnion)
		}
		if d.Frame != combinedSideBySide[i].Frame || d.TopInset != combinedSideBySide[i].TopInset {
			t.Fatalf("display %d Frame or TopInset changed: %+v", i, d)
		}
	}
	if combinedSideBySide[0].Visible != (Rect{0, 25, 1000, 775}) {
		t.Fatal("input displays were mutated")
	}
}

func TestCombinedDisplaysStackedWithMenuBarOffset(t *testing.T) {
	// B sits above A. Its usable frame starts 775 points above A's top edge,
	// and A's menu bar strip is 25 points below its own top.
	stacked := []Display{
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 25, 1000, 775}},
		{Frame: Rect{0, -800, 1000, 800}, Visible: Rect{0, -775, 1000, 775}},
	}
	want := Rect{0, -775, 1000, 1575}
	got := applyScreenEdgeGaps(stacked, 0, screenEdgeGaps{CombinedDisplays: true})
	for i, d := range got {
		if d.Visible != want {
			t.Fatalf("display %d Visible = %+v; want %+v", i, d.Visible, want)
		}
	}
}

func TestCombinedDisplaysSingleDisplayUnchanged(t *testing.T) {
	single := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 25, 1000, 775}}}
	got := applyScreenEdgeGaps(single, 0, screenEdgeGaps{CombinedDisplays: true})
	if got[0].Visible != single[0].Visible {
		t.Fatalf("single display Visible = %+v; want unchanged %+v", got[0].Visible, single[0].Visible)
	}
}

// Upstream's adjustedVisibleFrame corrects the combined frame for the Dock with any
// number of screens, so a single display whose usable frame misses the Dock's inset
// takes it from the combined correction too.
func TestCombinedDisplaysSingleDisplayCorrectedForDock(t *testing.T) {
	single := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 25, 1000, 775}}}
	dock := combinedDock{Frame: Rect{300, 730, 400, 70}, Known: true}
	got := applyScreenEdgeGaps(single, 0, screenEdgeGaps{CombinedDisplays: true, Dock: dock})
	if want := (Rect{0, 25, 1000, 705}); got[0].Visible != want {
		t.Fatalf("single display Visible = %+v; want %+v", got[0].Visible, want)
	}
	// A usable frame that already carries the Dock's inset is left as it is.
	corrected := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 25, 1000, 705}}}
	got = applyScreenEdgeGaps(corrected, 0, screenEdgeGaps{CombinedDisplays: true, Dock: dock})
	if got[0].Visible != corrected[0].Visible {
		t.Fatalf("corrected single display Visible = %+v; want %+v", got[0].Visible, corrected[0].Visible)
	}
}

func TestCombinedDisplaysGapsApplyToUnion(t *testing.T) {
	g := screenEdgeGaps{Top: 10, Bottom: 20, Left: 30, Right: 40, TopNotch: -1, CombinedDisplays: true}
	got := applyScreenEdgeGaps(combinedSideBySide, 0, g)
	want := Rect{30, 10, 2000 - 70, 800 - 30}
	for i, d := range got {
		if d.Visible != want {
			t.Fatalf("display %d Visible = %+v; want union with gaps %+v", i, d.Visible, want)
		}
	}
}

func TestCombinedDisplaysMainScreenOnlyGapsPrimaryOnly(t *testing.T) {
	g := screenEdgeGaps{Top: 10, TopNotch: -1, MainScreenOnly: true, CombinedDisplays: true}
	got := applyScreenEdgeGaps(combinedSideBySide, 1, g)
	if want := (Rect{0, 0, 2000, 800}); got[0].Visible != want {
		t.Fatalf("non-primary Visible = %+v; want union %+v", got[0].Visible, want)
	}
	if want := (Rect{0, 10, 2000, 790}); got[1].Visible != want {
		t.Fatalf("primary Visible = %+v; want union with top gap %+v", got[1].Visible, want)
	}
}

func TestCombinedDisplaysOffKeepsPerDisplayFrames(t *testing.T) {
	got := applyScreenEdgeGaps(combinedSideBySide, 0, screenEdgeGaps{TopNotch: -1})
	if got[0].Visible != combinedSideBySide[0].Visible || got[1].Visible != combinedSideBySide[1].Visible {
		t.Fatalf("combined off changed Visible: %+v", got)
	}
}

func TestCombinedDisplaysDerivation(t *testing.T) {
	on := DefaultSettings()
	on.CombinedDisplayMode = true
	off := DefaultSettings()

	t.Run("setting on without separate spaces", func(t *testing.T) {
		withSeparateSpaces(t, false)
		if !screenEdgeGapsFromSettings(on).CombinedDisplays || !newActionSession(on).edgeGaps.CombinedDisplays {
			t.Fatal("CombinedDisplays not derived as true")
		}
	})
	t.Run("setting on with separate spaces", func(t *testing.T) {
		withSeparateSpaces(t, true)
		if screenEdgeGapsFromSettings(on).CombinedDisplays || newActionSession(on).edgeGaps.CombinedDisplays {
			t.Fatal("CombinedDisplays not derived as false for separate Spaces")
		}
	})
	t.Run("setting off skips the native query", func(t *testing.T) {
		calls := withSeparateSpaces(t, false)
		if screenEdgeGapsFromSettings(off).CombinedDisplays || newActionSession(off).edgeGaps.CombinedDisplays {
			t.Fatal("CombinedDisplays derived as true with the setting off")
		}
		if *calls != 0 {
			t.Fatalf("native Spaces query called %d times with the setting off", *calls)
		}
	})
	t.Run("reload recomputes", func(t *testing.T) {
		withSeparateSpaces(t, false)
		s := newActionSession(off)
		s.UpdateSettings(on)
		if !s.edgeGaps.CombinedDisplays {
			t.Fatal("UpdateSettings did not recompute CombinedDisplays")
		}
		s.UpdateSettings(off)
		if s.edgeGaps.CombinedDisplays {
			t.Fatal("UpdateSettings kept CombinedDisplays after disabling")
		}
	})
}

func TestCombinedDisplaysSettingDecoding(t *testing.T) {
	t.Run("omitted defaults to false", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
		if err != nil || got.CombinedDisplayMode {
			t.Fatalf("omitted combinedDisplayMode = %v, err %v; want false", got.CombinedDisplayMode, err)
		}
		if DefaultSettings().CombinedDisplayMode {
			t.Fatal("DefaultSettings combinedDisplayMode = true; want false")
		}
	})
	t.Run("booleans decode", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1,"combinedDisplayMode":true}`))
		if err != nil || !got.CombinedDisplayMode {
			t.Fatalf("true decoded as %v, err %v", got.CombinedDisplayMode, err)
		}
		got, err = DecodeSettings(strings.NewReader(`{"version":1,"combinedDisplayMode":false}`))
		if err != nil || got.CombinedDisplayMode {
			t.Fatalf("false decoded as %v, err %v", got.CombinedDisplayMode, err)
		}
	})
	t.Run("null and non-bool rejected", func(t *testing.T) {
		for _, input := range []string{`{"version":1,"combinedDisplayMode":null}`, `{"version":1,"combinedDisplayMode":"yes"}`, `{"version":1,"combinedDisplayMode":1}`} {
			_, err := DecodeSettings(strings.NewReader(input))
			if err == nil || !strings.Contains(err.Error(), "combinedDisplayMode") {
				t.Fatalf("DecodeSettings(%s) error = %v; want error mentioning combinedDisplayMode", input, err)
			}
		}
	})
	t.Run("legacy document rejected", func(t *testing.T) {
		if _, err := DecodeSettings(strings.NewReader(`{"combinedDisplayMode":true}`)); err == nil {
			t.Fatal("legacy combinedDisplayMode succeeded; want legacy rejection")
		}
	})
	t.Run("round trip", func(t *testing.T) {
		on := DefaultSettings()
		on.CombinedDisplayMode = true
		data := mustEncode(t, on)
		if !strings.Contains(string(data), `"combinedDisplayMode": true`) {
			t.Fatalf("encoded settings lack combinedDisplayMode: %s", data)
		}
		got, err := DecodeSettings(strings.NewReader(string(data)))
		if err != nil || !got.CombinedDisplayMode {
			t.Fatalf("round trip = %v, err %v; want true", got.CombinedDisplayMode, err)
		}
	})
}

func TestCombinedDisplaysHalfActionUsesUnion(t *testing.T) {
	window := Rect{1200, 100, 300, 300}
	on := DefaultSettings()
	on.CombinedDisplayMode = true
	t.Run("combined", func(t *testing.T) {
		withSeparateSpaces(t, false)
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": fakeState("w", window)}, next: []string{"w"}, displayList: combinedSideBySide}
		if err := performOneShotActionWithCursor("left-half", on, b.open, b.displays, nil); err != nil {
			t.Fatal(err)
		}
		if want := (Rect{0, 0, 1000, 800}); b.states["w"].frame != want {
			t.Fatalf("left-half = %+v; want union left half %+v", b.states["w"].frame, want)
		}
	})
	t.Run("off stays on window display", func(t *testing.T) {
		withSeparateSpaces(t, false)
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": fakeState("w", window)}, next: []string{"w"}, displayList: combinedSideBySide}
		if err := performOneShotActionWithCursor("left-half", DefaultSettings(), b.open, b.displays, nil); err != nil {
			t.Fatal(err)
		}
		if want := (Rect{1000, 0, 500, 800}); b.states["w"].frame != want {
			t.Fatalf("left-half = %+v; want window display left half %+v", b.states["w"].frame, want)
		}
	})
}

func TestCombinedDisplaysTileRowsTakesWindowsFromEveryDisplay(t *testing.T) {
	gaps := screenEdgeGaps{TopNotch: -1, CombinedDisplays: true}
	focus, displays, states := gridFixture(t)
	err := performMultiWindowActionWithGrid("tile-rows", nil, defaultCascadeDelta, gaps,
		func() (historyWindow, error) { return focus, nil },
		func() ([]Display, int, error) { return displays, 0, nil },
		nil, gridTilingOptions{rowsLimit: 4, columnsLimit: 4})
	if err != nil {
		t.Fatal(err)
	}
	elsewhere := states[3]
	if elsewhere.frame == (Rect{250, 10, 50, 50}) {
		t.Fatal("window on the second display was not tiled in combined mode")
	}
	union := Rect{0, 0, 400, 100}
	for _, s := range states {
		if s.frame.X < union.X || s.frame.Y < union.Y || s.frame.X+s.frame.Width > union.Width || s.frame.Y+s.frame.Height > union.Height {
			t.Fatalf("%s frame %+v lies outside the union %+v", s.id, s.frame, union)
		}
	}
}

func TestCombinedDisplaysTileRowsOffKeepsFocusedDisplayOnly(t *testing.T) {
	focus, displays, states := gridFixture(t)
	if err := runGrid("tile-rows", focus, displays, gridTilingOptions{rowsLimit: 3, columnsLimit: 3}); err != nil {
		t.Fatal(err)
	}
	if states[3].frame != (Rect{250, 10, 50, 50}) {
		t.Fatalf("window on the second display moved with combined mode off: %+v", states[3].frame)
	}
}

func TestCombinedDisplaysTileAllKeepsFocusedDisplayOnly(t *testing.T) {
	gaps := screenEdgeGaps{TopNotch: -1, CombinedDisplays: true}
	focus, displays, states := gridFixture(t)
	err := performMultiWindowActionWithGrid("tile-all", nil, defaultCascadeDelta, gaps,
		func() (historyWindow, error) { return focus, nil },
		func() ([]Display, int, error) { return displays, 0, nil },
		nil, gridTilingOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if states[3].frame != (Rect{250, 10, 50, 50}) {
		t.Fatalf("tile-all moved a window on another display in combined mode: %+v", states[3].frame)
	}
}

func init() {
	// Keep tests off the real Dock; individual tests substitute readings.
	combinedDockFunc = func() combinedDock { return combinedDock{} }
}

// With the Dock on the bottom of the left display, a stale visible frame that
// misses its inset is corrected on the union, as upstream corrects the combined
// frame once more against the Dock.
func TestCombinedDisplaysUnionCorrectedForDock(t *testing.T) {
	// Top-origin: Dock occupies the bottom 70 points of the two-display union.
	displays := []Display{
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 25, 1000, 775}},
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 25, 1000, 775}},
	}
	dock := combinedDock{Frame: Rect{400, 730, 1200, 70}, Known: true}
	got := applyScreenEdgeGaps(displays, 0, screenEdgeGaps{CombinedDisplays: true, Dock: dock})
	want := Rect{0, 25, 2000, 705}
	for i, d := range got {
		if d.Visible != want {
			t.Fatalf("display %d Visible = %+v; want %+v", i, d.Visible, want)
		}
	}
}

func TestCombinedDisplaysUnknownDockLeavesUnion(t *testing.T) {
	got := applyScreenEdgeGaps(combinedSideBySide, 0, screenEdgeGaps{CombinedDisplays: true})
	if got[0].Visible != combinedUnion {
		t.Fatalf("Visible = %+v; want %+v", got[0].Visible, combinedUnion)
	}
}

func TestCombinedDisplaysDerivationReadsDock(t *testing.T) {
	withSeparateSpaces(t, false)
	orig := combinedDockFunc
	t.Cleanup(func() { combinedDockFunc = orig })
	want := combinedDock{Frame: Rect{1, 2, 3, 4}, Known: true, AutoHide: true}
	combinedDockFunc = func() combinedDock { return want }
	on := DefaultSettings()
	on.CombinedDisplayMode = true
	if got := screenEdgeGapsFromSettings(on).Dock; got != want {
		t.Fatalf("Dock = %+v; want %+v", got, want)
	}
	combinedDockFunc = func() combinedDock { t.Fatal("dock read with setting off"); return combinedDock{} }
	screenEdgeGapsFromSettings(DefaultSettings())
}
