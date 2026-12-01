package main

import (
	"math"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Expected values below are worked out by hand from the brief's formulas. The
// legacy helpers reproduce today's even-split arithmetic for the 50/50 checks.

// splitSettings returns the default settings with the two split percentages set.
func splitSettings(horizontal, vertical float64) SettingsSnapshot {
	s := DefaultSettings()
	s.HorizontalSplitRatio = horizontal
	s.VerticalSplitRatio = vertical
	return s
}

// splitDisplays returns one display whose visible frame is square, 1001 points on each side.
func splitDisplays() []Display {
	f := Rect{0, 0, 1001, 1001}
	return []Display{{Frame: f, Visible: f}}
}

// splitListenerFrames runs actions in a fresh listener session and returns the window frame after each.
func splitListenerFrames(t *testing.T, settings SettingsSnapshot, ds []Display, window Rect, actions ...string) []Rect {
	t.Helper()
	s, w, _ := gapListenerSession(settings, ds, 0, window)
	defer s.Close()
	frames := make([]Rect, 0, len(actions))
	for i, action := range actions {
		{
			err := s.Perform(action)
			require.NoErrorf(t, err, "%s step %d: %v", action, i+1, err)
		}
		frames = append(frames, w.frame)
	}
	return frames
}

func expectRects(t *testing.T, label string, got, want []Rect) {
	t.Helper()
	require.Lenf(t, got, len(want), "%s: got %d frames, want %d", label, len(got), len(want))
	for i := range want {
		if got[i] != want[i] {
			assert.Failf(t, "test failure", "%s step %d: got %+v, want %+v", label, i+1, got[i], want[i])
		}
	}
}

// legacyHalf is today's even-split half: width or height floor(extent / 2), trailing side aligned.
func legacyHalf(f Rect, side int, vertical bool) Rect {
	if vertical {
		h := math.Floor(f.Height / 2)
		y := f.Y
		if side == 1 {
			y = f.EndY() - h
		}
		return Rect{f.X, y, f.Width, h}
	}
	w := math.Floor(f.Width / 2)
	x := f.X
	if side == 1 {
		x = f.EndX() - w
	}
	return Rect{x, f.Y, w, f.Height}
}

// legacyCorner is today's even-split corner: floor(extent / 2) on each axis, anchored to its corner.
func legacyCorner(f Rect, xside, yside int) Rect {
	w, h := math.Floor(f.Width*.5), math.Floor(f.Height*.5)
	x, y := f.X, f.Y
	if xside == 1 {
		x = f.EndX() - w
	}
	if yside == 1 {
		y = f.EndY() - h
	}
	return Rect{x, y, w, h}
}

func TestSplitDefaultsMatchTodaysEvenSplit(t *testing.T) {
	sizes := []Rect{
		{0, 0, 1, 1}, {0, 0, 2, 2}, {0, 0, 7, 9}, {0, 0, 1000, 801}, {0, 0, 1001, 1001},
		{0, 0, 1280.5, 799.75}, {10, 20, 1919, 1079}, {-300, 40, 1441, 900},
		{12.25, -7, 1001, 1002}, {-1, -1, 3, 5}, {100, 100, 2560, 1440},
	}
	halves := []struct {
		name     string
		side     int
		vertical bool
	}{{"left-half", 0, false}, {"right-half", 1, false}, {"top-half", 0, true}, {"bottom-half", 1, true}}
	for _, f := range sizes {
		for _, h := range halves {
			want := legacyHalf(f, h.side, h.vertical)
			{
				got := placeOn(Rect{}, f, mustAction(h.name))
				assert.Equalf(t, want, got, "%s on %+v = %+v, want %+v", h.name, f, got, want)
			}
			{
				got := placeOnSplit(Rect{}, f, mustAction(h.name), sideSplit{.5, .5})
				assert.Equalf(t, want, got, "%s at 50/50 split on %+v = %+v, want %+v", h.name, f, got, want)
			}
		}
		for _, c := range []struct {
			name         string
			xside, yside int
		}{{"top-left", 0, 0}, {"top-right", 1, 0}, {"bottom-left", 0, 1}, {"bottom-right", 1, 1}} {
			want := legacyCorner(f, c.xside, c.yside)
			{
				got := placeOn(Rect{}, f, mustAction(c.name))
				assert.Equalf(t, want, got, "%s on %+v = %+v, want %+v", c.name, f, got, want)
			}
		}
	}
}

func TestSplitHalvesAtSixtyForty(t *testing.T) {
	// Frame 1001 x 1001 at (10, 20): left 600 wide, right 400 wide and right-aligned.
	f := Rect{10, 20, 1001, 1001}
	r := sideSplit{horizontal: .6, vertical: .3}
	for _, tc := range []struct {
		action string
		want   Rect
	}{
		{"left-half", Rect{10, 20, 600, 1001}},
		{"right-half", Rect{611, 20, 400, 1001}},
		// Top height floor(1001 * 0.3) = 300; bottom floor(1001 * 0.7) = 700, bottom-aligned at 20 + 1001 - 700.
		{"top-half", Rect{10, 20, 1001, 300}},
		{"bottom-half", Rect{10, 321, 1001, 700}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			{
				got := placeOnSplit(Rect{}, f, mustAction(tc.action), r)
				assert.Equalf(t, tc.want, got, "%s = %+v, want %+v", tc.action, got, tc.want)
			}
		})
	}
}

