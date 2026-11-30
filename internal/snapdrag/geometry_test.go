package snapdrag

import (
	"github.com/amammay/gowindowmanager/internal/geometry"
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWindowDragGeometrySelectsSource(t *testing.T) {
	initial := geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300}
	initialServer := geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300}
	server := geometry.Rect{X: 200, Y: 150, Width: 400, Height: 300}
	ax := geometry.Rect{X: 0, Y: 0, Width: 1, Height: 1}
	axFrame := func() (geometry.Rect, bool) { return ax, true }

	t.Run("server frames when both valid", func(t *testing.T) {
		g, ok := NewWindowDragGeometry(&initial, &initialServer, &server, axFrame)
		require.Falsef(t, !ok || g.CurrentFrame != server || *g.InitialFrame != initialServer, "got %+v ok=%v, want server frames", g, ok)
		require.Truef(t, g.IsMoving(), "server move not seen as moving")
	})
	t.Run("AX when the server frame is missing", func(t *testing.T) {
		g, ok := NewWindowDragGeometry(&initial, &initialServer, nil, axFrame)
		require.Falsef(t, !ok || g.CurrentFrame != ax || *g.InitialFrame != initial, "got %+v ok=%v, want AX frames", g, ok)
	})
	t.Run("AX when the server frame is empty", func(t *testing.T) {
		empty := geometry.Rect{X: 200, Y: 150}
		g, ok := NewWindowDragGeometry(&initial, &initialServer, &empty, axFrame)
		require.Falsef(t, !ok || g.CurrentFrame != ax, "got %+v ok=%v, want AX frames", g, ok)
	})
	t.Run("AX empty frame is still accepted", func(t *testing.T) {
		zero := geometry.Rect{X: 5, Y: 5}
		g, ok := NewWindowDragGeometry(&initial, nil, nil, func() (geometry.Rect, bool) { return zero, true })
		require.Falsef(t, !ok || g.CurrentFrame != zero, "got %+v ok=%v, want the AX frame", g, ok)
	})
	t.Run("no frame at all", func(t *testing.T) {
		{
			_, ok := NewWindowDragGeometry(&initial, nil, nil, func() (geometry.Rect, bool) { return geometry.Rect{}, false })
			require.Falsef(t, ok, "geometry built without any frame")
		}
	})
	t.Run("server initial frame is used even when the AX initial is nil", func(t *testing.T) {
		g, ok := NewWindowDragGeometry(nil, &initialServer, &server, axFrame)
		require.Falsef(t, !ok || *g.InitialFrame != initialServer, "got %+v ok=%v, want the server initial frame", g, ok)
	})
	t.Run("AX without an initial frame is never moving or restored", func(t *testing.T) {
		g, ok := NewWindowDragGeometry(nil, nil, nil, func() (geometry.Rect, bool) { return server, true })
		require.Truef(t, ok, "no geometry")
		if !g.IsResizing() || g.IsMoving() || g.MovedWithoutResizing() {
			require.FailNowf(t, "test failure", "nil initial: resizing=%v moving=%v moved=%v", g.IsResizing(), g.IsMoving(), g.MovedWithoutResizing())
		}
	})
}

func TestWindowDragGeometryClassification(t *testing.T) {
	initial := geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300}
	geo := func(cur geometry.Rect) WindowDragGeometry {
		g, ok := NewWindowDragGeometry(&initial, nil, nil, func() (geometry.Rect, bool) { return cur, true })
		require.Truef(t, ok, "no geometry for %v", cur)
		return g
	}
	tests := []struct {
		name                         string
		cur                          geometry.Rect
		resizing, moving, movedNoRsz bool
	}{
		{"unchanged", initial, false, false, false},
		{"move keeps size", geometry.Rect{X: 200, Y: 150, Width: 400, Height: 300}, false, true, true},
		{"resize from the bottom right", geometry.Rect{X: 100, Y: 100, Width: 500, Height: 400}, true, false, false},
		{"resize from the right edge", geometry.Rect{X: 100, Y: 100, Width: 500, Height: 300}, true, false, false},
		{"size change with one shared edge is a move", geometry.Rect{X: 200, Y: 150, Width: 300, Height: 200}, false, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := geo(tt.cur)
			if g.IsResizing() != tt.resizing || g.IsMoving() != tt.moving || g.MovedWithoutResizing() != tt.movedNoRsz {
				require.FailNowf(t, "test failure", "resizing=%v moving=%v moved=%v, want %v %v %v", g.IsResizing(), g.IsMoving(), g.MovedWithoutResizing(), tt.resizing, tt.moving, tt.movedNoRsz)
			}
		})
	}
}

