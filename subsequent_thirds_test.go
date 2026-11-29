package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestThirdActionsCycleForwardReverseInEveryNonNoneMode(t *testing.T) {
	modeList := []SubsequentExecutionMode{SubsequentResize, SubsequentSwitchSides, SubsequentCycleMonitor, SubsequentResizeAndCycleQuadrants, SubsequentAcrossMonitor, SubsequentAcrossAndResize}
	bounds := Rect{-1001, -101, 1201, 801}
	display := []Display{{Frame: bounds, Visible: bounds}}
	for _, mode := range modeList {
		t.Run(string(mode)+"-forward", func(t *testing.T) {
			a := fakeState("a", Rect{-900, -50, 100, 100})
			b := windowBackend(a, 4, display)
			s := newFakeSession(b, false)
			s.subsequentExecutionMode = mode
			defer s.Close()
			r1 := mustPlacement(t, a.frame, display, "first-third")
			r2 := mustPlacement(t, a.frame, display, "center-third")
			r3 := mustPlacement(t, a.frame, display, "last-third")
			runSequence(t, s, a, []string{"first-third", "first-third", "first-third", "first-third"}, []Rect{r1, r2, r3, r1})
		})
		t.Run(string(mode)+"-reverse", func(t *testing.T) {
			a := fakeState("a", Rect{-900, -50, 100, 100})
			b := windowBackend(a, 4, display)
			s := newFakeSession(b, false)
			s.subsequentExecutionMode = mode
			defer s.Close()
			r1 := mustPlacement(t, a.frame, display, "last-third")
			r2 := mustPlacement(t, a.frame, display, "center-third")
			r3 := mustPlacement(t, a.frame, display, "first-third")
			runSequence(t, s, a, []string{"last-third", "last-third", "last-third", "last-third"}, []Rect{r1, r2, r3, r1})
		})
	}
}

func TestEmptyModeRetainsStaticBehavior(t *testing.T) {
	ds := []Display{{Visible: Rect{0, 0, 1200, 800}}}
	a := fakeState("a", Rect{10, 10, 100, 100})
	b := windowBackend(a, 2, ds)
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = ""
	defer s.Close()
	want := mustPlacement(t, a.frame, ds, "first-third")
	mustPerform(t, s, "first-third", "first-third")
	wantFrame(t, a, want, "empty mode unexpectedly cycled")
}

func TestFourthActionsCycleForwardAndReverse(t *testing.T) {
	bounds := Rect{0, 0, 1201, 801}
	ds := []Display{{Frame: bounds, Visible: bounds}}
	for _, tt := range []struct {
		action  string
		actions []string
		layouts []string
	}{
		{"first-fourth", []string{"first-fourth", "first-fourth", "first-fourth", "first-fourth"}, []string{"first-fourth", "second-fourth", "third-fourth", "last-fourth"}},
		{"last-fourth", []string{"last-fourth", "last-fourth", "last-fourth", "last-fourth"}, []string{"last-fourth", "third-fourth", "second-fourth", "first-fourth"}},
	} {
		t.Run(tt.action, func(t *testing.T) {
			s, a := modeSession(t, SubsequentResize, Rect{30, 30, 100, 100}, 4, ds)
			want := make([]Rect, len(tt.layouts))
			for i, l := range tt.layouts {
				want[i] = mustPlacement(t, a.frame, ds, l)
			}
			runSequence(t, s, a, tt.actions, want)
		})
	}
}

func TestThirdFourthCrossRequestsAndDirectActions(t *testing.T) {
	ds := []Display{{Visible: Rect{0, 0, 1200, 800}}}
	t.Run("third opposite-edge cross request", func(t *testing.T) {
		a := fakeState("a", Rect{10, 10, 100, 100})
		b := windowBackend(a, 4, ds)
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentResize
		defer s.Close()
		runSequence(t, s, a, []string{"first-third", "first-third", "first-third", "last-third"}, []Rect{{0, 0, 400, 800}, {400, 0, 400, 800}, {800, 0, 400, 800}, {400, 0, 400, 800}})
	})
	t.Run("fourth cross request", func(t *testing.T) {
		a := fakeState("a", Rect{10, 10, 100, 100})
		b := windowBackend(a, 5, ds)
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentResize
		defer s.Close()
		runSequence(t, s, a, []string{"first-fourth", "first-fourth", "first-fourth", "first-fourth", "last-fourth"}, []Rect{{0, 0, 300, 800}, {300, 0, 300, 800}, {600, 0, 300, 800}, {900, 0, 300, 800}, {600, 0, 300, 800}})
	})
	t.Run("direct center resets requested edge", func(t *testing.T) {
		a := fakeState("a", Rect{10, 10, 100, 100})
		b := windowBackend(a, 3, ds)
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentResize
		defer s.Close()
		runSequence(t, s, a, []string{"center-third", "first-third", "second-fourth"}, []Rect{mustPlacement(t, a.frame, ds, "center-third"), mustPlacement(t, a.frame, ds, "first-third"), mustPlacement(t, a.frame, ds, "second-fourth")})
	})
}

