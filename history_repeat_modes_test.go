package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSubsequentResizeCyclesHalfSizesAndResets(t *testing.T) {
	a := fakeState("a", Rect{100, 100, 300, 200})
	backend := windowBackend(a, 6, []Display{{Visible: Rect{0, 0, 800, 600}}})
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentResize
	defer s.Close()
	want := []Rect{{0, 0, 400, 600}, {0, 0, 533, 600}, {0, 0, 266, 600}, {0, 0, 400, 600}}
	for i, action := range []string{"left-half", "left", "left-half", "left-half"} {
		mustPerform(t, s, action)
		if a.frame != want[i] {
			require.FailNowf(t, "test failure", "step %d got %+v want %+v", i, a.frame, want[i])
		}
	}
	// A different half action resets its own cycle to the first half.
	backend.next = append(backend.next, "a", "a", "a")
	mustPerform(t, s, "right-half", "left-half")
	wantFrame(t, a, Rect{0, 0, 400, 600}, "different-action reset")
}

func TestSubsequentResizeVerticalHalvesAndFailedCycle(t *testing.T) {
	a := fakeState("a", Rect{10, 10, 100, 100})
	ds := []Display{{Visible: Rect{0, 0, 600, 600}}}
	b := windowBackend(a, 7, ds)
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentResize
	defer s.Close()
	for _, tt := range []struct {
		action string
		want   Rect
	}{{"top-half", Rect{0, 0, 600, 300}}, {"top-half", Rect{0, 0, 600, 400}}} {
		t.Run(tt.action, func(t *testing.T) {
			mustPerform(t, s, tt.action)
			if a.frame != tt.want {
				require.FailNowf(t, "test failure", "%s frame %+v want %+v", tt.action, a.frame, tt.want)
			}
		})
	}
	mustFail(t, s, a, "top-half")
	mustPerform(t, s, "top-half")
	wantFrame(t, a, Rect{0, 0, 600, 200}, "failed cycle advanced size index")
	a.frame = Rect{50, 50, 100, 100}
	mustPerform(t, s, "top-half")
	wantFrame(t, a, Rect{0, 0, 600, 300}, "external movement did not reset cycle")
	mustPerform(t, s, "bottom-half")
	wantFrame(t, a, Rect{0, 300, 600, 300}, "bottom initial half")
	mustPerform(t, s, "bottom-half")
	wantFrame(t, a, Rect{0, 200, 600, 400}, "bottom cycle half")
}

func TestSwitchSidesCoversVerticalHalves(t *testing.T) {
	s, a := modeSession(t, SubsequentSwitchSides, Rect{10, 10, 100, 100}, 4, []Display{{Visible: Rect{0, 0, 600, 600}}})
	mustPerform(t, s, "top-half", "top-half", "top-half", "top-half")
	wantFrame(t, a, Rect{0, 300, 600, 300}, "vertical side switch")
}

func TestSubsequentSwitchSidesAlternatesAndIsTransactional(t *testing.T) {
	ds := []Display{{Visible: Rect{0, 0, 800, 600}}}
	s, a := modeSession(t, SubsequentSwitchSides, Rect{10, 20, 100, 100}, 7, ds)
	want := []Rect{{0, 0, 400, 600}, {400, 0, 400, 600}, {0, 0, 400, 600}, {400, 0, 400, 600}}
	for i := 0; i < 4; i++ {
		mustPerform(t, s, "left")
		if a.frame != want[i] {
			require.FailNowf(t, "test failure", "step %d got %+v want %+v", i, a.frame, want[i])
		}
	}
	// A failed switch does not store the opposite resulting action.
	a.frame = Rect{10, 20, 100, 100}
	mustPerform(t, s, "left-half")
	mustFail(t, s, a, "left")
	mustPerform(t, s, "left-half")
	wantFrame(t, a, Rect{400, 0, 400, 600}, "failed action advanced switch state")
}

func TestCycleMonitorWrapsOrderedDisplaysAndUsesDestinationFrames(t *testing.T) {
	a := fakeState("a", Rect{10, 10, 30, 30})
	ds := []Display{
		{Frame: Rect{0, 0, 100, 100}, Visible: Rect{0, 0, 100, 100}},
		{Frame: Rect{100, -100, 200, 150}, Visible: Rect{100, -100, 200, 150}},
		{Frame: Rect{-80, 0, 80, 120}, Visible: Rect{-80, 0, 80, 120}},
	}
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a"}, displayList: ds, primary: 0}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentCycleMonitor
	defer s.Close()
	want := []Rect{{0, 0, 50, 100}, {100, -100, 100, 150}, {-80, 0, 40, 120}, {0, 0, 50, 100}}
	for i := range want {
		mustPerform(t, s, "left-half")
		if a.frame != want[i] {
			require.FailNowf(t, "test failure", "cycle %d got %+v want %+v", i, a.frame, want[i])
		}
	}
}

