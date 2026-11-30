package main

import (
	"bytes"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

// traitsWindow is a fake window that reports Accessibility traits, so the
// fixed-size mover applies. The embedded fake keeps the ordinary history behavior.
type traitsWindow struct {
	*fakeWindow
	traits windowTraits
}

func (w traitsWindow) WindowTraits() windowTraits { return w.traits }

// fixedSizeTargetCase runs fixedSizeTarget over the 1200x800 visible frame these
// tests use, for a 400x300 window.
func fixedSizeTargetCase(t *testing.T, window historyWindow, action string, initial, target Rect, mode edgeAlignment, gap float64) (Rect, bool) {
	t.Helper()
	s := &actionSession{moveFixedSizeToEdge: mode, gapSize: gap}
	return s.fixedSizeTarget(window, action, initial, target, Rect{300, 300, 400, 300}, []Display{{Visible: alignBounds}}, 0)
}

func TestFixedSizeTargetAlignment(t *testing.T) {
	fixed := traitsWindow{&fakeWindow{}, windowTraits{resizable: false}}
	cases := []struct {
		name   string
		action string
		zone   Rect
		mode   edgeAlignment
		want   Rect
	}{
		{"left half aligns left and centers height", "left-half", Rect{0, 0, 600, 800}, defaultEdgeAlignment, Rect{0, 250, 400, 300}},
		{"top half aligns top and centers width", "top-half", Rect{0, 0, 1200, 400}, defaultEdgeAlignment, Rect{400, 0, 400, 300}},
		{"top-left corner takes both edges", "top-left", Rect{0, 0, 600, 400}, defaultEdgeAlignment, Rect{0, 0, 400, 300}},
		{"bottom-right corner takes both edges", "bottom-right", Rect{600, 400, 600, 400}, defaultEdgeAlignment, Rect{800, 500, 400, 300}},
		{"centered mode ignores shared edges", "top-left", Rect{0, 0, 600, 400}, edgeAlignmentCentered, Rect{100, 50, 400, 300}},
		{"corners mode centers a non-corner zone", "left-half", Rect{0, 0, 600, 800}, edgeAlignmentCorners, Rect{100, 250, 400, 300}},
		{"leadingCorner takes the zone origin", "bottom-right", Rect{600, 400, 600, 400}, edgeAlignmentLeadingCorner, Rect{600, 400, 400, 300}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, applies := fixedSizeTargetCase(t, fixed, tc.action, tc.zone, tc.zone, tc.mode, 0)
			require.Falsef(t, !applies || got != tc.want, "fixedSizeTarget = %+v (%v); want %+v", got, applies, tc.want)
		})
	}
}

func TestFixedSizeTargetClampsIntoTheVisibleFrame(t *testing.T) {
	fixed := traitsWindow{&fakeWindow{}, windowTraits{resizable: false}}
	// A 700-point-wide window in a 700-point zone that starts at 600 would end past
	// the right edge, so the 10-point gap pulls it back.
	s := &actionSession{moveFixedSizeToEdge: defaultEdgeAlignment, gapSize: 10}
	zone := Rect{600, 0, 700, 800}
	got, applies := s.fixedSizeTarget(fixed, "right-half", zone, zone, Rect{300, 300, 700, 300}, []Display{{Visible: alignBounds}}, 0)
	require.Falsef(t, !applies || got != (Rect{490, 250, 700, 300}), "fixedSizeTarget = %+v (%v); want it clamped to 490 with the gap", got, applies)
}

