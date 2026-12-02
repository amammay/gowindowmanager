package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// dockTestScreen and dockTestVisible are a 1920x1080 screen with a 25-point menu
// bar and a Dock-inset visible frame, in this project's top-left space.
var (
	dockTestScreen  = Rect{0, 0, 1920, 1080}
	dockTestVisible = Rect{0, 25, 1920, 1010} // bottom inset 45
)

func TestCorrectedDisplayVisibleFollowsTheDock(t *testing.T) {
	screens := []Rect{dockTestScreen}
	bottomDock := Rect{0, 1035, 1920, 45}
	leftDock := Rect{0, 0, 60, 1080}
	rightDock := Rect{1860, 0, 60, 1080}
	cases := []struct {
		name     string
		visible  Rect
		dock     *Rect
		autoHide bool
		want     Rect
	}{
		{
			name:    "no dock frame leaves the reported frame",
			visible: dockTestVisible,
			want:    dockTestVisible,
		},
		{
			name:     "hidden dock drops a stale bottom inset",
			visible:  dockTestVisible,
			autoHide: true,
			want:     Rect{0, 25, 1920, 1055},
		},
		{
			name:     "hidden dock keeps its reveal sliver",
			visible:  Rect{0, 25, 1920, 1050},
			autoHide: true,
			want:     Rect{0, 25, 1920, 1050},
		},
		{
			name:     "hidden dock drops left and right insets but keeps the top",
			visible:  Rect{60, 25, 1800, 1010},
			autoHide: true,
			want:     Rect{0, 25, 1920, 1055},
		},
		{
			name:    "a plausible reported inset is kept",
			visible: dockTestVisible,
			dock:    &bottomDock,
			want:    dockTestVisible,
		},
		{
			name:    "a missing reported inset comes from the dock",
			visible: Rect{0, 25, 1920, 1055},
			dock:    &bottomDock,
			want:    Rect{0, 25, 1920, 1010},
		},
		{
			name:    "a left dock supplies a missing left inset",
			visible: Rect{0, 25, 1920, 1055},
			dock:    &leftDock,
			want:    Rect{60, 25, 1860, 1055},
		},
		{
			name:    "a right dock keeps a plausible right inset",
			visible: Rect{0, 25, 1860, 1055},
			dock:    &rightDock,
			want:    Rect{0, 25, 1860, 1055},
		},
		{
			name:    "an implausibly large dock inset is ignored",
			visible: dockTestVisible,
			dock:    &Rect{0, 680, 1920, 400}, // 400 > 33% of the height
			want:    dockTestVisible,
		},
		{
			name:    "a dock that is mostly off screen is ignored",
			visible: dockTestVisible,
			dock:    &Rect{1700, 1035, 700, 45},
			want:    dockTestVisible,
		},
		{
			name:    "a dock away from every edge is ignored",
			visible: dockTestVisible,
			dock:    &Rect{0, 900, 1920, 45},
			want:    dockTestVisible,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := correctedDisplayVisible(dockTestScreen, tc.visible, screens, tc.dock, tc.autoHide)
			require.Equalf(t, tc.want, got, "corrected = %+v; want %+v", got, tc.want)
		})
	}
}

func TestCorrectedDisplayVisibleOnlyAdjustsTheDocksScreen(t *testing.T) {
	other := Rect{1920, 0, 1440, 900}
	screens := []Rect{dockTestScreen, other}
	otherDock := Rect{1920, 855, 1440, 45}
	// The reported frame of the screen without the Dock keeps a stale bottom inset,
	// which only the reclaim drops.
	stale := Rect{0, 25, 1920, 1010}
	got := correctedDisplayVisible(dockTestScreen, stale, screens, &otherDock, false)
	{
		want := (Rect{0, 25, 1920, 1055})
		require.Equalf(t, want, got, "screen without the dock = %+v; want the stale inset dropped %+v", got, want)
	}
	// The Dock's own screen recovers a missing inset from the Dock.
	otherVisible := Rect{1920, 25, 1440, 875} // no bottom inset reported
	{
		got, want := correctedDisplayVisible(other, otherVisible, screens, &otherDock, false), (Rect{1920, 25, 1440, 830})
		require.Equalf(t, want, got, "dock screen = %+v; want the dock inset added %+v", got, want)
	}
}

func TestDockScreenFrameRejectsTiesAndSmallOverlaps(t *testing.T) {
	left := Rect{0, 0, 1000, 800}
	right := Rect{1000, 0, 1000, 800}
	tied := Rect{900, 755, 200, 45}
	{
		_, ok := dockScreenFrame(tied, []Rect{left, right})
		require.False(t, ok, "a dock split evenly between two screens named one of them")
	}
	mostlyOff := Rect{1700, 1035, 700, 45}
	{
		_, ok := dockScreenFrame(mostlyOff, []Rect{dockTestScreen, Rect{1920, 0, 1440, 900}})
		require.False(t, ok, "a dock with less than half its area on a screen named one")
	}
	centered := Rect{800, 755, 200, 45}
	{
		screen, ok := dockScreenFrame(centered, []Rect{left, right})
		if !ok || screen != left {
			t.Fatalf("dockScreenFrame = %+v (%v); want the left screen", screen, ok)
		}
	}
}

func TestCorrectedDisplayVisibleKeepsDegenerateInputs(t *testing.T) {
	dock := Rect{0, 1035, 1920, 45}
	for _, tc := range []struct {
		name            string
		screen, visible Rect
	}{
		{"empty screen", Rect{}, dockTestVisible},
		{"empty visible frame", dockTestScreen, Rect{}},
		{"zero-width visible frame", dockTestScreen, Rect{0, 25, 0, 1010}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := correctedDisplayVisible(tc.screen, tc.visible, []Rect{dockTestScreen}, &dock, false)
			require.Equalf(t, tc.visible, got, "degenerate input corrected to %+v; want %+v", got, tc.visible)
		})
	}
	// A hidden Dock cannot grow a frame past the screen's top edge.
	{
		got := correctedDisplayVisible(dockTestScreen, Rect{0, -20, 1920, 1080}, []Rect{dockTestScreen}, nil, true)
		require.Equalf(t, float64(0), got.Y, "corrected frame starts at %v; want the screen's top edge 0", got.Y)
	}
}