func TestCycleMonitorSingleDisplayAndPrecedenceAndExclusions(t *testing.T) {
	// One display is a safe no-op cycle: the requested layout is reapplied there.
	a := fakeState("one", Rect{10, 10, 20, 20})
	b := windowBackend(a, 2, []Display{{Visible: Rect{0, 0, 100, 100}}})
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentCycleMonitor
	mustPerform(t, s, "center", "center")
	s.Close()

	ds := []Display{{Frame: Rect{0, 0, 400, 300}, Visible: Rect{0, 0, 400, 300}}, {Frame: Rect{400, 0, 400, 300}, Visible: Rect{400, 0, 400, 300}}}
	maxWin := fakeState("max", Rect{20, 20, 100, 100})
	mb := windowBackend(maxWin, 2, ds)
	ms := newFakeSession(mb, true)
	ms.subsequentExecutionMode = SubsequentCycleMonitor
	mustPerform(t, ms, "maximize", "max")
	wantFrame(t, maxWin, Rect{20, 20, 100, 100}, "maximize toggle lost precedence")
	ms.Close()

	// Six size-delta actions are excluded from cycle-monitor; half/double actions remain included.
	for _, action := range []string{"larger", "smaller", "larger-width", "smaller-width", "larger-height", "smaller-height"} {
		w := fakeState(action, Rect{20, 20, 200, 200})
		bb := windowBackend(w, 2, ds)
		ss := newFakeSession(bb, false)
		ss.subsequentExecutionMode = SubsequentCycleMonitor
		mustPerform(t, ss, action, action)
		if w.frame.X >= 400 {
			assert.Failf(t, "test failure", "%s unexpectedly cycled displays: %+v", action, w.frame)
		}
		ss.Close()
	}
}

func TestCycleMonitorSkipsExplicitDisplayActionsAndRestore(t *testing.T) {
	ds := []Display{{Frame: Rect{0, 0, 400, 300}, Visible: Rect{0, 0, 400, 300}}, {Frame: Rect{400, 0, 400, 300}, Visible: Rect{400, 0, 400, 300}}}
	s, a := modeSession(t, SubsequentCycleMonitor, Rect{20, 20, 100, 100}, 3, ds)
	mustPerform(t, s, "left-half", "restore")
	wantFrame(t, a, Rect{20, 20, 100, 100}, "restore cycled monitors")
	// Explicit display actions retain their own destination behavior; they do not
	// advance once more through cycle-monitor on repetition.
	d := fakeState("display", Rect{20, 20, 100, 100})
	db := windowBackend(d, 2, ds)
	dsesh := newFakeSession(db, false)
	dsesh.subsequentExecutionMode = SubsequentCycleMonitor
	mustPerform(t, dsesh, "display-two", "display-two")
	if d.frame.X < 400 {
		require.FailNowf(t, "test failure", "explicit display action was cycle-monitored: %+v", d.frame)
	}
	dsesh.Close()

	// Half/double actions are classified as layout actions and do participate.
	z := fakeState("double", Rect{20, 20, 200, 100})
	zb := windowBackend(z, 2, ds)
	zs := newFakeSession(zb, false)
	zs.subsequentExecutionMode = SubsequentCycleMonitor
	mustPerform(t, zs, "double-width-right", "double-width-right")
	if z.frame.X != 400 {
		require.FailNowf(t, "test failure", "half/double action did not cycle monitor: %+v", z.frame)
	}
	zs.Close()
}

func TestSubsequentModesRejectEmptyDisplayList(t *testing.T) {
	a := fakeState("a", Rect{10, 10, 100, 100})
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a"}, emptyDisplays: true}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentResize
	{
		err := s.Perform("left-half")
		require.Error(t, err, "expected empty display error")
	}
	if len(s.states) != 0 || a.closed != 1 {
		require.FailNowf(t, "test failure", "empty display retained history: states=%d closes=%d", len(s.states), a.closed)
	}
}

func threeHorizontalDisplays() []Display {
	return []Display{
		{Frame: Rect{0, 0, 400, 300}, Visible: Rect{0, 0, 400, 300}},
		{Frame: Rect{400, 0, 400, 300}, Visible: Rect{400, 0, 400, 300}},
		{Frame: Rect{800, 0, 400, 300}, Visible: Rect{800, 0, 400, 300}},
	}
}

