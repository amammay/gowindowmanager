package main

import (
	"errors"
	"fmt"
	"math"
	"testing"
)

func runSequence(t *testing.T, s *actionSession, a *fakeWindowState, actions []string, want []Rect) {
	t.Helper()
	for i, action := range actions {
		if err := s.Perform(action); err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		if a.frame != want[i] {
			t.Fatalf("%s step %d got %+v want %+v", action, i, a.frame, want[i])
		}
	}
}

func TestThirdActionsCycleForwardReverseInEveryNonNoneMode(t *testing.T) {
	modeList := []SubsequentExecutionMode{SubsequentResize, SubsequentSwitchSides, SubsequentCycleMonitor, SubsequentResizeAndCycleQuadrants, SubsequentAcrossMonitor, SubsequentAcrossAndResize}
	bounds := Rect{-1001, -101, 1201, 801}
	display := []Display{{Frame: bounds, Visible: bounds}}
	for _, mode := range modeList {
		t.Run(string(mode)+"-forward", func(t *testing.T) {
			a := fakeState("a", Rect{-900, -50, 100, 100})
			b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a"}, displayList: display}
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
			b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a"}, displayList: display}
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
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: ds}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = ""
	defer s.Close()
	want := mustPlacement(t, a.frame, ds, "first-third")
	if err := s.Perform("first-third"); err != nil {
		t.Fatal(err)
	}
	if err := s.Perform("first-third"); err != nil {
		t.Fatal(err)
	}
	if a.frame != want {
		t.Fatalf("empty mode unexpectedly cycled: %+v want %+v", a.frame, want)
	}
}

func TestCornerThirdRepeatOrderFromEveryStart(t *testing.T) {
	order := []string{"top-left-third", "top-right-third", "bottom-left-third", "bottom-right-third"}
	bounds := Rect{X: -101, Y: 17, Width: 1001, Height: 701}
	displays := []Display{{Frame: bounds, Visible: bounds}}
	for start, action := range order {
		t.Run(action, func(t *testing.T) {
			window := fakeState("a", Rect{X: -20, Y: 30, Width: 100, Height: 100})
			backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: []string{"a", "a", "a", "a", "a"}, displayList: displays}
			s := newFakeSession(backend, false)
			s.subsequentExecutionMode = SubsequentResize
			defer s.Close()
			actions := make([]string, 5)
			layouts := make([]Rect, 5)
			for i := range actions {
				actions[i] = action
				layouts[i] = mustPlacement(t, window.frame, displays, order[(start+i)%len(order)])
			}
			runSequence(t, s, window, actions, layouts)
		})
	}
}

func TestCornerThirdCrossRequestAndNoneMode(t *testing.T) {
	displays := []Display{{Visible: Rect{X: -50, Y: -30, Width: 1201, Height: 801}}}
	window := fakeState("a", Rect{X: 10, Y: 10, Width: 200, Height: 100})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: []string{"a", "a", "a", "a"}, displayList: displays}
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentResize
	defer s.Close()
	actions := []string{"top-left-third", "top-left-third", "bottom-right-third", "bottom-right-third"}
	layouts := []Rect{
		mustPlacement(t, window.frame, displays, "top-left-third"),
		mustPlacement(t, window.frame, displays, "top-right-third"),
		mustPlacement(t, window.frame, displays, "bottom-right-third"),
		mustPlacement(t, window.frame, displays, "top-left-third"),
	}
	runSequence(t, s, window, actions, layouts)

	window = fakeState("b", Rect{X: 10, Y: 10, Width: 200, Height: 100})
	backend = &fakeHistoryBackend{states: map[string]*fakeWindowState{"b": window}, next: []string{"b", "b"}, displayList: displays}
	s = newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentNone
	defer s.Close()
	want := mustPlacement(t, window.frame, displays, "top-left-third")
	runSequence(t, s, window, []string{"top-left-third", "top-left-third"}, []Rect{want, want})
}

func TestCornerThirdCycleMonitorPrecedenceAndSingleScreenFallback(t *testing.T) {
	first := Rect{X: 0, Y: 0, Width: 900, Height: 700}
	second := Rect{X: 1000, Y: 0, Width: 1100, Height: 800}
	multi := []Display{{Frame: first, Visible: first}, {Frame: second, Visible: second}}
	window := fakeState("a", Rect{X: 10, Y: 10, Width: 100, Height: 100})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: []string{"a", "a"}, displayList: multi}
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentCycleMonitor
	defer s.Close()
	if err := s.Perform("top-left-third"); err != nil {
		t.Fatal(err)
	}
	if err := s.Perform("top-left-third"); err != nil {
		t.Fatal(err)
	}
	if want := mustPlacement(t, window.frame, multi, "top-left-third"); window.frame != want || window.frame.X < second.X {
		t.Fatalf("cycle-monitor frame=%+v; want destination display layout %+v", window.frame, want)
	}

	for _, traverse := range []bool{false, true} {
		t.Run(fmt.Sprintf("single-traverse-%v", traverse), func(t *testing.T) {
			bounds := Rect{X: 50, Y: 20, Width: 1200, Height: 800}
			displays := []Display{{Frame: bounds, Visible: bounds}}
			w := fakeState("single", Rect{X: 60, Y: 30, Width: 100, Height: 100})
			b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"single": w}, next: []string{"single", "single"}, displayList: displays}
			ss := newFakeSession(b, false)
			ss.subsequentExecutionMode = SubsequentCycleMonitor
			ss.traverseSingleScreen = traverse
			defer ss.Close()
			if err := ss.Perform("top-left-third"); err != nil {
				t.Fatal(err)
			}
			if err := ss.Perform("top-left-third"); err != nil {
				t.Fatal(err)
			}
			layout := "top-right-third"
			if traverse {
				layout = "top-left-third"
			}
			if want := mustPlacement(t, w.frame, displays, layout); w.frame != want {
				t.Fatalf("frame=%+v; want %s layout %+v", w.frame, layout, want)
			}
		})
	}
}

func TestCornerThirdFailureDoesNotAdvance(t *testing.T) {
	displays := []Display{{Visible: Rect{Width: 1000, Height: 800}}}
	window := fakeState("a", Rect{Width: 100, Height: 100})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: []string{"a", "a", "a"}, displayList: displays}
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentResize
	defer s.Close()
	if err := s.Perform("top-left-third"); err != nil {
		t.Fatal(err)
	}
	window.applyErr = errors.New("simulated failed apply")
	if err := s.Perform("top-left-third"); err == nil {
		t.Fatal("repeat succeeded; want failed apply")
	}
	if err := s.Perform("top-left-third"); err != nil {
		t.Fatal(err)
	}
	if want := mustPlacement(t, window.frame, displays, "top-right-third"); window.frame != want {
		t.Fatalf("frame=%+v; want first repeated sub-action %+v", window.frame, want)
	}
}

func TestCornerThirdRepeatedLayoutsStayWithinVisibleBounds(t *testing.T) {
	order := []string{"top-left-third", "top-right-third", "bottom-left-third", "bottom-right-third"}
	for _, bounds := range []Rect{{X: -30, Y: 14, Width: 701, Height: 1001}, {X: 5, Y: -10, Width: 601, Height: 601}} {
		for start, action := range order {
			window := Rect{X: bounds.X + 20, Y: bounds.Y + 20, Width: 100, Height: 100}
			lastAction, lastSub := action, action
			for i := 0; i < 4; i++ {
				got, sub := cornerThirdPlacement(action, lastAction, lastSub, true, window, bounds)
				if want := order[(start+i+1)%len(order)]; sub != want {
					t.Fatalf("bounds=%+v action=%s cycle=%d sub-action=%s; want %s", bounds, action, i, sub, want)
				}
				if got.X < bounds.X || got.Y < bounds.Y || got.maxX() > bounds.maxX() || got.maxY() > bounds.maxY() {
					t.Fatalf("bounds=%+v action=%s cycle=%d escaped: %+v", bounds, action, i, got)
				}
				lastSub = sub
			}
		}
	}
}

func TestCornerThirdRepeatUsesConfiguredVisibleFrame(t *testing.T) {
	display := Display{Frame: Rect{X: -100, Y: -50, Width: 1500, Height: 1100}, Visible: Rect{X: -40, Y: 20, Width: 1301, Height: 901}}
	displays := []Display{display}
	window := fakeState("a", Rect{X: 0, Y: 30, Width: 200, Height: 100})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: []string{"a", "a"}, displayList: displays}
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentResize
	defer s.Close()
	runSequence(t, s, window, []string{"bottom-right-third", "bottom-right-third"}, []Rect{
		mustPlacement(t, window.frame, displays, "bottom-right-third"),
		mustPlacement(t, window.frame, displays, "top-left-third"),
	})
	if window.frame.X < display.Visible.X || window.frame.Y < display.Visible.Y || window.frame.maxX() > display.Visible.maxX() || window.frame.maxY() > display.Visible.maxY() {
		t.Fatalf("repeat escaped configured visible frame: %+v", window.frame)
	}
}

