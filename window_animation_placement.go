package main

import "math"

// Port of upstream Rectangle/WindowAnimation/WindowAnimationPlacement.swift,
// together with the geometry helpers it uses from upstream WindowAnimationGeometry
// (same file), WindowAnimationSize and WindowAnimationSizeFeedback (same file), and
// the ClampedWindowAligner.aligned(window:inZone:sharedEdges:) and
// WindowFrameBounds.constrained helpers that it calls.
//
// Coordinates: AX space, top-left origin with y growing downward. Upstream feeds
// these functions screenFlipped frames, and Rect is top-left, so no conversion is
// needed. Edge names follow upstream CGRect.sharedEdges: winAnimEdges.Top is maxY
// (the visual bottom in AX space) and Bottom is minY (the visual top).

// winAnimAlignmentTolerance is ClampedWindowAligner.alignmentTolerance.
const winAnimAlignmentTolerance = 1.0

// winAnimPoint is CGPoint.
type winAnimPoint struct{ X, Y float64 }

// winAnimSize is CGSize.
type winAnimSize struct{ Width, Height float64 }

// winAnimEdges is upstream Edge, the OptionSet returned by CGRect.sharedEdges.
type winAnimEdges struct{ Left, Right, Top, Bottom bool }

// winAnimSharedEdges ports CGRect.sharedEdges(withRect:tolerance:). Each edge is
// shared when its coordinate differs from the other rectangle's by at most tolerance.
func winAnimSharedEdges(r, other Rect, tolerance float64) winAnimEdges {
	var e winAnimEdges
	if math.Abs(r.X-other.X) <= tolerance {
		e.Left = true
	}
	if math.Abs(r.maxX()-other.maxX()) <= tolerance {
		e.Right = true
	}
	if math.Abs(r.maxY()-other.maxY()) <= tolerance {
		e.Top = true
	}
	if math.Abs(r.Y-other.Y) <= tolerance {
		e.Bottom = true
	}
	return e
}

// winAnimMin and winAnimMax mirror Swift's min and max, which the upstream animation
// code calls. They are kept rather than replaced by Go's builtins, because the two
// differ on ties and NaN. min(x, y) returns y only when y < x, and max(x, y) returns
// y only when y >= x. So a NaN y is ignored and x is returned, while a NaN x is
// returned unchanged. Go's builtins return NaN for either argument. On a tie, min keeps
// x and max takes y, which decides the sign of a zero. Go's builtins pick the signed
// zero differently. Do not swap these for min and max without re-checking those cases.
func winAnimMin(x, y float64) float64 {
	if y < x {
		return y
	}
	return x
}

func winAnimMax(x, y float64) float64 {
	if y >= x {
		return y
	}
	return x
}

func winAnimFinite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// winAnimFiniteRect reports whether all four components are finite. Go Rect has no
// null or infinite state, so a non-finite component stands in for CGRect.null.
func winAnimFiniteRect(r Rect) bool {
	return winAnimFinite(r.X) && winAnimFinite(r.Y) && winAnimFinite(r.Width) && winAnimFinite(r.Height)
}

// winAnimValid ports WindowAnimationGeometry.valid.
func winAnimValid(r Rect) bool {
	return winAnimFiniteRect(r) && r.Width > 0 && r.Height > 0
}

// winAnimNear ports WindowAnimationGeometry.near.
func winAnimNear(a, b Rect, tolerance float64) bool {
	return winAnimValid(a) && winAnimValid(b) &&
		math.Abs(a.X-b.X) <= tolerance && math.Abs(a.Y-b.Y) <= tolerance &&
		math.Abs(a.Width-b.Width) <= tolerance && math.Abs(a.Height-b.Height) <= tolerance
}

// winAnimContainsRect ports CGRectContainsRect for a non-empty inner rectangle. An
// empty inner rectangle is never contained.
func winAnimContainsRect(outer, inner Rect) bool {
	if inner.Width <= 0 || inner.Height <= 0 {
		return false
	}
	return inner.X >= outer.X && inner.maxX() <= outer.maxX() &&
		inner.Y >= outer.Y && inner.maxY() <= outer.maxY()
}

