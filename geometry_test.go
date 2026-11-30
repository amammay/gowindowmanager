package main

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mustPlacement(t *testing.T, w Rect, ds []Display, action string) Rect {
	t.Helper()
	got, err := Placement(w, ds, 0, action)
	require.NoError(t, err)
	return got
}

func TestPlacementNegativeOriginAndOddWidth(t *testing.T) {
	ds := []Display{{Frame: Rect{-1441, -20, 1441, 900}, Visible: Rect{-1441, -20, 1441, 900}}}
	left, _ := Placement(Rect{-1441, 0, 400, 500}, ds, 0, "left")
	right, _ := Placement(Rect{-1441, 0, 400, 500}, ds, 0, "right")
	require.Falsef(t, left.X != -1441 || left.Width != 720 || right.X != -720 || right.Width != 720, "unexpected split: %#v %#v", left, right)
}

func TestPlacementUsesAXVisibleFrameWithVerticalOffset(t *testing.T) {
	// AX uses one top-left origin for the whole desktop. A display above the
	// primary can therefore have a negative y; asymmetric menu/Dock insets are
	// already reflected in Visible and should not be flipped a second time.
	displays := []Display{
		{Frame: Rect{X: 0, Y: 0, Width: 1200, Height: 800}, Visible: Rect{X: 0, Y: 24, Width: 1200, Height: 750}},
		{Frame: Rect{X: -100, Y: -700, Width: 1000, Height: 700}, Visible: Rect{X: -80, Y: -680, Width: 950, Height: 650}},
	}
	window := Rect{X: 10, Y: -650, Width: 300, Height: 200}
	{
		got := BestDisplay(window, displays, 0)
		require.Equalf(t, 1, got, "selected display %d, want upper display 1", got)
	}
	want := map[string]Rect{
		"left":     {X: -80, Y: -680, Width: 475, Height: 650},
		"right":    {X: 395, Y: -680, Width: 475, Height: 650},
		"maximize": {X: -80, Y: -680, Width: 950, Height: 650},
	}
	for action, expected := range want {
		got, err := Placement(window, displays, 0, action)
		require.NoError(t, err)
		assert.Equalf(t, expected, got, "%s got %#v, want %#v", action, got, expected)
	}
}

func TestActionCatalogAndOrientationGeometry(t *testing.T) {
	require.False(t, !IsAction("left") || !IsAction("display-1") || !IsAction("display-nine") || IsAction("left-sideways"), "action aliases or validation are incorrect")
	if len(ActionList()) < 100 {
		require.FailNowf(t, "test failure", "catalog unexpectedly small: %d", len(ActionList()))
	}
	landscape := Rect{X: -11, Y: 4, Width: 1001, Height: 701}
	portrait := Rect{X: -11, Y: 4, Width: 701, Height: 1001}
	grid := func(frame Rect, name string) Rect {
		r, err := Placement(frame, []Display{{Frame: frame, Visible: frame}}, 0, name)
		require.NoError(t, err)
		return r
	}
	{
		got := grid(landscape, "top-left-third")
		require.Equalf(t, Rect{X: -11, Y: 4.5, Width: 667, Height: 350}, got, "landscape top-left-third: %#v", got)
	}
	{
		got := grid(portrait, "top-left-third")
		require.Equalf(t, Rect{X: -11, Y: 4, Width: 350, Height: 667}, got, "portrait top-left-third: %#v", got)
	}
	{
		got := grid(portrait, "top-right-third")
		require.Equalf(t, Rect{X: 339.5, Y: 4, Width: 350, Height: 667}, got, "portrait top-right-third: %#v", got)
	}
	for _, action := range []string{"top-left-third", "top-right-third"} {
		r := grid(portrait, action)
		require.Falsef(t, r.X < portrait.X || r.Y < portrait.Y || r.EndX() > portrait.EndX() || r.EndY() > portrait.EndY(), "%s escaped its visible frame: %#v", action, r)
	}
	{
		got := grid(portrait, "top-center-sixth")
		require.Equalf(t, Rect{X: -11, Y: 339, Width: 350, Height: 333}, got, "portrait sixth transpose: %#v", got)
	}
	{
		got := grid(portrait, "top-center-left-eighth")
		require.Equalf(t, Rect{X: 339, Y: 4, Width: 350, Height: 250}, got, "portrait eighth ordinal: %#v", got)
	}
	{
		got := grid(landscape, "center-half")
		require.Equalf(t, Rect{X: 239, Y: 4, Width: 501, Height: 701}, got, "landscape center-half: %#v", got)
	}
	{
		got := grid(portrait, "center-half")
		require.Equalf(t, Rect{X: -11, Y: 254, Width: 701, Height: 501}, got, "portrait center-half: %#v", got)
	}
	{
		got := grid(landscape, "sixth-vertical-eighth")
		require.Equalf(t, Rect{X: 614, Y: 4, Width: 125, Height: 701}, got, "vertical eighth: %#v", got)
	}
	{
		got := grid(portrait, "last-vertical-sixth")
		require.Equalf(t, Rect{X: -11, Y: 838, Width: 701, Height: 167}, got, "portrait vertical sixth: %#v", got)
	}
}

