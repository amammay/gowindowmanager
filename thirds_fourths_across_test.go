package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func acrossDisplaysForThirdFourth() []Display {
	return []Display{
		{Frame: Rect{X: 0, Y: 0, Width: 100, Height: 100}, Visible: Rect{X: 0, Y: 0, Width: 100, Height: 100}},
		{Frame: Rect{X: -200, Y: 200, Width: 100, Height: 100}, Visible: Rect{X: -200, Y: 200, Width: 100, Height: 100}},
		{Frame: Rect{X: 200, Y: 200, Width: 100, Height: 100}, Visible: Rect{X: 200, Y: 200, Width: 100, Height: 100}},
	}
}

func acrossThirdFourthSession(frame Rect, displays []Display, ordering int) (*actionSession, *fakeWindowState) {
	state := fakeState("a", frame)
	backend := windowBackend(state, 4, displays)
	settings := DefaultSettings()
	settings.SubsequentExecutionMode = SubsequentAcrossMonitor
	settings.ThirdsAndFourthsAcrossDisplays = true
	settings.ScreensOrderedByX = ordering
	session := newActionSession(settings)
	session.open, session.displays = backend.open, backend.displays
	return session, state
}

func TestThirdsAndFourthsAcrossDisplaysUsesConfiguredOrderAndCrossRequest(t *testing.T) {
	displays := acrossDisplaysForThirdFourth()
	t.Run("y then x order wraps previous to C and opposite request advances to A", func(t *testing.T) {
		session, state := acrossThirdFourthSession(Rect{X: 20, Y: 20, Width: 20, Height: 20}, displays, screenOrderingYThenMinX)
		defer session.Close()
		mustPerform(t, session, "first-third", "first-third")
		wantFrame(t, state, Rect{X: 200, Y: 267, Width: 100, Height: 33}, "first-third across target")
		if got := session.states[0]; got.lastAction != "last-third" || got.lastSubPosition != "third-end" {
			require.FailNowf(t, "test failure", "recorded cross result action=%q sub=%q", got.lastAction, got.lastSubPosition)
		}
		mustPerform(t, session, "last-third")
		wantFrame(t, state, Rect{X: 0, Y: 0, Width: 100, Height: 33}, "opposite cross request")
		if got := session.states[0]; got.lastAction != "first-third" || got.lastSubPosition != "third-start" {
			require.FailNowf(t, "test failure", "recorded reverse result action=%q sub=%q", got.lastAction, got.lastSubPosition)
		}
	})
	t.Run("minimum-x ordering selects B as previous", func(t *testing.T) {
		session, state := acrossThirdFourthSession(Rect{X: 20, Y: 20, Width: 20, Height: 20}, displays, screenOrderingMinX)
		defer session.Close()
		mustPerform(t, session, "first-fourth", "first-fourth")
		wantFrame(t, state, Rect{X: -200, Y: 275, Width: 100, Height: 25}, "first-fourth in configured previous display")
		if got := session.states[0]; got.lastAction != "last-fourth" || got.lastSubPosition != "fourth-end" {
			require.FailNowf(t, "test failure", "recorded fourth result action=%q sub=%q", got.lastAction, got.lastSubPosition)
		}
	})
}

func TestThirdsAndFourthsAcrossDisplaysUsesDestinationOrientationAndReverseEdge(t *testing.T) {
	displays := []Display{
		{Frame: Rect{X: 0, Y: 0, Width: 100, Height: 80}, Visible: Rect{X: 0, Y: 0, Width: 100, Height: 80}},
		{Frame: Rect{X: 150, Y: 0, Width: 80, Height: 120}, Visible: Rect{X: 150, Y: 0, Width: 80, Height: 120}},
	}
	session, state := acrossThirdFourthSession(Rect{X: 20, Y: 20, Width: 20, Height: 20}, displays, screenOrderingMinX)
	defer session.Close()
	mustPerform(t, session, "first-third", "first-third")
	wantFrame(t, state, Rect{X: 150, Y: 80, Width: 80, Height: 40}, "landscape-to-portrait opposite third")
	// A last-edge action traverses forward and returns the first edge on display 0.
	mustPerform(t, session, "last-fourth", "last-fourth")
	wantFrame(t, state, Rect{X: 0, Y: 0, Width: 25, Height: 80}, "last-fourth forward target")
	if got := session.states[0]; got.lastAction != "first-fourth" || got.lastSubPosition != "fourth-start" {
		require.FailNowf(t, "test failure", "recorded reverse edge action=%q sub=%q", got.lastAction, got.lastSubPosition)
	}
}