func TestAcrossMonitorHorizontalTraversalAndWrap(t *testing.T) {
	ds := threeHorizontalDisplays()
	s, a := modeSession(t, SubsequentAcrossMonitor, Rect{450, 30, 100, 100}, 6, ds)
	want := []Rect{{400, 0, 200, 300}, {200, 0, 200, 300}, {0, 0, 200, 300}, {1000, 0, 200, 300}, {800, 0, 200, 300}, {600, 0, 200, 300}}
	for i := range want {
		mustPerform(t, s, "left")
		if a.frame != want[i] {
			require.FailNowf(t, "test failure", "step %d got %+v want %+v", i, a.frame, want[i])
		}
	}
}

func TestAcrossAndResizeHorizontalBoundaryAndInterior(t *testing.T) {
	ds := threeHorizontalDisplays()
	for _, tc := range []struct {
		name    string
		start   Rect
		actions []string
		want    []Rect
	}{
		{"left-boundary", Rect{30, 30, 100, 100}, []string{"left-half", "left-half", "left-half", "left-half"}, []Rect{{0, 0, 200, 300}, {0, 0, 266, 300}, {0, 0, 133, 300}, {0, 0, 200, 300}}},
		{"right-boundary", Rect{1050, 30, 100, 100}, []string{"right-half", "right-half"}, []Rect{{1000, 0, 200, 300}, {934, 0, 266, 300}}},
		{"interior-traversal", Rect{450, 30, 100, 100}, []string{"left-half", "left-half"}, []Rect{{400, 0, 200, 300}, {200, 0, 200, 300}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := fakeState(tc.name, tc.start)
			calls := make([]string, len(tc.actions))
			for i := range calls {
				calls[i] = tc.name
			}
			b := &fakeHistoryBackend{states: map[string]*fakeWindowState{tc.name: a}, next: calls, displayList: ds}
			s := newFakeSession(b, false)
			s.subsequentExecutionMode = SubsequentAcrossAndResize
			defer s.Close()
			for i, action := range tc.actions {
				mustPerform(t, s, action)
				if a.frame != tc.want[i] {
					require.FailNowf(t, "test failure", "step %d got %+v want %+v", i, a.frame, tc.want[i])
				}
			}
		})
	}
}

func TestAcrossAndResizeFailedBoundaryDoesNotAdvanceSize(t *testing.T) {
	ds := threeHorizontalDisplays()
	s, a := modeSession(t, SubsequentAcrossAndResize, Rect{30, 30, 100, 100}, 3, ds)
	mustPerform(t, s, "left-half")
	mustFail(t, s, a, "left-half")
	mustPerform(t, s, "left-half")
	wantFrame(t, a, Rect{0, 0, 266, 300}, "failed boundary advanced cycle")
}

func TestAcrossModesSingleDisplayBehavior(t *testing.T) {
	displays := []Display{{Visible: Rect{0, 0, 800, 600}}}
	for _, tc := range []struct {
		name string
		mode SubsequentExecutionMode
		want Rect
	}{{"across monitor", SubsequentAcrossMonitor, Rect{0, 0, 400, 600}}, {"across and resize", SubsequentAcrossAndResize, Rect{0, 0, 533, 600}}} {
		t.Run(tc.name, func(t *testing.T) {
			a := fakeState(string(tc.mode), Rect{10, 10, 100, 100})
			b := windowBackend(a, 2, displays)
			s := newFakeSession(b, false)
			s.subsequentExecutionMode = tc.mode
			mustPerform(t, s, "left-half", "left-half")
			if a.frame != tc.want {
				assert.Failf(t, "test failure", "%s got %+v want %+v", tc.mode, a.frame, tc.want)
			}
			s.Close()
		})
	}
}

