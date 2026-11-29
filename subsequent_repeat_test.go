package main

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// repeatCase names one cycling action, the layout its first repeat selects, and
// the screen it is exercised on.
type repeatCase struct {
	name    string
	request string
	next    string
	bounds  Rect
	// centered is the frame "center" leaves between two requests; zero skips
	// the check.
	centered Rect
}

// layout is the expected frame for a cell or compound sixth name.
func (tc repeatCase) layout(t *testing.T, frame Rect, displays []Display, name string) Rect {
	t.Helper()
	return sixthLayout(t, frame, displays, tc.bounds, name)
}

var (
	landscape900 = Rect{Width: 900, Height: 700}
	grid800      = Rect{Width: 1200, Height: 800}
	grid900      = Rect{Width: 1200, Height: 900}
)

func TestRepeatFailedApplyDoesNotAdvance(t *testing.T) {
	for _, tc := range []repeatCase{
		{name: "corner third", request: "top-left-third", next: "top-right-third", bounds: Rect{Width: 1000, Height: 800}},
		{name: "corner sixth", request: "bottom-left-sixth", next: "bottom-center-sixth", bounds: Rect{Width: 1000, Height: 800}},
		{name: "center sixth landscape", request: "top-center-sixth", next: "top-right-two-sixths", bounds: centerSixthLandscape},
		{name: "center sixth portrait", request: "top-center-sixth", next: "bottom-left-two-sixths", bounds: centerSixthPortrait},
	} {
		t.Run(tc.name, func(t *testing.T) {
			displays := screens(tc.bounds)
			s, w := modeSession(t, SubsequentResize, Rect{X: 100, Y: 100, Width: 120, Height: 90}, 3, displays)
			mustPerform(t, s, tc.request)
			mustFail(t, s, w, tc.request)
			mustPerform(t, s, tc.request)
			wantFrame(t, w, tc.layout(t, w.frame, displays, tc.next))
		})
	}
}

// A repeat that cycled monitors records the requested sub-action, so switching
// to resize mode continues from it.
func TestRepeatMonitorReapplyRecordsRequestedSubaction(t *testing.T) {
	for _, tc := range []repeatCase{
		{request: "top-left-third", next: "top-right-third", bounds: landscape900},
		{request: "top-vertical-third", next: "middle-vertical-third", bounds: landscape900},
		{request: "first-vertical-sixth", next: "second-vertical-sixth", bounds: landscape900},
		{request: "first-vertical-eighth", next: "second-vertical-eighth", bounds: landscape900},
		{request: "top-right-sixth", next: "top-center-sixth", bounds: landscape900},
		{request: "top-center-sixth", next: "top-right-two-sixths", bounds: centerSixthLandscape},
	} {
		t.Run(tc.request, func(t *testing.T) {
			displays := screens(tc.bounds)
			s, w := modeSession(t, SubsequentCycleMonitor, Rect{10, 10, 100, 100}, 3, displays)
			s.traverseSingleScreen = true
			mustPerform(t, s, tc.request, tc.request)
			s.subsequentExecutionMode = SubsequentResize
			mustPerform(t, s, tc.request)
			wantFrame(t, w, tc.layout(t, w.frame, displays, tc.next), "after monitor reapply")
		})
	}
}

// With two displays cycle-monitor wins over the sub-action cycle.
func TestRepeatCycleMonitorTakesPrecedence(t *testing.T) {
	for _, tc := range []struct {
		action        string
		first, second Rect
	}{
		{"top-left-third", landscape900, Rect{X: 1000, Width: 1100, Height: 800}},
		{"top-left-sixth", landscape900, Rect{X: 1000, Width: 1100, Height: 800}},
		{"top-center-sixth", landscape900, Rect{X: 1000, Width: 1100, Height: 800}},
		{"bottom-center-sixth", landscape900, Rect{X: 1000, Width: 1100, Height: 800}},
	} {
		t.Run(tc.action, func(t *testing.T) {
			displays := screens(tc.first, tc.second)
			s, w := modeSession(t, SubsequentCycleMonitor, Rect{10, 10, 100, 100}, 2, displays)
			mustPerform(t, s, tc.action, tc.action)
			if want := mustPlacement(t, w.frame, displays, tc.action); w.frame != want || w.frame.X < tc.second.X {
				require.FailNowf(t, "test failure", "cycle-monitor frame=%+v; want destination display layout %+v", w.frame, want)
			}
		})
	}
	// Between equal-sized displays the second frame is the first one shifted.
	for _, tc := range []struct {
		action string
		bounds Rect
	}{
		{"top-vertical-third", landscape900},
		{"top-vertical-two-thirds", landscape900},
		{"top-left-eighth", grid800},
		{"top-left-ninth", grid900},
		{"top-left-twelfth", grid900},
		{"top-left-sixteenth", grid900},
		{"first-vertical-eighth", grid900},
	} {
		t.Run("shifted/"+tc.action, func(t *testing.T) {
			second := tc.bounds
			second.X = tc.bounds.Width
			displays := screens(tc.bounds, second)
			s, w := modeSession(t, SubsequentCycleMonitor, Rect{30, 30, 100, 100}, 2, displays)
			first := mustPlacement(t, w.frame, displays, tc.action)
			next := first
			next.X += second.X
			runSequence(t, s, w, []string{tc.action, tc.action}, []Rect{first, next})
		})
	}
}

