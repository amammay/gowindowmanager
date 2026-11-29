package main

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWindowDragGeometrySelectsSource(t *testing.T) {
	initial := Rect{X: 100, Y: 100, Width: 400, Height: 300}
	initialServer := Rect{X: 100, Y: 100, Width: 400, Height: 300}
	server := Rect{X: 200, Y: 150, Width: 400, Height: 300}
	ax := Rect{X: 0, Y: 0, Width: 1, Height: 1}
	axFrame := func() (Rect, bool) { return ax, true }

	t.Run("server frames when both valid", func(t *testing.T) {
		g, ok := newWindowDragGeometry(&initial, &initialServer, &server, axFrame)
		require.Falsef(t, !ok || g.currentFrame != server || *g.initialFrame != initialServer, "got %+v ok=%v, want server frames", g, ok)
		require.Truef(t, g.isMoving(), "server move not seen as moving")
	})
	t.Run("AX when the server frame is missing", func(t *testing.T) {
		g, ok := newWindowDragGeometry(&initial, &initialServer, nil, axFrame)
		require.Falsef(t, !ok || g.currentFrame != ax || *g.initialFrame != initial, "got %+v ok=%v, want AX frames", g, ok)
	})
	t.Run("AX when the server frame is empty", func(t *testing.T) {
		empty := Rect{X: 200, Y: 150}
		g, ok := newWindowDragGeometry(&initial, &initialServer, &empty, axFrame)
		require.Falsef(t, !ok || g.currentFrame != ax, "got %+v ok=%v, want AX frames", g, ok)
	})
	t.Run("AX empty frame is still accepted", func(t *testing.T) {
		zero := Rect{X: 5, Y: 5}
		g, ok := newWindowDragGeometry(&initial, nil, nil, func() (Rect, bool) { return zero, true })
		require.Falsef(t, !ok || g.currentFrame != zero, "got %+v ok=%v, want the AX frame", g, ok)
	})
	t.Run("no frame at all", func(t *testing.T) {
		{
			_, ok := newWindowDragGeometry(&initial, nil, nil, func() (Rect, bool) { return Rect{}, false })
			require.Falsef(t, ok, "geometry built without any frame")
		}
	})
	t.Run("server initial frame is used even when the AX initial is nil", func(t *testing.T) {
		g, ok := newWindowDragGeometry(nil, &initialServer, &server, axFrame)
		require.Falsef(t, !ok || *g.initialFrame != initialServer, "got %+v ok=%v, want the server initial frame", g, ok)
	})
	t.Run("AX without an initial frame is never moving or restored", func(t *testing.T) {
		g, ok := newWindowDragGeometry(nil, nil, nil, func() (Rect, bool) { return server, true })
		require.Truef(t, ok, "no geometry")
		if !g.isResizing() || g.isMoving() || g.movedWithoutResizing() {
			require.FailNowf(t, "test failure", "nil initial: resizing=%v moving=%v moved=%v", g.isResizing(), g.isMoving(), g.movedWithoutResizing())
		}
	})
}

func TestWindowDragGeometryClassification(t *testing.T) {
	initial := Rect{X: 100, Y: 100, Width: 400, Height: 300}
	geo := func(cur Rect) windowDragGeometry {
		g, ok := newWindowDragGeometry(&initial, nil, nil, func() (Rect, bool) { return cur, true })
		require.Truef(t, ok, "no geometry for %v", cur)
		return g
	}
	tests := []struct {
		name                         string
		cur                          Rect
		resizing, moving, movedNoRsz bool
	}{
		{"unchanged", initial, false, false, false},
		{"move keeps size", Rect{X: 200, Y: 150, Width: 400, Height: 300}, false, true, true},
		{"resize from the bottom right", Rect{X: 100, Y: 100, Width: 500, Height: 400}, true, false, false},
		{"resize from the right edge", Rect{X: 100, Y: 100, Width: 500, Height: 300}, true, false, false},
		{"size change with one shared edge is a move", Rect{X: 200, Y: 150, Width: 300, Height: 200}, false, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := geo(tt.cur)
			if g.isResizing() != tt.resizing || g.isMoving() != tt.moving || g.movedWithoutResizing() != tt.movedNoRsz {
				require.FailNowf(t, "test failure", "resizing=%v moving=%v moved=%v, want %v %v %v", g.isResizing(), g.isMoving(), g.movedWithoutResizing(), tt.resizing, tt.moving, tt.movedNoRsz)
			}
		})
	}
}

