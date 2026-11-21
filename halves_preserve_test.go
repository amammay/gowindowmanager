package main

import (
	"errors"
	"testing"
)

var (
	hpVisible    = Rect{10, 20, 1200, 900}
	hpLeftHalf   = Rect{10, 20, 600, 900}
	hpRightHalf  = Rect{610, 20, 600, 900}
	hpTopHalf    = Rect{10, 20, 1200, 450}
	hpBottomHalf = Rect{10, 470, 1200, 450}
	hpTopLeft    = Rect{10, 20, 600, 450}
	hpTopRight   = Rect{610, 20, 600, 450}
	hpBottomLeft = Rect{10, 470, 600, 450}
	hpBottomRt   = Rect{610, 470, 600, 450}
	hpFloating   = Rect{300, 100, 700, 500}
)

func TestHalvesPreserveOtherAxisRect(t *testing.T) {
	for _, tc := range []struct {
		name       string
		action     string
		window     Rect
		resizes    bool
		want       Rect
		wantAction string
	}{
		{"top keeps left column", "top-half", hpLeftHalf, true, hpTopLeft, "top-left"},
		{"left keeps top row", "left-half", hpTopHalf, true, hpTopLeft, "top-left"},
		{"bottom keeps right column", "bottom-half", hpRightHalf, true, hpBottomRt, "bottom-right"},
		{"right keeps bottom row", "right-half", hpBottomHalf, true, hpBottomRt, "bottom-right"},
		{"top keeps right column", "top-half", hpRightHalf, true, hpTopRight, "top-right"},
		{"bottom keeps left column", "bottom-half", hpLeftHalf, true, hpBottomLeft, "bottom-left"},
		{"bottom expands top-left", "bottom-half", hpTopLeft, true, hpLeftHalf, "left-half"},
		{"top expands bottom-left", "top-half", hpBottomLeft, true, hpLeftHalf, "left-half"},
		{"right expands top-left", "right-half", hpTopLeft, true, hpTopHalf, "top-half"},
		{"left expands bottom-right", "left-half", hpBottomRt, true, hpBottomHalf, "bottom-half"},
		{"left expands right half", "left-half", hpRightHalf, true, hpVisible, "maximize"},
		{"top expands bottom half", "top-half", hpBottomHalf, true, hpVisible, "maximize"},
		{"left expands right half no resize", "left-half", hpRightHalf, false, hpVisible, "maximize"},
		{"left cycles 1/2 to 2/3", "left-half", hpTopLeft, true, Rect{10, 20, 800, 450}, "top-left"},
		{"left cycles 2/3 to 1/3", "left-half", Rect{10, 20, 800, 450}, true, Rect{10, 20, 400, 450}, "top-left"},
		{"left cycles 1/3 to 1/2", "left-half", Rect{10, 20, 400, 450}, true, hpTopLeft, "top-left"},
		{"right cycles from its edge", "right-half", hpBottomRt, true, Rect{410, 470, 800, 450}, "bottom-right"},
		{"top cycles 1/2 to 2/3", "top-half", hpTopLeft, true, Rect{10, 20, 600, 600}, "top-left"},
		{"top cycles 2/3 to 1/3", "top-half", Rect{10, 20, 600, 600}, true, Rect{10, 20, 600, 300}, "top-left"},
		{"top cycles 1/3 to 1/2", "top-half", Rect{10, 20, 600, 300}, true, hpTopLeft, "top-left"},
		{"bottom cycles from its edge", "bottom-half", hpBottomRt, true, Rect{610, 320, 600, 600}, "bottom-right"},
		{"left stays without resize", "left-half", hpTopLeft, false, hpTopLeft, "top-left"},
		{"top stays without resize", "top-half", hpTopLeft, false, hpTopLeft, "top-left"},
		{"top keeps 2/3 column", "top-half", Rect{10, 20, 800, 900}, true, Rect{10, 20, 800, 450}, "top-left"},
		{"bottom expands 2/3 wide quarter", "bottom-half", Rect{10, 20, 800, 450}, true, Rect{10, 20, 800, 900}, "left-half"},
		{"left keeps top third row", "left-half", Rect{10, 20, 1200, 300}, true, Rect{10, 20, 600, 300}, "top-left"},
		{"top keeps right third column", "top-half", Rect{810, 20, 400, 900}, true, Rect{810, 20, 400, 450}, "top-right"},
		{"top keeps quarter column", "top-half", Rect{10, 20, 300, 900}, true, Rect{10, 20, 300, 450}, "top-left"},
		{"bottom keeps right 3/4 column", "bottom-half", Rect{310, 20, 900, 900}, true, Rect{310, 470, 900, 450}, "bottom-right"},
		{"left restarts cycle from quarter width", "left-half", Rect{10, 20, 300, 450}, true, hpTopLeft, "top-left"},
		{"tolerates near column", "top-half", Rect{10, 20, 594, 900}, true, hpTopLeft, "top-left"},
		{"tolerates offset column", "top-half", Rect{18, 28, 592, 895}, true, hpTopLeft, "top-left"},
	} {
		got, gotAction, ok := halvesPreserveOtherAxisRect(tc.window, hpVisible, tc.action, tc.resizes)
		if !ok || got != tc.want || gotAction != tc.wantAction {
			t.Errorf("%s: got %+v %q ok=%v; want %+v %q", tc.name, got, gotAction, ok, tc.want, tc.wantAction)
		}
	}
	for _, tc := range []struct {
		name    string
		action  string
		window  Rect
		visible Rect
	}{
		{"plain left repeats as usual", "left-half", hpLeftHalf, hpVisible},
		{"plain right repeats as usual", "right-half", hpRightHalf, hpVisible},
		{"plain top repeats as usual", "top-half", hpTopHalf, hpVisible},
		{"plain bottom repeats as usual", "bottom-half", hpBottomHalf, hpVisible},
		{"floating left", "left-half", hpFloating, hpVisible},
		{"floating right", "right-half", hpFloating, hpVisible},
		{"floating top", "top-half", hpFloating, hpVisible},
		{"floating bottom", "bottom-half", hpFloating, hpVisible},
		{"maximized left", "left-half", hpVisible, hpVisible},
		{"maximized bottom", "bottom-half", hpVisible, hpVisible},
		{"centered column", "top-half", Rect{310, 20, 600, 900}, hpVisible},
		{"far from any column", "top-half", Rect{10, 20, 560, 900}, hpVisible},
		{"not a half action", "maximize", hpLeftHalf, hpVisible},
		{"corner action", "top-left", hpLeftHalf, hpVisible},
		{"empty visible frame", "top-half", hpLeftHalf, Rect{}},
	} {
		if got, gotAction, ok := halvesPreserveOtherAxisRect(tc.window, tc.visible, tc.action, true); ok {
			t.Errorf("%s: got %+v %q ok=true; want ok=false", tc.name, got, gotAction)
		}
	}
	// Negative origin and odd dimensions: sizes floor, trailing edges stay flush.
	odd := Rect{-1001, -37, 1001, 801}
	for _, tc := range []struct {
		name       string
		action     string
		window     Rect
		want       Rect
		wantAction string
	}{
		{"odd top keeps left column", "top-half", Rect{-1001, -37, 500, 801}, Rect{-1001, -37, 500, 400}, "top-left"},
		{"odd bottom keeps right column", "bottom-half", Rect{-500, -37, 500, 801}, Rect{-500, 364, 500, 400}, "bottom-right"},
		{"odd right cycles to 2/3", "right-half", Rect{-500, 364, 500, 400}, Rect{-667, 364, 667, 400}, "bottom-right"},
		{"odd right cycles to 1/3", "right-half", Rect{-667, 364, 667, 400}, Rect{-333, 364, 333, 400}, "bottom-right"},
	} {
		got, gotAction, ok := halvesPreserveOtherAxisRect(tc.window, odd, tc.action, true)
		if !ok || got != tc.want || gotAction != tc.wantAction {
			t.Errorf("%s: got %+v %q ok=%v; want %+v %q", tc.name, got, gotAction, ok, tc.want, tc.wantAction)
		}
	}
}

