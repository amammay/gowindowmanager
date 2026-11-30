package snapdrag

import (
	"testing"

	"github.com/amammay/gowindowmanager/internal/geometry"
	"github.com/stretchr/testify/require"
)

func TestScreenFramesToCocoaPrimaryAndOffsets(t *testing.T) {
	t.Run("display above and left of the primary", func(t *testing.T) {
		frames := []geometry.Rect{
			{X: 0, Y: 0, Width: 1000, Height: 800},
			{X: 0, Y: -600, Width: 1200, Height: 600},
			{X: -1280, Y: 0, Width: 1280, Height: 800},
		}
		got, top := ScreenFramesToCocoa(frames, 0)
		require.Equal(t, 800.0, top)
		require.Equal(t, geometry.Rect{X: 0, Y: 800, Width: 1200, Height: 600}, got[1])
		require.Equal(t, geometry.Rect{X: -1280, Y: 0, Width: 1280, Height: 800}, got[2])
	})
	t.Run("the primary is the top edge wherever it sits", func(t *testing.T) {
		frames := []geometry.Rect{
			{X: 0, Y: -800, Width: 1000, Height: 800},
			{X: 0, Y: 0, Width: 1000, Height: 800},
			{X: 0, Y: 800, Width: 1000, Height: 600},
		}
		got, top := ScreenFramesToCocoa(frames, 1)
		require.Equal(t, 800.0, top)
		require.Equal(t, 800.0, got[0].Y)
		require.Equal(t, -600.0, got[2].Y)
		require.Equal(t, geometry.Rect{X: 0, Y: 0, Width: 1000, Height: 800}, got[1])
	})
	t.Run("an out-of-range primary falls back to the first display", func(t *testing.T) {
		frames := []geometry.Rect{{X: 0, Y: 0, Width: 1000, Height: 800}}
		_, top := ScreenFramesToCocoa(frames, 7)
		require.Equal(t, 800.0, top)
	})
}