func TestSplitFloorToleranceKeepsExactSplits(t *testing.T) {
	// 100 * 0.29 is 28.999999999999996 in float64; the tolerance keeps the intended 29.
	f := Rect{0, 0, 100, 100}
	{
		got := placeOnSplit(Rect{}, f, mustAction("left-half"), sideSplit{horizontal: .29, vertical: .5})
		assert.Equalf(t, float64(29), got.Width, "left-half width at 29%% of 100 = %v, want 29", got.Width)
	}
	// The right half takes 71 and is right-aligned, so it starts at 29.
	{
		got := placeOnSplit(Rect{}, f, mustAction("right-half"), sideSplit{horizontal: .29, vertical: .5})
		assert.Equalf(t, Rect{29, 0, 71, 100}, got, "right-half at 29%% of 100 = %+v, want {29 0 71 100}", got)
	}
	// 100 * 0.57 is 56.99999999999999 in float64.
	{
		got := placeOnSplit(Rect{}, f, mustAction("top-half"), sideSplit{horizontal: .5, vertical: .57})
		assert.Equalf(t, float64(57), got.Height, "top-half height at 57%% of 100 = %v, want 57", got.Height)
	}
	// 1000 * 0.29 is exactly 290 in float64, so the brief's example holds with or without the tolerance.
	wide := Rect{0, 0, 1000, 100}
	{
		got := placeOnSplit(Rect{}, wide, mustAction("left-half"), sideSplit{horizontal: .29, vertical: .5})
		assert.Equalf(t, float64(290), got.Width, "left-half width at 29%% of 1000 = %v, want 290", got.Width)
	}
}

func TestSplitCornersCombineBothRatios(t *testing.T) {
	// Frame 1001 x 1001 at (10, 20); horizontal 60 gives widths 600 and 400, vertical 30 gives heights 300 and 700.
	f := Rect{10, 20, 1001, 1001}
	r := sideSplit{horizontal: .6, vertical: .3}
	for _, tc := range []struct {
		action string
		want   Rect
	}{
		{"top-left", Rect{10, 20, 600, 300}},
		{"top-right", Rect{611, 20, 400, 300}},
		{"bottom-left", Rect{10, 321, 600, 700}},
		{"bottom-right", Rect{611, 321, 400, 700}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			{
				got := placeOnSplit(Rect{}, f, mustAction(tc.action), r)
				assert.Equalf(t, tc.want, got, "%s = %+v, want %+v", tc.action, got, tc.want)
			}
		})
	}
}