func TestReleasedMovement(t *testing.T) {
	at := func(x, y float64) geometry.Rect { return geometry.Rect{X: x, Y: y, Width: 400, Height: 300} }
	server := func(r geometry.Rect) *geometry.Rect { return &r }
	tests := []struct {
		name          string
		initialAX     geometry.Rect
		initialServer geometry.Rect
		ax            geometry.Rect
		server        *geometry.Rect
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
		initial := geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300}
		current := geometry.Rect{X: 200, Y: 150, Width: 400, Height: 300}
		got := ReferenceCursor(current, &initial, &geometry.Point{X: 150, Y: 110}, geometry.Point{X: -1, Y: -1})
		require.Equalf(t, geometry.Point{X: 250, Y: 160}, got, "reference cursor = %v, want 250,160", got)
	})
	t.Run("reference cursor falls back without both references", func(t *testing.T) {
		fallback := geometry.Point{X: 9, Y: 8}
		{
			got := ReferenceCursor(geometry.Rect{}, nil, &geometry.Point{}, fallback)
			require.Equalf(t, fallback, got, "reference cursor = %v, want fallback", got)
		}
		{
			got := ReferenceCursor(geometry.Rect{}, &geometry.Rect{}, nil, fallback)
			require.Equalf(t, fallback, got, "reference cursor = %v, want fallback", got)
		}
	})

	current := geometry.Rect{X: 100, Y: 50, Width: 1000, Height: 300}
	size := Size{Width: 600, Height: 300}
	tests := []struct {
		name   string
		cursor *geometry.Point
		wantX  float64
	}{
		{"no cursor keeps the origin", nil, 100},
		{"grab near the left keeps the origin", &geometry.Point{X: 110}, 100},
		{"grab at the right moves as far as needed", &geometry.Point{X: 950}, 382},
		{"grab in the middle of the window", &geometry.Point{X: 1000}, 432},
		{"shift is capped at the width difference", &geometry.Point{X: 1100}, 500},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := RestoreFrame(current, size, tt.cursor)
			require.Falsef(t, got.X != tt.wantX || got.Y != 50 || got.Width != 600 || got.Height != 300, "frame = %+v, want x=%v with size 600x300", got, tt.wantX)
		})
	}
}

// animationRectNear is WindowAnimationGeometry.near with a tolerance.
func animationRectNear(a, b geometry.Rect, tolerance float64) bool {
	return a.IsValid() && b.IsValid() &&
		math.Abs(a.X-b.X) <= tolerance && math.Abs(a.Y-b.Y) <= tolerance &&
		math.Abs(a.Width-b.Width) <= tolerance && math.Abs(a.Height-b.Height) <= tolerance
}

// releasedMovement is WindowDragGeometry.releasedMovement, which nothing in
// upstream or this port calls; it is kept here with its test. The two mouse-down
// reads may straddle the first native movement, so AX catching up to the
// server still counts, but a difference that persists between the two sources
// does not.
func releasedMovement(initialAX, initialServer, ax geometry.Rect, server *geometry.Rect) bool {
	if serverGeometry, ok := NewWindowDragGeometry(&initialAX, &initialServer, server, noAccessibilityFrame); ok && serverGeometry.MovedWithoutResizing() {
		return true
	}
	if server == nil || !animationRectNear(ax, *server, 1) || animationRectNear(initialAX, ax, 1) {
		return false
	}
	axGeometry, ok := NewWindowDragGeometry(&initialAX, nil, nil, func() (geometry.Rect, bool) { return ax, true })
	return ok && axGeometry.MovedWithoutResizing()
}

func noAccessibilityFrame() (geometry.Rect, bool) { return geometry.Rect{}, false }

func TestConstrainFrameToBounds(t *testing.T) {
	// The bounds run from y 25 to y 800, as a visible frame below a menu bar.
	bounds := geometry.Rect{X: 0, Y: 25, Width: 1000, Height: 775}
	cases := []struct {
		name  string
		frame geometry.Rect
		gap   float64
		want  geometry.Rect
	}{
		{"inside is unchanged", geometry.Rect{X: 100, Y: 100, Width: 200, Height: 200}, 0, geometry.Rect{X: 100, Y: 100, Width: 200, Height: 200}},
		{"left overflow moves to the left edge", geometry.Rect{X: -50, Y: 100, Width: 200, Height: 200}, 0, geometry.Rect{X: 0, Y: 100, Width: 200, Height: 200}},
		{"left overflow ignores the gap", geometry.Rect{X: -50, Y: 100, Width: 200, Height: 200}, 10, geometry.Rect{X: 0, Y: 100, Width: 200, Height: 200}},
		{"right overflow moves inside", geometry.Rect{X: 900, Y: 100, Width: 200, Height: 200}, 0, geometry.Rect{X: 800, Y: 100, Width: 200, Height: 200}},
		{"right overflow keeps the gap", geometry.Rect{X: 900, Y: 100, Width: 200, Height: 200}, 10, geometry.Rect{X: 790, Y: 100, Width: 200, Height: 200}},
		{"bottom overflow moves up and ignores the gap", geometry.Rect{X: 100, Y: 700, Width: 200, Height: 200}, 10, geometry.Rect{X: 100, Y: 600, Width: 200, Height: 200}},
		{"top overflow uses the gap", geometry.Rect{X: 100, Y: 0, Width: 200, Height: 200}, 10, geometry.Rect{X: 100, Y: 35, Width: 200, Height: 200}},
		{"top overflow without a gap", geometry.Rect{X: 100, Y: 0, Width: 200, Height: 200}, 0, geometry.Rect{X: 100, Y: 25, Width: 200, Height: 200}},
		{"both edges overflow", geometry.Rect{X: 950, Y: 760, Width: 200, Height: 200}, 5, geometry.Rect{X: 795, Y: 600, Width: 200, Height: 200}},
		{"a window wider than the bounds favours the far right edge", geometry.Rect{X: 50, Y: 100, Width: 1200, Height: 100}, 0, geometry.Rect{X: -200, Y: 100, Width: 1200, Height: 100}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			{
				got := ConstrainFrameToBounds(tc.frame, bounds, tc.gap)
				require.Equalf(t, tc.want, got, "constrained = %+v, want %+v", got, tc.want)
			}
		})
	}
	nonFinite := geometry.Rect{X: math.Inf(1), Y: 1, Width: 100, Height: 100}
	{
		got := ConstrainFrameToBounds(nonFinite, bounds, 0)
		require.Equalf(t, nonFinite, got, "a non-finite frame must be returned unchanged, got %+v", got)
	}
}
