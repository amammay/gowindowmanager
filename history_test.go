package main

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestConfiguredOneShotPlacementUsesSharedSettings(t *testing.T) {
	settings := DefaultSettings()
	settings.SpecifiedWidth = 900
	settings.SpecifiedHeight = 700
	displays := []Display{{Frame: Rect{Width: 2000, Height: 1200}, Visible: Rect{Width: 2000, Height: 1100}}}
	got, err := newActionSession(settings).staticPlacement(Rect{Width: 100, Height: 100}, displays, 0, "specified")
	if err != nil {
		t.Fatal(err)
	}
	want := Rect{X: 550, Y: 200, Width: 900, Height: 700}
	if got != want {
		t.Fatalf("configured one-shot specified = %+v, want %+v", got, want)
	}
}

func TestConfiguredOneShotPlacementUsesDecodedPreferences(t *testing.T) {
	settings, err := DecodeSettings(strings.NewReader(`{"version":1,"almostMaximizeWidth":0.5,"almostMaximizeHeight":0.5,"sizeOffset":50,"widthStepSize":10,"minimumWindowWidth":0,"minimumWindowHeight":0,"curtainChangeSize":false,"centeredDirectionalMove":false,"resizeOnDirectionalMove":true,"subsequentExecutionMode":"resize"}`))
	if err != nil {
		t.Fatal(err)
	}
	displays := []Display{{Frame: Rect{Width: 1000, Height: 800}, Visible: Rect{Width: 1000, Height: 800}}}
	window := Rect{X: 100, Y: 100, Width: 400, Height: 300}
	for _, tc := range []struct {
		action string
		want   Rect
	}{
		{"almost-maximize", Rect{250, 200, 500, 400}},
		{"larger", Rect{75, 75, 450, 350}},
		{"larger-width", Rect{95, 100, 410, 300}},
		{"move-left", Rect{0, 100, 500, 300}},
	} {
		got, err := newActionSession(settings).staticPlacement(window, displays, 0, tc.action)
		if err != nil || got != tc.want {
			t.Errorf("%s: got %+v, err %v; want %+v", tc.action, got, err, tc.want)
		}
	}
}

func TestSelectedCycleSizesFollowUpstreamOrderAndAllowNoHalf(t *testing.T) {
	if got, want := cycleSizeFractions(validCycleSizeBits), []float64{.5, 2.0 / 3, 3.0 / 4, 1.0 / 4, 1.0 / 3}; !equalFractions(got, want) {
		t.Fatalf("all selected fractions = %v; want %v", got, want)
	}
	withoutHalf := cycleSizeFractions(cycleTwoThirds | cycleOneThird)
	if got, want := withoutHalf, []float64{2.0 / 3, 1.0 / 3}; !equalFractions(got, want) {
		t.Fatalf("selection without half = %v; want %v", got, want)
	}
	if value, next, ok := nextCycleSize(withoutHalf, firstCycleSizeIndex(withoutHalf)); !ok || value != 2.0/3 || next != 0 {
		t.Fatalf("first repeat without half = (%v, %d, %v); want (2/3, 0, true)", value, next, ok)
	}
}

func equalFractions(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestSelectedCycleSizesRepeatAndReloadSafely(t *testing.T) {
	window := fakeState("a", Rect{X: 10, Y: 10, Width: 30, Height: 20})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: []string{"a", "a", "a", "a", "a", "a", "a", "a", "a", "a", "a"}}
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentResize
	s.selectedCycleSizes = validCycleSizeBits
	for i, want := range []Rect{{0, 0, 50, 100}, {0, 0, 66, 100}, {0, 0, 75, 100}, {0, 0, 25, 100}, {0, 0, 33, 100}, {0, 0, 50, 100}} {
		if err := s.Perform("left-half"); err != nil {
			t.Fatal(err)
		}
		if window.frame != want {
			t.Fatalf("step %d frame=%+v; want %+v; state=%+v", i, window.frame, want, *s.states[0])
		}
	}
	updated := DefaultSettings()
	updated.SubsequentExecutionMode = SubsequentResize
	updated.SelectedCycleSizes = cycleOneThird | cycleTwoThirds
	s.UpdateSettings(updated)
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{0, 0, 66, 100}); window.frame != want {
		t.Fatalf("first repeat after reload=%+v; want first selected size %+v", window.frame, want)
	}
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{0, 0, 33, 100}); window.frame != want {
		t.Fatalf("second repeat after reload=%+v; want next selected 1/3 %+v", window.frame, want)
	}
	updated.SelectedCycleSizes = 0
	s.UpdateSettings(updated)
	for i := 0; i < 3; i++ {
		if err := s.Perform("left-half"); err != nil {
			t.Fatal(err)
		}
		if want := (Rect{0, 0, 50, 100}); window.frame != want {
			t.Fatalf("explicit empty selection frame=%+v; want static base %+v", window.frame, want)
		}
	}
}

func TestSelectedCycleSizesApplyToCenterCornerAndDirectionalResizes(t *testing.T) {
	selected := cycleTwoThirds | cycleOneThird // No half: first repeat starts at two-thirds.
	for _, tc := range []struct {
		name      string
		action    string
		configure func(*actionSession)
		want      Rect
	}{
		{"center-half", "center-half", func(s *actionSession) { s.centerHalfCycles = true }, Rect{X: 34, Y: 0, Width: 133, Height: 100}},
		{"corner-half", "top-left", func(s *actionSession) { s.subsequentExecutionMode = SubsequentResize }, Rect{X: 0, Y: 0, Width: 133, Height: 50}},
		{"directional", "move-right", func(s *actionSession) { s.resizeOnDirectionalMove = true }, Rect{X: 67, Y: 40, Width: 133, Height: 20}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			window := fakeState("a", Rect{X: 10, Y: 10, Width: 30, Height: 20})
			backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: []string{"a", "a"}, displayList: []Display{{Visible: Rect{Width: 200, Height: 100}}}}
			s := newFakeSession(backend, false)
			s.selectedCycleSizes = selected
			tc.configure(s)
			if err := s.Perform(tc.action); err != nil {
				t.Fatal(err)
			}
			if err := s.Perform(tc.action); err != nil {
				t.Fatal(err)
			}
			if window.frame != tc.want {
				t.Fatalf("frame=%+v; want %+v", window.frame, tc.want)
			}
		})
	}
}

func TestFailedSelectedSizeApplyDoesNotAdvance(t *testing.T) {
	window := fakeState("a", Rect{Width: 20, Height: 20})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: []string{"a", "a", "a"}}
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentResize
	s.selectedCycleSizes = cycleTwoThirds | cycleOneThird
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	wantFirst := Rect{0, 0, 66, 100}
	window.applyErr = fmt.Errorf("simulated failed apply")
	if err := s.Perform("left-half"); err == nil {
		t.Fatal("repeated apply succeeded; want failure")
	}
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if window.frame != wantFirst {
		t.Fatalf("retry frame=%+v; want first selected size %+v", window.frame, wantFirst)
	}
}

func TestCycleSizeReloadPreservesUnrelatedAndUnchangedCycles(t *testing.T) {
	t.Run("changed mask leaves vertical third repeat intact", func(t *testing.T) {
		window := fakeState("a", Rect{Width: 20, Height: 20})
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: []string{"a", "a"}}
		s := newFakeSession(backend, false)
		s.subsequentExecutionMode = SubsequentResize
		defer s.Close()
		if err := s.Perform("top-vertical-third"); err != nil {
			t.Fatal(err)
		}
		settings := DefaultSettings()
		settings.SubsequentExecutionMode = SubsequentResize
		settings.SelectedCycleSizes = cycleOneQuarter
		s.UpdateSettings(settings)
		if err := s.Perform("top-vertical-third"); err != nil {
			t.Fatal(err)
		}
		assertRectNear(t, window.frame, Rect{X: 0, Y: 100 - 33 - 100.0/3, Width: 100, Height: 100.0 / 3})
	})
	t.Run("unchanged mask keeps half cycle cursor", func(t *testing.T) {
		window := fakeState("a", Rect{Width: 20, Height: 20})
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: []string{"a", "a", "a"}}
		s := newFakeSession(backend, false)
		s.subsequentExecutionMode = SubsequentResize
		defer s.Close()
		for range 2 {
			if err := s.Perform("left-half"); err != nil {
				t.Fatal(err)
			}
		}
		settings := DefaultSettings()
		settings.SubsequentExecutionMode = SubsequentResize
		s.UpdateSettings(settings)
		if err := s.Perform("left-half"); err != nil {
			t.Fatal(err)
		}
		if want := (Rect{0, 0, 33, 100}); window.frame != want {
			t.Fatalf("half repeat after unchanged reload = %+v; want %+v", window.frame, want)
		}
	})
}

func TestSelectedSizesAtDisplayBoundaryAndMonitorPrecedence(t *testing.T) {
	primary := Display{Frame: Rect{Width: 200, Height: 100}, Visible: Rect{Width: 200, Height: 100}}
	secondary := Display{Frame: Rect{X: 200, Width: 200, Height: 100}, Visible: Rect{X: 200, Width: 200, Height: 100}}
	for _, tc := range []struct {
		name     string
		mode     SubsequentExecutionMode
		displays []Display
		want     Rect
	}{
		{"single display boundary resizes", SubsequentAcrossAndResize, []Display{primary}, Rect{0, 0, 50, 100}},
		{"monitor traversal takes precedence", SubsequentCycleMonitor, []Display{primary, secondary}, Rect{200, 0, 100, 100}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			window := fakeState("a", Rect{X: 10, Y: 10, Width: 20, Height: 20})
			backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": window}, next: []string{"a", "a"}, displayList: tc.displays}
			s := newFakeSession(backend, false)
			s.subsequentExecutionMode = tc.mode
			s.selectedCycleSizes = cycleOneQuarter
			defer s.Close()
			for range 2 {
				if err := s.Perform("left-half"); err != nil {
					t.Fatal(err)
				}
			}
			if window.frame != tc.want {
				t.Fatalf("frame=%+v; want %+v", window.frame, tc.want)
			}
		})
	}
}

type fakeWindowState struct {
	id              string
	frame           Rect
	applyErr        error
	closed          int
	bundleID        string
	bundleAvailable bool
	applyCalls      int
	sameCalls       int
	applied         []Rect
}
type fakeWindow struct {
	state              *fakeWindowState
	snapshot           Rect
	applicationWindows []historyWindow
	enumerationErr     error
	enumerationCalls   int
	allWindows         []historyWindow
	allWindowsErr      error
	allWindowsCalls    int
	// unfilteredWindows, when non-nil, is what reverse-all enumerates.
	unfilteredWindows []historyWindow
	unfilteredCalls   int
}

func (w *fakeWindow) Frame() Rect                 { return w.snapshot }
func (w *fakeWindow) AppBundleID() (string, bool) { return w.state.bundleID, w.state.bundleAvailable }
func (w *fakeWindow) ApplicationWindows() ([]historyWindow, error) {
	w.enumerationCalls++
	return w.applicationWindows, w.enumerationErr
}
func (w *fakeWindow) AllWindows() ([]historyWindow, error) {
	w.allWindowsCalls++
	return w.allWindows, w.allWindowsErr
}
func (w *fakeWindow) AllWindowsUnfiltered() ([]historyWindow, error) {
	w.unfilteredCalls++
	if w.unfilteredWindows != nil {
		return w.unfilteredWindows, w.allWindowsErr
	}
	return w.allWindows, w.allWindowsErr
}
func (w *fakeWindow) Apply(r Rect) error {
	w.state.applyCalls++
	w.state.applied = append(w.state.applied, r)
	if w.state.applyErr != nil {
		e := w.state.applyErr
		w.state.applyErr = nil
		return e
	}
	w.state.frame = r
	return nil
}
func (w *fakeWindow) Same(other historyWindow) bool {
	w.state.sameCalls++
	o, ok := other.(*fakeWindow)
	return ok && w.state.id == o.state.id
}
func (w *fakeWindow) Close() { w.state.closed++ }

type fakeHistoryBackend struct {
	states        map[string]*fakeWindowState
	next          []string
	displayList   []Display
	primary       int
	emptyDisplays bool
	displayCalls  int
}

func (b *fakeHistoryBackend) open() (historyWindow, error) {
	id := b.next[0]
	b.next = b.next[1:]
	s := b.states[id]
	return &fakeWindow{state: s, snapshot: s.frame}, nil
}
func (b *fakeHistoryBackend) displays() ([]Display, int, error) {
	b.displayCalls++
	if b.emptyDisplays {
		return nil, 0, nil
	}
	if b.displayList != nil {
		return b.displayList, b.primary, nil
	}
	return []Display{{Visible: Rect{0, 0, 100, 100}}}, 0, nil
}
func newFakeSession(b *fakeHistoryBackend, repeat bool) *actionSession {
	return &actionSession{open: b.open, displays: b.displays, repeatedMaximizeRestoresPrevious: repeat, subsequentExecutionMode: SubsequentNone, selectedCycleSizes: defaultCycleSizeBits}
}
func fakeState(id string, frame Rect) *fakeWindowState { return &fakeWindowState{id: id, frame: frame} }