func TestSplitPlacementIgnoresRatiosForOtherActions(t *testing.T) {
	f := Rect{0, 0, 1001, 1001}
	r := sideSplit{horizontal: .6, vertical: .3}
	for _, name := range []string{"maximize", "center-half", "first-third", "top-left-third", "middle-vertical-third", "first-fourth", "top-left-sixth"} {
		{
			got, want := placeOnSplit(Rect{5, 5, 100, 100}, f, mustAction(name), r), placeOn(Rect{5, 5, 100, 100}, f, mustAction(name))
			assert.Equalf(t, want, got, "%s changed with split ratios: %+v, want %+v", name, got, want)
		}
	}
}

func TestSplitListenerHalvesAndCorners(t *testing.T) {
	ds := splitDisplays()
	settings := splitSettings(60, 30)
	window := Rect{100, 100, 300, 300}
	expectRects(t, "left-half", splitListenerFrames(t, settings, ds, window, "left-half"), []Rect{{0, 0, 600, 1001}})
	expectRects(t, "right-half", splitListenerFrames(t, settings, ds, window, "right-half"), []Rect{{601, 0, 400, 1001}})
	expectRects(t, "top-half", splitListenerFrames(t, settings, ds, window, "top-half"), []Rect{{0, 0, 1001, 300}})
	expectRects(t, "bottom-half", splitListenerFrames(t, settings, ds, window, "bottom-half"), []Rect{{0, 301, 1001, 700}})
	expectRects(t, "top-left", splitListenerFrames(t, settings, ds, window, "top-left"), []Rect{{0, 0, 600, 300}})
	expectRects(t, "top-right", splitListenerFrames(t, settings, ds, window, "top-right"), []Rect{{601, 0, 400, 300}})
	expectRects(t, "bottom-left", splitListenerFrames(t, settings, ds, window, "bottom-left"), []Rect{{0, 301, 600, 700}})
	expectRects(t, "bottom-right", splitListenerFrames(t, settings, ds, window, "bottom-right"), []Rect{{601, 301, 400, 700}})
}

func TestSplitListenerDefaultsEqualToday(t *testing.T) {
	ds := splitDisplays()
	window := Rect{100, 100, 300, 300}
	expectRects(t, "left-half", splitListenerFrames(t, DefaultSettings(), ds, window, "left-half"), []Rect{{0, 0, 500, 1001}})
	expectRects(t, "right-half", splitListenerFrames(t, DefaultSettings(), ds, window, "right-half"), []Rect{{501, 0, 500, 1001}})
	expectRects(t, "top-half", splitListenerFrames(t, DefaultSettings(), ds, window, "top-half"), []Rect{{0, 0, 1001, 500}})
	expectRects(t, "bottom-half", splitListenerFrames(t, DefaultSettings(), ds, window, "bottom-half"), []Rect{{0, 501, 1001, 500}})
	expectRects(t, "bottom-right", splitListenerFrames(t, DefaultSettings(), ds, window, "bottom-right"), []Rect{{501, 501, 500, 500}})
}

func TestSplitLeftHalfRepeatCyclesToRatioBase(t *testing.T) {
	ds := splitDisplays()
	settings := splitSettings(60, 30)
	settings.SubsequentExecutionMode = SubsequentResize
	// First press is the base 60%; repeats cycle 2/3 and 1/3, then return to the 60% base.
	expectRects(t, "left-half resize cycle", splitListenerFrames(t, settings, ds, Rect{100, 100, 300, 300}, "left-half", "left-half", "left-half", "left-half"), []Rect{
		{0, 0, 600, 1001}, {0, 0, 667, 1001}, {0, 0, 333, 1001}, {0, 0, 600, 1001},
	})
	expectRects(t, "right-half resize cycle", splitListenerFrames(t, settings, ds, Rect{100, 100, 300, 300}, "right-half", "right-half", "right-half", "right-half"), []Rect{
		{601, 0, 400, 1001}, {334, 0, 667, 1001}, {668, 0, 333, 1001}, {601, 0, 400, 1001},
	})
}

