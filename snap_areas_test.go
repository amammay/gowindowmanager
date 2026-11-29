package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// snapTestOpts returns the defaults with the given short-edge options ignored.
func snapTestOpts(ignored ...snapAreaOption) snapAreaOptions {
	o := defaultSnapAreaOptions()
	for _, i := range ignored {
		o.Ignored |= i
	}
	return o
}

// snapEdge runs edge detection with the default insets and corner size.
func snapEdge(p snapPoint, frame snapFrame, screens []snapFrame, early float64) (directional, bool) {
	d := defaultSnapAreaOptions()
	return snapEdgeDirection(p, frame, screens, snapInsets{Top: d.MarginTop, Bottom: d.MarginBottom, Left: d.MarginLeft, Right: d.MarginRight}, d.CornerSize, early)
}

func TestSnapEdgeDetectionRegions(t *testing.T) {
	frame := snapFrame{0, 0, 1000, 800}
	tests := []struct {
		name string
		p    snapPoint
		want directional
		ok   bool
	}{
		{"bottom-left corner", snapPoint{10, 10}, dirBottomLeft, true},
		{"top-left corner", snapPoint{10, 790}, dirTopLeft, true},
		{"top-right corner", snapPoint{990, 790}, dirTopRight, true},
		{"bottom-right corner", snapPoint{990, 10}, dirBottomRight, true},
		{"left edge", snapPoint{2, 400}, dirLeft, true},
		{"right edge", snapPoint{998, 400}, dirRight, true},
		{"top edge", snapPoint{500, 798}, dirTop, true},
		{"bottom edge", snapPoint{500, 2}, dirBottom, true},
		{"beside the corner square but not in the edge", snapPoint{30, 790}, 0, false},
		{"max x is inside", snapPoint{1000, 400}, dirRight, true},
		{"max y is inside", snapPoint{500, 800}, dirTop, true},
		{"max corner is inside", snapPoint{1000, 800}, dirTopRight, true},
		{"origin is inside", snapPoint{0, 0}, dirBottomLeft, true},
		{"left of frame", snapPoint{-0.5, 400}, 0, false},
		{"above frame", snapPoint{500, 800.5}, 0, false},
		{"right of frame", snapPoint{1000.5, 400}, 0, false},
		{"center", snapPoint{500, 400}, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := snapEdge(tt.p, frame, []snapFrame{frame}, 0)
			assert.Falsef(t, got != tt.want || ok != tt.ok, "snapEdge(%v) = (%v, %v), want (%v, %v)", tt.p, got, ok, tt.want, tt.ok)
		})
	}
}

func TestSnapEdgeDetectionEarlyDistance(t *testing.T) {
	frame := snapFrame{0, 0, 1000, 800}
	tests := []struct {
		name    string
		screens []snapFrame
		p       snapPoint
		early   float64
		want    directional
		ok      bool
	}{
		{"lone display, inside early distance", []snapFrame{frame}, snapPoint{980, 400}, 30, dirRight, true},
		{"lone display, bottom inside early distance", []snapFrame{frame}, snapPoint{500, 20}, 30, dirBottom, true},
		{"lone display, outside early distance", []snapFrame{frame}, snapPoint{500, 40}, 30, 0, false},
		{"center is never a candidate", []snapFrame{frame}, snapPoint{500, 400}, 30, 0, false},
		{"corner wins over early distance", []snapFrame{frame}, snapPoint{10, 790}, 30, dirTopLeft, true},
		{"shared right edge keeps its margin", []snapFrame{frame, {1000, 0, 1000, 800}}, snapPoint{980, 400}, 30, 0, false},
		{"shared right edge still snaps at the margin", []snapFrame{frame, {1000, 0, 1000, 800}}, snapPoint{998, 400}, 30, dirRight, true},
		{"neighbor one point away still shares", []snapFrame{frame, {1001, 0, 1000, 800}}, snapPoint{980, 400}, 30, 0, false},
		{"shorter neighbor, point beside it is unshared", []snapFrame{frame, {1000, 200, 1000, 400}}, snapPoint{980, 700}, 30, dirRight, true},
		{"shorter neighbor, point beside it shares", []snapFrame{frame, {1000, 200, 1000, 400}}, snapPoint{980, 400}, 30, 0, false},
		{"neighbor above shares the top edge", []snapFrame{frame, {0, 800, 1000, 800}}, snapPoint{500, 780}, 30, 0, false},
		{"neighbor above narrower than point is unshared", []snapFrame{frame, {0, 800, 400, 800}}, snapPoint{800, 780}, 30, dirTop, true},
		{"no neighbor above uses early distance", []snapFrame{frame}, snapPoint{500, 780}, 30, dirTop, true},
		{"neighbor below shares the bottom edge", []snapFrame{frame, {0, -800, 1000, 800}}, snapPoint{500, 20}, 30, 0, false},
		// An unshared edge takes the early distance even when it is below the margin.
		{"early distance below margin replaces it when unshared", []snapFrame{frame}, snapPoint{500, 2}, 1, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := snapEdge(tt.p, frame, tt.screens, tt.early)
			assert.Falsef(t, got != tt.want || ok != tt.ok, "snapEdge(%v, early %v) = (%v, %v), want (%v, %v)", tt.p, tt.early, got, ok, tt.want, tt.ok)
		})
	}
}

