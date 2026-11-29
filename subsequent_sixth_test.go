package main

import (
	"math"
	"testing"
)

// cornerSixthExpected lists the cells a corner-sixth request visits over n presses
// from a fresh window: the requested cell first, then one step per press in the
// request's direction through the given orientation's visual order.
func cornerSixthExpected(order []string, action string, n int) []string {
	step := 1
	if action == "top-right-sixth" || action == "bottom-right-sixth" {
		step = -1
	}
	start := 0
	for i, name := range order {
		if name == action {
			start = i
		}
	}
	out := make([]string, n)
	for i := range out {
		out[i] = order[((start+step*i)%len(order)+len(order))%len(order)]
	}
	return out
}

var cornerSixthLandscapeOrder = []string{"top-left-sixth", "top-center-sixth", "top-right-sixth", "bottom-left-sixth", "bottom-center-sixth", "bottom-right-sixth"}

var cornerSixthPortraitOrder = []string{"top-left-sixth", "top-right-sixth", "top-center-sixth", "bottom-center-sixth", "bottom-left-sixth", "bottom-right-sixth"}

func TestCornerSixthRepeatSequenceLandscapeAndPortrait(t *testing.T) {
	cases := []struct {
		name   string
		bounds Rect
		order  []string
	}{
		{"landscape", Rect{X: -40, Y: 20, Width: 1000, Height: 700}, cornerSixthLandscapeOrder},
		{"portrait", Rect{X: -40, Y: 20, Width: 700, Height: 1000}, cornerSixthPortraitOrder},
	}
	for _, tc := range cases {
		displays := []Display{{Frame: tc.bounds, Visible: tc.bounds}}
		for _, action := range []string{"top-left-sixth", "bottom-left-sixth", "top-right-sixth", "bottom-right-sixth"} {
			t.Run(tc.name+"/"+action, func(t *testing.T) {
				const presses = 7
				window := fakeState("a", Rect{X: 100, Y: 100, Width: 120, Height: 90})
				next := make([]string, presses)
				actions := make([]string, presses)
				layouts := make([]Rect, presses)
				for i := range next {
					next[i], actions[i] = "a", action
				}
				for i, cell := range cornerSixthExpected(tc.order, action, presses) {
					layouts[i] = mustPlacement(t, window.frame, displays, cell)
				}
				backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: next, displayList: displays}
				s := newFakeSession(backend, false)
				s.subsequentExecutionMode = SubsequentResize
				defer s.Close()
				runSequence(t, s, window, actions, layouts)
			})
		}
	}
}

func TestCornerSixthCrossRequestAndNoneMode(t *testing.T) {
	displays := []Display{{Visible: Rect{X: -50, Y: -30, Width: 1201, Height: 801}}}
	window := fakeState("a", Rect{X: 10, Y: 10, Width: 200, Height: 100})
	backend := windowBackend(window, 6, displays)
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentResize
	defer s.Close()
	// Cycling top-left-sixth to top-right leaves the last sub-position on top-right,
	// so a top-right request continues leftward; bottom-right starts at its own cell.
	actions := []string{"top-left-sixth", "top-left-sixth", "top-left-sixth", "top-right-sixth", "bottom-right-sixth", "bottom-right-sixth"}
	layouts := []Rect{
		mustPlacement(t, window.frame, displays, "top-left-sixth"),
		mustPlacement(t, window.frame, displays, "top-center-sixth"),
		mustPlacement(t, window.frame, displays, "top-right-sixth"),
		mustPlacement(t, window.frame, displays, "top-center-sixth"),
		mustPlacement(t, window.frame, displays, "bottom-right-sixth"),
		mustPlacement(t, window.frame, displays, "bottom-center-sixth"),
	}
	runSequence(t, s, window, actions, layouts)

	s, window = modeSession(t, SubsequentNone, Rect{X: 10, Y: 10, Width: 200, Height: 100}, 4, displays)
	for _, action := range []string{"top-left-sixth", "bottom-right-sixth"} {
		want := mustPlacement(t, window.frame, displays, action)
		runSequence(t, s, window, []string{action, action}, []Rect{want, want})
	}
}

