package snaparea

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// snapTestOpts returns the defaults with the given short-edge options ignored.
func snapTestOpts(ignored ...Option) Options {
	o := DefaultOptions()
	for _, i := range ignored {
		o.Ignored |= i
	}
	return o
}

// snapEdge runs edge detection with the default insets and corner size.
func snapEdge(p Point, frame Frame, screens []Frame, early float64) (Directional, bool) {
	d := DefaultOptions()
	return EdgeDirection(p, frame, screens, Insets{Top: d.MarginTop, Bottom: d.MarginBottom, Left: d.MarginLeft, Right: d.MarginRight}, d.CornerSize, early)
}

func TestSnapEdgeDetectionRegions(t *testing.T) {
	frame := Frame{0, 0, 1000, 800}
	tests := []struct {
		name string
		p    Point
		want Directional
		ok   bool
	}{
		{"bottom-left corner", Point{10, 10}, DirBottomLeft, true},
		{"top-left corner", Point{10, 790}, DirTopLeft, true},
		{"top-right corner", Point{990, 790}, DirTopRight, true},
		{"bottom-right corner", Point{990, 10}, DirBottomRight, true},
		{"left edge", Point{2, 400}, DirLeft, true},
		{"right edge", Point{998, 400}, DirRight, true},
		{"top edge", Point{500, 798}, DirTop, true},
		{"bottom edge", Point{500, 2}, DirBottom, true},
		{"beside the corner square but not in the edge", Point{30, 790}, 0, false},
		{"max x is inside", Point{1000, 400}, DirRight, true},
		{"max y is inside", Point{500, 800}, DirTop, true},
		{"max corner is inside", Point{1000, 800}, DirTopRight, true},
		{"origin is inside", Point{0, 0}, DirBottomLeft, true},
		{"left of frame", Point{-0.5, 400}, 0, false},
		{"above frame", Point{500, 800.5}, 0, false},
		{"right of frame", Point{1000.5, 400}, 0, false},
		{"center", Point{500, 400}, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := snapEdge(tt.p, frame, []Frame{frame}, 0)
			assert.Falsef(t, got != tt.want || ok != tt.ok, "snapEdge(%v) = (%v, %v), want (%v, %v)", tt.p, got, ok, tt.want, tt.ok)
		})
	}
}

func TestSnapEdgeDetectionEarlyDistance(t *testing.T) {
	frame := Frame{0, 0, 1000, 800}
	tests := []struct {
		name    string
		screens []Frame
		p       Point
		early   float64
		want    Directional
		ok      bool
	}{
		{"lone display, inside early distance", []Frame{frame}, Point{980, 400}, 30, DirRight, true},
		{"lone display, bottom inside early distance", []Frame{frame}, Point{500, 20}, 30, DirBottom, true},
		{"lone display, outside early distance", []Frame{frame}, Point{500, 40}, 30, 0, false},
		{"center is never a candidate", []Frame{frame}, Point{500, 400}, 30, 0, false},
		{"corner wins over early distance", []Frame{frame}, Point{10, 790}, 30, DirTopLeft, true},
		{"shared right edge keeps its margin", []Frame{frame, {1000, 0, 1000, 800}}, Point{980, 400}, 30, 0, false},
		{"shared right edge still snaps at the margin", []Frame{frame, {1000, 0, 1000, 800}}, Point{998, 400}, 30, DirRight, true},
		{"neighbor one point away still shares", []Frame{frame, {1001, 0, 1000, 800}}, Point{980, 400}, 30, 0, false},
		{"shorter neighbor, point beside it is unshared", []Frame{frame, {1000, 200, 1000, 400}}, Point{980, 700}, 30, DirRight, true},
		{"shorter neighbor, point beside it shares", []Frame{frame, {1000, 200, 1000, 400}}, Point{980, 400}, 30, 0, false},
		{"neighbor above shares the top edge", []Frame{frame, {0, 800, 1000, 800}}, Point{500, 780}, 30, 0, false},
		{"neighbor above narrower than point is unshared", []Frame{frame, {0, 800, 400, 800}}, Point{800, 780}, 30, DirTop, true},
		{"no neighbor above uses early distance", []Frame{frame}, Point{500, 780}, 30, DirTop, true},
		{"neighbor below shares the bottom edge", []Frame{frame, {0, -800, 1000, 800}}, Point{500, 20}, 30, 0, false},
		// An unshared edge takes the early distance even when it is below the margin.
		{"early distance below margin replaces it when unshared", []Frame{frame}, Point{500, 2}, 1, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := snapEdge(tt.p, frame, tt.screens, tt.early)
			assert.Falsef(t, got != tt.want || ok != tt.ok, "snapEdge(%v, early %v) = (%v, %v), want (%v, %v)", tt.p, tt.early, got, ok, tt.want, tt.ok)
		})
	}
}