func TestSpecifiedRectMatchesUpstreamCalculation(t *testing.T) {
	tests := []struct {
		name          string
		frame         Rect
		width, height float64
		want          Rect
	}{
		{"landscape default size centered", Rect{0, 25, 1920, 1055}, 1680, 1050, Rect{120, 27, 1680, 1050}},
		{"width larger than display is capped", Rect{0, 0, 1000, 800}, 1680, 1050, Rect{0, -125, 1000, 1050}},
		{"height larger than display is not capped", Rect{0, 0, 1920, 1080}, .5, 2000, Rect{480, -460, 960, 2000}},
		{"fractions of visible frame", Rect{0, 25, 1920, 1055}, .5, .5, Rect{480, 288.5, 960, 527.5}},
		{"exactly one is a fraction", Rect{10, 20, 1000, 500}, 1, 1, Rect{10, 20, 1000, 500}},
		{"negative origin display", Rect{-1920, -200, 1920, 1080}, 1680, 1050, Rect{-1800, -185, 1680, 1050}},
		{"odd dimensions: x rounds half away from zero, y mirrors upstream bottom-origin rounding", Rect{0, 0, 1001, 801}, 500, 400, Rect{251, 200, 500, 400}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			{
				got := specifiedRect(tt.frame, tt.width, tt.height)
				require.Equalf(t, tt.want, got, "specifiedRect = %+v; want %+v", got, tt.want)
			}
		})
	}
}

func TestSpecifiedPlacementUsesDefaultSizeAndIsListed(t *testing.T) {
	require.True(t, IsAction("specified"), "specified is not in the action catalogue")
	{
		_, err := validateShortcuts([]Shortcut{{Key: "A", Modifiers: []string{"Control"}, Action: "specified"}})
		require.NoErrorf(t, err, "specified not accepted as configured action: %v", err)
	}
	ds := []Display{{Frame: Rect{0, 0, 1920, 1080}, Visible: Rect{0, 25, 1920, 1055}}}
	{
		got := mustPlacement(t, Rect{10, 10, 20, 20}, ds, "specified")
		require.Equalf(t, Rect{120, 27, 1680, 1050}, got, "one-shot specified = %+v", got)
	}
}

func TestAlmostMaximizeRectMatchesUpstreamCalculation(t *testing.T) {
	tests := []struct {
		name                  string
		frame                 Rect
		widthFrac, heightFrac float64
		want                  Rect
	}{
		{"default fractions use 0.9", Rect{0, 25, 1920, 1055}, 0, 0, Rect{96, 77, 1728, 950}},
		{"configured fractions", Rect{0, 25, 1920, 1055}, .5, .6, Rect{480, 236, 960, 633}},
		{"one is the full frame", Rect{0, 25, 1920, 1055}, 1, 1, Rect{0, 25, 1920, 1055}},
		{"negative origin display", Rect{-1000, -200, 1000, 800}, .5, .25, Rect{-750, 100, 500, 200}},
		{"out of range falls back to 0.9", Rect{0, 0, 1000, 800}, 1.5, -1, Rect{50, 40, 900, 720}},
		{"NaN falls back to 0.9", Rect{0, 0, 1000, 800}, math.NaN(), .5, Rect{50, 200, 900, 400}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			{
				got := almostMaximizeRect(tt.frame, tt.widthFrac, tt.heightFrac)
				require.Equalf(t, tt.want, got, "almostMaximizeRect = %+v; want %+v", got, tt.want)
			}
		})
	}
}

