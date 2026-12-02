package snapdrag

import (
	"github.com/amammay/gowindowmanager/internal/geometry"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFullScreenSnapGate(t *testing.T) {
	two := []geometry.Rect{{X: 0, Y: 0, Width: 1000, Height: 800}, {X: 1000, Y: 0, Width: 1000, Height: 800}}
	one := two[:1]
	at := func(x, y float64) *geometry.Point { return &geometry.Point{X: x, Y: y} }
	on := func(r geometry.Rect) *geometry.Rect { return &r }

	t.Run("not fullscreen ignores nothing", func(t *testing.T) {
		g := NewFullScreenGate(false, on(two[0]), two)
		if g.IgnoresGesture(at(500, 400)) || g.IgnoresGesture(nil) || g.SuspendsListening || g.displayFrame != nil {
			t.Fatalf("inactive gate: %+v", g)
		}
	})
	t.Run("fullscreen on one of two displays", func(t *testing.T) {
		g := NewFullScreenGate(true, on(geometry.Rect{X: 1100, Y: 100, Width: 300, Height: 300}), two)
		if g.displayFrame == nil || *g.displayFrame != two[1] || g.SuspendsListening {
			t.Fatalf("gate = %+v", g)
		}
		if !g.IgnoresGesture(at(1500, 400)) || g.IgnoresGesture(at(500, 400)) {
			t.Fatalf("gesture on the fullscreen display should be ignored and the other display kept")
		}
	})
	t.Run("the edge at maxX is outside its display", func(t *testing.T) {
		g := NewFullScreenGate(true, on(two[0]), two)
		require.Falsef(t, g.IgnoresGesture(at(1000, 400)), "maxX edge counted as inside the display")
	})
	t.Run("one display suspends listening", func(t *testing.T) {
		g := NewFullScreenGate(true, on(one[0]), one)
		if !g.SuspendsListening || !g.IgnoresGesture(at(500, 400)) {
			t.Fatalf("gate = %+v", g)
		}
	})
	t.Run("unknown window frame ignores everything and suspends", func(t *testing.T) {
		g := NewFullScreenGate(true, nil, two)
		if g.displayFrame != nil || !g.SuspendsListening || !g.IgnoresGesture(at(500, 400)) {
			t.Fatalf("gate = %+v", g)
		}
	})
	t.Run("gesture without a location is ignored", func(t *testing.T) {
		g := NewFullScreenGate(true, on(two[0]), two)
		require.Truef(t, g.IgnoresGesture(nil), "location-less gesture not ignored")
	})
	t.Run("the display with the largest overlap wins", func(t *testing.T) {
		d, ok := DisplayContaining(on(geometry.Rect{X: 900, Y: 0, Width: 400, Height: 800}), two)
		if !ok || d != two[1] {
			t.Fatalf("display = %+v ok=%v, want the second display", d, ok)
		}
	})
	t.Run("an empty window frame has no display", func(t *testing.T) {
		_, ok := DisplayContaining(on(geometry.Rect{X: 10, Y: 10}), two)
		require.Falsef(t, ok, "empty window matched a display")
	})
}