func TestDefaultMapsSelectByOrientation(t *testing.T) {
	landscape := snapFrame{0, 0, 1000, 800}
	portrait := snapFrame{0, 0, 600, 900}
	square := snapFrame{0, 0, 800, 800}
	if !landscape.isLandscape() || portrait.isLandscape() || square.isLandscape() {
		require.FailNowf(t, "test failure", "isLandscape: landscape=%v portrait=%v square=%v", landscape.isLandscape(), portrait.isLandscape(), square.isLandscape())
	}
	{
		got := defaultSnapLandscape()[dirLeft]
		assert.Equalf(t, compoundSnapArea(compoundLeftTopBottomHalf), got.compound, "default landscape left = %+v", got)
	}
	{
		got := defaultSnapPortrait()[dirLeft]
		assert.Equalf(t, compoundSnapArea(compoundPortraitThirdsSide), got.compound, "default portrait left = %+v", got)
	}

	tests := []struct {
		name  string
		frame snapFrame
		p     snapPoint
		want  string
	}{
		{"landscape left edge is left half", landscape, snapPoint{2, 400}, actLeftHalf},
		{"landscape right edge is right half", landscape, snapPoint{998, 400}, actRightHalf},
		{"landscape bottom is thirds", landscape, snapPoint{500, 2}, actCenterThird},
		{"landscape top is maximize", landscape, snapPoint{500, 798}, actMaximize},
		{"landscape corner", landscape, snapPoint{10, 10}, actBottomLeft},
		{"portrait left edge is thirds", portrait, snapPoint{2, 400}, actCenterThird},
		{"portrait left edge, low", portrait, snapPoint{2, 200}, actLastThird},
		{"portrait bottom short edge beats the side", portrait, snapPoint{2, 100}, actBottomHalf},
		{"portrait bottom is halves", portrait, snapPoint{500, 2}, actRightHalf},
		{"portrait bottom left is halves", portrait, snapPoint{100, 2}, actLeftHalf},
		{"portrait top is maximize", portrait, snapPoint{500, 897}, actMaximize},
		{"square is portrait", square, snapPoint{2, 400}, actCenterThird},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := snapAreaContainingCursor([]snapFrame{tt.frame}, tt.p, nil, defaultSnapAreaOptions())
			assert.Falsef(t, got == nil || got.Action != tt.want || got.Screen != 0, "snapAreaContainingCursor(%v) = %+v, want action %q on screen 0", tt.p, got, tt.want)
		})
	}
}