// With one display cycle-monitor falls through to the sub-action cycle, unless
// single-screen traversal makes it reapply the request.
func TestRepeatCycleMonitorSingleScreen(t *testing.T) {
	cornerBounds := Rect{X: 50, Y: 20, Width: 1200, Height: 800}
	for _, tc := range []repeatCase{
		{request: "first-third", next: "center-third", bounds: grid800},
		{request: "top-left-third", next: "top-right-third", bounds: cornerBounds},
		{request: "top-vertical-third", next: "middle-vertical-third", bounds: landscape900},
		{request: "top-vertical-two-thirds", next: "bottom-vertical-two-thirds", bounds: landscape900},
		{request: "top-left-eighth", next: "top-center-left-eighth", bounds: grid800},
		{request: "top-left-ninth", next: "top-center-ninth", bounds: grid900},
		{request: "top-left-twelfth", next: "top-center-left-twelfth", bounds: grid900},
		{request: "top-left-sixteenth", next: "top-center-left-sixteenth", bounds: grid900},
		{request: "first-vertical-sixth", next: "second-vertical-sixth", bounds: grid900},
		{request: "top-left-sixth", next: "top-center-sixth", bounds: cornerBounds},
		{request: "top-center-sixth", next: "top-right-two-sixths", bounds: centerSixthLandscape},
		{request: "bottom-center-sixth", next: "bottom-right-two-sixths", bounds: centerSixthLandscape},
	} {
		for _, traverse := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/traverse-%v", tc.request, traverse), func(t *testing.T) {
				displays := screens(tc.bounds)
				s, w := modeSession(t, SubsequentCycleMonitor, Rect{X: 60, Y: 30, Width: 100, Height: 100}, 2, displays)
				s.traverseSingleScreen = traverse
				first := mustPlacement(t, w.frame, displays, tc.request)
				second := first
				if !traverse {
					second = tc.layout(t, w.frame, displays, tc.next)
				}
				runSequence(t, s, w, []string{tc.request, tc.request}, []Rect{first, second})
			})
		}
	}
}

func TestRepeatNoneModeStaysStatic(t *testing.T) {
	for _, tc := range []struct {
		bounds  Rect
		presses int
		actions []string
	}{
		{landscape900, 2, []string{"top-vertical-third", "middle-vertical-third", "bottom-vertical-third", "top-vertical-two-thirds", "bottom-vertical-two-thirds"}},
		{grid800, 2, []string{"top-left-eighth"}},
		{grid900, 2, []string{"top-left-ninth", "top-left-twelfth", "top-left-sixteenth", "first-vertical-eighth", "last-vertical-sixth"}},
		{centerSixthLandscape, 3, []string{"top-center-sixth", "bottom-center-sixth"}},
	} {
		for _, action := range tc.actions {
			t.Run(action, func(t *testing.T) {
				displays := screens(tc.bounds)
				s, w := modeSession(t, SubsequentNone, Rect{30, 30, 100, 100}, tc.presses, displays)
				want := mustPlacement(t, w.frame, displays, action)
				for range tc.presses {
					runSequence(t, s, w, []string{action}, []Rect{want})
				}
			})
		}
	}
}

// A sub-action cycle advances only after a successful write and restarts after
// a different action, an external move, or a restore.
func TestRepeatCycleAdvancesAndRestarts(t *testing.T) {
	for _, tc := range []repeatCase{
		{request: "top-left-eighth", next: "top-center-left-eighth", bounds: grid800, centered: Rect{450, 200, 300, 400}},
		{request: "top-left-ninth", next: "top-center-ninth", bounds: grid900, centered: Rect{400, 300, 400, 300}},
		{request: "top-left-twelfth", next: "top-center-left-twelfth", bounds: grid900},
		{request: "top-left-sixteenth", next: "top-center-left-sixteenth", bounds: grid900},
		{request: "first-vertical-sixth", next: "second-vertical-sixth", bounds: grid900},
		{request: "last-vertical-sixth", next: "fifth-vertical-sixth", bounds: grid900},
		{request: "first-vertical-eighth", next: "second-vertical-eighth", bounds: grid900},
		{request: "last-vertical-eighth", next: "seventh-vertical-eighth", bounds: grid900},
	} {
		t.Run(tc.request, func(t *testing.T) {
			displays := screens(tc.bounds)
			start := Rect{30, 30, 100, 100}
			setup := func(t *testing.T, presses int) (s *actionSession, w *fakeWindowState, first, next Rect) {
				s, w = modeSession(t, SubsequentResize, start, presses, displays)
				return s, w, mustPlacement(t, start, displays, tc.request), mustPlacement(t, start, displays, tc.next)
			}
			t.Run("failed apply does not advance", func(t *testing.T) {
				s, w, _, next := setup(t, 3)
				mustPerform(t, s, tc.request)
				mustFail(t, s, w, tc.request)
				mustPerform(t, s, tc.request)
				wantFrame(t, w, next, "retry")
			})
			t.Run("different action restarts", func(t *testing.T) {
				s, w, first, next := setup(t, 4)
				runSequence(t, s, w, []string{tc.request, tc.request}, []Rect{first, next})
				mustPerform(t, s, "center")
				if tc.centered != (Rect{}) {
					wantFrame(t, w, tc.centered, "center")
				}
				runSequence(t, s, w, []string{tc.request}, []Rect{first})
			})
			t.Run("external move restarts", func(t *testing.T) {
				s, w, first, next := setup(t, 3)
				runSequence(t, s, w, []string{tc.request, tc.request}, []Rect{first, next})
				w.frame = Rect{500, 300, 120, 90}
				runSequence(t, s, w, []string{tc.request}, []Rect{first})
			})
			t.Run("restore restarts", func(t *testing.T) {
				s, w, first, _ := setup(t, 4)
				mustPerform(t, s, tc.request, tc.request, "restore", tc.request)
				wantFrame(t, w, first, "after restore")
			})
		})
	}
}
