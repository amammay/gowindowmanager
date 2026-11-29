package main

import (
	"errors"
	"fmt"
	"sort"
)

// Display selection, ordering and display-to-display transfer: which display a
// window is on, the order upstream's ScreenDetection gives displays, and the
// edge-preserving move of a window onto another display.

// BestDisplay is BestDisplayOrdered with the default screen ordering.
func BestDisplay(window Rect, displays []Display, primary int) int {
	return BestDisplayOrdered(window, displays, primary, screenOrderingYThenMinX)
}

// BestDisplayOrdered is the index in displays of the display a window is on, as
// upstream ScreenDetection.screenContaining decides it over the ordered
// screens: the first ordered display whose frame wholly contains the window,
// else the first ordered display with the strictly largest overlap. A window
// that overlaps no display falls back to primary (upstream uses NSScreen.main).
func BestDisplayOrdered(window Rect, displays []Display, primary, ordering int) int {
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
	orderedDisplays := OrderedDisplaysByX(displays, ordering)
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
		f := displays[i].Frame
		if window.X >= f.X && window.Y >= f.Y && window.maxX() <= f.maxX() && window.maxY() <= f.maxY() {
			return i
		}
		if a := overlapArea(window, f); a > area {
			best, area = i, a
		}
	}
	return best
}

const (
	screenOrderingMidX = iota + 1
	screenOrderingMinX
	screenOrderingYThenMinX
)

func OrderedDisplays(displays []Display) []Display {
	return OrderedDisplaysByX(displays, screenOrderingYThenMinX)
}

// OrderedDisplaysByX follows Rectangle's ScreenOrdering values: 1 sorts by
// center X, 2 by minimum X, and 3 sorts bands of vertically overlapping displays
// top-to-bottom, each by minimum X. Stable sorting keeps the native input order
// for equal keys.
func OrderedDisplaysByX(displays []Display, ordering int) []Display {
	out := append([]Display(nil), displays...)
	switch ordering {
	case screenOrderingMidX:
		sort.SliceStable(out, func(i, j int) bool {
			a, b := out[i].Frame, out[j].Frame
			return a.X+a.Width/2 < b.X+b.Width/2
		})
	case screenOrderingMinX:
		sort.SliceStable(out, func(i, j int) bool { return out[i].Frame.X < out[j].Frame.X })
	default:
		out = orderedDisplaysInBands(out)
	}
	return out
}

// orderedDisplaysInBands ports upstream 2.0.5 ScreenDetection.order for yThenMinX
// (edb511e): displays are grouped into horizontal bands of vertically overlapping
// displays, top band first, and each band is sorted left to right. The result
// depends only on the layout, not on the order the displays are listed in, unlike
// the old pairwise comparator, which was intransitive for staircase layouts. In
// this top-left space a display's top edge is Y and its bottom edge is maxY.
func orderedDisplaysInBands(ds []Display) []Display {
	byTop := append([]Display(nil), ds...)
	sort.SliceStable(byTop, func(i, j int) bool {
		a, b := byTop[i].Frame, byTop[j].Frame
		if a.Y != b.Y {
			return a.Y < b.Y
		}
		if a.X != b.X {
			return a.X < b.X
		}
		return a.maxY() < b.maxY()
	})
	var bands [][]Display
	bandBottom := 0.0
	for _, d := range byTop {
		if len(bands) > 0 && d.Frame.Y < bandBottom {
			bands[len(bands)-1] = append(bands[len(bands)-1], d)
			bandBottom = max(bandBottom, d.Frame.maxY())
			continue
		}
		bands = append(bands, []Display{d})
		bandBottom = d.Frame.maxY()
	}
	out := make([]Display, 0, len(ds))
	for _, band := range bands {
		sort.SliceStable(band, func(i, j int) bool {
			a, b := band[i].Frame, band[j].Frame
			if a.X != b.X {
				return a.X < b.X
			}
			return a.maxY() < b.maxY()
		})
		out = append(out, band...)
	}
	return out
}

func orderedDisplayIndex(displays, ordered []Display, index int) int {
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

// transferPlacementWithTolerance moves window from displays[current] to the
// display d names, keeping its edges within tolerance of the source edges.
func transferPlacementWithTolerance(window Rect, displays []Display, current int, d ActionDefinition, tolerance float64) (Rect, error) {
	if current < 0 || current >= len(displays) {
		return Rect{}, errNoDisplays
	}
	index := current
	switch d.kind {
	case kindDisplayNext:
		index = (current + 1) % len(displays)
	case kindDisplayPrev:
		index = (current + len(displays) - 1) % len(displays)
	case kindDisplayIndex:
		index = d.index
		if index >= len(displays) {
			return Rect{}, fmt.Errorf("%s requested, but only %d displays are available", d.Name, len(displays))
		}
	}
	if d.kind == kindDisplayIndex && index == current {
		return window, nil
	}
	if len(displays) < 2 {
		return Rect{}, errors.New("display transfer requires at least two displays")
	}
	return transferRect(window, displays[current].Visible, displays[index].Visible, tolerance), nil
}

// transferRect ports Rectangle's edge-preserving per-axis display transfer:
// touching both edges spans the destination; one edge preserves its inset;
// otherwise size and relative center are retained. Oversize windows are clamped.
func transferRect(window, source, destination Rect, tolerance float64) Rect {
	if source.Width <= 0 || source.Height <= 0 || destination.Width <= 0 || destination.Height <= 0 {
		return window
	}
	x := transferAxis(window.X, window.Width, source.X, source.Width, destination.X, destination.Width, tolerance)
	y := transferAxis(window.Y, window.Height, source.Y, source.Height, destination.Y, destination.Height, tolerance)
	if (source.Width > source.Height && destination.Height > destination.Width) || (source.Height > source.Width && destination.Width > destination.Height) {
		if x.both && y.oneEdge {
			if window.Width < x.length {
				x = axisSpan{origin: destination.X + (destination.Width-window.Width)/2, length: window.Width, both: true}
			}
		}
		if y.both && x.oneEdge {
			if window.Height < y.length {
				y = axisSpan{origin: destination.Y + (destination.Height-window.Height)/2, length: window.Height, both: true}
			}
		}
	}
	return Rect{x.origin, y.origin, x.length, y.length}
}

type axisSpan struct {
	origin, length float64
	both, oneEdge  bool
}

func transferAxis(pos, size, src, srcSize, dst, dstSize, tol float64) axisSpan {
	if srcSize <= 0 || dstSize <= 0 {
		return axisSpan{origin: pos, length: size}
	}
	start := pos - src
	end := src + srcSize - (pos + size)
	atStart, atEnd := start <= tol, end <= tol
	if atStart && atEnd {
		s := clamp(start, 0, dstSize/2)
		e := clamp(end, 0, dstSize/2)
		return axisSpan{dst + s, dstSize - s - e, true, false}
	}
	length := min(size, dstSize)
	slack := dstSize - length
	if atStart {
		return axisSpan{dst + clamp(start, 0, slack), length, false, true}
	}
	if atEnd {
		return axisSpan{dst + dstSize - length - clamp(end, 0, slack), length, false, true}
	}
	center := (pos + size/2 - src) / srcSize
	origin := dst + center*dstSize - length/2
	return axisSpan{clamp(origin, dst, dst+slack), length, false, false}
}