func TestAlmostMaximizeOneShotUsesDefaultFractions(t *testing.T) {
	ds := []Display{{Frame: Rect{0, 0, 1920, 1080}, Visible: Rect{0, 25, 1920, 1055}}}
	{
		got := mustPlacement(t, Rect{10, 10, 20, 20}, ds, "almost-maximize")
		require.Equalf(t, Rect{96, 77, 1728, 950}, got, "one-shot almost-maximize = %+v", got)
	}
}

func TestCenterHalfCycleRect(t *testing.T) {
	for _, tc := range []struct {
		name     string
		f        Rect
		fraction float64
		want     Rect
	}{
		{"landscape half", Rect{0, 0, 1000, 800}, 0.5, Rect{250, 0, 500, 800}},
		{"landscape two thirds", Rect{0, 0, 1000, 800}, 2.0 / 3, Rect{167, 0, 667, 800}},
		{"landscape one third", Rect{0, 0, 1000, 800}, 1.0 / 3, Rect{334, 0, 333, 800}},
		{"portrait half", Rect{0, 0, 800, 1000}, 0.5, Rect{0, 250, 800, 500}},
		{"portrait two thirds", Rect{0, 0, 800, 1000}, 2.0 / 3, Rect{0, 166, 800, 667}},
		{"portrait one third", Rect{0, 0, 800, 1000}, 1.0 / 3, Rect{0, 333, 800, 333}},
		{"square uses height", Rect{0, 0, 900, 900}, 2.0 / 3, Rect{0, 150, 900, 600}},
		{"negative origin odd half", Rect{-1001, -200, 1001, 801}, 0.5, Rect{-751, -200, 501, 801}},
		{"negative origin odd two thirds", Rect{-1001, -200, 1001, 801}, 2.0 / 3, Rect{-834, -200, 667, 801}},
		{"negative origin odd one third", Rect{-1001, -200, 1001, 801}, 1.0 / 3, Rect{-667, -200, 334, 801}},
		{"offset origin two thirds", Rect{100, 50, 1440, 875}, 2.0 / 3, Rect{340, 50, 960, 875}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			{
				got := centerHalfCycleRect(tc.f, tc.fraction)
				require.Equalf(t, tc.want, got, "centerHalfCycleRect(%+v, %v) = %+v; want %+v", tc.f, tc.fraction, got, tc.want)
			}
		})
	}
}

func TestMoveWindowResized(t *testing.T) {
	bounds := Rect{0, 0, 1000, 800}
	base := Rect{120, 100, 400, 300}
	for _, tc := range []struct {
		name     string
		w, f     Rect
		dir      string
		fraction float64
		centered bool
		want     Rect
	}{
		{"left half centered", base, bounds, "left", 0.5, true, Rect{0, 250, 500, 300}},
		{"right half centered", base, bounds, "right", 0.5, true, Rect{500, 250, 500, 300}},
		{"up half centered", base, bounds, "up", 0.5, true, Rect{300, 0, 400, 400}},
		{"down half centered", base, bounds, "down", 0.5, true, Rect{300, 400, 400, 400}},
		{"left two thirds", base, bounds, "left", 2.0 / 3, true, Rect{0, 250, 666, 300}},
		{"right two thirds", base, bounds, "right", 2.0 / 3, true, Rect{334, 250, 666, 300}},
		{"left one third", base, bounds, "left", 1.0 / 3, true, Rect{0, 250, 333, 300}},
		{"down two thirds", base, bounds, "down", 2.0 / 3, true, Rect{300, 267, 400, 533}},
		{"left half uncentered", base, bounds, "left", 0.5, false, Rect{0, 100, 500, 300}},
		{"down half uncentered", base, bounds, "down", 0.5, false, Rect{120, 400, 400, 400}},
		{"taller than bounds", Rect{120, -50, 400, 900}, bounds, "left", 0.5, false, Rect{0, 0, 500, 800}},
		{"wider than bounds", Rect{-20, 100, 1200, 300}, bounds, "up", 0.5, false, Rect{0, 0, 1000, 400}},
		{"negative origin", Rect{-700, 50, 400, 300}, Rect{-1000, -200, 1000, 800}, "right", 0.5, false, Rect{-500, 50, 500, 300}},
		{"odd bounds", Rect{10, 10, 300, 200}, Rect{0, 0, 1001, 801}, "left", 0.5, true, Rect{0, 300, 500, 200}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			{
				got := moveWindowResized(tc.w, tc.f, tc.dir, tc.fraction, tc.centered)
				require.Equalf(t, tc.want, got, "moveWindowResized(%+v, %+v, %q, %v, %v) = %+v; want %+v", tc.w, tc.f, tc.dir, tc.fraction, tc.centered, got, tc.want)
			}
		})
	}
}

