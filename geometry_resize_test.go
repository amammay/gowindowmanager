package main

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMinimumWindowFraction(t *testing.T) {
	for _, tc := range []struct {
		name     string
		in, want float64
	}{
		{"quarter", 0.25, 0.25},
		{"zero", 0, 0},
		{"one", 1, 1},
		{"half", 0.5, 0.5},
		{"negative", -0.1, 0.25},
		{"above one", 1.5, 0.25},
		{"NaN", math.NaN(), 0.25},
		{"positive infinity", math.Inf(1), 0.25},
		{"negative infinity", math.Inf(-1), 0.25},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := minimumWindowFraction(tc.in)
			if got != tc.want && !(math.IsNaN(got) && math.IsNaN(tc.want)) {
				t.Errorf("minimumWindowFraction(%v) = %v; want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestResizePlacementWithMinimums(t *testing.T) {
	bounds := Rect{0, 0, 1000, 800}
	tests := []struct {
		name       string
		window     Rect
		action     string
		minW, minH float64
		want       Rect
	}{
		{"smaller at default minimums", Rect{300, 200, 400, 300}, "smaller", .25, .25, Rect{315, 215, 370, 270}},
		{"smaller rejected by width minimum", Rect{300, 200, 400, 300}, "smaller", .375, .25, Rect{300, 200, 400, 300}},
		{"smaller rejected by height minimum", Rect{300, 200, 400, 300}, "smaller", .25, .375, Rect{300, 200, 400, 300}},
		{"smaller-width height not below minimum", Rect{300, 200, 400, 300}, "smaller-width", .25, .375, Rect{315, 200, 370, 300}},
		{"smaller-height width not below minimum", Rect{300, 200, 400, 300}, "smaller-height", .375, .25, Rect{300, 215, 400, 270}},
		{"tiny window rejected at default minimum", Rect{100, 100, 40, 40}, "smaller", .25, .25, Rect{100, 100, 40, 40}},
		{"tiny window allowed at zero minimum", Rect{100, 100, 40, 40}, "smaller", 0, 0, Rect{115, 115, 10, 10}},
		{"fraction 1 rejects any shrink", Rect{300, 200, 400, 300}, "smaller", 1, 1, Rect{300, 200, 400, 300}},
		{"larger is never rejected", Rect{300, 200, 400, 300}, "larger", 1, 1, Rect{285, 185, 430, 330}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := resizePlacementWithMinimums(tc.window, bounds, tc.action, 30, 30, tc.minW, tc.minH)
			assert.Equalf(t, tc.want, got, "got %+v; want %+v", got, tc.want)
		})
	}
}

func TestHalfDoublePlacementWithMinimums(t *testing.T) {
	bounds := Rect{0, 0, 1000, 800}
	window := Rect{200, 200, 600, 300}
	tests := []struct {
		name       string
		action     string
		minW, minH float64
		want       Rect
	}{
		{"halve width at default minimums", "halve-width-left", .25, .25, Rect{200, 200, 300, 300}},
		{"halve width rejected by width minimum", "halve-width-left", .375, .25, Rect{200, 200, 600, 300}},
		{"halve height rejected by default minimum", "halve-height-up", .25, .25, Rect{200, 200, 600, 300}},
		{"halve height allowed at lower minimum", "halve-height-up", .25, .125, Rect{200, 200, 600, 150}},
		{"halve height down at lower minimum", "halve-height-down", .25, .125, Rect{200, 350, 600, 150}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := halfDoublePlacementWithMinimums(window, bounds, tc.action, tc.minW, tc.minH)
			assert.Equalf(t, tc.want, got, "got %+v; want %+v", got, tc.want)
		})
	}
	for _, action := range []string{"halve-height-up", "halve-height-down", "halve-width-left", "halve-width-right", "double-height-up", "double-height-down", "double-width-left", "double-width-right"} {
		for _, w := range []Rect{{200, 200, 600, 300}, {300, 350, 100, 100}} {
			{
				got, want := halfDoublePlacementWithMinimums(w, bounds, action, .25, .25), halfDoublePlacement(w, bounds, action)
				assert.Equalf(t, want, got, "%s %+v with default minimums = %+v; want %+v", action, w, got, want)
			}
		}
	}
	for _, action := range []string{"larger", "smaller", "larger-width", "smaller-width", "larger-height", "smaller-height"} {
		for _, w := range []Rect{{300, 200, 400, 300}, {0, 0, 400, 800}} {
			{
				got, want := resizePlacementWithMinimums(w, bounds, action, 30, 30, .25, .25), resizePlacement(w, bounds, action)
				assert.Equalf(t, want, got, "%s %+v with default minimums = %+v; want %+v", action, w, got, want)
			}
		}
	}
}

func TestResizeStepActions(t *testing.T) {
	bounds := Rect{100, 200, 800, 600}
	ds := []Display{{Visible: bounds}}
	tests := []struct {
		name, action string
		window, want Rect
	}{
		{"larger", "larger", Rect{300, 400, 300, 240}, Rect{285, 385, 330, 270}},
		{"smaller", "smaller", Rect{300, 400, 300, 240}, Rect{315, 415, 270, 210}},
		{"larger-width", "larger-width", Rect{300, 400, 300, 240}, Rect{285, 400, 330, 240}},
		{"smaller-width", "smaller-width", Rect{300, 400, 300, 240}, Rect{315, 400, 270, 240}},
		{"larger-height", "larger-height", Rect{300, 400, 300, 240}, Rect{300, 385, 300, 270}},
		{"smaller-height", "smaller-height", Rect{300, 400, 300, 240}, Rect{300, 415, 300, 210}},
		{"left-curtain", "larger", Rect{100, 350, 200, 160}, Rect{100, 335, 230, 190}},
		{"right-curtain", "larger", Rect{700, 350, 200, 160}, Rect{670, 335, 230, 190}},
		{"top-curtain", "larger-height", Rect{300, 200, 200, 160}, Rect{300, 200, 200, 190}},
		{"bottom-curtain", "larger-height", Rect{300, 640, 200, 160}, Rect{300, 610, 200, 190}},
		{"fully-maximized-smaller", "smaller", bounds, Rect{115, 215, 770, 570}},
		{"fully-maximized-smaller-width", "smaller-width", bounds, Rect{115, 200, 770, 600}},
		{"minimum-rejection", "smaller", Rect{300, 400, 110, 110}, Rect{300, 400, 110, 110}},
		{"minimum-checks-both-axes", "smaller-height", Rect{300, 400, 90, 200}, Rect{300, 400, 90, 200}},
		{"height-smaller-exempts-max-height-curtain", "smaller-height", bounds, Rect{100, 215, 800, 570}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Placement(tt.window, ds, 0, tt.action)
			require.NoError(t, err)
			require.Equalf(t, tt.want, got, "got %+v want %+v", got, tt.want)
		})
	}
}

