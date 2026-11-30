package main

import (
	"math"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlanWindowFramesEmptyAndSingleton(t *testing.T) {
	bounds := Rect{X: -24.5, Y: -11, Width: 101, Height: 57}
	got, err := PlanWindowFrames(bounds, 0)
	require.Falsef(t, err != nil || len(got) != 0, "empty plan = %v, err=%v", got, err)
	got, err = PlanWindowFrames(bounds, 1)
	assert.Falsef(t, err != nil || !reflect.DeepEqual(got, []Rect{bounds}), "singleton = %v, err=%v; want %v", got, err, bounds)
}

func TestPlanWindowFramesGridIsRowMajorAndCoversUnevenNegativeBounds(t *testing.T) {
	bounds := Rect{X: -101, Y: -51, Width: 101, Height: 51}
	got, err := PlanWindowFrames(bounds, 5)
	require.NoError(t, err)
	require.Lenf(t, got, 5, "got %d frames, want 5", len(got))
	// ceil(sqrt(5)) gives three columns and two rows. Bounds are divided at
	// exact fractional edges, so odd dimensions leave no uncovered remainder.
	assertRectNear(t, got[0], Rect{X: -101, Y: -51, Width: 101.0 / 3, Height: 25.5})
	assertRectNear(t, got[1], Rect{X: -101 + 101.0/3, Y: -51, Width: 101.0 / 3, Height: 25.5})
	assertRectNear(t, got[3], Rect{X: -101, Y: -25.5, Width: 101.0 / 3, Height: 25.5})
	assertRectNear(t, got[4], Rect{X: -101 + 101.0/3, Y: -25.5, Width: 101.0 / 3, Height: 25.5})
	if got[0].X >= 0 || got[0].Y >= 0 {
		require.FailNowf(t, "test failure", "negative origin was lost: %+v", got[0])
	}
}

func TestPlanWindowFramesTinyBoundsAndInvalidInputs(t *testing.T) {
	tiny := Rect{X: -0.1, Y: -0.2, Width: 0.3, Height: 0.4}
	got, err := PlanWindowFrames(tiny, 4)
	require.Falsef(t, err != nil || len(got) != 4, "tiny plan = %v, err=%v", got, err)
	for _, frame := range got {
		assert.Falsef(t, frame.Width <= 0 || frame.Height <= 0, "tiny target is not positive: %+v", frame)
	}
	for _, tc := range []struct {
		name   string
		bounds Rect
		count  int
	}{
		{"negative count", Rect{Width: 1, Height: 1}, -1},
		{"zero width", Rect{Height: 1}, 1},
		{"negative height", Rect{Width: 1, Height: -1}, 1},
		{"infinite bounds", Rect{Width: math.Inf(1), Height: 1}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			{
				_, err := PlanWindowFrames(tc.bounds, tc.count)
				require.Error(t, err, "expected error")
			}
		})
	}
}

func TestPlanCascadeActiveAppFramesRotatesAndUsesUpstreamOffsets(t *testing.T) {
	bounds := Rect{X: -1920, Y: -100, Width: 1000, Height: 700}
	input := []Rect{
		{X: -1700, Y: 50, Width: 800, Height: 600}, // right and bottom of center
		{X: -1800, Y: -80, Width: 300, Height: 200},
		{X: -1900, Y: -90, Width: 100, Height: 100},
	}
	got, err := PlanCascadeActiveAppFrames(bounds, input, 30)
	require.NoError(t, err)
	// Targets are in rotated AX order: input[1], input[2], input[0]. The size
	// comes from the original first window, and the bottom edge aligns the last.
	want := []Rect{
		{X: -1720, Y: -60, Width: 800, Height: 600},
		{X: -1750, Y: -30, Width: 800, Height: 600},
		{X: -1780, Y: 0, Width: 800, Height: 600},
	}
	for i := range want {
		assertRectNear(t, got[i], want[i])
	}
}

func TestPlanCascadeActiveAppLeftTopSingletonAndSmallBounds(t *testing.T) {
	bounds := Rect{X: -20, Y: -10, Width: 101, Height: 61}
	input := []Rect{{X: -19, Y: -9, Width: 40, Height: 30}}
	got, err := PlanCascadeActiveAppFrames(bounds, input, 30)
	require.Falsef(t, err != nil || !reflect.DeepEqual(got, []Rect{{X: -20, Y: -10, Width: 40, Height: 30}}), "singleton = %+v, err=%v", got, err)
	tiny := Rect{X: -2, Y: -4, Width: 20, Height: 10}
	got, err = PlanCascadeActiveAppFrames(tiny, []Rect{{X: 0, Y: 0, Width: 30, Height: 30}, {X: 0, Y: 0, Width: 20, Height: 20}, {X: 0, Y: 0, Width: 20, Height: 20}}, 30)
	require.NoError(t, err)
	for i, frame := range got {
		assert.Falsef(t, frame.X < tiny.X || frame.Y < tiny.Y || frame.EndX() > tiny.EndX()+1e-9 || frame.EndY() > tiny.EndY()+1e-9 || frame.Width <= 0 || frame.Height <= 0, "frame %d outside tiny bounds: %+v", i, frame)
	}
}

