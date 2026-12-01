package displaylayout

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// A half or top half carried between a landscape and a portrait display keeps
// its size and is centered along the edge it was against, as upstream
// DisplayTransfer does; a window too long for the destination still spans it.
func TestTransferRectOrientationChange(t *testing.T) {
	landscape := Rect{X: 0, Y: 0, Width: 2000, Height: 1000}
	portrait := Rect{X: 2000, Y: 0, Width: 1000, Height: 2000}
	for _, tc := range []struct {
		name                string
		window, source, dst Rect
		want                Rect
	}{
		{"top half to landscape is centered", Rect{X: 2000, Y: 0, Width: 1000, Height: 1000}, portrait, landscape, Rect{X: 500, Y: 0, Width: 1000, Height: 1000}},
		{"top half too wide spans", Rect{X: 0, Y: 0, Width: 2000, Height: 500}, landscape, portrait, Rect{X: 2000, Y: 0, Width: 1000, Height: 500}},
		{"left half to portrait", Rect{X: 0, Y: 0, Width: 1000, Height: 1000}, landscape, portrait, Rect{X: 2000, Y: 500, Width: 1000, Height: 1000}},
		{"left half to landscape", Rect{X: 2000, Y: 0, Width: 500, Height: 2000}, portrait, landscape, Rect{X: 0, Y: 0, Width: 500, Height: 1000}},
		{"maximized still spans", landscape, landscape, portrait, portrait},
		{"square destination keeps spanning", Rect{X: 0, Y: 0, Width: 1000, Height: 1000}, landscape, Rect{X: 0, Y: 0, Width: 900, Height: 900}, Rect{X: 0, Y: 0, Width: 900, Height: 900}},
		{"empty source", Rect{X: 1, Y: 2, Width: 3, Height: 4}, Rect{}, landscape, Rect{X: 1, Y: 2, Width: 3, Height: 4}},
		{"empty destination", Rect{X: 1, Y: 2, Width: 3, Height: 4}, landscape, Rect{}, Rect{X: 1, Y: 2, Width: 3, Height: 4}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			{
				got := Transfer(tc.window, tc.source, tc.dst, 4)
				assert.Equalf(t, tc.want, got, "%s: got %+v; want %+v", tc.name, got, tc.want)
			}
		})
	}
}

func TestTransferHonorsExplicitEdgeTolerance(t *testing.T) {
	window := Rect{X: 4, Y: 100, Width: 400, Height: 200}
	source := Rect{Width: 1000, Height: 800}
	destination := Rect{X: 2000, Width: 2000, Height: 800}
	assert.Equal(t, Rect{X: 2004, Y: 100, Width: 400, Height: 200}, Transfer(window, source, destination, 4))
	assert.Equal(t, Rect{X: 2208, Y: 100, Width: 400, Height: 200}, Transfer(window, source, destination, 3))
}