func TestTwoAndThreeFractionActionsToggleBySubPosition(t *testing.T) {
	ds := []Display{{Visible: Rect{0, 0, 1200, 800}}}
	for _, pair := range [][]string{{"first-two-thirds", "last-two-thirds"}, {"first-three-fourths", "last-three-fourths"}} {
		for _, start := range []int{0, 1} {
			name, opposite := pair[start], pair[1-start]
			t.Run(name, func(t *testing.T) {
				a := fakeState(name, Rect{10, 10, 100, 100})
				b := windowBackend(a, 3, ds)
				s := newFakeSession(b, false)
				s.subsequentExecutionMode = SubsequentSwitchSides
				defer s.Close()
				want := []Rect{
					mustPlacement(t, a.frame, ds, name),
					mustPlacement(t, a.frame, ds, opposite),
					mustPlacement(t, a.frame, ds, name),
				}
				// Same-action presses must toggle in both directions; alternating
				// requested actions would only prove static placement works.
				runSequence(t, s, a, []string{name, name, name}, want)
			})
		}
	}
}

func TestFourthActionsTransitionThroughThreeFourthsToCenterHalf(t *testing.T) {
	ds := []Display{{Visible: Rect{0, 0, 1200, 800}}}
	for _, tt := range []struct {
		request string
		layouts []string
	}{
		{"second-fourth", []string{"second-fourth", "last-three-fourths", "center-half"}},
		{"third-fourth", []string{"third-fourth", "first-three-fourths", "center-half"}},
	} {
		t.Run(tt.request, func(t *testing.T) {
			s, a := modeSession(t, SubsequentResize, Rect{10, 10, 100, 100}, 3, ds)
			want := make([]Rect, len(tt.layouts))
			for i, layout := range tt.layouts {
				want[i] = mustPlacement(t, a.frame, ds, layout)
			}
			runSequence(t, s, a, []string{tt.request, tt.request, tt.request}, want)
		})
	}
}

func TestThirdFourthManualMoveResetsTransition(t *testing.T) {
	ds := []Display{{Visible: Rect{0, 0, 1200, 800}}}
	s, w := modeSession(t, SubsequentResize, Rect{10, 10, 100, 100}, 3, ds)
	mustPerform(t, s, "first-third")
	// Simulate a manual move between shortcut executions.
	w.frame = Rect{25, 35, 200, 150}
	mustPerform(t, s, "first-third")
	want := mustPlacement(t, Rect{25, 35, 200, 150}, ds, "first-third")
	if w.frame != want || s.states[0].lastSubPosition != "third-start" {
		require.FailNowf(t, "test failure", "manual move did not restart at first-third: frame=%+v want=%+v sub=%q", w.frame, want, s.states[0].lastSubPosition)
	}
}

func TestThirdFourthPortraitGeometryAndCycleMonitorPrecedence(t *testing.T) {
	portrait := Rect{-701, -1001, 701, 1001}
	ds := []Display{{Frame: portrait, Visible: portrait}}
	s, a := modeSession(t, SubsequentResize, Rect{-600, -900, 100, 100}, 3, ds)
	first := mustPlacement(t, a.frame, ds, "first-third")
	center := mustPlacement(t, a.frame, ds, "center-third")
	mustPerform(t, s, "first-third", "first-third")
	if a.frame != center {
		require.FailNowf(t, "test failure", "portrait cycle got %+v want existing center-third geometry %+v (first %+v)", a.frame, center, first)
	}

	d0 := Display{Frame: Rect{0, 0, 400, 300}, Visible: Rect{0, 0, 400, 300}}
	d1 := Display{Frame: Rect{400, 0, 800, 600}, Visible: Rect{400, 0, 800, 600}}
	screens := []Display{d0, d1}
	cs, w := modeSession(t, SubsequentCycleMonitor, Rect{10, 10, 100, 100}, 2, screens)
	mustPerform(t, cs, "first-third", "first-third")
	expected := placeOn(Rect{10, 10, 100, 100}, d1.Visible, mustAction("first-third"))
	if w.frame.X != 400 || w.frame.Width != expected.Width || cs.states[0].lastSubPosition != "third-start" {
		require.FailNowf(t, "test failure", "cycle-monitor did not reset to destination start layout: frame=%+v sub=%q", w.frame, cs.states[0].lastSubPosition)
	}
}

func TestThirdFourthFailureAndRestoreResetSubposition(t *testing.T) {
	ds := []Display{{Visible: Rect{0, 0, 1200, 800}}}
	s, a := modeSession(t, SubsequentResize, Rect{10, 10, 100, 100}, 5, ds)
	mustPerform(t, s, "first-third")
	mustFail(t, s, a, "first-third")
	mustPerform(t, s, "first-third")
	wantFrame(t, a, Rect{400, 0, 400, 800}, "failed action advanced third cycle")
	mustPerform(t, s, "restore", "first-third")
	wantFrame(t, a, Rect{0, 0, 400, 800}, "restore did not clear subposition")
}
