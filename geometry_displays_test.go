package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOrderedDisplaysUsesVerticalBandDefault(t *testing.T) {
	left := Display{Frame: Rect{X: 0, Y: 100, Width: 100, Height: 100}}
	wide := Display{Frame: Rect{X: 40, Y: 100, Width: 400, Height: 100}}
	above := Display{Frame: Rect{X: 150, Y: 0, Width: 80, Height: 80}}
	require.Equal(t, []Display{above, left, wide}, OrderedDisplays([]Display{left, wide, above}))
}

func TestDisplayOrderingTransfersAndSpecificDisplay(t *testing.T) {
	screens := []Display{
		{Frame: Rect{X: 0, Y: 0, Width: 1000, Height: 800}, Visible: Rect{X: 0, Y: 20, Width: 1000, Height: 760}},
		{Frame: Rect{X: 1000, Y: 0, Width: 1440, Height: 900}, Visible: Rect{X: 1000, Y: 30, Width: 1440, Height: 850}},
	}
	window := Rect{X: 0, Y: 20, Width: 500, Height: 380}
	got, err := Placement(window, screens, 0, "next-display")
	require.NoError(t, err)
	require.Equalf(t, Rect{X: 1000, Y: 30, Width: 500, Height: 380}, got, "corner transfer: %#v", got)
	got, err = Placement(Rect{X: 0, Y: 20, Width: 1000, Height: 760}, screens, 0, "next-display")
	require.NoError(t, err)
	require.Equalf(t, Rect{X: 1000, Y: 30, Width: 1440, Height: 850}, got, "maximize transfer: %#v", got)
	got, err = Placement(Rect{X: 1000, Y: 30, Width: 1440, Height: 850}, screens, 0, "display-one")
	require.NoError(t, err)
	require.Equalf(t, Rect{X: 0, Y: 20, Width: 1000, Height: 760}, got, "specific display transfer: %#v", got)
	{
		_, err = Placement(window, screens, 0, "display-three")
		require.Error(t, err, "missing display should be an error")
	}
	{
		got := transferRect(window, Rect{}, screens[1].Visible, 4)
		require.Equalf(t, window, got, "empty source frame changed window: %#v", got)
	}
	portrait := Rect{X: 2440, Y: 0, Width: 900, Height: 1440}
	got = transferRect(Rect{X: 0, Y: 0, Width: 720, Height: 900}, Rect{X: 0, Y: 0, Width: 1440, Height: 900}, portrait, 4)
	if got.Y != 270 || got.Height != 900 {
		t.Fatalf("orientation transfer: %#v", got)
	}
}

func TestDisplayTransfersUseConfiguredOrdering(t *testing.T) {
	a := Display{Frame: Rect{X: 0, Y: 100, Width: 100, Height: 100}, Visible: Rect{X: 0, Y: 100, Width: 100, Height: 100}}
	b := Display{Frame: Rect{X: 40, Y: 100, Width: 400, Height: 100}, Visible: Rect{X: 40, Y: 100, Width: 400, Height: 100}}
	c := Display{Frame: Rect{X: 150, Y: 0, Width: 80, Height: 80}, Visible: Rect{X: 150, Y: 0, Width: 80, Height: 80}}
	displays := []Display{a, b, c}
	window := Rect{X: 10, Y: 110, Width: 20, Height: 20}
	for _, tc := range []struct {
		name     string
		ordering int
		next     Display
		previous Display
		indexed  Display
	}{{"mid x", screenOrderingMidX, c, b, c}, {"min x", screenOrderingMinX, b, c, b}, {"y then min x", screenOrderingYThenMinX, b, c, a}} {
		t.Run(tc.name, func(t *testing.T) {
			for _, route := range []struct {
				action string
				dest   Display
			}{{"next-display", tc.next}, {"previous-display", tc.previous}, {"display-two", tc.indexed}} {
				got, err := PlacementWithScreenOrdering(window, displays, 0, route.action, tc.ordering)
				require.NoErrorf(t, err, "ordering %d %s: %v", tc.ordering, route.action, err)
				want := transferRect(window, a.Visible, route.dest.Visible, 4)
				assert.Equalf(t, want, got, "ordering %d %s = %+v, want %+v", tc.ordering, route.action, got, want)
			}
		})
	}
	defaultGot, err := Placement(window, displays, 0, "next-display")
	require.NoError(t, err)
	configuredDefault, err := PlacementWithScreenOrdering(window, displays, 0, "next-display", screenOrderingYThenMinX)
	if err != nil || defaultGot != configuredDefault {
		t.Fatalf("default transfer %+v differs from configured default %+v, err=%v", defaultGot, configuredDefault, err)
	}
}

func TestDisplayOrderingPicksFirstOrderedContainingDisplay(t *testing.T) {
	primary := Display{Frame: Rect{1000, 0, 100, 100}, Visible: Rect{1000, 0, 100, 100}}
	first := Display{Frame: Rect{20, 0, 100, 100}, Visible: Rect{20, 0, 100, 100}}
	second := Display{Frame: Rect{0, 0, 100, 100}, Visible: Rect{0, 10, 100, 90}}
	displays := []Display{primary, first, second}
	window := Rect{30, 20, 20, 20}
	for _, order := range []int{screenOrderingMidX, screenOrderingMinX, screenOrderingYThenMinX} {
		got, err := PlacementWithScreenOrdering(window, displays, 0, "left-half", order)
		require.NoError(t, err)
		// The window lies inside both overlapping displays; the first ordered one wins.
		{
			want := (Rect{0, 10, 50, 90})
			assert.Equalf(t, want, got, "ordering %d selected %+v; want %+v", order, got, want)
		}
	}
}
