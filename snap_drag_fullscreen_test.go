package main

import (
	"github.com/amammay/gowindowmanager/internal/geometry"
	"github.com/amammay/gowindowmanager/internal/snapdrag"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSnapDragFullScreenIgnoresGestureOnItsDisplay(t *testing.T) {
	f := newDragFixture(previewOnly)
	window := Rect{X: 0, Y: 0, Width: 1000, Height: 800}
	displays := []Rect{{X: 0, Y: 0, Width: 1000, Height: 800}, {X: 1000, Y: 0, Width: 1000, Height: 800}}
	f.m.SetFullScreenGate(snapdrag.NewFullScreenGate(true, (*geometry.Rect)(&window), geometryRects(displays)))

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
	f.m.SetFullScreenGate(snapdrag.NewFullScreenGate(true, (*geometry.Rect)(&window), []geometry.Rect{{X: 0, Y: 0, Width: 1000, Height: 800}}))
	f.send(dragDown(500, 400, 1.10))
	f.expect(t, "hide")
	if f.m.nativeGesture.Held || f.m.currentSnapArea != nil {
		require.FailNowf(t, "test failure", "held=%v currentSnapArea=%v after reset", f.m.nativeGesture.Held, f.m.currentSnapArea)
	}

	// The remaining events of that gesture are ignored, and so is a mouse-down
	// without a location while fullscreen.
	f.send(dragDragged(520, 170, 1.12))
	f.send(dragUp(520, 170, 1.14))
	f.send(snapdrag.Event{Kind: snapdrag.KindDown, Timestamp: 1.16})
	f.expect(t)
}

// geometryRects converts display frames to the shared geometry rectangle.
func geometryRects(rs []Rect) []geometry.Rect {
	out := make([]geometry.Rect, len(rs))
	for i, r := range rs {
		out[i] = geometry.Rect(r)
	}
	return out
}
