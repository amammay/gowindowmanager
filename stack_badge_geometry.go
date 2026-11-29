package main

import (
	"math"
	"slices"
)

// Stack badge geometry: where a stack's corners are, which windows are stacked
// at one, and where the list and the pointer corridor to it go.

const (
	// stackBadgeHoverZone is the square, in points, right of and below a corner
	// that opens the list, before the gap is added. Upstream hoverZone.
	stackBadgeHoverZone = 48.0
	// stackBadgeTitleBarClearance is how far below the stack's top edge the list
	// starts, clear of the title bar. Upstream titleBarClearance.
	stackBadgeTitleBarClearance = 50.0
	// stackBadgeListInset is how far right of the stack's left edge the list starts.
	stackBadgeListInset = 12.0
	// stackBadgeListWidth is the width of the list panel. Upstream uses 260.
	stackBadgeListWidth = 260.0
	// stackBadgeRowHeight and stackBadgeListPadding size the rows and the padding
	// around them. Upstream rowHeight and listPadding.
	stackBadgeRowHeight   = 22.0
	stackBadgeListPadding = 4.0
	// stackBadgeCornerSlack is how far, in points, the pointer may sit above or
	// left of a corner and still be in its zone. Upstream uses 4 there.
	stackBadgeCornerSlack = 4.0
	// stackBadgeUIInset grows the visible UI frames when the pointer is tested
	// against them. Upstream insetBy(dx: -8, dy: -8).
	stackBadgeUIInset = 8.0
)

