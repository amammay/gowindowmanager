package main

import (
	"math"
	"reflect"
	"testing"
)

func TestMinimumWindowFraction(t *testing.T) {
	for _, tc := range []struct{ in, want float64 }{
		{0.25, 0.25},
		{0, 0},
		{1, 1},
		{0.5, 0.5},
		{-0.1, 0.25},
		{1.5, 0.25},
		{math.NaN(), 0.25},
		{math.Inf(1), 0.25},
		{math.Inf(-1), 0.25},
	} {
		if got := minimumWindowFraction(tc.in); got != tc.want && !(math.IsNaN(got) && math.IsNaN(tc.want)) {
			t.Errorf("minimumWindowFraction(%v) = %v; want %v", tc.in, got, tc.want)
		}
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
			if got := resizePlacementWithMinimums(tc.window, bounds, tc.action, 30, 30, tc.minW, tc.minH); got != tc.want {
				t.Errorf("got %+v; want %+v", got, tc.want)
			}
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
			if got := halfDoublePlacementWithMinimums(window, bounds, tc.action, tc.minW, tc.minH); got != tc.want {
				t.Errorf("got %+v; want %+v", got, tc.want)
			}
		})
	}
	for _, action := range []string{"halve-height-up", "halve-height-down", "halve-width-left", "halve-width-right", "double-height-up", "double-height-down", "double-width-left", "double-width-right"} {
		for _, w := range []Rect{{200, 200, 600, 300}, {300, 350, 100, 100}} {
			if got, want := halfDoublePlacementWithMinimums(w, bounds, action, .25, .25), halfDoublePlacement(w, bounds, action); got != want {
				t.Errorf("%s %+v with default minimums = %+v; want %+v", action, w, got, want)
			}
		}
	}
	for _, action := range []string{"larger", "smaller", "larger-width", "smaller-width", "larger-height", "smaller-height"} {
		for _, w := range []Rect{{300, 200, 400, 300}, {0, 0, 400, 800}} {
			if got, want := resizePlacementWithMinimums(w, bounds, action, 30, 30, .25, .25), resizePlacement(w, bounds, action); got != want {
				t.Errorf("%s %+v with default minimums = %+v; want %+v", action, w, got, want)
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
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("got %+v want %+v", got, tt.want)
			}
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
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Fatalf("got %+v want %+v", got, tt.want)
			}
		})
	}
	doubleFrame := Rect{450, 350, 350, 250}
	for _, tt := range []struct {
		action string
		want   Rect
	}{{"double-height-up", Rect{450, 200, 350, 500}}, {"double-height-down", Rect{450, 300, 350, 500}}, {"double-width-left", Rect{100, 350, 700, 250}}, {"double-width-right", Rect{200, 350, 700, 250}}} {
		if got := mustPlacement(t, doubleFrame, ds, tt.action); got != tt.want {
			t.Errorf("%s got %+v want %+v", tt.action, got, tt.want)
		}
	}
	negative := mustPlacement(t, Rect{-900, -100, 100, 100}, []Display{{Visible: Rect{-1000, -200, 800, 600}}}, "double-width-left")
	if negative != (Rect{-1000, -100, 200, 100}) {
		t.Fatalf("negative-origin result %+v", negative)
	}
	clamped := mustPlacement(t, Rect{200, 300, 500, 150}, ds, "double-width-right")
	if clamped != (Rect{100, 300, 800, 150}) {
		t.Fatalf("oversized double result %+v", clamped)
	}
	if got := mustPlacement(t, Rect{300, 350, 100, 100}, ds, "halve-width-left"); got != (Rect{300, 350, 100, 100}) {
		t.Fatalf("minimum half result %+v", got)
	}
}

