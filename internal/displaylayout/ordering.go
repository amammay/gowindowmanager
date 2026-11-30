// Package displaylayout selects, orders and transfers displays using geometry
// supplied by its caller. Coordinates are logical points in top-left, y-down space.
//
// A frame accessor lets ordering preserve the caller's complete display records.
// The package has no dependency on settings, action catalogues or native windows.
package displaylayout

import (
	"sort"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

// Best returns the index in displays of the display a window is on, as
// upstream ScreenDetection.screenContaining decides it over the ordered
// screens: the first ordered display whose frame wholly contains the window,
// else the first ordered display with the strictly largest overlap. A window
// that overlaps no display falls back to primary (upstream uses NSScreen.main).
// Empty input returns -1; an invalid primary falls back to the first input record.
func Best[T comparable](window geometry.Rect, displays []T, primary int, ordering Ordering, frame func(T) geometry.Rect) int {
	if len(displays) == 0 {
		return -1
	}
	if primary < 0 || primary >= len(displays) {
		primary = 0
	}
	order := make([]int, len(displays))
	for i := range order {
		order[i] = i
	}
	orderedDisplays := Ordered(displays, ordering, frame)
	pos := func(i int) int {
		for j, d := range orderedDisplays {
			if d == displays[i] {
				return j
			}
		}
		return i
	}
	sort.SliceStable(order, func(a, b int) bool { return pos(order[a]) < pos(order[b]) })
	best, area := primary, 0.0
	for _, i := range order {
		f := frame(displays[i])
		if window.X >= f.X && window.Y >= f.Y && window.EndX() <= f.EndX() && window.EndY() <= f.EndY() {
			return i
		}
		if a := window.OverlapArea(f); a > area {
			best, area = i, a
		}
	}
	return best
}

// Ordering follows Rectangle's persisted ScreenOrdering values. Unknown values
// use the same vertical-band ordering as OrderYThenMinX.
type Ordering int

const (
	OrderMidX Ordering = iota + 1
	OrderMinX
	OrderYThenMinX
)

// Ordered follows Rectangle's ScreenOrdering values: 1 sorts by
// center X, 2 by minimum X, and 3 sorts bands of vertically overlapping displays
// top-to-bottom, each by minimum X. Stable sorting keeps the native input order
// for equal keys. The input slice is copied, and frame must return stable geometry
// for each record throughout the call.
func Ordered[T any](displays []T, ordering Ordering, frame func(T) geometry.Rect) []T {
	out := append([]T(nil), displays...)
	switch ordering {
	case OrderMidX:
		sort.SliceStable(out, func(i, j int) bool {
			a, b := frame(out[i]), frame(out[j])
			return a.X+a.Width/2 < b.X+b.Width/2
		})
	case OrderMinX:
		sort.SliceStable(out, func(i, j int) bool { return frame(out[i]).X < frame(out[j]).X })
	default:
		out = orderedInBands(out, frame)
	}
	return out
}

// orderedInBands ports upstream 2.0.5 ScreenDetection.order for yThenMinX
// (edb511e): displays are grouped into horizontal bands of vertically overlapping
// displays, top band first, and each band is sorted left to right. The result
// depends only on the layout, not on the order the displays are listed in, unlike
// the old pairwise comparator, which was intransitive for staircase layouts. In
// this top-left space a display's top edge is Y and its bottom edge is maxY.
func orderedInBands[T any](ds []T, frame func(T) geometry.Rect) []T {
	byTop := append([]T(nil), ds...)
	sort.SliceStable(byTop, func(i, j int) bool {
		a, b := frame(byTop[i]), frame(byTop[j])
		if a.Y != b.Y {
			return a.Y < b.Y
		}
		if a.X != b.X {
			return a.X < b.X
		}
		return a.EndY() < b.EndY()
	})
	var bands [][]T
	bandBottom := 0.0
	for _, d := range byTop {
		if len(bands) > 0 && frame(d).Y < bandBottom {
			bands[len(bands)-1] = append(bands[len(bands)-1], d)
			bandBottom = max(bandBottom, frame(d).EndY())
			continue
		}
		bands = append(bands, []T{d})
		bandBottom = frame(d).EndY()
	}
	out := make([]T, 0, len(ds))
	for _, band := range bands {
		sort.SliceStable(band, func(i, j int) bool {
			a, b := frame(band[i]), frame(band[j])
			if a.X != b.X {
				return a.X < b.X
			}
			return a.EndY() < b.EndY()
		})
		out = append(out, band...)
	}
	return out
}

// OrderedIndex finds the selected record in an ordered copy. It compares the
// complete record, including metadata, so matching frames can remain distinct.
// An invalid or missing selection returns zero, as the application expects.
func OrderedIndex[T comparable](displays, ordered []T, index int) int {
	if index < 0 || index >= len(displays) {
		return 0
	}
	for i, display := range ordered {
		if display == displays[index] {
			return i
		}
	}
	return 0
}
