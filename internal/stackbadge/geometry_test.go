package stackbadge

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
)

// badgeScreen is a 1200 by 1200 usable area, so the grid corners fall on round
// numbers: (400, 400) is a third-by-third corner.
var badgeScreen = Rect{X: 0, Y: 0, Width: 1200, Height: 1200}

func TestRowsThatFitTable(t *testing.T) {
	tests := []struct {
		name        string
		top, bottom float64
		want        int
	}{
		{"thirteen rows", 100, 400, 13},            // 292 / 22 = 13.27
		{"exactly one row", 100, 130, 1},           // 22 / 22
		{"just short of one row", 100, 129, 0},     // 21 / 22
		{"no room for padding", 100, 100, 0},       // no room for the padding
		{"list below the screen edge", 100, 50, 0}, // list below the screen edge
		{"exactly five rows", 100, 100 + 8 + 22*5, 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := RowsThatFit(tt.top, tt.bottom)
			assert.Equalf(t, tt.want, got, "RowsThatFit(%v, %v) = %d; want %d", tt.top, tt.bottom, got, tt.want)
		})
	}
}

func TestCornerGeometry(t *testing.T) {
	corners := CornerPoints(badgeScreen)
	for _, want := range []Point{{X: 0, Y: 0}, {X: 600, Y: 600}, {X: 400, Y: 400}, {X: 800, Y: 800}} {
		assert.Truef(t, slices.Contains(corners, want), "corners lack %v", want)
	}
	assert.Empty(t, CornerPoints(Rect{}), "an empty screen has corners")

	got, ok := Corner(Point{X: 410, Y: 410}, corners, 48)
	assert.Truef(t, ok && got == (Point{X: 400, Y: 400}), "corner near (410, 410) = %v, %v; want (400, 400)", got, ok)

	_, ok = Corner(Point{X: 500, Y: 500}, corners, 48)
	assert.False(t, ok, "a point between corners matched a corner")
}

func TestCornerPrefersNearest(t *testing.T) {
	corners := []Point{{X: 0, Y: 0}, {X: 40, Y: 40}}
	got, ok := Corner(Point{X: 42, Y: 42}, corners, 48)
	assert.True(t, ok)
	assert.Equal(t, Point{X: 40, Y: 40}, got)
}

func TestContainsUsesHalfOpenEdges(t *testing.T) {
	r := Rect{X: 10, Y: 10, Width: 20, Height: 20}
	assert.True(t, Contains(r, Point{X: 10, Y: 10}))
	assert.False(t, Contains(r, Point{X: 30, Y: 10}), "the maximum x edge is outside")
	assert.False(t, Contains(r, Point{X: 10, Y: 30}), "the maximum y edge is outside")
}

func TestInsideVisibleGrowsFrames(t *testing.T) {
	frame := Rect{X: 100, Y: 100, Width: 50, Height: 50}
	assert.True(t, InsideVisible([]Rect{frame}, Point{X: 92, Y: 92}), "the UI inset reaches 8 points out")
	assert.False(t, InsideVisible([]Rect{frame}, Point{X: 91, Y: 120}))
}

func TestListFrameStaysInsideScreen(t *testing.T) {
	screen := Rect{X: 0, Y: 0, Width: 1000, Height: 1000}
	frame := ListFrame(Point{X: 900, Y: 100}, 2, screen)
	assert.Equal(t, Rect{X: 740, Y: 100, Width: ListWidth, Height: 2*RowHeight + 2*ListPadding}, frame)
	inside := ListFrame(Point{X: 100, Y: 100}, 2, screen)
	assert.Equal(t, 100.0, inside.X)
}

func TestAnchorIsLeftmostTopmost(t *testing.T) {
	stacked := []Window{
		{ID: 1, Frame: Rect{X: 411, Y: 400, Width: 300, Height: 200}},
		{ID: 2, Frame: Rect{X: 400, Y: 411, Width: 300, Height: 200}},
	}
	assert.Equal(t, Point{X: 400, Y: 400}, Anchor(stacked))
}

func TestCorridorJoinsListAndCursor(t *testing.T) {
	list := Rect{X: 412, Y: 450, Width: 260, Height: 30}
	got := Corridor(list, Point{X: 400, Y: 400}, Point{X: 300, Y: 440})
	assert.Equal(t, Rect{X: 300, Y: 400, Width: 372, Height: 50}, got)
}

func TestCandidatesKeepsWindowsInBox(t *testing.T) {
	windows := []Window{
		{ID: 1, Frame: Rect{X: 400, Y: 400}},
		{ID: 2, Frame: Rect{X: 380, Y: 400}},
		{ID: 3, Frame: Rect{X: 700, Y: 400}},
	}
	got := Candidates(windows, Point{X: 400, Y: 400}, 11, 0, 4)
	assert.Equal(t, []WindowID{1}, ids(got))
}

func ids(windows []Window) []WindowID {
	out := make([]WindowID, len(windows))
	for i, w := range windows {
		out[i] = w.ID
	}
	return out
}