func TestAcrossVerticalNearestTieNoOverlapAndWrap(t *testing.T) {
	source := Display{Frame: Rect{0, 0, 400, 300}, Visible: Rect{0, 0, 400, 300}}
	t.Run("nearest distance before overlap", func(t *testing.T) {
		near := Display{Frame: Rect{0, -200, 200, 200}, Visible: Rect{0, -200, 200, 200}}
		far := Display{Frame: Rect{0, -350, 400, 300}, Visible: Rect{0, -350, 400, 300}}
		ds := []Display{source, far, near}
		idx, ok := verticalNeighborIndex(OrderedDisplays(ds), 2, true, false)
		require.True(t, ok, "expected vertical neighbor")
		ordered := OrderedDisplays(ds)
		if ordered[idx].Frame != near.Frame {
			require.FailNowf(t, "test failure", "selected %+v instead of nearest %+v", ordered[idx].Frame, near.Frame)
		}
	})
	t.Run("tie favors overlap", func(t *testing.T) {
		narrow := Display{Frame: Rect{0, -200, 200, 200}, Visible: Rect{0, -200, 200, 200}}
		wide := Display{Frame: Rect{100, -200, 300, 200}, Visible: Rect{100, -200, 300, 200}}
		ds := OrderedDisplays([]Display{source, narrow, wide})
		sourceIdx := BestDisplay(source.Frame, ds, 0)
		idx, ok := verticalNeighborIndex(ds, sourceIdx, true, false)
		require.Falsef(t, !ok || ds[idx].Frame != wide.Frame, "tie chose %v, want wider overlap %v", ok, wide.Frame)
	})
	t.Run("repeated top lands on nearest above screen", func(t *testing.T) {
		near := Display{Frame: Rect{100, -200, 300, 200}, Visible: Rect{100, -200, 300, 200}}
		far := Display{Frame: Rect{0, -350, 400, 300}, Visible: Rect{0, -350, 400, 300}}
		ds := []Display{source, far, near}
		a := fakeState("nearest", Rect{20, 20, 100, 100})
		b := windowBackend(a, 2, ds)
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentAcrossMonitor
		defer s.Close()
		mustPerform(t, s, "top-half", "top-half")
		wantFrame(t, a, Rect{100, -100, 300, 100}, "nearest top traversal")
	})
	t.Run("no horizontal overlap", func(t *testing.T) {
		side := Display{Frame: Rect{500, -200, 200, 200}, Visible: Rect{500, -200, 200, 200}}
		ds := OrderedDisplays([]Display{source, side})
		sourceIdx := BestDisplay(source.Frame, ds, 0)
		{
			_, ok := verticalNeighborIndex(ds, sourceIdx, true, true)
			require.False(t, ok, "side-by-side screen selected as vertical neighbor")
		}
	})
	t.Run("across monitor wraps farthest opposite", func(t *testing.T) {
		near := Display{Frame: Rect{0, 300, 400, 300}, Visible: Rect{0, 300, 400, 300}}
		far := Display{Frame: Rect{0, 900, 400, 400}, Visible: Rect{0, 900, 400, 400}}
		ds := []Display{source, near, far}
		a := fakeState("wrap", Rect{20, 20, 100, 100})
		b := windowBackend(a, 2, ds)
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentAcrossMonitor
		defer s.Close()
		mustPerform(t, s, "top-half", "top-half")
		wantFrame(t, a, Rect{0, 1100, 400, 200}, "wrapped to")
	})
	t.Run("across and resize does not wrap", func(t *testing.T) {
		below := Display{Frame: Rect{0, 300, 400, 300}, Visible: Rect{0, 300, 400, 300}}
		ds := []Display{source, below}
		a := fakeState("nowrap", Rect{20, 20, 100, 100})
		b := windowBackend(a, 2, ds)
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentAcrossAndResize
		defer s.Close()
		mustPerform(t, s, "top-half", "top-half")
		wantFrame(t, a, Rect{0, 0, 400, 200}, "no-wrap boundary")
	})
	t.Run("repeated bottom lands on screen below with top half", func(t *testing.T) {
		below := Display{Frame: Rect{0, 300, 400, 300}, Visible: Rect{0, 300, 400, 300}}
		ds := []Display{source, below}
		a := fakeState("bottom", Rect{20, 20, 100, 100})
		b := windowBackend(a, 2, ds)
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentAcrossMonitor
		defer s.Close()
		mustPerform(t, s, "bottom-half", "bottom-half")
		wantFrame(t, a, Rect{0, 300, 400, 150}, "bottom traversal")
	})
}

func TestAcrossModeExternalMoveAndFailedApply(t *testing.T) {
	ds := threeHorizontalDisplays()
	s, a := modeSession(t, SubsequentAcrossMonitor, Rect{450, 30, 100, 100}, 4, ds)
	mustPerform(t, s, "left-half")
	mustFail(t, s, a, "left-half")
	mustPerform(t, s, "left")
	wantFrame(t, a, Rect{200, 0, 200, 300}, "failed action changed traversal state")
	a.frame = Rect{450, 30, 100, 100}
	mustPerform(t, s, "left-half")
	wantFrame(t, a, Rect{400, 0, 200, 300}, "external move did not reset across mode")
}

