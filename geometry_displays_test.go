package main

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBestDisplayOverlapAndPrimaryTie(t *testing.T) {
	ds := []Display{{Frame: Rect{0, 0, 100, 100}, Visible: Rect{0, 0, 100, 100}}, {Frame: Rect{100, 0, 100, 100}, Visible: Rect{100, 0, 100, 100}}}
	// As upstream screenContaining, an exact overlap tie goes to the first ordered display.
	{
		got := BestDisplay(Rect{90, 0, 20, 100}, ds, 1)
		require.Equalf(t, 0, got, "tie chose %d, want first ordered 0", got)
	}
	{
		got := BestDisplay(Rect{500, 0, 20, 100}, ds, 1)
		require.Equalf(t, 1, got, "no overlap chose %d, want primary 1", got)
	}
	{
		got := BestDisplay(Rect{10, 0, 120, 100}, ds, 1)
		require.Equalf(t, 0, got, "largest overlap chose %d, want 0", got)
	}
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
	require.Falsef(t, got.Y != 270 || got.Height != 900, "orientation transfer: %#v", got)
}

func TestDisplayOrderingValuesAndStableTies(t *testing.T) {
	// The same three screens deliberately produce a different first destination
	// for each Rectangle ordering mode.
	a := Display{Frame: Rect{X: 0, Y: 100, Width: 100, Height: 100}, Visible: Rect{X: 0, Y: 100, Width: 100, Height: 100}}
	b := Display{Frame: Rect{X: 40, Y: 100, Width: 400, Height: 100}, Visible: Rect{X: 40, Y: 100, Width: 400, Height: 100}}
	c := Display{Frame: Rect{X: 150, Y: 0, Width: 80, Height: 80}, Visible: Rect{X: 150, Y: 0, Width: 80, Height: 80}}
	displays := []Display{a, b, c}
	for _, tc := range []struct {
		ordering int
		want     []Display
	}{{screenOrderingMidX, []Display{a, c, b}}, {screenOrderingMinX, []Display{a, b, c}}, {screenOrderingYThenMinX, []Display{c, a, b}}} {
		got := OrderedDisplaysByX(displays, tc.ordering)
		for i := range tc.want {
			if got[i].Frame != tc.want[i].Frame {
				assert.Failf(t, "test failure", "ordering %d position %d = %+v, want %+v", tc.ordering, i, got[i].Frame, tc.want[i].Frame)
			}
		}
	}
	{
		got, want := OrderedDisplays(displays), OrderedDisplaysByX(displays, screenOrderingYThenMinX)
		require.Equalf(t, want, got, "default ordering = %+v, want yThenMinX %+v", got, want)
	}

	for _, tc := range []struct {
		ordering int
		tied     []Display
	}{{screenOrderingMidX, []Display{{Frame: Rect{X: 25, Width: 50, Height: 100}}, {Frame: Rect{Width: 100, Height: 100}}}}, {screenOrderingMinX, []Display{{Frame: Rect{Width: 100, Height: 100}}, {Frame: Rect{Width: 50, Height: 100}}}}, {screenOrderingYThenMinX, []Display{{Frame: Rect{Width: 100, Height: 100}}, {Frame: Rect{Width: 50, Height: 100}}}}} {
		got := OrderedDisplaysByX(tc.tied, tc.ordering)
		assert.Falsef(t, got[0].Frame != tc.tied[0].Frame || got[1].Frame != tc.tied[1].Frame, "ordering %d did not preserve input order for a tie: %+v", tc.ordering, got)
	}
}

