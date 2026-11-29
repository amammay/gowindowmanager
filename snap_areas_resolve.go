package main

import (
	"math"
	"slices"
)

// snapEdgeDirection is SnapEdgeDetection.direction. screens is the full set of
// screen frames, including frame; the early-distance check ignores frame itself.
// The bool is false when the point is not in any snap area of frame.
func snapEdgeDirection(point snapPoint, frame snapFrame, screens []snapFrame, m snapInsets, cornerSize, earlyDistance float64) (directional, bool) {
	// Maximum edges are valid snap targets, so this is inclusive on all sides.
	if !(point.X >= frame.minX() && point.X <= frame.maxX() && point.Y >= frame.minY() && point.Y <= frame.maxY()) {
		return 0, false
	}
	if d, ok := snapCornerDirection(point, frame, m, cornerSize); ok {
		return d, true
	}
	if earlyDistance > 0 {
		// Only an edge candidate needs the neighbor check.
		if !nearSnapEdge(point, frame, m, earlyDistance) {
			return 0, false
		}
		m = earlySnapInsets(point, frame, screens, m, earlyDistance)
	}
	return snapSideDirection(point, frame, m)
}

// snapCornerDirection is the corner that holds point, if any.
func snapCornerDirection(point snapPoint, frame snapFrame, m snapInsets, cornerSize float64) (directional, bool) {
	if point.X < frame.minX()+m.Left+cornerSize {
		if point.Y >= frame.maxY()-m.Top-cornerSize {
			return dirTopLeft, true
		}
		if point.Y <= frame.minY()+m.Bottom+cornerSize {
			return dirBottomLeft, true
		}
	}
	if point.X > frame.maxX()-m.Right-cornerSize {
		if point.Y >= frame.maxY()-m.Top-cornerSize {
			return dirTopRight, true
		}
		if point.Y <= frame.minY()+m.Bottom+cornerSize {
			return dirBottomRight, true
		}
	}
	return 0, false
}

// nearSnapEdge reports whether point is within the margin or the early distance,
// whichever is larger, of any edge of frame.
func nearSnapEdge(point snapPoint, frame snapFrame, m snapInsets, earlyDistance float64) bool {
	return point.X < frame.minX()+max(m.Left, earlyDistance) ||
		point.X > frame.maxX()-max(m.Right, earlyDistance) ||
		point.Y > frame.maxY()-max(m.Top, earlyDistance) ||
		point.Y < frame.minY()+max(m.Bottom, earlyDistance)
}

// earlySnapInsets returns the margins under an early distance. Shared edges keep
// their margin; an unshared edge uses the early distance. A shared edge needs
// the point within the neighbor's extent along it, so displays of different
// heights are handled.
func earlySnapInsets(point snapPoint, frame snapFrame, screens []snapFrame, m snapInsets, earlyDistance float64) snapInsets {
	shared := func(pred func(snapFrame) bool) bool {
		return slices.ContainsFunc(screens, func(n snapFrame) bool { return n != frame && pred(n) })
	}
	alongX := func(n snapFrame) bool { return point.X >= n.minX() && point.X <= n.maxX() }
	alongY := func(n snapFrame) bool { return point.Y >= n.minY() && point.Y <= n.maxY() }
	if !shared(func(n snapFrame) bool { return math.Abs(n.maxX()-frame.minX()) <= 1 && alongY(n) }) {
		m.Left = earlyDistance
	}
	if !shared(func(n snapFrame) bool { return math.Abs(n.minX()-frame.maxX()) <= 1 && alongY(n) }) {
		m.Right = earlyDistance
	}
	if !shared(func(n snapFrame) bool { return math.Abs(n.minY()-frame.maxY()) <= 1 && alongX(n) }) {
		m.Top = earlyDistance
	}
	if !shared(func(n snapFrame) bool { return math.Abs(n.maxY()-frame.minY()) <= 1 && alongX(n) }) {
		m.Bottom = earlyDistance
	}
	return m
}

// snapSideDirection is the side edge whose margin holds point, if any.
func snapSideDirection(point snapPoint, frame snapFrame, m snapInsets) (directional, bool) {
	if point.X < frame.minX()+m.Left {
		return dirLeft, true
	}
	if point.X > frame.maxX()-m.Right {
		return dirRight, true
	}
	if point.Y > frame.maxY()-m.Top {
		return dirTop, true
	}
	if point.Y < frame.minY()+m.Bottom {
		return dirBottom, true
	}
	return 0, false
}

// directionalLocationOfCursor is SnappingManager.directionalLocationOfCursor for
// screens[screen].
func directionalLocationOfCursor(screens []snapFrame, screen int, loc snapPoint, opts snapAreaOptions) (directional, bool) {
	return snapEdgeDirection(loc, screens[screen], screens,
		snapInsets{Top: opts.MarginTop, Bottom: opts.MarginBottom, Left: opts.MarginLeft, Right: opts.MarginRight},
		opts.CornerSize, opts.EarlyDistance)
}

// snapAreaContainingCursor is SnappingManager.snapAreaContainingCursor(priorSnapArea:at:).
// It returns the first screen, in order, whose snap area contains loc, or nil.
// Each screen's config is taken from the landscape or portrait map by its
// orientation. A compound calculation that finds no area returns nil, as upstream
// returns its result directly.
func snapAreaContainingCursor(screens []snapFrame, loc snapPoint, prior *snapArea, opts snapAreaOptions) *snapArea {
	for i, frame := range screens {
		d, ok := directionalLocationOfCursor(screens, i, loc, opts)
		if !ok {
			continue
		}

		if action, ok := todoSnapAction(d, opts); ok {
			return &snapArea{Screen: i, Directional: d, Action: action}
		}

		var config snapAreaConfig
		if frame.isLandscape() {
			config = opts.Landscape[d]
		} else {
			config = opts.Portrait[d]
		}
		if config.action != "" {
			return &snapArea{Screen: i, Directional: d, Action: config.action}
		}
		if config.compound != 0 {
			return config.compound.snapArea(snapCalc{loc: loc, screen: i, frame: frame, dir: d, prior: prior, opts: opts})
		}
	}
	return nil
}

// todoSnapAction is the Todo exception: the Todo window dragged to the sidebar's
// side runs the Todo action of that side.
func todoSnapAction(d directional, opts snapAreaOptions) (string, bool) {
	switch {
	case !opts.TodoActive:
	case opts.TodoSide == todoSideLeft && d == dirLeft:
		return actLeftTodo, true
	case opts.TodoSide == todoSideRight && d == dirRight:
		return actRightTodo, true
	}
	return "", false
}