func TestSplitTopAndBottomRepeatCyclesToRatioBase(t *testing.T) {
	ds := splitDisplays()
	settings := splitSettings(60, 30)
	settings.SubsequentExecutionMode = SubsequentResize
	expectRects(t, "top-half resize cycle", splitListenerFrames(t, settings, ds, Rect{100, 100, 300, 300}, "top-half", "top-half", "top-half", "top-half"), []Rect{
		{0, 0, 1001, 300}, {0, 0, 1001, 667}, {0, 0, 1001, 333}, {0, 0, 1001, 300},
	})
	expectRects(t, "bottom-half resize cycle", splitListenerFrames(t, settings, ds, Rect{100, 100, 300, 300}, "bottom-half", "bottom-half", "bottom-half", "bottom-half"), []Rect{
		{0, 301, 1001, 700}, {0, 334, 1001, 667}, {0, 668, 1001, 333}, {0, 301, 1001, 700},
	})
}

func TestSplitCornerRepeatKeepsOtherAxisAtRatio(t *testing.T) {
	ds := splitDisplays()
	settings := splitSettings(60, 30)
	settings.SubsequentExecutionMode = SubsequentResize
	// Horizontal expansion cycles the width and keeps the height at the bottom 70%.
	expectRects(t, "bottom-left horizontal", splitListenerFrames(t, settings, ds, Rect{100, 100, 300, 300}, "bottom-left", "bottom-left", "bottom-left", "bottom-left"), []Rect{
		{0, 301, 600, 700}, {0, 301, 667, 700}, {0, 301, 333, 700}, {0, 301, 600, 700},
	})
	// Vertical expansion cycles the height and keeps the width at the right 40%.
	settings.CornerCycleExpansionAxis = cornerCycleExpansionVertical
	expectRects(t, "bottom-right vertical", splitListenerFrames(t, settings, ds, Rect{100, 100, 300, 300}, "bottom-right", "bottom-right", "bottom-right", "bottom-right"), []Rect{
		{601, 301, 400, 700}, {601, 334, 400, 667}, {601, 668, 400, 333}, {601, 301, 400, 700},
	})
	settings.CornerCycleExpansionAxis = cornerCycleExpansionVertical
	expectRects(t, "top-left vertical", splitListenerFrames(t, settings, ds, Rect{100, 100, 300, 300}, "top-left", "top-left", "top-left"), []Rect{
		{0, 0, 600, 300}, {0, 0, 600, 667}, {0, 0, 600, 333},
	})
}

func TestSplitQuadrantCycleUsesRatioBase(t *testing.T) {
	ds := splitDisplays()
	settings := splitSettings(60, 30)
	settings.SubsequentExecutionMode = SubsequentResizeAndCycleQuadrants
	expectRects(t, "quadrant base", splitListenerFrames(t, settings, ds, Rect{100, 100, 300, 300}, "top-left", "top-left"), []Rect{
		{0, 0, 600, 300}, {601, 0, 400, 300},
	})
}

func TestSplitSwitchSidesPlacesOppositeHalfAtRatio(t *testing.T) {
	ds := splitDisplays()
	settings := splitSettings(60, 30)
	settings.SubsequentExecutionMode = SubsequentSwitchSides
	expectRects(t, "left then switch", splitListenerFrames(t, settings, ds, Rect{100, 100, 300, 300}, "left-half", "left-half"), []Rect{
		{0, 0, 600, 1001}, {601, 0, 400, 1001},
	})
	expectRects(t, "right then switch", splitListenerFrames(t, settings, ds, Rect{100, 100, 300, 300}, "right-half", "right-half"), []Rect{
		{601, 0, 400, 1001}, {0, 0, 600, 1001},
	})
}

