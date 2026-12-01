package main

import (
	"github.com/amammay/gowindowmanager/internal/snapdrag"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeStage stands in for stageSource. The default is Stage Manager off, which
// keeps every test that does not set it inert, as the system is when Stage Manager
// is disabled.
type fakeStage struct {
	state      stageState
	strip      []Rect
	groups     [][]uint32
	stateCalls int
	stripCalls int
}

func (f *fakeStage) State() stageState {
	f.stateCalls++
	return f.state
}

func (f *fakeStage) StripWindowFrames() []Rect {
	f.stripCalls++
	return f.strip
}

func (f *fakeStage) Groups(*Rect) [][]uint32 { return f.groups }

// stageOn is a Stage Manager with its strip shown, the Dock at the bottom and a
// left-to-right locale, so the strip sits on the left.
var stageOn = stageState{Enabled: true, StripShow: true}

// stripAt returns the frames of two strip windows at the left edge of the display
// whose frame is at x, in the given vertical band.
func stripAt(x float64) []Rect {
	return []Rect{{X: x + 5, Y: 100, Width: 150, Height: 300}, {X: x + 5, Y: 420, Width: 150, Height: 300}}
}

func withStage(t *testing.T, state stageState, strip []Rect) *fakeStage {
	t.Helper()
	previous := stageNative
	fake := &fakeStage{state: state, strip: strip}
	stageNative = fake
	t.Cleanup(func() { stageNative = previous })
	return fake
}

func init() {
	// Every test in the package reads Stage Manager through the fake, so none
	// depends on the preferences or windows of the machine that runs it.
	stageNative = &fakeStage{}
}

func TestStageStripSideFollowsDockAndLocale(t *testing.T) {
	for _, tc := range []struct {
		name        string
		orientation int
		rtl         bool
		want        stageStripSide
	}{
		{"bottom dock left to right", 0, false, stageStripLeft},
		{"bottom dock right to left", 0, true, stageStripRight},
		{"left dock puts the strip on the right", 1, false, stageStripRight},
		{"left dock wins over right to left", 1, true, stageStripRight},
		{"right dock puts the strip on the left", 2, false, stageStripLeft},
		{"right dock wins over right to left", 2, true, stageStripLeft},
	} {
		t.Run(tc.name, func(t *testing.T) {
			{
				got := stageStripSideFor(tc.orientation, tc.rtl)
				require.Equalf(t, tc.want, got, "side = %v; want %v", got, tc.want)
			}
		})
	}
}

func TestStageReservedVisibleByFractionAndPoints(t *testing.T) {
	v := Rect{X: 0, Y: 25, Width: 1000, Height: 775}
	for _, tc := range []struct {
		name string
		size float64
		side stageStripSide
		want Rect
	}{
		{"points on the left", 190, stageStripLeft, Rect{190, 25, 810, 775}},
		{"points on the right", 190, stageStripRight, Rect{0, 25, 810, 775}},
		{"fraction on the left", 0.25, stageStripLeft, Rect{250, 25, 750, 775}},
		{"fraction on the right", 0.5, stageStripRight, Rect{0, 25, 500, 775}},
		{"one point is points, not a fraction", 1, stageStripLeft, Rect{1, 25, 999, 775}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			{
				got := stageReservedVisible(v, tc.size, tc.side)
				require.Equalf(t, tc.want, got, "Visible = %+v; want %+v", got, tc.want)
			}
		})
	}
}

func TestStageStripVisibilityNeedsTwoWindowsOnTheDisplay(t *testing.T) {
	displays := []Display{
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
	}
	two := stripAt(0)
	{
		got := stageStripVisibility(two, displays, stageStripLeft)
		require.Falsef(t, !got[0] || got[1], "two windows at the left of display 0: visible %v; want [true false]", got)
	}
	{
		got := stageStripVisibility(two[:1], displays, stageStripLeft)
		require.Falsef(t, got[0] || got[1], "a single window (the one dragged) shows a strip: %v", got)
	}
	right := []Rect{{X: 1850, Y: 100, Width: 150, Height: 300}, {X: 1850, Y: 420, Width: 150, Height: 300}}
	{
		got := stageStripVisibility(right, displays, stageStripRight)
		require.Falsef(t, got[0] || !got[1], "two windows at the right of display 1: visible %v; want [false true]", got)
	}
	outside := []Rect{{X: 10, Y: 900, Width: 150, Height: 300}, {X: 10, Y: 950, Width: 150, Height: 300}}
	{
		got := stageStripVisibility(outside, displays, stageStripLeft)
		require.Falsef(t, got[0] || got[1], "windows below every display counted: %v", got)
	}
}

func TestStageGroupContainingWindow(t *testing.T) {
	groups := [][]uint32{{11, 12}, {21}}
	{
		g, ok := stageGroupContaining(groups, 12)
		require.Falsef(t, !ok || len(g) != 2 || g[0] != 11, "group of 12 = %v %v; want [11 12]", g, ok)
	}
	{
		_, ok := stageGroupContaining(groups, 99)
		require.False(t, ok, "a window in no group reported one")
	}
}

