package main

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVerticalThirdRepeatAndCrossRequestTransitions(t *testing.T) {
	const (
		top, middle, bottom = "top-vertical-third", "middle-vertical-third", "bottom-vertical-third"
		topTwo, bottomTwo   = "top-vertical-two-thirds", "bottom-vertical-two-thirds"
	)
	thirds := Rect{X: -300, Y: -200, Width: 1001, Height: 701}
	twoThirds := Rect{-100, -200, 1201, 901}
	for _, mode := range nonNoneModes {
		for _, tc := range []struct {
			name    string
			bounds  Rect
			actions []string
			layouts []string
		}{
			{"top-wrap", thirds, []string{top, top, top, top}, []string{top, middle, bottom, top}},
			{"bottom-wrap", thirds, []string{bottom, bottom, bottom, bottom}, []string{bottom, middle, top, bottom}},
			{"top-to-bottom-cross", thirds, []string{top, top, top, bottom}, []string{top, middle, bottom, middle}},
			{"bottom-to-top-cross", thirds, []string{bottom, bottom, bottom, top}, []string{bottom, middle, top, middle}},
			{"two-thirds-top-toggle", twoThirds, []string{topTwo, topTwo, topTwo}, []string{topTwo, bottomTwo, topTwo}},
			{"two-thirds-bottom-toggle", twoThirds, []string{bottomTwo, bottomTwo, bottomTwo}, []string{bottomTwo, topTwo, bottomTwo}},
			{"two-thirds-cross-request", twoThirds, []string{topTwo, bottomTwo, topTwo, topTwo}, []string{topTwo, bottomTwo, topTwo, bottomTwo}},
		} {
			t.Run(string(mode)+"/"+tc.name, func(t *testing.T) {
				displays := screens(tc.bounds)
				s, w := modeSession(t, mode, Rect{10, 10, 100, 100}, len(tc.actions), displays)
				runLayouts(t, s, w, displays, tc.actions, tc.layouts)
			})
		}
	}
}

func TestVerticalThirdFailureAndExternalMove(t *testing.T) {
	displays := screens(landscape900)
	t.Run("failed write does not advance sub-action", func(t *testing.T) {
		s, w := modeSession(t, SubsequentResize, Rect{10, 10, 100, 100}, 3, displays)
		mustPerform(t, s, "top-vertical-third")
		mustFail(t, s, w, "top-vertical-third")
		{
			got := s.states[0].lastSubPosition
			require.Equalf(t, string("top-vertical-third"), got, "failed apply advanced sub-action to %q", got)
		}
		mustPerform(t, s, "top-vertical-third")
		wantFrame(t, w, mustPlacement(t, w.frame, displays, "middle-vertical-third"), "retry did not choose middle third")
	})
	t.Run("external move resets transition", func(t *testing.T) {
		s, w := modeSession(t, SubsequentResize, Rect{10, 10, 100, 100}, 2, displays)
		mustPerform(t, s, "top-vertical-third")
		w.frame = Rect{X: 40, Y: 40, Width: 100, Height: 100}
		want := mustPlacement(t, w.frame, displays, "top-vertical-third")
		mustPerform(t, s, "top-vertical-third")
		wantFrame(t, w, want, "repeat after external move")
	})
}

// TestMiddleVerticalThirdFillsTheRemainderOnUnevenBounds is upstream's #1961:
// the middle third starts at floor(height / 3) and takes what the top and
// bottom thirds leave, so the three tile on whole pixels.
func TestMiddleVerticalThirdFillsTheRemainderOnUnevenBounds(t *testing.T) {
	displays := []Display{{Frame: Rect{-100, -200, 1001, 701}, Visible: Rect{-100, -200, 1001, 701}}}
	got, err := Placement(Rect{0, 0, 100, 100}, displays, 0, "middle-vertical-third")
	want := Rect{X: -100, Y: -200 + 233, Width: 1001, Height: 701 - 2*233}
	require.NoError(t, err)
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
			s, state := modeSession(t, SubsequentResize, Rect{10, 10, 100, 100}, 2, []Display{{Frame: tc.bounds, Visible: tc.bounds}})
			group := Shortcut{Key: "A", Modifiers: []string{"Command"}, Actions: tc.actions}
			mustShortcut(t, s, group, group)
			wantFrame(t, state, tc.want)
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

// Only the first and last bands cycle.
func TestVerticalBandInnerBandsStayStatic(t *testing.T) {
	displays := screens(grid900)
	for _, action := range []string{"second-vertical-sixth", "third-vertical-eighth", "fifth-vertical-sixth", "seventh-vertical-eighth"} {
		t.Run(action, func(t *testing.T) {
			s, w := modeSession(t, SubsequentResize, Rect{30, 30, 100, 100}, 2, displays)
			runLayouts(t, s, w, displays, []string{action, action}, []string{action, action})
		})
	}
}

// Without a repeat mode, switching between the end bands stays static too.
func TestVerticalBandNoneModeAcrossRequests(t *testing.T) {
	displays := screens(grid900)
	actions := []string{"first-vertical-eighth", "first-vertical-eighth", "last-vertical-sixth", "last-vertical-sixth"}
	s, w := modeSession(t, SubsequentNone, Rect{30, 30, 100, 100}, len(actions), displays)
	runLayouts(t, s, w, displays, actions, actions)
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
			s, a := modeSession(t, SubsequentResize, Rect{10, 10, 100, 100}, 3, []Display{{Frame: tc.bounds, Visible: tc.bounds}})
			for i, want := range tc.want {
				mustPerform(t, s, tc.action)
				if a.frame != want {
					require.FailNowf(t, "test failure", "press %d: got %+v; want %+v", i+1, a.frame, want)
				}
			}
		})
	}
}
