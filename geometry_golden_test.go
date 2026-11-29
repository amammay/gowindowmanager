package main

import (
	"encoding/json"
	"math"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGridGeometryMatchesUpstreamFormulas compares placeOn with the landscape
// and portrait statements of Rectangle's grid calculations, evaluated by
// scripts/gen_grid_golden.py for frames with odd and fractional sizes and
// converted from Cocoa to top-origin coordinates.
func TestGridGeometryMatchesUpstreamFormulas(t *testing.T) {
	data, err := os.ReadFile("testdata/upstream_grid_golden.json")
	require.NoError(t, err)
	var golden map[string][]struct {
		Frame [4]float64 `json:"frame"`
		Rect  [4]float64 `json:"rect"`
	}
	{
		err := json.Unmarshal(data, &golden)
		require.NoError(t, err)
	}
	for name, rows := range golden {
		d, ok := LookupAction(name)
		if !ok {
			assert.Failf(t, "test failure", "%s: not an action", name)
			continue
		}
		for _, row := range rows {
			frame := Rect{row.Frame[0], row.Frame[1], row.Frame[2], row.Frame[3]}
			got := placeOn(Rect{}, frame, d)
			want := row.Rect
			if (name == "top-left-third" || name == "top-right-third") && frame.Width <= frame.Height {
				// The deliberate difference: upstream's portrait top cell starts above the display.
				want[1] = frame.Y
			}
			assert.Falsef(t, math.Abs(got.X-want[0]) > 1e-6 || math.Abs(got.Y-want[1]) > 1e-6 || math.Abs(got.Width-want[2]) > 1e-6 || math.Abs(got.Height-want[3]) > 1e-6, "%s on %v: got %v, want %v", name, frame, got, want)
		}
	}
}