func mustPlacement(t *testing.T, w Rect, ds []Display, action string) Rect {
	t.Helper()
	got, err := Placement(w, ds, 0, action)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestResizeActionsAreListedAndConfigurable(t *testing.T) {
	for _, action := range []string{"larger", "smaller", "larger-width", "smaller-width", "larger-height", "smaller-height", "halve-height-up", "halve-height-down", "halve-width-left", "halve-width-right", "double-height-up", "double-height-down", "double-width-left", "double-width-right"} {
		if !IsAction(action) {
			t.Errorf("not in action catalogue: %s", action)
		}
		if _, err := validateShortcuts([]Shortcut{{Key: "A", Modifiers: []string{"Control"}, Action: action}}); err != nil {
			t.Errorf("not accepted as configured action %s: %v", action, err)
		}
	}
}

func TestBestDisplayOverlapAndPrimaryTie(t *testing.T) {
	ds := []Display{{Frame: Rect{0, 0, 100, 100}, Visible: Rect{0, 0, 100, 100}}, {Frame: Rect{100, 0, 100, 100}, Visible: Rect{100, 0, 100, 100}}}
	// As upstream screenContaining, an exact overlap tie goes to the first ordered display.
	if got := BestDisplay(Rect{90, 0, 20, 100}, ds, 1); got != 0 {
		t.Fatalf("tie chose %d, want first ordered 0", got)
	}
	if got := BestDisplay(Rect{500, 0, 20, 100}, ds, 1); got != 1 {
		t.Fatalf("no overlap chose %d, want primary 1", got)
	}
	if got := BestDisplay(Rect{10, 0, 120, 100}, ds, 1); got != 0 {
		t.Fatalf("largest overlap chose %d, want 0", got)
	}
}

func TestPlacementNegativeOriginAndOddWidth(t *testing.T) {
	ds := []Display{{Frame: Rect{-1441, -20, 1441, 900}, Visible: Rect{-1441, -20, 1441, 900}}}
	left, _ := Placement(Rect{-1441, 0, 400, 500}, ds, 0, "left")
	right, _ := Placement(Rect{-1441, 0, 400, 500}, ds, 0, "right")
	if left.X != -1441 || left.Width != 720 || right.X != -720 || right.Width != 720 {
		t.Fatalf("unexpected split: %#v %#v", left, right)
	}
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
	if got := BestDisplay(window, displays, 0); got != 1 {
		t.Fatalf("selected display %d, want upper display 1", got)
	}
	want := map[string]Rect{
		"left":     {X: -80, Y: -680, Width: 475, Height: 650},
		"right":    {X: 395, Y: -680, Width: 475, Height: 650},
		"maximize": {X: -80, Y: -680, Width: 950, Height: 650},
	}
	for action, expected := range want {
		got, err := Placement(window, displays, 0, action)
		if err != nil {
			t.Fatal(err)
		}
		if got != expected {
			t.Errorf("%s got %#v, want %#v", action, got, expected)
		}
	}
}

func TestActionCatalogAndOrientationGeometry(t *testing.T) {
	if !IsAction("left") || !IsAction("display-1") || !IsAction("display-nine") || IsAction("left-sideways") {
		t.Fatal("action aliases or validation are incorrect")
	}
	if len(ActionList()) < 100 {
		t.Fatalf("catalog unexpectedly small: %d", len(ActionList()))
	}
	landscape := Rect{X: -11, Y: 4, Width: 1001, Height: 701}
	portrait := Rect{X: -11, Y: 4, Width: 701, Height: 1001}
	grid := func(frame Rect, name string) Rect {
		r, err := Placement(frame, []Display{{Frame: frame, Visible: frame}}, 0, name)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if got := grid(landscape, "top-left-third"); got != (Rect{X: -11, Y: 4.5, Width: 667, Height: 350}) {
		t.Fatalf("landscape top-left-third: %#v", got)
	}
	if got := grid(portrait, "top-left-third"); got != (Rect{X: -11, Y: 4, Width: 350, Height: 667}) {
		t.Fatalf("portrait top-left-third: %#v", got)
	}
	if got := grid(portrait, "top-right-third"); got != (Rect{X: 339.5, Y: 4, Width: 350, Height: 667}) {
		t.Fatalf("portrait top-right-third: %#v", got)
	}
	for _, action := range []string{"top-left-third", "top-right-third"} {
		r := grid(portrait, action)
		if r.X < portrait.X || r.Y < portrait.Y || r.maxX() > portrait.maxX() || r.maxY() > portrait.maxY() {
			t.Fatalf("%s escaped its visible frame: %#v", action, r)
		}
	}
	if got := grid(portrait, "top-center-sixth"); got != (Rect{X: -11, Y: 339, Width: 350, Height: 333}) {
		t.Fatalf("portrait sixth transpose: %#v", got)
	}
	if got := grid(portrait, "top-center-left-eighth"); got != (Rect{X: 339, Y: 4, Width: 350, Height: 250}) {
		t.Fatalf("portrait eighth ordinal: %#v", got)
	}
	if got := grid(landscape, "center-half"); got != (Rect{X: 239, Y: 4, Width: 501, Height: 701}) {
		t.Fatalf("landscape center-half: %#v", got)
	}
	if got := grid(portrait, "center-half"); got != (Rect{X: -11, Y: 254, Width: 701, Height: 501}) {
		t.Fatalf("portrait center-half: %#v", got)
	}
	if got := grid(landscape, "sixth-vertical-eighth"); got != (Rect{X: 614, Y: 4, Width: 125, Height: 701}) {
		t.Fatalf("vertical eighth: %#v", got)
	}
	if got := grid(portrait, "last-vertical-sixth"); got != (Rect{X: -11, Y: 838, Width: 701, Height: 167}) {
		t.Fatalf("portrait vertical sixth: %#v", got)
	}
}

func TestDisplayOrderingTransfersAndSpecificDisplay(t *testing.T) {
	screens := []Display{
		{Frame: Rect{X: 0, Y: 0, Width: 1000, Height: 800}, Visible: Rect{X: 0, Y: 20, Width: 1000, Height: 760}},
		{Frame: Rect{X: 1000, Y: 0, Width: 1440, Height: 900}, Visible: Rect{X: 1000, Y: 30, Width: 1440, Height: 850}},
	}
	window := Rect{X: 0, Y: 20, Width: 500, Height: 380}
	got, err := Placement(window, screens, 0, "next-display")
	if err != nil {
		t.Fatal(err)
	}
	if got != (Rect{X: 1000, Y: 30, Width: 500, Height: 380}) {
		t.Fatalf("corner transfer: %#v", got)
	}
	got, err = Placement(Rect{X: 0, Y: 20, Width: 1000, Height: 760}, screens, 0, "next-display")
	if err != nil {
		t.Fatal(err)
	}
	if got != (Rect{X: 1000, Y: 30, Width: 1440, Height: 850}) {
		t.Fatalf("maximize transfer: %#v", got)
	}
	got, err = Placement(Rect{X: 1000, Y: 30, Width: 1440, Height: 850}, screens, 0, "display-one")
	if err != nil {
		t.Fatal(err)
	}
	if got != (Rect{X: 0, Y: 20, Width: 1000, Height: 760}) {
		t.Fatalf("specific display transfer: %#v", got)
	}
	if _, err = Placement(window, screens, 0, "display-three"); err == nil {
		t.Fatal("missing display should be an error")
	}
	if got := transferRect(window, Rect{}, screens[1].Visible, 4); got != window {
		t.Fatalf("empty source frame changed window: %#v", got)
	}
	portrait := Rect{X: 2440, Y: 0, Width: 900, Height: 1440}
	got = transferRect(Rect{X: 0, Y: 0, Width: 720, Height: 900}, Rect{X: 0, Y: 0, Width: 1440, Height: 900}, portrait, 4)
	if got.Y != 270 || got.Height != 900 {
		t.Fatalf("orientation transfer: %#v", got)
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
			if got := specifiedRect(tt.frame, tt.width, tt.height); got != tt.want {
				t.Fatalf("specifiedRect = %+v; want %+v", got, tt.want)
			}
		})
	}
}