func TestCornerSixthExternalMoveResetsToRequestedCell(t *testing.T) {
	displays := []Display{{Frame: Rect{Width: 1000, Height: 700}, Visible: Rect{Width: 1000, Height: 700}}}
	s, window := modeSession(t, SubsequentResize, Rect{X: 10, Y: 10, Width: 100, Height: 100}, 3, displays)
	runSequence(t, s, window, []string{"top-left-sixth"}, []Rect{mustPlacement(t, window.frame, displays, "top-left-sixth")})
	window.frame = Rect{X: 333, Y: 222, Width: 300, Height: 200}
	runSequence(t, s, window, []string{"top-left-sixth", "top-left-sixth"}, []Rect{
		mustPlacement(t, window.frame, displays, "top-left-sixth"),
		mustPlacement(t, window.frame, displays, "top-center-sixth"),
	})
}

// Bounds with non-zero origins and sizes not divisible by 2 or 3.
var (
	centerSixthLandscape = Rect{X: -37, Y: 23, Width: 1001, Height: 701}
	centerSixthPortrait  = Rect{X: 41, Y: -17, Width: 701, Height: 1001}
)

var twoSixthsNames = map[string]bool{
	"top-left-two-sixths": true, "top-right-two-sixths": true,
	"bottom-left-two-sixths": true, "bottom-right-two-sixths": true,
}

// twoSixthsWant computes an expected compound rectangle from explicit floors.
func twoSixthsWant(b Rect, name string) Rect {
	portrait := b.Width <= b.Height
	w, h := math.Floor(b.Width*2/3), math.Floor(b.Height/2)
	if portrait {
		w, h = math.Floor(b.Width/2), math.Floor(b.Height*2/3)
	}
	x, y := b.X, b.Y
	switch name {
	case "top-right-two-sixths":
		x = b.X + b.Width - w
	case "bottom-left-two-sixths":
		y = b.Y + b.Height - h
	case "bottom-right-two-sixths":
		x, y = b.X+b.Width-w, b.Y+b.Height-h
	}
	return Rect{X: x, Y: y, Width: w, Height: h}
}

// sixthLayout returns the expected rectangle for a cell or compound name.
func sixthLayout(t *testing.T, frame Rect, displays []Display, b Rect, name string) Rect {
	t.Helper()
	if twoSixthsNames[name] {
		return twoSixthsWant(b, name)
	}
	return mustPlacement(t, frame, displays, name)
}

func TestCenterSixthRepeatCyclesForEveryOrientation(t *testing.T) {
	cases := []struct {
		name   string
		bounds Rect
		action string
		cycle  []string
	}{
		{"landscape/top", centerSixthLandscape, "top-center-sixth", []string{"top-center-sixth", "top-right-two-sixths", "top-left-two-sixths"}},
		{"portrait/top", centerSixthPortrait, "top-center-sixth", []string{"top-center-sixth", "bottom-left-two-sixths", "top-left-two-sixths"}},
		{"landscape/bottom", centerSixthLandscape, "bottom-center-sixth", []string{"bottom-center-sixth", "bottom-right-two-sixths", "bottom-left-two-sixths"}},
		{"portrait/bottom", centerSixthPortrait, "bottom-center-sixth", []string{"bottom-center-sixth", "bottom-right-two-sixths", "top-right-two-sixths"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			displays := []Display{{Frame: tc.bounds, Visible: tc.bounds}}
			const presses = 7
			window := fakeState("a", Rect{X: 100, Y: 100, Width: 120, Height: 90})
			initial := window.frame
			next := make([]string, presses)
			actions := make([]string, presses)
			layouts := make([]Rect, presses)
			for i := range next {
				next[i], actions[i] = "a", tc.action
				layouts[i] = sixthLayout(t, initial, displays, tc.bounds, tc.cycle[i%len(tc.cycle)])
			}
			backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: next, displayList: displays}
			s := newFakeSession(backend, false)
			s.subsequentExecutionMode = SubsequentResize
			defer s.Close()
			runSequence(t, s, window, actions, layouts)
		})
	}
}

