package main

import (
	"errors"
	"strings"
	"testing"
)

// traverseSession builds a fake listener session with one window on one
// display. No real window, display or hotkey is used.
func traverseSession(t *testing.T, mode SubsequentExecutionMode, traverse bool, visible, window Rect, presses int) (*actionSession, *fakeWindowState) {
	t.Helper()
	w := fakeState("w", window)
	next := make([]string, presses)
	for i := range next {
		next[i] = "w"
	}
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": w}, next: next, displayList: []Display{{Frame: visible, Visible: visible}}}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = mode
	s.traverseSingleScreen = traverse
	return s, w
}

func performSequence(t *testing.T, s *actionSession, w *fakeWindowState, action string, want []Rect) {
	t.Helper()
	for i := range want {
		if err := s.Perform(action); err != nil {
			t.Fatalf("%s press %d: %v", action, i+1, err)
		}
		if w.frame != want[i] {
			t.Fatalf("%s press %d = %+v; want %+v", action, i+1, w.frame, want[i])
		}
	}
}

func TestTraverseSingleScreenAcrossMonitorHorizontalHalvesAlternate(t *testing.T) {
	for _, tc := range []struct {
		name    string
		visible Rect
		action  string
		want    []Rect
	}{
		{"left even", Rect{0, 0, 800, 600}, "left-half", []Rect{{0, 0, 400, 600}, {400, 0, 400, 600}, {0, 0, 400, 600}, {400, 0, 400, 600}}},
		{"right even", Rect{0, 0, 800, 600}, "right-half", []Rect{{400, 0, 400, 600}, {0, 0, 400, 600}, {400, 0, 400, 600}, {0, 0, 400, 600}}},
		{"left odd negative origin", Rect{-501, -100, 801, 601}, "left-half", []Rect{{-501, -100, 400, 601}, {-100, -100, 400, 601}, {-501, -100, 400, 601}}},
		{"right odd negative origin", Rect{-501, -100, 801, 601}, "right-half", []Rect{{-100, -100, 400, 601}, {-501, -100, 400, 601}, {-100, -100, 400, 601}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, w := traverseSession(t, SubsequentAcrossMonitor, true, tc.visible, Rect{10, 10, 100, 100}, len(tc.want))
			defer s.Close()
			performSequence(t, s, w, tc.action, tc.want)
		})
	}
}

func TestTraverseSingleScreenDisabledKeepsAcrossMonitorHalfInPlace(t *testing.T) {
	s, w := traverseSession(t, SubsequentAcrossMonitor, false, Rect{0, 0, 800, 600}, Rect{10, 10, 100, 100}, 3)
	defer s.Close()
	performSequence(t, s, w, "left-half", []Rect{{0, 0, 400, 600}, {0, 0, 400, 600}, {0, 0, 400, 600}})
}

func TestTraverseSingleScreenLeavesVerticalHalvesAndOtherModesUnchanged(t *testing.T) {
	visible := Rect{0, 0, 800, 600}
	window := Rect{10, 10, 100, 100}
	t.Run("across-monitor top-half stays", func(t *testing.T) {
		s, w := traverseSession(t, SubsequentAcrossMonitor, true, visible, window, 3)
		defer s.Close()
		performSequence(t, s, w, "top-half", []Rect{{0, 0, 800, 300}, {0, 0, 800, 300}, {0, 0, 800, 300}})
	})
	t.Run("across-monitor bottom-half stays", func(t *testing.T) {
		s, w := traverseSession(t, SubsequentAcrossMonitor, true, visible, window, 3)
		defer s.Close()
		performSequence(t, s, w, "bottom-half", []Rect{{0, 300, 800, 300}, {0, 300, 800, 300}, {0, 300, 800, 300}})
	})
	t.Run("across-and-resize left-half still cycles size", func(t *testing.T) {
		s, w := traverseSession(t, SubsequentAcrossAndResize, true, visible, window, 4)
		defer s.Close()
		performSequence(t, s, w, "left-half", []Rect{{0, 0, 400, 600}, {0, 0, 533, 600}, {0, 0, 266, 600}, {0, 0, 400, 600}})
	})
	t.Run("none mode reapplies", func(t *testing.T) {
		s, w := traverseSession(t, SubsequentNone, true, visible, window, 2)
		defer s.Close()
		performSequence(t, s, w, "left-half", []Rect{{0, 0, 400, 600}, {0, 0, 400, 600}})
	})
	t.Run("resize mode still cycles size", func(t *testing.T) {
		s, w := traverseSession(t, SubsequentResize, true, visible, window, 2)
		defer s.Close()
		performSequence(t, s, w, "left-half", []Rect{{0, 0, 400, 600}, {0, 0, 533, 600}})
	})
}

