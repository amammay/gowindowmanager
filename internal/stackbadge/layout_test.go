package stackbadge

import (
	"testing"

	"github.com/amammay/gowindowmanager/internal/textutil"
	"github.com/stretchr/testify/assert"
)

func plainTitle(w Window) (string, string) { return "Window " + string(rune('0'+w.ID)), "App" }

func TestPlanSelectsFrontWindowAndKeepsFramesVisible(t *testing.T) {
	stacked := []Window{
		{ID: 2, PID: 11, Frame: Rect{X: 411, Y: 411, Width: 300, Height: 200}},
		{ID: 1, PID: 10, Frame: Rect{X: 400, Y: 400, Width: 300, Height: 200}},
	}
	screen := Rect{X: 0, Y: 0, Width: 1200, Height: 1200}
	layout, ok := Plan(stacked, screen, Point{X: 410, Y: 410}, plainTitle, textutil.NaturalCompare)
	assert.True(t, ok)
	assert.Len(t, layout.Rows, 2)
	assert.Equal(t, layout.Rows[layout.Selected].ID, WindowID(2), "the front window's row is selected")
	assert.Equal(t, Rect{X: 412, Y: 450, Width: ListWidth, Height: 2*RowHeight + 2*ListPadding}, layout.Frame)
	assert.Len(t, layout.Visible, 2)
	assert.Equal(t, layout.Frame, layout.Visible[0])
}

func TestPlanListsOnlyRowsThatFit(t *testing.T) {
	stacked := []Window{
		{ID: 1, Frame: Rect{X: 0, Y: 0, Width: 300, Height: 200}},
		{ID: 2, Frame: Rect{X: 0, Y: 0, Width: 300, Height: 200}},
		{ID: 3, Frame: Rect{X: 0, Y: 0, Width: 300, Height: 200}},
	}
	// Anchor (0, 0): the list starts at y 50, so a screen 50+8+22*2 tall fits two rows.
	screen := Rect{X: 0, Y: 0, Width: 1200, Height: 50 + 8 + 22*2}
	layout, ok := Plan(stacked, screen, Point{}, plainTitle, textutil.NaturalCompare)
	assert.True(t, ok)
	assert.Len(t, layout.Rows, 2)
}

func TestPlanWithNoRoomShowsNothing(t *testing.T) {
	stacked := []Window{
		{ID: 1, Frame: Rect{X: 0, Y: 0, Width: 300, Height: 200}},
		{ID: 2, Frame: Rect{X: 0, Y: 0, Width: 300, Height: 200}},
	}
	screen := Rect{X: 0, Y: 0, Width: 1200, Height: 60}
	_, ok := Plan(stacked, screen, Point{}, plainTitle, textutil.NaturalCompare)
	assert.False(t, ok)
}