func TestHistoryIsPerWindowAndRestoreReturnsOriginal(t *testing.T) {
	a := fakeState("a", Rect{10, 10, 20, 20})
	b := fakeState("b", Rect{30, 30, 10, 10})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a, "b": b}, next: []string{"a", "b", "a", "b"}}
	s := newFakeSession(backend, false)
	defer s.Close()
	for _, action := range []string{"left", "right", "restore", "restore"} {
		if err := s.Perform(action); err != nil {
			t.Fatal(err)
		}
	}
	if !sameFrame(a.frame, Rect{10, 10, 20, 20}) || !sameFrame(b.frame, Rect{30, 30, 10, 10}) {
		t.Fatalf("restore frames: a=%+v b=%+v", a.frame, b.frame)
	}
	if len(s.states) != 2 {
		t.Fatalf("states=%d", len(s.states))
	}
}

func TestShortcutActionGroupCyclesThroughSharedWindowHistory(t *testing.T) {
	group := Shortcut{Key: "A", Modifiers: []string{"Command"}, Actions: []string{"left-half", "right-half"}}
	t.Run("per-window, wraps, and restarts outside the group", func(t *testing.T) {
		a := fakeState("a", Rect{20, 20, 100, 100})
		b := fakeState("b", Rect{40, 30, 120, 90})
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a, "b": b}, next: []string{"a", "b", "a", "a", "a"}, displayList: singleDisplay}
		s := newFakeSession(backend, false)
		defer s.Close()
		for _, shortcut := range []Shortcut{group, group, group, {Key: "C", Modifiers: []string{"Command"}, Action: "center"}, group} {
			if err := s.PerformShortcut(shortcut); err != nil {
				t.Fatal(err)
			}
		}
		if a.frame != (Rect{0, 0, 500, 800}) || b.frame != (Rect{0, 0, 500, 800}) {
			t.Fatalf("window frames after independent group cycles: a=%+v b=%+v", a.frame, b.frame)
		}
	})
	t.Run("switching overlapping chords and standalone actions restarts", func(t *testing.T) {
		a := fakeState("a", Rect{20, 20, 100, 100})
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a", "a", "a"}, displayList: singleDisplay}
		s := newFakeSession(backend, false)
		defer s.Close()
		otherGroup := Shortcut{Key: "B", Modifiers: []string{"Command"}, Actions: []string{"right-half", "center-half"}}
		standalone := Shortcut{Key: "C", Modifiers: []string{"Command"}, Action: "right-half"}
		steps := []struct {
			shortcut Shortcut
			want     Rect
		}{
			{group, Rect{0, 0, 500, 800}},
			{group, Rect{500, 0, 500, 800}},
			{otherGroup, Rect{500, 0, 500, 800}}, // A shared action does not carry the cycle across chords.
			{otherGroup, Rect{250, 0, 500, 800}},
			{standalone, Rect{500, 0, 500, 800}}, // Standalone right-half resets the next group press.
			{otherGroup, Rect{500, 0, 500, 800}},
		}
		for _, step := range steps {
			if err := s.PerformShortcut(step.shortcut); err != nil {
				t.Fatal(err)
			}
			if a.frame != step.want {
				t.Fatalf("shortcut %+v produced %+v; want %+v", step.shortcut, a.frame, step.want)
			}
		}
	})
	t.Run("external move restarts at first action", func(t *testing.T) {
		a := fakeState("a", Rect{20, 20, 100, 100})
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a"}, displayList: singleDisplay}
		s := newFakeSession(backend, false)
		defer s.Close()
		if err := s.PerformShortcut(group); err != nil {
			t.Fatal(err)
		}
		if err := s.PerformShortcut(group); err != nil {
			t.Fatal(err)
		}
		a.frame = Rect{200, 100, 300, 300}
		if err := s.PerformShortcut(group); err != nil {
			t.Fatal(err)
		}
		if want := (Rect{0, 0, 500, 800}); a.frame != want {
			t.Fatalf("frame after external move = %+v; want first action %+v", a.frame, want)
		}
	})
	t.Run("failed action retries without advancing", func(t *testing.T) {
		a := fakeState("a", Rect{20, 20, 100, 100})
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a"}, displayList: singleDisplay}
		s := newFakeSession(backend, false)
		defer s.Close()
		if err := s.PerformShortcut(group); err != nil {
			t.Fatal(err)
		}
		a.applyErr = errors.New("fake apply failure")
		if err := s.PerformShortcut(group); err == nil {
			t.Fatal("expected fake apply failure")
		}
		if err := s.PerformShortcut(group); err != nil {
			t.Fatal(err)
		}
		if want := (Rect{500, 0, 500, 800}); a.frame != want {
			t.Fatalf("frame after retry = %+v; want second group action %+v", a.frame, want)
		}
	})
}

func TestShortcutGroupRestoreAfterExternalMoveUsesSavedFrame(t *testing.T) {
	original := Rect{20, 20, 100, 100}
	a := fakeState("a", original)
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: singleDisplay}
	s := newFakeSession(backend, false)
	defer s.Close()
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	a.frame = Rect{200, 100, 300, 300}
	group := Shortcut{Key: "A", Modifiers: []string{"Command"}, Actions: []string{"restore", "right-half"}}
	if err := s.PerformShortcut(group); err != nil {
		t.Fatal(err)
	}
	if a.frame != original {
		t.Fatalf("restore frame = %+v; want %+v", a.frame, original)
	}
}

func TestExternalMoveInvalidatesThenRebasesRestore(t *testing.T) {
	a := fakeState("a", Rect{10, 10, 20, 20})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a"}}
	s := newFakeSession(backend, false)
	defer s.Close()
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	a.frame = Rect{15, 17, 22, 24}
	if err := s.Perform("right-half"); err != nil {
		t.Fatal(err)
	}
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if !sameFrame(a.frame, Rect{15, 17, 22, 24}) {
		t.Fatalf("restore frame=%+v", a.frame)
	}
}

func TestExplicitRestoreAfterExternalMoveUsesSavedUserFrame(t *testing.T) {
	original := Rect{10, 10, 20, 20}
	a := fakeState("a", original)
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}}
	s := newFakeSession(backend, false)
	defer s.Close()
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	a.frame = Rect{35, 25, 45, 35}
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if !sameFrame(a.frame, original) {
		t.Fatalf("frame=%+v want %+v", a.frame, original)
	}
}

func TestFailedApplyAfterExternalMoveDoesNotCommitHistory(t *testing.T) {
	original := Rect{10, 10, 20, 20}
	a := fakeState("a", original)
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a"}}
	s := newFakeSession(backend, false)
	defer s.Close()
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	a.frame = Rect{35, 25, 45, 35}
	a.applyErr = errors.New("apply rejected")
	if err := s.Perform("right-half"); err == nil {
		t.Fatal("expected failed apply")
	}
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if !sameFrame(a.frame, original) {
		t.Fatalf("failed action changed restore history to %+v", a.frame)
	}
}

func TestFailedApplyDoesNotCreateHistory(t *testing.T) {
	a := fakeState("a", Rect{1, 2, 30, 40})
	a.applyErr = errors.New("apply rejected")
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}}
	s := newFakeSession(backend, false)
	defer s.Close()
	if err := s.Perform("left-half"); err == nil {
		t.Fatal("expected apply error")
	}
	if len(s.states) != 0 {
		t.Fatalf("failed apply stored %d states", len(s.states))
	}
	if err := s.Perform("restore"); err == nil {
		t.Fatal("restore should have no successful history")
	}
}

func TestRepeatedMaximizeRestoresOnlyWhenEnabled(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("enabled=%v", enabled), func(t *testing.T) {
			a := fakeState("a", Rect{10, 10, 20, 20})
			backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}}
			s := newFakeSession(backend, enabled)
			defer s.Close()
			if err := s.Perform("max"); err != nil {
				t.Fatal(err)
			}
			if err := s.Perform("maximize"); err != nil {
				t.Fatal(err)
			}
			want := Rect{0, 0, 100, 100}
			if enabled {
				want = Rect{10, 10, 20, 20}
			}
			if !sameFrame(a.frame, want) {
				t.Fatalf("frame=%+v want=%+v", a.frame, want)
			}
		})
	}
}

func TestRepeatedMaximizeResetsAfterOtherActionAndOnToggle(t *testing.T) {
	start := Rect{10, 10, 20, 20}
	a := fakeState("a", start)
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a", "a", "a"}}
	s := newFakeSession(backend, true)
	defer s.Close()
	for _, action := range []string{"maximize", "maximize", "maximize", "maximize", "almost-maximize", "almost-maximize"} {
		if err := s.Perform(action); err != nil {
			t.Fatal(err)
		}
	}
	// The last almost-maximize pair restores the frame captured before it.
	if !sameFrame(a.frame, Rect{10, 10, 20, 20}) {
		t.Fatalf("final maximize pair frame=%+v", a.frame)
	}
	b := fakeState("b", start)
	backend2 := &fakeHistoryBackend{states: map[string]*fakeWindowState{"b": b}, next: []string{"b", "b", "b"}}
	s2 := newFakeSession(backend2, true)
	defer s2.Close()
	for _, action := range []string{"maximize", "left-half", "maximize"} {
		if err := s2.Perform(action); err != nil {
			t.Fatal(err)
		}
	}
	if sameFrame(b.frame, start) {
		t.Fatal("maximize incorrectly toggled through intervening action")
	}
}

func TestHistoryCloseAndEvictionReleaseRetainedWindows(t *testing.T) {
	states := map[string]*fakeWindowState{}
	ids := make([]string, maxTrackedWindows+1)
	for i := range ids {
		ids[i] = fmt.Sprint(i)
		states[ids[i]] = fakeState(ids[i], Rect{1, 1, 10, 10})
	}
	backend := &fakeHistoryBackend{states: states, next: append([]string(nil), ids...)}
	s := newFakeSession(backend, false)
	for range ids {
		if err := s.Perform("left-half"); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.states) != maxTrackedWindows || states[ids[0]].closed != 1 {
		t.Fatalf("retained=%d first-close=%d", len(s.states), states[ids[0]].closed)
	}
	s.Close()
	if len(s.states) != 0 || states[ids[1]].closed != 1 {
		t.Fatalf("cleanup retained=%d second-close=%d", len(s.states), states[ids[1]].closed)
	}
}

func TestSubsequentResizeCyclesHalfSizesAndResets(t *testing.T) {
	a := fakeState("a", Rect{100, 100, 300, 200})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a", "a", "a"}, displayList: []Display{{Visible: Rect{0, 0, 800, 600}}}}
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentResize
	defer s.Close()
	want := []Rect{{0, 0, 400, 600}, {0, 0, 533, 600}, {0, 0, 266, 600}, {0, 0, 400, 600}}
	for i, action := range []string{"left-half", "left", "left-half", "left-half"} {
		if err := s.Perform(action); err != nil {
			t.Fatal(err)
		}
		if a.frame != want[i] {
			t.Fatalf("step %d got %+v want %+v", i, a.frame, want[i])
		}
	}
	// A different half action resets its own cycle to the first half.
	backend.next = append(backend.next, "a", "a", "a")
	for _, action := range []string{"right-half", "left-half"} {
		if err := s.Perform(action); err != nil {
			t.Fatal(err)
		}
	}
	if a.frame != (Rect{0, 0, 400, 600}) {
		t.Fatalf("different-action reset result %+v", a.frame)
	}
}

func TestSubsequentResizeVerticalHalvesAndFailedCycle(t *testing.T) {
	a := fakeState("a", Rect{10, 10, 100, 100})
	ds := []Display{{Visible: Rect{0, 0, 600, 600}}}
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a", "a", "a", "a"}, displayList: ds}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentResize
	defer s.Close()
	for _, tt := range []struct {
		action string
		want   Rect
	}{{"top-half", Rect{0, 0, 600, 300}}, {"top-half", Rect{0, 0, 600, 400}}} {
		if err := s.Perform(tt.action); err != nil {
			t.Fatal(err)
		}
		if a.frame != tt.want {
			t.Fatalf("%s frame %+v want %+v", tt.action, a.frame, tt.want)
		}
	}
	a.applyErr = errors.New("rejected")
	if err := s.Perform("top-half"); err == nil {
		t.Fatal("expected failed cycle")
	}
	if err := s.Perform("top-half"); err != nil {
		t.Fatal(err)
	}
	if a.frame != (Rect{0, 0, 600, 200}) {
		t.Fatalf("failed cycle advanced size index: %+v", a.frame)
	}
	a.frame = Rect{50, 50, 100, 100}
	if err := s.Perform("top-half"); err != nil {
		t.Fatal(err)
	}
	if a.frame != (Rect{0, 0, 600, 300}) {
		t.Fatalf("external movement did not reset cycle: %+v", a.frame)
	}
	if err := s.Perform("bottom-half"); err != nil {
		t.Fatal(err)
	}
	if a.frame != (Rect{0, 300, 600, 300}) {
		t.Fatalf("bottom initial half %+v", a.frame)
	}
	if err := s.Perform("bottom-half"); err != nil {
		t.Fatal(err)
	}
	if a.frame != (Rect{0, 200, 600, 400}) {
		t.Fatalf("bottom cycle half %+v", a.frame)
	}
}

