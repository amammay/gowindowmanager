package main

import (
	"github.com/amammay/gowindowmanager/internal/coop"
	"math"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var gridTestBounds = gridBounds{left: 0, right: 100, top: 0, bottom: 90}

func resizableAll(width, height int) gridWindowConstraints {
	return gridWindowConstraints{width: resizableGridConstraint(0, width), height: resizableGridConstraint(0, height)}
}

func TestGridSubdivisions(t *testing.T) {
	tests := []struct {
		name           string
		windows, limit int
		want           []int
	}{
		{"five windows limit three", 5, 3, []int{1, 2, 3}},
		{"four windows limit three", 4, 3, []int{1, 2}},
		{"three windows limit three", 3, 3, []int{1, 2, 3}},
		{"three windows limit one", 3, 1, []int{1}},
		{"one window", 1, 3, []int{1}},
		{"six windows limit six", 6, 6, []int{1, 2, 3, 6}},
		{"no windows", 0, 3, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := gridSubdivisions(tc.windows, tc.limit)
			assert.Equalf(t, tc.want, got, "gridSubdivisions(%d, %d) = %v; want %v", tc.windows, tc.limit, got, tc.want)
		})
	}
}

func TestGridBalancedLengths(t *testing.T) {
	flex := func(lower, upper int) gridConstraint { return resizableGridConstraint(lower, upper) }
	tests := []struct {
		name         string
		total        int
		constraints  []gridConstraint
		wantLengths  []int
		wantFeasible bool
	}{
		{"equal split front-loads the remainder", 10, []gridConstraint{flex(0, 10), flex(0, 10), flex(0, 10)}, []int{4, 3, 3}, true},
		{"even split", 9, []gridConstraint{flex(0, 9), flex(0, 9), flex(0, 9)}, []int{3, 3, 3}, true},
		{"fixed band keeps its exact size", 20, []gridConstraint{fixedGridConstraint(5), flex(0, 100)}, []int{5, 15}, true},
		{"infeasible lower bounds give equal targets", 20, []gridConstraint{fixedGridConstraint(30), flex(0, 100)}, []int{10, 10}, false},
		{"infeasible upper bounds give equal targets", 30, []gridConstraint{flex(0, 5), flex(0, 5)}, []int{15, 15}, false},
		{"inverted range is infeasible", 10, []gridConstraint{flex(6, 4), flex(0, 10)}, []int{5, 5}, false},
		{"empty", 10, nil, nil, false},
		{"nonpositive total", 0, []gridConstraint{flex(0, 10)}, nil, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lengths, feasible := gridBalancedLengths(tc.total, tc.constraints)
			require.Falsef(t, !reflect.DeepEqual(lengths, tc.wantLengths) || feasible != tc.wantFeasible, "gridBalancedLengths(%d) = %v, %v; want %v, %v", tc.total, lengths, feasible, tc.wantLengths, tc.wantFeasible)
		})
	}
}

func TestGridLayoutRowsFirstRowAtTop(t *testing.T) {
	constraints := []gridWindowConstraints{resizableAll(100, 90), resizableAll(100, 90), resizableAll(100, 90)}
	layout := gridLayoutFor(gridTestBounds, gridRows, 1, constraints)
	want := []Rect{{0, 0, 100, 30}, {0, 30, 100, 30}, {0, 60, 100, 30}}
	require.Falsef(t, !layout.feasible || !reflect.DeepEqual(layout.frames, want), "rows subdivision 1 = %+v feasible=%v; want %+v", layout.frames, layout.feasible, want)
}

func TestGridLayoutColumnsFirstColumnAtLeft(t *testing.T) {
	constraints := []gridWindowConstraints{resizableAll(100, 90), resizableAll(100, 90), resizableAll(100, 90)}
	layout := gridLayoutFor(gridTestBounds, gridColumns, 1, constraints)
	want := []Rect{{0, 0, 34, 90}, {34, 0, 33, 90}, {67, 0, 33, 90}}
	require.Falsef(t, !layout.feasible || !reflect.DeepEqual(layout.frames, want), "columns subdivision 1 = %+v feasible=%v; want %+v", layout.frames, layout.feasible, want)
}