func TestAcrossAndResizeBasicCornerStillCyclesWidth(t *testing.T) {
	s, a := modeSession(t, SubsequentAcrossAndResize, Rect{20, 20, 100, 100}, 2, []Display{{Visible: Rect{0, 0, 800, 600}}})
	mustPerform(t, s, "top-right", "top-right")
	wantFrame(t, a, Rect{267, 0, 533, 300}, "across-and-resize corner")
}

func TestAcrossMonitorBasicCornerRemainsStatic(t *testing.T) {
	s, a := modeSession(t, SubsequentAcrossMonitor, Rect{20, 20, 100, 100}, 2, []Display{{Visible: Rect{0, 0, 800, 600}}})
	mustPerform(t, s, "top-right", "top-right")
	wantFrame(t, a, Rect{400, 0, 400, 300}, "across-monitor corner changed size")
}

func TestResizeAndCycleQuadrantsRowMajorSequence(t *testing.T) {
	bounds := Rect{-501, -100, 801, 601}
	s, a := modeSession(t, SubsequentResizeAndCycleQuadrants, Rect{-450, -50, 100, 100}, 5, []Display{{Visible: bounds}})
	want := []Rect{{-501, -100, 400, 300}, {-100, -100, 400, 300}, {-501, 201, 400, 300}, {-100, 201, 400, 300}, {-501, -100, 400, 300}}
	for i := range want {
		mustPerform(t, s, "top-left")
		if a.frame != want[i] {
			require.FailNowf(t, "test failure", "position %d got %+v want %+v", i, a.frame, want[i])
		}
	}
}

func TestQuadrantSequenceAcceptsMatchingNextCornerAndResetsOtherwise(t *testing.T) {
	bounds := Rect{0, 0, 800, 600}
	s, a := modeSession(t, SubsequentResizeAndCycleQuadrants, Rect{20, 20, 100, 100}, 5, []Display{{Visible: bounds}})
	mustPerform(t, s, "top-left", "top-left", "top-right")
	wantFrame(t, a, Rect{0, 300, 400, 300}, "requested corner matching current sub-position did not advance row-major")
	mustPerform(t, s, "bottom-right")
	wantFrame(t, a, Rect{400, 300, 400, 300}, "unmatched requested corner did not reset")
}

func TestRestoreClearsQuadrantSubPosition(t *testing.T) {
	start := Rect{20, 20, 100, 100}
	s, a := modeSession(t, SubsequentResizeAndCycleQuadrants, start, 5, []Display{{Visible: Rect{0, 0, 800, 600}}})
	mustPerform(t, s, "top-left", "top-left", "restore", "top-right")
	wantFrame(t, a, Rect{400, 0, 400, 300}, "restore left stale quadrant sub-position")
}

func TestQuadrantCycleFailedApplyAndExternalMovement(t *testing.T) {
	bounds := Rect{-1000, -200, 1001, 701}
	s, a := modeSession(t, SubsequentResizeAndCycleQuadrants, Rect{-900, -100, 100, 100}, 4, []Display{{Visible: bounds}})
	mustPerform(t, s, "top-left")
	mustFail(t, s, a, "top-left")
	mustPerform(t, s, "top-left")
	wantFrame(t, a, Rect{-499, -200, 500, 350}, "failed apply advanced quadrant")
	a.frame = Rect{-800, -150, 123, 111}
	mustPerform(t, s, "top-left")
	wantFrame(t, a, Rect{-1000, -200, 500, 350}, "external movement did not reset quadrant sequence")
}

func TestResizeModeCyclesCornerWidthsAnchoredAtEachCorner(t *testing.T) {
	bounds := Rect{-501, -100, 801, 601}
	for _, corner := range []struct {
		action        string
		right, bottom bool
	}{{"top-left", false, false}, {"top-right", true, false}, {"bottom-left", false, true}, {"bottom-right", true, true}} {
		t.Run(corner.action, func(t *testing.T) {
			a := fakeState(corner.action, Rect{-400, -50, 100, 100})
			b := windowBackend(a, 3, []Display{{Visible: bounds}})
			s := newFakeSession(b, false)
			s.subsequentExecutionMode = SubsequentResize
			defer s.Close()
			for i, width := range []float64{400, 534, 267} {
				mustPerform(t, s, corner.action)
				x, y := -501.0, -100.0
				if corner.right {
					x = 300 - width
				}
				if corner.bottom {
					y = 201
				}
				want := Rect{x, y, width, 300}
				if a.frame != want {
					require.FailNowf(t, "test failure", "step %d got %+v want %+v", i, a.frame, want)
				}
			}
		})
	}
}