func TestSwitchSidesCoversVerticalHalves(t *testing.T) {
	a := fakeState("a", Rect{10, 10, 100, 100})
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a"}, displayList: []Display{{Visible: Rect{0, 0, 600, 600}}}}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentSwitchSides
	defer s.Close()
	for _, action := range []string{"top-half", "top-half", "top-half", "top-half"} {
		if err := s.Perform(action); err != nil {
			t.Fatal(err)
		}
	}
	if a.frame != (Rect{0, 300, 600, 300}) {
		t.Fatalf("vertical side switch frame %+v", a.frame)
	}
}

func TestSubsequentSwitchSidesAlternatesAndIsTransactional(t *testing.T) {
	ds := []Display{{Visible: Rect{0, 0, 800, 600}}}
	a := fakeState("a", Rect{10, 20, 100, 100})
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a", "a", "a", "a"}, displayList: ds}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentSwitchSides
	defer s.Close()
	want := []Rect{{0, 0, 400, 600}, {400, 0, 400, 600}, {0, 0, 400, 600}, {400, 0, 400, 600}}
	for i := 0; i < 4; i++ {
		if err := s.Perform("left"); err != nil {
			t.Fatal(err)
		}
		if a.frame != want[i] {
			t.Fatalf("step %d got %+v want %+v", i, a.frame, want[i])
		}
	}
	// A failed switch does not store the opposite resulting action.
	a.frame = Rect{10, 20, 100, 100}
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	a.applyErr = errors.New("rejected")
	if err := s.Perform("left"); err == nil {
		t.Fatal("expected apply failure")
	}
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if a.frame != (Rect{400, 0, 400, 600}) {
		t.Fatalf("failed action advanced switch state: %+v", a.frame)
	}
}

func TestCycleMonitorWrapsOrderedDisplaysAndUsesDestinationFrames(t *testing.T) {
	a := fakeState("a", Rect{10, 10, 30, 30})
	ds := []Display{
		{Frame: Rect{0, 0, 100, 100}, Visible: Rect{0, 0, 100, 100}},
		{Frame: Rect{100, -100, 200, 150}, Visible: Rect{100, -100, 200, 150}},
		{Frame: Rect{-80, 0, 80, 120}, Visible: Rect{-80, 0, 80, 120}},
	}
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a"}, displayList: ds, primary: 0}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentCycleMonitor
	defer s.Close()
	want := []Rect{{0, 0, 50, 100}, {100, -100, 100, 150}, {-80, 0, 40, 120}, {0, 0, 50, 100}}
	for i := range want {
		if err := s.Perform("left-half"); err != nil {
			t.Fatal(err)
		}
		if a.frame != want[i] {
			t.Fatalf("cycle %d got %+v want %+v", i, a.frame, want[i])
		}
	}
}

func TestCycleMonitorSingleDisplayAndPrecedenceAndExclusions(t *testing.T) {
	// One display is a safe no-op cycle: the requested layout is reapplied there.
	a := fakeState("one", Rect{10, 10, 20, 20})
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"one": a}, next: []string{"one", "one"}, displayList: []Display{{Visible: Rect{0, 0, 100, 100}}}}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentCycleMonitor
	if err := s.Perform("center"); err != nil {
		t.Fatal(err)
	}
	if err := s.Perform("center"); err != nil {
		t.Fatal(err)
	}
	s.Close()

	ds := []Display{{Frame: Rect{0, 0, 400, 300}, Visible: Rect{0, 0, 400, 300}}, {Frame: Rect{400, 0, 400, 300}, Visible: Rect{400, 0, 400, 300}}}
	max := fakeState("max", Rect{20, 20, 100, 100})
	mb := &fakeHistoryBackend{states: map[string]*fakeWindowState{"max": max}, next: []string{"max", "max"}, displayList: ds}
	ms := newFakeSession(mb, true)
	ms.subsequentExecutionMode = SubsequentCycleMonitor
	if err := ms.Perform("maximize"); err != nil {
		t.Fatal(err)
	}
	if err := ms.Perform("max"); err != nil {
		t.Fatal(err)
	}
	if max.frame != (Rect{20, 20, 100, 100}) {
		t.Fatalf("maximize toggle lost precedence: %+v", max.frame)
	}
	ms.Close()

	// Six size-delta actions are excluded from cycle-monitor; half/double actions remain included.
	for _, action := range []string{"larger", "smaller", "larger-width", "smaller-width", "larger-height", "smaller-height"} {
		w := fakeState(action, Rect{20, 20, 200, 200})
		bb := &fakeHistoryBackend{states: map[string]*fakeWindowState{action: w}, next: []string{action, action}, displayList: ds}
		ss := newFakeSession(bb, false)
		ss.subsequentExecutionMode = SubsequentCycleMonitor
		if err := ss.Perform(action); err != nil {
			t.Fatal(err)
		}
		if err := ss.Perform(action); err != nil {
			t.Fatal(err)
		}
		if w.frame.X >= 400 {
			t.Errorf("%s unexpectedly cycled displays: %+v", action, w.frame)
		}
		ss.Close()
	}
}

func TestCycleMonitorSkipsExplicitDisplayActionsAndRestore(t *testing.T) {
	ds := []Display{{Frame: Rect{0, 0, 400, 300}, Visible: Rect{0, 0, 400, 300}}, {Frame: Rect{400, 0, 400, 300}, Visible: Rect{400, 0, 400, 300}}}
	a := fakeState("a", Rect{20, 20, 100, 100})
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a"}, displayList: ds}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentCycleMonitor
	defer s.Close()
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if a.frame != (Rect{20, 20, 100, 100}) {
		t.Fatalf("restore cycled monitors: %+v", a.frame)
	}
	// Explicit display actions retain their own destination behavior; they do not
	// advance once more through cycle-monitor on repetition.
	d := fakeState("display", Rect{20, 20, 100, 100})
	db := &fakeHistoryBackend{states: map[string]*fakeWindowState{"display": d}, next: []string{"display", "display"}, displayList: ds}
	dsesh := newFakeSession(db, false)
	dsesh.subsequentExecutionMode = SubsequentCycleMonitor
	if err := dsesh.Perform("display-two"); err != nil {
		t.Fatal(err)
	}
	if err := dsesh.Perform("display-two"); err != nil {
		t.Fatal(err)
	}
	if d.frame.X < 400 {
		t.Fatalf("explicit display action was cycle-monitored: %+v", d.frame)
	}
	dsesh.Close()

	// Half/double actions are classified as layout actions and do participate.
	z := fakeState("double", Rect{20, 20, 200, 100})
	zb := &fakeHistoryBackend{states: map[string]*fakeWindowState{"double": z}, next: []string{"double", "double"}, displayList: ds}
	zs := newFakeSession(zb, false)
	zs.subsequentExecutionMode = SubsequentCycleMonitor
	if err := zs.Perform("double-width-right"); err != nil {
		t.Fatal(err)
	}
	if err := zs.Perform("double-width-right"); err != nil {
		t.Fatal(err)
	}
	if z.frame.X != 400 {
		t.Fatalf("half/double action did not cycle monitor: %+v", z.frame)
	}
	zs.Close()
}

func TestSubsequentModesRejectEmptyDisplayList(t *testing.T) {
	a := fakeState("a", Rect{10, 10, 100, 100})
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a"}, emptyDisplays: true}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentResize
	if err := s.Perform("left-half"); err == nil {
		t.Fatal("expected empty display error")
	}
	if len(s.states) != 0 || a.closed != 1 {
		t.Fatalf("empty display retained history: states=%d closes=%d", len(s.states), a.closed)
	}
}

func threeHorizontalDisplays() []Display {
	return []Display{
		{Frame: Rect{0, 0, 400, 300}, Visible: Rect{0, 0, 400, 300}},
		{Frame: Rect{400, 0, 400, 300}, Visible: Rect{400, 0, 400, 300}},
		{Frame: Rect{800, 0, 400, 300}, Visible: Rect{800, 0, 400, 300}},
	}
}

func TestAcrossMonitorHorizontalTraversalAndWrap(t *testing.T) {
	ds := threeHorizontalDisplays()
	a := fakeState("a", Rect{450, 30, 100, 100})
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a", "a", "a"}, displayList: ds}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentAcrossMonitor
	defer s.Close()
	want := []Rect{{400, 0, 200, 300}, {200, 0, 200, 300}, {0, 0, 200, 300}, {1000, 0, 200, 300}, {800, 0, 200, 300}, {600, 0, 200, 300}}
	for i := range want {
		if err := s.Perform("left"); err != nil {
			t.Fatal(err)
		}
		if a.frame != want[i] {
			t.Fatalf("step %d got %+v want %+v", i, a.frame, want[i])
		}
	}
}

func TestAcrossAndResizeHorizontalBoundaryAndInterior(t *testing.T) {
	ds := threeHorizontalDisplays()
	for _, tc := range []struct {
		name    string
		start   Rect
		actions []string
		want    []Rect
	}{
		{"left-boundary", Rect{30, 30, 100, 100}, []string{"left-half", "left-half", "left-half", "left-half"}, []Rect{{0, 0, 200, 300}, {0, 0, 266, 300}, {0, 0, 133, 300}, {0, 0, 200, 300}}},
		{"right-boundary", Rect{1050, 30, 100, 100}, []string{"right-half", "right-half"}, []Rect{{1000, 0, 200, 300}, {934, 0, 266, 300}}},
		{"interior-traversal", Rect{450, 30, 100, 100}, []string{"left-half", "left-half"}, []Rect{{400, 0, 200, 300}, {200, 0, 200, 300}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := fakeState(tc.name, tc.start)
			calls := make([]string, len(tc.actions))
			for i := range calls {
				calls[i] = tc.name
			}
			b := &fakeHistoryBackend{states: map[string]*fakeWindowState{tc.name: a}, next: calls, displayList: ds}
			s := newFakeSession(b, false)
			s.subsequentExecutionMode = SubsequentAcrossAndResize
			defer s.Close()
			for i, action := range tc.actions {
				if err := s.Perform(action); err != nil {
					t.Fatal(err)
				}
				if a.frame != tc.want[i] {
					t.Fatalf("step %d got %+v want %+v", i, a.frame, tc.want[i])
				}
			}
		})
	}
}

func TestAcrossAndResizeFailedBoundaryDoesNotAdvanceSize(t *testing.T) {
	ds := threeHorizontalDisplays()
	a := fakeState("a", Rect{30, 30, 100, 100})
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a"}, displayList: ds}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentAcrossAndResize
	defer s.Close()
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	a.applyErr = errors.New("rejected")
	if err := s.Perform("left-half"); err == nil {
		t.Fatal("expected boundary apply failure")
	}
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if a.frame != (Rect{0, 0, 266, 300}) {
		t.Fatalf("failed boundary advanced cycle: %+v", a.frame)
	}
}

func TestAcrossModesSingleDisplayBehavior(t *testing.T) {
	displays := []Display{{Visible: Rect{0, 0, 800, 600}}}
	for _, tc := range []struct {
		mode SubsequentExecutionMode
		want Rect
	}{{SubsequentAcrossMonitor, Rect{0, 0, 400, 600}}, {SubsequentAcrossAndResize, Rect{0, 0, 533, 600}}} {
		a := fakeState(string(tc.mode), Rect{10, 10, 100, 100})
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{string(tc.mode): a}, next: []string{string(tc.mode), string(tc.mode)}, displayList: displays}
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = tc.mode
		if err := s.Perform("left-half"); err != nil {
			t.Fatal(err)
		}
		if err := s.Perform("left-half"); err != nil {
			t.Fatal(err)
		}
		if a.frame != tc.want {
			t.Errorf("%s got %+v want %+v", tc.mode, a.frame, tc.want)
		}
		s.Close()
	}
}