func TestPlanCascadeActiveAppRejectsInvalidOffsetAndFirstFrame(t *testing.T) {
	bounds := Rect{Width: 100, Height: 100}
	for _, tc := range []struct {
		name string
		in   []Rect
		d    float64
	}{
		{"negative offset", []Rect{{Width: 10, Height: 10}}, -1},
		{"zero size", []Rect{{Width: 0, Height: 10}}, 30},
		{"non-finite offset", []Rect{{Width: 10, Height: 10}}, math.NaN()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			{
				_, err := PlanCascadeActiveAppFrames(bounds, tc.in, tc.d)
				require.Error(t, err, "expected error")
			}
		})
	}
}

func TestPlanCascadeActiveAppAllAnchorQuadrants(t *testing.T) {
	bounds := Rect{X: -100, Y: -100, Width: 300, Height: 200}
	for _, tc := range []struct {
		name  string
		first Rect
		want  []Rect
	}{
		{"top-left", Rect{-90, -90, 50, 40}, []Rect{{-100, -100, 50, 40}, {-70, -70, 50, 40}}},
		{"top-right", Rect{140, -90, 50, 40}, []Rect{{150, -100, 50, 40}, {120, -70, 50, 40}}},
		{"bottom-left", Rect{-90, 40, 50, 40}, []Rect{{-100, 30, 50, 40}, {-70, 60, 50, 40}}},
		{"bottom-right", Rect{140, 40, 50, 40}, []Rect{{150, 30, 50, 40}, {120, 60, 50, 40}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := PlanCascadeActiveAppFrames(bounds, []Rect{tc.first, tc.first}, 30)
			require.Falsef(t, err != nil || !reflect.DeepEqual(got, tc.want), "frames=%+v err=%v; want %+v", got, err, tc.want)
		})
	}
}

func assertRectNear(t *testing.T, got, want Rect) {
	t.Helper()
	require.Falsef(t, math.Abs(got.X-want.X) > 1e-9 || math.Abs(got.Y-want.Y) > 1e-9 || math.Abs(got.Width-want.Width) > 1e-9 || math.Abs(got.Height-want.Height) > 1e-9, "frame = %+v, want %+v", got, want)
}

func TestPlanCascadeAllFramesEmptyAndSingleton(t *testing.T) {
	bounds := Rect{X: -24, Y: -11, Width: 101, Height: 57}
	got, err := PlanCascadeAllFrames(bounds, nil, 30)
	require.Falsef(t, err != nil || len(got) != 0, "empty plan = %v, err=%v", got, err)
	window := Rect{X: 400, Y: 400, Width: 30, Height: 20}
	got, err = PlanCascadeAllFrames(bounds, []Rect{window}, 30)
	require.Falsef(t, err != nil || !reflect.DeepEqual(got, []Rect{{X: -24, Y: -11, Width: 30, Height: 20}}), "singleton = %v, err=%v", got, err)
}

func TestPlanCascadeAllFramesKeepsOwnSizesWithOffsetsFromNegativeOrigin(t *testing.T) {
	bounds := Rect{X: -300, Y: -100, Width: 300, Height: 200}
	input := []Rect{{X: 1, Y: 2, Width: 120, Height: 100}, {X: 9, Y: 9, Width: 30, Height: 30}, {X: -5, Y: 7, Width: 50, Height: 20}}
	got, err := PlanCascadeAllFrames(bounds, input, 30)
	require.NoError(t, err)
	want := []Rect{
		{X: -300, Y: -100, Width: 120, Height: 100},
		{X: -270, Y: -70, Width: 30, Height: 30},
		{X: -240, Y: -40, Width: 50, Height: 20},
	}
	require.Equalf(t, want, got, "cascade-all frames = %v; want %v", got, want)
}

func TestPlanCascadeAllFramesDoesNotClampOversizedTargets(t *testing.T) {
	bounds := Rect{Width: 100, Height: 100}
	got, err := PlanCascadeAllFrames(bounds, []Rect{{Width: 90, Height: 90}, {Width: 90, Height: 90}}, 30)
	require.NoError(t, err)
	if got[1] != (Rect{X: 30, Y: 30, Width: 90, Height: 90}) {
		require.FailNowf(t, "test failure", "second frame = %+v; upstream keeps own size and offset without clamping", got[1])
	}
}

func TestPlanCascadeAllFramesZeroOffsetStacksOrigins(t *testing.T) {
	bounds := Rect{Width: 100, Height: 100}
	got, err := PlanCascadeAllFrames(bounds, []Rect{{Width: 10, Height: 10}, {Width: 20, Height: 20}}, 0)
	require.NoError(t, err)
	require.Falsef(t, got[0] != (Rect{Width: 10, Height: 10}) || got[1] != (Rect{Width: 20, Height: 20}), "zero offset frames = %+v", got)
}