func TestGridLayoutGroupsShareBreadth(t *testing.T) {
	// Subdivision 2 over three windows gives a row of two above a row of one.
	constraints := []gridWindowConstraints{resizableAll(100, 90), resizableAll(100, 90), resizableAll(100, 90)}
	layout := gridLayoutFor(gridTestBounds, gridRows, 2, constraints)
	want := []Rect{{0, 0, 50, 45}, {50, 0, 50, 45}, {0, 45, 100, 45}}
	require.Equalf(t, want, layout.frames, "rows subdivision 2 = %+v; want %+v", layout.frames, want)
}

func TestGridOrderIsStableSpatialOrder(t *testing.T) {
	type item struct {
		name  string
		frame Rect
	}
	items := []item{
		{"b", Rect{X: 50, Y: 10, Width: 10, Height: 10}},
		{"a", Rect{X: 10, Y: 10, Width: 10, Height: 10}},
		{"c", Rect{X: 0, Y: 40, Width: 10, Height: 10}},
		{"d", Rect{X: 10, Y: 10, Width: 10, Height: 10}},
	}
	frame := func(i item) Rect { return i.frame }
	rows := append([]item(nil), items...)
	gridOrder(rows, frame, gridRows)
	var names []string
	for _, i := range rows {
		names = append(names, i.name)
	}
	require.Equalf(t, []string{"a", "d", "b", "c"}, names, "rows order = %v; want [a d b c]", names)
	columns := append([]item(nil), items...)
	gridOrder(columns, frame, gridColumns)
	names = names[:0]
	for _, i := range columns {
		names = append(names, i.name)
	}
	require.Equalf(t, []string{"c", "a", "d", "b"}, names, "columns order = %v; want [c a d b]", names)
}

func TestGridPerformFreshLayoutChoosesStageOne(t *testing.T) {
	observed := []Rect{{10, 10, 50, 50}, {100, 20, 50, 50}, {20, 60, 50, 30}}
	constraints := []gridWindowConstraints{resizableAll(100, 90), resizableAll(100, 90), resizableAll(100, 90)}
	var calls []Rect
	state := runGridPerform(observed, gridTestBounds, gridRows, 3, constraints, nil, func(_ int, target Rect) (Rect, bool) {
		calls = append(calls, target)
		return target, true
	})
	require.Falsef(t, state.subdivision != 1 || len(calls) != 3, "subdivision=%d calls=%d; want stage 1 with three writes", state.subdivision, len(calls))
	require.Truef(t, framesEqual(state.frames, []Rect{{0, 0, 100, 30}, {0, 30, 100, 30}, {0, 60, 100, 30}}), "frames = %+v", state.frames)
}

func TestGridPerformRepeatAdvancesAndWraps(t *testing.T) {
	constraints := []gridWindowConstraints{resizableAll(100, 90), resizableAll(100, 90), resizableAll(100, 90)}
	setFrame := func(_ int, target Rect) (Rect, bool) { return target, true }
	observed := []Rect{{10, 10, 50, 50}, {100, 20, 50, 50}, {20, 60, 50, 30}}
	var previous *gridState
	var stages []int
	for call := 0; call < 4; call++ {
		state := runGridPerform(observed, gridTestBounds, gridRows, 3, constraints, previous, setFrame)
		stages = append(stages, state.subdivision)
		observed = state.frames
		previous = &state
	}
	require.Equalf(t, []int{1, 2, 3, 1}, stages, "stages = %v; want [1 2 3 1]", stages)
}

func TestGridPerformChangedWindowCountReappliesActiveStage(t *testing.T) {
	previous := &gridState{direction: gridRows, subdivision: 2, bounds: gridTestBounds, frames: []Rect{{0, 0, 100, 45}, {0, 45, 100, 45}, {0, 90, 100, 0}}}
	observed := []Rect{{0, 0, 100, 45}, {0, 45, 100, 45}, {0, 90, 100, 0}, {0, 90, 100, 0}}
	constraints := []gridWindowConstraints{resizableAll(100, 90), resizableAll(100, 90), resizableAll(100, 90), resizableAll(100, 90)}
	state := runGridPerform(observed, gridTestBounds, gridRows, 3, constraints, previous, func(_ int, target Rect) (Rect, bool) {
		return target, true
	})
	require.Equalf(t, 2, state.subdivision, "subdivision = %d after a changed window count; want the active stage 2 reapplied", state.subdivision)
}