func TestAcrossVerticalNearestTieNoOverlapAndWrap(t *testing.T) {
	source := Display{Frame: Rect{0, 0, 400, 300}, Visible: Rect{0, 0, 400, 300}}
	t.Run("nearest distance before overlap", func(t *testing.T) {
		near := Display{Frame: Rect{0, -200, 200, 200}, Visible: Rect{0, -200, 200, 200}}
		far := Display{Frame: Rect{0, -350, 400, 300}, Visible: Rect{0, -350, 400, 300}}
		ds := []Display{source, far, near}
		idx, ok := verticalNeighborIndex(OrderedDisplays(ds), 2, true, false)
		if !ok {
			t.Fatal("expected vertical neighbor")
		}
		ordered := OrderedDisplays(ds)
		if ordered[idx].Frame != near.Frame {
			t.Fatalf("selected %+v instead of nearest %+v", ordered[idx].Frame, near.Frame)
		}
	})
	t.Run("tie favors overlap", func(t *testing.T) {
		narrow := Display{Frame: Rect{0, -200, 200, 200}, Visible: Rect{0, -200, 200, 200}}
		wide := Display{Frame: Rect{100, -200, 300, 200}, Visible: Rect{100, -200, 300, 200}}
		ds := OrderedDisplays([]Display{source, narrow, wide})
		sourceIdx := BestDisplay(source.Frame, ds, 0)
		idx, ok := verticalNeighborIndex(ds, sourceIdx, true, false)
		if !ok || ds[idx].Frame != wide.Frame {
			t.Fatalf("tie chose %v, want wider overlap %v", ok, wide.Frame)
		}
	})
	t.Run("repeated top lands on nearest above screen", func(t *testing.T) {
		near := Display{Frame: Rect{100, -200, 300, 200}, Visible: Rect{100, -200, 300, 200}}
		far := Display{Frame: Rect{0, -350, 400, 300}, Visible: Rect{0, -350, 400, 300}}
		ds := []Display{source, far, near}
		a := fakeState("nearest", Rect{20, 20, 100, 100})
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"nearest": a}, next: []string{"nearest", "nearest"}, displayList: ds}
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentAcrossMonitor
		defer s.Close()
		if err := s.Perform("top-half"); err != nil {
			t.Fatal(err)
		}
		if err := s.Perform("top-half"); err != nil {
			t.Fatal(err)
		}
		if a.frame != (Rect{100, -100, 300, 100}) {
			t.Fatalf("nearest top traversal result %+v", a.frame)
		}
	})
	t.Run("no horizontal overlap", func(t *testing.T) {
		side := Display{Frame: Rect{500, -200, 200, 200}, Visible: Rect{500, -200, 200, 200}}
		ds := OrderedDisplays([]Display{source, side})
		sourceIdx := BestDisplay(source.Frame, ds, 0)
		if _, ok := verticalNeighborIndex(ds, sourceIdx, true, true); ok {
			t.Fatal("side-by-side screen selected as vertical neighbor")
		}
	})
	t.Run("across monitor wraps farthest opposite", func(t *testing.T) {
		near := Display{Frame: Rect{0, 300, 400, 300}, Visible: Rect{0, 300, 400, 300}}
		far := Display{Frame: Rect{0, 900, 400, 400}, Visible: Rect{0, 900, 400, 400}}
		ds := []Display{source, near, far}
		a := fakeState("wrap", Rect{20, 20, 100, 100})
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"wrap": a}, next: []string{"wrap", "wrap"}, displayList: ds}
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentAcrossMonitor
		defer s.Close()
		if err := s.Perform("top-half"); err != nil {
			t.Fatal(err)
		}
		if err := s.Perform("top-half"); err != nil {
			t.Fatal(err)
		}
		if a.frame != (Rect{0, 1100, 400, 200}) {
			t.Fatalf("wrapped to %+v, expected far opposite screen bottom", a.frame)
		}
	})
	t.Run("across and resize does not wrap", func(t *testing.T) {
		below := Display{Frame: Rect{0, 300, 400, 300}, Visible: Rect{0, 300, 400, 300}}
		ds := []Display{source, below}
		a := fakeState("nowrap", Rect{20, 20, 100, 100})
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"nowrap": a}, next: []string{"nowrap", "nowrap"}, displayList: ds}
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentAcrossAndResize
		defer s.Close()
		if err := s.Perform("top-half"); err != nil {
			t.Fatal(err)
		}
		if err := s.Perform("top-half"); err != nil {
			t.Fatal(err)
		}
		if a.frame != (Rect{0, 0, 400, 200}) {
			t.Fatalf("no-wrap boundary result %+v", a.frame)
		}
	})
	t.Run("repeated bottom lands on screen below with top half", func(t *testing.T) {
		below := Display{Frame: Rect{0, 300, 400, 300}, Visible: Rect{0, 300, 400, 300}}
		ds := []Display{source, below}
		a := fakeState("bottom", Rect{20, 20, 100, 100})
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"bottom": a}, next: []string{"bottom", "bottom"}, displayList: ds}
		s := newFakeSession(b, false)
		s.subsequentExecutionMode = SubsequentAcrossMonitor
		defer s.Close()
		if err := s.Perform("bottom-half"); err != nil {
			t.Fatal(err)
		}
		if err := s.Perform("bottom-half"); err != nil {
			t.Fatal(err)
		}
		if a.frame != (Rect{0, 300, 400, 150}) {
			t.Fatalf("bottom traversal result %+v", a.frame)
		}
	})
}

func TestAcrossModeExternalMoveAndFailedApply(t *testing.T) {
	ds := threeHorizontalDisplays()
	a := fakeState("a", Rect{450, 30, 100, 100})
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a"}, displayList: ds}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentAcrossMonitor
	defer s.Close()
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	a.applyErr = errors.New("rejected")
	if err := s.Perform("left-half"); err == nil {
		t.Fatal("expected failed cross-screen apply")
	}
	if err := s.Perform("left"); err != nil {
		t.Fatal(err)
	}
	if a.frame != (Rect{200, 0, 200, 300}) {
		t.Fatalf("failed action changed traversal state: %+v", a.frame)
	}
	a.frame = Rect{450, 30, 100, 100}
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if a.frame != (Rect{400, 0, 200, 300}) {
		t.Fatalf("external move did not reset across mode: %+v", a.frame)
	}
}

func TestAcrossAndResizeBasicCornerStillCyclesWidth(t *testing.T) {
	a := fakeState("a", Rect{20, 20, 100, 100})
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: []Display{{Visible: Rect{0, 0, 800, 600}}}}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentAcrossAndResize
	defer s.Close()
	if err := s.Perform("top-right"); err != nil {
		t.Fatal(err)
	}
	if err := s.Perform("top-right"); err != nil {
		t.Fatal(err)
	}
	if a.frame != (Rect{267, 0, 533, 300}) {
		t.Fatalf("across-and-resize corner result %+v", a.frame)
	}
}

func TestAcrossMonitorBasicCornerRemainsStatic(t *testing.T) {
	a := fakeState("a", Rect{20, 20, 100, 100})
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: []Display{{Visible: Rect{0, 0, 800, 600}}}}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentAcrossMonitor
	defer s.Close()
	for i := 0; i < 2; i++ {
		if err := s.Perform("top-right"); err != nil {
			t.Fatal(err)
		}
	}
	if a.frame != (Rect{400, 0, 400, 300}) {
		t.Fatalf("across-monitor corner changed size: %+v", a.frame)
	}
}

func TestResizeAndCycleQuadrantsRowMajorSequence(t *testing.T) {
	bounds := Rect{-501, -100, 801, 601}
	a := fakeState("a", Rect{-450, -50, 100, 100})
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a", "a"}, displayList: []Display{{Visible: bounds}}}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentResizeAndCycleQuadrants
	defer s.Close()
	want := []Rect{{-501, -100, 400, 300}, {-100, -100, 400, 300}, {-501, 201, 400, 300}, {-100, 201, 400, 300}, {-501, -100, 400, 300}}
	for i := range want {
		if err := s.Perform("top-left"); err != nil {
			t.Fatal(err)
		}
		if a.frame != want[i] {
			t.Fatalf("position %d got %+v want %+v", i, a.frame, want[i])
		}
	}
}

func TestQuadrantSequenceAcceptsMatchingNextCornerAndResetsOtherwise(t *testing.T) {
	bounds := Rect{0, 0, 800, 600}
	a := fakeState("a", Rect{20, 20, 100, 100})
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a", "a"}, displayList: []Display{{Visible: bounds}}}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentResizeAndCycleQuadrants
	defer s.Close()
	for _, action := range []string{"top-left", "top-left", "top-right"} {
		if err := s.Perform(action); err != nil {
			t.Fatal(err)
		}
	}
	if a.frame != (Rect{0, 300, 400, 300}) {
		t.Fatalf("requested corner matching current sub-position did not advance row-major: %+v", a.frame)
	}
	if err := s.Perform("bottom-right"); err != nil {
		t.Fatal(err)
	}
	if a.frame != (Rect{400, 300, 400, 300}) {
		t.Fatalf("unmatched requested corner did not reset: %+v", a.frame)
	}
}

func TestRestoreClearsQuadrantSubPosition(t *testing.T) {
	start := Rect{20, 20, 100, 100}
	a := fakeState("a", start)
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a", "a"}, displayList: []Display{{Visible: Rect{0, 0, 800, 600}}}}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentResizeAndCycleQuadrants
	defer s.Close()
	for _, action := range []string{"top-left", "top-left", "restore", "top-right"} {
		if err := s.Perform(action); err != nil {
			t.Fatal(err)
		}
	}
	if a.frame != (Rect{400, 0, 400, 300}) {
		t.Fatalf("restore left stale quadrant sub-position: %+v", a.frame)
	}
}

func TestQuadrantCycleFailedApplyAndExternalMovement(t *testing.T) {
	bounds := Rect{-1000, -200, 1001, 701}
	a := fakeState("a", Rect{-900, -100, 100, 100})
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a"}, displayList: []Display{{Visible: bounds}}}
	s := newFakeSession(b, false)
	s.subsequentExecutionMode = SubsequentResizeAndCycleQuadrants
	defer s.Close()
	if err := s.Perform("top-left"); err != nil {
		t.Fatal(err)
	}
	a.applyErr = errors.New("apply rejected")
	if err := s.Perform("top-left"); err == nil {
		t.Fatal("expected quadrant apply failure")
	}
	if err := s.Perform("top-left"); err != nil {
		t.Fatal(err)
	}
	if a.frame != (Rect{-499, -200, 500, 350}) {
		t.Fatalf("failed apply advanced quadrant: %+v", a.frame)
	}
	a.frame = Rect{-800, -150, 123, 111}
	if err := s.Perform("top-left"); err != nil {
		t.Fatal(err)
	}
	if a.frame != (Rect{-1000, -200, 500, 350}) {
		t.Fatalf("external movement did not reset quadrant sequence: %+v", a.frame)
	}
}

func TestResizeModeCyclesCornerWidthsAnchoredAtEachCorner(t *testing.T) {
	bounds := Rect{-501, -100, 801, 601}
	for _, corner := range []struct {
		action        string
		right, bottom bool
	}{{"top-left", false, false}, {"top-right", true, false}, {"bottom-left", false, true}, {"bottom-right", true, true}} {
		t.Run(corner.action, func(t *testing.T) {
			a := fakeState(corner.action, Rect{-400, -50, 100, 100})
			b := &fakeHistoryBackend{states: map[string]*fakeWindowState{corner.action: a}, next: []string{corner.action, corner.action, corner.action}, displayList: []Display{{Visible: bounds}}}
			s := newFakeSession(b, false)
			s.subsequentExecutionMode = SubsequentResize
			defer s.Close()
			for i, width := range []float64{400, 534, 267} {
				if err := s.Perform(corner.action); err != nil {
					t.Fatal(err)
				}
				x, y := -501.0, -100.0
				if corner.right {
					x = 300 - width
				}
				if corner.bottom {
					y = 201
				}
				want := Rect{x, y, width, 300}
				if a.frame != want {
					t.Fatalf("step %d got %+v want %+v", i, a.frame, want)
				}
			}
		})
	}
}

func TestSpecifiedUsesConfiguredSizeAndRestores(t *testing.T) {
	a := fakeState("a", Rect{10, 10, 20, 20})
	backend := &fakeHistoryBackend{
		states:      map[string]*fakeWindowState{"a": a},
		next:        []string{"a", "a"},
		displayList: []Display{{Frame: Rect{0, 0, 1920, 1080}, Visible: Rect{0, 25, 1920, 1055}}},
	}
	s := newFakeSession(backend, false)
	s.specifiedWidth, s.specifiedHeight = 1200, 800
	defer s.Close()
	if err := s.Perform("specified"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{360, 153, 1200, 800}); a.frame != want {
		t.Fatalf("configured specified frame = %+v; want %+v", a.frame, want)
	}
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{10, 10, 20, 20}); a.frame != want {
		t.Fatalf("restored frame = %+v; want %+v", a.frame, want)
	}
}

func TestSpecifiedZeroSessionUsesDefaults(t *testing.T) {
	a := fakeState("a", Rect{10, 10, 20, 20})
	backend := &fakeHistoryBackend{
		states:      map[string]*fakeWindowState{"a": a},
		next:        []string{"a"},
		displayList: []Display{{Frame: Rect{0, 0, 1920, 1080}, Visible: Rect{0, 25, 1920, 1055}}},
	}
	s := newFakeSession(backend, false)
	defer s.Close()
	if err := s.Perform("specified"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{120, 28, 1680, 1050}); a.frame != want {
		t.Fatalf("default specified frame = %+v; want %+v", a.frame, want)
	}
}