func TestHalvesPreserveOtherAxisSizeInListener(t *testing.T) {
	displays := []Display{{Frame: Rect{0, 0, 1220, 940}, Visible: hpVisible}}
	run := func(t *testing.T, configure func(*actionSession), actions ...string) []Rect {
		t.Helper()
		a := fakeState("a", hpFloating)
		ids := make([]string, len(actions))
		for i := range ids {
			ids[i] = "a"
		}
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: ids, displayList: displays}
		s := newFakeSession(backend, false)
		s.halvesPreserveOtherAxisSize = true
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
	expect := func(t *testing.T, got []Rect, want ...Rect) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("got %d frames; want %d", len(got), len(want))
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("frame %d = %+v; want %+v (all: %+v)", i, got[i], want[i], got)
			}
		}
	}
	mode := func(m SubsequentExecutionMode) func(*actionSession) {
		return func(s *actionSession) { s.subsequentExecutionMode = m }
	}
	noop := func(*actionSession) {}

	t.Run("none: dock, quarter, expand, maximize, plain half", func(t *testing.T) {
		got := run(t, noop, "left-half", "top-half", "bottom-half", "right-half", "left-half")
		expect(t, got, hpLeftHalf, hpTopLeft, hpLeftHalf, hpVisible, hpLeftHalf)
	})
	t.Run("none: quarter stays put", func(t *testing.T) {
		got := run(t, noop, "left-half", "top-half", "top-half", "left-half")
		expect(t, got, hpLeftHalf, hpTopLeft, hpTopLeft, hpTopLeft)
	})
	t.Run("disabled keeps full-width halves", func(t *testing.T) {
		got := run(t, func(s *actionSession) { s.halvesPreserveOtherAxisSize = false }, "left-half", "top-half", "right-half")
		expect(t, got, hpLeftHalf, hpTopHalf, hpRightHalf)
	})
	t.Run("resize: quarter cycles along own axis", func(t *testing.T) {
		got := run(t, mode(SubsequentResize), "left-half", "top-half", "left-half", "left-half", "left-half", "top-half")
		expect(t, got, hpLeftHalf, hpTopLeft, Rect{10, 20, 800, 450}, Rect{10, 20, 400, 450}, hpTopLeft, Rect{10, 20, 600, 600})
	})
	t.Run("resize: plain half still cycles", func(t *testing.T) {
		got := run(t, mode(SubsequentResize), "left-half", "left-half", "left-half", "left-half")
		expect(t, got, hpLeftHalf, Rect{10, 20, 800, 900}, Rect{10, 20, 400, 900}, hpLeftHalf)
	})
	t.Run("resize: half reached by expanding cycles from 1/2", func(t *testing.T) {
		got := run(t, mode(SubsequentResize), "left-half", "top-half", "bottom-half", "left-half")
		expect(t, got, hpLeftHalf, hpTopLeft, hpLeftHalf, Rect{10, 20, 800, 900})
	})
	t.Run("across-and-resize: quarter cycles", func(t *testing.T) {
		got := run(t, mode(SubsequentAcrossAndResize), "right-half", "bottom-half", "bottom-half")
		expect(t, got, hpRightHalf, hpBottomRt, Rect{610, 320, 600, 600})
	})
	t.Run("switch-sides: preserve takes precedence", func(t *testing.T) {
		got := run(t, mode(SubsequentSwitchSides), "left-half", "left-half", "left-half")
		expect(t, got, hpLeftHalf, hpRightHalf, hpVisible)
	})
	t.Run("switch-sides: quarter stays put", func(t *testing.T) {
		got := run(t, mode(SubsequentSwitchSides), "left-half", "top-half", "top-half", "bottom-half")
		expect(t, got, hpLeftHalf, hpTopLeft, hpTopLeft, hpLeftHalf)
	})
	t.Run("restore returns the original frame", func(t *testing.T) {
		got := run(t, noop, "left-half", "top-half", "restore")
		expect(t, got, hpLeftHalf, hpTopLeft, hpFloating)
	})
	t.Run("maximize after expanding to full does not restore", func(t *testing.T) {
		got := run(t, func(s *actionSession) { s.repeatedMaximizeRestoresPrevious = true }, "left-half", "right-half", "maximize")
		expect(t, got, hpLeftHalf, hpVisible, hpVisible)
	})
	t.Run("corner action after preserved quarter cycles as a repeat in resize", func(t *testing.T) {
		got := run(t, mode(SubsequentResize), "left-half", "top-half", "top-left")
		expect(t, got, hpLeftHalf, hpTopLeft, Rect{10, 20, 800, 450})
	})
	t.Run("external move falls back to plain half", func(t *testing.T) {
		a := fakeState("a", hpFloating)
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a"}, displayList: displays}
		s := newFakeSession(backend, false)
		s.halvesPreserveOtherAxisSize = true
		defer s.Close()
		for _, action := range []string{"left-half", "top-half"} {
			if err := s.Perform(action); err != nil {
				t.Fatal(err)
			}
		}
		a.frame = Rect{200, 150, 640, 480}
		if err := s.Perform("top-half"); err != nil {
			t.Fatal(err)
		}
		if a.frame != hpTopHalf {
			t.Fatalf("after external move: %+v; want %+v", a.frame, hpTopHalf)
		}
	})
	t.Run("failed apply does not commit", func(t *testing.T) {
		a := fakeState("a", hpFloating)
		backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": a}, next: []string{"a", "a", "a", "a"}, displayList: displays}
		s := newFakeSession(backend, false)
		s.subsequentExecutionMode = SubsequentResize
		s.halvesPreserveOtherAxisSize = true
		defer s.Close()
		if err := s.Perform("left-half"); err != nil {
			t.Fatal(err)
		}
		a.applyErr = errors.New("apply failed")
		if err := s.Perform("top-half"); err == nil {
			t.Fatal("want apply error")
		}
		if a.frame != hpLeftHalf {
			t.Fatalf("after failed apply: %+v; want %+v", a.frame, hpLeftHalf)
		}
		// History still says left-half, so a repeated left-half cycles to 2/3.
		if err := s.Perform("left-half"); err != nil {
			t.Fatal(err)
		}
		if want := (Rect{10, 20, 800, 900}); a.frame != want {
			t.Fatalf("after repeat: %+v; want %+v", a.frame, want)
		}
		if err := s.Perform("top-half"); err != nil {
			t.Fatal(err)
		}
		if want := (Rect{10, 20, 800, 450}); a.frame != want {
			t.Fatalf("after top-half: %+v; want %+v", a.frame, want)
		}
	})
}