func TestResolverActionsOverrideAndPrior(t *testing.T) {
	frame := snapFrame{0, 0, 1000, 800}

	t.Run("action wins over compound on the same key", func(t *testing.T) {
		opts := defaultSnapAreaOptions()
		opts.Landscape[dirLeft] = snapAreaConfig{action: actTopHalf, compound: compoundLeftTopBottomHalf}
		got := snapAreaContainingCursor([]snapFrame{frame}, snapPoint{2, 400}, nil, opts)
		assert.Falsef(t, got == nil || got.Action != actTopHalf, "got %+v, want top-half", got)
	})
	t.Run("missing config continues to the next screen", func(t *testing.T) {
		// Orientation selects the map, so the second (portrait) frame still has a left config.
		opts := defaultSnapAreaOptions()
		delete(opts.Landscape, dirLeft)
		got := snapAreaContainingCursor([]snapFrame{frame, {0, 0, 500, 800}}, snapPoint{2, 400}, nil, opts)
		assert.Falsef(t, got == nil || got.Action != actCenterThird || got.Screen != 1, "got %+v, want center-third (portrait left) on screen 1", got)
	})
	t.Run("missing config on the only screen is nil", func(t *testing.T) {
		opts := defaultSnapAreaOptions()
		delete(opts.Landscape, dirLeft)
		{
			got := snapAreaContainingCursor([]snapFrame{frame}, snapPoint{2, 400}, nil, opts)
			assert.Nilf(t, got, "got %+v, want nil", got)
		}
	})
	t.Run("point outside every screen", func(t *testing.T) {
		{
			got := snapAreaContainingCursor([]snapFrame{frame}, snapPoint{500, 400}, nil, defaultSnapAreaOptions())
			assert.Nilf(t, got, "got %+v, want nil", got)
		}
	})
	t.Run("prior area reaches the calculation", func(t *testing.T) {
		prior := &snapArea{Screen: 0, Directional: dirBottom, Action: actFirstThird}
		got := snapAreaContainingCursor([]snapFrame{frame}, snapPoint{450, 2}, prior, defaultSnapAreaOptions())
		assert.Falsef(t, got == nil || got.Action != actFirstTwoThirds || got.Directional != dirBottom, "got %+v, want first-two-thirds on bottom", got)
	})
}

func TestResolverScreenOrder(t *testing.T) {
	screens := []snapFrame{{0, 0, 1000, 800}, {1000, 0, 1000, 800}}
	opts := defaultSnapAreaOptions()
	tests := []struct {
		name   string
		p      snapPoint
		want   string
		screen int
	}{
		{"left screen's left edge", snapPoint{2, 400}, actLeftHalf, 0},
		{"right screen's right edge", snapPoint{1998, 400}, actRightHalf, 1},
		{"right screen's left edge is its own left edge", snapPoint{1002, 400}, actLeftHalf, 1},
		{"shared boundary goes to the first screen", snapPoint{1000, 400}, actRightHalf, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := snapAreaContainingCursor(screens, tt.p, nil, opts)
			assert.Falsef(t, got == nil || got.Action != tt.want || got.Screen != tt.screen, "got %+v, want %q on screen %d", got, tt.want, tt.screen)
		})
	}
}

func TestResolverTodoException(t *testing.T) {
	landscape := snapFrame{0, 0, 1000, 800}
	portrait := snapFrame{0, 0, 600, 900}
	tests := []struct {
		name   string
		screen snapFrame
		side   todoSide
		active bool
		p      snapPoint
		want   string
	}{
		{"left sidebar takes left edge", landscape, todoSideLeft, true, snapPoint{2, 400}, actLeftTodo},
		{"left sidebar leaves right edge", landscape, todoSideLeft, true, snapPoint{998, 400}, actRightHalf},
		{"left sidebar leaves top-left corner", landscape, todoSideLeft, true, snapPoint{10, 790}, actTopLeft},
		{"right sidebar takes right edge", landscape, todoSideRight, true, snapPoint{998, 400}, actRightTodo},
		{"right sidebar leaves left edge", landscape, todoSideRight, true, snapPoint{2, 400}, actLeftHalf},
		{"right sidebar leaves top-right corner", landscape, todoSideRight, true, snapPoint{990, 790}, actTopRight},
		{"left sidebar on a portrait screen", portrait, todoSideLeft, true, snapPoint{2, 400}, actLeftTodo},
		{"right sidebar on a portrait screen", portrait, todoSideRight, true, snapPoint{598, 400}, actRightTodo},
		{"inactive todo is not special", landscape, todoSideLeft, false, snapPoint{2, 400}, actLeftHalf},
		{"inactive todo on the right is not special", landscape, todoSideRight, false, snapPoint{998, 400}, actRightHalf},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := defaultSnapAreaOptions()
			opts.TodoActive = tt.active
			opts.TodoSide = tt.side
			got := snapAreaContainingCursor([]snapFrame{tt.screen}, tt.p, &snapArea{Action: actTopLeft}, opts)
			assert.Falsef(t, got == nil || got.Action != tt.want, "got %+v, want %q", got, tt.want)
		})
	}
}