func TestSpecifiedIsNotCycledByMonitorMode(t *testing.T) {
	a := fakeState("a", Rect{10, 10, 20, 20})
	backend := &fakeHistoryBackend{
		states: map[string]*fakeWindowState{"a": a},
		next:   []string{"a", "a"},
		displayList: []Display{
			{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
			{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
		},
	}
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentCycleMonitor
	s.specifiedWidth, s.specifiedHeight = 500, .5
	defer s.Close()
	for i := 0; i < 2; i++ {
		if err := s.Perform("specified"); err != nil {
			t.Fatal(err)
		}
	}
	if want := (Rect{250, 200, 500, 400}); a.frame != want {
		t.Fatalf("repeated specified frame = %+v; want %+v on the same display", a.frame, want)
	}
}

func TestAlmostMaximizeUsesConfiguredFractionsAndRestores(t *testing.T) {
	a := fakeState("a", Rect{10, 10, 20, 20})
	backend := &fakeHistoryBackend{
		states:      map[string]*fakeWindowState{"a": a},
		next:        []string{"a", "a"},
		displayList: []Display{{Frame: Rect{0, 0, 1920, 1080}, Visible: Rect{0, 25, 1920, 1055}}},
	}
	s := newFakeSession(backend, false)
	s.almostMaximizeWidth, s.almostMaximizeHeight = .5, .6
	defer s.Close()
	if err := s.Perform("almost-maximize"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{480, 236, 960, 633}); a.frame != want {
		t.Fatalf("configured almost-maximize frame = %+v; want %+v", a.frame, want)
	}
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{10, 10, 20, 20}); a.frame != want {
		t.Fatalf("restored frame = %+v; want %+v", a.frame, want)
	}
}

func TestAlmostMaximizeZeroSessionUsesDefaults(t *testing.T) {
	a := fakeState("a", Rect{10, 10, 20, 20})
	backend := &fakeHistoryBackend{
		states:      map[string]*fakeWindowState{"a": a},
		next:        []string{"a"},
		displayList: []Display{{Frame: Rect{0, 0, 1920, 1080}, Visible: Rect{0, 25, 1920, 1055}}},
	}
	s := newFakeSession(backend, false)
	defer s.Close()
	if err := s.Perform("almost-maximize"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{96, 78, 1728, 950}); a.frame != want {
		t.Fatalf("default almost-maximize frame = %+v; want %+v", a.frame, want)
	}
}

func TestAlmostMaximizeConfiguredFractionsFollowCycleMonitor(t *testing.T) {
	a := fakeState("a", Rect{10, 10, 20, 20})
	backend := &fakeHistoryBackend{
		states: map[string]*fakeWindowState{"a": a},
		next:   []string{"a", "a"},
		displayList: []Display{
			{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
			{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
		},
	}
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentCycleMonitor
	s.almostMaximizeWidth, s.almostMaximizeHeight = .5, .5
	defer s.Close()
	if err := s.Perform("almost-maximize"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{250, 200, 500, 400}); a.frame != want {
		t.Fatalf("first almost-maximize frame = %+v; want %+v", a.frame, want)
	}
	if err := s.Perform("almost-maximize"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{1250, 200, 500, 400}); a.frame != want {
		t.Fatalf("cycled almost-maximize frame = %+v; want %+v on the next display", a.frame, want)
	}
}

func TestResizeUsesConfiguredStepsAndRestores(t *testing.T) {
	a := fakeState("a", Rect{500, 300, 600, 400})
	backend := &fakeHistoryBackend{
		states:      map[string]*fakeWindowState{"a": a},
		next:        []string{"a", "a", "a"},
		displayList: []Display{{Frame: Rect{0, 0, 1920, 1080}, Visible: Rect{0, 25, 1920, 1055}}},
	}
	s := newFakeSession(backend, false)
	s.sizeOffset, s.widthStepSize = 50, 10
	defer s.Close()
	if err := s.Perform("larger"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{475, 275, 650, 450}); a.frame != want {
		t.Fatalf("configured larger frame = %+v; want %+v", a.frame, want)
	}
	if err := s.Perform("larger-width"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{470, 275, 660, 450}); a.frame != want {
		t.Fatalf("configured larger-width frame = %+v; want %+v", a.frame, want)
	}
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{500, 300, 600, 400}); a.frame != want {
		t.Fatalf("restored frame = %+v; want %+v", a.frame, want)
	}
}

func TestResizeZeroSessionUsesDefaultSteps(t *testing.T) {
	a := fakeState("a", Rect{500, 300, 600, 400})
	backend := &fakeHistoryBackend{
		states:      map[string]*fakeWindowState{"a": a},
		next:        []string{"a", "a"},
		displayList: []Display{{Frame: Rect{0, 0, 1920, 1080}, Visible: Rect{0, 25, 1920, 1055}}},
	}
	s := newFakeSession(backend, false)
	defer s.Close()
	if err := s.Perform("larger"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{485, 285, 630, 430}); a.frame != want {
		t.Fatalf("default larger frame = %+v; want %+v", a.frame, want)
	}
	if err := s.Perform("smaller-width"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{500, 285, 600, 430}); a.frame != want {
		t.Fatalf("default smaller-width frame = %+v; want %+v", a.frame, want)
	}
}

func TestResizeNonPositiveSizeOffsetUsesDefault(t *testing.T) {
	a := fakeState("a", Rect{500, 300, 600, 400})
	backend := &fakeHistoryBackend{
		states:      map[string]*fakeWindowState{"a": a},
		next:        []string{"a"},
		displayList: []Display{{Frame: Rect{0, 0, 1920, 1080}, Visible: Rect{0, 25, 1920, 1055}}},
	}
	s := newFakeSession(backend, false)
	s.sizeOffset = -5
	defer s.Close()
	if err := s.Perform("larger"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{485, 285, 630, 430}); a.frame != want {
		t.Fatalf("larger with sizeOffset -5 = %+v; want %+v", a.frame, want)
	}
}

func TestResizeConfiguredStepsStayOnDisplayInCycleMonitor(t *testing.T) {
	a := fakeState("a", Rect{300, 200, 400, 300})
	backend := &fakeHistoryBackend{
		states: map[string]*fakeWindowState{"a": a},
		next:   []string{"a", "a"},
		displayList: []Display{
			{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
			{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
		},
	}
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentCycleMonitor
	s.sizeOffset = 50
	defer s.Close()
	if err := s.Perform("larger"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{275, 175, 450, 350}); a.frame != want {
		t.Fatalf("first larger frame = %+v; want %+v", a.frame, want)
	}
	if err := s.Perform("larger"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{250, 150, 500, 400}); a.frame != want {
		t.Fatalf("second larger frame = %+v; want %+v on the first display", a.frame, want)
	}
}

var singleDisplay = []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}}

func TestShrinkUsesConfiguredMinimumFractions(t *testing.T) {
	a := fakeState("a", Rect{300, 200, 400, 300})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: singleDisplay}
	s := newFakeSession(backend, false)
	s.minimumWindowWidth, s.minimumWindowHeight, s.minimumWindowConfigured = .375, .25, true
	defer s.Close()
	if err := s.Perform("smaller"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{300, 200, 400, 300}); a.frame != want {
		t.Fatalf("smaller frame = %+v; want unchanged %+v", a.frame, want)
	}
	if err := s.Perform("smaller-height"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{300, 215, 400, 270}); a.frame != want {
		t.Fatalf("smaller-height frame = %+v; want %+v", a.frame, want)
	}
}

func TestShrinkZeroSessionUsesDefaultMinimum(t *testing.T) {
	a := fakeState("a", Rect{300, 200, 270, 300})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a"}, displayList: singleDisplay}
	s := newFakeSession(backend, false)
	defer s.Close()
	if err := s.Perform("smaller"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{300, 200, 270, 300}); a.frame != want {
		t.Fatalf("smaller frame = %+v; want unchanged %+v", a.frame, want)
	}

	b := fakeState("b", Rect{300, 200, 400, 300})
	backend = &fakeHistoryBackend{states: map[string]*fakeWindowState{"b": b}, next: []string{"b"}, displayList: singleDisplay}
	s = newFakeSession(backend, false)
	defer s.Close()
	if err := s.Perform("smaller"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{315, 215, 370, 270}); b.frame != want {
		t.Fatalf("smaller frame = %+v; want %+v", b.frame, want)
	}
}

func TestShrinkConfiguredZeroMinimumAllowsTinyWindow(t *testing.T) {
	a := fakeState("a", Rect{100, 100, 40, 40})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a"}, displayList: singleDisplay}
	s := newFakeSession(backend, false)
	s.minimumWindowWidth, s.minimumWindowHeight, s.minimumWindowConfigured = 0, 0, true
	defer s.Close()
	if err := s.Perform("smaller"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{115, 115, 10, 10}); a.frame != want {
		t.Fatalf("smaller frame = %+v; want %+v", a.frame, want)
	}
}

func TestShrinkOutOfRangeMinimumUsesDefault(t *testing.T) {
	a := fakeState("a", Rect{300, 200, 400, 300})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a"}, displayList: singleDisplay}
	s := newFakeSession(backend, false)
	s.minimumWindowWidth, s.minimumWindowHeight, s.minimumWindowConfigured = 1.5, -1, true
	defer s.Close()
	if err := s.Perform("smaller"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{315, 215, 370, 270}); a.frame != want {
		t.Fatalf("smaller frame = %+v; want %+v", a.frame, want)
	}

	b := fakeState("b", Rect{300, 200, 270, 300})
	backend = &fakeHistoryBackend{states: map[string]*fakeWindowState{"b": b}, next: []string{"b"}, displayList: singleDisplay}
	s = newFakeSession(backend, false)
	s.minimumWindowWidth, s.minimumWindowHeight, s.minimumWindowConfigured = 1.5, -1, true
	defer s.Close()
	if err := s.Perform("smaller"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{300, 200, 270, 300}); b.frame != want {
		t.Fatalf("smaller frame = %+v; want unchanged %+v", b.frame, want)
	}
}

func TestHalveUsesConfiguredMinimumFractions(t *testing.T) {
	a := fakeState("a", Rect{200, 200, 600, 300})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a"}, displayList: singleDisplay}
	s := newFakeSession(backend, false)
	s.minimumWindowWidth, s.minimumWindowHeight, s.minimumWindowConfigured = .375, .25, true
	defer s.Close()
	if err := s.Perform("halve-width-left"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{200, 200, 600, 300}); a.frame != want {
		t.Fatalf("halve-width-left frame = %+v; want unchanged %+v", a.frame, want)
	}

	b := fakeState("b", Rect{200, 200, 600, 300})
	backend = &fakeHistoryBackend{states: map[string]*fakeWindowState{"b": b}, next: []string{"b"}, displayList: singleDisplay}
	s = newFakeSession(backend, false)
	s.minimumWindowWidth, s.minimumWindowHeight, s.minimumWindowConfigured = .25, .125, true
	defer s.Close()
	if err := s.Perform("halve-height-up"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{200, 200, 600, 150}); b.frame != want {
		t.Fatalf("halve-height-up frame = %+v; want %+v", b.frame, want)
	}
}

func TestHalveConfiguredMinimumFollowsCycleMonitor(t *testing.T) {
	displays := []Display{
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
	}
	run := func(t *testing.T, configure bool) *fakeWindowState {
		a := fakeState("a", Rect{200, 200, 600, 300})
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: displays}
		s := newFakeSession(backend, false)
		s.subsequentExecutionMode = SubsequentCycleMonitor
		if configure {
			s.minimumWindowWidth, s.minimumWindowHeight, s.minimumWindowConfigured = .125, .25, true
		}
		defer s.Close()
		if err := s.Perform("halve-width-left"); err != nil {
			t.Fatal(err)
		}
		if want := (Rect{200, 200, 300, 300}); a.frame != want {
			t.Fatalf("first halve-width-left frame = %+v; want %+v", a.frame, want)
		}
		if err := s.Perform("halve-width-left"); err != nil {
			t.Fatal(err)
		}
		return a
	}
	if a := run(t, true); a.frame != (Rect{1000, 200, 150, 300}) {
		t.Fatalf("configured second halve-width-left frame = %+v; want {1000 200 150 300}", a.frame)
	}
	if a := run(t, false); a.frame != (Rect{200, 200, 300, 300}) {
		t.Fatalf("default second halve-width-left frame = %+v; want unchanged {200 200 300 300}", a.frame)
	}
}

func TestHalveIgnoresConfiguredSteps(t *testing.T) {
	a := fakeState("a", Rect{200, 200, 600, 300})
	backend := &fakeHistoryBackend{
		states:      map[string]*fakeWindowState{"a": a},
		next:        []string{"a"},
		displayList: []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}},
	}
	s := newFakeSession(backend, false)
	s.sizeOffset, s.widthStepSize = 50, 10
	defer s.Close()
	if err := s.Perform("halve-width-left"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{200, 200, 300, 300}); a.frame != want {
		t.Fatalf("halve-width-left frame = %+v; want %+v", a.frame, want)
	}
}

func TestAlmostMaximizeRepeatRestoreWithConfiguredFractions(t *testing.T) {
	a := fakeState("a", Rect{10, 10, 20, 20})
	backend := &fakeHistoryBackend{
		states:      map[string]*fakeWindowState{"a": a},
		next:        []string{"a", "a"},
		displayList: []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}},
	}
	s := newFakeSession(backend, true)
	s.almostMaximizeWidth, s.almostMaximizeHeight = .5, .5
	defer s.Close()
	if err := s.Perform("almost-maximize"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{250, 200, 500, 400}); a.frame != want {
		t.Fatalf("first almost-maximize frame = %+v; want %+v", a.frame, want)
	}
	if err := s.Perform("almost-maximize"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{10, 10, 20, 20}); a.frame != want {
		t.Fatalf("repeated almost-maximize frame = %+v; want restored %+v", a.frame, want)
	}
}

func TestSmallerShrinksMaximizedHeightInListener(t *testing.T) {
	a := fakeState("a", Rect{0, 0, 500, 800})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a"}, displayList: singleDisplay}
	s := newFakeSession(backend, false)
	s.smallerShrinksMaximizedHeight = true
	defer s.Close()
	if err := s.Perform("smaller"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{0, 15, 470, 770}); a.frame != want {
		t.Fatalf("smaller with flag frame = %+v; want %+v", a.frame, want)
	}

	b := fakeState("b", Rect{0, 0, 500, 800})
	backend = &fakeHistoryBackend{states: map[string]*fakeWindowState{"b": b}, next: []string{"b"}, displayList: singleDisplay}
	s = newFakeSession(backend, false)
	defer s.Close()
	if err := s.Perform("smaller"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{0, 0, 470, 800}); b.frame != want {
		t.Fatalf("smaller without flag frame = %+v; want %+v", b.frame, want)
	}
}

