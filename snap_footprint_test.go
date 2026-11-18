package main

import "testing"

// fakeFootprint stands in for snapFootprintNative. It records each native call,
// so the tests can check which calls reach the overlay and in what order.
type fakeFootprint struct {
	shown         bool
	frame         Rect
	alpha, border float64
	calls         []string
	closes        int
	// onHide runs when the overlay is ordered out, so a test can check the order
	// against other effects.
	onHide func()
}

func (f *fakeFootprint) Show(frame Rect, alpha, borderWidth float64) {
	f.calls = append(f.calls, "show")
	f.shown, f.frame, f.alpha, f.border = true, frame, alpha, borderWidth
}

func (f *fakeFootprint) Hide() {
	f.calls = append(f.calls, "hide")
	f.shown = false
	if f.onHide != nil {
		f.onHide()
	}
}

func (f *fakeFootprint) Close() {
	f.calls = append(f.calls, "close")
	f.closes++
	f.shown = false
}

// footprintEnvironment is dragEnvironment with the fake overlay, and the window
// held by a mouse-down on it.
func footprintEnvironment(t *testing.T) (*snapDragController, *actionSession, *fakeWindowState, *fakeSnapTap, *fakeFootprint) {
	t.Helper()
	c, s, st, tap := dragEnvironment(t, Rect{200, 200, 400, 300})
	fp := c.footprint.(*fakeFootprint)
	tap.events = []snapDragEvent{dragDown(300, 250, 1)}
	c.Poll()
	// The window moves with the cursor, as it does while the drag is held.
	st.frame = Rect{260, 220, 400, 300}
	return c, s, st, tap, fp
}

func TestSnapFootprintShowsZoneTargetAtWindowAlphaAndBorder(t *testing.T) {
	c, s, _, tap, fp := footprintEnvironment(t)
	defer s.Close()
	tap.events = []snapDragEvent{dragDragged(1, 1, 1.1)}
	c.Poll()
	if !fp.shown || fp.frame != (Rect{0, 0, 500, 400}) {
		t.Fatalf("footprint shown %v at %+v, want the top-left quarter", fp.shown, fp.frame)
	}
	if fp.alpha != 0.3 || fp.border != 2 {
		t.Fatalf("alpha %v border %v, want the upstream defaults 0.3 and 2", fp.alpha, fp.border)
	}
}

func TestSnapFootprintZoneChangeReshowsNewTarget(t *testing.T) {
	c, s, _, tap, fp := footprintEnvironment(t)
	defer s.Close()
	tap.events = []snapDragEvent{dragDragged(1, 1, 1.1)}
	c.Poll()
	tap.events = []snapDragEvent{dragDragged(998, 798, 1.2)}
	c.Poll()
	if !fp.shown || fp.frame != (Rect{500, 400, 500, 400}) {
		t.Fatalf("footprint at %+v, want the bottom-right quarter after the zone change", fp.frame)
	}
	if got := fp.calls; len(got) != 2 || got[0] != "show" || got[1] != "show" {
		t.Fatalf("calls = %v, want the zone change to show again without hiding", got)
	}
}

func TestSnapFootprintLeavingZoneHides(t *testing.T) {
	c, s, _, tap, fp := footprintEnvironment(t)
	defer s.Close()
	tap.events = []snapDragEvent{dragDragged(1, 1, 1.1)}
	c.Poll()
	// The centre of the display is in no zone.
	tap.events = []snapDragEvent{dragDragged(500, 400, 1.2)}
	c.Poll()
	if fp.shown || fp.calls[len(fp.calls)-1] != "hide" {
		t.Fatalf("calls = %v shown %v, want the footprint hidden after leaving the zone", fp.calls, fp.shown)
	}
}

func TestSnapFootprintReleaseHidesBeforeCommit(t *testing.T) {
	c, s, st, tap, fp := footprintEnvironment(t)
	defer s.Close()
	appliedAtHide := -1
	fp.onHide = func() { appliedAtHide = len(st.applied) }
	tap.events = []snapDragEvent{dragDragged(1, 1, 1.1)}
	c.Poll()
	tap.events = []snapDragEvent{dragUp(1, 1, 1.5)}
	c.Poll()
	if fp.shown {
		t.Fatal("footprint still shown after release")
	}
	if appliedAtHide != 0 {
		t.Fatalf("the footprint was hidden with %d placements made, want it hidden before the commit", appliedAtHide)
	}
	if len(st.applied) != 1 {
		t.Fatalf("applied = %d, want the commit once", len(st.applied))
	}
}

func TestSnapFootprintEscapeHidesAndCancels(t *testing.T) {
	c, s, st, tap, fp := footprintEnvironment(t)
	defer s.Close()
	tap.events = []snapDragEvent{dragDragged(1, 1, 1.1)}
	c.Poll()
	tap.events = []snapDragEvent{dragKey(53, 1.2)}
	c.Poll()
	if fp.shown {
		t.Fatal("escape must hide the footprint")
	}
	tap.events = []snapDragEvent{dragUp(1, 1, 1.5)}
	c.Poll()
	if len(st.applied) != 0 {
		t.Fatalf("a cancelled gesture must not commit, applied = %+v", st.applied)
	}
}

func TestSnapFootprintHideWithNothingShownMakesNoNativeCall(t *testing.T) {
	c, s, _, _, fp := footprintEnvironment(t)
	defer s.Close()
	c.HidePreview()
	c.HidePreview()
	if len(fp.calls) != 0 {
		t.Fatalf("calls = %v, want no native call when nothing is shown", fp.calls)
	}
}

func TestSnapFootprintUnavailableTargetHides(t *testing.T) {
	c, s, _, _, fp := footprintEnvironment(t)
	defer s.Close()
	c.ShowPreview(snapArea{Screen: 0, Action: "left-half"}, nil, Rect{100, 100, 300, 300})
	if !fp.shown {
		t.Fatal("a computable target must show the footprint")
	}
	c.ShowPreview(snapArea{Screen: 4, Action: "left-half"}, nil, Rect{100, 100, 300, 300})
	if fp.shown || fp.calls[len(fp.calls)-1] != "hide" {
		t.Fatalf("calls = %v, want a zone with no display to hide the footprint", fp.calls)
	}
}

func TestSnapFootprintStopClosesOverlay(t *testing.T) {
	c, s, _, _, fp := footprintEnvironment(t)
	defer s.Close()
	c.ShowPreview(snapArea{Screen: 0, Action: "left-half"}, nil, Rect{100, 100, 300, 300})
	c.Stop()
	if fp.closes != 1 || fp.shown {
		t.Fatalf("closes = %d shown %v, want the overlay closed once and not shown", fp.closes, fp.shown)
	}
	c.Stop()
	if fp.closes != 2 {
		// Stop closes the overlay each time it is called; the native close is a no-op
		// once the panel is gone.
		t.Fatalf("closes = %d after a second stop, want 2", fp.closes)
	}
}
