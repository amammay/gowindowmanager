package main

import (
	"testing"
)

func TestCornerThirdRepeatOrderFromEveryStart(t *testing.T) {
	order := []string{"top-left-third", "top-right-third", "bottom-left-third", "bottom-right-third"}
	bounds := Rect{X: -101, Y: 17, Width: 1001, Height: 701}
	displays := []Display{{Frame: bounds, Visible: bounds}}
	for start, action := range order {
		t.Run(action, func(t *testing.T) {
			s, window := modeSession(t, SubsequentResize, Rect{X: -20, Y: 30, Width: 100, Height: 100}, 5, displays)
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
	backend := windowBackend(window, 4, displays)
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

	s, window = modeSession(t, SubsequentNone, Rect{X: 10, Y: 10, Width: 200, Height: 100}, 2, displays)
	want := mustPlacement(t, window.frame, displays, "top-left-third")
	runSequence(t, s, window, []string{"top-left-third", "top-left-third"}, []Rect{want, want})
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
	s, window := modeSession(t, SubsequentResize, Rect{X: 0, Y: 30, Width: 200, Height: 100}, 2, displays)
	runSequence(t, s, window, []string{"bottom-right-third", "bottom-right-third"}, []Rect{
		mustPlacement(t, window.frame, displays, "bottom-right-third"),
		mustPlacement(t, window.frame, displays, "top-left-third"),
	})
	if window.frame.X < display.Visible.X || window.frame.Y < display.Visible.Y || window.frame.maxX() > display.Visible.maxX() || window.frame.maxY() > display.Visible.maxY() {
		t.Fatalf("repeat escaped configured visible frame: %+v", window.frame)
	}
}

func TestCornerThirdActionGroupUsesSelectedRequest(t *testing.T) {
	displays := []Display{{Frame: Rect{Width: 900, Height: 700}, Visible: Rect{Width: 900, Height: 700}}}
	window := fakeState("a", Rect{10, 10, 100, 100})
	backend := windowBackend(window, 3, displays)
	s := newFakeSession(backend, false)
	s.subsequentExecutionMode = SubsequentResize
	s.selectedCycleSizes = 0
	defer s.Close()
	group := Shortcut{Key: "A", Modifiers: []string{"Command"}, Actions: []string{"top-left-third", "bottom-right-third"}}
	for _, action := range []string{"top-left-third", "bottom-right-third", "top-left-third"} {
		mustShortcut(t, s, group)
		if want := mustPlacement(t, window.frame, displays, action); window.frame != want {
			t.Fatalf("group action %s = %+v; want %+v", action, window.frame, want)
		}
	}
}