func TestGridPerformOneShotMatchingStageAdvances(t *testing.T) {
	constraints := []gridWindowConstraints{resizableAll(100, 90), resizableAll(100, 90), resizableAll(100, 90)}
	// The layout a previous run produced at stage 2 is already present.
	observed := []Rect{{0, 0, 50, 45}, {50, 0, 50, 45}, {0, 45, 100, 45}}
	state := runGridPerform(observed, gridTestBounds, gridRows, 3, constraints, nil, func(_ int, target Rect) (Rect, bool) {
		return target, true
	})
	require.Equalf(t, 3, state.subdivision, "one-shot on stage 2 chose %d; want 3", state.subdivision)
}

func TestGridPerformDirectionChangeIsTreatedAsOneShot(t *testing.T) {
	constraints := []gridWindowConstraints{resizableAll(100, 90), resizableAll(100, 90), resizableAll(100, 90)}
	previous := &gridState{direction: gridColumns, subdivision: 3, bounds: gridTestBounds, frames: []Rect{{0, 0, 34, 90}, {34, 0, 33, 90}, {67, 0, 33, 90}}}
	observed := []Rect{{0, 0, 100, 30}, {0, 30, 100, 30}, {0, 60, 100, 30}}
	state := runGridPerform(observed, gridTestBounds, gridRows, 3, constraints, previous, func(_ int, target Rect) (Rect, bool) {
		return target, true
	})
	require.Falsef(t, state.direction != gridRows || state.subdivision != 2, "rows after columns state: direction=%v subdivision=%d; want rows stage 2 (rows layout advanced from stage 1)", state.direction, state.subdivision)
}

func TestGridApplyLearnsClampAndRedistributes(t *testing.T) {
	constraints := []gridWindowConstraints{resizableAll(100, 90), resizableAll(100, 90), resizableAll(100, 90)}
	observed := []Rect{{0, 0, 0, 0}, {0, 0, 0, 0}, {0, 0, 0, 0}}
	// The first window accepts at most 20 points of height.
	var writes []Rect
	setFrame := func(index int, target Rect) (Rect, bool) {
		writes = append(writes, target)
		if index == 0 && target.Height > 20 {
			return Rect{target.X, target.Y, target.Width, 20}, true
		}
		return target, true
	}
	achieved := gridApply(observed, gridTestBounds, gridRows, 1, constraints, setFrame)
	// Bounds are 90 points tall: the clamp leaves 20 for the first window and the
	// rest is balanced across the other two, with no rewrite of the clamped one.
	want := []Rect{{0, 0, 100, 20}, {0, 20, 100, 35}, {0, 55, 100, 35}}
	require.Equalf(t, want, achieved, "achieved = %+v; want %+v (writes %+v)", achieved, want, writes)
	require.Lenf(t, writes, 3, "writes = %d; the clamped window must not be rewritten after its target is reached: %+v", len(writes), writes)
}

func TestGridApplyNeverLearnsFromUnknownFrame(t *testing.T) {
	constraints := []gridWindowConstraints{resizableAll(100, 90), resizableAll(100, 90), resizableAll(100, 90)}
	observed := []Rect{{0, 0, 0, 0}, {0, 0, 0, 0}, {0, 0, 0, 0}}
	setFrame := func(index int, target Rect) (Rect, bool) {
		if index == 0 {
			return Rect{}, false
		}
		return target, true
	}
	achieved := gridApply(observed, gridTestBounds, gridRows, 1, constraints, setFrame)
	if !isUnknownFrame(achieved[0]) {
		require.FailNowf(t, "test failure", "failed window frame = %+v; want unknown", achieved[0])
	}
	// No learning: the other windows keep the equal split of the original constraints.
	if achieved[1] != (Rect{0, 30, 100, 30}) || achieved[2] != (Rect{0, 60, 100, 30}) {
		require.FailNowf(t, "test failure", "other windows = %+v; a null frame must not redistribute space", achieved[1:])
	}
}

func TestGridBoundsRoundEdges(t *testing.T) {
	b := boundsOf(Rect{X: 10.4, Y: 20.6, Width: 99.5, Height: 49.4})
	require.Equalf(t, gridBounds{left: 10, right: 110, top: 21, bottom: 70}, b, "boundsOf rounded to %+v", b)
	if b.extent(gridRows) != 49 || b.extent(gridColumns) != 100 {
		require.FailNowf(t, "test failure", "extents rows=%d columns=%d", b.extent(gridRows), b.extent(gridColumns))
	}
	require.False(t, math.IsNaN(unknownFrame().X) == false || isUnknownFrame(Rect{}), "unknown frame sentinel misclassified")
}