func TestResizeCurtainDisabledInListener(t *testing.T) {
	a := fakeState("a", Rect{500, 100, 500, 400})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a"}, displayList: singleDisplay}
	s := newFakeSession(backend, false)
	s.disableResizeCurtain = true
	defer s.Close()
	if err := s.Perform("smaller"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{515, 115, 470, 370}); a.frame != want {
		t.Fatalf("smaller with curtain disabled frame = %+v; want %+v", a.frame, want)
	}

	b := fakeState("b", Rect{500, 100, 500, 400})
	backend = &fakeHistoryBackend{states: map[string]*fakeWindowState{"b": b}, next: []string{"b"}, displayList: singleDisplay}
	s = newFakeSession(backend, false)
	defer s.Close()
	if err := s.Perform("smaller"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{530, 115, 470, 370}); b.frame != want {
		t.Fatalf("smaller zero-config frame = %+v; want %+v", b.frame, want)
	}
}

func TestResizeOnDirectionalMoveInListener(t *testing.T) {
	start := Rect{120, 100, 400, 300}
	noop := func(*actionSession) {}
	// performAll runs the actions on one fresh window with a fresh session and
	// returns the window frame after each action.
	performAll := func(t *testing.T, configure func(*actionSession), displays []Display, actions ...string) []Rect {
		t.Helper()
		a := fakeState("a", start)
		ids := make([]string, len(actions))
		for i := range ids {
			ids[i] = "a"
		}
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: ids, displayList: displays}
		s := newFakeSession(backend, false)
		s.resizeOnDirectionalMove = true
		configure(s)
		defer s.Close()
		var frames []Rect
		for _, action := range actions {
			if err := s.Perform(action); err != nil {
				t.Fatal(err)
			}
			frames = append(frames, a.frame)
		}
		return frames
	}
	expectFrames := func(t *testing.T, name string, got []Rect, want ...Rect) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: got %d frames; want %d", name, len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s: frame %d = %+v; want %+v", name, i, got[i], want[i])
			}
		}
	}

	t.Run("left cycles 1/2 2/3 1/3", func(t *testing.T) {
		got := performAll(t, noop, singleDisplay, "move-left", "move-left", "move-left", "move-left")
		expectFrames(t, "move-left x4", got, Rect{0, 250, 500, 300}, Rect{0, 250, 666, 300}, Rect{0, 250, 333, 300}, Rect{0, 250, 500, 300})
	})
	t.Run("right twice", func(t *testing.T) {
		got := performAll(t, noop, singleDisplay, "move-right", "move-right")
		expectFrames(t, "move-right x2", got, Rect{500, 250, 500, 300}, Rect{334, 250, 666, 300})
	})
	t.Run("up twice", func(t *testing.T) {
		got := performAll(t, noop, singleDisplay, "move-up", "move-up")
		expectFrames(t, "move-up x2", got, Rect{300, 0, 400, 400}, Rect{300, 0, 400, 533})
	})
	t.Run("down twice", func(t *testing.T) {
		got := performAll(t, noop, singleDisplay, "move-down", "move-down")
		expectFrames(t, "move-down x2", got, Rect{300, 400, 400, 400}, Rect{300, 267, 400, 533})
	})
	t.Run("changing action restarts cycle", func(t *testing.T) {
		got := performAll(t, noop, singleDisplay, "move-left", "move-left", "move-right")
		expectFrames(t, "left, left, right", got[2:], Rect{500, 250, 500, 300})
	})
	t.Run("external move restarts cycle", func(t *testing.T) {
		a := fakeState("a", start)
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a"}, displayList: singleDisplay}
		s := newFakeSession(backend, false)
		s.resizeOnDirectionalMove = true
		defer s.Close()
		for i := 0; i < 2; i++ {
			if err := s.Perform("move-left"); err != nil {
				t.Fatal(err)
			}
		}
		if want := (Rect{0, 250, 666, 300}); a.frame != want {
			t.Fatalf("second move-left frame = %+v; want %+v", a.frame, want)
		}
		a.frame = Rect{50, 250, 666, 300}
		if err := s.Perform("move-left"); err != nil {
			t.Fatal(err)
		}
		if want := (Rect{0, 250, 500, 300}); a.frame != want {
			t.Fatalf("move-left after external move frame = %+v; want %+v", a.frame, want)
		}
	})
	t.Run("uncentered", func(t *testing.T) {
		got := performAll(t, func(s *actionSession) { s.uncenteredDirectionalMove = true }, singleDisplay, "move-left")
		expectFrames(t, "uncentered move-left", got, Rect{0, 100, 500, 300})
	})
	t.Run("setting off", func(t *testing.T) {
		a := fakeState("a", start)
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: singleDisplay}
		s := newFakeSession(backend, false)
		defer s.Close()
		for i := 0; i < 2; i++ {
			if err := s.Perform("move-left"); err != nil {
				t.Fatal(err)
			}
			if want := (Rect{0, 250, 400, 300}); a.frame != want {
				t.Fatalf("move-left with setting off frame = %+v; want %+v", a.frame, want)
			}
		}
	})
	t.Run("cycle monitor keeps precedence", func(t *testing.T) {
		twoDisplays := []Display{
			{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
			{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
		}
		got := performAll(t, func(s *actionSession) { s.subsequentExecutionMode = SubsequentCycleMonitor }, twoDisplays, "move-left", "move-left")
		expectFrames(t, "cycle-monitor move-left x2", got, Rect{0, 250, 500, 300}, Rect{1000, 250, 500, 300})
	})
}

func TestCenterHalfCyclesInListener(t *testing.T) {
	start := Rect{120, 100, 400, 300}
	noop := func(*actionSession) {}
	// performAll runs the actions on one fresh window with a fresh session and
	// returns the window frame after each action.
	performAll := func(t *testing.T, configure func(*actionSession), displays []Display, actions ...string) []Rect {
		t.Helper()
		a := fakeState("a", start)
		ids := make([]string, len(actions))
		for i := range ids {
			ids[i] = "a"
		}
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: ids, displayList: displays}
		s := newFakeSession(backend, false)
		s.centerHalfCycles = true
		configure(s)
		defer s.Close()
		var frames []Rect
		for _, action := range actions {
			if err := s.Perform(action); err != nil {
				t.Fatal(err)
			}
			frames = append(frames, a.frame)
		}
		return frames
	}
	expectFrames := func(t *testing.T, name string, got []Rect, want ...Rect) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: got %d frames; want %d", name, len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("%s: frame %d = %+v; want %+v", name, i, got[i], want[i])
			}
		}
	}

	t.Run("cycles 1/2 2/3 1/3", func(t *testing.T) {
		got := performAll(t, noop, singleDisplay, "center-half", "center-half", "center-half", "center-half")
		expectFrames(t, "center-half x4", got, Rect{250, 0, 500, 800}, Rect{167, 0, 667, 800}, Rect{334, 0, 333, 800}, Rect{250, 0, 500, 800})
	})
	t.Run("portrait display cycles height", func(t *testing.T) {
		portrait := []Display{{Frame: Rect{0, 0, 800, 1000}, Visible: Rect{0, 0, 800, 1000}}}
		got := performAll(t, noop, portrait, "center-half", "center-half", "center-half")
		expectFrames(t, "portrait center-half x3", got, Rect{0, 250, 800, 500}, Rect{0, 167, 800, 667}, Rect{0, 334, 800, 333})
	})
	t.Run("changing action restarts cycle", func(t *testing.T) {
		got := performAll(t, noop, singleDisplay, "center-half", "center-half", "left-half", "center-half")
		expectFrames(t, "center-half, center-half, left-half, center-half", got[2:], Rect{0, 0, 500, 800}, Rect{250, 0, 500, 800})
	})
	t.Run("external move restarts cycle", func(t *testing.T) {
		a := fakeState("a", start)
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a"}, displayList: singleDisplay}
		s := newFakeSession(backend, false)
		s.centerHalfCycles = true
		defer s.Close()
		for i := 0; i < 2; i++ {
			if err := s.Perform("center-half"); err != nil {
				t.Fatal(err)
			}
		}
		if want := (Rect{167, 0, 667, 800}); a.frame != want {
			t.Fatalf("second center-half frame = %+v; want %+v", a.frame, want)
		}
		a.frame = Rect{200, 0, 667, 800}
		if err := s.Perform("center-half"); err != nil {
			t.Fatal(err)
		}
		if want := (Rect{250, 0, 500, 800}); a.frame != want {
			t.Fatalf("center-half after external move frame = %+v; want %+v", a.frame, want)
		}
	})
	t.Run("setting off", func(t *testing.T) {
		a := fakeState("a", start)
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a"}, displayList: singleDisplay}
		s := newFakeSession(backend, false)
		defer s.Close()
		for i := 0; i < 2; i++ {
			if err := s.Perform("center-half"); err != nil {
				t.Fatal(err)
			}
			if want := (Rect{250, 0, 500, 800}); a.frame != want {
				t.Fatalf("center-half with setting off frame = %+v; want %+v", a.frame, want)
			}
		}
	})
	t.Run("cycles in every repeat mode on one display", func(t *testing.T) {
		modes := []SubsequentExecutionMode{SubsequentNone, SubsequentResize, SubsequentSwitchSides, SubsequentCycleMonitor, SubsequentResizeAndCycleQuadrants, SubsequentAcrossMonitor, SubsequentAcrossAndResize}
		for _, mode := range modes {
			got := performAll(t, func(s *actionSession) { s.subsequentExecutionMode = mode }, singleDisplay, "center-half", "center-half")
			expectFrames(t, "center-half x2 in mode "+string(mode), got, Rect{250, 0, 500, 800}, Rect{167, 0, 667, 800})
		}
	})
	t.Run("cycle monitor keeps precedence", func(t *testing.T) {
		twoDisplays := []Display{
			{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
			{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
		}
		got := performAll(t, func(s *actionSession) { s.subsequentExecutionMode = SubsequentCycleMonitor }, twoDisplays, "center-half", "center-half")
		expectFrames(t, "cycle-monitor center-half x2", got, Rect{250, 0, 500, 800}, Rect{1250, 0, 500, 800})
	})
}

func TestCenterHalfCycleRestartsAfterDisplayTransfer(t *testing.T) {
	a := fakeState("a", Rect{120, 100, 400, 300})
	primary := Display{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}
	external := Display{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}}
	backend := &fakeHistoryBackend{
		states:      map[string]*fakeWindowState{"a": a},
		next:        []string{"a", "a", "a", "a", "a"},
		displayList: []Display{primary},
	}
	s := newFakeSession(backend, false)
	s.centerHalfCycles = true
	s.subsequentExecutionMode = SubsequentCycleMonitor
	defer s.Close()

	press := func(want Rect) {
		t.Helper()
		if err := s.Perform("center-half"); err != nil {
			t.Fatal(err)
		}
		if a.frame != want {
			t.Fatalf("center-half frame = %+v, want %+v", a.frame, want)
		}
	}
	half := Rect{250, 0, 500, 800}
	twoThirds := Rect{167, 0, 667, 800}
	press(half)
	press(twoThirds)

	backend.displayList = []Display{primary, external}
	press(Rect{1250, 0, 500, 800})
	press(half)

	backend.displayList = []Display{primary}
	press(twoThirds)
}

func TestCenteredDirectionalMoveDisabledInListener(t *testing.T) {
	a := fakeState("a", Rect{120, 100, 400, 300})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a"}, displayList: singleDisplay}
	s := newFakeSession(backend, false)
	s.uncenteredDirectionalMove = true
	defer s.Close()
	if err := s.Perform("move-left"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{0, 100, 400, 300}); a.frame != want {
		t.Fatalf("move-left with centering disabled frame = %+v; want %+v", a.frame, want)
	}

	b := fakeState("b", Rect{120, 100, 400, 300})
	backend = &fakeHistoryBackend{states: map[string]*fakeWindowState{"b": b}, next: []string{"b"}, displayList: singleDisplay}
	s = newFakeSession(backend, false)
	defer s.Close()
	if err := s.Perform("move-left"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{0, 250, 400, 300}); b.frame != want {
		t.Fatalf("move-left zero-config frame = %+v; want %+v", b.frame, want)
	}

	c := fakeState("c", Rect{120, 100, 400, 300})
	backend = &fakeHistoryBackend{states: map[string]*fakeWindowState{"c": c}, next: []string{"c"}, displayList: singleDisplay}
	s = newFakeSession(backend, false)
	s.uncenteredDirectionalMove = true
	defer s.Close()
	if err := s.Perform("move-down"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{120, 500, 400, 300}); c.frame != want {
		t.Fatalf("move-down with centering disabled frame = %+v; want %+v", c.frame, want)
	}
}

