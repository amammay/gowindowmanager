package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSnapDragFullScreenIgnoresGestureOnItsDisplay(t *testing.T) {
	f := newDragFixture(previewOnly)
	window := Rect{X: 0, Y: 0, Width: 1000, Height: 800}
	displays := []Rect{{X: 0, Y: 0, Width: 1000, Height: 800}, {X: 1000, Y: 0, Width: 1000, Height: 800}}
	f.m.SetFullScreenGate(newFullScreenSnapGate(true, &window, displays))

	// A gesture that starts on the fullscreen display is left alone.
	f.send(dragDown(500, 400, 1.00))
	f.send(dragDragged(520, 410, 1.02))
	f.send(dragUp(520, 410, 1.04))
	f.expect(t)

	// One that starts on the other display is tracked as usual.
	f.send(dragDown(1500, 400, 2.00))
	f.expect(t, "lookup 1500,400 eid=0")
	f.moveTo(Rect{X: 1520, Y: 400, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 2.02))
	f.expect(t, "resolve 300,160 prior=none")
}

func TestSnapDragFullScreenResetsHeldGesture(t *testing.T) {
	f := newDragFixture(previewOnly)
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")
	f.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 1.02))
	f.expect(t, "resolve 300,160 prior=none")
	f.send(dragDragged(520, 160, 1.04))
	f.expect(t, "resolve 520,160 prior=none", "show rightHalf")

	// The window goes fullscreen with the release lost. The next mouse-down
	// on its display ends the held gesture, which hides the preview.
	window := Rect{X: 0, Y: 0, Width: 1000, Height: 800}
	f.m.SetFullScreenGate(newFullScreenSnapGate(true, &window, []Rect{{X: 0, Y: 0, Width: 1000, Height: 800}}))
	f.send(dragDown(500, 400, 1.10))
	f.expect(t, "hide")
	if f.m.nativeGesture.held || f.m.currentSnapArea != nil {
		require.FailNowf(t, "test failure", "held=%v currentSnapArea=%v after reset", f.m.nativeGesture.held, f.m.currentSnapArea)
	}

	// The remaining events of that gesture are ignored, and so is a mouse-down
	// without a location while fullscreen.
	f.send(dragDragged(520, 170, 1.12))
	f.send(dragUp(520, 170, 1.14))
	f.send(snapDragEvent{Kind: snapDragDown, Timestamp: 1.16})
	f.expect(t)
}

func TestFullScreenSnapGate(t *testing.T) {
	two := []Rect{{X: 0, Y: 0, Width: 1000, Height: 800}, {X: 1000, Y: 0, Width: 1000, Height: 800}}
	one := two[:1]
	at := func(x, y float64) *snapPoint { return &snapPoint{X: x, Y: y} }
	on := func(r Rect) *Rect { return &r }

	t.Run("not fullscreen ignores nothing", func(t *testing.T) {
		g := newFullScreenSnapGate(false, on(two[0]), two)
		require.Falsef(t, g.ignoresGesture(at(500, 400)) || g.ignoresGesture(nil) || g.suspendsListening || g.displayFrame != nil, "inactive gate: %+v", g)
	})
	t.Run("fullscreen on one of two displays", func(t *testing.T) {
		g := newFullScreenSnapGate(true, on(Rect{X: 1100, Y: 100, Width: 300, Height: 300}), two)
		require.Falsef(t, g.displayFrame == nil || *g.displayFrame != two[1] || g.suspendsListening, "gate = %+v", g)
		require.Falsef(t, !g.ignoresGesture(at(1500, 400)) || g.ignoresGesture(at(500, 400)), "gesture on the fullscreen display should be ignored and the other display kept")
	})
	t.Run("the edge at maxX is outside its display", func(t *testing.T) {
		g := newFullScreenSnapGate(true, on(two[0]), two)
		require.Falsef(t, g.ignoresGesture(at(1000, 400)), "maxX edge counted as inside the display")
	})
	t.Run("one display suspends listening", func(t *testing.T) {
		g := newFullScreenSnapGate(true, on(one[0]), one)
		require.Falsef(t, !g.suspendsListening || !g.ignoresGesture(at(500, 400)), "gate = %+v", g)
	})
	t.Run("unknown window frame ignores everything and suspends", func(t *testing.T) {
		g := newFullScreenSnapGate(true, nil, two)
		require.Falsef(t, g.displayFrame != nil || !g.suspendsListening || !g.ignoresGesture(at(500, 400)), "gate = %+v", g)
	})
	t.Run("gesture without a location is ignored", func(t *testing.T) {
		g := newFullScreenSnapGate(true, on(two[0]), two)
		require.Truef(t, g.ignoresGesture(nil), "location-less gesture not ignored")
	})
	t.Run("the display with the largest overlap wins", func(t *testing.T) {
		d, ok := fullScreenDisplayContaining(on(Rect{X: 900, Y: 0, Width: 400, Height: 800}), two)
		require.Falsef(t, !ok || d != two[1], "display = %+v ok=%v, want the second display", d, ok)
	})
	t.Run("an empty window frame has no display", func(t *testing.T) {
		{
			_, ok := fullScreenDisplayContaining(on(Rect{X: 10, Y: 10}), two)
			require.Falsef(t, ok, "empty window matched a display")
		}
	})
}