func TestHalfDoubleAnchoringAndBounds(t *testing.T) {
	bounds := Rect{100, 200, 800, 600}
	w := Rect{300, 350, 500, 400}
	ds := []Display{{Visible: bounds}}
	tests := []struct {
		action string
		want   Rect
	}{
		{"halve-height-up", Rect{300, 350, 500, 200}}, {"halve-height-down", Rect{300, 550, 500, 200}},
		{"halve-width-left", Rect{300, 350, 250, 400}}, {"halve-width-right", Rect{550, 350, 250, 400}},
	}
	for _, tt := range tests {
		t.Run(tt.action, func(t *testing.T) {
			got, err := Placement(w, ds, 0, tt.action)
			require.NoError(t, err)
			require.Equalf(t, tt.want, got, "got %+v want %+v", got, tt.want)
		})
	}
	doubleFrame := Rect{450, 350, 350, 250}
	for _, tt := range []struct {
		action string
		want   Rect
	}{{"double-height-up", Rect{450, 200, 350, 500}}, {"double-height-down", Rect{450, 300, 350, 500}}, {"double-width-left", Rect{100, 350, 700, 250}}, {"double-width-right", Rect{200, 350, 700, 250}}} {
		t.Run(tt.action, func(t *testing.T) {
			got := mustPlacement(t, doubleFrame, ds, tt.action)
			assert.Equalf(t, tt.want, got, "%s got %+v want %+v", tt.action, got, tt.want)
		})
	}
	negative := mustPlacement(t, Rect{-900, -100, 100, 100}, []Display{{Visible: Rect{-1000, -200, 800, 600}}}, "double-width-left")
	require.Equalf(t, Rect{-1000, -100, 200, 100}, negative, "negative-origin result %+v", negative)
	clamped := mustPlacement(t, Rect{200, 300, 500, 150}, ds, "double-width-right")
	require.Equalf(t, Rect{100, 300, 800, 150}, clamped, "oversized double result %+v", clamped)
	{
		got := mustPlacement(t, Rect{300, 350, 100, 100}, ds, "halve-width-left")
		require.Equalf(t, Rect{300, 350, 100, 100}, got, "minimum half result %+v", got)
	}
}