func TestSpecifiedPlacementUsesDefaultSizeAndIsListed(t *testing.T) {
	if !IsAction("specified") {
		t.Fatal("specified is not in the action catalogue")
	}
	if _, err := validateShortcuts([]Shortcut{{Key: "A", Modifiers: []string{"Control"}, Action: "specified"}}); err != nil {
		t.Fatalf("specified not accepted as configured action: %v", err)
	}
	ds := []Display{{Frame: Rect{0, 0, 1920, 1080}, Visible: Rect{0, 25, 1920, 1055}}}
	if got := mustPlacement(t, Rect{10, 10, 20, 20}, ds, "specified"); got != (Rect{120, 27, 1680, 1050}) {
		t.Fatalf("one-shot specified = %+v", got)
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
			if got := almostMaximizeRect(tt.frame, tt.widthFrac, tt.heightFrac); got != tt.want {
				t.Fatalf("almostMaximizeRect = %+v; want %+v", got, tt.want)
			}
		})
	}
}

func TestAlmostMaximizeOneShotUsesDefaultFractions(t *testing.T) {
	ds := []Display{{Frame: Rect{0, 0, 1920, 1080}, Visible: Rect{0, 25, 1920, 1055}}}
	if got := mustPlacement(t, Rect{10, 10, 20, 20}, ds, "almost-maximize"); got != (Rect{96, 77, 1728, 950}) {
		t.Fatalf("one-shot almost-maximize = %+v", got)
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
			if got := resizePlacementWithSteps(window, bounds, tt.action, tt.sizeStep, tt.widthStep); got != tt.want {
				t.Fatalf("resizePlacementWithSteps(%s, %v, %v) = %+v; want %+v", tt.action, tt.sizeStep, tt.widthStep, got, tt.want)
			}
		})
	}
}