func TestSplitAcrossMonitorHalfsUseRatio(t *testing.T) {
	ds := []Display{
		{Frame: Rect{0, 0, 1001, 1001}, Visible: Rect{0, 0, 1001, 1001}},
		{Frame: Rect{1001, 0, 1001, 1001}, Visible: Rect{1001, 0, 1001, 1001}},
	}
	settings := splitSettings(60, 30)
	settings.SubsequentExecutionMode = SubsequentAcrossMonitor
	// A repeated left-half on the first display wraps to the second display's right half at 40%.
	expectRects(t, "left-half across", splitListenerFrames(t, settings, ds, Rect{0, 0, 1001, 1001}, "left-half", "left-half"), []Rect{
		{0, 0, 600, 1001}, {1001 + 601, 0, 400, 1001},
	})
	// A repeated right-half on the first display moves to the second display's left half at 60%.
	expectRects(t, "right-half across", splitListenerFrames(t, settings, ds, Rect{601, 0, 400, 1001}, "right-half", "right-half"), []Rect{
		{601, 0, 400, 1001}, {1001, 0, 600, 1001},
	})
}

func TestSplitWindowGapsApplyOnTop(t *testing.T) {
	ds := splitDisplays()
	settings := splitSettings(60, 30)
	settings.GapSize = 10
	// Gaps are inset by 10 on every axis; each edge that is interior to the display (adjacent to
	// another window, not on the screen boundary) gives back 5 more, as upstream's shared edges do.
	// Left half 600 x 1001: its right edge is interior, so 585 wide, starting at 10, and 981 high.
	expectRects(t, "left-half gapped", splitListenerFrames(t, settings, ds, Rect{100, 100, 300, 300}, "left-half"), []Rect{{10, 10, 585, 981}})
	// Top half 1001 x 300: its bottom edge is interior, so 285 high, starting at 10, and 981 wide.
	expectRects(t, "top-half gapped", splitListenerFrames(t, settings, ds, Rect{100, 100, 300, 300}, "top-half"), []Rect{{10, 10, 981, 285}})
	// Right half 400 x 1001 at x 601: its left edge is interior, so it starts at 606 and is 385 wide.
	expectRects(t, "right-half gapped", splitListenerFrames(t, settings, ds, Rect{100, 100, 300, 300}, "right-half"), []Rect{{606, 10, 385, 981}})
}

func TestSplitOneShotUsesConfiguredRatios(t *testing.T) {
	ds := splitDisplays()
	run := func(settings SettingsSnapshot, action string) Rect {
		t.Helper()
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": fakeState("w", Rect{100, 100, 300, 300})}, next: []string{"w"}, displayList: ds}
		{
			err := performOneShotPlacement(action, settings, oneShotPlacementDeps{
				open:           b.open,
				displays:       b.displays,
				cursorLocation: cursorLocation,
				warpCursor:     warpCursor,
			}, nil)
			require.NoErrorf(t, err, "%s: %v", action, err)
		}
		return b.states["w"].frame
	}
	configured := splitSettings(60, 30)
	for _, tc := range []struct {
		action string
		want   Rect
	}{
		{"left-half", Rect{0, 0, 600, 1001}},
		{"right-half", Rect{601, 0, 400, 1001}},
		{"top-half", Rect{0, 0, 1001, 300}},
		{"bottom-right", Rect{601, 301, 400, 700}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			{
				got := run(configured, tc.action)
				assert.Equalf(t, tc.want, got, "configured one-shot %s = %+v, want %+v", tc.action, got, tc.want)
			}
		})
	}
	{
		got := run(DefaultSettings(), "left-half")
		assert.Equalf(t, Rect{0, 0, 500, 1001}, got, "default one-shot left-half = %+v, want {0 0 500 1001}", got)
	}
}