func TestGridPerformRepeatToleratesPointOffFrames(t *testing.T) {
	constraints := []gridWindowConstraints{resizableAll(100, 90), resizableAll(100, 90), resizableAll(100, 90)}
	setFrame := func(_ int, target Rect) (Rect, bool) { return target, true }
	observed := []Rect{{10, 10, 50, 50}, {100, 20, 50, 50}, {20, 60, 50, 30}}
	first := runGridPerform(observed, gridTestBounds, gridRows, 3, constraints, nil, setFrame)
	// The app left each window within the native 2-point verification tolerance.
	nudged := make([]Rect, len(first.frames))
	for i, f := range first.frames {
		nudged[i] = Rect{f.X + 1, f.Y, f.Width, f.Height - 2}
	}
	second := runGridPerform(nudged, gridTestBounds, gridRows, 3, constraints, &first, setFrame)
	require.Equalf(t, 2, second.subdivision, "subdivision = %d; a repeat a point off the recorded frames should advance to stage 2", second.subdivision)
	// Three points off is a user edit: the active stage is reapplied.
	moved := append([]Rect(nil), first.frames...)
	moved[0].X += 3
	third := runGridPerform(moved, gridTestBounds, gridRows, 3, constraints, &first, setFrame)
	require.Equalf(t, 1, third.subdivision, "subdivision = %d; a window moved 3 points should reapply stage 1", third.subdivision)
}

func TestGridConstraintsFor(t *testing.T) {
	frame := Rect{X: 0, Y: 0, Width: 33.6, Height: 45.4}
	minimum := func(width, height float64) *coop.Size { return &coop.Size{Width: width, Height: height} }
	tests := []struct {
		name   string
		traits coop.WindowTraits
		want   gridWindowConstraints
	}{
		{"resizable without minimum", coop.WindowTraits{Resizable: true}, gridWindowConstraints{
			width: resizableGridConstraint(0, 100), height: resizableGridConstraint(0, 90)}},
		{"resizable fractional minimum rounds up", coop.WindowTraits{Resizable: true, MinimumSize: minimum(20.2, 0.5)}, gridWindowConstraints{
			width: resizableGridConstraint(21, 100), height: resizableGridConstraint(1, 90)}},
		{"resizable negative minimum is zero", coop.WindowTraits{Resizable: true, MinimumSize: minimum(-4, -0.5)}, gridWindowConstraints{
			width: resizableGridConstraint(0, 100), height: resizableGridConstraint(0, 90)}},
		{"non-resizable is fixed at rounded frame size and ignores minimum", coop.WindowTraits{Resizable: false, MinimumSize: minimum(50, 60)}, gridWindowConstraints{
			width: fixedGridConstraint(34), height: fixedGridConstraint(45)}},
		{"minimum above bounds gives an inverted range", coop.WindowTraits{Resizable: true, MinimumSize: minimum(150.5, 120)}, gridWindowConstraints{
			width: resizableGridConstraint(151, 100), height: resizableGridConstraint(120, 90)}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := gridConstraintsFor(tc.traits, frame, gridTestBounds)
			require.Equalf(t, tc.want, got, "gridConstraintsFor = %+v; want %+v", got, tc.want)
		})
	}
}

func TestGridPerformWithMinimumAboveBoundsDoesNotPanic(t *testing.T) {
	constraints := []gridWindowConstraints{
		gridConstraintsFor(coop.WindowTraits{Resizable: true, MinimumSize: &coop.Size{Width: 150, Height: 120}}, Rect{Width: 10, Height: 10}, gridTestBounds),
		resizableAll(100, 90),
	}
	observed := []Rect{{}, {}}
	var applied []Rect
	state := runGridPerform(observed, gridTestBounds, gridColumns, 3, constraints, nil, func(_ int, target Rect) (Rect, bool) {
		applied = append(applied, target)
		return target, true
	})
	require.Falsef(t, len(state.frames) != 2 || len(applied) != 2, "frames %+v applied %+v; want one frame per window", state.frames, applied)
}

// runGridPerform takes the positional arguments the grid tests read naturally and
// forwards them as one gridPerformRequest.
func runGridPerform(observed []Rect, bounds gridBounds, direction gridDirection, limit int, constraints []gridWindowConstraints, previous *gridState, setFrame func(int, Rect) (Rect, bool)) gridState {
	return gridPerform(gridPerformRequest{
		observed:    observed,
		bounds:      bounds,
		direction:   direction,
		limit:       limit,
		constraints: constraints,
		previous:    previous,
		setFrame:    setFrame,
	})
}