// allSnapActions lists every project action name the resolver can return.
var allSnapActions = []string{
	actTopLeft, actTopRight, actBottomLeft, actBottomRight, actMaximize,
	actLeftHalf, actRightHalf, actTopHalf, actBottomHalf,
	actFirstThird, actCenterThird, actLastThird, actFirstTwoThirds, actLastTwoThirds,
	actFirstFourth, actSecondFourth, actThirdFourth, actLastFourth,
	actFirstThreeFourths, actCenterHalf, actLastThreeFourths,
	actTopLeftSixth, actTopCenterSixth, actTopRightSixth,
	actBottomLeftSixth, actBottomCenterSixth, actBottomRightSixth,
	actTopLeftEighth, actTopCenterLeftEighth, actTopCenterRightEighth, actTopRightEighth,
	actBottomLeftEighth, actBottomCenterLeftEighth, actBottomCenterRightEighth, actBottomRightEighth,
	actLeftTodo, actRightTodo,
}

func TestSnapActionNamesAreCatalogued(t *testing.T) {
	seen := map[string]bool{}
	for _, name := range allSnapActions {
		assert.Falsef(t, seen[name], "duplicate action name %q", name)
		seen[name] = true
		{
			_, ok := LookupAction(name)
			assert.Truef(t, ok, "LookupAction(%q) is not accepted", name)
		}
	}
	assert.Lenf(t, allSnapActions, 37, "got %d snap action names, want 37", len(allSnapActions))
}

// sweepCoords returns sample coordinates across [lo, lo+size], including values
// within the edge margins and just past each end.
func sweepCoords(lo, size float64) []float64 {
	xs := []float64{lo - 10, lo, lo + 2, lo + 4, lo + size - 4, lo + size - 2, lo + size, lo + size + 10}
	for k := 0; k <= 20; k++ {
		xs = append(xs, lo+float64(k)*size/20)
	}
	return xs
}

// TestResolverOutputsAreCatalogued sweeps the resolver over every calculation on
// each axis, orientation, Todo side, short-edge ignore pattern and prior area. It
// checks that every returned action is catalogued and that every name is reached.
func TestResolverOutputsAreCatalogued(t *testing.T) {
	frames := []snapFrame{{0, 0, 1000, 800}, {0, 0, 600, 900}, {0, 0, 800, 800}}

	var configs []snapAreaOptions
	for _, c := range allCompounds {
		o := defaultSnapAreaOptions()
		for _, d := range []directional{dirTop, dirBottom, dirLeft, dirRight} {
			o.Landscape[d] = snapAreaConfig{compound: c}
			o.Portrait[d] = snapAreaConfig{compound: c}
		}
		configs = append(configs, o)
	}
	ignores := []snapAreaOption{0, snapOptAll(), snapOptBottomLeftShort | snapOptTopLeftShort, snapOptBottomRightShort | snapOptTopRightShort}
	for _, ign := range ignores {
		for _, side := range []todoSide{todoSideLeft, todoSideRight} {
			for _, active := range []bool{false, true} {
				o := defaultSnapAreaOptions()
				o.Ignored = ign
				o.TodoSide = side
				o.TodoActive = active
				configs = append(configs, o)
			}
		}
	}

	priors := []*snapArea{nil}
	for _, a := range allSnapActions {
		priors = append(priors, &snapArea{Action: a})
	}

	reached := map[string]bool{}
	for _, o := range configs {
		for _, f := range frames {
			screens := []snapFrame{f}
			for _, x := range sweepCoords(f.X, f.W) {
				for _, y := range sweepCoords(f.Y, f.H) {
					for _, p := range priors {
						got := snapAreaContainingCursor(screens, snapPoint{x, y}, p, o)
						if got == nil {
							continue
						}
						if _, ok := LookupAction(got.Action); !ok {
							require.FailNowf(t, "test failure", "resolver returned %q, which LookupAction rejects", got.Action)
						}
						reached[got.Action] = true
					}
				}
			}
		}
	}
	for _, a := range allSnapActions {
		assert.Truef(t, reached[a], "sweep never reached %q", a)
	}
}