func TestPlanCascadeAllFramesRejectsInvalidInputs(t *testing.T) {
	ok := []Rect{{Width: 10, Height: 10}}
	for _, tc := range []struct {
		name   string
		bounds Rect
		in     []Rect
		d      float64
	}{
		{"zero width bounds", Rect{Height: 10}, ok, 30},
		{"NaN bounds origin", Rect{X: math.NaN(), Width: 10, Height: 10}, ok, 30},
		{"infinite bounds height", Rect{Width: 10, Height: math.Inf(1)}, ok, 30},
		{"negative offset", bounds100(), ok, -1},
		{"NaN offset", bounds100(), ok, math.NaN()},
		{"infinite offset", bounds100(), ok, math.Inf(1)},
		{"zero width window", bounds100(), []Rect{{Width: 0, Height: 10}}, 30},
		{"NaN window height", bounds100(), []Rect{{Width: 10, Height: math.NaN()}}, 30},
		{"second window invalid", bounds100(), []Rect{{Width: 10, Height: 10}, {Width: -1, Height: 10}}, 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			{
				_, err := PlanCascadeAllFrames(tc.bounds, tc.in, tc.d)
				require.Error(t, err, "expected error")
			}
		})
	}
}

func bounds100() Rect { return Rect{Width: 100, Height: 100} }

func TestPlanReverseAllFramesTable(t *testing.T) {
	for _, tc := range []struct {
		name   string
		bounds Rect
		in     []Rect
		want   []Rect
	}{
		{
			name:   "left edge goes to right edge",
			bounds: Rect{X: 0, Y: 0, Width: 200, Height: 100},
			in:     []Rect{{X: 0, Y: 10, Width: 50, Height: 40}},
			want:   []Rect{{X: 150, Y: 10, Width: 50, Height: 40}},
		},
		{
			name:   "centered window stays",
			bounds: Rect{X: 0, Y: 0, Width: 200, Height: 100},
			in:     []Rect{{X: 75, Y: 20, Width: 50, Height: 60}},
			want:   []Rect{{X: 75, Y: 20, Width: 50, Height: 60}},
		},
		{
			name:   "partly off-screen mirrors unclamped",
			bounds: Rect{X: 0, Y: 0, Width: 200, Height: 100},
			in:     []Rect{{X: -30, Y: 5, Width: 80, Height: 20}, {X: 170, Y: 5, Width: 60, Height: 20}},
			want:   []Rect{{X: 150, Y: 5, Width: 80, Height: 20}, {X: -30, Y: 5, Width: 60, Height: 20}},
		},
		{
			name:   "non-zero bounds origin",
			bounds: Rect{X: -300, Y: -100, Width: 300, Height: 200},
			in:     []Rect{{X: -300, Y: -90, Width: 100, Height: 50}, {X: -150, Y: 0, Width: 40, Height: 30}},
			want:   []Rect{{X: -100, Y: -90, Width: 100, Height: 50}, {X: -190, Y: 0, Width: 40, Height: 30}},
		},
		{
			name:   "order preserved across mixed windows",
			bounds: Rect{X: 0, Y: 0, Width: 100, Height: 100},
			in:     []Rect{{X: 10, Y: 0, Width: 20, Height: 10}, {X: 0, Y: 50, Width: 100, Height: 50}, {X: 60, Y: 60, Width: 10, Height: 10}},
			want:   []Rect{{X: 70, Y: 0, Width: 20, Height: 10}, {X: 0, Y: 50, Width: 100, Height: 50}, {X: 30, Y: 60, Width: 10, Height: 10}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := PlanReverseAllFrames(tc.bounds, tc.in)
			require.NoError(t, err)
			require.Lenf(t, got, len(tc.want), "got %d frames; want %d", len(got), len(tc.want))
			for i := range got {
				assertRectNear(t, got[i], tc.want[i])
			}
		})
	}
}

func TestPlanReverseAllFramesEmptyAndRejectsInvalidInputs(t *testing.T) {
	got, err := PlanReverseAllFrames(bounds100(), nil)
	require.Falsef(t, err != nil || len(got) != 0, "empty plan = %v, err=%v", got, err)
	ok := []Rect{{Width: 10, Height: 10}}
	for _, tc := range []struct {
		name   string
		bounds Rect
		in     []Rect
	}{
		{"zero width bounds", Rect{Height: 10}, ok},
		{"NaN bounds origin", Rect{X: math.NaN(), Width: 10, Height: 10}, ok},
		{"infinite bounds height", Rect{Width: 10, Height: math.Inf(1)}, ok},
		{"zero width window", bounds100(), []Rect{{Width: 0, Height: 10}}},
		{"NaN window height", bounds100(), []Rect{{Width: 10, Height: math.NaN()}}},
		{"second window invalid", bounds100(), []Rect{{Width: 10, Height: 10}, {Width: -1, Height: 10}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			{
				_, err := PlanReverseAllFrames(tc.bounds, tc.in)
				require.Error(t, err, "expected error")
			}
		})
	}
}