func TestConfiguredOrderingRoutesOneShotAndCycleMonitor(t *testing.T) {
	a := Display{Frame: Rect{X: 0, Y: 100, Width: 100, Height: 100}, Visible: Rect{X: 0, Y: 100, Width: 100, Height: 100}}
	b := Display{Frame: Rect{X: 40, Y: 100, Width: 400, Height: 100}, Visible: Rect{X: 40, Y: 100, Width: 400, Height: 100}}
	c := Display{Frame: Rect{X: 150, Y: 0, Width: 80, Height: 80}, Visible: Rect{X: 150, Y: 0, Width: 80, Height: 80}}
	displays := []Display{a, b, c}
	window := Rect{X: 10, Y: 110, Width: 20, Height: 20}

	settings := DefaultSettings()
	settings.ScreensOrderedByX = screenOrderingMidX
	oneShot, err := newActionSession(settings).staticPlacement(window, displays, 0, "next-display")
	if err != nil {
		t.Fatal(err)
	}
	if want := transferRect(window, a.Visible, c.Visible, 4); oneShot != want {
		t.Fatalf("configured one-shot next-display = %+v, want %+v", oneShot, want)
	}

	settings.SubsequentExecutionMode = SubsequentCycleMonitor
	state := fakeState("display-order", window)
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"display-order": state}, next: []string{"display-order", "display-order"}, displayList: displays}
	session := newActionSession(settings)
	session.open, session.displays = backend.open, backend.displays
	defer session.Close()
	if err := session.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if err := session.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{X: 150, Y: 0, Width: 40, Height: 80}); state.frame != want {
		t.Fatalf("configured cycle-monitor destination = %+v, want %+v", state.frame, want)
	}

	settings.SubsequentExecutionMode = SubsequentAcrossMonitor
	state = fakeState("across-order", window)
	backend = &fakeHistoryBackend{states: map[string]*fakeWindowState{"across-order": state}, next: []string{"across-order", "across-order"}, displayList: displays}
	session = newActionSession(settings)
	session.open, session.displays = backend.open, backend.displays
	defer session.Close()
	if err := session.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if err := session.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if want := (Rect{X: 240, Y: 100, Width: 200, Height: 100}); state.frame != want {
		t.Fatalf("configured across-monitor destination = %+v, want %+v", state.frame, want)
	}
}

func TestDisabledAppsSkipBeforeListenerHistoryOrPlacement(t *testing.T) {
	state := fakeState("editor", Rect{10, 20, 300, 200})
	state.bundleID, state.bundleAvailable = "com.example.editor", true
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"editor": state}, next: []string{"editor"}, displayList: singleDisplay}
	session := newActionSession(DefaultSettings())
	session.open, session.displays = backend.open, backend.displays
	session.disabledApps = []string{"com.example.editor"}
	err := session.Perform("left-half")
	if err == nil || !strings.Contains(err.Error(), "com.example.editor") {
		t.Fatalf("expected exclusion error, got %v", err)
	}
	if len(session.states) != 0 || state.sameCalls != 0 || state.applyCalls != 0 || backend.displayCalls != 0 {
		t.Fatalf("excluded action had side effects: states=%d same=%d apply=%d displays=%d", len(session.states), state.sameCalls, state.applyCalls, backend.displayCalls)
	}
	if state.closed != 1 {
		t.Fatalf("excluded focused handle closed %d times, want 1", state.closed)
	}
}

func TestDisabledAppsMissingMetadataFailsClosedOnlyWhenConfigured(t *testing.T) {
	state := fakeState("unknown", Rect{10, 20, 300, 200})
	window := &fakeWindow{state: state, snapshot: state.frame}
	if err := checkApplicationAllowed(window, nil); err != nil {
		t.Fatalf("empty exclusions require no metadata: %v", err)
	}
	err := checkApplicationAllowed(window, []string{"com.example.blocked"})
	if err == nil || !strings.Contains(err.Error(), "bundle identifier is unavailable") {
		t.Fatalf("expected fail-closed metadata error, got %v", err)
	}
}

func TestDisabledAppsAllowsNonmatchingBundleID(t *testing.T) {
	state := fakeState("editor", Rect{10, 20, 300, 200})
	state.bundleID, state.bundleAvailable = "com.example.editor", true
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"editor": state}, next: []string{"editor"}, displayList: singleDisplay}
	session := newActionSession(DefaultSettings())
	session.open, session.displays = backend.open, backend.displays
	session.disabledApps = []string{"com.example.other"}
	if err := session.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if state.applyCalls != 1 || len(session.states) != 1 {
		t.Fatalf("nonexcluded action: apply=%d history=%d", state.applyCalls, len(session.states))
	}
}

func TestOneShotDisabledAppsSkipsBeforeDisplayQueryOrApply(t *testing.T) {
	state := fakeState("editor", Rect{10, 20, 300, 200})
	state.bundleID, state.bundleAvailable = "com.example.editor", true
	window := &fakeWindow{state: state, snapshot: state.frame}
	displayCalls := 0
	settings := DefaultSettings()
	settings.DisabledApps = []string{"com.example.editor"}
	err := performOneShotAction("left-half", settings, func() (historyWindow, error) { return window, nil }, func() ([]Display, int, error) {
		displayCalls++
		return singleDisplay, 0, nil
	})
	if err == nil || !strings.Contains(err.Error(), "com.example.editor") {
		t.Fatalf("expected exclusion error, got %v", err)
	}
	if displayCalls != 0 || state.applyCalls != 0 || state.closed != 1 {
		t.Fatalf("excluded one-shot side effects: displays=%d apply=%d closed=%d", displayCalls, state.applyCalls, state.closed)
	}
}

func TestDisabledAppsShortcutLeavesExistingHistoryUnchanged(t *testing.T) {
	original := Rect{10, 20, 300, 200}
	state := fakeState("editor", original)
	state.bundleID, state.bundleAvailable = "com.example.editor", true
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"editor": state}, next: []string{"editor", "editor", "editor"}, displayList: singleDisplay}
	session := newActionSession(DefaultSettings())
	session.open, session.displays = backend.open, backend.displays
	defer session.Close()
	if err := session.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	before := *session.states[0]
	displays, applies, compares := backend.displayCalls, state.applyCalls, state.sameCalls
	session.disabledApps = []string{"com.example.editor"}
	shortcut := Shortcut{Key: "A", Modifiers: []string{"Command"}, Actions: []string{"right-half", "maximize"}}
	if err := session.PerformShortcut(shortcut); err == nil {
		t.Fatal("excluded shortcut succeeded")
	}
	if *session.states[0] != before || backend.displayCalls != displays || state.applyCalls != applies || state.sameCalls != compares {
		t.Fatal("excluded shortcut changed history or queried displays")
	}
	session.disabledApps = nil
	if err := session.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if state.frame != original {
		t.Fatalf("restore after re-enabling = %+v; want %+v", state.frame, original)
	}
}

func TestUpdateSettingsPreservesSessionHistory(t *testing.T) {
	oldSettings := DefaultSettings()
	session := newActionSession(oldSettings)
	state := &historyState{restoreFrame: Rect{X: 1, Y: 2, Width: 3, Height: 4}, halfCycleIndex: 2}
	session.states = []*historyState{state}
	var routedActions []string
	var routedPolicies [][]string
	session.activeAppArrangement = func(action string, disabledApps []string, _ float64, _ screenEdgeGaps) error {
		routedActions = append(routedActions, action)
		routedPolicies = append(routedPolicies, append([]string(nil), disabledApps...))
		return nil
	}
	open := func() (historyWindow, error) { return nil, nil }
	displays := func() ([]Display, int, error) { return nil, 0, nil }
	session.open, session.displays = open, displays
	newSettings := oldSettings
	newSettings.SpecifiedWidth = 2400
	newSettings.SubsequentExecutionMode = SubsequentAcrossMonitor
	newSettings.DisabledApps = []string{"com.example.editor"}
	session.UpdateSettings(newSettings)
	if session.specifiedWidth != 2400 || session.subsequentExecutionMode != SubsequentAcrossMonitor {
		t.Fatalf("settings not updated: %+v", session)
	}
	if len(session.disabledApps) != 1 || session.disabledApps[0] != "com.example.editor" {
		t.Fatalf("exclusion policy not updated: %v", session.disabledApps)
	}
	for _, action := range []string{"tile-active-app", "cascade-active-app"} {
		if err := session.Perform(action); err != nil {
			t.Fatalf("%s callback after reload err=%v", action, err)
		}
	}
	if !reflect.DeepEqual(routedActions, []string{"tile-active-app", "cascade-active-app"}) || len(routedPolicies) != 2 {
		t.Fatalf("batch callback routes=%v policies=%v", routedActions, routedPolicies)
	}
	for _, policy := range routedPolicies {
		if !reflect.DeepEqual(policy, []string{"com.example.editor"}) {
			t.Fatalf("batch callback policy after reload=%v", policy)
		}
	}
	if len(session.states) != 1 || session.states[0] != state || state.restoreFrame.Width != 3 || state.halfCycleIndex != 2 {
		t.Fatalf("history lost during update: %+v", session.states)
	}
	if _, err := session.open(); err != nil {
		t.Fatalf("open provider was not preserved: %v", err)
	}
	if _, _, err := session.displays(); err != nil {
		t.Fatalf("display provider was not preserved: %v", err)
	}
}

func TestTileActiveAppUsesFocusedDisplayAndPreservesAXOrder(t *testing.T) {
	bounds := Rect{X: -100, Y: -40, Width: 101, Height: 41}
	firstState := fakeState("ax-first", Rect{X: -80, Y: -30, Width: 10, Height: 10})
	secondState := fakeState("ax-second", Rect{X: -60, Y: -20, Width: 10, Height: 10})
	otherDisplayState := fakeState("other-display", Rect{X: 100, Y: -20, Width: 10, Height: 10})
	first := &fakeWindow{state: firstState, snapshot: firstState.frame}
	second := &fakeWindow{state: secondState, snapshot: secondState.frame}
	other := &fakeWindow{state: otherDisplayState, snapshot: otherDisplayState.frame}
	focusState := fakeState("focus", Rect{X: -90, Y: -30, Width: 20, Height: 20})
	focusState.bundleID, focusState.bundleAvailable = "com.example.editor", true
	focus := &fakeWindow{state: focusState, snapshot: focusState.frame, applicationWindows: []historyWindow{first, other, second}}
	displays := []Display{
		{Frame: Rect{X: -100, Y: -50, Width: 100, Height: 50}, Visible: bounds},
		{Frame: Rect{X: 0, Y: -50, Width: 100, Height: 50}, Visible: Rect{X: 0, Y: -40, Width: 100, Height: 40}},
	}
	settings := DefaultSettings()
	err := performTileActiveApp(settings.DisabledApps, screenEdgeGaps{}, func() (historyWindow, error) { return focus, nil }, func() ([]Display, int, error) { return displays, 0, nil }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if firstState.applied[0] != (Rect{X: -100, Y: -40, Width: 50.5, Height: 41}) {
		t.Errorf("first AX window target = %+v", firstState.applied)
	}
	if secondState.applied[0] != (Rect{X: -49.5, Y: -40, Width: 50.5, Height: 41}) {
		t.Errorf("second AX window target = %+v", secondState.applied)
	}
	if otherDisplayState.applyCalls != 0 || otherDisplayState.closed != 1 {
		t.Errorf("other-display window apply=%d close=%d", otherDisplayState.applyCalls, otherDisplayState.closed)
	}
	if firstState.closed != 1 || secondState.closed != 1 || focusState.closed != 1 {
		t.Errorf("handle cleanup focus=%d first=%d second=%d", focusState.closed, firstState.closed, secondState.closed)
	}
}

func TestTileActiveAppExclusionStopsBeforeDisplayAndEnumeration(t *testing.T) {
	state := fakeState("focus", Rect{X: 10, Y: 10, Width: 20, Height: 20})
	state.bundleID, state.bundleAvailable = "com.example.blocked", true
	focus := &fakeWindow{state: state, snapshot: state.frame}
	settings := DefaultSettings()
	settings.DisabledApps = []string{"com.example.blocked"}
	displayCalls := 0
	err := performTileActiveApp(settings.DisabledApps, screenEdgeGaps{}, func() (historyWindow, error) { return focus, nil }, func() ([]Display, int, error) {
		displayCalls++
		return singleDisplay, 0, nil
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "com.example.blocked") {
		t.Fatalf("expected exclusion error, got %v", err)
	}
	if displayCalls != 0 || focus.enumerationCalls != 0 || state.closed != 1 {
		t.Fatalf("excluded tile side effects displays=%d enumerate=%d closed=%d", displayCalls, focus.enumerationCalls, state.closed)
	}
}

func TestTileActiveAppContinuesAfterDisappearingWindowAndClosesAllHandles(t *testing.T) {
	states := []*fakeWindowState{
		fakeState("first", Rect{10, 10, 10, 10}),
		fakeState("disappeared", Rect{20, 10, 10, 10}),
		fakeState("third", Rect{30, 10, 10, 10}),
	}
	states[1].applyErr = errors.New("window disappeared")
	windows := make([]historyWindow, len(states))
	for i, state := range states {
		windows[i] = &fakeWindow{state: state, snapshot: state.frame}
	}
	displays := []Display{{Frame: Rect{Width: 90, Height: 60}, Visible: Rect{Width: 90, Height: 60}}}
	err := tileApplicationWindows(windows, displays, 0, 0, displays[0].Visible, nil)
	if err == nil || !strings.Contains(err.Error(), "window 2") || !strings.Contains(err.Error(), "disappeared") {
		t.Fatalf("expected partial placement error, got %v", err)
	}
	for i, state := range states {
		if state.closed != 1 {
			t.Errorf("window %d closed %d times", i, state.closed)
		}
	}
	if states[0].applyCalls != 1 || states[1].applyCalls != 1 || states[2].applyCalls != 1 {
		t.Errorf("batch stopped early: applies=%d/%d/%d", states[0].applyCalls, states[1].applyCalls, states[2].applyCalls)
	}
	if states[2].applied[0] != (Rect{X: 0, Y: 30, Width: 45, Height: 30}) {
		t.Errorf("third target after partial failure = %+v", states[2].applied)
	}
}

func TestTileMixedResultsUpdateOnlySuccessfulTrackedHistory(t *testing.T) {
	a := fakeState("a", Rect{10, 10, 20, 20})
	b := fakeState("b", Rect{40, 10, 20, 20})
	b.applyErr = errors.New("write failed")
	wa := &fakeWindow{state: a, snapshot: a.frame}
	wb := &fakeWindow{state: b, snapshot: b.frame}
	s := newActionSession(DefaultSettings())
	s.states = []*historyState{
		{window: &fakeWindow{state: a}, restoreFrame: Rect{1, 2, 3, 4}, lastAction: "maximize", lastFrame: a.frame, preMaxValid: true},
		{window: &fakeWindow{state: b}, restoreFrame: Rect{5, 6, 7, 8}, lastAction: "left-half", lastFrame: b.frame},
	}
	beforeFailure := *s.states[1]
	ds := []Display{{Frame: Rect{Width: 100, Height: 100}, Visible: Rect{Width: 100, Height: 100}}}
	err := tileApplicationWindows([]historyWindow{wa, wb}, ds, 0, 0, ds[0].Visible, s.recordBatchPlacement)
	if err == nil {
		t.Fatal("expected partial failure")
	}
	if s.states[0].lastAction != "" || s.states[0].preMaxValid || s.states[0].lastFrame != a.frame || s.states[0].restoreFrame != (Rect{1, 2, 3, 4}) {
		t.Fatalf("successful history = %+v", s.states[0])
	}
	if *s.states[1] != beforeFailure {
		t.Fatalf("failed write changed history: %+v", s.states[1])
	}
}

func TestTileActiveAppActionLeavesListenerHistoryAvailable(t *testing.T) {
	state := fakeState("focused", Rect{10, 10, 20, 20})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"focused": state}, next: []string{"focused", "focused"}, displayList: singleDisplay}
	session := newFakeSession(backend, false)
	called := 0
	session.activeAppArrangement = func(_ string, _ []string, _ float64, _ screenEdgeGaps) error {
		called++
		state.frame = Rect{X: 40, Y: 50, Width: 30, Height: 40}
		return nil
	}
	if err := session.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if len(session.states) != 1 {
		t.Fatalf("initial history states=%d", len(session.states))
	}
	if err := session.Perform("tile-active-app"); err != nil {
		t.Fatal(err)
	}
	if called != 1 || len(session.states) != 1 {
		t.Fatalf("tile call=%d history states=%d", called, len(session.states))
	}
	if err := session.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if state.frame != (Rect{10, 10, 20, 20}) {
		t.Fatalf("restore after tile = %+v", state.frame)
	}
}