func TestDefaultMapsSelectByOrientation(t *testing.T) {
	landscape := Frame{0, 0, 1000, 800}
	portrait := Frame{0, 0, 600, 900}
	square := Frame{0, 0, 800, 800}
	if !landscape.IsLandscape() || portrait.IsLandscape() || square.IsLandscape() {
		require.FailNowf(t, "test failure", "IsLandscape: landscape=%v portrait=%v square=%v", landscape.IsLandscape(), portrait.IsLandscape(), square.IsLandscape())
	}
	{
		got := DefaultLandscape()[DirLeft]
		assert.Equalf(t, CompoundArea(CompoundLeftTopBottomHalf), got.Compound, "default landscape left = %+v", got)
	}
	{
		got := DefaultPortrait()[DirLeft]
		assert.Equalf(t, CompoundArea(CompoundPortraitThirdsSide), got.Compound, "default portrait left = %+v", got)
	}

	tests := []struct {
		name  string
		frame Frame
		p     Point
		want  string
	}{
		{"landscape left edge is left half", landscape, Point{2, 400}, ActLeftHalf},
		{"landscape right edge is right half", landscape, Point{998, 400}, ActRightHalf},
		{"landscape bottom is thirds", landscape, Point{500, 2}, ActCenterThird},
		{"landscape top is maximize", landscape, Point{500, 798}, ActMaximize},
		{"landscape corner", landscape, Point{10, 10}, ActBottomLeft},
		{"portrait left edge is thirds", portrait, Point{2, 400}, ActCenterThird},
		{"portrait left edge, low", portrait, Point{2, 200}, ActLastThird},
		{"portrait bottom short edge beats the side", portrait, Point{2, 100}, ActBottomHalf},
		{"portrait bottom is halves", portrait, Point{500, 2}, ActRightHalf},
		{"portrait bottom left is halves", portrait, Point{100, 2}, ActLeftHalf},
		{"portrait top is maximize", portrait, Point{500, 897}, ActMaximize},
		{"square is portrait", square, Point{2, 400}, ActCenterThird},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ResolveAt([]Frame{tt.frame}, tt.p, nil, DefaultOptions())
			assert.Falsef(t, got == nil || got.Action != tt.want || got.Screen != 0, "ResolveAt(%v) = %+v, want action %q on screen 0", tt.p, got, tt.want)
		})
	}
}

func TestResolverActionsOverrideAndPrior(t *testing.T) {
	frame := Frame{0, 0, 1000, 800}

	t.Run("action wins over compound on the same key", func(t *testing.T) {
		opts := DefaultOptions()
		opts.Landscape[DirLeft] = Config{Action: ActTopHalf, Compound: CompoundLeftTopBottomHalf}
		got := ResolveAt([]Frame{frame}, Point{2, 400}, nil, opts)
		assert.Falsef(t, got == nil || got.Action != ActTopHalf, "got %+v, want top-half", got)
	})
	t.Run("missing config continues to the next screen", func(t *testing.T) {
		// Orientation selects the map, so the second (portrait) frame still has a left config.
		opts := DefaultOptions()
		delete(opts.Landscape, DirLeft)
		got := ResolveAt([]Frame{frame, {0, 0, 500, 800}}, Point{2, 400}, nil, opts)
		assert.Falsef(t, got == nil || got.Action != ActCenterThird || got.Screen != 1, "got %+v, want center-third (portrait left) on screen 1", got)
	})
	t.Run("missing config on the only screen is nil", func(t *testing.T) {
		opts := DefaultOptions()
		delete(opts.Landscape, DirLeft)
		{
			got := ResolveAt([]Frame{frame}, Point{2, 400}, nil, opts)
			assert.Nilf(t, got, "got %+v, want nil", got)
		}
	})
	t.Run("point outside every screen", func(t *testing.T) {
		{
			got := ResolveAt([]Frame{frame}, Point{500, 400}, nil, DefaultOptions())
			assert.Nilf(t, got, "got %+v, want nil", got)
		}
	})
	t.Run("prior area reaches the calculation", func(t *testing.T) {
		prior := &Area{Screen: 0, Directional: DirBottom, Action: ActFirstThird}
		got := ResolveAt([]Frame{frame}, Point{450, 2}, prior, DefaultOptions())
		assert.Falsef(t, got == nil || got.Action != ActFirstTwoThirds || got.Directional != DirBottom, "got %+v, want first-two-thirds on bottom", got)
	})
}