func TestStageReservationIsInertWhenStageManagerIsOff(t *testing.T) {
	displays := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 25, 1000, 775}}}
	for _, tc := range []struct {
		name  string
		state stageState
		strip []Rect
	}{
		{"globally disabled", stageState{Enabled: false, StripShow: true}, stripAt(0)},
		{"strip hidden by auto-hide", stageState{Enabled: true, StripShow: false}, stripAt(0)},
		{"only one strip window", stageOn, stripAt(0)[:1]},
		{"no strip windows", stageOn, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withStage(t, tc.state, tc.strip)
			got := applyScreenEdgeGaps(displays, 0, screenEdgeGaps{TopNotch: -1, Stage: stageReservation{Size: 190}})
			if got[0].Visible != displays[0].Visible {
				require.FailNowf(t, "test failure", "Visible = %+v; want unchanged %+v", got[0].Visible, displays[0].Visible)
			}
		})
	}
}

func TestDefaultSettingsLeaveNothingReservedWhenStageManagerIsOff(t *testing.T) {
	withStage(t, stageState{}, nil)
	displays := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 25, 1000, 775}}}
	got := applyScreenEdgeGaps(displays, 0, screenEdgeGapsFromSettings(DefaultSettings()))
	if got[0].Visible != displays[0].Visible {
		require.FailNowf(t, "test failure", "default settings with Stage Manager off changed Visible to %+v", got[0].Visible)
	}
}

func TestStageReservationNarrowsTheVisibleFrameOfItsDisplay(t *testing.T) {
	withStage(t, stageOn, stripAt(0))
	displays := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 25, 1000, 775}}}
	got := applyScreenEdgeGaps(displays, 0, screenEdgeGaps{TopNotch: -1, Stage: stageReservation{Size: 190}})
	if want := (Rect{190, 25, 810, 775}); got[0].Visible != want {
		require.FailNowf(t, "test failure", "Visible = %+v; want %+v", got[0].Visible, want)
	}
	if got[0].Frame != displays[0].Frame {
		require.FailNowf(t, "test failure", "Frame changed to %+v", got[0].Frame)
	}
}

func TestStageReservationOnlyOnDisplaysWhoseStripIsVisible(t *testing.T) {
	withStage(t, stageOn, stripAt(1000))
	displays := []Display{
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
	}
	got := applyScreenEdgeGaps(displays, 0, screenEdgeGaps{TopNotch: -1, Stage: stageReservation{Size: 0.5}})
	if got[0].Visible != displays[0].Visible {
		require.FailNowf(t, "test failure", "display without a strip changed to %+v", got[0].Visible)
	}
	if want := (Rect{1500, 0, 500, 800}); got[1].Visible != want {
		require.FailNowf(t, "test failure", "display with a strip Visible = %+v; want %+v", got[1].Visible, want)
	}
}

func TestStageReservationRunsBeforeTodoAndGaps(t *testing.T) {
	withStage(t, stageOn, stripAt(0))
	displays := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}}
	// The Todo sidebar is half the visible width: 450 after the strip (900 wide), not 500.
	g := screenEdgeGaps{
		Top: 10, TopNotch: -1,
		Stage: stageReservation{Size: 100},
		Todo:  todoReservation{Active: true, Display: 0, Width: 0.5, Unit: todoWidthPixels, Side: todoSideRight},
	}
	got := applyScreenEdgeGaps(displays, 0, g)
	if want := (Rect{100, 10, 450, 790}); got[0].Visible != want {
		require.FailNowf(t, "test failure", "Visible = %+v; want %+v", got[0].Visible, want)
	}
}

func TestStageReservationSkippedForCenterPlacements(t *testing.T) {
	withStage(t, stageOn, stripAt(0))
	displays := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}}
	base := screenEdgeGaps{TopNotch: -1, Stage: stageReservation{Size: 190}}
	if got := applyScreenEdgeGaps(displays, 0, base.forPlacement(true)); got[0].Visible != displays[0].Visible {
		require.FailNowf(t, "test failure", "center placement reserved the strip: %+v", got[0].Visible)
	}
	{
		got := applyScreenEdgeGaps(displays, 0, base.forPlacement(false))
		require.NotEqual(t, displays[0].Visible, got[0].Visible, "non-center placement ignored the strip")
	}
	accounted := base
	accounted.Stage.AlwaysAccount = true
	if got := applyScreenEdgeGaps(displays, 0, accounted.forPlacement(true)); got[0].Visible.X != 190 {
		require.FailNowf(t, "test failure", "center placement with alwaysAccountForStage ignored the strip: %+v", got[0].Visible)
	}
}

func TestCenterActionsAreTheCenterKinds(t *testing.T) {
	for name, want := range map[string]bool{"center": true, "center-prominently": true, "left-half": false, "maximize": false} {
		{
			got := isCenterAction(name)
			assert.Equalf(t, want, got, "isCenterAction(%q) = %v; want %v", name, got, want)
		}
	}
}

