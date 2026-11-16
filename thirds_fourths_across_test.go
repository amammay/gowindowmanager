package main

import (
	"errors"
	"testing"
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
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": state}, next: []string{"a", "a", "a", "a"}, displayList: displays}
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
		if err := session.Perform("first-third"); err != nil {
			t.Fatal(err)
		}
		if err := session.Perform("first-third"); err != nil {
			t.Fatal(err)
		}
		if want := (Rect{X: 200, Y: 267, Width: 100, Height: 33}); state.frame != want {
			t.Fatalf("first-third across target = %+v; want %+v", state.frame, want)
		}
		if got := session.states[0]; got.lastAction != "last-third" || got.lastSubPosition != "third-end" {
			t.Fatalf("recorded cross result action=%q sub=%q", got.lastAction, got.lastSubPosition)
		}
		if err := session.Perform("last-third"); err != nil {
			t.Fatal(err)
		}
		if want := (Rect{X: 0, Y: 0, Width: 100, Height: 33}); state.frame != want {
			t.Fatalf("opposite cross request = %+v; want %+v", state.frame, want)
		}
		if got := session.states[0]; got.lastAction != "first-third" || got.lastSubPosition != "third-start" {
			t.Fatalf("recorded reverse result action=%q sub=%q", got.lastAction, got.lastSubPosition)
		}
	})
	t.Run("minimum-x ordering selects B as previous", func(t *testing.T) {
		session, state := acrossThirdFourthSession(Rect{X: 20, Y: 20, Width: 20, Height: 20}, displays, screenOrderingMinX)
		defer session.Close()
		if err := session.Perform("first-fourth"); err != nil {
			t.Fatal(err)
		}
		if err := session.Perform("first-fourth"); err != nil {
			t.Fatal(err)
		}
		if want := (Rect{X: -200, Y: 275, Width: 100, Height: 25}); state.frame != want {
			t.Fatalf("first-fourth in configured previous display = %+v; want %+v", state.frame, want)
		}
		if got := session.states[0]; got.lastAction != "last-fourth" || got.lastSubPosition != "fourth-end" {
			t.Fatalf("recorded fourth result action=%q sub=%q", got.lastAction, got.lastSubPosition)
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
	if err := session.Perform("first-third"); err != nil {
		t.Fatal(err)
	}
	if err := session.Perform("first-third"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{X: 150, Y: 80, Width: 80, Height: 40}); state.frame != want {
		t.Fatalf("landscape-to-portrait opposite third = %+v; want %+v", state.frame, want)
	}
	// A last-edge action traverses forward and returns the first edge on display 0.
	if err := session.Perform("last-fourth"); err != nil {
		t.Fatal(err)
	}
	if err := session.Perform("last-fourth"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{X: 0, Y: 0, Width: 25, Height: 80}); state.frame != want {
		t.Fatalf("last-fourth forward target = %+v; want %+v", state.frame, want)
	}
	if got := session.states[0]; got.lastAction != "first-fourth" || got.lastSubPosition != "fourth-start" {
		t.Fatalf("recorded reverse edge action=%q sub=%q", got.lastAction, got.lastSubPosition)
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
				if err := session.Perform("first-third"); err != nil {
					t.Fatal(err)
				}
				if err := session.Perform("first-third"); err != nil {
					t.Fatal(err)
				}
				want := mustPlacement(t, state.frame, multi, "center-third")
				if state.frame != want {
					t.Fatalf("local cycle = %+v; want %+v", state.frame, want)
				}
			})
		}
	})
	t.Run("one display retains existing local cycle", func(t *testing.T) {
		display := []Display{{Frame: Rect{Width: 1200, Height: 800}, Visible: Rect{Width: 1200, Height: 800}}}
		session, state := acrossThirdFourthSession(Rect{X: 10, Y: 10, Width: 20, Height: 20}, display, screenOrderingYThenMinX)
		defer session.Close()
		if err := session.Perform("first-third"); err != nil {
			t.Fatal(err)
		}
		if err := session.Perform("first-third"); err != nil {
			t.Fatal(err)
		}
		if want := (Rect{X: 400, Y: 0, Width: 400, Height: 800}); state.frame != want {
			t.Fatalf("single-display fallback = %+v; want %+v", state.frame, want)
		}
	})
	t.Run("different action resets before another edge request", func(t *testing.T) {
		session, state := acrossThirdFourthSession(Rect{X: 20, Y: 20, Width: 20, Height: 20}, multi, screenOrderingYThenMinX)
		defer session.Close()
		for _, action := range []string{"first-third", "center", "first-third"} {
			if err := session.Perform(action); err != nil {
				t.Fatal(err)
			}
		}
		if want := (Rect{X: 0, Y: 0, Width: 100, Height: 33}); state.frame != want {
			t.Fatalf("post-reset first-third = %+v; want %+v", state.frame, want)
		}
	})
	t.Run("failed cross placement does not advance history", func(t *testing.T) {
		session, state := acrossThirdFourthSession(Rect{X: 20, Y: 20, Width: 20, Height: 20}, multi, screenOrderingYThenMinX)
		defer session.Close()
		if err := session.Perform("first-third"); err != nil {
			t.Fatal(err)
		}
		before := *session.states[0]
		state.applyErr = errors.New("simulated apply failure")
		if err := session.Perform("first-third"); err == nil {
			t.Fatal("failed cross placement succeeded")
		}
		if session.states[0].lastAction != before.lastAction || session.states[0].lastSubPosition != before.lastSubPosition || state.frame != before.lastFrame {
			t.Fatalf("failed cross advanced state: last=%q/%q frame=%+v", session.states[0].lastAction, session.states[0].lastSubPosition, state.frame)
		}
		if err := session.Perform("first-third"); err != nil {
			t.Fatal(err)
		}
		if want := (Rect{X: 200, Y: 267, Width: 100, Height: 33}); state.frame != want {
			t.Fatalf("retry cross target = %+v; want %+v", state.frame, want)
		}
	})
}

func TestEnablingAcrossTraversalSuppressesLocalCrossRequestCycle(t *testing.T) {
	displays := acrossDisplaysForThirdFourth()
	s, state := acrossThirdFourthSession(Rect{X: 20, Y: 20, Width: 20, Height: 20}, displays, screenOrderingYThenMinX)
	defer s.Close()
	s.thirdsAndFourthsAcrossDisplays = false
	for range 3 {
		if err := s.Perform("first-third"); err != nil {
			t.Fatal(err)
		}
	}
	s.thirdsAndFourthsAcrossDisplays = true
	if err := s.Perform("last-third"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{X: 0, Y: 67, Width: 100, Height: 33}); state.frame != want {
		t.Fatalf("non-repeated opposite request = %+v; want static edge %+v", state.frame, want)
	}
}

func TestAcrossTraversalUsesSelectedGroupAction(t *testing.T) {
	displays := acrossDisplaysForThirdFourth()
	s, state := acrossThirdFourthSession(Rect{X: 20, Y: 20, Width: 20, Height: 20}, displays, screenOrderingYThenMinX)
	defer s.Close()
	group := Shortcut{Key: "A", Modifiers: []string{"Command"}, Actions: []string{"first-third", "last-third"}}
	for _, want := range []Rect{{X: 0, Y: 0, Width: 100, Height: 33}, {X: 0, Y: 67, Width: 100, Height: 33}, {X: 0, Y: 0, Width: 100, Height: 33}} {
		if err := s.PerformShortcut(group); err != nil {
			t.Fatal(err)
		}
		if state.frame != want {
			t.Fatalf("group frame=%+v; want %+v", state.frame, want)
		}
	}
}