func TestCornerThirdMonitorReapplyRecordsRequestedSubaction(t *testing.T) {
	displays := []Display{{Frame: Rect{Width: 900, Height: 700}, Visible: Rect{Width: 900, Height: 700}}}
	window := fakeState("a", Rect{10, 10, 100, 100})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: []string{"a", "a", "a"}, displayList: displays}
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentCycleMonitor
	s.traverseSingleScreen = true
	defer s.Close()
	for range 2 {
		if err := s.Perform("top-left-third"); err != nil {
			t.Fatal(err)
		}
	}
	s.subsequentExecutionMode = SubsequentResize
	if err := s.Perform("top-left-third"); err != nil {
		t.Fatal(err)
	}
	if want := mustPlacement(t, window.frame, displays, "top-right-third"); window.frame != want {
		t.Fatalf("after monitor reapply = %+v; want %+v", window.frame, want)
	}
}

func TestCornerThirdActionGroupUsesSelectedRequest(t *testing.T) {
	displays := []Display{{Frame: Rect{Width: 900, Height: 700}, Visible: Rect{Width: 900, Height: 700}}}
	window := fakeState("a", Rect{10, 10, 100, 100})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: []string{"a", "a", "a"}, displayList: displays}
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentResize
	s.selectedCycleSizes = 0
	defer s.Close()
	group := Shortcut{Key: "A", Modifiers: []string{"Command"}, Actions: []string{"top-left-third", "bottom-right-third"}}
	for _, action := range []string{"top-left-third", "bottom-right-third", "top-left-third"} {
		if err := s.PerformShortcut(group); err != nil {
			t.Fatal(err)
		}
		if want := mustPlacement(t, window.frame, displays, action); window.frame != want {
			t.Fatalf("group action %s = %+v; want %+v", action, window.frame, want)
		}
	}
}

func TestVerticalThirdRepeatAndCrossRequestTransitions(t *testing.T) {
	modes := []SubsequentExecutionMode{SubsequentResize, SubsequentSwitchSides, SubsequentCycleMonitor, SubsequentResizeAndCycleQuadrants, SubsequentAcrossMonitor, SubsequentAcrossAndResize}
	bounds := Rect{X: -300, Y: -200, Width: 1001, Height: 701}
	displays := []Display{{Frame: bounds, Visible: bounds}}
	for _, mode := range modes {
		for _, tc := range []struct {
			name    string
			actions []string
			layouts []string
		}{
			{"top-wrap", []string{"top-vertical-third", "top-vertical-third", "top-vertical-third", "top-vertical-third"}, []string{"top-vertical-third", "middle-vertical-third", "bottom-vertical-third", "top-vertical-third"}},
			{"bottom-wrap", []string{"bottom-vertical-third", "bottom-vertical-third", "bottom-vertical-third", "bottom-vertical-third"}, []string{"bottom-vertical-third", "middle-vertical-third", "top-vertical-third", "bottom-vertical-third"}},
			{"top-to-bottom-cross", []string{"top-vertical-third", "top-vertical-third", "top-vertical-third", "bottom-vertical-third"}, []string{"top-vertical-third", "middle-vertical-third", "bottom-vertical-third", "middle-vertical-third"}},
			{"bottom-to-top-cross", []string{"bottom-vertical-third", "bottom-vertical-third", "bottom-vertical-third", "top-vertical-third"}, []string{"bottom-vertical-third", "middle-vertical-third", "top-vertical-third", "middle-vertical-third"}},
		} {
			t.Run(string(mode)+"/"+tc.name, func(t *testing.T) {
				state := fakeState("vertical-third", Rect{10, 10, 100, 100})
				backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"vertical-third": state}, next: []string{"vertical-third", "vertical-third", "vertical-third", "vertical-third"}, displayList: displays}
				session := newFakeSession(backend, false)
				session.subsequentExecutionMode = mode
				defer session.Close()
				want := make([]Rect, len(tc.layouts))
				for i, layout := range tc.layouts {
					want[i] = mustPlacement(t, state.frame, displays, layout)
				}
				runSequence(t, session, state, tc.actions, want)
			})
		}
	}
}

func TestVerticalTwoThirdsToggleAndCrossRequests(t *testing.T) {
	modes := []SubsequentExecutionMode{SubsequentResize, SubsequentSwitchSides, SubsequentCycleMonitor, SubsequentResizeAndCycleQuadrants, SubsequentAcrossMonitor, SubsequentAcrossAndResize}
	displays := []Display{{Frame: Rect{-100, -200, 1201, 901}, Visible: Rect{-100, -200, 1201, 901}}}
	for _, mode := range modes {
		for _, tc := range []struct {
			name    string
			actions []string
			layouts []string
		}{
			{"top-toggle", []string{"top-vertical-two-thirds", "top-vertical-two-thirds", "top-vertical-two-thirds"}, []string{"top-vertical-two-thirds", "bottom-vertical-two-thirds", "top-vertical-two-thirds"}},
			{"bottom-toggle", []string{"bottom-vertical-two-thirds", "bottom-vertical-two-thirds", "bottom-vertical-two-thirds"}, []string{"bottom-vertical-two-thirds", "top-vertical-two-thirds", "bottom-vertical-two-thirds"}},
			{"cross-request", []string{"top-vertical-two-thirds", "bottom-vertical-two-thirds", "top-vertical-two-thirds", "top-vertical-two-thirds"}, []string{"top-vertical-two-thirds", "bottom-vertical-two-thirds", "top-vertical-two-thirds", "bottom-vertical-two-thirds"}},
		} {
			t.Run(string(mode)+"/"+tc.name, func(t *testing.T) {
				state := fakeState("vertical-two-thirds", Rect{10, 10, 100, 100})
				backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"vertical-two-thirds": state}, next: []string{"vertical-two-thirds", "vertical-two-thirds", "vertical-two-thirds", "vertical-two-thirds"}, displayList: displays}
				session := newFakeSession(backend, false)
				session.subsequentExecutionMode = mode
				defer session.Close()
				want := make([]Rect, len(tc.layouts))
				for i, layout := range tc.layouts {
					want[i] = mustPlacement(t, state.frame, displays, layout)
				}
				runSequence(t, session, state, tc.actions, want)
			})
		}
	}
}

func TestVerticalThirdRepeatsRespectNoneCycleMonitorFailureAndReset(t *testing.T) {
	primary := Display{Frame: Rect{0, 0, 900, 700}, Visible: Rect{0, 0, 900, 700}}
	secondary := Display{Frame: Rect{900, 0, 900, 700}, Visible: Rect{900, 0, 900, 700}}
	t.Run("none stays static", func(t *testing.T) {
		for _, action := range []string{"top-vertical-third", "middle-vertical-third", "bottom-vertical-third", "top-vertical-two-thirds", "bottom-vertical-two-thirds"} {
			t.Run(action, func(t *testing.T) {
				state := fakeState("none", Rect{10, 10, 100, 100})
				backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"none": state}, next: []string{"none", "none"}, displayList: []Display{primary}}
				session := newFakeSession(backend, false)
				defer session.Close()
				want := mustPlacement(t, state.frame, []Display{primary}, action)
				runSequence(t, session, state, []string{action, action}, []Rect{want, want})
			})
		}
	})
	for _, action := range []string{"top-vertical-third", "top-vertical-two-thirds"} {
		t.Run("multi-display cycle-monitor takes precedence/"+action, func(t *testing.T) {
			state := fakeState("cycle", Rect{10, 10, 100, 100})
			backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"cycle": state}, next: []string{"cycle", "cycle"}, displayList: []Display{primary, secondary}}
			session := newFakeSession(backend, false)
			session.subsequentExecutionMode = SubsequentCycleMonitor
			defer session.Close()
			want := mustPlacement(t, state.frame, []Display{primary, secondary}, action)
			next := mustPlacement(t, state.frame, []Display{primary, secondary}, action)
			next.X += secondary.Visible.X
			runSequence(t, session, state, []string{action, action}, []Rect{want, next})
		})
		t.Run("single display cycle-monitor falls through/"+action, func(t *testing.T) {
			state := fakeState("single", Rect{10, 10, 100, 100})
			backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"single": state}, next: []string{"single", "single"}, displayList: []Display{primary}}
			session := newFakeSession(backend, false)
			session.subsequentExecutionMode = SubsequentCycleMonitor
			defer session.Close()
			second := action
			if action == "top-vertical-third" {
				second = "middle-vertical-third"
			} else {
				second = "bottom-vertical-two-thirds"
			}
			runSequence(t, session, state, []string{action, action}, []Rect{
				mustPlacement(t, state.frame, []Display{primary}, action),
				mustPlacement(t, state.frame, []Display{primary}, second),
			})
		})
	}
	t.Run("traverseSingleScreen cycle-monitor reapplies instead of cycling", func(t *testing.T) {
		for _, action := range []string{"top-vertical-third", "top-vertical-two-thirds"} {
			t.Run(action, func(t *testing.T) {
				state := fakeState("traverse", Rect{10, 10, 100, 100})
				backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"traverse": state}, next: []string{"traverse", "traverse"}, displayList: []Display{primary}}
				session := newFakeSession(backend, false)
				session.subsequentExecutionMode = SubsequentCycleMonitor
				session.traverseSingleScreen = true
				defer session.Close()
				want := mustPlacement(t, state.frame, []Display{primary}, action)
				runSequence(t, session, state, []string{action, action}, []Rect{want, want})
			})
		}
	})
	t.Run("failed write does not advance sub-action", func(t *testing.T) {
		state := fakeState("failed", Rect{10, 10, 100, 100})
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"failed": state}, next: []string{"failed", "failed", "failed"}, displayList: []Display{primary}}
		session := newFakeSession(backend, false)
		session.subsequentExecutionMode = SubsequentResize
		defer session.Close()
		if err := session.Perform("top-vertical-third"); err != nil {
			t.Fatal(err)
		}
		state.applyErr = errors.New("write failed")
		if err := session.Perform("top-vertical-third"); err == nil {
			t.Fatal("expected failed repeat")
		}
		if got := session.states[0].lastSubPosition; got != "top-vertical-third" {
			t.Fatalf("failed apply advanced sub-action to %q", got)
		}
		if err := session.Perform("top-vertical-third"); err != nil {
			t.Fatal(err)
		}
		if state.frame != mustPlacement(t, state.frame, []Display{primary}, "middle-vertical-third") {
			t.Fatalf("retry did not choose middle third: %+v", state.frame)
		}
	})
	t.Run("external move resets transition", func(t *testing.T) {
		state := fakeState("reset", Rect{10, 10, 100, 100})
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"reset": state}, next: []string{"reset", "reset"}, displayList: []Display{primary}}
		session := newFakeSession(backend, false)
		session.subsequentExecutionMode = SubsequentResize
		defer session.Close()
		if err := session.Perform("top-vertical-third"); err != nil {
			t.Fatal(err)
		}
		state.frame = Rect{X: 40, Y: 40, Width: 100, Height: 100}
		want := mustPlacement(t, state.frame, []Display{primary}, "top-vertical-third")
		if err := session.Perform("top-vertical-third"); err != nil || state.frame != want {
			t.Fatalf("repeat after external move = %+v err=%v want=%+v", state.frame, err, want)
		}
	})
}