func TestTraverseSingleScreenAcrossMonitorFailedApplyExternalMoveAndRestore(t *testing.T) {
	s, w := traverseSession(t, SubsequentAcrossMonitor, true, Rect{0, 0, 800, 600}, Rect{10, 10, 100, 100}, 6)
	defer s.Close()
	performSequence(t, s, w, "left-half", []Rect{{0, 0, 400, 600}})
	// A failed write must not record the opposite half as the last action.
	w.applyErr = errors.New("boom")
	if err := s.Perform("left-half"); err == nil {
		t.Fatal("failed apply returned nil")
	}
	if w.frame != (Rect{0, 0, 400, 600}) {
		t.Fatalf("failed apply moved the window: %+v", w.frame)
	}
	performSequence(t, s, w, "left-half", []Rect{{400, 0, 400, 600}})
	// An external move makes the next press a first execution again.
	w.frame = Rect{50, 60, 200, 200}
	performSequence(t, s, w, "left-half", []Rect{{0, 0, 400, 600}, {400, 0, 400, 600}})
	// restore returns to the frame the user moved the window to.
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if w.frame != (Rect{50, 60, 200, 200}) {
		t.Fatalf("restore = %+v; want the externally moved frame", w.frame)
	}
}

func TestTraverseSingleScreenCycleMonitorReappliesFirstPlacement(t *testing.T) {
	visible := Rect{0, 0, 900, 600}
	window := Rect{10, 10, 100, 100}
	t.Run("disabled first-third cycles on one display", func(t *testing.T) {
		s, w := traverseSession(t, SubsequentCycleMonitor, false, visible, window, 3)
		defer s.Close()
		performSequence(t, s, w, "first-third", []Rect{{0, 0, 300, 600}, {300, 0, 300, 600}, {600, 0, 300, 600}})
	})
	t.Run("disabled top-left-ninth cycles on one display", func(t *testing.T) {
		s, w := traverseSession(t, SubsequentCycleMonitor, false, visible, window, 3)
		defer s.Close()
		performSequence(t, s, w, "top-left-ninth", []Rect{{0, 0, 300, 200}, {300, 0, 300, 200}, {600, 0, 300, 200}})
	})
	t.Run("enabled first-third is reapplied in place", func(t *testing.T) {
		s, w := traverseSession(t, SubsequentCycleMonitor, true, visible, window, 3)
		defer s.Close()
		performSequence(t, s, w, "first-third", []Rect{{0, 0, 300, 600}, {0, 0, 300, 600}, {0, 0, 300, 600}})
	})
	t.Run("enabled top-left-ninth is reapplied in place", func(t *testing.T) {
		s, w := traverseSession(t, SubsequentCycleMonitor, true, visible, window, 3)
		defer s.Close()
		performSequence(t, s, w, "top-left-ninth", []Rect{{0, 0, 300, 200}, {0, 0, 300, 200}, {0, 0, 300, 200}})
	})
	t.Run("enabled left-half is reapplied in place", func(t *testing.T) {
		s, w := traverseSession(t, SubsequentCycleMonitor, true, visible, window, 3)
		defer s.Close()
		performSequence(t, s, w, "left-half", []Rect{{0, 0, 450, 600}, {0, 0, 450, 600}, {0, 0, 450, 600}})
	})
	t.Run("enabled repeated maximize restore keeps precedence", func(t *testing.T) {
		s, w := traverseSession(t, SubsequentCycleMonitor, true, visible, Rect{20, 20, 100, 100}, 2)
		defer s.Close()
		s.repeatedMaximizeRestoresPrevious = true
		performSequence(t, s, w, "maximize", []Rect{{0, 0, 900, 600}, {20, 20, 100, 100}})
	})
	t.Run("enabled size-delta actions are still excluded", func(t *testing.T) {
		s, w := traverseSession(t, SubsequentCycleMonitor, true, visible, Rect{100, 100, 200, 200}, 2)
		defer s.Close()
		performSequence(t, s, w, "larger", []Rect{{85, 85, 230, 230}, {70, 70, 260, 260}})
	})
}

