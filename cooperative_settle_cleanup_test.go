package main

import (
	"github.com/amammay/gowindowmanager/internal/coop"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A focused window can refuse a size it never reported as its minimum. The
// settling pass then re-plans from the frame it took, as upstream's
// settleCooperativeCornerResizeIfNeeded does.
func TestCooperativeFocusedRefusalSettlesNeighbour(t *testing.T) {
	for _, tc := range []struct {
		name string
		// repeats is the number of left-half presses; the second grows the
		// focused window to 2/3 and the third shrinks it to 1/3.
		repeats               int
		minWidth              float64
		wantFocused, wantNext Rect
	}{
		{"shrinking", 3, 1200, Rect{0, 0, 1200, 1600}, Rect{1200, 0, 1360, 1600}},
		{"expanding past the plan", 2, 1900, Rect{0, 0, 1900, 1600}, Rect{1900, 0, 660, 1600}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			left, right := sideBySide(true, true)
			d := newCoopFakeDesktop(t, oneDisplay(), SubsequentResize, 0, left, right)
			defer d.close()

			for range tc.repeats - 1 {
				d.act(left, "left-half")
			}
			left.land = func(r Rect) Rect {
				r.Width = max(r.Width, tc.minWidth)
				return r
			}
			d.act(left, "left-half")

			if left.frame != tc.wantFocused {
				assert.Failf(t, "test failure", "focused = %+v; want %+v", left.frame, tc.wantFocused)
			}
			if right.frame != tc.wantNext {
				assert.Failf(t, "test failure", "neighbour = %+v; want %+v", right.frame, tc.wantNext)
			}
		})
	}
}

// When the focused window leaves a layout that a minimum size had widened, the
// window left in its place returns to the configured half, and the neighbour
// follows the shared edge (upstream applyCooperativeCornerCleanupIfNeeded).
func TestCooperativeCleanUpAfterDeparture(t *testing.T) {
	screen := Rect{0, 0, 2560, 1600}
	type setup struct {
		source    coop.Source
		action    string
		last      *coopLastAction
		focusedID uint32
		oldWidth  float64
		departed  Rect
	}
	base := func() setup {
		return setup{
			source:    coop.SourceKeyboardShortcut,
			action:    "right-half",
			last:      &coopLastAction{action: "left-half", count: 1},
			focusedID: 1,
			oldWidth:  1500,
			departed:  Rect{1500, 0, 1060, 1600},
		}
	}
	for _, tc := range []struct {
		name   string
		change func(*setup)
		clean  bool
	}{
		{"keyboard move to the adjacent side", func(*setup) {}, true},
		{"drag snap", func(s *setup) { s.source = coop.SourceDragToSnap }, true},
		{"menu source", func(s *setup) { s.source = coop.SourceMenuItem }, false},
		{"url source", func(s *setup) { s.source = coop.SourceURL }, false},
		{"no previous action", func(s *setup) { s.last = nil }, false},
		{"same action repeated", func(s *setup) { s.action = "left-half" }, false},
		{"previous action does not cooperate", func(s *setup) { s.last.action = "maximize" }, false},
		{"focused window without an identifier", func(s *setup) { s.focusedID = 0 }, false},
		{"destination not adjacent to the source", func(s *setup) { s.departed = Rect{1900, 0, 660, 1600} }, false},
		{"source already at the configured half", func(s *setup) {
			s.oldWidth, s.departed = 1280, Rect{1280, 0, 1280, 1600}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := base()
			tc.change(&s)
			focused := &coopFakeWindow{id: 1, frame: s.departed, resizable: true}
			// under was stacked beneath the focused window at its old place.
			under := &coopFakeWindow{id: 2, frame: Rect{0, 0, s.oldWidth, 1600}, resizable: true}
			rt := &coopRuntime{
				source: &coopFakeSource{windows: []*coopFakeWindow{focused, under}},
				cfg: coop.GeometryConfig{
					Split:             coop.Split{Horizontal: 0.5, Vertical: 0.5},
					CycleFractions:    cycleSizeFractions(defaultCycleSizeBits),
					CornerAxis:        cornerCycleExpansionHorizontal,
					SubsequentResizes: true,
				},
				// y-up and top-left agree for a full-height frame on one display.
				primaryTop: screen.Height,
				minimum:    coop.Size{Width: 1, Height: 1},
			}
			move := &coopMove{
				rt:         rt,
				liveFrames: map[uint32]Rect{},
				req: coopMoveRequest{
					focused:   &coopFakeHandle{window: focused},
					focusedID: s.focusedID,
					action:    s.action,
					source:    s.source,
					current:   Rect{0, 0, s.oldWidth, 1600},
					screen:    screen,
					last:      s.last,
				},
			}

			move.cleanUp(s.departed)

			if !tc.clean {
				if len(under.writes)+len(focused.writes) != 0 {
					require.FailNowf(t, "test failure", "writes = under %v, focused %v; want none", under.writes, focused.writes)
				}
				return
			}
			if want := (Rect{0, 0, 1280, 1600}); under.frame != want {
				assert.Failf(t, "test failure", "window left behind = %+v; want %+v", under.frame, want)
			}
			if want := (Rect{1280, 0, 1280, 1600}); focused.frame != want {
				assert.Failf(t, "test failure", "departed window = %+v; want %+v", focused.frame, want)
			}
			// The departed window's history belongs to the session, so only the
			// other window is recorded, as preserved history for the old action.
			if len(move.records) != 1 || move.records[0].action != "left-half" || move.records[0].advance {
				assert.Failf(t, "test failure", "records = %+v; want one preserved left-half record", move.records)
			}
		})
	}
}