// TestMiddleVerticalThirdFillsTheRemainderOnUnevenBounds is upstream's #1961:
// the middle third starts at floor(height / 3) and takes what the top and
// bottom thirds leave, so the three tile on whole pixels.
func TestMiddleVerticalThirdFillsTheRemainderOnUnevenBounds(t *testing.T) {
	displays := []Display{{Frame: Rect{-100, -200, 1001, 701}, Visible: Rect{-100, -200, 1001, 701}}}
	got, err := Placement(Rect{0, 0, 100, 100}, displays, 0, "middle-vertical-third")
	want := Rect{X: -100, Y: -200 + 233, Width: 1001, Height: 701 - 2*233}
	if err != nil {
		t.Fatal(err)
	}
	assertRectNear(t, got, want)
}

func TestVerticalTwoThirdsSharesPortraitSubactionWithOrientedActions(t *testing.T) {
	for _, tc := range []struct {
		name    string
		bounds  Rect
		actions []string
		want    Rect
	}{
		{"portrait oriented to vertical", Rect{0, 0, 600, 900}, []string{"first-two-thirds", "top-vertical-two-thirds"}, Rect{0, 300, 600, 600}},
		{"landscape oriented to vertical", Rect{0, 0, 900, 600}, []string{"first-two-thirds", "top-vertical-two-thirds"}, Rect{0, 0, 900, 400}},
		{"vertical to oriented", Rect{0, 0, 900, 600}, []string{"top-vertical-two-thirds", "first-two-thirds"}, Rect{300, 0, 600, 600}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := fakeState("a", Rect{10, 10, 100, 100})
			backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": state}, next: []string{"a", "a"}, displayList: []Display{{Frame: tc.bounds, Visible: tc.bounds}}}
			s := newFakeSession(backend, false)
			s.subsequentExecutionMode = SubsequentResize
			defer s.Close()
			group := Shortcut{Key: "A", Modifiers: []string{"Command"}, Actions: tc.actions}
			for range 2 {
				if err := s.PerformShortcut(group); err != nil {
					t.Fatal(err)
				}
			}
			if state.frame != tc.want {
				t.Fatalf("frame=%+v; want %+v", state.frame, tc.want)
			}
		})
	}
}

func TestVerticalBandMonitorTraversalRecordsAppliedSubaction(t *testing.T) {
	for _, tc := range []struct{ action, next string }{
		{"top-vertical-third", "middle-vertical-third"},
		{"first-vertical-sixth", "second-vertical-sixth"},
		{"first-vertical-eighth", "second-vertical-eighth"},
	} {
		t.Run(tc.action, func(t *testing.T) {
			displays := []Display{{Frame: Rect{Width: 900, Height: 700}, Visible: Rect{Width: 900, Height: 700}}}
			state := fakeState("a", Rect{10, 10, 100, 100})
			backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": state}, next: []string{"a", "a", "a"}, displayList: displays}
			s := newFakeSession(backend, false)
			s.subsequentExecutionMode = SubsequentCycleMonitor
			s.traverseSingleScreen = true
			defer s.Close()
			for range 2 {
				if err := s.Perform(tc.action); err != nil {
					t.Fatal(err)
				}
			}
			s.subsequentExecutionMode = SubsequentResize
			if err := s.Perform(tc.action); err != nil {
				t.Fatal(err)
			}
			if want := mustPlacement(t, state.frame, displays, tc.next); state.frame != want {
				t.Fatalf("after monitor traversal = %+v; want %+v", state.frame, want)
			}
		})
	}
}

func TestGridEighthRepeatSequenceForEveryRequestedActionAndOrientation(t *testing.T) {
	order := []string{
		"top-left-eighth", "top-center-left-eighth", "top-center-right-eighth", "top-right-eighth",
		"bottom-left-eighth", "bottom-center-left-eighth", "bottom-center-right-eighth", "bottom-right-eighth",
	}
	displays := [][]Display{
		{{Frame: Rect{0, 0, 1200, 800}, Visible: Rect{0, 0, 1200, 800}}},
		{{Frame: Rect{0, 0, 800, 1200}, Visible: Rect{0, 0, 800, 1200}}},
	}
	for orientation, ds := range displays {
		for i, requested := range order {
			t.Run(fmt.Sprintf("orientation-%d/%s", orientation, requested), func(t *testing.T) {
				a := fakeState("a", Rect{30, 30, 100, 100})
				b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: ds}
				s := newFakeSession(b, false)
				s.subsequentExecutionMode = SubsequentResize
				defer s.Close()
				runSequence(t, s, a, []string{requested, requested}, []Rect{
					mustPlacement(t, a.frame, ds, requested),
					mustPlacement(t, a.frame, ds, order[(i+1)%len(order)]),
				})
			})
		}
	}
}

func TestGridEighthRepeatModePrecedenceAndStaticNone(t *testing.T) {
	primary := Display{Frame: Rect{0, 0, 1200, 800}, Visible: Rect{0, 0, 1200, 800}}
	secondary := Display{Frame: Rect{1200, 0, 1200, 800}, Visible: Rect{1200, 0, 1200, 800}}
	t.Run("multi-display cycle-monitor takes precedence", func(t *testing.T) {
		a := fakeState("a", Rect{30, 30, 100, 100})
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: []Display{primary, secondary}}
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentCycleMonitor
		defer s.Close()
		want1 := mustPlacement(t, a.frame, []Display{primary, secondary}, "top-left-eighth")
		want2 := mustPlacement(t, a.frame, []Display{primary, secondary}, "top-left-eighth")
		want2.X += secondary.Visible.X
		runSequence(t, s, a, []string{"top-left-eighth", "top-left-eighth"}, []Rect{want1, want2})
	})
	t.Run("single-display cycle-monitor falls through to grid cycle", func(t *testing.T) {
		a := fakeState("a", Rect{30, 30, 100, 100})
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: []Display{primary}}
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentCycleMonitor
		defer s.Close()
		runSequence(t, s, a, []string{"top-left-eighth", "top-left-eighth"}, []Rect{
			mustPlacement(t, a.frame, []Display{primary}, "top-left-eighth"),
			mustPlacement(t, a.frame, []Display{primary}, "top-center-left-eighth"),
		})
	})
	t.Run("none remains static", func(t *testing.T) {
		a := fakeState("a", Rect{30, 30, 100, 100})
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: []Display{primary}}
		s := newFakeSession(b, false)
		defer s.Close()
		want := mustPlacement(t, a.frame, []Display{primary}, "top-left-eighth")
		runSequence(t, s, a, []string{"top-left-eighth", "top-left-eighth"}, []Rect{want, want})
	})
}

func TestGridEighthRepeatWrapsThroughAllCells(t *testing.T) {
	ds := []Display{{Frame: Rect{0, 0, 1200, 800}, Visible: Rect{0, 0, 1200, 800}}}
	a := fakeState("a", Rect{30, 30, 100, 100})
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a", "a", "a", "a", "a", "a"}, displayList: ds}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentResize
	defer s.Close()
	for i, want := range []Rect{
		{0, 0, 300, 400}, {300, 0, 300, 400}, {600, 0, 300, 400}, {900, 0, 300, 400},
		{0, 400, 300, 400}, {300, 400, 300, 400}, {600, 400, 300, 400}, {900, 400, 300, 400},
		{0, 0, 300, 400},
	} {
		if err := s.Perform("top-left-eighth"); err != nil {
			t.Fatal(err)
		}
		if a.frame != want {
			t.Fatalf("press %d: frame=%+v; want %+v", i+1, a.frame, want)
		}
	}
}