func TestCenterSixthCrossRequestsAndNeighbours(t *testing.T) {
	cases := []struct {
		name    string
		bounds  Rect
		actions []string
		cells   []string
	}{
		// A corner cycle ending on top-center leaves that sub-position; the next
		// top-center request then uses the landscape two-sixths step.
		{"landscape corner-to-center", centerSixthLandscape,
			[]string{"top-left-sixth", "top-left-sixth", "top-center-sixth"},
			[]string{"top-left-sixth", "top-center-sixth", "top-right-two-sixths"}},
		{"portrait corner-to-center", centerSixthPortrait,
			[]string{"top-left-sixth", "top-left-sixth", "top-left-sixth", "top-center-sixth"},
			[]string{"top-left-sixth", "top-right-sixth", "top-center-sixth", "bottom-left-two-sixths"}},
		// A different center request starts at its ordinary cell.
		{"landscape center-to-other-center", centerSixthLandscape,
			[]string{"top-center-sixth", "top-center-sixth", "bottom-center-sixth"},
			[]string{"top-center-sixth", "top-right-two-sixths", "bottom-center-sixth"}},
		// A corner request after a compound places its own ordinary cell, then
		// continues its corner cycle.
		{"landscape compound-to-corner", centerSixthLandscape,
			[]string{"top-center-sixth", "top-center-sixth", "top-left-sixth", "top-left-sixth"},
			[]string{"top-center-sixth", "top-right-two-sixths", "top-left-sixth", "top-center-sixth"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			displays := []Display{{Frame: tc.bounds, Visible: tc.bounds}}
			window := fakeState("a", Rect{X: 100, Y: 100, Width: 120, Height: 90})
			initial := window.frame
			layouts := make([]Rect, len(tc.cells))
			for i, cell := range tc.cells {
				layouts[i] = sixthLayout(t, initial, displays, tc.bounds, cell)
			}
			next := make([]string, len(tc.actions))
			for i := range next {
				next[i] = "a"
			}
			backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: next, displayList: displays}
			s := newFakeSession(backend, false)
			s.subsequentExecutionMode = SubsequentResize
			defer s.Close()
			runSequence(t, s, window, tc.actions, layouts)
		})
	}
}

func TestCenterSixthNoneModeStaysStaticAndExternalMoveResets(t *testing.T) {
	displays := []Display{{Frame: centerSixthLandscape, Visible: centerSixthLandscape}}
	for _, action := range []string{"top-center-sixth", "bottom-center-sixth"} {
		window := fakeState("a", Rect{X: 100, Y: 100, Width: 120, Height: 90})
		backend := windowBackend(window, 3, displays)
		s := newFakeSession(backend, false)
		s.subsequentExecutionMode = SubsequentNone
		defer s.Close()
		want := mustPlacement(t, window.frame, displays, action)
		runSequence(t, s, window, []string{action, action, action}, []Rect{want, want, want})
	}

	window := fakeState("b", Rect{X: 100, Y: 100, Width: 120, Height: 90})
	backend := windowBackend(window, 3, displays)
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentResize
	defer s.Close()
	runSequence(t, s, window, []string{"top-center-sixth"}, []Rect{mustPlacement(t, window.frame, displays, "top-center-sixth")})
	window.frame = Rect{X: 333, Y: 222, Width: 300, Height: 200}
	runSequence(t, s, window, []string{"top-center-sixth", "top-center-sixth"}, []Rect{
		mustPlacement(t, window.frame, displays, "top-center-sixth"),
		twoSixthsWant(centerSixthLandscape, "top-right-two-sixths"),
	})
}