func TestResolverScreenOrder(t *testing.T) {
	screens := []Frame{{0, 0, 1000, 800}, {1000, 0, 1000, 800}}
	opts := DefaultOptions()
	tests := []struct {
		name   string
		p      Point
		want   string
		screen int
	}{
		{"left screen's left edge", Point{2, 400}, ActLeftHalf, 0},
		{"right screen's right edge", Point{1998, 400}, ActRightHalf, 1},
		{"right screen's left edge is its own left edge", Point{1002, 400}, ActLeftHalf, 1},
		{"shared boundary goes to the first screen", Point{1000, 400}, ActRightHalf, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ResolveAt(screens, tt.p, nil, opts)
			assert.Falsef(t, got == nil || got.Action != tt.want || got.Screen != tt.screen, "got %+v, want %q on screen %d", got, tt.want, tt.screen)
		})
	}
}

func TestResolverTodoException(t *testing.T) {
	landscape := Frame{0, 0, 1000, 800}
	portrait := Frame{0, 0, 600, 900}
	tests := []struct {
		name   string
		screen Frame
		side   TodoSide
		active bool
		p      Point
		want   string
	}{
		{"left sidebar takes left edge", landscape, TodoSideLeft, true, Point{2, 400}, ActLeftTodo},
		{"left sidebar leaves right edge", landscape, TodoSideLeft, true, Point{998, 400}, ActRightHalf},
		{"left sidebar leaves top-left corner", landscape, TodoSideLeft, true, Point{10, 790}, ActTopLeft},
		{"right sidebar takes right edge", landscape, TodoSideRight, true, Point{998, 400}, ActRightTodo},
		{"right sidebar leaves left edge", landscape, TodoSideRight, true, Point{2, 400}, ActLeftHalf},
		{"right sidebar leaves top-right corner", landscape, TodoSideRight, true, Point{990, 790}, ActTopRight},
		{"left sidebar on a portrait screen", portrait, TodoSideLeft, true, Point{2, 400}, ActLeftTodo},
		{"right sidebar on a portrait screen", portrait, TodoSideRight, true, Point{598, 400}, ActRightTodo},
		{"inactive todo is not special", landscape, TodoSideLeft, false, Point{2, 400}, ActLeftHalf},
		{"inactive todo on the right is not special", landscape, TodoSideRight, false, Point{998, 400}, ActRightHalf},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := DefaultOptions()
			opts.TodoActive = tt.active
			opts.TodoSide = tt.side
			got := ResolveAt([]Frame{tt.screen}, tt.p, &Area{Action: ActTopLeft}, opts)
			assert.Falsef(t, got == nil || got.Action != tt.want, "got %+v, want %q", got, tt.want)
		})
	}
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
	frames := []Frame{{0, 0, 1000, 800}, {0, 0, 600, 900}, {0, 0, 800, 800}}

	var configs []Options
	for _, c := range allCompounds {
		o := DefaultOptions()
		for _, d := range []Directional{DirTop, DirBottom, DirLeft, DirRight} {
			o.Landscape[d] = Config{Compound: c}
			o.Portrait[d] = Config{Compound: c}
		}
		configs = append(configs, o)
	}
	ignores := []Option{0, OptAll(), OptBottomLeftShort | OptTopLeftShort, OptBottomRightShort | OptTopRightShort}
	for _, ign := range ignores {
		for _, side := range []TodoSide{TodoSideLeft, TodoSideRight} {
			for _, active := range []bool{false, true} {
				o := DefaultOptions()
				o.Ignored = ign
				o.TodoSide = side
				o.TodoActive = active
				configs = append(configs, o)
			}
		}
	}

	names := ActionNames()
	priors := []*Area{nil}
	for _, a := range names {
		priors = append(priors, &Area{Action: a})
	}

	reached := map[string]bool{}
	for _, o := range configs {
		for _, f := range frames {
			screens := []Frame{f}
			for _, x := range sweepCoords(f.X, f.W) {
				for _, y := range sweepCoords(f.Y, f.H) {
					for _, p := range priors {
						got := ResolveAt(screens, Point{x, y}, p, o)
						if got == nil {
							continue
						}
						if !slices.Contains(names, got.Action) {
							require.FailNowf(t, "test failure", "resolver returned %q, which ActionNames does not list", got.Action)
						}
						reached[got.Action] = true
					}
				}
			}
		}
	}
	for _, a := range names {
		assert.Truef(t, reached[a], "sweep never reached %q", a)
	}
}
