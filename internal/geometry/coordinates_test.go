package geometry

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRectFlipYWithPrimaryTop(t *testing.T) {
	// A top-left rect at y 25 with height 200 on a 900 point primary display
	// spans y 25..225 from the top, which is y 675..875 from the bottom.
	r := Rect{0, 25, 100, 200}
	flipped := r.FlipY(900)
	expectRect(t, "flip", flipped, Rect{0, 675, 100, 200})
	expectRect(t, "flip twice", flipped.FlipY(900), r)
}

func TestRectFlipYPreservesOffsetAndSize(t *testing.T) {
	r := Rect{12, 34, 56, 78}
	{
		got := r.FlipY(900).FlipY(900)
		require.Equalf(t, r, got, "flip twice = %+v, want %+v", got, r)
	}
	{
		got := r.FlipY(900)
		require.Equalf(t, Rect{12, 788, 56, 78}, got, "flip = %+v", got)
	}
}

func TestPointFlipY(t *testing.T) {
	for _, tc := range []struct {
		name  string
		point Point
		top   float64
		want  Point
	}{
		{"primary display", Point{10, 20}, 800, Point{10, 780}},
		{"above primary", Point{100, -100}, 800, Point{100, 900}},
		{"negative top", Point{-20, -100}, -50, Point{-20, 50}},
		{"fractional", Point{0.25, 20.5}, 800.5, Point{0.25, 780}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			flipped := tc.point.FlipY(tc.top)
			require.Equal(t, tc.want, flipped)
			require.Equal(t, tc.point, flipped.FlipY(tc.top))
		})
	}
}