func TestNumSharedEdges(t *testing.T) {
	base := Rect{X: 100, Y: 100, Width: 400, Height: 300}
	tests := []struct {
		name string
		b    Rect
		want int
	}{
		{"identical", base, 4},
		{"same origin, narrower", Rect{X: 100, Y: 100, Width: 200, Height: 300}, 3},
		{"same origin and size shifted by one", Rect{X: 101, Y: 100, Width: 400, Height: 300}, 2},
		{"disjoint", Rect{X: 0, Y: 0, Width: 10, Height: 10}, 0},
		{"negative width normalizes to the same edges", Rect{X: 500, Y: 100, Width: -400, Height: 300}, 4},
		{"exact equality, not a tolerance", Rect{X: 100 + 1e-12, Y: 100, Width: 400, Height: 300}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			{
				got := numSharedEdges(base, tt.b)
				require.Equalf(t, tt.want, got, "numSharedEdges = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestReleasedMovement(t *testing.T) {
	at := func(x, y float64) Rect { return Rect{X: x, Y: y, Width: 400, Height: 300} }
	server := func(r Rect) *Rect { return &r }
	tests := []struct {
		name          string
		initialAX     Rect
		initialServer Rect
		ax            Rect
		server        *Rect
		want          bool
	}{
		{"server moved without resizing", at(100, 100), at(100, 100), at(100, 100), server(at(200, 150)), true},
		{"persistent difference between sources is not movement", at(100, 100), at(100, 100), at(200, 150), server(at(100, 100)), false},
		{"AX catches up after a stale mouse-down read", at(100, 100), at(200, 150), at(200, 150), server(at(200, 150)), true},
		{"no server frame and AX moved", at(100, 100), at(100, 100), at(200, 150), nil, false},
		{"nothing moved", at(100, 100), at(100, 100), at(100, 100), server(at(100, 100)), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			{
				got := releasedMovement(tt.initialAX, tt.initialServer, tt.ax, tt.server)
				require.Equalf(t, tt.want, got, "releasedMovement = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDragRestorePlacement(t *testing.T) {
	t.Run("reference cursor maps the grab point onto the current frame", func(t *testing.T) {
		initial := Rect{X: 100, Y: 100, Width: 400, Height: 300}
		current := Rect{X: 200, Y: 150, Width: 400, Height: 300}
		got := dragReferenceCursor(current, &initial, &snapPoint{X: 150, Y: 110}, snapPoint{X: -1, Y: -1})
		require.Equalf(t, snapPoint{X: 250, Y: 160}, got, "reference cursor = %v, want 250,160", got)
	})
	t.Run("reference cursor falls back without both references", func(t *testing.T) {
		fallback := snapPoint{X: 9, Y: 8}
		{
			got := dragReferenceCursor(Rect{}, nil, &snapPoint{}, fallback)
			require.Equalf(t, fallback, got, "reference cursor = %v, want fallback", got)
		}
		{
			got := dragReferenceCursor(Rect{}, &Rect{}, nil, fallback)
			require.Equalf(t, fallback, got, "reference cursor = %v, want fallback", got)
		}
	})

	current := Rect{X: 100, Y: 50, Width: 1000, Height: 300}
	size := snapDragSize{Width: 600, Height: 300}
	tests := []struct {
		name   string
		cursor *snapPoint
		wantX  float64
	}{
		{"no cursor keeps the origin", nil, 100},
		{"grab near the left keeps the origin", &snapPoint{X: 110}, 100},
		{"grab at the right moves as far as needed", &snapPoint{X: 950}, 382},
		{"grab in the middle of the window", &snapPoint{X: 1000}, 432},
		{"shift is capped at the width difference", &snapPoint{X: 1100}, 500},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := dragRestoreFrame(current, size, tt.cursor)
			require.Falsef(t, got.X != tt.wantX || got.Y != 50 || got.Width != 600 || got.Height != 300, "frame = %+v, want x=%v with size 600x300", got, tt.wantX)
		})
	}
}

// animationRectNear is WindowAnimationGeometry.near with a tolerance.
func animationRectNear(a, b Rect, tolerance float64) bool {
	return animationRectValid(a) && animationRectValid(b) &&
		math.Abs(a.X-b.X) <= tolerance && math.Abs(a.Y-b.Y) <= tolerance &&
		math.Abs(a.Width-b.Width) <= tolerance && math.Abs(a.Height-b.Height) <= tolerance
}

// releasedMovement is WindowDragGeometry.releasedMovement, which nothing in
// upstream or this port calls; it is kept here with its test. The two mouse-down
// reads may straddle the first native movement, so AX catching up to the
// server still counts, but a difference that persists between the two sources
// does not.
func releasedMovement(initialAX, initialServer, ax Rect, server *Rect) bool {
	if serverGeometry, ok := newWindowDragGeometry(&initialAX, &initialServer, server, noAccessibilityFrame); ok && serverGeometry.movedWithoutResizing() {
		return true
	}
	if server == nil || !animationRectNear(ax, *server, 1) || animationRectNear(initialAX, ax, 1) {
		return false
	}
	axGeometry, ok := newWindowDragGeometry(&initialAX, nil, nil, func() (Rect, bool) { return ax, true })
	return ok && axGeometry.movedWithoutResizing()
}

func noAccessibilityFrame() (Rect, bool) { return Rect{}, false }