func TestTileActiveAppShortcutDispatchesBatch(t *testing.T) {
	s := newActionSession(DefaultSettings())
	calls := 0
	s.activeAppArrangement = func(_ string, _ []string, _ float64, _ screenEdgeGaps) error { calls++; return nil }
	if err := s.PerformShortcut(Shortcut{Key: "A", Modifiers: []string{"Command"}, Action: "tile-active-app"}); err != nil || calls != 1 {
		t.Fatalf("shortcut: calls=%d err=%v", calls, err)
	}
	if _, err := Placement(Rect{Width: 10, Height: 10}, singleDisplay, 0, "tile-active-app"); err == nil {
		t.Fatal("single-window placement accepted a multi-window action")
	}
}

func TestTileActiveAppCleansPartialEnumerationOnError(t *testing.T) {
	childState := fakeState("child", Rect{10, 10, 10, 10})
	child := &fakeWindow{state: childState, snapshot: childState.frame}
	focusState := fakeState("focus", Rect{10, 10, 20, 20})
	focusState.bundleID, focusState.bundleAvailable = "com.example.editor", true
	focus := &fakeWindow{state: focusState, snapshot: focusState.frame, applicationWindows: []historyWindow{child}, enumerationErr: errors.New("application stopped responding")}
	displayCalls := 0
	err := performTileActiveApp(DefaultSettings().DisabledApps, screenEdgeGaps{}, func() (historyWindow, error) { return focus, nil }, func() ([]Display, int, error) {
		displayCalls++
		return singleDisplay, 0, nil
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "stopped responding") {
		t.Fatalf("expected enumeration error, got %v", err)
	}
	if focusState.closed != 1 || childState.closed != 1 || displayCalls != 1 {
		t.Fatalf("partial enumeration cleanup focus=%d child=%d displays=%d", focusState.closed, childState.closed, displayCalls)
	}
}

func TestCascadeActiveAppPreservesAXOrderPolicyAndTracksOnlySuccessfulWrites(t *testing.T) {
	bounds := Rect{X: -300, Y: -100, Width: 300, Height: 200}
	states := []*fakeWindowState{
		fakeState("first", Rect{X: -100, Y: 50, Width: 120, Height: 100}),
		fakeState("second", Rect{X: -250, Y: -80, Width: 30, Height: 30}),
		fakeState("third", Rect{X: -200, Y: -80, Width: 30, Height: 30}),
	}
	states[2].applyErr = errors.New("window disappeared")
	windows := make([]historyWindow, len(states))
	for i, state := range states {
		windows[i] = &fakeWindow{state: state, snapshot: state.frame}
	}
	tracked := []*historyState{
		{window: &fakeWindow{state: states[0]}, restoreFrame: Rect{1, 2, 3, 4}, lastAction: "maximize", lastFrame: states[0].frame, preMaxValid: true},
		{window: &fakeWindow{state: states[1]}, restoreFrame: Rect{5, 6, 7, 8}, lastAction: "left-half", lastFrame: states[1].frame},
		{window: &fakeWindow{state: states[2]}, restoreFrame: Rect{9, 10, 11, 12}, lastAction: "right-half", lastFrame: states[2].frame},
	}
	session := newActionSession(DefaultSettings())
	session.states = tracked
	err := arrangeApplicationWindows("cascade-active-app", windows, []Display{{Frame: bounds, Visible: bounds}}, 0, 0, bounds, 30, session.recordBatchPlacement)
	if err == nil || !strings.Contains(err.Error(), "window 2") || !strings.Contains(err.Error(), "disappeared") {
		t.Fatalf("expected second cascade write failure, got %v", err)
	}
	// The first AX window is placed last. The middle entry fails, while the
	// final planned entry still runs; all targets use first AX window's size.
	if states[1].applied[0] != (Rect{X: -120, Y: -60, Width: 120, Height: 100}) || len(states[2].applied) != 1 || states[0].applied[0] != (Rect{X: -180, Y: 0, Width: 120, Height: 100}) {
		t.Fatalf("cascade targets first=%+v second=%+v third=%+v", states[0].applied, states[1].applied, states[2].applied)
	}
	for i, state := range states {
		if state.closed != 1 {
			t.Errorf("window %d closed %d times", i, state.closed)
		}
	}
	if tracked[1].restoreFrame != (Rect{5, 6, 7, 8}) || tracked[1].lastAction != "" || tracked[1].lastFrame != states[1].frame {
		t.Errorf("successful cascade history did not preserve restore or reset repeat: %+v", tracked[1])
	}
	if tracked[0].restoreFrame != (Rect{1, 2, 3, 4}) || tracked[0].lastAction != "" || tracked[2].lastAction != "right-half" {
		t.Errorf("history update on successful and failed targets: first=%+v third=%+v", tracked[0], tracked[2])
	}
	original := tracked[0].restoreFrame
	session.open = func() (historyWindow, error) { return &fakeWindow{state: states[0], snapshot: states[0].frame}, nil }
	session.displays = func() ([]Display, int, error) { return []Display{{Frame: bounds, Visible: bounds}}, 0, nil }
	if err := session.Perform("restore"); err != nil || states[0].frame != original {
		t.Fatalf("restore after cascade frame=%+v err=%v want=%+v", states[0].frame, err, original)
	}
}

func TestCascadeActiveAppUsesFocusedIdentityAndIsCatalogueAction(t *testing.T) {
	var gotAction string
	s := newActionSession(DefaultSettings())
	s.activeAppArrangement = func(action string, _ []string, _ float64, _ screenEdgeGaps) error { gotAction = action; return nil }
	if err := s.Perform("cascade-active-app"); err != nil || gotAction != "cascade-active-app" {
		t.Fatalf("dispatch action=%q err=%v", gotAction, err)
	}
	if !IsAction("cascade-active-app") {
		t.Fatal("cascade-active-app is missing from action catalogue")
	}
	if _, err := Placement(Rect{Width: 10, Height: 10}, singleDisplay, 0, "cascade-active-app"); err == nil {
		t.Fatal("single-window placement accepted multi-window cascade")
	}
}

func TestCascadeActiveAppExclusionBeforeEnumeration(t *testing.T) {
	state := fakeState("blocked", Rect{10, 10, 20, 20})
	state.bundleID, state.bundleAvailable = "com.example.blocked", true
	focus := &fakeWindow{state: state, snapshot: state.frame}
	displayCalls := 0
	err := performActiveAppMultiWindow("cascade-active-app", []string{"com.example.blocked"}, 30, screenEdgeGaps{}, func() (historyWindow, error) { return focus, nil }, func() ([]Display, int, error) {
		displayCalls++
		return singleDisplay, 0, nil
	}, nil)
	if err == nil || focus.enumerationCalls != 0 || displayCalls != 0 || state.closed != 1 {
		t.Fatalf("err=%v enumerations=%d displays=%d closes=%d", err, focus.enumerationCalls, displayCalls, state.closed)
	}
}

// cascadeTestWindows returns three windows in native AX order, all on one
// generous display. The first window sits in the top-left quadrant, so the
// planner places targets at increasing offsets from the origin.
func cascadeTestWindows() ([]*fakeWindowState, []historyWindow) {
	frames := []Rect{{100, 100, 200, 200}, {400, 300, 150, 120}, {600, 500, 100, 100}}
	states := make([]*fakeWindowState, len(frames))
	windows := make([]historyWindow, len(frames))
	for i, frame := range frames {
		states[i] = fakeState("cascade", frame)
		windows[i] = &fakeWindow{state: states[i], snapshot: frame}
	}
	return states, windows
}

// assertCascadeOffset checks the rotated targets: the second AX window takes
// the origin, the third the first step, and the first AX window the last step.
func assertCascadeOffset(t *testing.T, states []*fakeWindowState, delta float64) {
	t.Helper()
	want := []Rect{{0, 0, 200, 200}, {delta, delta, 200, 200}, {2 * delta, 2 * delta, 200, 200}}
	got := []Rect{}
	if len(states[1].applied) == 1 {
		got = append(got, states[1].applied[0])
	}
	if len(states[2].applied) == 1 {
		got = append(got, states[2].applied[0])
	}
	if len(states[0].applied) == 1 {
		got = append(got, states[0].applied[0])
	}
	if len(got) != 3 {
		t.Fatalf("cascade applied %d targets; want 3", len(got))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("cascade target %d = %+v; want %+v (delta %v)", i, got[i], want[i], delta)
		}
	}
}

func TestCascadeActiveAppDeltaOffsets(t *testing.T) {
	bounds := Rect{0, 0, 1000, 1000}
	displays := []Display{{Frame: bounds, Visible: bounds}}
	for _, tc := range []struct {
		name  string
		delta float64
	}{
		{"configured 50", cascadeDelta(50)},
		{"default 30 from zero", cascadeDelta(0)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			states, windows := cascadeTestWindows()
			if err := arrangeApplicationWindows("cascade-active-app", windows, displays, 0, 0, bounds, tc.delta, nil); err != nil {
				t.Fatal(err)
			}
			assertCascadeOffset(t, states, tc.delta)
		})
	}
}

func TestCascadeActiveAppConfiguredDeltaReachesPlanner(t *testing.T) {
	bounds := Rect{0, 0, 1000, 1000}
	displays := []Display{{Frame: bounds, Visible: bounds}}
	states, windows := cascadeTestWindows()
	focus := &fakeWindow{state: states[0], snapshot: states[0].frame, applicationWindows: windows}
	err := performActiveAppMultiWindow("cascade-active-app", nil, cascadeDelta(50), screenEdgeGaps{}, func() (historyWindow, error) { return focus, nil }, func() ([]Display, int, error) {
		return displays, 0, nil
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertCascadeOffset(t, states, 50)

	// The listener path forwards the session's delta; a reload must replace it.
	settings := DefaultSettings()
	settings.CascadeAllDeltaSize = 50
	session := newActionSession(settings)
	var gotDelta float64
	session.activeAppArrangement = func(_ string, _ []string, delta float64, _ screenEdgeGaps) error { gotDelta = delta; return nil }
	if err := session.Perform("cascade-active-app"); err != nil || gotDelta != 50 {
		t.Fatalf("configured delta = %v, err=%v; want 50", gotDelta, err)
	}
	session.UpdateSettings(DefaultSettings())
	if err := session.Perform("cascade-active-app"); err != nil || gotDelta != 30 {
		t.Fatalf("reloaded delta = %v, err=%v; want 30", gotDelta, err)
	}
}
