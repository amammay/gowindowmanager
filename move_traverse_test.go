package main

import "testing"

// moveTraverseDisplays are two displays side by side, the first with a menu bar.
func moveTraverseDisplays() []Display {
	return []Display{
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 25, 1000, 775}},
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
	}
}

// moveTraverseSession is a fake listener session with one 400x300 window and
// presses repeated key presses on it. No real window or display is used.
func moveTraverseSession(t *testing.T, mode SubsequentExecutionMode, resize bool, displays []Display, window Rect, presses int) (*actionSession, *fakeWindowState) {
	t.Helper()
	w := fakeState("w", window)
	next := make([]string, presses)
	for i := range next {
		next[i] = "w"
	}
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": w}, next: next, displayList: displays}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = mode
	s.screensOrderedByX = screenOrderingYThenMinX
	s.resizeOnDirectionalMove = resize
	t.Cleanup(s.Close)
	return s, w
}

func TestMoveTraverseAcrossMonitorRightWrapsAndRecordsOpposite(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode SubsequentExecutionMode
	}{
		{"across-monitor", SubsequentAcrossMonitor},
		{"across-and-resize", SubsequentAcrossAndResize},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, w := moveTraverseSession(t, tc.mode, false, moveTraverseDisplays(), Rect{100, 100, 400, 300}, 4)
			performSequence(t, s, w, "move-right", []Rect{
				{600, 263, 400, 300},  // docks to the right edge of display 0
				{1000, 250, 400, 300}, // repeat traverses to display 1's left edge
				{1600, 250, 400, 300}, // move-left was recorded, so this is a first move-right
				{0, 263, 400, 300},    // repeat wraps to display 0's left edge
			})
			if got := s.states[0].lastAction; got != "move-left" {
				t.Fatalf("recorded action = %q; want move-left after the wrap", got)
			}
		})
	}
}

func TestMoveTraverseAcrossMonitorLeftWrapsAndRecordsOpposite(t *testing.T) {
	s, w := moveTraverseSession(t, SubsequentAcrossMonitor, false, moveTraverseDisplays(), Rect{100, 100, 400, 300}, 4)
	performSequence(t, s, w, "move-left", []Rect{
		{0, 263, 400, 300},    // docks to the left edge of display 0
		{1600, 250, 400, 300}, // repeat wraps to display 1's right edge
		{1000, 250, 400, 300}, // move-right was recorded, so this is a first move-left
		{600, 263, 400, 300},  // repeat traverses back to display 0's right edge
	})
}

func TestMoveTraverseWithResizeOnDirectionalMoveLandsAsHalfWidth(t *testing.T) {
	s, w := moveTraverseSession(t, SubsequentAcrossMonitor, true, moveTraverseDisplays(), Rect{100, 100, 400, 300}, 3)
	performSequence(t, s, w, "move-right", []Rect{
		{500, 263, 500, 300},  // first placement is the right half of display 0
		{1000, 250, 500, 300}, // repeat lands as the left half of display 1
		{1500, 250, 500, 300}, // a first move-right on display 1 is its right half
	})
}

func TestMoveTraverseDoesNotTraverseInOtherModes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mode   SubsequentExecutionMode
		resize bool
	}{
		{"none", SubsequentNone, false},
		{"resize", SubsequentResize, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, w := moveTraverseSession(t, tc.mode, tc.resize, moveTraverseDisplays(), Rect{100, 100, 400, 300}, 2)
			performSequence(t, s, w, "move-right", []Rect{{600, 263, 400, 300}, {600, 263, 400, 300}})
		})
	}
}

func TestMoveTraverseResizeModeRepeatStaysOnDisplay(t *testing.T) {
	// With resizeOnDirectionalMove, a repeat in resize mode cycles the size on the same display.
	s, w := moveTraverseSession(t, SubsequentResize, true, moveTraverseDisplays(), Rect{100, 100, 400, 300}, 2)
	performSequence(t, s, w, "move-right", []Rect{{500, 263, 500, 300}})
	if err := s.Perform("move-right"); err != nil {
		t.Fatal(err)
	}
	if w.frame.X < 0 || w.frame.X+w.frame.Width > 1000 {
		t.Fatalf("resize-mode repeat moved off display 0: %+v", w.frame)
	}
}

func TestMoveTraverseSingleDisplayDoesNotTraverse(t *testing.T) {
	displays := []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}}
	s, w := moveTraverseSession(t, SubsequentAcrossMonitor, false, displays, Rect{100, 100, 400, 300}, 2)
	performSequence(t, s, w, "move-right", []Rect{{600, 250, 400, 300}, {600, 250, 400, 300}})
}

func TestMoveTraverseRespectsScreenOrdering(t *testing.T) {
	// The same two displays listed right to left still traverse left to right.
	displays := moveTraverseDisplays()
	reversed := []Display{displays[1], displays[0]}
	s, w := moveTraverseSession(t, SubsequentAcrossMonitor, false, reversed, Rect{100, 100, 400, 300}, 2)
	performSequence(t, s, w, "move-right", []Rect{{600, 263, 400, 300}, {1000, 250, 400, 300}})
}

func TestPlanAcrossMoveWraps(t *testing.T) {
	displays := []Display{
		{Frame: Rect{2000, 0, 1000, 800}, Visible: Rect{2000, 0, 1000, 800}},
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
	}
	for _, tc := range []struct {
		name    string
		current int // index into displays
		action  string
		want    int // index into the ordered displays (x 0, 1000, 2000)
		opposed string
	}{
		{"right from first", 1, "move-right", 1, "move-left"},
		{"right from middle", 2, "move-right", 2, "move-left"},
		{"right wraps from last", 0, "move-right", 0, "move-left"},
		{"left from first wraps to last", 1, "move-left", 2, "move-right"},
		{"left from middle", 2, "move-left", 0, "move-right"},
		{"left from last", 0, "move-left", 1, "move-right"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, opposed := planAcrossMove(displays, tc.current, tc.action, screenOrderingMinX)
			if got != tc.want || opposed != tc.opposed {
				t.Fatalf("planAcrossMove(%d, %s) = %d, %s; want %d, %s", tc.current, tc.action, got, opposed, tc.want, tc.opposed)
			}
		})
	}
}