func TestHalvesPreserveOtherAxisSizeOneShotAndSettings(t *testing.T) {
	displays := []Display{{Frame: Rect{0, 0, 1220, 940}, Visible: hpVisible}}
	settings := DefaultSettings()
	if newActionSession(settings).halvesPreserveOtherAxisSize {
		t.Fatal("default session preserves other axis; want false")
	}
	got, err := newActionSession(settings).staticPlacement(hpLeftHalf, displays, 0, "top-half")
	if err != nil || got != hpTopHalf {
		t.Fatalf("default one-shot top-half = %+v, %v; want %+v", got, err, hpTopHalf)
	}
	settings.HalvesPreserveOtherAxisSize = true
	session := newActionSession(settings)
	if !session.halvesPreserveOtherAxisSize {
		t.Fatal("configured session does not preserve other axis")
	}
	for _, tc := range []struct {
		action string
		window Rect
		want   Rect
	}{
		{"top-half", hpLeftHalf, hpTopLeft},
		{"left", hpTopHalf, hpTopLeft},
		{"left-half", hpTopLeft, hpTopLeft},
		{"right-half", hpLeftHalf, hpVisible},
		{"left-half", hpFloating, hpLeftHalf},
		{"maximize", hpLeftHalf, hpVisible},
	} {
		got, err := session.staticPlacement(tc.window, displays, 0, tc.action)
		if err != nil || got != tc.want {
			t.Errorf("one-shot %s from %+v = %+v, %v; want %+v", tc.action, tc.window, got, err, tc.want)
		}
	}
	settings.SubsequentExecutionMode = SubsequentResize
	got, err = newActionSession(settings).staticPlacement(hpTopLeft, displays, 0, "left-half")
	if want := (Rect{10, 20, 800, 450}); err != nil || got != want {
		t.Fatalf("resize one-shot left-half = %+v, %v; want %+v", got, err, want)
	}
}