func TestResizeActionsAreListedAndConfigurable(t *testing.T) {
	for _, action := range []string{"larger", "smaller", "larger-width", "smaller-width", "larger-height", "smaller-height", "halve-height-up", "halve-height-down", "halve-width-left", "halve-width-right", "double-height-up", "double-height-down", "double-width-left", "double-width-right"} {
		assert.Truef(t, IsAction(action), "not in action catalogue: %s", action)
		{
			_, err := validateShortcuts([]Shortcut{{Key: "A", Modifiers: []string{"Control"}, Action: action}})
			assert.NoErrorf(t, err, "not accepted as configured action %s: %v", action, err)
		}
	}
}

func TestResizePlacementWithStepsUsesConfiguredSteps(t *testing.T) {
	bounds := Rect{0, 0, 1000, 800}
	window := Rect{300, 200, 400, 300}
	tests := []struct {
		action              string
		sizeStep, widthStep float64
		want                Rect
	}{
		{"larger", 50, 10, Rect{275, 175, 450, 350}},
		{"smaller", 50, 10, Rect{325, 225, 350, 250}},
		{"larger-width", 50, 10, Rect{295, 200, 410, 300}},
		{"smaller-width", 50, 10, Rect{305, 200, 390, 300}},
		{"larger-height", 50, 10, Rect{300, 175, 400, 350}},
		{"smaller-height", 50, 10, Rect{300, 225, 400, 250}},
		{"larger-width", 50, 15, Rect{293, 200, 415, 300}},
		{"smaller-width", 50, 15, Rect{308, 200, 385, 300}},
		{"smaller", 200, 10, Rect{300, 200, 400, 300}},
	}
	for _, tt := range tests {
		t.Run(tt.action, func(t *testing.T) {
			got := resizePlacementWithSteps(window, bounds, tt.action, tt.sizeStep, tt.widthStep)
			require.Equalf(t, tt.want, got, "resizePlacementWithSteps(%s, %v, %v) = %+v; want %+v", tt.action, tt.sizeStep, tt.widthStep, got, tt.want)
		})
	}
}

func TestResizePlacementDefaultStepsUnchanged(t *testing.T) {
	bounds := Rect{0, 0, 1000, 800}
	windows := []Rect{{300, 200, 400, 300}, {0, 0, 400, 800}}
	for _, action := range []string{"larger", "smaller", "larger-width", "smaller-width", "larger-height", "smaller-height"} {
		for _, w := range windows {
			{
				got, want := resizePlacementWithSteps(w, bounds, action, 30, 30), resizePlacement(w, bounds, action)
				require.Equalf(t, want, got, "%s on %+v with 30/30 steps = %+v; want default %+v", action, w, got, want)
			}
		}
	}
}