// stackBadgeGrids is every grid Rectangle places windows into, as (columns,
// rows). Cell corners from these are where stacked windows can share an origin.
// It mirrors StackBadgeGeometry.gridDimensions.
var stackBadgeGrids = []struct{ cols, rows int }{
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

// stackBadgeRowsThatFit returns how many rows fit between the list's top edge and
// the bottom edge of the screen, in flipped coordinates where bottom is larger
// than top. Upstream's rowsThatFit(below:above:) takes AppKit's top and bottom,
// which are the same two edges, so the arithmetic is the same: the space less the
// padding, divided by the row height, never below zero.
func stackBadgeRowsThatFit(top, bottom float64) int {
	available := bottom - top - stackBadgeListPadding*2
	return max(0, int(available/stackBadgeRowHeight))
}

// stackBadgeCornerPoints returns the top-left corners of every grid cell across
// the grids, deduplicated, for a screen frame. It mirrors
// StackBadgeGeometry.cornerPoints. Rows of cells run down from the screen's top
// edge, which is the smaller y in this space.
func stackBadgeCornerPoints(screen Rect) []Point {
	if !(screen.Width > 0 && screen.Height > 0) {
		return nil
	}
	var points []Point
	for _, grid := range stackBadgeGrids {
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

// stackBadgeCorner returns the corner whose hover zone holds point, or false. The
// zone runs from a few points before the corner to zone points past it, on both
// axes, and down and right of it. Upstream's zone is down in AppKit, which is
// larger y here, so the test is point.y - corner.y. Among the corners that hold
// the point the nearest wins, the first on a tie.
func stackBadgeCorner(point Point, corners []Point, zone float64) (Point, bool) {
	var best Point
	bestDistance := math.Inf(1)
	found := false
	for _, corner := range corners {
		dx := point.X - corner.X
		dy := point.Y - corner.Y
		if dx < -stackBadgeCornerSlack || dx > zone || dy < -stackBadgeCornerSlack || dy > zone {
			continue
		}
		distance := dx*dx + dy*dy
		if !found || distance < bestDistance {
			best, bestDistance, found = corner, distance, true
		}
	}
	return best, found
}

// stackBadgeDensestIndices returns the indices of the densest cascade cluster
// among origins, the first anchor winning a tie. It mirrors
// StackBadgeGeometry.stackIndices.
func stackBadgeDensestIndices(origins []Point, cascadeRange, tolerance float64) []int {
	var best []int
	for _, anchor := range origins {
		cluster := stackClusterIndices(anchor, origins, cascadeRange, tolerance)
		if len(cluster) > len(best) {
			best = cluster
		}
	}
	return best
}

// stackBadgeSameSizeIndices returns the stack, among frames, of the densest
// cluster's front member, clustered only with frames of its size. It mirrors
// StackBadgeGeometry.sameSizeStackIndices.
func stackBadgeSameSizeIndices(frames []Rect, cascadeRange, tolerance, sizeTolerance float64) []int {
	hovered := stackBadgeDensestIndices(stackOrigins(frames), cascadeRange, tolerance)
	if len(hovered) == 0 {
		return nil
	}
	size := sizeTolerance
	anchor, ok := stackAnchor(hovered[0], frames, cascadeRange, tolerance, &size)
	if !ok {
		return nil
	}
	return stackMembers(anchor, frames, cascadeRange, tolerance, &size)
}

// stackBadgeStack returns the windows stacked at the corner, front to back. The
// candidates are the windows whose origin is within the candidate box around the
// corner, which is the gap plus the cascade range. The stack is the densest
// cascade cluster among them. With sameSizeOnly the stack holds only windows of
// the front window's size. It mirrors the candidate and stack steps of
// StackBadgeManager.query.
func stackBadgeStack(windows []stackCycleWindow, corner Point, cascadeRange, gap float64, sameSizeOnly bool) []stackCycleWindow {
	candidateRange := gap + cascadeRange
	var candidates []stackCycleWindow
	for _, window := range windows {
		dx := window.Frame.X - corner.X
		dy := window.Frame.Y - corner.Y
		if dx >= -stackCycleTolerance && dx <= candidateRange && dy >= -candidateRange && dy <= candidateRange {
			candidates = append(candidates, window)
		}
	}
	frames := make([]Rect, len(candidates))
	for index, window := range candidates {
		frames[index] = window.Frame
	}
	var indices []int
	if sameSizeOnly {
		indices = stackBadgeSameSizeIndices(frames, cascadeRange, stackCycleTolerance, stackSizeTolerance)
	} else {
		indices = stackBadgeDensestIndices(stackOrigins(frames), cascadeRange, stackCycleTolerance)
	}
	stacked := make([]stackCycleWindow, len(indices))
	for position, index := range indices {
		stacked[position] = candidates[index]
	}
	return stacked
}

// stackBadgeListFrame returns the list panel for count rows whose top edge is
// listTop. The panel is kept inside the screen's right edge, as upstream does.
func stackBadgeListFrame(listTop Point, count int, screen Rect) Rect {
	height := float64(count)*stackBadgeRowHeight + stackBadgeListPadding*2
	frame := Rect{X: listTop.X, Y: listTop.Y, Width: stackBadgeListWidth, Height: height}
	if frame.maxX() > screen.maxX() {
		frame.X = screen.maxX() - frame.Width
	}
	return frame
}

// stackBadgeContains matches CGRect.contains: the minimum edges are inside and the
// maximum edges are not.
func stackBadgeContains(r Rect, p Point) bool {
	return p.X >= r.X && p.X < r.maxX() && p.Y >= r.Y && p.Y < r.maxY()
}

// stackBadgeInsideVisible reports whether p is inside any of the visible UI
// frames, each grown by the UI inset. Upstream isInsideVisibleUI.
func stackBadgeInsideVisible(frames []Rect, p Point) bool {
	for _, r := range frames {
		grown := Rect{X: r.X - stackBadgeUIInset, Y: r.Y - stackBadgeUIInset, Width: r.Width + 2*stackBadgeUIInset, Height: r.Height + 2*stackBadgeUIInset}
		if stackBadgeContains(grown, p) {
			return true
		}
	}
	return false
}

// stackBadgeAnchor is the top-left corner of the stack's bounds: the leftmost x
// and the topmost y among its windows. stacked must not be empty.
func stackBadgeAnchor(stacked []stackCycleWindow) Point {
	anchor := Point{X: stacked[0].Frame.X, Y: stacked[0].Frame.Y}
	for _, window := range stacked[1:] {
		anchor.X = min(anchor.X, window.Frame.X)
		anchor.Y = min(anchor.Y, window.Frame.Y)
	}
	return anchor
}

// stackBadgeCorridor is the area between the list and the stack's anchor and
// pointer, which the pointer may cross without dismissing the list. It joins the
// list to where the pointer really is, so the first move toward the list does not
// read as leaving it: a gap pushes the stack down and right of its corner, and the
// pointer can sit outside the list's width.
func stackBadgeCorridor(list Rect, anchor, cursor Point) Rect {
	minX := min(list.X, anchor.X, cursor.X)
	maxX := max(list.maxX(), anchor.X, cursor.X)
	top := min(anchor.Y, cursor.Y)
	return Rect{X: minX, Y: top, Width: maxX - minX, Height: max(0, list.Y-top)}
}
