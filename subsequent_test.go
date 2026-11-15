package main

import (
	"errors"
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
		a := fakeState(pair[0], Rect{10, 10, 100, 100})
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{pair[0]: a}, next: []string{pair[0], pair[0], pair[0], pair[0]}, displayList: ds}
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentSwitchSides
		wantA := mustPlacement(t, a.frame, ds, pair[0])
		wantB := mustPlacement(t, a.frame, ds, pair[1])
		runSequence(t, s, a, []string{pair[0], pair[1], pair[0], pair[1]}, []Rect{wantA, wantB, wantA, wantB})
		s.Close()
	}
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
