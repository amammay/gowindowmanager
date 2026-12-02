package displaylayout

import (
	"reflect"
	"testing"

	"github.com/amammay/gowindowmanager/internal/geometry"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The fixture retains non-frame metadata to check complete-record identity.
type Rect = geometry.Rect
type Display struct {
	Frame, Visible Rect
	TopInset       float64
}

func displayFrame(d Display) geometry.Rect { return d.Frame }

func TestBestDisplayOverlapAndPrimaryTie(t *testing.T) {
	ds := []Display{{Frame: Rect{X: 0, Y: 0, Width: 100, Height: 100}, Visible: Rect{X: 0, Y: 0, Width: 100, Height: 100}}, {Frame: Rect{X: 100, Y: 0, Width: 100, Height: 100}, Visible: Rect{X: 100, Y: 0, Width: 100, Height: 100}}}
	// As upstream screenContaining, an exact overlap tie goes to the first ordered display.
	{
		got := Best(Rect{X: 90, Y: 0, Width: 20, Height: 100}, ds, 1, OrderYThenMinX, displayFrame)
		require.Equalf(t, 0, got, "tie chose %d, want first ordered 0", got)
	}
	{
		got := Best(Rect{X: 500, Y: 0, Width: 20, Height: 100}, ds, 1, OrderYThenMinX, displayFrame)
		require.Equalf(t, 1, got, "no overlap chose %d, want primary 1", got)
	}
	{
		got := Best(Rect{X: 10, Y: 0, Width: 120, Height: 100}, ds, 1, OrderYThenMinX, displayFrame)
		require.Equalf(t, 0, got, "largest overlap chose %d, want 0", got)
	}
}

func TestDisplayOrderingValuesAndStableTies(t *testing.T) {
	// The same three screens deliberately produce a different first destination
	// for each Rectangle ordering mode.
	a := Display{Frame: Rect{X: 0, Y: 100, Width: 100, Height: 100}, Visible: Rect{X: 0, Y: 100, Width: 100, Height: 100}}
	b := Display{Frame: Rect{X: 40, Y: 100, Width: 400, Height: 100}, Visible: Rect{X: 40, Y: 100, Width: 400, Height: 100}}
	c := Display{Frame: Rect{X: 150, Y: 0, Width: 80, Height: 80}, Visible: Rect{X: 150, Y: 0, Width: 80, Height: 80}}
	displays := []Display{a, b, c}
	for _, tc := range []struct {
		name     string
		ordering Ordering
		want     []Display
	}{{"mid x", OrderMidX, []Display{a, c, b}}, {"min x", OrderMinX, []Display{a, b, c}}, {"y then min x", OrderYThenMinX, []Display{c, a, b}}} {
		t.Run(tc.name, func(t *testing.T) {
			got := Ordered(displays, tc.ordering, displayFrame)
			for i := range tc.want {
				if got[i].Frame != tc.want[i].Frame {
					assert.Failf(t, "test failure", "ordering %d position %d = %+v, want %+v", tc.ordering, i, got[i].Frame, tc.want[i].Frame)
				}
			}
		})
	}
	for _, tc := range []struct {
		name     string
		ordering Ordering
		tied     []Display
	}{{"mid x tie", OrderMidX, []Display{{Frame: Rect{X: 25, Width: 50, Height: 100}}, {Frame: Rect{Width: 100, Height: 100}}}}, {"min x tie", OrderMinX, []Display{{Frame: Rect{Width: 100, Height: 100}}, {Frame: Rect{Width: 50, Height: 100}}}}, {"y then min x tie", OrderYThenMinX, []Display{{Frame: Rect{Width: 100, Height: 100}}, {Frame: Rect{Width: 50, Height: 100}}}}} {
		t.Run(tc.name, func(t *testing.T) {
			got := Ordered(tc.tied, tc.ordering, displayFrame)
			assert.Falsef(t, got[0].Frame != tc.tied[0].Frame || got[1].Frame != tc.tied[1].Frame, "ordering %d did not preserve input order for a tie: %+v", tc.ordering, got)
		})
	}
}

func TestOrderingPreservesInputAndMetadata(t *testing.T) {
	displays := []Display{
		{Frame: Rect{X: 100, Width: 100, Height: 100}, TopInset: 20},
		{Frame: Rect{Width: 100, Height: 100}, TopInset: 30},
	}
	original := append([]Display(nil), displays...)
	for _, order := range []Ordering{OrderMidX, OrderMinX, OrderYThenMinX, Ordering(99)} {
		ordered := Ordered(displays, order, displayFrame)
		assert.Equal(t, []Display{displays[1], displays[0]}, ordered)
		assert.Equal(t, original, displays)
		ordered[0].TopInset = 40
		assert.Equal(t, original, displays, "the ordered slice owns its backing array")
	}
}

func TestBestBoundsAndOrderedIdentity(t *testing.T) {
	window := Rect{X: 1000, Y: 1000, Width: 20, Height: 20}
	assert.Equal(t, -1, Best(window, []Display(nil), 0, OrderMinX, displayFrame))
	displays := []Display{
		{Frame: Rect{Width: 100, Height: 100}},
		{Frame: Rect{Width: 100, Height: 100}, TopInset: 30},
	}
	for _, tc := range []struct {
		name          string
		primary, want int
	}{{"negative primary", -1, 0}, {"primary zero", 0, 0}, {"primary one", 1, 1}, {"primary out of range", 2, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, Best(window, displays, tc.primary, OrderMinX, displayFrame))
		})
	}
	ordered := Ordered(displays, OrderMinX, displayFrame)
	assert.Equal(t, 1, OrderedIndex(displays, ordered, 1), "safe-area metadata distinguishes otherwise identical records")
	assert.Zero(t, OrderedIndex(displays, ordered, -1))
	assert.Zero(t, OrderedIndex(displays, ordered, 2))
	assert.Zero(t, OrderedIndex(displays, []Display(nil), 1))
}

