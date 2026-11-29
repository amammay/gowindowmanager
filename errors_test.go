package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConstrainedPlacementErrorReportsRequestedAndActualFrames(t *testing.T) {
	err := &constrainedPlacementError{
		Requested: Rect{X: -640.5, Y: 24, Width: 640.5, Height: 800},
		Actual:    Rect{X: -640.5, Y: 24, Width: 720, Height: 800},
		msg:       "window manager constrained placement",
	}
	want := "window manager constrained placement. Requested [x=-640.5 y=24 width=640.5 height=800], actual [x=-640.5 y=24 width=720 height=800] in points"
	{
		got := err.Error()
		require.Equalf(t, want, got, "error = %q, want %q", got, want)
	}
}
