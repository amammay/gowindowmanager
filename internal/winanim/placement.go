package winanim

import (
	"math"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

// Port of upstream Rectangle/WindowAnimation/WindowAnimationPlacement.swift,
// together with the geometry helpers it uses from upstream WindowAnimationGeometry
// (same file), WindowAnimationSize and WindowAnimationSizeFeedback (same file), and
// the ClampedWindowAligner.aligned(window:inZone:sharedEdges:) and
// WindowFrameBounds.constrained helpers that it calls.
//
// Coordinates: AX space, top-left origin with y growing downward. Upstream feeds
// these functions screenFlipped frames, and Rect is top-left, so no conversion is
// needed. Edge names follow upstream CGRect.sharedEdges: Edges.Top is maxY
// (the visual bottom in AX space) and Bottom is minY (the visual top).

// AlignmentTolerance is ClampedWindowAligner.alignmentTolerance.
const AlignmentTolerance = 1.0

// Point is CGPoint.
type Point struct{ X, Y float64 }

// Size is CGSize.
type Size struct{ Width, Height float64 }

// Edges is upstream Edge, the OptionSet returned by CGRect.sharedEdges.
type Edges struct{ Left, Right, Top, Bottom bool }

// SharedEdges ports CGRect.sharedEdges(withRect:tolerance:). Each edge is
// shared when its coordinate differs from the other rectangle's by at most tolerance.
func SharedEdges(r, other geometry.Rect, tolerance float64) Edges {
	var e Edges
	if math.Abs(r.X-other.X) <= tolerance {
		e.Left = true
	}
	if math.Abs(r.EndX()-other.EndX()) <= tolerance {
		e.Right = true
	}
	if math.Abs(r.EndY()-other.EndY()) <= tolerance {
		e.Top = true
	}
	if math.Abs(r.Y-other.Y) <= tolerance {
		e.Bottom = true
	}
	return e
}

// swiftMin and swiftMax mirror Swift's min and max, which the upstream animation
// code calls. They are kept rather than replaced by Go's builtins, because the two
// differ on ties and NaN. min(x, y) returns y only when y < x, and max(x, y) returns
// y only when y >= x. So a NaN y is ignored and x is returned, while a NaN x is
// returned unchanged. Go's builtins return NaN for either argument. On a tie, min keeps
// x and max takes y, which decides the sign of a zero. Go's builtins pick the signed
// zero differently. Do not swap these for min and max without re-checking those cases.
func swiftMin(x, y float64) float64 {
	if y < x {
		return y
	}
	return x
}

func swiftMax(x, y float64) float64 {
	if y >= x {
		return y
	}
	return x
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// finiteRect reports whether all four components are finite. Go Rect has no
// null or infinite state, so a non-finite component stands in for CGRect.null.
func finiteRect(r geometry.Rect) bool {
	return finite(r.X) && finite(r.Y) && finite(r.Width) && finite(r.Height)
}

// Valid ports WindowAnimationGeometry.valid.
func Valid(r geometry.Rect) bool {
	return finiteRect(r) && r.Width > 0 && r.Height > 0
}

// near ports WindowAnimationGeometry.near.
func near(a, b geometry.Rect, tolerance float64) bool {
	return Valid(a) && Valid(b) &&
		math.Abs(a.X-b.X) <= tolerance && math.Abs(a.Y-b.Y) <= tolerance &&
		math.Abs(a.Width-b.Width) <= tolerance && math.Abs(a.Height-b.Height) <= tolerance
}

// containsRect ports CGRectContainsRect for a non-empty inner rectangle. An
// empty inner rectangle is never contained.
func containsRect(outer, inner geometry.Rect) bool {
	if inner.Width <= 0 || inner.Height <= 0 {
		return false
	}
	return inner.X >= outer.X && inner.EndX() <= outer.EndX() &&
		inner.Y >= outer.Y && inner.EndY() <= outer.EndY()
}

// intersection ports CGRectIntersection. The boolean is false when the
// rectangles do not overlap with positive area, which is CGRect.null upstream;
// rectangles that only touch along an edge do not overlap.
func intersection(a, b geometry.Rect) (geometry.Rect, bool) {
	x0 := math.Max(a.X, b.X)
	y0 := math.Max(a.Y, b.Y)
	x1 := math.Min(a.EndX(), b.EndX())
	y1 := math.Min(a.EndY(), b.EndY())
	if !(x0 < x1 && y0 < y1) {
		return geometry.Rect{}, false
	}
	return geometry.Rect{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}, true
}

// union ports CGRectUnion. A non-finite rectangle, standing in for null, is
// ignored.
func union(a, b geometry.Rect) geometry.Rect {
	if !finiteRect(a) {
		return b
	}
	if !finiteRect(b) {
		return a
	}
	x0 := math.Min(a.X, b.X)
	y0 := math.Min(a.Y, b.Y)
	x1 := math.Max(a.EndX(), b.EndX())
	y1 := math.Max(a.EndY(), b.EndY())
	return geometry.Rect{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
}

// inset ports CGRect.InsetBy(dx:dy:).
func inset(r geometry.Rect, dx, dy float64) geometry.Rect {
	return geometry.Rect{X: r.X + dx, Y: r.Y + dy, Width: r.Width - 2*dx, Height: r.Height - 2*dy}
}

// alignedInZone ports ClampedWindowAligner.aligned(window:inZone:sharedEdges:).
// A shared edge pins the window to that side of the zone, a shared pair centers it,
// and an axis within alignmentTolerance of the zone size is left alone.
func alignedInZone(window, zone geometry.Rect, sharedEdges Edges) geometry.Rect {
	result := window
	if math.Abs(window.Width-zone.Width) > AlignmentTolerance {
		if sharedEdges.Left && !sharedEdges.Right {
			result.X = zone.X
		} else if sharedEdges.Right && !sharedEdges.Left {
			result.X = zone.EndX() - window.Width
		} else {
			result.X = math.Round((zone.Width-window.Width)/2.0) + zone.X
		}
	}
	if math.Abs(window.Height-zone.Height) > AlignmentTolerance {
		if sharedEdges.Top && !sharedEdges.Bottom {
			result.Y = zone.EndY() - window.Height
		} else if sharedEdges.Bottom && !sharedEdges.Top {
			result.Y = zone.Y
		} else {
			result.Y = math.Round((zone.Height-window.Height)/2.0) + zone.Y
		}
	}
	return result
}

// constrainFrame ports WindowFrameBounds.constrained. The gap is applied on
// the right and on the top side only, as upstream does. A non-finite frame or screen
// is returned unchanged, as upstream returns a null or infinite frame unchanged.
func constrainFrame(frame, screen geometry.Rect, gap float64) geometry.Rect {
	if !finiteRect(frame) || !finiteRect(screen) {
		return frame
	}
	result := frame
	if result.X < screen.X {
		result.X = screen.X
	} else if result.EndX() > screen.EndX() {
		result.X = screen.EndX() - result.Width - gap
	}
	// Window coordinates grow downwards; preserve the normal mover's bottom-first correction.
	if result.EndY() > screen.EndY() {
		result.Y = screen.EndY() - result.Height
	} else if result.Y < screen.Y {
		result.Y = screen.Y + gap
	}
	return result
}

// optionalEqual compares two optional CGFloat values as Swift's == does.
func optionalEqual(a, b *float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// Placement ports WindowAnimationPlacement. screenFrame is the visible frame
// of the display, in AX space. sharedEdges is nil when upstream passes nil, which
// disables edge alignment; a non-nil value with no edges set still centers the
// window, as upstream does with Edge.none.
type Placement struct {
	screenFrame       geometry.Rect
	sharedEdges       *Edges
	constrainToScreen bool
	gap               float64
}

// positionBeforeGrowing ports WindowAnimationPlacement.positionBeforeGrowing. It
// returns the origin to write before a resize that would otherwise clip at the old
// origin, and false when no move is needed.
func (p Placement) positionBeforeGrowing(previous, requested geometry.Rect) (Point, bool) {
	if !p.constrainToScreen {
		return Point{}, false
	}
	start := Point{X: previous.X, Y: previous.Y}
	position := start
	if requested.Width > previous.Width+1 && previous.X+requested.Width > p.screenFrame.EndX()+1 && requested.X < previous.X {
		position.X = requested.X
	}
	if requested.Height > previous.Height+1 && previous.Y+requested.Height > p.screenFrame.EndY()+1 && requested.Y < previous.Y {
		position.Y = requested.Y
	}
	if position == start {
		return Point{}, false
	}
	return position, true
}

// frame ports WindowAnimationPlacement.frame(for:actualSize:origin:progress:). The
// bounds blend from the union of the screen and the initial frame to the screen as
// progress runs from 0 to 1, so an out-of-bounds window comes back gradually.
func (p Placement) frame(requested geometry.Rect, actualSize Size, origin geometry.Rect, progress float64) geometry.Rect {
	frame := geometry.Rect{X: requested.X, Y: requested.Y, Width: actualSize.Width, Height: actualSize.Height}
	if p.sharedEdges != nil {
		frame = alignedInZone(frame, requested, *p.sharedEdges)
	}
	if !p.constrainToScreen {
		return frame
	}
	initialBounds := union(p.screenFrame, origin)
	t := swiftMin(1, swiftMax(0, progress))
	bounds := geometry.Rect{
		X:      initialBounds.X + (p.screenFrame.X-initialBounds.X)*t,
		Y:      initialBounds.Y + (p.screenFrame.Y-initialBounds.Y)*t,
		Width:  initialBounds.Width + (p.screenFrame.Width-initialBounds.Width)*t,
		Height: initialBounds.Height + (p.screenFrame.Height-initialBounds.Height)*t,
	}
	return constrainFrame(frame, bounds, p.gap)
}

// intermediateFrame ports WindowAnimationPlacement.intermediateFrame. A transient
// resize response must not send the origin past its requested trajectory.
func (p Placement) intermediateFrame(resolved, requested, previous geometry.Rect, maximumCorrection float64) geometry.Rect {
	result := resolved
	result.X = swiftMin(swiftMax(resolved.X, swiftMin(previous.X, requested.X)), swiftMax(previous.X, requested.X))
	result.Y = swiftMin(swiftMax(resolved.Y, swiftMin(previous.Y, requested.Y)), swiftMax(previous.Y, requested.Y))
	limit := swiftMax(0, maximumCorrection)
	result.X += swiftMin(limit, swiftMax(-limit, resolved.X-result.X))
	result.Y += swiftMin(limit, swiftMax(-limit, resolved.Y-result.Y))
	return result
}

// coordinate is the per-axis step of coordinatedPosition.
func coordinate(value, size, previous, previousSize, start, startSize, end, endSize float64) float64 {
	// When the two edges move apart (or together), advancing position without the
	// corresponding resize makes the opposite edge reverse.
	if end < start && end+endSize >= start+startSize-0.5 && size >= previousSize {
		return swiftMin(previous, swiftMax(swiftMin(previous+previousSize, end+endSize)-size, value))
	}
	if end > start && end+endSize <= start+startSize+0.5 && size <= previousSize {
		return swiftMax(previous, swiftMin(swiftMax(previous+previousSize, end+endSize)-size, value))
	}
	return value
}

// coordinatedPosition ports WindowAnimationPlacement.coordinatedPosition.
func (p Placement) coordinatedPosition(position Point, size Size, previous, origin, destination geometry.Rect) Point {
	return Point{
		X: coordinate(position.X, size.Width, previous.X, previous.Width,
			origin.X, origin.Width, destination.X, destination.Width),
		Y: coordinate(position.Y, size.Height, previous.Y, previous.Height,
			origin.Y, origin.Height, destination.Y, destination.Height),
	}
}

// animationSize ports WindowAnimationSize.animationSize. A reported minimum
// hint, no larger than the origin, keeps a shrinking axis from being requested below it.
func animationSize(requested, origin Size, hint *Size) Size {
	if hint == nil {
		return requested
	}
	axis := func(requested, origin, hint float64) float64 {
		if !finite(hint) || !(hint > 0) || !(hint <= origin+2) || !(requested < origin) {
			return requested
		}
		return swiftMax(requested, swiftMin(origin, hint))
	}
	return Size{
		Width:  axis(requested.Width, origin.Width, hint.Width),
		Height: axis(requested.Height, origin.Height, hint.Height),
	}
}

// sizeObservation is one oversized shrink response, recorded for one animation.
type sizeObservation struct {
	requested, actual Size
	time              float64
}

// sizeFeedback ports WindowAnimationSizeFeedback. Evidence is scoped to one
// animation: after three consistent oversized responses, an axis that stays fixed
// (or a fixed aspect ratio) is used to plan the next size. The state is never a
// learned minimum.
type sizeFeedback struct {
	observations []sizeObservation
	fixedWidth   *float64
	fixedHeight  *float64
	aspectRatio  *float64
}

// observe ports WindowAnimationSizeFeedback.observe.
func (f *sizeFeedback) observe(requested Size, actual geometry.Rect, server *geometry.Rect, at float64) {
	if server == nil || !Valid(actual) || !near(actual, *server, 1) ||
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
	f.observations = append(f.observations, sizeObservation{
		requested: requested, actual: Size{Width: actual.Width, Height: actual.Height}, time: at,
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
func (f *sizeFeedback) size(requested Size) Size {
	result := requested
	if f.fixedWidth != nil {
		result.Width = *f.fixedWidth
	}
	if f.fixedHeight != nil {
		result.Height = *f.fixedHeight
	}
	if f.aspectRatio != nil {
		ratio := *f.aspectRatio
		result.Width = swiftMin(result.Width, result.Height*ratio)
		result.Height = result.Width / ratio
	}
	return result
}

func (f *sizeFeedback) reset() {
	f.observations = nil
	f.fixedWidth = nil
	f.fixedHeight = nil
	f.aspectRatio = nil
}

// PlacementOptions is the screen and edge context a motion ends in.
type PlacementOptions struct {
	// ScreenFrame is the visible frame of the destination display.
	ScreenFrame geometry.Rect
	// SharedEdges marks the edges the destination shares with its neighbours. Nil means none.
	SharedEdges *Edges
	// ConstrainToScreen keeps the frame on the screen.
	ConstrainToScreen bool
	// Gap is the gap between windows, in points.
	Gap float64
}

// NewPlacement returns the placement that o describes.
func NewPlacement(o PlacementOptions) *Placement {
	return &Placement{screenFrame: o.ScreenFrame, sharedEdges: o.SharedEdges, constrainToScreen: o.ConstrainToScreen, gap: o.Gap}
}