// winAnimIntersection ports CGRectIntersection. The boolean is false when the
// rectangles do not overlap with positive area, which is CGRect.null upstream;
// rectangles that only touch along an edge do not overlap.
func winAnimIntersection(a, b Rect) (Rect, bool) {
	x0 := math.Max(a.X, b.X)
	y0 := math.Max(a.Y, b.Y)
	x1 := math.Min(a.maxX(), b.maxX())
	y1 := math.Min(a.maxY(), b.maxY())
	if !(x0 < x1 && y0 < y1) {
		return Rect{}, false
	}
	return Rect{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}, true
}

// winAnimUnion ports CGRectUnion. A non-finite rectangle, standing in for null, is
// ignored.
func winAnimUnion(a, b Rect) Rect {
	if !winAnimFiniteRect(a) {
		return b
	}
	if !winAnimFiniteRect(b) {
		return a
	}
	x0 := math.Min(a.X, b.X)
	y0 := math.Min(a.Y, b.Y)
	x1 := math.Max(a.maxX(), b.maxX())
	y1 := math.Max(a.maxY(), b.maxY())
	return Rect{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
}

// winAnimInset ports CGRect.insetBy(dx:dy:).
func winAnimInset(r Rect, dx, dy float64) Rect {
	return Rect{X: r.X + dx, Y: r.Y + dy, Width: r.Width - 2*dx, Height: r.Height - 2*dy}
}

// winAnimAlignedInZone ports ClampedWindowAligner.aligned(window:inZone:sharedEdges:).
// A shared edge pins the window to that side of the zone, a shared pair centers it,
// and an axis within alignmentTolerance of the zone size is left alone.
func winAnimAlignedInZone(window, zone Rect, sharedEdges winAnimEdges) Rect {
	result := window
	if math.Abs(window.Width-zone.Width) > winAnimAlignmentTolerance {
		if sharedEdges.Left && !sharedEdges.Right {
			result.X = zone.X
		} else if sharedEdges.Right && !sharedEdges.Left {
			result.X = zone.maxX() - window.Width
		} else {
			result.X = math.Round((zone.Width-window.Width)/2.0) + zone.X
		}
	}
	if math.Abs(window.Height-zone.Height) > winAnimAlignmentTolerance {
		if sharedEdges.Top && !sharedEdges.Bottom {
			result.Y = zone.maxY() - window.Height
		} else if sharedEdges.Bottom && !sharedEdges.Top {
			result.Y = zone.Y
		} else {
			result.Y = math.Round((zone.Height-window.Height)/2.0) + zone.Y
		}
	}
	return result
}

// winAnimConstrainFrame ports WindowFrameBounds.constrained. The gap is applied on
// the right and on the top side only, as upstream does. A non-finite frame or screen
// is returned unchanged, as upstream returns a null or infinite frame unchanged.
func winAnimConstrainFrame(frame, screen Rect, gap float64) Rect {
	if !winAnimFiniteRect(frame) || !winAnimFiniteRect(screen) {
		return frame
	}
	result := frame
	if result.X < screen.X {
		result.X = screen.X
	} else if result.maxX() > screen.maxX() {
		result.X = screen.maxX() - result.Width - gap
	}
	// Window coordinates grow downwards; preserve the normal mover's bottom-first correction.
	if result.maxY() > screen.maxY() {
		result.Y = screen.maxY() - result.Height
	} else if result.Y < screen.Y {
		result.Y = screen.Y + gap
	}
	return result
}

// winAnimOptionalEqual compares two optional CGFloat values as Swift's == does.
func winAnimOptionalEqual(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// winAnimPlacement ports WindowAnimationPlacement. screenFrame is the visible frame
// of the display, in AX space. sharedEdges is nil when upstream passes nil, which
// disables edge alignment; a non-nil value with no edges set still centers the
// window, as upstream does with Edge.none.
type winAnimPlacement struct {
	screenFrame       Rect
	sharedEdges       *winAnimEdges
	constrainToScreen bool
	gap               float64
}

// positionBeforeGrowing ports WindowAnimationPlacement.positionBeforeGrowing. It
// returns the origin to write before a resize that would otherwise clip at the old
// origin, and false when no move is needed.
func (p winAnimPlacement) positionBeforeGrowing(previous, requested Rect) (winAnimPoint, bool) {
	if !p.constrainToScreen {
		return winAnimPoint{}, false
	}
	start := winAnimPoint{X: previous.X, Y: previous.Y}
	position := start
	if requested.Width > previous.Width+1 && previous.X+requested.Width > p.screenFrame.maxX()+1 && requested.X < previous.X {
		position.X = requested.X
	}
	if requested.Height > previous.Height+1 && previous.Y+requested.Height > p.screenFrame.maxY()+1 && requested.Y < previous.Y {
		position.Y = requested.Y
	}
	if position == start {
		return winAnimPoint{}, false
	}
	return position, true
}

// frame ports WindowAnimationPlacement.frame(for:actualSize:origin:progress:). The
// bounds blend from the union of the screen and the initial frame to the screen as
// progress runs from 0 to 1, so an out-of-bounds window comes back gradually.
func (p winAnimPlacement) frame(requested Rect, actualSize winAnimSize, origin Rect, progress float64) Rect {
	frame := Rect{X: requested.X, Y: requested.Y, Width: actualSize.Width, Height: actualSize.Height}
	if p.sharedEdges != nil {
		frame = winAnimAlignedInZone(frame, requested, *p.sharedEdges)
	}
	if !p.constrainToScreen {
		return frame
	}
	initialBounds := winAnimUnion(p.screenFrame, origin)
	t := winAnimMin(1, winAnimMax(0, progress))
	bounds := Rect{
		X:      initialBounds.X + (p.screenFrame.X-initialBounds.X)*t,
		Y:      initialBounds.Y + (p.screenFrame.Y-initialBounds.Y)*t,
		Width:  initialBounds.Width + (p.screenFrame.Width-initialBounds.Width)*t,
		Height: initialBounds.Height + (p.screenFrame.Height-initialBounds.Height)*t,
	}
	return winAnimConstrainFrame(frame, bounds, p.gap)
}

// intermediateFrame ports WindowAnimationPlacement.intermediateFrame. A transient
// resize response must not send the origin past its requested trajectory.
func (p winAnimPlacement) intermediateFrame(resolved, requested, previous Rect, maximumCorrection float64) Rect {
	result := resolved
	result.X = winAnimMin(winAnimMax(resolved.X, winAnimMin(previous.X, requested.X)), winAnimMax(previous.X, requested.X))
	result.Y = winAnimMin(winAnimMax(resolved.Y, winAnimMin(previous.Y, requested.Y)), winAnimMax(previous.Y, requested.Y))
	limit := winAnimMax(0, maximumCorrection)
	result.X += winAnimMin(limit, winAnimMax(-limit, resolved.X-result.X))
	result.Y += winAnimMin(limit, winAnimMax(-limit, resolved.Y-result.Y))
	return result
}

// winAnimCoordinate is the per-axis step of coordinatedPosition.
func winAnimCoordinate(value, size, previous, previousSize, start, startSize, end, endSize float64) float64 {
	// When the two edges move apart (or together), advancing position without the
	// corresponding resize makes the opposite edge reverse.
	if end < start && end+endSize >= start+startSize-0.5 && size >= previousSize {
		return winAnimMin(previous, winAnimMax(winAnimMin(previous+previousSize, end+endSize)-size, value))
	}
	if end > start && end+endSize <= start+startSize+0.5 && size <= previousSize {
		return winAnimMax(previous, winAnimMin(winAnimMax(previous+previousSize, end+endSize)-size, value))
	}
	return value
}

// coordinatedPosition ports WindowAnimationPlacement.coordinatedPosition.
func (p winAnimPlacement) coordinatedPosition(position winAnimPoint, size winAnimSize, previous, origin, destination Rect) winAnimPoint {
	return winAnimPoint{
		X: winAnimCoordinate(position.X, size.Width, previous.X, previous.Width,
			origin.X, origin.Width, destination.X, destination.Width),
		Y: winAnimCoordinate(position.Y, size.Height, previous.Y, previous.Height,
			origin.Y, origin.Height, destination.Y, destination.Height),
	}
}

// winAnimAnimationSize ports WindowAnimationSize.animationSize. A reported minimum
// hint, no larger than the origin, keeps a shrinking axis from being requested below it.
func winAnimAnimationSize(requested, origin winAnimSize, hint *winAnimSize) winAnimSize {
	if hint == nil {
		return requested
	}
	axis := func(requested, origin, hint float64) float64 {
		if !winAnimFinite(hint) || !(hint > 0) || !(hint <= origin+2) || !(requested < origin) {
			return requested
		}
		return winAnimMax(requested, winAnimMin(origin, hint))
	}
	return winAnimSize{
		Width:  axis(requested.Width, origin.Width, hint.Width),
		Height: axis(requested.Height, origin.Height, hint.Height),
	}
}

// winAnimSizeObservation is one oversized shrink response, recorded for one animation.
type winAnimSizeObservation struct {
	requested, actual winAnimSize
	time              float64
}

// winAnimSizeFeedback ports WindowAnimationSizeFeedback. Evidence is scoped to one
// animation: after three consistent oversized responses, an axis that stays fixed
// (or a fixed aspect ratio) is used to plan the next size. The state is never a
// learned minimum.
type winAnimSizeFeedback struct {
	observations []winAnimSizeObservation
	fixedWidth   *float64
	fixedHeight  *float64
	aspectRatio  *float64
}

// observe ports WindowAnimationSizeFeedback.observe.
func (f *winAnimSizeFeedback) observe(requested winAnimSize, actual Rect, server *Rect, at float64) {
	if server == nil || !winAnimValid(actual) || !winAnimNear(actual, *server, 1) ||
		actual.Width > requested.Width+1 || actual.Height > requested.Height+1 {
		f.reset()
		return
	}
	if !(math.Abs(actual.Width-requested.Width) > 1 || math.Abs(actual.Height-requested.Height) > 1) {
		f.reset()
		return
	}
	if n := len(f.observations); n > 0 {
		last := f.observations[n-1]
		if math.Abs(last.requested.Width-requested.Width) <= 1 && math.Abs(last.requested.Height-requested.Height) <= 1 {
			return
		}
	}
	f.observations = append(f.observations, winAnimSizeObservation{
		requested: requested, actual: winAnimSize{Width: actual.Width, Height: actual.Height}, time: at,
	})
	if len(f.observations) > 6 {
		f.observations = f.observations[1:]
	}
	if len(f.observations) < 3 {
		return
	}
	first := f.observations[0]
	if !(at-first.time >= 1.0/30) {
		return
	}
	allWidth := true
	allHeight := true
	ratio := actual.Width / actual.Height
	allRatio := true
	for _, o := range f.observations {
		if !(math.Abs(o.actual.Width-actual.Width) <= 1) {
			allWidth = false
		}
		if !(math.Abs(o.actual.Height-actual.Height) <= 1) {
			allHeight = false
		}
		if !(math.Abs(o.actual.Width/o.actual.Height-ratio) <= ratio*0.005) {
			allRatio = false
		}
	}
	f.fixedWidth = nil
	if math.Abs(first.requested.Width-requested.Width) > 2 && allWidth {
		f.fixedWidth = new(actual.Width)
	}
	f.fixedHeight = nil
	if math.Abs(first.requested.Height-requested.Height) > 2 && allHeight {
		f.fixedHeight = new(actual.Height)
	}
	f.aspectRatio = nil
	if f.fixedWidth == nil && f.fixedHeight == nil &&
		math.Abs(first.actual.Width-actual.Width) > 2 && math.Abs(first.actual.Height-actual.Height) > 2 && allRatio {
		f.aspectRatio = new(ratio)
	}
}

// size ports WindowAnimationSizeFeedback.size(for:).
func (f *winAnimSizeFeedback) size(requested winAnimSize) winAnimSize {
	result := requested
	if f.fixedWidth != nil {
		result.Width = *f.fixedWidth
	}
	if f.fixedHeight != nil {
		result.Height = *f.fixedHeight
	}
	if f.aspectRatio != nil {
		ratio := *f.aspectRatio
		result.Width = winAnimMin(result.Width, result.Height*ratio)
		result.Height = result.Width / ratio
	}
	return result
}

func (f *winAnimSizeFeedback) reset() {
	f.observations = nil
	f.fixedWidth = nil
	f.fixedHeight = nil
	f.aspectRatio = nil
}