func TestOrderedDisplayIndexDistinguishesMatchingFrames(t *testing.T) {
	displays := []Display{
		{Frame: Rect{X: 0, Y: 0, Width: 100, Height: 100}, Visible: Rect{X: 0, Y: 0, Width: 100, Height: 100}},
		{Frame: Rect{X: 0, Y: 0, Width: 100, Height: 100}, Visible: Rect{X: 0, Y: 10, Width: 100, Height: 90}},
	}
	ordered := Ordered(displays, OrderMinX, displayFrame)
	{
		got := OrderedIndex(displays, ordered, 1)
		require.Equalf(t, 1, got, "index of second display = %d; want 1", got)
	}
}

func TestOrderedDisplaysYThenMinXBands(t *testing.T) {
	d := func(x, y float64) Display {
		r := Rect{X: x, Y: y, Width: 1000, Height: 1000}
		return Display{Frame: r, Visible: r}
	}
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
		if got := frames(Ordered(in, OrderYThenMinX, displayFrame)); !reflect.DeepEqual(got, want) {
			require.FailNowf(t, "test failure", "staircase %v ordered %v; want %v", frames(in), got, want)
		}
	}
	// A 2x2 grid still reads top to bottom, left to right.
	tl, tr, bl, br := d(0, 0), d(1000, 0), d(0, 1000), d(1000, 1000)
	{
		got, want := frames(Ordered([]Display{br, tl, bl, tr}, OrderYThenMinX, displayFrame)), frames([]Display{tl, tr, bl, br})
		require.Equalf(t, want, got, "grid ordered %v; want %v", got, want)
	}
	// A column reads top to bottom.
	top, bottom := d(0, -1000), d(200, 0)
	{
		got, want := frames(Ordered([]Display{bottom, top}, OrderYThenMinX, displayFrame)), frames([]Display{top, bottom})
		require.Equalf(t, want, got, "column ordered %v; want %v", got, want)
	}
}
