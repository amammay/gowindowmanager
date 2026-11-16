package main

import (
	"errors"
	"testing"
)

func centerHalfSession(mode SubsequentExecutionMode, cycles bool, displays []Display) (*actionSession, *fakeWindowState) {
	state := fakeState("center", Rect{X: 120, Y: 100, Width: 400, Height: 300})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"center": state}, next: []string{"center", "center", "center", "center"}, displayList: displays}
	settings := DefaultSettings()
	settings.SubsequentExecutionMode = mode
	settings.CenterHalfCycles = cycles
	session := newActionSession(settings)
	session.open, session.displays = backend.open, backend.displays
	return session, state
}

func TestCenterHalfDefaultRepeatFollowsResizingModes(t *testing.T) {
	modes := []SubsequentExecutionMode{
		SubsequentNone,
		SubsequentResize,
		SubsequentSwitchSides,
		SubsequentCycleMonitor,
		SubsequentResizeAndCycleQuadrants,
		SubsequentAcrossMonitor,
		SubsequentAcrossAndResize,
	}
	displays := []Display{{Frame: Rect{Width: 1000, Height: 800}, Visible: Rect{Width: 1000, Height: 800}}}
	for _, mode := range modes {
		for _, configured := range []bool{false, true} {
			t.Run(string(mode)+"/centerHalfCycles="+map[bool]string{false: "false", true: "true"}[configured], func(t *testing.T) {
				session, state := centerHalfSession(mode, configured, displays)
				defer session.Close()
				for i := 0; i < 2; i++ {
					if err := session.Perform("center-half"); err != nil {
						t.Fatal(err)
					}
				}
				want := Rect{X: 250, Y: 0, Width: 500, Height: 800}
				if configured || subsequentModeResizes(mode) {
					want = Rect{X: 167, Y: 0, Width: 667, Height: 800}
				}
				if state.frame != want {
					t.Fatalf("second center-half = %+v; want %+v", state.frame, want)
				}
			})
		}
	}
}

func TestCenterHalfDefaultResizeCycleResetsAfterDifferentAction(t *testing.T) {
	displays := []Display{{Frame: Rect{Width: 1000, Height: 800}, Visible: Rect{Width: 1000, Height: 800}}}
	session, state := centerHalfSession(SubsequentResize, false, displays)
	defer session.Close()
	for _, action := range []string{"center-half", "center-half", "left-half", "center-half"} {
		if err := session.Perform(action); err != nil {
			t.Fatal(err)
		}
	}
	if want := (Rect{X: 250, Y: 0, Width: 500, Height: 800}); state.frame != want {
		t.Fatalf("center-half after reset = %+v; want %+v", state.frame, want)
	}
}

func TestCenterHalfDefaultResizeCycleFailureDoesNotAdvance(t *testing.T) {
	displays := []Display{{Frame: Rect{Width: 1000, Height: 800}, Visible: Rect{Width: 1000, Height: 800}}}
	session, state := centerHalfSession(SubsequentResize, false, displays)
	defer session.Close()
	if err := session.Perform("center-half"); err != nil {
		t.Fatal(err)
	}
	before := *session.states[0]
	state.applyErr = errors.New("simulated placement failure")
	if err := session.Perform("center-half"); err == nil {
		t.Fatal("failed repeated center-half succeeded")
	}
	if session.states[0].centerHalfCycleIndex != before.centerHalfCycleIndex || session.states[0].lastSubPosition != before.lastSubPosition || state.frame != before.lastFrame {
		t.Fatalf("failed center-half advanced state: %+v", session.states[0])
	}
	if err := session.Perform("center-half"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{X: 167, Y: 0, Width: 667, Height: 800}); state.frame != want {
		t.Fatalf("retry after failure = %+v; want %+v", state.frame, want)
	}
}

func TestCenterHalfCycleMonitorPrecedesDefaultResizeCycle(t *testing.T) {
	displays := []Display{
		{Frame: Rect{Width: 1000, Height: 800}, Visible: Rect{Width: 1000, Height: 800}},
		{Frame: Rect{X: 1000, Width: 1000, Height: 800}, Visible: Rect{X: 1000, Width: 1000, Height: 800}},
	}
	for _, configured := range []bool{false, true} {
		session, state := centerHalfSession(SubsequentCycleMonitor, configured, displays)
		if err := session.Perform("center-half"); err != nil {
			t.Fatal(err)
		}
		if err := session.Perform("center-half"); err != nil {
			t.Fatal(err)
		}
		if want := (Rect{X: 1250, Y: 0, Width: 500, Height: 800}); state.frame != want {
			t.Errorf("centerHalfCycles=%v cycle-monitor target=%+v; want %+v", configured, state.frame, want)
		}
		session.Close()
	}
}

func TestCenterHalfCycleRestartsFromStaticPlacementAfterReload(t *testing.T) {
	displays := []Display{{Frame: Rect{Width: 1000, Height: 800}, Visible: Rect{Width: 1000, Height: 800}}}
	session, state := centerHalfSession(SubsequentResize, false, displays)
	defer session.Close()
	for range 2 {
		if err := session.Perform("center-half"); err != nil {
			t.Fatal(err)
		}
	}
	settings := DefaultSettings()
	session.UpdateSettings(settings)
	if err := session.Perform("center-half"); err != nil {
		t.Fatal(err)
	}
	settings.SubsequentExecutionMode = SubsequentResize
	session.UpdateSettings(settings)
	if err := session.Perform("center-half"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{X: 167, Y: 0, Width: 667, Height: 800}); state.frame != want {
		t.Fatalf("after reload and static half = %+v; want %+v", state.frame, want)
	}
}

func TestCenterHalfSingleDisplayMonitorTraversalResetsCycle(t *testing.T) {
	displays := []Display{{Frame: Rect{Width: 1000, Height: 800}, Visible: Rect{Width: 1000, Height: 800}}}
	session, state := centerHalfSession(SubsequentResize, false, displays)
	defer session.Close()
	for range 2 {
		if err := session.Perform("center-half"); err != nil {
			t.Fatal(err)
		}
	}
	settings := DefaultSettings()
	settings.SubsequentExecutionMode = SubsequentCycleMonitor
	settings.TraverseSingleScreen = true
	settings.CenterHalfCycles = true
	session.UpdateSettings(settings)
	if err := session.Perform("center-half"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{X: 250, Y: 0, Width: 500, Height: 800}); state.frame != want {
		t.Fatalf("single display traversal = %+v; want %+v", state.frame, want)
	}
	settings.SubsequentExecutionMode = SubsequentResize
	session.UpdateSettings(settings)
	if err := session.Perform("center-half"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{X: 167, Y: 0, Width: 667, Height: 800}); state.frame != want {
		t.Fatalf("repeat after traversal = %+v; want %+v", state.frame, want)
	}
}
