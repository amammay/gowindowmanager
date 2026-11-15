package main

import (
	"math"
	"reflect"
	"testing"
)

func TestPlanWindowFramesEmptyAndSingleton(t *testing.T) {
	bounds := Rect{X: -24.5, Y: -11, Width: 101, Height: 57}
	got, err := PlanWindowFrames(bounds, 0, MultiWindowGrid)
	if err != nil || len(got) != 0 {
		t.Fatalf("empty plan = %v, err=%v", got, err)
	}
	for _, layout := range []MultiWindowLayout{MultiWindowGrid, MultiWindowRows, MultiWindowColumns} {
		got, err := PlanWindowFrames(bounds, 1, layout)
		if err != nil || !reflect.DeepEqual(got, []Rect{bounds}) {
			t.Errorf("layout %d singleton = %v, err=%v; want %v", layout, got, err, bounds)
		}
	}
}

func TestPlanWindowFramesGridIsRowMajorAndCoversUnevenNegativeBounds(t *testing.T) {
	bounds := Rect{X: -101, Y: -51, Width: 101, Height: 51}
	got, err := PlanWindowFrames(bounds, 5, MultiWindowGrid)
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

func TestPlanWindowFramesRowsAndColumnsPreserveInputOrder(t *testing.T) {
	bounds := Rect{X: -7, Y: -3, Width: 11, Height: 7}
	rows, err := PlanWindowFrames(bounds, 3, MultiWindowRows)
	if err != nil {
		t.Fatal(err)
	}
	assertRectNear(t, rows[0], Rect{X: -7, Y: -3, Width: 11, Height: 7.0 / 3})
	assertRectNear(t, rows[1], Rect{X: -7, Y: -3 + 7.0/3, Width: 11, Height: 7.0 / 3})
	assertRectNear(t, rows[2], Rect{X: -7, Y: -3 + 14.0/3, Width: 11, Height: 7.0 / 3})
	columns, err := PlanWindowFrames(bounds, 3, MultiWindowColumns)
	if err != nil {
		t.Fatal(err)
	}
	assertRectNear(t, columns[0], Rect{X: -7, Y: -3, Width: 11.0 / 3, Height: 7})
	assertRectNear(t, columns[1], Rect{X: -7 + 11.0/3, Y: -3, Width: 11.0 / 3, Height: 7})
	assertRectNear(t, columns[2], Rect{X: -7 + 22.0/3, Y: -3, Width: 11.0 / 3, Height: 7})
}

func TestPlanWindowFramesTinyBoundsAndInvalidInputs(t *testing.T) {
	tiny := Rect{X: -0.1, Y: -0.2, Width: 0.3, Height: 0.4}
	got, err := PlanWindowFrames(tiny, 4, MultiWindowGrid)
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
		layout MultiWindowLayout
	}{
		{"negative count", Rect{Width: 1, Height: 1}, -1, MultiWindowGrid},
		{"zero width", Rect{Height: 1}, 1, MultiWindowRows},
		{"negative height", Rect{Width: 1, Height: -1}, 1, MultiWindowColumns},
		{"unknown layout", Rect{Width: 1, Height: 1}, 1, 99},
		{"infinite bounds", Rect{Width: math.Inf(1), Height: 1}, 1, MultiWindowGrid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := PlanWindowFrames(tc.bounds, tc.count, tc.layout); err == nil {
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
