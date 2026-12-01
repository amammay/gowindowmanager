package main

import (
	"github.com/amammay/gowindowmanager/internal/coop"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestImmediateSizeFirst(t *testing.T) {
	bounds := Rect{0, 0, 2560, 1600}
	cases := []struct {
		name            string
		current, target Rect
		across, prefer  bool
		want            bool
	}{
		{"across screens resizes first", Rect{100, 100, 800, 600}, Rect{0, 0, 1280, 1600}, true, false, true},
		{"current off-screen resizes first", Rect{3000, 100, 800, 600}, Rect{0, 0, 1280, 1600}, false, false, true},
		{"current partly off-screen resizes first", Rect{2400, 100, 800, 600}, Rect{0, 0, 1280, 1600}, false, false, true},
		{"one point outside is still in bounds", Rect{-1, 0, 800, 600}, Rect{0, 0, 1280, 1600}, false, false, false},
		// Moving the wide window right first would stick it out past the right edge; shrinking first keeps it in.
		{"overflow favours size first", Rect{0, 0, 1200, 1000}, Rect{2000, 0, 400, 1000}, false, false, true},
		// Moving a bottom-edge window to the top first keeps it in bounds; growing it first would overflow the bottom.
		{"overflow favours position first when growing", Rect{0, 1000, 800, 600}, Rect{0, 0, 1280, 1600}, false, true, false},
		// A window at the right edge that grows wider overflows less when it moves first.
		{"overflow favours position first", Rect{1760, 0, 800, 600}, Rect{1280, 0, 1280, 800}, false, true, false},
		{"tie within a point prefers size first", Rect{100, 100, 800, 600}, Rect{100, 100, 800, 600}, false, true, true},
		{"tie within a point prefers position first", Rect{100, 100, 800, 600}, Rect{100, 100, 800, 600}, false, false, false},
		{"tie with sub-point difference uses preference", Rect{2000, 0, 500, 600}, Rect{2000, 0, 560.5, 600}, false, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			{
				got := immediateSizeFirst(tc.current, tc.target, bounds, tc.across, tc.prefer)
				require.Equalf(t, tc.want, got, "immediateSizeFirst(%+v, %+v, across=%v, prefer=%v) = %v; want %v", tc.current, tc.target, tc.across, tc.prefer, got, tc.want)
			}
		})
	}
}

func TestPreferSizeFirstFor(t *testing.T) {
	cases := []struct {
		action string
		axis   int
		want   bool
	}{
		{"top-right", cornerCycleExpansionHorizontal, false},
		{"top-right", cornerCycleExpansionVertical, true},
		{"bottom-right", cornerCycleExpansionHorizontal, false},
		{"bottom-right", cornerCycleExpansionVertical, false},
		{"bottom-left", cornerCycleExpansionHorizontal, true},
		{"bottom-left", cornerCycleExpansionVertical, false},
		{"top-left", cornerCycleExpansionHorizontal, true},
		{"top-left", cornerCycleExpansionVertical, true},
		{"left-half", cornerCycleExpansionHorizontal, true},
		{"maximize", cornerCycleExpansionVertical, true},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			{
				got := preferSizeFirstFor(tc.action, tc.axis)
				require.Equalf(t, tc.want, got, "preferSizeFirstFor(%s, %d) = %v; want %v", tc.action, tc.axis, got, tc.want)
			}
		})
	}
}

// orderFake is a window that records the write order of every ordered write.
type orderFake struct {
	frame  Rect
	writes []bool
}

func (f *orderFake) Frame() Rect { return f.frame }
func (f *orderFake) Apply(r Rect) error {
	_, err := f.ApplyAchievedOrdered(r, true)
	return err
}
func (f *orderFake) ApplyAchievedOrdered(r Rect, sizeFirst bool) (Rect, error) {
	f.writes = append(f.writes, sizeFirst)
	f.frame = r
	return r, nil
}
func (f *orderFake) Same(other historyWindow) bool { return other == historyWindow(f) }
func (f *orderFake) Close()                        {}

var orderTestDisplays = []Display{
	{Frame: Rect{0, 0, 2560, 1600}, Visible: Rect{0, 0, 2560, 1600}},
	{Frame: Rect{2560, 0, 2560, 1600}, Visible: Rect{2560, 0, 2560, 1600}},
}

// The cases below are the window frame and action; want is whether the first
// write of the placement is size first.
var orderWriteCases = []struct {
	name   string
	action string
	frame  Rect
	want   bool
}{
	{"top-right from an in-bounds window moves first", "top-right", Rect{100, 100, 800, 600}, false},
	{"left-half from an in-bounds window resizes first", "left-half", Rect{0, 0, 800, 600}, true},
	{"next-display from another display resizes first", "next-display", Rect{100, 100, 800, 600}, true},
}

// TestListenerWriteOrder drives the listener's non-animated write (performWindow)
// and checks the order of its first ordered write.
func TestListenerWriteOrder(t *testing.T) {
	for _, tc := range orderWriteCases {
		t.Run(tc.name, func(t *testing.T) {
			s := &actionSession{
				displays:                 func() ([]Display, int, error) { return orderTestDisplays, 0, nil },
				subsequentExecutionMode:  SubsequentResize,
				selectedCycleSizes:       defaultCycleSizeBits,
				cornerCycleExpansionAxis: cornerCycleExpansionHorizontal,
			}
			defer s.Close()
			w := &orderFake{frame: tc.frame}
			noErr(t, s.performWindow(w, tc.action, nil, "", coop.SourceKeyboardShortcut))
			if len(w.writes) == 0 || w.writes[0] != tc.want {
				require.FailNowf(t, "test failure", "writes sizeFirst = %v; want first write sizeFirst=%v", w.writes, tc.want)
			}
		})
	}
}

// TestOneShotWriteOrder drives the one-shot command (performOneShotPlacement) and
// checks the order of its first ordered write.
func TestOneShotWriteOrder(t *testing.T) {
	noCursor := func() (float64, float64, bool) { return 0, 0, false }
	noWarp := func(x, y float64) bool { return false }
	for _, tc := range orderWriteCases {
		t.Run(tc.name, func(t *testing.T) {
			w := &orderFake{frame: tc.frame}
			open := func() (historyWindow, error) { return w, nil }
			getDisplays := func() ([]Display, int, error) { return orderTestDisplays, 0, nil }
			noErr(t, performOneShotPlacement(tc.action, DefaultSettings(), oneShotPlacementDeps{
				open:           open,
				displays:       getDisplays,
				cursorLocation: noCursor,
				warpCursor:     noWarp,
			}, nil))
			if len(w.writes) == 0 || w.writes[0] != tc.want {
				require.FailNowf(t, "test failure", "writes sizeFirst = %v; want first write sizeFirst=%v", w.writes, tc.want)
			}
		})
	}
}