func TestResizePlacementDefaultStepsUnchanged(t *testing.T) {
	bounds := Rect{0, 0, 1000, 800}
	windows := []Rect{{300, 200, 400, 300}, {0, 0, 400, 800}}
	for _, action := range []string{"larger", "smaller", "larger-width", "smaller-width", "larger-height", "smaller-height"} {
		for _, w := range windows {
			if got, want := resizePlacementWithSteps(w, bounds, action, 30, 30), resizePlacement(w, bounds, action); got != want {
				t.Fatalf("%s on %+v with 30/30 steps = %+v; want default %+v", action, w, got, want)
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
			got := resizePlacementWithCurtain(tc.window, bounds, tc.action, 30, 30, .25, .25, 0, tc.curtain, tc.shrinkMax)
			if got != tc.want {
				t.Fatalf("%s on %+v (curtain=%v, shrinkMax=%v) = %+v; want %+v", tc.action, tc.window, tc.curtain, tc.shrinkMax, got, tc.want)
			}
		})
	}
	for _, action := range []string{"larger", "smaller", "larger-width", "smaller-width", "larger-height", "smaller-height"} {
		for _, w := range []Rect{{300, 200, 400, 300}, {0, 0, 400, 800}, {500, 100, 500, 400}} {
			want := resizePlacement(w, bounds, action)
			if got := resizePlacementWithCurtain(w, bounds, action, 30, 30, .25, .25, 0, true, false); got != want {
				t.Fatalf("%s on %+v with curtain defaults = %+v; want %+v", action, w, got, want)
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
			got := resizePlacementWithCurtain(tc.window, bounds, tc.action, 30, 30, .25, .25, tc.gap, true, false)
			if got != tc.want {
				t.Fatalf("%s on %+v (gap=%v) = %+v; want %+v", tc.action, tc.window, tc.gap, got, tc.want)
			}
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
				zero := resizePlacementWithCurtain(w, bounds, action, 30, 30, .25, .25, 0, true, shrinkMax)
				if got := resizePlacementWithCurtain(w, bounds, action, 30, 30, .25, .25, -10, true, shrinkMax); got != zero {
					t.Fatalf("%s on %+v with gap -10 (shrinkMax=%v) = %+v; want gap 0 result %+v", action, w, shrinkMax, got, zero)
				}
			}
		}
	}
	if got := resizePlacementWithCurtain(Rect{5, 100, 990, 400}, bounds, "larger-width", 30, 30, .25, .25, -10, true, false); got != (Rect{0, 100, 1000, 400}) {
		t.Fatalf("larger-width both edges with gap -10 = %+v; want {0 100 1000 400}", got)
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
			if got := centerHalfCycleRect(tc.f, tc.fraction); got != tc.want {
				t.Fatalf("centerHalfCycleRect(%+v, %v) = %+v; want %+v", tc.f, tc.fraction, got, tc.want)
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
			if got := moveWindowResized(tc.w, tc.f, tc.dir, tc.fraction, tc.centered); got != tc.want {
				t.Fatalf("moveWindowResized(%+v, %+v, %q, %v, %v) = %+v; want %+v", tc.w, tc.f, tc.dir, tc.fraction, tc.centered, got, tc.want)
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
			if got := moveWindowWithCentering(tc.w, tc.f, tc.dir, tc.centered); got != tc.want {
				t.Fatalf("moveWindowWithCentering(%+v, %+v, %q, %v) = %+v; want %+v", tc.w, tc.f, tc.dir, tc.centered, got, tc.want)
			}
		})
	}
	for _, w := range []Rect{{120, 100, 400, 300}, {10, 10, 301, 201}, {-20, 100, 1200, 300}} {
		for _, dir := range []string{"left", "right", "up", "down"} {
			if got, want := moveWindow(w, bounds, dir), moveWindowWithCentering(w, bounds, dir, true); got != want {
				t.Fatalf("moveWindow(%+v, %q) = %+v; want centered %+v", w, dir, got, want)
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
			t.Errorf("default configured placement for %q error = %v, legacy error = %v", definition.Name, err, legacyErr)
			continue
		}
		if err != nil {
			continue
		}
		if got != legacy {
			t.Errorf("default configured placement for %q = %+v, want legacy %+v", definition.Name, got, legacy)
		}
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
		ordering int
		want     []Display
	}{{screenOrderingMidX, []Display{a, c, b}}, {screenOrderingMinX, []Display{a, b, c}}, {screenOrderingYThenMinX, []Display{c, a, b}}} {
		got := OrderedDisplaysByX(displays, tc.ordering)
		for i := range tc.want {
			if got[i].Frame != tc.want[i].Frame {
				t.Errorf("ordering %d position %d = %+v, want %+v", tc.ordering, i, got[i].Frame, tc.want[i].Frame)
			}
		}
	}
	if got, want := OrderedDisplays(displays), OrderedDisplaysByX(displays, screenOrderingYThenMinX); !reflect.DeepEqual(got, want) {
		t.Fatalf("default ordering = %+v, want yThenMinX %+v", got, want)
	}

	for _, tc := range []struct {
		ordering int
		tied     []Display
	}{{screenOrderingMidX, []Display{{Frame: Rect{X: 25, Width: 50, Height: 100}}, {Frame: Rect{Width: 100, Height: 100}}}}, {screenOrderingMinX, []Display{{Frame: Rect{Width: 100, Height: 100}}, {Frame: Rect{Width: 50, Height: 100}}}}, {screenOrderingYThenMinX, []Display{{Frame: Rect{Width: 100, Height: 100}}, {Frame: Rect{Width: 50, Height: 100}}}}} {
		got := OrderedDisplaysByX(tc.tied, tc.ordering)
		if got[0].Frame != tc.tied[0].Frame || got[1].Frame != tc.tied[1].Frame {
			t.Errorf("ordering %d did not preserve input order for a tie: %+v", tc.ordering, got)
		}
	}
}

func TestDisplayTransfersUseConfiguredOrdering(t *testing.T) {
	a := Display{Frame: Rect{X: 0, Y: 100, Width: 100, Height: 100}, Visible: Rect{X: 0, Y: 100, Width: 100, Height: 100}}
	b := Display{Frame: Rect{X: 40, Y: 100, Width: 400, Height: 100}, Visible: Rect{X: 40, Y: 100, Width: 400, Height: 100}}
	c := Display{Frame: Rect{X: 150, Y: 0, Width: 80, Height: 80}, Visible: Rect{X: 150, Y: 0, Width: 80, Height: 80}}
	displays := []Display{a, b, c}
	window := Rect{X: 10, Y: 110, Width: 20, Height: 20}
	for _, tc := range []struct {
		ordering int
		next     Display
		previous Display
		indexed  Display
	}{{screenOrderingMidX, c, b, c}, {screenOrderingMinX, b, c, b}, {screenOrderingYThenMinX, b, c, a}} {
		for _, route := range []struct {
			action string
			dest   Display
		}{{"next-display", tc.next}, {"previous-display", tc.previous}, {"display-two", tc.indexed}} {
			got, err := PlacementWithScreenOrdering(window, displays, 0, route.action, tc.ordering)
			if err != nil {
				t.Fatalf("ordering %d %s: %v", tc.ordering, route.action, err)
			}
			want := transferRect(window, a.Visible, route.dest.Visible, 4)
			if got != want {
				t.Errorf("ordering %d %s = %+v, want %+v", tc.ordering, route.action, got, want)
			}
		}
	}
	defaultGot, err := Placement(window, displays, 0, "next-display")
	if err != nil {
		t.Fatal(err)
	}
	configuredDefault, err := PlacementWithScreenOrdering(window, displays, 0, "next-display", screenOrderingYThenMinX)
	if err != nil || defaultGot != configuredDefault {
		t.Fatalf("default transfer %+v differs from configured default %+v, err=%v", defaultGot, configuredDefault, err)
	}
}

func TestDisplayOrderingPicksFirstOrderedContainingDisplay(t *testing.T) {
	primary := Display{Frame: Rect{1000, 0, 100, 100}, Visible: Rect{1000, 0, 100, 100}}
	first := Display{Frame: Rect{20, 0, 100, 100}, Visible: Rect{20, 0, 100, 100}}
	second := Display{Frame: Rect{0, 0, 100, 100}, Visible: Rect{0, 10, 100, 90}}
	displays := []Display{primary, first, second}
	window := Rect{30, 20, 20, 20}
	for _, order := range []int{screenOrderingMidX, screenOrderingMinX, screenOrderingYThenMinX} {
		got, err := PlacementWithScreenOrdering(window, displays, 0, "left-half", order)
		if err != nil {
			t.Fatal(err)
		}
		// The window lies inside both overlapping displays; the first ordered one wins.
		if want := (Rect{0, 10, 50, 90}); got != want {
			t.Errorf("ordering %d selected %+v; want %+v", order, got, want)
		}
	}
}

func TestOrderedDisplayIndexDistinguishesMatchingFrames(t *testing.T) {
	displays := []Display{
		{Frame: Rect{0, 0, 100, 100}, Visible: Rect{0, 0, 100, 100}},
		{Frame: Rect{0, 0, 100, 100}, Visible: Rect{0, 10, 100, 90}},
	}
	ordered := OrderedDisplaysByX(displays, screenOrderingMinX)
	if got := orderedDisplayIndex(displays, ordered, 1); got != 1 {
		t.Fatalf("index of second display = %d; want 1", got)
	}
}

// TestOrderedDisplaysYThenMinXBands ports upstream 2.0.5 ScreenOrderingTests
// (edb511e), flipped to top-left coordinates.
func TestOrderedDisplaysYThenMinXBands(t *testing.T) {
	d := func(x, y float64) Display { r := Rect{x, y, 1000, 1000}; return Display{Frame: r, Visible: r} }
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
		if got := frames(OrderedDisplaysByX(in, screenOrderingYThenMinX)); !reflect.DeepEqual(got, want) {
			t.Fatalf("staircase %v ordered %v; want %v", frames(in), got, want)
		}
	}
	// A 2x2 grid still reads top to bottom, left to right.
	tl, tr, bl, br := d(0, 0), d(1000, 0), d(0, 1000), d(1000, 1000)
	if got, want := frames(OrderedDisplaysByX([]Display{br, tl, bl, tr}, screenOrderingYThenMinX)), frames([]Display{tl, tr, bl, br}); !reflect.DeepEqual(got, want) {
		t.Fatalf("grid ordered %v; want %v", got, want)
	}
	// A column reads top to bottom.
	top, bottom := d(0, -1000), d(200, 0)
	if got, want := frames(OrderedDisplaysByX([]Display{bottom, top}, screenOrderingYThenMinX)), frames([]Display{top, bottom}); !reflect.DeepEqual(got, want) {
		t.Fatalf("column ordered %v; want %v", got, want)
	}
}