func TestGridEighthCycleResetsAndAdvancesOnlyAfterSuccessfulApply(t *testing.T) {
	ds := []Display{{Frame: Rect{0, 0, 1200, 800}, Visible: Rect{0, 0, 1200, 800}}}
	target := func(action string) Rect { return mustPlacement(t, Rect{30, 30, 100, 100}, ds, action) }
	t.Run("failed apply does not advance", func(t *testing.T) {
		a := fakeState("a", Rect{30, 30, 100, 100})
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a"}, displayList: ds}
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentResize
		defer s.Close()
		if err := s.Perform("top-left-eighth"); err != nil {
			t.Fatal(err)
		}
		a.applyErr = errors.New("fake apply failure")
		if err := s.Perform("top-left-eighth"); err == nil {
			t.Fatal("expected apply failure")
		}
		if err := s.Perform("top-left-eighth"); err != nil {
			t.Fatal(err)
		}
		if want := target("top-center-left-eighth"); a.frame != want {
			t.Fatalf("retry frame=%+v; want %+v", a.frame, want)
		}
	})
	t.Run("different action and external move restart", func(t *testing.T) {
		a := fakeState("a", Rect{30, 30, 100, 100})
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a", "a", "a"}, displayList: ds}
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentResize
		defer s.Close()
		runSequence(t, s, a, []string{"top-left-eighth", "top-left-eighth", "center", "top-left-eighth"}, []Rect{
			target("top-left-eighth"), target("top-center-left-eighth"), {450, 200, 300, 400}, target("top-left-eighth"),
		})
		if err := s.Perform("top-left-eighth"); err != nil {
			t.Fatal(err)
		}
		if want := target("top-center-left-eighth"); a.frame != want {
			t.Fatalf("before external move=%+v; want %+v", a.frame, want)
		}
		a.frame = Rect{500, 300, 120, 90}
		if err := s.Perform("top-left-eighth"); err != nil {
			t.Fatal(err)
		}
		if want := target("top-left-eighth"); a.frame != want {
			t.Fatalf("after external move=%+v; want %+v", a.frame, want)
		}
	})
	t.Run("restore restarts", func(t *testing.T) {
		original := Rect{30, 30, 100, 100}
		a := fakeState("a", original)
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a"}, displayList: ds}
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentResize
		defer s.Close()
		for _, action := range []string{"top-left-eighth", "top-left-eighth", "restore", "top-left-eighth"} {
			if err := s.Perform(action); err != nil {
				t.Fatal(err)
			}
		}
		if want := target("top-left-eighth"); a.frame != want {
			t.Fatalf("after restore=%+v; want %+v", a.frame, want)
		}
	})
}

func TestGridNinthRepeatSequenceForEveryRequestedActionAndOrientation(t *testing.T) {
	order := []string{
		"top-left-ninth", "top-center-ninth", "top-right-ninth",
		"middle-left-ninth", "middle-center-ninth", "middle-right-ninth",
		"bottom-left-ninth", "bottom-center-ninth", "bottom-right-ninth",
	}
	displays := [][]Display{
		{{Frame: Rect{-1200, -900, 1200, 900}, Visible: Rect{-1200, -900, 1200, 900}}},
		{{Frame: Rect{-900, -1200, 900, 1200}, Visible: Rect{-900, -1200, 900, 1200}}},
	}
	for orientation, ds := range displays {
		t.Run(fmt.Sprintf("full-row-major-cycle-orientation-%d", orientation), func(t *testing.T) {
			a := fakeState("a", Rect{-800, -700, 100, 100})
			ids := make([]string, len(order)+1)
			for i := range ids {
				ids[i] = "a"
			}
			backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: ids, displayList: ds}
			s := newFakeSession(backend, false)
			s.subsequentExecutionMode = SubsequentResize
			defer s.Close()
			presses := make([]string, len(ids))
			want := make([]Rect, len(ids))
			for i := range presses {
				presses[i] = "top-left-ninth"
				want[i] = mustPlacement(t, a.frame, ds, order[i%len(order)])
			}
			runSequence(t, s, a, presses, want)
		})
		for i, requested := range order {
			t.Run(fmt.Sprintf("orientation-%d/%s", orientation, requested), func(t *testing.T) {
				a := fakeState("a", Rect{-800, -700, 100, 100})
				backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: ds}
				s := newFakeSession(backend, false)
				s.subsequentExecutionMode = SubsequentSwitchSides
				defer s.Close()
				runSequence(t, s, a, []string{requested, requested}, []Rect{
					mustPlacement(t, a.frame, ds, requested),
					mustPlacement(t, a.frame, ds, order[(i+1)%len(order)]),
				})
			})
		}
	}
}

func TestGridNinthCycleModePrecedenceAndStaticNone(t *testing.T) {
	primary := Display{Frame: Rect{0, 0, 1200, 900}, Visible: Rect{0, 0, 1200, 900}}
	secondary := Display{Frame: Rect{1200, 0, 1200, 900}, Visible: Rect{1200, 0, 1200, 900}}
	t.Run("multi-display cycle-monitor takes precedence", func(t *testing.T) {
		a := fakeState("a", Rect{30, 30, 100, 100})
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: []Display{primary, secondary}}
		s := newFakeSession(backend, false)
		s.subsequentExecutionMode = SubsequentCycleMonitor
		defer s.Close()
		first := mustPlacement(t, a.frame, []Display{primary, secondary}, "top-left-ninth")
		nextDisplay := first
		nextDisplay.X += secondary.Visible.X
		runSequence(t, s, a, []string{"top-left-ninth", "top-left-ninth"}, []Rect{first, nextDisplay})
	})
	t.Run("single-display cycle-monitor falls through", func(t *testing.T) {
		a := fakeState("a", Rect{30, 30, 100, 100})
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: []Display{primary}}
		s := newFakeSession(backend, false)
		s.subsequentExecutionMode = SubsequentCycleMonitor
		defer s.Close()
		runSequence(t, s, a, []string{"top-left-ninth", "top-left-ninth"}, []Rect{
			mustPlacement(t, a.frame, []Display{primary}, "top-left-ninth"),
			mustPlacement(t, a.frame, []Display{primary}, "top-center-ninth"),
		})
	})
	t.Run("none remains static", func(t *testing.T) {
		a := fakeState("a", Rect{30, 30, 100, 100})
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: []Display{primary}}
		s := newFakeSession(backend, false)
		defer s.Close()
		want := mustPlacement(t, a.frame, []Display{primary}, "top-left-ninth")
		runSequence(t, s, a, []string{"top-left-ninth", "top-left-ninth"}, []Rect{want, want})
	})
}

func TestGridNinthPortraitCycleCoordinates(t *testing.T) {
	display := Display{Frame: Rect{-900, -1200, 900, 1200}, Visible: Rect{-900, -1200, 900, 1200}}
	a := fakeState("a", Rect{-800, -700, 100, 100})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a", "a", "a", "a", "a", "a", "a"}, displayList: []Display{display}}
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentResize
	defer s.Close()
	for i, want := range []Rect{
		{-900, -1200, 300, 400}, {-600, -1200, 300, 400}, {-300, -1200, 300, 400},
		{-900, -800, 300, 400}, {-600, -800, 300, 400}, {-300, -800, 300, 400},
		{-900, -400, 300, 400}, {-600, -400, 300, 400}, {-300, -400, 300, 400},
		{-900, -1200, 300, 400},
	} {
		if err := s.Perform("top-left-ninth"); err != nil {
			t.Fatal(err)
		}
		if a.frame != want {
			t.Fatalf("press %d: frame=%+v; want %+v", i+1, a.frame, want)
		}
	}
}

