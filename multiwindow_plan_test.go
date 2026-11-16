package main

import (
	"math"
	"reflect"
	"testing"
)

func TestPlanWindowFramesEmptyAndSingleton(t *testing.T) {
	bounds := Rect{X: -24.5, Y: -11, Width: 101, Height: 57}
	got, err := PlanWindowFrames(bounds, 0)
	if err != nil || len(got) != 0 {
		t.Fatalf("empty plan = %v, err=%v", got, err)
	}
	got, err = PlanWindowFrames(bounds, 1)
	if err != nil || !reflect.DeepEqual(got, []Rect{bounds}) {
		t.Errorf("singleton = %v, err=%v; want %v", got, err, bounds)
	}
}

func TestPlanWindowFramesGridIsRowMajorAndCoversUnevenNegativeBounds(t *testing.T) {
	bounds := Rect{X: -101, Y: -51, Width: 101, Height: 51}
	got, err := PlanWindowFrames(bounds, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 {
		t.Fatalf("got %d frames, want 5", len(got))
	}
	// ceil(sqrt(5)) gives three columns and two rows. Bounds are divided at
	// exact fractional edges, so odd dimensions leave no uncovered remainder.
	assertRectNear(t, got[0], Rect{X: -101, Y: -51, Width: 101.0 / 3, Height: 25.5})
	assertRectNear(t, got[1], Rect{X: -101 + 101.0/3, Y: -51, Width: 101.0 / 3, Height: 25.5})
	assertRectNear(t, got[3], Rect{X: -101, Y: -25.5, Width: 101.0 / 3, Height: 25.5})
	assertRectNear(t, got[4], Rect{X: -101 + 101.0/3, Y: -25.5, Width: 101.0 / 3, Height: 25.5})
	if got[0].X >= 0 || got[0].Y >= 0 {
		t.Fatalf("negative origin was lost: %+v", got[0])
	}
}

func TestPlanWindowFramesTinyBoundsAndInvalidInputs(t *testing.T) {
	tiny := Rect{X: -0.1, Y: -0.2, Width: 0.3, Height: 0.4}
	got, err := PlanWindowFrames(tiny, 4)
	if err != nil || len(got) != 4 {
		t.Fatalf("tiny plan = %v, err=%v", got, err)
	}
	for _, frame := range got {
		if frame.Width <= 0 || frame.Height <= 0 {
			t.Errorf("tiny target is not positive: %+v", frame)
		}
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
			if _, err := PlanWindowFrames(tc.bounds, tc.count); err == nil {
				t.Fatal("expected error")
			}
		})
	}
}

func assertRectNear(t *testing.T, got, want Rect) {
	t.Helper()
	if math.Abs(got.X-want.X) > 1e-9 || math.Abs(got.Y-want.Y) > 1e-9 || math.Abs(got.Width-want.Width) > 1e-9 || math.Abs(got.Height-want.Height) > 1e-9 {
		t.Fatalf("frame = %+v, want %+v", got, want)
	}
}
