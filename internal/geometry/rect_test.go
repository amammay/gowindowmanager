package geometry

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// expectRect preserves the cooperative geometry tests' strict 1e-9 tolerance.
func expectRect(t *testing.T, label string, got, want Rect) {
	t.Helper()
	const eps = 1e-9
	matches := math.Abs(got.X-want.X) < eps && math.Abs(got.Y-want.Y) < eps &&
		math.Abs(got.Width-want.Width) < eps && math.Abs(got.Height-want.Height) < eps
	assert.Truef(t, matches, "%s = %+v, want %+v", label, got, want)
}

func TestRectCoreGraphicsSemantics(t *testing.T) {
	a := Rect{0, 0, 10, 10}
	t.Run("intersection of overlapping rects", func(t *testing.T) {
		expectRect(t, "intersection", a.Intersection(Rect{5, 5, 10, 10}), Rect{5, 5, 5, 5})
		assert.True(t, a.Intersects(Rect{5, 5, 10, 10}), "overlapping rects should intersect")
	})
	t.Run("edge-touching rects share no area", func(t *testing.T) {
		// CoreGraphics returns the zero-width shared edge, not null.
		expectRect(t, "edge-touching intersection", a.Intersection(Rect{10, 0, 10, 10}), Rect{10, 0, 0, 10})
		expectRect(t, "corner-touching intersection", a.Intersection(Rect{10, 10, 10, 10}), Rect{10, 10, 0, 0})
		assert.True(t, a.Intersects(Rect{5, 2, 0, 5}), "a zero-width rect inside should intersect, as CGRect.intersects does")
		assert.False(t, a.Intersects(Rect{10, 0, 10, 10}), "edge-touching rects should not intersect")
	})
	t.Run("corner-touching rects share no area", func(t *testing.T) {
		assert.False(t, a.Intersects(Rect{10, 10, 10, 10}), "corner-touching rects should not intersect")
	})
	t.Run("disjoint rects give null", func(t *testing.T) {
		{
			got := a.Intersection(Rect{20, 20, 5, 5})
			assert.Truef(t, got.IsNull(), "disjoint intersection = %+v, want null", got)
		}
	})
	t.Run("null rect intersects nothing", func(t *testing.T) {
		assert.False(t, !NullRect().Intersection(a).IsNull() || NullRect().Intersects(a) || a.Intersects(NullRect()), "null rect should intersect nothing")
	})
	t.Run("negative width standardizes", func(t *testing.T) {
		neg := Rect{10, 0, -5, 10}
		if neg.MinX() != 5 || neg.MaxX() != 10 {
			assert.Failf(t, "test failure", "stdMinX/stdMaxX = %v/%v, want 5/10", neg.MinX(), neg.MaxX())
		}
		expectRect(t, "standardized", neg.Standardized(), Rect{5, 0, 5, 10})
		expectRect(t, "intersection uses standardized rect", neg.Intersection(Rect{0, 0, 7, 10}), Rect{5, 0, 2, 10})
	})
	t.Run("insetBy shrinks and grows", func(t *testing.T) {
		r := Rect{0, 0, 100, 50}
		expectRect(t, "inset 10", r.InsetBy(10, 10), Rect{10, 10, 80, 30})
		expectRect(t, "grow 10", r.InsetBy(-10, -10), Rect{-10, -10, 120, 70})
		{
			got := NullRect().InsetBy(-10, -10)
			assert.Truef(t, got.IsNull(), "insetBy of null = %+v, want null", got)
		}
	})
	t.Run("contains includes edges", func(t *testing.T) {
		outer := Rect{0, 0, 100, 100}
		assert.False(t, !outer.Contains(Rect{10, 10, 20, 20}) || !outer.Contains(outer), "rect inside and rect equal to the container should be contained")
		assert.False(t, outer.Contains(Rect{90, 0, 20, 10}), "rect crossing the right edge should not be contained")
		assert.False(t, outer.Contains(NullRect()) || NullRect().Contains(outer), "null rects should not contain or be contained")
	})
	t.Run("stdMin and stdMax are the same for positive sizes", func(t *testing.T) {
		r := Rect{3, 4, 5, 6}
		if r.MinX() != 3 || r.MaxX() != 8 || r.MinY() != 4 || r.MaxY() != 10 {
			assert.Failf(t, "test failure", "std edges of %+v = %v %v %v %v", r, r.MinX(), r.MaxX(), r.MinY(), r.MaxY())
		}
	})
}