func TestGridNinthCycleResetsAndAdvancesOnlyAfterSuccessfulApply(t *testing.T) {
	ds := []Display{{Frame: Rect{0, 0, 1200, 900}, Visible: Rect{0, 0, 1200, 900}}}
	target := func(action string) Rect { return mustPlacement(t, Rect{30, 30, 100, 100}, ds, action) }
	t.Run("failed apply retries same next cell", func(t *testing.T) {
		a := fakeState("a", Rect{30, 30, 100, 100})
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a"}, displayList: ds}
		s := newFakeSession(backend, false)
		s.subsequentExecutionMode = SubsequentResize
		defer s.Close()
		if err := s.Perform("top-left-ninth"); err != nil {
			t.Fatal(err)
		}
		a.applyErr = errors.New("fake apply failure")
		if err := s.Perform("top-left-ninth"); err == nil {
			t.Fatal("expected fake apply failure")
		}
		if err := s.Perform("top-left-ninth"); err != nil {
			t.Fatal(err)
		}
		if want := target("top-center-ninth"); a.frame != want {
			t.Fatalf("retry frame=%+v; want %+v", a.frame, want)
		}
	})
	t.Run("different action and external move restart", func(t *testing.T) {
		a := fakeState("a", Rect{30, 30, 100, 100})
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a", "a", "a"}, displayList: ds}
		s := newFakeSession(backend, false)
		s.subsequentExecutionMode = SubsequentResize
		defer s.Close()
		runSequence(t, s, a, []string{"top-left-ninth", "top-left-ninth", "center", "top-left-ninth"}, []Rect{
			target("top-left-ninth"), target("top-center-ninth"), {400, 300, 400, 300}, target("top-left-ninth"),
		})
		if err := s.Perform("top-left-ninth"); err != nil {
			t.Fatal(err)
		}
		a.frame = Rect{500, 300, 120, 90}
		if err := s.Perform("top-left-ninth"); err != nil {
			t.Fatal(err)
		}
		if want := target("top-left-ninth"); a.frame != want {
			t.Fatalf("after external move=%+v; want %+v", a.frame, want)
		}
	})
	t.Run("restore restarts", func(t *testing.T) {
		original := Rect{30, 30, 100, 100}
		a := fakeState("a", original)
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a"}, displayList: ds}
		s := newFakeSession(backend, false)
		s.subsequentExecutionMode = SubsequentResize
		defer s.Close()
		for _, action := range []string{"top-left-ninth", "top-left-ninth", "restore", "top-left-ninth"} {
			if err := s.Perform(action); err != nil {
				t.Fatal(err)
			}
		}
		if want := target("top-left-ninth"); a.frame != want {
			t.Fatalf("after restore=%+v; want %+v", a.frame, want)
		}
	})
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
			a := fakeState("a", Rect{30, 30, 100, 100})
			b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a"}, displayList: ds}
			s := newFakeSession(b, false)
			s.subsequentExecutionMode = SubsequentResize
			defer s.Close()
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
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a"}, displayList: ds}
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentResize
		defer s.Close()
		runSequence(t, s, a, []string{"first-third", "first-third", "first-third", "last-third"}, []Rect{{0, 0, 400, 800}, {400, 0, 400, 800}, {800, 0, 400, 800}, {400, 0, 400, 800}})
	})
	t.Run("fourth cross request", func(t *testing.T) {
		a := fakeState("a", Rect{10, 10, 100, 100})
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a", "a"}, displayList: ds}
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentResize
		defer s.Close()
		runSequence(t, s, a, []string{"first-fourth", "first-fourth", "first-fourth", "first-fourth", "last-fourth"}, []Rect{{0, 0, 300, 800}, {300, 0, 300, 800}, {600, 0, 300, 800}, {900, 0, 300, 800}, {600, 0, 300, 800}})
	})
	t.Run("direct center resets requested edge", func(t *testing.T) {
		a := fakeState("a", Rect{10, 10, 100, 100})
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a"}, displayList: ds}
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
				b := &fakeHistoryBackend{states: map[string]*fakeWindowState{name: a}, next: []string{name, name, name}, displayList: ds}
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
			a := fakeState("a", Rect{10, 10, 100, 100})
			b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a"}, displayList: ds}
			s := newFakeSession(b, false)
			s.subsequentExecutionMode = SubsequentResize
			defer s.Close()
			want := make([]Rect, len(tt.layouts))
			for i, layout := range tt.layouts {
				want[i] = mustPlacement(t, a.frame, ds, layout)
			}
			runSequence(t, s, a, []string{tt.request, tt.request, tt.request}, want)
		})
	}
}

func TestThirdFourthManualMoveResetsTransitionAndSingleScreenCycleMonitorFallsThrough(t *testing.T) {
	ds := []Display{{Visible: Rect{0, 0, 1200, 800}}}
	t.Run("manual move resets", func(t *testing.T) {
		a := fakeState("a", Rect{10, 10, 100, 100})
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a"}, displayList: ds}
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentResize
		defer s.Close()
		if err := s.Perform("first-third"); err != nil {
			t.Fatal(err)
		}
		// Simulate a manual move between shortcut executions.
		a.frame = Rect{25, 35, 200, 150}
		if err := s.Perform("first-third"); err != nil {
			t.Fatal(err)
		}
		want := mustPlacement(t, Rect{25, 35, 200, 150}, ds, "first-third")
		if a.frame != want || s.states[0].lastSubPosition != "third-start" {
			t.Fatalf("manual move did not restart at first-third: frame=%+v want=%+v sub=%q", a.frame, want, s.states[0].lastSubPosition)
		}
	})
	t.Run("single screen still cycles thirds", func(t *testing.T) {
		a := fakeState("a", Rect{10, 10, 100, 100})
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: ds}
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentCycleMonitor
		defer s.Close()
		runSequence(t, s, a, []string{"first-third", "first-third"}, []Rect{
			mustPlacement(t, a.frame, ds, "first-third"),
			mustPlacement(t, a.frame, ds, "center-third"),
		})
	})
}

func TestThirdFourthPortraitGeometryAndCycleMonitorPrecedence(t *testing.T) {
	portrait := Rect{-701, -1001, 701, 1001}
	ds := []Display{{Frame: portrait, Visible: portrait}}
	a := fakeState("p", Rect{-600, -900, 100, 100})
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"p": a}, next: []string{"p", "p", "p"}, displayList: ds}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentResize
	defer s.Close()
	first := mustPlacement(t, a.frame, ds, "first-third")
	center := mustPlacement(t, a.frame, ds, "center-third")
	if err := s.Perform("first-third"); err != nil {
		t.Fatal(err)
	}
	if err := s.Perform("first-third"); err != nil {
		t.Fatal(err)
	}
	if a.frame != center {
		t.Fatalf("portrait cycle got %+v want existing center-third geometry %+v (first %+v)", a.frame, center, first)
	}

	d0 := Display{Frame: Rect{0, 0, 400, 300}, Visible: Rect{0, 0, 400, 300}}
	d1 := Display{Frame: Rect{400, 0, 800, 600}, Visible: Rect{400, 0, 800, 600}}
	screens := []Display{d0, d1}
	w := fakeState("c", Rect{10, 10, 100, 100})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"c": w}, next: []string{"c", "c"}, displayList: screens}
	cs := newFakeSession(backend, false)
	cs.subsequentExecutionMode = SubsequentCycleMonitor
	defer cs.Close()
	if err := cs.Perform("first-third"); err != nil {
		t.Fatal(err)
	}
	if err := cs.Perform("first-third"); err != nil {
		t.Fatal(err)
	}
	expected := placeOn(Rect{10, 10, 100, 100}, d1.Visible, mustAction("first-third"))
	if w.frame.X != 400 || w.frame.Width != expected.Width || cs.states[0].lastSubPosition != "third-start" {
		t.Fatalf("cycle-monitor did not reset to destination start layout: frame=%+v sub=%q", w.frame, cs.states[0].lastSubPosition)
	}
}

func TestThirdFourthFailureAndRestoreResetSubposition(t *testing.T) {
	ds := []Display{{Visible: Rect{0, 0, 1200, 800}}}
	a := fakeState("a", Rect{10, 10, 100, 100})
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a", "a"}, displayList: ds}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentResize
	defer s.Close()
	if err := s.Perform("first-third"); err != nil {
		t.Fatal(err)
	}
	a.applyErr = errors.New("apply rejected")
	if err := s.Perform("first-third"); err == nil {
		t.Fatal("expected failed transition")
	}
	if err := s.Perform("first-third"); err != nil {
		t.Fatal(err)
	}
	if a.frame != (Rect{400, 0, 400, 800}) {
		t.Fatalf("failed action advanced third cycle: %+v", a.frame)
	}
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if err := s.Perform("first-third"); err != nil {
		t.Fatal(err)
	}
	if a.frame != (Rect{0, 0, 400, 800}) {
		t.Fatalf("restore did not clear subposition: %+v", a.frame)
	}
}

func TestGridTwelfthAndSixteenthRepeatSequences(t *testing.T) {
	families := []struct {
		name  string
		order []string
	}{
		{"twelfth", gridTwelfthRepeatOrder},
		{"sixteenth", gridSixteenthRepeatOrder},
	}
	displays := [][]Display{
		{{Frame: Rect{-1200, -900, 1200, 900}, Visible: Rect{-1200, -900, 1200, 900}}},
		{{Frame: Rect{-900, -1200, 900, 1200}, Visible: Rect{-900, -1200, 900, 1200}}},
	}
	for _, family := range families {
		for orientation, ds := range displays {
			t.Run(fmt.Sprintf("%s/full-wrap-orientation-%d", family.name, orientation), func(t *testing.T) {
				a := fakeState("a", Rect{-800, -700, 100, 100})
				ids := make([]string, len(family.order)+1)
				presses := make([]string, len(ids))
				want := make([]Rect, len(ids))
				for i := range ids {
					ids[i] = "a"
					presses[i] = family.order[0]
					want[i] = mustPlacement(t, a.frame, ds, family.order[i%len(family.order)])
				}
				backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: ids, displayList: ds}
				s := newFakeSession(backend, false)
				s.subsequentExecutionMode = SubsequentResize
				defer s.Close()
				runSequence(t, s, a, presses, want)
			})
			for i, requested := range family.order {
				t.Run(fmt.Sprintf("%s/orientation-%d/request-%s", family.name, orientation, requested), func(t *testing.T) {
					a := fakeState("a", Rect{-800, -700, 100, 100})
					backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: ds}
					s := newFakeSession(backend, false)
					s.subsequentExecutionMode = SubsequentSwitchSides
					defer s.Close()
					runSequence(t, s, a, []string{requested, requested}, []Rect{
						mustPlacement(t, a.frame, ds, requested),
						mustPlacement(t, a.frame, ds, family.order[(i+1)%len(family.order)]),
					})
				})
			}
		}
	}
}

