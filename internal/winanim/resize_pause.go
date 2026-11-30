package winanim

import (
	"math"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

// Port of upstream Rectangle/WindowAnimation/WindowAnimationResizePause.swift.
// Coordinates: AX space (top-left origin, y grows downward). Times are seconds.
//
// Suppresses repeated shrinking only for the current motion. Final placement still
// retries the requested size; this state never becomes a learned limit.

// axisObservation is one axis's record of a rejected, oversized shrink.
type axisObservation struct {
	actual, firstRequest, lastRequest, startedAt float64
	count                                        int
}

// resizeMotion ports WindowAnimationResizePause.Motion: the trajectory that
// holds a rejected dimension and moves the other to its aligned destination.
type resizeMotion struct {
	destination geometry.Rect
	startedAt   float64
	width       *float64
	height      *float64
	x, y        axis
}

// endsAt ports WindowAnimationResizePause.Motion.endsAt.
func (m resizeMotion) endsAt() float64 {
	return m.startedAt + swiftMax(m.x.duration, m.y.duration)
}

// sample ports WindowAnimationResizePause.Motion.sample(requested:at:). The position of
// an axis whose size is held follows its trajectory and is rounded to whole points. An
// axis whose size is not held keeps the requested origin. Velocities are reported only
// for a held axis, and the held size reports zero.
func (m resizeMotion) sample(requested geometry.Rect, at float64) (geometry.Rect, [4]*float64) {
	xPos, xVel := m.x.sample(swiftMax(0, at-m.startedAt))
	yPos, yVel := m.y.sample(swiftMax(0, at-m.startedAt))
	frame := geometry.Rect{
		X:      requested.X,
		Y:      requested.Y,
		Width:  requested.Width,
		Height: requested.Height,
	}
	if m.width != nil {
		frame.X = math.Round(xPos)
		frame.Width = *m.width
	}
	if m.height != nil {
		frame.Y = math.Round(yPos)
		frame.Height = *m.height
	}
	var velocity [4]*float64
	if m.width != nil {
		velocity[0] = new(xVel)
		velocity[2] = new(float64(0))
	}
	if m.height != nil {
		velocity[1] = new(yVel)
		velocity[3] = new(float64(0))
	}
	return frame, velocity
}

// resizePause ports WindowAnimationResizePause. It notices when the application
// refuses to shrink a dimension during a motion, and holds that dimension at its
// current size while the other follows the original trajectory.
type resizePause struct {
	width  *axisObservation
	height *axisObservation
	motion *resizeMotion
}

// observe ports WindowAnimationResizePause.observe. A missing or disagreeing server
// frame clears all state. Otherwise, a dimension that stays larger than requested over
// repeated, consistent requests is held, while the motion is still running.
func (p *resizePause) observe(o resizePauseObservation, t resizePauseTarget, now float64) {
	requested, actual, server, velocity := o.requested, o.actual, o.server, o.velocity
	destination, placement, origin, endingAt := t.destination, t.placement, t.origin, t.endingAt
	if server == nil || !Valid(actual) || !Valid(*server) {
		p.width = nil
		p.height = nil
		p.motion = nil
		return
	}
	widthAgrees := math.Abs(actual.Width-server.Width) <= 1
	heightAgrees := math.Abs(actual.Height-server.Height) <= 1
	var retainedWidth, retainedHeight *float64
	if m := p.motion; m != nil {
		if m.width != nil && widthAgrees && math.Abs(actual.Width-*m.width) <= 1 && requested.Width < *m.width-1 {
			retainedWidth = new(*m.width)
		}
		if m.height != nil && heightAgrees && math.Abs(actual.Height-*m.height) <= 1 && requested.Height < *m.height-1 {
			retainedHeight = new(*m.height)
		}
	}
	if !widthAgrees {
		p.width = nil
	}
	if !heightAgrees {
		p.height = nil
	}
	blockedWidth := false
	if widthAgrees {
		p.width, blockedWidth = observeAxis(p.width, requested.Width, actual.Width, now)
	}
	blockedHeight := false
	if heightAgrees {
		p.height, blockedHeight = observeAxis(p.height, requested.Height, actual.Height, now)
	}
	canStart := endingAt > now
	heldWidth := retainedWidth
	if heldWidth == nil && canStart && blockedWidth {
		heldWidth = new(actual.Width)
	}
	heldHeight := retainedHeight
	if heldHeight == nil && canStart && blockedHeight {
		heldHeight = new(actual.Height)
	}
	if heldWidth == nil && heldHeight == nil {
		p.motion = nil
		return
	}
	if p.motion != nil && optionalEqual(heldWidth, p.motion.width) && optionalEqual(heldHeight, p.motion.height) {
		return
	}

	// Only the rejected axis pauses. The other dimension continues to follow the
	// original trajectory rather than growing at completion.
	finalSize := Size{Width: destination.Width, Height: destination.Height}
	if heldWidth != nil {
		finalSize.Width = *heldWidth
	}
	if heldHeight != nil {
		finalSize.Height = *heldHeight
	}
	aligned := placement.frame(destination, finalSize, origin, 1)
	remaining := swiftMax(0.06, endingAt-now)
	p.motion = &resizeMotion{
		destination: aligned,
		startedAt:   now,
		width:       heldWidth,
		height:      heldHeight,
		x:           newAxis(actual.X, aligned.X, velocity.X, remaining, 0),
		y:           newAxis(actual.Y, aligned.Y, velocity.Y, remaining, 0),
	}
}

// observeAxis ports WindowAnimationResizePause.observeAxis. It returns the
// updated observation and whether the axis is blocked. An axis is blocked after two
// requests that shrink and are both refused by at least 2 points, across at least 30 ms.
func observeAxis(observation *axisObservation, requested, actual, now float64) (*axisObservation, bool) {
	if !(actual > requested+1) {
		return nil, false
	}
	if observation == nil || !(now >= observation.startedAt) ||
		!(math.Abs(observation.actual-actual) <= 1) || !(requested <= observation.lastRequest+1) {
		return &axisObservation{actual: actual, firstRequest: requested,
			lastRequest: requested, startedAt: now, count: 1}, false
	}
	previous := *observation
	if requested < previous.lastRequest-0.5 {
		previous.count++
	}
	previous.lastRequest = requested
	blocked := previous.count >= 2 && previous.firstRequest-requested >= 2 && now-previous.startedAt >= 0.03
	return &previous, blocked
}

// resizePauseObservation is one frame's reading for resizePause.observe: the size the motion
// asked for, the frame the window reports in each space and the velocity of its origin.
type resizePauseObservation struct {
	requested Size
	actual    geometry.Rect
	server    *geometry.Rect
	velocity  Point
}

// resizePauseTarget is the motion a refused shrink is observed in: its destination, the
// placement that shapes it, its origin and the time it ends.
type resizePauseTarget struct {
	destination geometry.Rect
	placement   Placement
	origin      geometry.Rect
	endingAt    float64
}