func TestResizePlacementWithCurtain(t *testing.T) {
	bounds := Rect{0, 0, 1000, 800}
	for _, tc := range []struct {
		name      string
		window    Rect
		action    string
		curtain   bool
		shrinkMax bool
		want      Rect
	}{
		{"smaller pinned top and bottom keeps height", Rect{0, 0, 500, 800}, "smaller", true, false, Rect{0, 0, 470, 800}},
		{"smaller flag shrinks pinned height", Rect{0, 0, 500, 800}, "smaller", true, true, Rect{0, 15, 470, 770}},
		{"smaller-height pinned", Rect{0, 0, 500, 800}, "smaller-height", true, false, Rect{0, 15, 500, 770}},
		{"smaller-height ignores flag", Rect{0, 0, 500, 800}, "smaller-height", true, true, Rect{0, 15, 500, 770}},
		{"larger ignores flag", Rect{0, 0, 500, 800}, "larger", true, true, Rect{0, 0, 530, 800}},
		{"smaller right-pinned", Rect{500, 100, 500, 400}, "smaller", true, false, Rect{530, 115, 470, 370}},
		{"smaller no curtain centered", Rect{500, 100, 500, 400}, "smaller", false, false, Rect{515, 115, 470, 370}},
		{"smaller-width no curtain centered", Rect{500, 100, 500, 400}, "smaller-width", false, false, Rect{515, 100, 470, 400}},
		{"smaller top-pinned", Rect{300, 0, 400, 300}, "smaller", true, false, Rect{315, 0, 370, 270}},
		{"smaller top-pinned no curtain", Rect{300, 0, 400, 300}, "smaller", false, false, Rect{315, 15, 370, 270}},
		{"smaller bottom-pinned", Rect{300, 500, 400, 300}, "smaller", true, false, Rect{315, 530, 370, 270}},
		{"smaller bottom-pinned no curtain", Rect{300, 500, 400, 300}, "smaller", false, false, Rect{315, 515, 370, 270}},
		{"smaller-width left and right pinned keeps width", Rect{0, 100, 1000, 400}, "smaller-width", true, false, Rect{0, 100, 1000, 400}},
		{"smaller-width no curtain", Rect{0, 100, 1000, 400}, "smaller-width", false, false, Rect{15, 100, 970, 400}},
		{"smaller fully maximized", Rect{0, 0, 1000, 800}, "smaller", true, false, Rect{15, 15, 970, 770}},
		{"smaller fully maximized ignores settings", Rect{0, 0, 1000, 800}, "smaller", false, true, Rect{15, 15, 970, 770}},
		{"smaller free window ignores settings", Rect{300, 200, 400, 300}, "smaller", false, true, Rect{315, 215, 370, 270}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := curtainResize(tc.window, bounds, tc.action, 30, 30, .25, .25, 0, tc.curtain, tc.shrinkMax)
			require.Equalf(t, tc.want, got, "%s on %+v (curtain=%v, shrinkMax=%v) = %+v; want %+v", tc.action, tc.window, tc.curtain, tc.shrinkMax, got, tc.want)
		})
	}
	for _, action := range []string{"larger", "smaller", "larger-width", "smaller-width", "larger-height", "smaller-height"} {
		for _, w := range []Rect{{300, 200, 400, 300}, {0, 0, 400, 800}, {500, 100, 500, 400}} {
			want := resizePlacement(w, bounds, action)
			{
				got := curtainResize(w, bounds, action, 30, 30, .25, .25, 0, true, false)
				require.Equalf(t, want, got, "%s on %+v with curtain defaults = %+v; want %+v", action, w, got, want)
			}
		}
	}
}