func TestGridTwelfthAndSixteenthPrecedenceAndStaticMode(t *testing.T) {
	families := []struct {
		name   string
		first  string
		second string
	}{
		{"twelfth", "top-left-twelfth", "top-center-left-twelfth"},
		{"sixteenth", "top-left-sixteenth", "top-center-left-sixteenth"},
	}
	primary := Display{Frame: Rect{0, 0, 1200, 900}, Visible: Rect{0, 0, 1200, 900}}
	secondary := Display{Frame: Rect{1200, 0, 1200, 900}, Visible: Rect{1200, 0, 1200, 900}}
	for _, family := range families {
		t.Run(family.name+"/multi-display-cycle-monitor", func(t *testing.T) {
			a := fakeState("a", Rect{30, 30, 100, 100})
			backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: []Display{primary, secondary}}
			s := newFakeSession(backend, false)
			s.subsequentExecutionMode = SubsequentCycleMonitor
			defer s.Close()
			first := mustPlacement(t, a.frame, []Display{primary, secondary}, family.first)
			nextDisplay := first
			nextDisplay.X += secondary.Visible.X
			runSequence(t, s, a, []string{family.first, family.first}, []Rect{first, nextDisplay})
		})
		t.Run(family.name+"/single-display-cycle-monitor-falls-through", func(t *testing.T) {
			a := fakeState("a", Rect{30, 30, 100, 100})
			backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: []Display{primary}}
			s := newFakeSession(backend, false)
			s.subsequentExecutionMode = SubsequentCycleMonitor
			defer s.Close()
			runSequence(t, s, a, []string{family.first, family.first}, []Rect{
				mustPlacement(t, a.frame, []Display{primary}, family.first),
				mustPlacement(t, a.frame, []Display{primary}, family.second),
			})
		})
		t.Run(family.name+"/none-is-static", func(t *testing.T) {
			a := fakeState("a", Rect{30, 30, 100, 100})
			backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: []Display{primary}}
			s := newFakeSession(backend, false)
			defer s.Close()
			want := mustPlacement(t, a.frame, []Display{primary}, family.first)
			runSequence(t, s, a, []string{family.first, family.first}, []Rect{want, want})
		})
	}
}

func TestGridTwelfthAndSixteenthRepeatResetAfterFailureMoveAndDifferentAction(t *testing.T) {
	for _, family := range []struct{ name, first, second string }{
		{"twelfth", "top-left-twelfth", "top-center-left-twelfth"},
		{"sixteenth", "top-left-sixteenth", "top-center-left-sixteenth"},
	} {
		t.Run(family.name, func(t *testing.T) {
			ds := []Display{{Frame: Rect{0, 0, 1200, 900}, Visible: Rect{0, 0, 1200, 900}}}
			target := func(name string) Rect { return mustPlacement(t, Rect{30, 30, 100, 100}, ds, name) }
			a := fakeState("a", Rect{30, 30, 100, 100})
			backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a", "a", "a", "a"}, displayList: ds}
			s := newFakeSession(backend, false)
			s.subsequentExecutionMode = SubsequentResize
			defer s.Close()
			if err := s.Perform(family.first); err != nil {
				t.Fatal(err)
			}
			a.applyErr = errors.New("fake apply failure")
			if err := s.Perform(family.first); err == nil {
				t.Fatal("expected fake apply failure")
			}
			if err := s.Perform(family.first); err != nil {
				t.Fatal(err)
			}
			if a.frame != target(family.second) {
				t.Fatalf("failed write advanced cycle: %+v", a.frame)
			}
			if err := s.Perform("center"); err != nil {
				t.Fatal(err)
			}
			if err := s.Perform(family.first); err != nil {
				t.Fatal(err)
			}
			if a.frame != target(family.first) {
				t.Fatalf("different action did not reset cycle: %+v", a.frame)
			}
			if err := s.Perform(family.first); err != nil {
				t.Fatal(err)
			}
			a.frame = Rect{500, 300, 120, 90}
			if err := s.Perform(family.first); err != nil {
				t.Fatal(err)
			}
			if a.frame != target(family.first) {
				t.Fatalf("external move did not reset cycle: %+v", a.frame)
			}
		})
	}
}

func TestGridTwelfthAndSixteenthPortraitCoordinates(t *testing.T) {
	display := Display{Frame: Rect{-900, -1200, 900, 1200}, Visible: Rect{-900, -1200, 900, 1200}}
	for _, family := range []struct {
		name   string
		order  []string
		width  float64
		height float64
	}{
		{"twelfth", gridTwelfthRepeatOrder, 300, 300},
		{"sixteenth", gridSixteenthRepeatOrder, 225, 300},
	} {
		t.Run(family.name, func(t *testing.T) {
			a := fakeState("a", Rect{-800, -700, 100, 100})
			ids := make([]string, len(family.order))
			for i := range ids {
				ids[i] = "a"
			}
			backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: ids, displayList: []Display{display}}
			s := newFakeSession(backend, false)
			s.subsequentExecutionMode = SubsequentResize
			defer s.Close()
			for i, action := range family.order {
				if err := s.Perform(family.order[0]); err != nil {
					t.Fatal(err)
				}
				col, row := i%4, i/4
				if family.name == "twelfth" {
					col, row = i%3, i/3
				}
				want := Rect{X: display.Visible.X + float64(col)*family.width, Y: display.Visible.Y + float64(row)*family.height, Width: family.width, Height: family.height}
				if a.frame != want {
					t.Fatalf("%s (%s): got %+v want %+v", family.name, action, a.frame, want)
				}
			}
		})
	}
}

func TestGridTwelfthAndSixteenthUnevenDisplayCoordinates(t *testing.T) {
	for _, tc := range []struct {
		name    string
		bounds  Rect
		action  string
		presses int
		want    Rect
	}{
		{"twelfth landscape right", Rect{0, 0, 1201, 902}, "top-left-twelfth", 4, Rect{900, 0, 300, 300}},
		{"twelfth landscape middle", Rect{0, 0, 1201, 902}, "top-left-twelfth", 5, Rect{0, 302, 300, 300}},
		{"twelfth portrait right", Rect{0, 0, 901, 1202}, "top-left-twelfth", 3, Rect{600, 0, 300, 300}},
		{"sixteenth lower right", Rect{0, 0, 1203, 902}, "top-left-sixteenth", 12, Rect{900, 452, 300, 225}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ds := []Display{{Frame: tc.bounds, Visible: tc.bounds}}
			a := fakeState("a", Rect{10, 10, 100, 100})
			ids := make([]string, tc.presses)
			for i := range ids {
				ids[i] = "a"
			}
			backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: ids, displayList: ds}
			s := newFakeSession(backend, false)
			s.subsequentExecutionMode = SubsequentResize
			defer s.Close()
			for i := 0; i < tc.presses; i++ {
				if err := s.Perform(tc.action); err != nil {
					t.Fatal(err)
				}
			}
			if a.frame != tc.want {
				t.Fatalf("frame=%+v; want %+v", a.frame, tc.want)
			}
		})
	}
}

func TestGridTwelfthAndSixteenthRestoreRestartsCycle(t *testing.T) {
	for _, action := range []string{"top-left-twelfth", "top-left-sixteenth"} {
		t.Run(action, func(t *testing.T) {
			ds := []Display{{Frame: Rect{0, 0, 1200, 900}, Visible: Rect{0, 0, 1200, 900}}}
			a := fakeState("a", Rect{30, 30, 100, 100})
			backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a"}, displayList: ds}
			s := newFakeSession(backend, false)
			s.subsequentExecutionMode = SubsequentResize
			defer s.Close()
			for _, name := range []string{action, action, "restore", action} {
				if err := s.Perform(name); err != nil {
					t.Fatal(err)
				}
			}
			if want := mustPlacement(t, a.frame, ds, action); a.frame != want {
				t.Fatalf("frame after restore=%+v; want %+v", a.frame, want)
			}
		})
	}
}

