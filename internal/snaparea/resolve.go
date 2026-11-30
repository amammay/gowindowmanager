package snaparea

import (
	"math"
	"slices"
)

// EdgeDirection is SnapEdgeDetection.direction. screens is the full set of
// screen frames, including frame; the early-distance check ignores frame itself.
// The bool is false when the point is not in any snap area of frame.
func EdgeDirection(point Point, frame Frame, screens []Frame, m Insets, cornerSize, earlyDistance float64) (Directional, bool) {
	// Maximum edges are valid snap targets, so this is inclusive on all sides.
	if !(point.X >= frame.MinX() && point.X <= frame.MaxX() && point.Y >= frame.MinY() && point.Y <= frame.MaxY()) {
		return 0, false
	}
	if d, ok := cornerDirection(point, frame, m, cornerSize); ok {
		return d, true
	}
	if earlyDistance > 0 {
		// Only an edge candidate needs the neighbor check.
		if !nearEdge(point, frame, m, earlyDistance) {
			return 0, false
		}
		m = earlyInsets(point, frame, screens, m, earlyDistance)
	}
	return sideDirection(point, frame, m)
}

// cornerDirection is the corner that holds point, if any.
func cornerDirection(point Point, frame Frame, m Insets, cornerSize float64) (Directional, bool) {
	if point.X < frame.MinX()+m.Left+cornerSize {
		if point.Y >= frame.MaxY()-m.Top-cornerSize {
			return DirTopLeft, true
		}
		if point.Y <= frame.MinY()+m.Bottom+cornerSize {
			return DirBottomLeft, true
		}
	}
	if point.X > frame.MaxX()-m.Right-cornerSize {
		if point.Y >= frame.MaxY()-m.Top-cornerSize {
			return DirTopRight, true
		}
		if point.Y <= frame.MinY()+m.Bottom+cornerSize {
			return DirBottomRight, true
		}
	}
	return 0, false
}

// nearEdge reports whether point is within the margin or the early distance,
// whichever is larger, of any edge of frame.
func nearEdge(point Point, frame Frame, m Insets, earlyDistance float64) bool {
	return point.X < frame.MinX()+max(m.Left, earlyDistance) ||
		point.X > frame.MaxX()-max(m.Right, earlyDistance) ||
		point.Y > frame.MaxY()-max(m.Top, earlyDistance) ||
		point.Y < frame.MinY()+max(m.Bottom, earlyDistance)
}

// earlyInsets returns the margins under an early distance. Shared edges keep
// their margin; an unshared edge uses the early distance. A shared edge needs
// the point within the neighbor's extent along it, so displays of different
// heights are handled.
func earlyInsets(point Point, frame Frame, screens []Frame, m Insets, earlyDistance float64) Insets {
	shared := func(pred func(Frame) bool) bool {
		return slices.ContainsFunc(screens, func(n Frame) bool { return n != frame && pred(n) })
	}
	alongX := func(n Frame) bool { return point.X >= n.MinX() && point.X <= n.MaxX() }
	alongY := func(n Frame) bool { return point.Y >= n.MinY() && point.Y <= n.MaxY() }
	if !shared(func(n Frame) bool { return math.Abs(n.MaxX()-frame.MinX()) <= 1 && alongY(n) }) {
		m.Left = earlyDistance
	}
	if !shared(func(n Frame) bool { return math.Abs(n.MinX()-frame.MaxX()) <= 1 && alongY(n) }) {
		m.Right = earlyDistance
	}
	if !shared(func(n Frame) bool { return math.Abs(n.MinY()-frame.MaxY()) <= 1 && alongX(n) }) {
		m.Top = earlyDistance
	}
	if !shared(func(n Frame) bool { return math.Abs(n.MaxY()-frame.MinY()) <= 1 && alongX(n) }) {
		m.Bottom = earlyDistance
	}
	return m
}

// sideDirection is the side edge whose margin holds point, if any.
func sideDirection(point Point, frame Frame, m Insets) (Directional, bool) {
	if point.X < frame.MinX()+m.Left {
		return DirLeft, true
	}
	if point.X > frame.MaxX()-m.Right {
		return DirRight, true
	}
	if point.Y > frame.MaxY()-m.Top {
		return DirTop, true
	}
	if point.Y < frame.MinY()+m.Bottom {
		return DirBottom, true
	}
	return 0, false
}

// DirectionalAt is SnappingManager.DirectionalAt for
// screens[screen].
func DirectionalAt(screens []Frame, screen int, loc Point, opts Options) (Directional, bool) {
	return EdgeDirection(loc, screens[screen], screens,
		Insets{Top: opts.MarginTop, Bottom: opts.MarginBottom, Left: opts.MarginLeft, Right: opts.MarginRight},
		opts.CornerSize, opts.EarlyDistance)
}

// ResolveAt is SnappingManager.ResolveAt(priorSnapArea:at:).
// It returns the first screen, in order, whose snap area contains loc, or nil.
// Each screen's config is taken from the landscape or portrait map by its
// orientation. A compound calculation that finds no area returns nil, as upstream
// returns its result directly.
func ResolveAt(screens []Frame, loc Point, prior *Area, opts Options) *Area {
	for i, frame := range screens {
		d, ok := DirectionalAt(screens, i, loc, opts)
		if !ok {
			continue
		}

		if action, ok := todoSnapAction(d, opts); ok {
			return &Area{Screen: i, Directional: d, Action: action}
		}

		var config Config
		if frame.IsLandscape() {
			config = opts.Landscape[d]
		} else {
			config = opts.Portrait[d]
		}
		if config.Action != "" {
			return &Area{Screen: i, Directional: d, Action: config.Action}
		}
		if config.Compound != 0 {
			return config.Compound.Area(calc{loc: loc, screen: i, frame: frame, dir: d, prior: prior, opts: opts})
		}
	}
	return nil
}

// todoSnapAction is the Todo exception: the Todo window dragged to the sidebar's
// side runs the Todo action of that side.
func todoSnapAction(d Directional, opts Options) (string, bool) {
	switch {
	case !opts.TodoActive:
	case opts.TodoSide == TodoSideLeft && d == DirLeft:
		return ActLeftTodo, true
	case opts.TodoSide == TodoSideRight && d == DirRight:
		return ActRightTodo, true
	}
	return "", false
}