func TestFixedSizeTargetAppliesOnlyWhenUpstreamMovesIt(t *testing.T) {
	resizable := traitsWindow{&fakeWindow{}, windowTraits{resizable: true}}
	dialog := traitsWindow{&fakeWindow{}, windowTraits{resizable: true, systemDialog: true}}
	zone := Rect{0, 0, 600, 800}
	{
		got, applies := fixedSizeTargetCase(t, resizable, "left-half", zone, zone, defaultEdgeAlignment, 0)
		require.Falsef(t, applies || got != zone, "a resizable window took the fixed-size mover: %+v (%v)", got, applies)
	}
	{
		_, applies := fixedSizeTargetCase(t, dialog, "left-half", zone, zone, defaultEdgeAlignment, 0)
		require.True(t, applies, "a resizable system dialog did not take the fixed-size mover")
	}
	// An action that does not resize and a target the size of the window needs no
	// fixed-size move, so a non-resizable window takes the standard chain.
	sameSize := Rect{400, 250, 400, 300}
	fixed := traitsWindow{&fakeWindow{}, windowTraits{resizable: false}}
	{
		got, applies := fixedSizeTargetCase(t, fixed, "center", sameSize, sameSize, defaultEdgeAlignment, 0)
		require.Falsef(t, applies || got != sameSize, "a same-size non-resizing target took the fixed-size mover: %+v (%v)", got, applies)
	}
	// A target that differs in size applies it even for an action that does not resize.
	larger := Rect{400, 250, 500, 300}
	{
		_, applies := fixedSizeTargetCase(t, fixed, "center", larger, larger, defaultEdgeAlignment, 0)
		require.True(t, applies, "a size-changing target did not take the fixed-size mover")
	}
	// A window that does not report traits takes the standard chain.
	{
		_, applies := fixedSizeTargetCase(t, &fakeWindow{}, "left-half", zone, zone, defaultEdgeAlignment, 0)
		require.False(t, applies, "a window without traits took the fixed-size mover")
	}
	// Without displays there is no visible frame to align against.
	s := &actionSession{}
	{
		got, applies := s.fixedSizeTarget(fixed, "left-half", zone, zone, Rect{300, 300, 400, 300}, nil, 0)
		require.Falsef(t, applies || got != zone, "fixedSizeTarget without displays = %+v (%v)", got, applies)
	}
}

func TestFixedSizeWindowKeepsItsSizeInTheZone(t *testing.T) {
	state := fakeState("a", Rect{300, 300, 400, 300})
	backend := windowBackend(state, 1, []Display{{Visible: alignBounds}})
	s := newFakeSession(backend, false)
	s.open = func() (historyWindow, error) {
		return traitsWindow{&fakeWindow{state: state, snapshot: state.frame}, windowTraits{resizable: false}}, nil
	}
	defer s.Close()
	mustPerform(t, s, "right-half")
	// The right half shares the top, bottom and right edges, so the window keeps its
	// size, moves to the right edge and centers vertically, in one write.
	wantFrame(t, state, Rect{800, 250, 400, 300})
	if state.applyCalls != 1 || len(state.applied) != 1 || state.applied[0] != (Rect{800, 250, 400, 300}) {
		require.FailNowf(t, "test failure", "applied = %v; want one write of the aligned frame", state.applied)
	}
}

func TestFixedSizeWindowIsNotAnimated(t *testing.T) {
	r := newAnimRig(Rect{100, 100, 200, 200}, true)
	var last *animTestWindow
	s := animSession(t, r, func() *animTestWindow {
		last = r.window(7)
		last.fixedSize = true
		return last
	}, singleDisplay, true)
	defer s.Close()
	mustPerform(t, s, "left-half")
	if last.applyCalls != 1 {
		require.FailNowf(t, "test failure", "applyCalls = %d; a fixed-size window must be written at once", last.applyCalls)
	}
	require.False(t, r.animator.busy(), "a fixed-size window started an animation")
	if want := (Rect{0, 300, 200, 200}); !animSameRect(r.ax.frame, want) {
		require.FailNowf(t, "test failure", "window at %+v; want %+v", r.ax.frame, want)
	}
}