func TestSplitHalvesPreserveDockedPlacementUsesRatio(t *testing.T) {
	visible := Rect{0, 0, 1001, 1001}
	r := sideSplit{horizontal: .6, vertical: .3}
	// A window docked left at 600 wide (the configured split) takes the top 300 when top-half runs.
	{
		got, action, ok := halvesPreserveOtherAxisRectSplit(Rect{0, 0, 600, 1001}, visible, "top-half", halvesPreserveOptions{split: r})
		assert.Falsef(t, !ok || got != (Rect{0, 0, 600, 300}) || action != "top-left", "top-half preserving left docked = %+v, %q, %v; want {0 0 600 300} top-left", got, action, ok)
	}
	// A window docked right at 400 wide takes the bottom 700 when bottom-half runs.
	{
		got, action, ok := halvesPreserveOtherAxisRectSplit(Rect{601, 0, 400, 1001}, visible, "bottom-half", halvesPreserveOptions{split: r})
		assert.Falsef(t, !ok || got != (Rect{601, 301, 400, 700}) || action != "bottom-right", "bottom-half preserving right docked = %+v, %q, %v; want {601 301 400 700} bottom-right", got, action, ok)
	}
	// Under the default split, a 600-wide window is not a recognized tiled half, so the action does not preserve.
	{
		_, _, ok := halvesPreserveOtherAxisRect(Rect{0, 0, 600, 1001}, visible, "top-half", false)
		assert.Falsef(t, ok, "default split recognized a 600-wide window as a docked half")
	}
}

func TestSplitHalvesPreserveCycleRestartsAtHalfFromUnselectedSplit(t *testing.T) {
	visible := Rect{0, 0, 1001, 1001}
	r := sideSplit{horizontal: .6, vertical: .3}
	window := Rect{0, 0, 600, 300}
	// A 300-high split is not a selected cycle size, so the first repeat restarts at 1/2.
	// Then heights step 1/2 (500) -> 2/3 (667) -> 1/3 (333) -> 1/2 when the repeat resizes.
	want := []float64{500, 667, 333, 500}
	for i, height := range want {
		got, _, ok := halvesPreserveOtherAxisRectSplit(window, visible, "top-half", halvesPreserveOptions{resizes: true, split: r, cycleSizes: cycleSizeFractions(defaultCycleSizeBits)})
		require.Falsef(t, !ok || got.Height != height || got.Width != 600, "cycle step %d = %+v, %v; want height %v and width 600", i+1, got, ok, height)
		window = got
	}
}

func TestSplitHalvesPreserveRecognizesConfiguredSplitOnly(t *testing.T) {
	visible := Rect{0, 0, 1001, 1001}
	// Window docked left at 40% (the complement of the 60% split) is recognized by the complement.
	r := sideSplit{horizontal: .6, vertical: .5}
	{
		got, _, ok := halvesPreserveOtherAxisRectSplit(Rect{0, 0, 400, 1001}, visible, "top-half", halvesPreserveOptions{split: r})
		assert.Falsef(t, !ok || got != (Rect{0, 0, 400, 500}), "complement-docked window = %+v, %v; want {0 0 400 500}", got, ok)
	}
}

func TestSplitSessionMapsSettingsToFractions(t *testing.T) {
	{
		got := newActionSession(splitSettings(60, 30)).sideSplit()
		assert.Equalf(t, sideSplit{horizontal: .6, vertical: .3}, got, "sideSplit at 60/30 = %+v", got)
	}
	{
		got := newActionSession(DefaultSettings()).sideSplit()
		assert.Equalf(t, defaultSideSplit, got, "default sideSplit = %+v", got)
	}
	// A zero value, as in a session built without settings, selects one half.
	{
		got := (&actionSession{}).sideSplit()
		assert.Equalf(t, defaultSideSplit, got, "zero-value sideSplit = %+v", got)
	}
	// Zero in settings also selects one half, as with cascadeAllDeltaSize.
	{
		got := newActionSession(splitSettings(0, 0)).sideSplit()
		assert.Equalf(t, defaultSideSplit, got, "0 settings sideSplit = %+v", got)
	}
	s := newActionSession(DefaultSettings())
	s.UpdateSettings(splitSettings(70, 40))
	{
		got := s.sideSplit()
		assert.Equalf(t, sideSplit{horizontal: .7, vertical: .4}, got, "sideSplit after UpdateSettings = %+v", got)
	}
}

