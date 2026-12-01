package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A remembered display transfer replays as upstream's rect calculation with no
// last action, which centers the window on the destination.
func TestDisplayMatchTransferLastActionCenters(t *testing.T) {
	// Docked to the left edge, so the ordinary transfer would keep it there.
	window := Rect{-400, 100, 500, 400}
	for _, actions := range [][2]string{
		{"next-display", "next-display"},
		{"next-display", "display-three"},
		{"display-two", "next-display"},
		{"display-two", "display-three"},
	} {
		for _, centerAcross := range []bool{false, true} {
			cfg := moveConfig{centerAcross: centerAcross, attemptMatch: true}
			s, w := moveSession(cfg, matchDisplays, window, 3)
			for _, a := range actions {
				mustPerform(t, s, a)
			}
			first := mustPlacement(t, window, matchDisplays, "next-display")
			if centerAcross {
				first = relativeOn(window, matchDisplays[0].Visible, matchDisplays[1].Visible)
			}
			if want := centerOn(first, matchDisplays[2].Visible); w.frame != want {
				assert.Failf(t, "test failure", "%v centerAcross=%v frame = %+v; want centered %+v", actions, centerAcross, w.frame, want)
			}
			// The first transfer stays the last action, so a further move centers again.
			if last := s.states[0].lastAction; last != actions[0] {
				assert.Failf(t, "test failure", "%v recorded last action %q; want %q", actions, last, actions[0])
			}
			before := w.frame
			mustPerform(t, s, "previous-display")
			if want := centerOn(before, matchDisplays[1].Visible); w.frame != want {
				assert.Failf(t, "test failure", "%v then previous-display = %+v; want centered %+v", actions, w.frame, want)
			}
			s.Close()
		}
	}
}

func TestDisplayMatchTransferThatMaximizedReplaysMaximize(t *testing.T) {
	cfg := moveConfig{attemptMatch: true}
	got := movePress(t, cfg, matchDisplays, matchDisplays[0].Visible, "next-display", "next-display")
	expectMatchFrames(t, got, []Rect{matchDisplays[1].Visible, matchDisplays[2].Visible})
}

func TestIndexedMoveToCurrentDisplayKeepsHistory(t *testing.T) {
	window := Rect{10, 10, 100, 100}
	got := performMatch(t, true, SubsequentNone, matchDisplays, window, "left-half", "display-one", "next-display")
	expectMatchFrames(t, got, []Rect{
		{-400, 0, 500, 800},
		{-400, 0, 500, 800},
		{600, 0, 800, 900},
	})
	// An untracked window gains no last action, so the next move is the ordinary transfer.
	got = performMatch(t, true, SubsequentNone, matchDisplays, window, "display-one", "next-display")
	if want := mustPlacement(t, window, matchDisplays, "next-display"); got[1] != want {
		require.FailNowf(t, "test failure", "next-display after a current-display move = %+v; want %+v", got[1], want)
	}
	// A repeat cycle carries on across the press.
	thirds := performMatch(t, false, SubsequentResize, matchDisplays, window, "left-half", "left-half")
	got = performMatch(t, false, SubsequentResize, matchDisplays, window, "left-half", "display-one", "left-half")
	if got[2] != thirds[1] {
		require.FailNowf(t, "test failure", "left-half after a current-display move = %+v; want the next cycle size %+v", got[2], thirds[1])
	}
}

func TestIndexedMoveToCurrentDisplayAdvancesShortcutCycle(t *testing.T) {
	s, w := moveSession(moveConfig{}, matchDisplays, Rect{10, 10, 100, 100}, 3)
	defer s.Close()
	mustPerform(t, s, "left-half")
	shortcut := Shortcut{Key: "Left", Modifiers: []string{"Control"}, Actions: []string{"display-one", "display-two"}}
	mustShortcut(t, s, shortcut, shortcut)
	wantFrame(t, w, mustPlacement(t, Rect{-400, 0, 500, 800}, matchDisplays, "display-two"), "second press")
}

// A centered display move of a window larger than the destination on both axes
// counts as a maximize, as upstream CenterCalculation reports it.
func TestDisplayMoveCenteredOversizeCountsAsMaximize(t *testing.T) {
	small := []Display{
		{Frame: Rect{0, 0, 2000, 1200}, Visible: Rect{0, 0, 2000, 1200}},
		{Frame: Rect{2000, 0, 800, 600}, Visible: Rect{2000, 0, 800, 600}},
	}
	for _, tc := range []struct {
		name   string
		cfg    moveConfig
		window Rect
	}{
		{"center across", moveConfig{centerAcross: true}, Rect{10, 10, 1000, 700}},
		{"maximized without auto-maximize", moveConfig{noAutoMaximize: true}, small[0].Visible},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, action := range []string{"next-display", "display-two"} {
				s, w := moveSession(tc.cfg, small, tc.window, 1)
				mustPerform(t, s, action)
				if w.frame != small[1].Visible || s.states[0].lastAction != "maximize" {
					assert.Failf(t, "test failure", "%s %s = %+v recorded %q; want %+v recorded maximize", tc.name, action, w.frame, s.states[0].lastAction, small[1].Visible)
				}
				s.Close()
			}
		})
	}
	// Exceeding one axis only stays a display move.
	s, _ := moveSession(moveConfig{centerAcross: true}, small, Rect{10, 10, 1000, 500}, 1)
	defer s.Close()
	mustPerform(t, s, "next-display")
	{
		last := s.states[0].lastAction
		require.Equalf(t, string("next-display"), last, "one oversize axis recorded %q; want next-display", last)
	}
}

// A maximize on the destination takes the maximize gaps in both entry points,
// for next and indexed moves alike.
func TestDisplayMoveMaximizeTakesMaximizeGaps(t *testing.T) {
	settings := DefaultSettings()
	settings.GapSize = 10
	window := Rect{-390, 10, 980, 780}
	want := Rect{610, 10, 1580, 880}
	for _, action := range []string{"next-display", "display-two"} {
		b := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": fakeState("w", window)}, next: []string{"w"}, displayList: matchDisplays}
		noErr(t, performOneShotPlacement(action, settings, oneShotPlacementDeps{
			open:           b.open,
			displays:       b.displays,
			cursorLocation: cursorLocation,
			warpCursor:     warpCursor,
		}, nil))
		{
			got := b.states["w"].frame
			assert.Equalf(t, want, got, "one-shot %s = %+v; want gapped maximize %+v", action, got, want)
		}
		s, w := moveSession(moveConfig{}, matchDisplays, window, 1)
		s.gapSize = settings.GapSize
		mustPerform(t, s, action)
		if w.frame != want {
			assert.Failf(t, "test failure", "listener %s = %+v; want gapped maximize %+v", action, w.frame, want)
		}
		s.Close()
	}
}