func TestVerticalSixthAndEighthFirstLastRepeatSequence(t *testing.T) {
	families := []struct {
		name  string
		first string
		last  string
		order []string
	}{
		{"sixth", "first-vertical-sixth", "last-vertical-sixth", []string{"first-vertical-sixth", "second-vertical-sixth", "third-vertical-sixth", "fourth-vertical-sixth", "fifth-vertical-sixth", "last-vertical-sixth"}},
		{"eighth", "first-vertical-eighth", "last-vertical-eighth", []string{"first-vertical-eighth", "second-vertical-eighth", "third-vertical-eighth", "fourth-vertical-eighth", "fifth-vertical-eighth", "sixth-vertical-eighth", "seventh-vertical-eighth", "last-vertical-eighth"}},
	}
	displays := [][]Display{
		{{Frame: Rect{-1200, -900, 1200, 900}, Visible: Rect{-1200, -900, 1200, 900}}},
		{{Frame: Rect{-900, -1200, 900, 1200}, Visible: Rect{-900, -1200, 900, 1200}}},
	}
	for _, family := range families {
		for orientation, ds := range displays {
			for _, direction := range []string{"forward", "reverse"} {
				t.Run(fmt.Sprintf("%s/%s/orientation-%d", family.name, direction, orientation), func(t *testing.T) {
					request := family.first
					start, step := 0, 1
					if direction == "reverse" {
						request, start, step = family.last, len(family.order)-1, -1
					}
					a := fakeState("a", Rect{-800, -700, 100, 100})
					ids := make([]string, len(family.order)+1)
					presses := make([]string, len(ids))
					want := make([]Rect, len(ids))
					for i := range ids {
						ids[i], presses[i] = "a", request
						index := (start + i*step + len(family.order)*2) % len(family.order)
						want[i] = mustPlacement(t, a.frame, ds, family.order[index])
					}
					backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: ids, displayList: ds}
					s := newFakeSession(backend, false)
					s.subsequentExecutionMode = SubsequentResize
					defer s.Close()
					runSequence(t, s, a, presses, want)
				})
			}
		}
	}
}

func TestVerticalBandRepeatModePrecedenceAndOtherBandsStatic(t *testing.T) {
	primary := Display{Frame: Rect{0, 0, 1200, 900}, Visible: Rect{0, 0, 1200, 900}}
	secondary := Display{Frame: Rect{1200, 0, 1200, 900}, Visible: Rect{1200, 0, 1200, 900}}
	t.Run("cycle-monitor takes precedence across displays", func(t *testing.T) {
		a := fakeState("a", Rect{30, 30, 100, 100})
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: []Display{primary, secondary}}
		s := newFakeSession(backend, false)
		s.subsequentExecutionMode = SubsequentCycleMonitor
		defer s.Close()
		first := mustPlacement(t, a.frame, []Display{primary, secondary}, "first-vertical-eighth")
		nextDisplay := first
		nextDisplay.X += secondary.Visible.X
		runSequence(t, s, a, []string{"first-vertical-eighth", "first-vertical-eighth"}, []Rect{first, nextDisplay})
	})
	t.Run("single-display cycle-monitor falls through", func(t *testing.T) {
		a := fakeState("a", Rect{30, 30, 100, 100})
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: []Display{primary}}
		s := newFakeSession(backend, false)
		s.subsequentExecutionMode = SubsequentCycleMonitor
		defer s.Close()
		runSequence(t, s, a, []string{"first-vertical-sixth", "first-vertical-sixth"}, []Rect{
			mustPlacement(t, a.frame, []Display{primary}, "first-vertical-sixth"),
			mustPlacement(t, a.frame, []Display{primary}, "second-vertical-sixth"),
		})
	})
	for _, action := range []string{"second-vertical-sixth", "third-vertical-eighth", "fifth-vertical-sixth", "seventh-vertical-eighth"} {
		t.Run(action+"-stays-static", func(t *testing.T) {
			a := fakeState("a", Rect{30, 30, 100, 100})
			backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: []Display{primary}}
			s := newFakeSession(backend, false)
			s.subsequentExecutionMode = SubsequentResize
			defer s.Close()
			want := mustPlacement(t, a.frame, []Display{primary}, action)
			runSequence(t, s, a, []string{action, action}, []Rect{want, want})
		})
	}
	t.Run("none keeps first and last static", func(t *testing.T) {
		a := fakeState("a", Rect{30, 30, 100, 100})
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a"}, displayList: []Display{primary}}
		s := newFakeSession(backend, false)
		defer s.Close()
		runSequence(t, s, a, []string{"first-vertical-eighth", "first-vertical-eighth", "last-vertical-sixth", "last-vertical-sixth"}, []Rect{
			mustPlacement(t, a.frame, []Display{primary}, "first-vertical-eighth"),
			mustPlacement(t, a.frame, []Display{primary}, "first-vertical-eighth"),
			mustPlacement(t, a.frame, []Display{primary}, "last-vertical-sixth"),
			mustPlacement(t, a.frame, []Display{primary}, "last-vertical-sixth"),
		})
	})
}

func TestVerticalBandRepeatFailedApplyAndReset(t *testing.T) {
	for _, request := range []struct{ action, next string }{
		{"first-vertical-sixth", "second-vertical-sixth"},
		{"last-vertical-sixth", "fifth-vertical-sixth"},
		{"first-vertical-eighth", "second-vertical-eighth"},
		{"last-vertical-eighth", "seventh-vertical-eighth"},
	} {
		t.Run(request.action, func(t *testing.T) {
			ds := []Display{{Frame: Rect{0, 0, 1200, 900}, Visible: Rect{0, 0, 1200, 900}}}
			target := func(name string) Rect { return mustPlacement(t, Rect{30, 30, 100, 100}, ds, name) }
			a := fakeState("a", Rect{30, 30, 100, 100})
			backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a"}, displayList: ds}
			s := newFakeSession(backend, false)
			s.subsequentExecutionMode = SubsequentResize
			defer s.Close()
			if err := s.Perform(request.action); err != nil {
				t.Fatal(err)
			}
			a.applyErr = errors.New("fake apply failure")
			if err := s.Perform(request.action); err == nil {
				t.Fatal("expected fake apply failure")
			}
			if err := s.Perform(request.action); err != nil {
				t.Fatal(err)
			}
			if a.frame != target(request.next) {
				t.Fatalf("failed write advanced: %+v", a.frame)
			}
			if err := s.Perform("center"); err != nil {
				t.Fatal(err)
			}
			if err := s.Perform(request.action); err != nil {
				t.Fatal(err)
			}
			if a.frame != target(request.action) {
				t.Fatalf("different action did not reset: %+v", a.frame)
			}
			if err := s.Perform(request.action); err != nil {
				t.Fatal(err)
			}
			a.frame = Rect{500, 300, 120, 90}
			if err := s.Perform(request.action); err != nil {
				t.Fatal(err)
			}
			if a.frame != target(request.action) {
				t.Fatalf("external move did not reset: %+v", a.frame)
			}
			if err := s.Perform(request.action); err != nil {
				t.Fatal(err)
			}
			if err := s.Perform("restore"); err != nil {
				t.Fatal(err)
			}
			if err := s.Perform(request.action); err != nil {
				t.Fatal(err)
			}
			if a.frame != target(request.action) {
				t.Fatalf("restore did not reset: %+v", a.frame)
			}
		})
	}
}

func TestVerticalBandRepeatUnevenAxisCoordinates(t *testing.T) {
	for _, tc := range []struct {
		name, action string
		bounds       Rect
		want         []Rect
	}{
		{"sixth landscape", "first-vertical-sixth", Rect{0, 0, 1001, 800}, []Rect{{0, 0, 166, 800}, {166, 0, 167, 800}, {333, 0, 167, 800}}},
		{"sixth portrait reverse", "last-vertical-sixth", Rect{0, 0, 800, 1001}, []Rect{{0, 834, 800, 167}, {0, 667, 800, 167}, {0, 500, 800, 167}}},
		{"eighth landscape reverse", "last-vertical-eighth", Rect{0, 0, 1003, 800}, []Rect{{877, 0, 126, 800}, {752, 0, 125, 800}, {626, 0, 126, 800}}},
		{"eighth portrait", "first-vertical-eighth", Rect{0, 0, 800, 1003}, []Rect{{0, 0, 800, 125}, {0, 125, 800, 125}, {0, 250, 800, 126}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := fakeState("a", Rect{10, 10, 100, 100})
			backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a"}, displayList: []Display{{Frame: tc.bounds, Visible: tc.bounds}}}
			s := newFakeSession(backend, false)
			s.subsequentExecutionMode = SubsequentResize
			defer s.Close()
			for i, want := range tc.want {
				if err := s.Perform(tc.action); err != nil {
					t.Fatal(err)
				}
				if a.frame != want {
					t.Fatalf("press %d: got %+v; want %+v", i+1, a.frame, want)
				}
			}
		})
	}
}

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
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: []string{"a", "a", "a", "a", "a", "a"}, displayList: displays}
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

	window = fakeState("b", Rect{X: 10, Y: 10, Width: 200, Height: 100})
	backend = &fakeHistoryBackend{states: map[string]*fakeWindowState{"b": window}, next: []string{"b", "b", "b", "b"}, displayList: displays}
	s = newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentNone
	defer s.Close()
	for _, action := range []string{"top-left-sixth", "bottom-right-sixth"} {
		want := mustPlacement(t, window.frame, displays, action)
		runSequence(t, s, window, []string{action, action}, []Rect{want, want})
	}
}

func TestCornerSixthExternalMoveResetsToRequestedCell(t *testing.T) {
	displays := []Display{{Frame: Rect{Width: 1000, Height: 700}, Visible: Rect{Width: 1000, Height: 700}}}
	window := fakeState("a", Rect{X: 10, Y: 10, Width: 100, Height: 100})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: []string{"a", "a", "a"}, displayList: displays}
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentResize
	defer s.Close()
	runSequence(t, s, window, []string{"top-left-sixth"}, []Rect{mustPlacement(t, window.frame, displays, "top-left-sixth")})
	window.frame = Rect{X: 333, Y: 222, Width: 300, Height: 200}
	runSequence(t, s, window, []string{"top-left-sixth", "top-left-sixth"}, []Rect{
		mustPlacement(t, window.frame, displays, "top-left-sixth"),
		mustPlacement(t, window.frame, displays, "top-center-sixth"),
	})
}

