package main

import (
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSnapScreenFramesSinglePrimary(t *testing.T) {
	frames, top := snapScreenFrames([]Display{{Frame: Rect{0, 0, 1000, 800}}}, 0)
	require.Equalf(t, float64(800), top, "top = %g, want 800", top)
	if frames[0] != (snaparea.Frame{X: 0, Y: 0, W: 1000, H: 800}) {
		t.Fatalf("frame = %+v", frames[0])
	}
	{
		p := snapFlippedToCocoa(snaparea.Point{X: 10, Y: 20}, top)
		require.Equalf(t, snaparea.Point{X: 10, Y: 780}, p, "point = %+v, want (10, 780)", p)
	}
}

func TestSnapScreenFramesAbovePrimaryAndLeftOfIt(t *testing.T) {
	// The primary is at the origin. The second display sits above it in the
	// flipped space, which is above it in Cocoa too, and the third is left of it.
	ds := []Display{
		{Frame: Rect{0, 0, 1000, 800}},
		{Frame: Rect{0, -600, 1200, 600}},
		{Frame: Rect{-1280, 0, 1280, 800}},
	}
	frames, top := snapScreenFrames(ds, 0)
	if frames[1] != (snaparea.Frame{X: 0, Y: 800, W: 1200, H: 600}) {
		t.Fatalf("display above = %+v, want Y 800", frames[1])
	}
	if frames[2] != (snaparea.Frame{X: -1280, Y: 0, W: 1280, H: 800}) {
		t.Fatalf("display left = %+v", frames[2])
	}
	// A point on the display above, at flipped (100, -100), is Cocoa (100, 900),
	// inside its Cocoa frame and outside the primary's.
	p := snapFlippedToCocoa(snaparea.Point{X: 100, Y: -100}, top)
	require.Equalf(t, snaparea.Point{X: 100, Y: 900}, p, "point = %+v, want (100, 900)", p)
	require.True(t, p.Y >= frames[1].MinY() && p.Y < frames[1].MaxY(), "the point does not lie on the display above")
}

func TestSnapScreenFramesBelowAndNonZeroPrimary(t *testing.T) {
	// The primary is the second entry, so the top edge comes from it.
	ds := []Display{
		{Frame: Rect{0, -800, 1000, 800}}, // above the primary
		{Frame: Rect{0, 0, 1000, 800}},    // primary
		{Frame: Rect{0, 800, 1000, 600}},  // below the primary
	}
	frames, top := snapScreenFrames(ds, 1)
	require.Equalf(t, float64(800), top, "top = %g, want the primary's flipped maxY 800", top)
	if frames[0].Y != 800 || frames[2].Y != -600 {
		t.Fatalf("above Y = %g, below Y = %g; want 800 and -600", frames[0].Y, frames[2].Y)
	}
	if frames[1] != (snaparea.Frame{X: 0, Y: 0, W: 1000, H: 800}) {
		t.Fatalf("primary = %+v", frames[1])
	}
}

func TestSnapCocoaZoneIsResolvedOnDisplayOfEvent(t *testing.T) {
	// Right of the primary, a point on the top-right corner of the second display
	// resolves to that display's index, which is what the placement uses.
	ds := []Display{
		{Frame: Rect{0, 0, 1000, 800}},
		{Frame: Rect{1000, 0, 1000, 800}},
	}
	c := &snapDragController{opts: snapAreaOptionsFor(DefaultSettings())}
	c.session = &actionSession{displays: func() ([]Display, int, error) { return ds, 0, nil }}
	area := c.resolve(snaparea.Point{X: 1995, Y: 1}, nil)
	if area == nil || area.Screen != 1 || area.Action != "top-right" {
		t.Fatalf("area = %+v, want top-right on display 1", area)
	}
}