func TestResizePlacementWithCurtainGap(t *testing.T) {
	bounds := Rect{0, 0, 1000, 800}
	for _, tc := range []struct {
		name   string
		window Rect
		action string
		gap    float64
		want   Rect
	}{
		// Right edge 7 points inside: within the 10-point gap tolerance, so it is pinned
		// to maxX - gap. Growing 30 points: X = 1000 - 523 - 10 = 467.
		{"gap 10 right edge within gap pins to maxX-gap", Rect{500, 100, 493, 400}, "larger-width", 10, Rect{467, 100, 523, 400}},
		// Same window with gaps off: 7 points is outside the 5-point tolerance, so no pin.
		// The grown window starts at X=485 and is clamped to maxX-width = 477.
		{"gap 0 right edge at 7 points is not pinned", Rect{500, 100, 493, 400}, "larger-width", 0, Rect{477, 100, 523, 400}},
		// Left and right edges both within 10 points: width 1000-2*10 at x=10.
		{"gap 10 left and right within gap take width 980 at x 10", Rect{5, 100, 990, 400}, "larger-width", 10, Rect{10, 100, 980, 400}},
		// Top edge 5 points inside: pinned to Y=gap. Grown height 330, Y = 5-15 = -10 pinned to 10.
		{"gap 10 top edge pins to Y=10", Rect{300, 5, 400, 300}, "larger-height", 10, Rect{300, 10, 400, 330}},
		// Bottom edge 5 points inside: bottom pinned to maxY-gap = 790. Height 375, Y = 800-375-10 = 415.
		{"gap 10 bottom edge pins bottom to 790", Rect{300, 450, 400, 345}, "larger-height", 10, Rect{300, 415, 400, 375}},
		// Top and bottom both within 10 points: height 800-2*10 = 780 at Y=10.
		{"gap 10 top and bottom within gap take height 780 at Y 10", Rect{300, 5, 400, 790}, "larger-height", 10, Rect{300, 10, 400, 780}},
		// Top edge 8 points inside: against the top with gap 10, so pinned to Y=10.
		{"gap 10 top edge at 8 points pins to Y=10", Rect{300, 8, 400, 300}, "larger-height", 10, Rect{300, 10, 400, 330}},
		// With gaps off, 8 points is outside the 5-point tolerance: the grown window
		// starts at Y=-7 and is clamped to the visible top, Y=0.
		{"gap 0 top edge at 8 points is not pinned", Rect{300, 8, 400, 300}, "larger-height", 0, Rect{300, 0, 400, 330}},
		// All four edges within 10 points: maximized, so smaller shrinks both axes
		// around the centre (the maximized branch) instead of pinning.
		{"gap 10 maximized within gap smaller shrinks both axes", Rect{5, 5, 990, 790}, "smaller", 10, Rect{20, 20, 960, 760}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := curtainResize(tc.window, bounds, tc.action, 30, 30, .25, .25, tc.gap, true, false)
			require.Equalf(t, tc.want, got, "%s on %+v (gap=%v) = %+v; want %+v", tc.action, tc.window, tc.gap, got, tc.want)
		})
	}
}

func TestResizePlacementWithCurtainNegativeGapIsZero(t *testing.T) {
	bounds := Rect{0, 0, 1000, 800}
	windows := []Rect{
		{500, 100, 493, 400},
		{5, 100, 990, 400},
		{300, 5, 400, 790},
		{300, 8, 400, 300},
		{5, 5, 990, 790},
		{300, 200, 400, 300},
	}
	for _, action := range []string{"larger", "smaller", "larger-width", "smaller-width", "larger-height", "smaller-height"} {
		for _, w := range windows {
			for _, shrinkMax := range []bool{false, true} {
				zero := curtainResize(w, bounds, action, 30, 30, .25, .25, 0, true, shrinkMax)
				{
					got := curtainResize(w, bounds, action, 30, 30, .25, .25, -10, true, shrinkMax)
					require.Equalf(t, zero, got, "%s on %+v with gap -10 (shrinkMax=%v) = %+v; want gap 0 result %+v", action, w, shrinkMax, got, zero)
				}
			}
		}
	}
	{
		got := curtainResize(Rect{5, 100, 990, 400}, bounds, "larger-width", 30, 30, .25, .25, -10, true, false)
		require.Equalf(t, Rect{0, 100, 1000, 400}, got, "larger-width both edges with gap -10 = %+v; want {0 100 1000 400}", got)
	}
}

// curtainResize calls resizePlacementWithCurtain with the positional arguments
// the curtain tests were written against.
func curtainResize(w, bounds Rect, action string, sizeStep, widthStep, minWidthFraction, minHeightFraction, gap float64, curtain, smallerShrinksMaximizedHeight bool) Rect {
	return resizePlacementWithCurtain(resizeRequest{
		Window: w, Bounds: bounds, Action: action,
		SizeStep: sizeStep, WidthStep: widthStep,
		MinWidthFraction: minWidthFraction, MinHeightFraction: minHeightFraction,
		Gap: gap, Curtain: curtain, SmallerShrinksMaximizedHeight: smallerShrinksMaximizedHeight,
	})
}