func TestCornerSixthFailureDoesNotAdvance(t *testing.T) {
	displays := []Display{{Visible: Rect{Width: 1000, Height: 800}}}
	window := fakeState("a", Rect{Width: 100, Height: 100})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: []string{"a", "a", "a"}, displayList: displays}
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentResize
	defer s.Close()
	if err := s.Perform("bottom-left-sixth"); err != nil {
		t.Fatal(err)
	}
	window.applyErr = errors.New("simulated failed apply")
	if err := s.Perform("bottom-left-sixth"); err == nil {
		t.Fatal("repeat succeeded; want failed apply")
	}
	if err := s.Perform("bottom-left-sixth"); err != nil {
		t.Fatal(err)
	}
	if want := mustPlacement(t, window.frame, displays, "bottom-center-sixth"); window.frame != want {
		t.Fatalf("frame=%+v; want first repeated cell %+v", window.frame, want)
	}
}

func TestCornerSixthCycleMonitorPrecedenceAndSingleScreenFallback(t *testing.T) {
	first := Rect{X: 0, Y: 0, Width: 900, Height: 700}
	second := Rect{X: 1000, Y: 0, Width: 1100, Height: 800}
	multi := []Display{{Frame: first, Visible: first}, {Frame: second, Visible: second}}
	window := fakeState("a", Rect{X: 10, Y: 10, Width: 100, Height: 100})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: []string{"a", "a"}, displayList: multi}
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentCycleMonitor
	defer s.Close()
	if err := s.Perform("top-left-sixth"); err != nil {
		t.Fatal(err)
	}
	if err := s.Perform("top-left-sixth"); err != nil {
		t.Fatal(err)
	}
	if want := mustPlacement(t, window.frame, multi, "top-left-sixth"); window.frame != want || window.frame.X < second.X {
		t.Fatalf("cycle-monitor frame=%+v; want destination display layout %+v", window.frame, want)
	}

	for _, traverse := range []bool{false, true} {
		t.Run(fmt.Sprintf("single-traverse-%v", traverse), func(t *testing.T) {
			bounds := Rect{X: 50, Y: 20, Width: 1200, Height: 800}
			displays := []Display{{Frame: bounds, Visible: bounds}}
			w := fakeState("single", Rect{X: 60, Y: 30, Width: 100, Height: 100})
			b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"single": w}, next: []string{"single", "single"}, displayList: displays}
			ss := newFakeSession(b, false)
			ss.subsequentExecutionMode = SubsequentCycleMonitor
			ss.traverseSingleScreen = traverse
			defer ss.Close()
			if err := ss.Perform("top-left-sixth"); err != nil {
				t.Fatal(err)
			}
			if err := ss.Perform("top-left-sixth"); err != nil {
				t.Fatal(err)
			}
			layout := "top-center-sixth"
			if traverse {
				layout = "top-left-sixth"
			}
			if want := mustPlacement(t, w.frame, displays, layout); w.frame != want {
				t.Fatalf("frame=%+v; want %s layout %+v", w.frame, layout, want)
			}
		})
	}
}

func TestCornerSixthMonitorReapplyRecordsRequestedSubaction(t *testing.T) {
	displays := []Display{{Frame: Rect{Width: 900, Height: 700}, Visible: Rect{Width: 900, Height: 700}}}
	window := fakeState("a", Rect{10, 10, 100, 100})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: []string{"a", "a", "a"}, displayList: displays}
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentCycleMonitor
	s.traverseSingleScreen = true
	defer s.Close()
	for range 2 {
		if err := s.Perform("top-right-sixth"); err != nil {
			t.Fatal(err)
		}
	}
	s.subsequentExecutionMode = SubsequentResize
	if err := s.Perform("top-right-sixth"); err != nil {
		t.Fatal(err)
	}
	if want := mustPlacement(t, window.frame, displays, "top-center-sixth"); window.frame != want {
		t.Fatalf("after monitor reapply = %+v; want %+v", window.frame, want)
	}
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
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: []string{"a", "a", "a"}, displayList: displays}
		s := newFakeSession(backend, false)
		s.subsequentExecutionMode = SubsequentNone
		defer s.Close()
		want := mustPlacement(t, window.frame, displays, action)
		runSequence(t, s, window, []string{action, action, action}, []Rect{want, want, want})
	}

	window := fakeState("b", Rect{X: 100, Y: 100, Width: 120, Height: 90})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"b": window}, next: []string{"b", "b", "b"}, displayList: displays}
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

func TestCenterSixthFailureDoesNotAdvance(t *testing.T) {
	for _, tc := range []struct {
		bounds Rect
		first  string
	}{{centerSixthLandscape, "top-right-two-sixths"}, {centerSixthPortrait, "bottom-left-two-sixths"}} {
		displays := []Display{{Frame: tc.bounds, Visible: tc.bounds}}
		window := fakeState("a", Rect{X: 100, Y: 100, Width: 120, Height: 90})
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: []string{"a", "a", "a"}, displayList: displays}
		s := newFakeSession(backend, false)
		s.subsequentExecutionMode = SubsequentResize
		defer s.Close()
		if err := s.Perform("top-center-sixth"); err != nil {
			t.Fatal(err)
		}
		window.applyErr = errors.New("simulated failed apply")
		if err := s.Perform("top-center-sixth"); err == nil {
			t.Fatal("repeat succeeded; want failed apply")
		}
		if err := s.Perform("top-center-sixth"); err != nil {
			t.Fatal(err)
		}
		if want := twoSixthsWant(tc.bounds, tc.first); window.frame != want {
			t.Fatalf("frame=%+v; want first repeated cell %+v", window.frame, want)
		}
	}
}

func TestCenterSixthCycleMonitorPrecedenceAndSingleScreenFallback(t *testing.T) {
	first := Rect{X: 0, Y: 0, Width: 900, Height: 700}
	second := Rect{X: 1000, Y: 0, Width: 1100, Height: 800}
	multi := []Display{{Frame: first, Visible: first}, {Frame: second, Visible: second}}
	for _, action := range []string{"top-center-sixth", "bottom-center-sixth"} {
		t.Run("multi/"+action, func(t *testing.T) {
			window := fakeState("a", Rect{X: 10, Y: 10, Width: 100, Height: 100})
			backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: []string{"a", "a"}, displayList: multi}
			s := newFakeSession(backend, false)
			s.subsequentExecutionMode = SubsequentCycleMonitor
			defer s.Close()
			if err := s.Perform(action); err != nil {
				t.Fatal(err)
			}
			if err := s.Perform(action); err != nil {
				t.Fatal(err)
			}
			if want := mustPlacement(t, window.frame, multi, action); window.frame != want || window.frame.X < second.X {
				t.Fatalf("cycle-monitor frame=%+v; want destination display layout %+v", window.frame, want)
			}
		})
	}

	for _, traverse := range []bool{false, true} {
		for _, action := range []string{"top-center-sixth", "bottom-center-sixth"} {
			t.Run(fmt.Sprintf("single-traverse-%v/%s", traverse, action), func(t *testing.T) {
				displays := []Display{{Frame: centerSixthLandscape, Visible: centerSixthLandscape}}
				w := fakeState("single", Rect{X: 60, Y: 30, Width: 100, Height: 100})
				b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"single": w}, next: []string{"single", "single"}, displayList: displays}
				ss := newFakeSession(b, false)
				ss.subsequentExecutionMode = SubsequentCycleMonitor
				ss.traverseSingleScreen = traverse
				defer ss.Close()
				if err := ss.Perform(action); err != nil {
					t.Fatal(err)
				}
				if err := ss.Perform(action); err != nil {
					t.Fatal(err)
				}
				want := twoSixthsWant(centerSixthLandscape, "top-right-two-sixths")
				if action == "bottom-center-sixth" {
					want = twoSixthsWant(centerSixthLandscape, "bottom-right-two-sixths")
				}
				if traverse {
					want = mustPlacement(t, w.frame, displays, action)
				}
				if w.frame != want {
					t.Fatalf("frame=%+v; want %+v", w.frame, want)
				}
			})
		}
	}
}

func TestCenterSixthMonitorReapplyRecordsRequestedSubaction(t *testing.T) {
	displays := []Display{{Frame: centerSixthLandscape, Visible: centerSixthLandscape}}
	window := fakeState("a", Rect{X: 10, Y: 10, Width: 100, Height: 100})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: []string{"a", "a", "a"}, displayList: displays}
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentCycleMonitor
	s.traverseSingleScreen = true
	defer s.Close()
	for range 2 {
		if err := s.Perform("top-center-sixth"); err != nil {
			t.Fatal(err)
		}
	}
	s.subsequentExecutionMode = SubsequentResize
	if err := s.Perform("top-center-sixth"); err != nil {
		t.Fatal(err)
	}
	if want := twoSixthsWant(centerSixthLandscape, "top-right-two-sixths"); window.frame != want {
		t.Fatalf("after monitor reapply = %+v; want %+v", window.frame, want)
	}
}