func TestMoveWindowWithCentering(t *testing.T) {
	bounds := Rect{0, 0, 1000, 800}
	for _, tc := range []struct {
		name     string
		w, f     Rect
		dir      string
		centered bool
		want     Rect
	}{
		{"uncentered left", Rect{120, 100, 400, 300}, bounds, "left", false, Rect{0, 100, 400, 300}},
		{"uncentered right", Rect{120, 100, 400, 300}, bounds, "right", false, Rect{600, 100, 400, 300}},
		{"uncentered up", Rect{120, 100, 400, 300}, bounds, "up", false, Rect{120, 0, 400, 300}},
		{"uncentered down", Rect{120, 100, 400, 300}, bounds, "down", false, Rect{120, 500, 400, 300}},
		{"centered left", Rect{120, 100, 400, 300}, bounds, "left", true, Rect{0, 250, 400, 300}},
		{"centered right", Rect{120, 100, 400, 300}, bounds, "right", true, Rect{600, 250, 400, 300}},
		{"centered up", Rect{120, 100, 400, 300}, bounds, "up", true, Rect{300, 0, 400, 300}},
		{"centered down", Rect{120, 100, 400, 300}, bounds, "down", true, Rect{300, 500, 400, 300}},
		{"taller than bounds left", Rect{120, -50, 400, 900}, bounds, "left", false, Rect{0, 0, 400, 800}},
		{"exactly as tall right", Rect{120, 30, 400, 800}, bounds, "right", false, Rect{600, 0, 400, 800}},
		{"wider than bounds up", Rect{-20, 100, 1200, 300}, bounds, "up", false, Rect{0, 0, 1000, 300}},
		{"negative origin right", Rect{-700, 50, 400, 300}, Rect{-1000, -200, 1000, 800}, "right", false, Rect{-400, 50, 400, 300}},
		{"negative origin down", Rect{-700, 50, 400, 300}, Rect{-1000, -200, 1000, 800}, "down", false, Rect{-700, 300, 400, 300}},
		{"odd centered left", Rect{10, 10, 301, 201}, bounds, "left", true, Rect{0, 299, 301, 201}},
		{"odd uncentered left", Rect{10, 10, 301, 201}, bounds, "left", false, Rect{0, 10, 301, 201}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			{
				got := moveWindowWithCentering(tc.w, tc.f, tc.dir, tc.centered)
				require.Equalf(t, tc.want, got, "moveWindowWithCentering(%+v, %+v, %q, %v) = %+v; want %+v", tc.w, tc.f, tc.dir, tc.centered, got, tc.want)
			}
		})
	}
	for _, w := range []Rect{{120, 100, 400, 300}, {10, 10, 301, 201}, {-20, 100, 1200, 300}} {
		for _, dir := range []string{"left", "right", "up", "down"} {
			{
				got, want := moveWindow(w, bounds, dir), moveWindowWithCentering(w, bounds, dir, true)
				require.Equalf(t, want, got, "moveWindow(%+v, %q) = %+v; want centered %+v", w, dir, got, want)
			}
		}
	}
}

func TestDefaultSettingsPreserveOneShotPlacementCatalogue(t *testing.T) {
	window := Rect{X: 40, Y: 70, Width: 800, Height: 600}
	displays := []Display{
		{Frame: Rect{X: 0, Y: 0, Width: 1920, Height: 1080}, Visible: Rect{X: 0, Y: 24, Width: 1920, Height: 1056}},
		{Frame: Rect{X: -1280, Y: 0, Width: 1280, Height: 1024}, Visible: Rect{X: -1280, Y: 0, Width: 1280, Height: 1000}},
	}
	session := newActionSession(DefaultSettings())
	for _, definition := range actionDefinitions {
		got, err := session.staticPlacement(window, displays, 0, definition.Name)
		legacy, legacyErr := Placement(window, displays, 0, definition.Name)
		if (err != nil) != (legacyErr != nil) || (err != nil && err.Error() != legacyErr.Error()) {
			assert.Failf(t, "test failure", "default configured placement for %q error = %v, legacy error = %v", definition.Name, err, legacyErr)
			continue
		}
		if err != nil {
			continue
		}
		assert.Equalf(t, legacy, got, "default configured placement for %q = %+v, want legacy %+v", definition.Name, got, legacy)
	}
}