func TestHalvesPreserveGapAwareRecognitionAndCycleSizes(t *testing.T) {
	gapVisible := Rect{0, 25, 1000, 775}
	gapped := func(gap float64, skipTop bool) halvesPreserveOptions {
		return halvesPreserveOptions{split: defaultSideSplit, gap: gap, skipTop: skipTop, cycleSizes: cycleSizeFractions(defaultCycleSizeBits)}
	}
	cycled := func(resizes bool, bits int, split sideSplit) halvesPreserveOptions {
		return halvesPreserveOptions{resizes: resizes, split: split, cycleSizes: cycleSizeFractions(bits)}
	}
	split60 := sideSplit{horizontal: .6, vertical: .5}
	for _, tc := range []struct {
		name       string
		action     string
		window     Rect
		visible    Rect
		opts       halvesPreserveOptions
		want       Rect
		wantAction string
		wantOK     bool
	}{
		// Gap-aware recognition: a gapped left half (gap 10, right edge shared) is docked.
		{"gapped left half docks for top-half", "top-half", Rect{10, 25, 485, 775}, gapVisible, gapped(10, false), Rect{0, 25, 500, 387}, "top-left", true},
		// Gap-aware recognition with skipTop: a gapped top half (gap 30) whose top edge is flush is docked.
		{"skipTop gapped top half docks for left-half", "left-half", Rect{0, 25, 1000, 372}, gapVisible, gapped(30, true), Rect{0, 25, 500, 387}, "top-left", true},
		{"gapped left half docks at gap 30", "top-half", Rect{30, 25, 455, 775}, gapVisible, gapped(30, false), Rect{0, 25, 500, 387}, "top-left", true},
		// Without gaps the same inset windows are not tiled, and a top gap is not skipped without skipTop.
		{"gapped left half not recognized at gap 0", "top-half", Rect{30, 25, 455, 775}, gapVisible, gapped(0, false), Rect{}, "", false},
		{"gapped top half not recognized without skipTop", "left-half", Rect{0, 25, 1000, 372}, gapVisible, gapped(30, false), Rect{}, "", false},
		// Cycle progression inside a quarter with default sizes: 1/2 -> 2/3 -> 1/3 -> 1/2.
		{"default 1/2 to 2/3", "left-half", hpTopLeft, hpVisible, cycled(true, defaultCycleSizeBits, defaultSideSplit), Rect{10, 20, 800, 450}, "top-left", true},
		{"default 2/3 to 1/3", "left-half", Rect{10, 20, 800, 450}, hpVisible, cycled(true, defaultCycleSizeBits, defaultSideSplit), Rect{10, 20, 400, 450}, "top-left", true},
		{"default 1/3 to 1/2", "left-half", Rect{10, 20, 400, 450}, hpVisible, cycled(true, defaultCycleSizeBits, defaultSideSplit), hpTopLeft, "top-left", true},
		// All five sizes: 1/2 -> 2/3 -> 3/4 -> 1/4 -> 1/3 -> 1/2.
		{"all sizes 1/2 to 2/3", "left-half", hpTopLeft, hpVisible, cycled(true, validCycleSizeBits, defaultSideSplit), Rect{10, 20, 800, 450}, "top-left", true},
		{"all sizes 2/3 to 3/4", "left-half", Rect{10, 20, 800, 450}, hpVisible, cycled(true, validCycleSizeBits, defaultSideSplit), Rect{10, 20, 900, 450}, "top-left", true},
		{"all sizes 3/4 to 1/4", "left-half", Rect{10, 20, 900, 450}, hpVisible, cycled(true, validCycleSizeBits, defaultSideSplit), Rect{10, 20, 300, 450}, "top-left", true},
		{"all sizes 1/4 to 1/3", "left-half", Rect{10, 20, 300, 450}, hpVisible, cycled(true, validCycleSizeBits, defaultSideSplit), Rect{10, 20, 400, 450}, "top-left", true},
		{"all sizes 1/3 to 1/2", "left-half", Rect{10, 20, 400, 450}, hpVisible, cycled(true, validCycleSizeBits, defaultSideSplit), hpTopLeft, "top-left", true},
		// A 60% split docks at 720 wide, which is not a selected size, so the cycle restarts at 1/2.
		{"unselected split restarts at first size", "left-half", Rect{10, 20, 720, 450}, hpVisible, cycled(true, defaultCycleSizeBits, split60), hpTopLeft, "top-left", true},
		// No selected sizes leaves the preserved window as it is.
		{"no selected sizes stays", "left-half", hpTopLeft, hpVisible, cycled(true, 0, defaultSideSplit), hpTopLeft, "top-left", true},
		// Non-resizing repeats leave the window unchanged.
		{"non-resizing repeat stays", "left-half", hpTopLeft, hpVisible, cycled(false, defaultCycleSizeBits, defaultSideSplit), hpTopLeft, "top-left", true},
	} {
		got, gotAction, ok := halvesPreserveOtherAxisRectSplit(tc.window, tc.visible, tc.action, tc.opts)
		if ok != tc.wantOK || got != tc.want || gotAction != tc.wantAction {
			t.Errorf("%s: got %+v %q ok=%v; want %+v %q ok=%v", tc.name, got, gotAction, ok, tc.want, tc.wantAction, tc.wantOK)
		}
	}
}