func TestDisplayTransfersUseConfiguredOrdering(t *testing.T) {
	a := Display{Frame: Rect{X: 0, Y: 100, Width: 100, Height: 100}, Visible: Rect{X: 0, Y: 100, Width: 100, Height: 100}}
	b := Display{Frame: Rect{X: 40, Y: 100, Width: 400, Height: 100}, Visible: Rect{X: 40, Y: 100, Width: 400, Height: 100}}
	c := Display{Frame: Rect{X: 150, Y: 0, Width: 80, Height: 80}, Visible: Rect{X: 150, Y: 0, Width: 80, Height: 80}}
	displays := []Display{a, b, c}
	window := Rect{X: 10, Y: 110, Width: 20, Height: 20}
	for _, tc := range []struct {
		ordering int
		next     Display
		previous Display
		indexed  Display
	}{{screenOrderingMidX, c, b, c}, {screenOrderingMinX, b, c, b}, {screenOrderingYThenMinX, b, c, a}} {
		for _, route := range []struct {
			action string
			dest   Display
		}{{"next-display", tc.next}, {"previous-display", tc.previous}, {"display-two", tc.indexed}} {
			got, err := PlacementWithScreenOrdering(window, displays, 0, route.action, tc.ordering)
			require.NoErrorf(t, err, "ordering %d %s: %v", tc.ordering, route.action, err)
			want := transferRect(window, a.Visible, route.dest.Visible, 4)
			assert.Equalf(t, want, got, "ordering %d %s = %+v, want %+v", tc.ordering, route.action, got, want)
		}
	}
	defaultGot, err := Placement(window, displays, 0, "next-display")
	require.NoError(t, err)
	configuredDefault, err := PlacementWithScreenOrdering(window, displays, 0, "next-display", screenOrderingYThenMinX)
	require.Falsef(t, err != nil || defaultGot != configuredDefault, "default transfer %+v differs from configured default %+v, err=%v", defaultGot, configuredDefault, err)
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

func TestOrderedDisplayIndexDistinguishesMatchingFrames(t *testing.T) {
	displays := []Display{
		{Frame: Rect{0, 0, 100, 100}, Visible: Rect{0, 0, 100, 100}},
		{Frame: Rect{0, 0, 100, 100}, Visible: Rect{0, 10, 100, 90}},
	}
	ordered := OrderedDisplaysByX(displays, screenOrderingMinX)
	{
		got := orderedDisplayIndex(displays, ordered, 1)
		require.Equalf(t, 1, got, "index of second display = %d; want 1", got)
	}
}

// TestOrderedDisplaysYThenMinXBands ports upstream 2.0.5 ScreenOrderingTests
// (edb511e), flipped to top-left coordinates.
func TestOrderedDisplaysYThenMinXBands(t *testing.T) {
	d := func(x, y float64) Display { r := Rect{x, y, 1000, 1000}; return Display{Frame: r, Visible: r} }
	frames := func(ds []Display) []Rect {
		var out []Rect
		for _, d := range ds {
			out = append(out, d.Frame)
		}
		return out
	}
	// A staircase: a overlaps b vertically and b overlaps c, but a and c are
	// disjoint. Upstream's a (bottom) is c's mirror here: a is at the top.
	a, b, c := d(0, 1000), d(1000, 500), d(2000, 0)
	want := frames([]Display{a, b, c})
	for _, in := range [][]Display{{a, b, c}, {c, b, a}, {b, a, c}, {c, a, b}, {a, c, b}, {b, c, a}} {
		if got := frames(OrderedDisplaysByX(in, screenOrderingYThenMinX)); !reflect.DeepEqual(got, want) {
			require.FailNowf(t, "test failure", "staircase %v ordered %v; want %v", frames(in), got, want)
		}
	}
	// A 2x2 grid still reads top to bottom, left to right.
	tl, tr, bl, br := d(0, 0), d(1000, 0), d(0, 1000), d(1000, 1000)
	{
		got, want := frames(OrderedDisplaysByX([]Display{br, tl, bl, tr}, screenOrderingYThenMinX)), frames([]Display{tl, tr, bl, br})
		require.Equalf(t, want, got, "grid ordered %v; want %v", got, want)
	}
	// A column reads top to bottom.
	top, bottom := d(0, -1000), d(200, 0)
	{
		got, want := frames(OrderedDisplaysByX([]Display{bottom, top}, screenOrderingYThenMinX)), frames([]Display{top, bottom})
		require.Equalf(t, want, got, "column ordered %v; want %v", got, want)
	}
}