func TestTraverseSingleScreenDoesNotChangeMultiDisplayTraversal(t *testing.T) {
	for _, traverse := range []bool{false, true} {
		ds := threeHorizontalDisplays()
		a := fakeState("a", Rect{450, 30, 100, 100})
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a"}, displayList: ds}
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentAcrossMonitor
		s.traverseSingleScreen = traverse
		want := []Rect{{400, 0, 200, 300}, {200, 0, 200, 300}, {0, 0, 200, 300}, {1000, 0, 200, 300}}
		for i := range want {
			if err := s.Perform("left-half"); err != nil {
				t.Fatal(err)
			}
			if a.frame != want[i] {
				t.Fatalf("traverse=%v step %d = %+v; want %+v", traverse, i, a.frame, want[i])
			}
		}
		s.Close()
	}
}

func TestTraverseSingleScreenSettingDecoding(t *testing.T) {
	t.Run("versioned true and false", func(t *testing.T) {
		got, err := DecodeSettings(strings.NewReader(`{"version":1,"traverseSingleScreen":true}`))
		if err != nil {
			t.Fatal(err)
		}
		if !got.TraverseSingleScreen {
			t.Fatal("traverseSingleScreen = false; want true")
		}
		got, err = DecodeSettings(strings.NewReader(`{"version":1,"traverseSingleScreen":false}`))
		if err != nil {
			t.Fatal(err)
		}
		if got.TraverseSingleScreen {
			t.Fatal("traverseSingleScreen = true; want false")
		}
	})
	t.Run("omitted uses default false", func(t *testing.T) {
		for _, input := range []string{`{"version":1}`, `{"shortcuts":[{"key":"Left","modifiers":["Control","Option"],"action":"left-half"}]}`} {
			got, err := DecodeSettings(strings.NewReader(input))
			if err != nil {
				t.Fatal(err)
			}
			if got.TraverseSingleScreen {
				t.Fatalf("DecodeSettings(%s) traverseSingleScreen = true; want false", input)
			}
		}
		if DefaultSettings().TraverseSingleScreen {
			t.Fatal("DefaultSettings traverseSingleScreen = true; want false")
		}
	})
	t.Run("null and non-boolean values are rejected", func(t *testing.T) {
		for _, input := range []string{`{"version":1,"traverseSingleScreen":null}`, `{"version":1,"traverseSingleScreen":"yes"}`, `{"version":1,"traverseSingleScreen":1}`} {
			_, err := DecodeSettings(strings.NewReader(input))
			if err == nil || !strings.Contains(err.Error(), "traverseSingleScreen") {
				t.Fatalf("DecodeSettings(%s) error = %v; want error mentioning traverseSingleScreen", input, err)
			}
		}
	})
	t.Run("legacy document containing the key is rejected", func(t *testing.T) {
		if _, err := DecodeSettings(strings.NewReader(`{"traverseSingleScreen":true}`)); err == nil {
			t.Fatal("legacy traverseSingleScreen succeeded; want legacy rejection")
		}
	})
}

func TestTraverseSingleScreenReachesSessionAndReload(t *testing.T) {
	settings := DefaultSettings()
	session := newActionSession(settings)
	if session.traverseSingleScreen {
		t.Fatal("default session traverseSingleScreen = true; want false")
	}
	settings.TraverseSingleScreen = true
	session.UpdateSettings(settings)
	if !session.traverseSingleScreen {
		t.Fatal("UpdateSettings did not apply traverseSingleScreen")
	}
	if !newActionSession(settings).traverseSingleScreen {
		t.Fatal("newActionSession did not apply traverseSingleScreen")
	}
}