func TestSplitSettingsDecoding(t *testing.T) {
	t.Run("omitted uses 50", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
		require.NoError(t, err)
		require.Falsef(t, got.HorizontalSplitRatio != 50 || got.VerticalSplitRatio != 50, "split ratios = %v, %v; want 50, 50", got.HorizontalSplitRatio, got.VerticalSplitRatio)
		{
			sp := newActionSession(got).sideSplit()
			require.Equalf(t, defaultSideSplit, sp, "effective split = %+v; want one half", sp)
		}
	})
	t.Run("zero selects 50 in the session", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1,"horizontalSplitRatio":0,"verticalSplitRatio":0}`))
		require.NoError(t, err)
		{
			sp := newActionSession(got).sideSplit()
			require.Equalf(t, defaultSideSplit, sp, "effective split = %+v; want one half", sp)
		}
	})
	t.Run("in-range values are accepted", func(t *testing.T) {
		for _, tc := range []struct {
			input string
			h, v  float64
		}{
			{`{"version":1,"horizontalSplitRatio":1,"verticalSplitRatio":99}`, 1, 99},
			{`{"version":1,"horizontalSplitRatio":33.5,"verticalSplitRatio":60}`, 33.5, 60},
		} {
			got, err := DecodeSettings(strings.NewReader(tc.input))
			require.NoErrorf(t, err, "DecodeSettings(%s): %v", tc.input, err)
			assert.Falsef(t, got.HorizontalSplitRatio != tc.h || got.VerticalSplitRatio != tc.v, "DecodeSettings(%s) = %v, %v; want %v, %v", tc.input, got.HorizontalSplitRatio, got.VerticalSplitRatio, tc.h, tc.v)
		}
	})
	t.Run("invalid values are rejected naming the key", func(t *testing.T) {
		for _, key := range []string{"horizontalSplitRatio", "verticalSplitRatio"} {
			for _, value := range []string{"0.5", "99.5", "100", "-1", "1e400", "null", `"60"`, "true"} {
				input := `{"version":1,"` + key + `":` + value + `}`
				_, err := DecodeSettings(strings.NewReader(input))
				if err == nil {
					assert.Failf(t, "test failure", "DecodeSettings(%s) unexpectedly succeeded", input)
				} else {
					assert.Containsf(t, err.Error(), key, "DecodeSettings(%s) error %q does not name %s", input, err, key)
				}
			}
		}
	})
	t.Run("legacy rejects keys", func(t *testing.T) {
		for _, input := range []string{`{"horizontalSplitRatio":60}`, `{"verticalSplitRatio":30}`} {
			{
				_, err := DecodeSettings(strings.NewReader(input))
				assert.Errorf(t, err, "legacy DecodeSettings(%s) unexpectedly succeeded", input)
			}
		}
	})
}

func TestSplitSettingsEncodeRoundTrip(t *testing.T) {
	data := mustEncode(t, splitSettings(60, 33.5))
	require.Falsef(t, !strings.Contains(string(data), `"horizontalSplitRatio": 60`) || !strings.Contains(string(data), `"verticalSplitRatio": 33.5`), "encoded settings missing split ratios: %s", data)
	got, err := DecodeSettings(strings.NewReader(string(data)))
	require.NoError(t, err)
	require.Falsef(t, got.HorizontalSplitRatio != 60 || got.VerticalSplitRatio != 33.5, "round trip = %v, %v; want 60, 33.5", got.HorizontalSplitRatio, got.VerticalSplitRatio)
	for _, bad := range []float64{0.5, 99.5, 100, -1} {
		{
			_, err := EncodeSettings(splitSettings(bad, 50))
			assert.Falsef(t, err == nil || !strings.Contains(err.Error(), "horizontalSplitRatio"), "EncodeSettings(%v) error = %v; want one naming horizontalSplitRatio", bad, err)
		}
	}
}