// TestOneShotFixedSizeSingleWrite covers the one-shot command: a window that cannot
// resize takes the fixed-size mover in one aligned write, as in the listener,
// while a resizable window still writes the zone.
func TestOneShotFixedSizeSingleWrite(t *testing.T) {
	noCursor := func() (float64, float64, bool) { return 0, 0, false }
	noWarp := func(x, y float64) bool { return false }
	displays := func() ([]Display, int, error) { return []Display{{Frame: alignBounds, Visible: alignBounds}}, 0, nil }
	cases := []struct {
		name      string
		traits    windowTraits
		want      Rect
		wantFixed bool
	}{
		{"fixed size aligns in one write", windowTraits{resizable: false}, Rect{0, 250, 400, 300}, true},
		{"system dialog takes the fixed-size mover", windowTraits{resizable: true, systemDialog: true}, Rect{0, 250, 400, 300}, true},
		{"resizable window writes the zone", windowTraits{resizable: true}, Rect{0, 0, 600, 800}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := &fakeWindowState{id: "w", frame: Rect{300, 300, 400, 300}}
			w := traitsWindow{&fakeWindow{state: state, snapshot: state.frame}, tc.traits}
			outcome := &placementOutcome{Action: "left-half"}
			open := func() (historyWindow, error) { return w, nil }
			noErr(t, performOneShotPlacement("left-half", DefaultSettings(), oneShotPlacementDeps{
				open:           open,
				displays:       displays,
				cursorLocation: noCursor,
				warpCursor:     noWarp,
			}, outcome))
			if len(state.applied) != 1 || state.applied[0] != tc.want {
				require.FailNowf(t, "test failure", "writes = %+v; want one write of %+v", state.applied, tc.want)
			}
			if fixed := outcome.Reason == reasonFixedSize && outcome.constrained; fixed != tc.wantFixed {
				require.FailNowf(t, "test failure", "outcome reason=%q constrained=%v; want fixed=%v", outcome.Reason, outcome.constrained, tc.wantFixed)
			}
			if outcome.RequestedFrame == nil || *outcome.RequestedFrame != *placementFrameFrom(Rect{0, 0, 600, 800}) {
				require.FailNowf(t, "test failure", "requested frame = %+v; want the zone", outcome.RequestedFrame)
			}
		})
	}
}

// A fixed-size placement whose write fails outright is a failure, not a constraint:
// the record must agree with the exit status, in one-shot commands and the listener.
func TestFixedSizeFailedWriteIsNotConstrained(t *testing.T) {
	boom := errors.New("window placement was requested but its resulting frame could not be verified")
	displays := []Display{{Frame: alignBounds, Visible: alignBounds}}
	newWindow := func() (*fakeWindowState, traitsWindow) {
		state := &fakeWindowState{id: "a", frame: Rect{300, 300, 400, 300}, applyErr: boom}
		return state, traitsWindow{&fakeWindow{state: state, snapshot: state.frame}, windowTraits{resizable: false}}
	}
	check := func(t *testing.T, outcome *placementOutcome, err error) {
		t.Helper()
		require.ErrorIsf(t, err, boom, "err = %v; want the write failure", err)
		var out bytes.Buffer
		writePlacementOutcome(&out, outcome, err)
		if outcome.Status != "failed" || outcome.Reason != "" || outcome.Code == diagnosticConstrained {
			require.FailNowf(t, "test failure", "record = %s", out.String())
		}
	}
	t.Run("one-shot", func(t *testing.T) {
		_, w := newWindow()
		outcome := &placementOutcome{Action: "left-half"}
		err := performOneShotPlacement("left-half", DefaultSettings(), oneShotPlacementDeps{
			open:           func() (historyWindow, error) { return w, nil },
			displays:       func() ([]Display, int, error) { return displays, 0, nil },
			cursorLocation: func() (float64, float64, bool) { return 0, 0, false },
			warpCursor:     func(x, y float64) bool { return false },
		}, outcome)
		check(t, outcome, err)
	})
	t.Run("listener", func(t *testing.T) {
		state, w := newWindow()
		backend := windowBackend(state, 1, displays)
		s := newFakeSession(backend, false)
		s.open = func() (historyWindow, error) { return w, nil }
		defer s.Close()
		var outcome *placementOutcome
		var reported error
		s.reportPlacement = func(o *placementOutcome, err error) { outcome, reported = o, err }
		err := s.Perform("left-half")
		require.NotNilf(t, outcome, "no outcome reported (err %v)", err)
		check(t, outcome, reported)
	})
}