func TestSharedEdgeCount(t *testing.T) {
	base := Rect{X: 100, Y: 100, Width: 400, Height: 300}
	tests := []struct {
		name string
		b    Rect
		want int
	}{
		{"identical", base, 4},
		{"same origin, narrower", Rect{X: 100, Y: 100, Width: 200, Height: 300}, 3},
		{"same origin and size shifted by one", Rect{X: 101, Y: 100, Width: 400, Height: 300}, 2},
		{"disjoint", Rect{X: 0, Y: 0, Width: 10, Height: 10}, 0},
		{"negative width normalizes to the same edges", Rect{X: 500, Y: 100, Width: -400, Height: 300}, 4},
		{"exact equality, not a tolerance", Rect{X: 100 + 1e-12, Y: 100, Width: 400, Height: 300}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			{
				got := base.SharedEdgeCount(tt.b)
				require.Equalf(t, tt.want, got, "numSharedEdges = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestRawEndpointsAndStandardizedBoundsRemainDistinct(t *testing.T) {
	r := Rect{10, 20, -5, -8}
	assert.Equal(t, 5.0, r.EndX())
	assert.Equal(t, 12.0, r.EndY())
	assert.Equal(t, 5.0, r.MinX())
	assert.Equal(t, 10.0, r.MaxX())
	assert.Equal(t, 12.0, r.MinY())
	assert.Equal(t, 20.0, r.MaxY())
	assert.Zero(t, r.Area(), "stored negative dimensions do not contribute area")
	assert.Zero(t, r.OverlapArea(Rect{0, 0, 100, 100}), "display overlap uses stored dimensions")
	assert.Equal(t, 40.0, r.Standardized().Area())
}

func TestOverlapRequiresPositiveArea(t *testing.T) {
	a := Rect{0, 0, 10, 10}
	for _, tc := range []struct {
		name string
		b    Rect
		want Rect
		ok   bool
	}{
		{"overlap", Rect{5, 5, 10, 10}, Rect{5, 5, 5, 5}, true},
		{"negative dimensions", Rect{10, 10, -5, -5}, Rect{5, 5, 5, 5}, true},
		{"touching edge", Rect{10, 0, 10, 10}, Rect{}, false},
		{"touching corner", Rect{10, 10, 10, 10}, Rect{}, false},
		{"disjoint", Rect{20, 20, 10, 10}, Rect{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := a.Overlap(tc.b)
			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestContainsPointUsesHalfOpenStandardizedBounds(t *testing.T) {
	for _, rect := range []Rect{{0, 0, 10, 10}, {10, 10, -10, -10}} {
		for _, tc := range []struct {
			point Point
			want  bool
		}{
			{Point{0, 0}, true},
			{Point{5, 5}, true},
			{Point{0, 5}, true},
			{Point{5, 0}, true},
			{Point{10, 5}, false},
			{Point{5, 10}, false},
			{Point{-1, 5}, false},
		} {
			assert.Equalf(t, tc.want, rect.ContainsPoint(tc.point), "rect=%+v point=%+v", rect, tc.point)
		}
	}
}

func TestValidityDistinguishesEmptyNullAndNonFinite(t *testing.T) {
	for _, tc := range []struct {
		name                string
		rect                Rect
		finite, empty, null bool
		valid               bool
	}{
		{"positive finite", Rect{-10, -20, 30, 40}, true, false, false, true},
		{"empty", Rect{}, true, true, false, false},
		{"negative width", Rect{0, 0, -10, 20}, true, true, false, false},
		{"null sentinel", NullRect(), false, true, true, false},
		{"infinite origin with size", Rect{math.Inf(1), math.Inf(1), 10, 10}, false, false, false, false},
		{"negative infinite origin", Rect{math.Inf(-1), 0, 10, 10}, false, false, false, false},
		{"NaN width", Rect{0, 0, math.NaN(), 10}, false, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.finite, tc.rect.IsFinite())
			assert.Equal(t, tc.empty, tc.rect.IsEmpty())
			assert.Equal(t, tc.null, tc.rect.IsNull())
			assert.Equal(t, tc.valid, tc.rect.IsValid())
		})
	}
}

func TestSameOriginAndSizeCompareExactly(t *testing.T) {
	base := Rect{10, 20, 300, 200}
	tests := []struct {
		name         string
		other        Rect
		origin, size bool
	}{
		{"identical", Rect{10, 20, 300, 200}, true, true},
		{"moved", Rect{11, 20, 300, 200}, false, true},
		{"resized", Rect{10, 20, 300, 201}, true, false},
		{"one ulp apart is not equal", Rect{math.Nextafter(10, 11), 20, 300, 200}, false, true},
		{"negative size is compared as stored", Rect{10, 20, -300, -200}, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.origin, base.SameOrigin(tt.other))
			assert.Equal(t, tt.size, base.SameSize(tt.other))
		})
	}
}
