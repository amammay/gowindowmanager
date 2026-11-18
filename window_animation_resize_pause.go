package main

import "math"

// Port of upstream Rectangle/WindowAnimation/WindowAnimationResizePause.swift.
// Coordinates: AX space (top-left origin, y grows downward). Times are seconds.
//
// Suppresses repeated shrinking only for the current motion. Final placement still
// retries the requested size; this state never becomes a learned limit.

// winAnimAxisObservation is one axis's record of a rejected, oversized shrink.
type winAnimAxisObservation struct {
	actual, firstRequest, lastRequest, startedAt float64
	count                                        int
}

// winAnimResizeMotion ports WindowAnimationResizePause.Motion: the trajectory that
// holds a rejected dimension and moves the other to its aligned destination.
type winAnimResizeMotion struct {
	destination Rect
	startedAt   float64
	width       *float64
	height      *float64
	x, y        winAnimAxis
}

// endsAt ports WindowAnimationResizePause.Motion.endsAt.
func (m winAnimResizeMotion) endsAt() float64 {
	return m.startedAt + winAnimMax(m.x.duration, m.y.duration)
}

// sample ports WindowAnimationResizePause.Motion.sample(requested:at:). The position of
// an axis whose size is held follows its trajectory and is rounded to whole points. An
// axis whose size is not held keeps the requested origin. Velocities are reported only
// for a held axis, and the held size reports zero.
func (m winAnimResizeMotion) sample(requested Rect, at float64) (Rect, [4]*float64) {
	xPos, xVel := m.x.sample(winAnimMax(0, at-m.startedAt))
	yPos, yVel := m.y.sample(winAnimMax(0, at-m.startedAt))
	frame := Rect{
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
		velocity[0] = winAnimPtr(xVel)
		velocity[2] = winAnimPtr(0)
	}
	if m.height != nil {
		velocity[1] = winAnimPtr(yVel)
		velocity[3] = winAnimPtr(0)
	}
	return frame, velocity
}

// winAnimResizePause ports WindowAnimationResizePause. It notices when the application
// refuses to shrink a dimension during a motion, and holds that dimension at its
// current size while the other follows the original trajectory.
type winAnimResizePause struct {
	width  *winAnimAxisObservation
	height *winAnimAxisObservation
	motion *winAnimResizeMotion
}

// observe ports WindowAnimationResizePause.observe. A missing or disagreeing server
// frame clears all state. Otherwise, a dimension that stays larger than requested over
// repeated, consistent requests is held, while the motion is still running.
func (p *winAnimResizePause) observe(requested winAnimSize, actual Rect, server *Rect, destination Rect,
	placement winAnimPlacement, origin Rect, velocity winAnimPoint, now, endingAt float64) {
	if server == nil || !winAnimValid(actual) || !winAnimValid(*server) {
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
			retainedWidth = winAnimPtr(*m.width)
		}
		if m.height != nil && heightAgrees && math.Abs(actual.Height-*m.height) <= 1 && requested.Height < *m.height-1 {
			retainedHeight = winAnimPtr(*m.height)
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
		p.width, blockedWidth = winAnimObserveAxis(p.width, requested.Width, actual.Width, now)
	}
	blockedHeight := false
	if heightAgrees {
		p.height, blockedHeight = winAnimObserveAxis(p.height, requested.Height, actual.Height, now)
	}
	canStart := endingAt > now
	heldWidth := retainedWidth
	if heldWidth == nil && canStart && blockedWidth {
		heldWidth = winAnimPtr(actual.Width)
	}
	heldHeight := retainedHeight
	if heldHeight == nil && canStart && blockedHeight {
		heldHeight = winAnimPtr(actual.Height)
	}
	if heldWidth == nil && heldHeight == nil {
		p.motion = nil
		return
	}
	if p.motion != nil && winAnimOptionalEqual(heldWidth, p.motion.width) && winAnimOptionalEqual(heldHeight, p.motion.height) {
		return
	}

	// Only the rejected axis pauses. The other dimension continues to follow the
	// original trajectory rather than growing at completion.
	finalSize := winAnimSize{Width: destination.Width, Height: destination.Height}
	if heldWidth != nil {
		finalSize.Width = *heldWidth
	}
	if heldHeight != nil {
		finalSize.Height = *heldHeight
	}
	aligned := placement.frame(destination, finalSize, origin, 1)
	remaining := winAnimMax(0.06, endingAt-now)
	p.motion = &winAnimResizeMotion{
		destination: aligned,
		startedAt:   now,
		width:       heldWidth,
		height:      heldHeight,
		x:           newWinAnimAxis(actual.X, aligned.X, velocity.X, remaining, 0),
		y:           newWinAnimAxis(actual.Y, aligned.Y, velocity.Y, remaining, 0),
	}
}

// winAnimObserveAxis ports WindowAnimationResizePause.observeAxis. It returns the
// updated observation and whether the axis is blocked. An axis is blocked after two
// requests that shrink and are both refused by at least 2 points, across at least 30 ms.
func winAnimObserveAxis(observation *winAnimAxisObservation, requested, actual, now float64) (*winAnimAxisObservation, bool) {
	if !(actual > requested+1) {
		return nil, false
	}
	if observation == nil || !(now >= observation.startedAt) ||
		!(math.Abs(observation.actual-actual) <= 1) || !(requested <= observation.lastRequest+1) {
		return &winAnimAxisObservation{actual: actual, firstRequest: requested,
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
