package stackbadge

import (
	"math"
	"slices"
)

// Stack badge geometry: where a stack's corners are, which windows sit at one, and
// where the list and the pointer corridor to it go.

// grids is every grid Rectangle places windows into, as (columns, rows). Cell
// corners from these are where stacked windows can share an origin. It mirrors
// StackBadgeGeometry.gridDimensions.
var grids = []struct{ cols, rows int }{
	{2, 1}, {1, 2},
	{3, 1}, {1, 3},
	{2, 2},
	{4, 1}, {1, 4},
	{3, 2}, {2, 3},
	{4, 2},
	{3, 3},
	{4, 3}, {3, 4},
	{4, 4},
}

// RowsThatFit returns how many rows fit between the list's top edge and the bottom
// edge of the screen, in flipped coordinates where bottom is larger than top.
// Upstream's rowsThatFit(below:above:) takes AppKit's top and bottom, which are the
// same two edges, so the arithmetic is the same: the space less the padding,
// divided by the row height, never below zero.
func RowsThatFit(top, bottom float64) int {
	available := bottom - top - ListPadding*2
	return max(0, int(available/RowHeight))
}

// CornerPoints returns the top-left corners of every grid cell across the grids,
// deduplicated, for a screen frame. It mirrors StackBadgeGeometry.cornerPoints.
// Rows of cells run down from the screen's top edge, which is the smaller y in
// this space.
func CornerPoints(screen Rect) []Point {
	if !(screen.Width > 0 && screen.Height > 0) {
		return nil
	}
	var points []Point
	for _, grid := range grids {
		for col := 0; col < grid.cols; col++ {
			for row := 0; row < grid.rows; row++ {
				p := Point{
					X: screen.X + float64(col)*screen.Width/float64(grid.cols),
					Y: screen.Y + float64(row)*screen.Height/float64(grid.rows),
				}
				duplicate := slices.ContainsFunc(points, func(q Point) bool {
					return math.Abs(q.X-p.X) < 1 && math.Abs(q.Y-p.Y) < 1
				})
				if !duplicate {
					points = append(points, p)
				}
			}
		}
	}
	return points
}

// Corner returns the corner whose hover zone holds point, or false. The zone runs
// from a few points before the corner to zone points past it, on both axes, and
// down and right of it. Upstream's zone is down in AppKit, which is larger y here,
// so the test is point.y - corner.y. Among the corners that hold the point the
// nearest wins, the first on a tie.
func Corner(point Point, corners []Point, zone float64) (Point, bool) {
	var best Point
	bestDistance := math.Inf(1)
	found := false
	for _, corner := range corners {
		dx := point.X - corner.X
		dy := point.Y - corner.Y
		if dx < -CornerSlack || dx > zone || dy < -CornerSlack || dy > zone {
			continue
		}
		distance := dx*dx + dy*dy
		if !found || distance < bestDistance {
			best, bestDistance, found = corner, distance, true
		}
	}
	return best, found
}

// Candidates returns the windows whose origin is within the candidate box around
// corner, in window order. The box is the gap plus the cascade range below and
// beside the corner, and tolerance to the left of it. Stack selection clusters
// these candidates.
func Candidates(windows []Window, corner Point, cascadeRange, gap, tolerance float64) []Window {
	candidateRange := gap + cascadeRange
	var candidates []Window
	for _, window := range windows {
		dx := window.Frame.X - corner.X
		dy := window.Frame.Y - corner.Y
		if dx >= -tolerance && dx <= candidateRange && dy >= -candidateRange && dy <= candidateRange {
			candidates = append(candidates, window)
		}
	}
	return candidates
}

// ListFrame returns the list panel for count rows whose top edge is listTop. The
// panel is kept inside the screen's right edge, as upstream does.
func ListFrame(listTop Point, count int, screen Rect) Rect {
	height := float64(count)*RowHeight + ListPadding*2
	frame := Rect{X: listTop.X, Y: listTop.Y, Width: ListWidth, Height: height}
	if frame.EndX() > screen.EndX() {
		frame.X = screen.EndX() - frame.Width
	}
	return frame
}

// Contains matches CGRect.contains: the minimum edges are inside and the maximum
// edges are not.
func Contains(r Rect, p Point) bool {
	return p.X >= r.X && p.X < r.EndX() && p.Y >= r.Y && p.Y < r.EndY()
}

// InsideVisible reports whether p is inside any of the visible UI frames, each
// grown by the UI inset. Upstream isInsideVisibleUI.
func InsideVisible(frames []Rect, p Point) bool {
	for _, r := range frames {
		grown := Rect{X: r.X - UIInset, Y: r.Y - UIInset, Width: r.Width + 2*UIInset, Height: r.Height + 2*UIInset}
		if Contains(grown, p) {
			return true
		}
	}
	return false
}

// Anchor is the top-left corner of the stack's bounds: the leftmost x and the
// topmost y among its windows. stacked must not be empty.
func Anchor(stacked []Window) Point {
	anchor := Point{X: stacked[0].Frame.X, Y: stacked[0].Frame.Y}
	for _, window := range stacked[1:] {
		anchor.X = min(anchor.X, window.Frame.X)
		anchor.Y = min(anchor.Y, window.Frame.Y)
	}
	return anchor
}

// Corridor is the area between the list and the stack's anchor and pointer, which
// the pointer may cross without dismissing the list. It joins the list to where the
// pointer really is, so the first move toward the list does not read as leaving
// it: a gap pushes the stack down and right of its corner, and the pointer can sit
// outside the list's width.
func Corridor(list Rect, anchor, cursor Point) Rect {
	minX := min(list.X, anchor.X, cursor.X)
	maxX := max(list.EndX(), anchor.X, cursor.X)
	top := min(anchor.Y, cursor.Y)
	return Rect{X: minX, Y: top, Width: maxX - minX, Height: max(0, list.Y-top)}
}