func TestThirdsAndFourthsAcrossDisplaysFallbacksAndFailedApply(t *testing.T) {
	multi := acrossDisplaysForThirdFourth()
	t.Run("disabled or non-across mode keeps local cycling", func(t *testing.T) {
		for _, tc := range []struct {
			name    string
			enabled bool
			mode    SubsequentExecutionMode
		}{
			{"disabled", false, SubsequentAcrossMonitor},
			{"other repeat mode", true, SubsequentResize},
		} {
			t.Run(tc.name, func(t *testing.T) {
				session, state := acrossThirdFourthSession(Rect{X: 20, Y: 20, Width: 20, Height: 20}, multi, screenOrderingYThenMinX)
				defer session.Close()
				session.thirdsAndFourthsAcrossDisplays = tc.enabled
				session.subsequentExecutionMode = tc.mode
				mustPerform(t, session, "first-third", "first-third")
				want := mustPlacement(t, state.frame, multi, "center-third")
				wantFrame(t, state, want, "local cycle")
			})
		}
	})
	t.Run("one display retains existing local cycle", func(t *testing.T) {
		display := []Display{{Frame: Rect{Width: 1200, Height: 800}, Visible: Rect{Width: 1200, Height: 800}}}
		session, state := acrossThirdFourthSession(Rect{X: 10, Y: 10, Width: 20, Height: 20}, display, screenOrderingYThenMinX)
		defer session.Close()
		mustPerform(t, session, "first-third", "first-third")
		wantFrame(t, state, Rect{X: 400, Y: 0, Width: 400, Height: 800}, "single-display fallback")
	})
	t.Run("different action resets before another edge request", func(t *testing.T) {
		session, state := acrossThirdFourthSession(Rect{X: 20, Y: 20, Width: 20, Height: 20}, multi, screenOrderingYThenMinX)
		defer session.Close()
		mustPerform(t, session, "first-third", "center", "first-third")
		wantFrame(t, state, Rect{X: 0, Y: 0, Width: 100, Height: 33}, "post-reset first-third")
	})
	t.Run("failed cross placement does not advance history", func(t *testing.T) {
		session, state := acrossThirdFourthSession(Rect{X: 20, Y: 20, Width: 20, Height: 20}, multi, screenOrderingYThenMinX)
		defer session.Close()
		mustPerform(t, session, "first-third")
		before := *session.states[0]
		mustFail(t, session, state, "first-third")
		if session.states[0].lastAction != before.lastAction || session.states[0].lastSubPosition != before.lastSubPosition || state.frame != before.lastFrame {
			require.FailNowf(t, "test failure", "failed cross advanced state: last=%q/%q frame=%+v", session.states[0].lastAction, session.states[0].lastSubPosition, state.frame)
		}
		mustPerform(t, session, "first-third")
		wantFrame(t, state, Rect{X: 200, Y: 267, Width: 100, Height: 33}, "retry cross target")
	})
}

func TestEnablingAcrossTraversalSuppressesLocalCrossRequestCycle(t *testing.T) {
	displays := acrossDisplaysForThirdFourth()
	s, state := acrossThirdFourthSession(Rect{X: 20, Y: 20, Width: 20, Height: 20}, displays, screenOrderingYThenMinX)
	defer s.Close()
	s.thirdsAndFourthsAcrossDisplays = false
	mustPerform(t, s, "first-third", "first-third", "first-third")
	s.thirdsAndFourthsAcrossDisplays = true
	mustPerform(t, s, "last-third")
	wantFrame(t, state, Rect{X: 0, Y: 67, Width: 100, Height: 33}, "non-repeated opposite request")
}

func TestAcrossTraversalUsesSelectedGroupAction(t *testing.T) {
	displays := acrossDisplaysForThirdFourth()
	s, state := acrossThirdFourthSession(Rect{X: 20, Y: 20, Width: 20, Height: 20}, displays, screenOrderingYThenMinX)
	defer s.Close()
	group := Shortcut{Key: "A", Modifiers: []string{"Command"}, Actions: []string{"first-third", "last-third"}}
	for _, want := range []Rect{{X: 0, Y: 0, Width: 100, Height: 33}, {X: 0, Y: 67, Width: 100, Height: 33}, {X: 0, Y: 0, Width: 100, Height: 33}} {
		mustShortcut(t, s, group)
		wantFrame(t, state, want, "group")
	}
}