func TestStageSettingsDefaultsAndDecoding(t *testing.T) {
	d := DefaultSettings()
	require.Falsef(t, d.StageSize != 190 || !d.DragFromStage || d.AlwaysAccountForStage, "defaults stageSize %v dragFromStage %v alwaysAccountForStage %v; want 190 true false", d.StageSize, d.DragFromStage, d.AlwaysAccountForStage)
	s, err := DecodeSettings(strings.NewReader(`{"version":1,"stageSize":0.3,"alwaysAccountForStage":true,"dragFromStage":false}`))
	require.NoError(t, err)
	require.Falsef(t, s.StageSize != 0.3 || !s.AlwaysAccountForStage || s.DragFromStage, "decoded stageSize %v alwaysAccountForStage %v dragFromStage %v", s.StageSize, s.AlwaysAccountForStage, s.DragFromStage)
	for _, bad := range []string{`{"version":1,"stageSize":-1}`, `{"version":1,"stageSize":null}`} {
		{
			_, err := DecodeSettings(strings.NewReader(bad))
			assert.Errorf(t, err, "DecodeSettings(%s) succeeded; want rejection", bad)
		}
	}
}

// stageCursorSource adds the optional Stage Manager surface to the cursor fake.
// group is the strip group of every window it is asked about.
type stageCursorSource struct {
	*fakeCursorSource
	group []uint32
}

func (f stageCursorSource) StageGroup(id uint32) ([]uint32, bool) {
	return f.group, containsWindowID(f.group, id)
}

func TestDragFromStageUsesTheGroupsFirstWindow(t *testing.T) {
	first := cursorTestWindow("first", 20, 5, Rect{X: 300, Y: 0, Width: 100, Height: 100})
	inStrip := cursorTestWindow("strip", 10, 5, cursorBig)
	newFake := func() *fakeCursorSource {
		return &fakeCursorSource{
			list: []cursorWindowInfo{winInfo(10, 5, cursorBig)},
			apps: map[int][]cursorWindow{5: {inStrip, first}},
		}
	}
	t.Run("the group's first window is chosen", func(t *testing.T) {
		f := newFake()
		src := stageCursorSource{fakeCursorSource: f, group: []uint32{20, 10}}
		got, ok := windowUnderCursor(src, cursorLookupOptions{DragFromStage: true}, cursorAt, 0)
		require.True(t, ok, "no window under the cursor")
		assertOwnership(t, got, ok, []cursorWindow{inStrip, first})
		require.True(t, (got) == (first.Window), "the window in the strip was returned instead of the group's first")
	})
	t.Run("dragFromStage off keeps the window under the pointer", func(t *testing.T) {
		f := newFake()
		src := stageCursorSource{fakeCursorSource: f, group: []uint32{20, 10}}
		got, ok := windowUnderCursor(src, cursorLookupOptions{}, cursorAt, 0)
		require.Falsef(t, !ok || got != inStrip.Window, "got %v %v; want the window under the pointer", got, ok)
	})
	t.Run("a window that is first in its group keeps the normal lookup", func(t *testing.T) {
		f := newFake()
		src := stageCursorSource{fakeCursorSource: f, group: []uint32{10, 20}}
		got, ok := windowUnderCursor(src, cursorLookupOptions{DragFromStage: true}, cursorAt, 0)
		require.Falsef(t, !ok || got != inStrip.Window, "got %v %v; want the window under the pointer", got, ok)
	})
	t.Run("a window in no group keeps the normal lookup", func(t *testing.T) {
		f := newFake()
		src := stageCursorSource{fakeCursorSource: f, group: []uint32{30, 40}}
		got, ok := windowUnderCursor(src, cursorLookupOptions{DragFromStage: true}, cursorAt, 0)
		require.Falsef(t, !ok || got != inStrip.Window, "got %v %v; want the window under the pointer", got, ok)
	})
}

func TestCanSnapRefusesStageStripWindows(t *testing.T) {
	inStrip := uint32(7)
	other := uint32(8)
	stage := func(id uint32) bool { return id == inStrip }
	m := &snapDragMachine{stageStrip: stage}
	m.windowID = &inStrip
	require.False(t, m.canSnap(snapdrag.Event{}), "a window in a Stage Manager strip group can snap")
	m.windowID = &other
	require.True(t, m.canSnap(snapdrag.Event{}), "a window outside the strip cannot snap")
	m.windowID = nil
	require.True(t, m.canSnap(snapdrag.Event{}), "a drag without a window identifier cannot snap")
}

func TestStageStripContainsReadsTheGroupsOnlyWhenEnabled(t *testing.T) {
	fake := withStage(t, stageState{}, nil)
	fake.groups = [][]uint32{{7, 8}}
	require.False(t, stageStripContains(7), "Stage Manager off reported a strip group")
	fake.state = stageOn
	require.False(t, !stageStripContains(7) || stageStripContains(9), "Stage Manager on did not find the group of 7 alone")
}
