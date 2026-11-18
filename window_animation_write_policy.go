package main

import "math"

// Port of upstream Rectangle/WindowAnimation/WindowAnimationWritePolicy.swift.
// Coordinates: AX space (top-left origin, y grows downward), as the frames passed in
// are the AX frames of the window and of WindowServer. Times are seconds.

// winAnimWritePolicy ports WindowAnimationWritePolicy. It decides when a window's
// readback must be verified, and whether the next frame may be predicted instead of
// read, after the window has confirmed the last request twice.
//
// Use newWinAnimWritePolicy: the zero value differs from upstream, whose verifiedAt
// starts at -infinity.
type winAnimWritePolicy struct {
	lastRequest     *Rect
	confirmations   int
	verifiedAt      float64
	now             float64
	geometryChanged bool
}

// newWinAnimWritePolicy returns the upstream initial state.
func newWinAnimWritePolicy() winAnimWritePolicy {
	return winAnimWritePolicy{verifiedAt: math.Inf(-1)}
}

// needsVerification ports WindowAnimationWritePolicy.needsVerification. Verification
// is every 1/30 s until two confirmations, then every 1/20 s after a geometry change
// notification, and every 1/12 s otherwise.
func (p winAnimWritePolicy) needsVerification() bool {
	interval := 1.0 / 12
	if p.confirmations < 2 {
		interval = 1.0 / 30
	} else if p.geometryChanged {
		interval = 1.0 / 20
	}
	return p.lastRequest != nil && p.now-p.verifiedAt >= interval
}

// observe ports WindowAnimationWritePolicy.observe(ax:server:at:). A readback that
// matches both the request and the server counts as a confirmation. Any other readback
// resets the policy.
func (p *winAnimWritePolicy) observe(ax Rect, server *Rect, at float64) {
	p.now = at
	if p.lastRequest == nil || server == nil ||
		!winAnimNear(ax, *p.lastRequest, 1) || !winAnimNear(ax, *server, 1) {
		p.reset()
		return
	}
	if at > p.verifiedAt {
		p.confirmations = min(2, p.confirmations+1)
	}
	p.verifiedAt = at
	p.geometryChanged = false
}

// mayPredict ports WindowAnimationWritePolicy.mayPredict. A frame may be predicted only
// after two confirmations, while progress is below 0.9, and when the frame stays within
// the screen. With constrainToScreen, a moving edge that approaches a screen boundary
// still needs a readback, to detect the system clamping it.
func (p winAnimWritePolicy) mayPredict(frame Rect, previous *Rect, placement winAnimPlacement, progress float64) bool {
	if !(p.confirmations >= 2) || p.needsVerification() || !(progress < 0.9) || previous == nil {
		return false
	}
	if placement.constrainToScreen {
		bounds := winAnimInset(placement.screenFrame, placement.gap, placement.gap)
		if !winAnimContainsRect(bounds, *previous) || !winAnimContainsRect(bounds, frame) {
			return false
		}
		if _, moves := placement.positionBeforeGrowing(*previous, frame); moves {
			return false
		}
		// A stationary edge at the screen boundary is safe; a moving edge
		// approaching it still needs a readback to detect system clamping.
		oldEdges := [4]float64{previous.X, previous.maxX(), previous.Y, previous.maxY()}
		newEdges := [4]float64{frame.X, frame.maxX(), frame.Y, frame.maxY()}
		boundaries := [4]float64{bounds.X, bounds.maxX(), bounds.Y, bounds.maxY()}
		for i := range oldEdges {
			if math.Abs(newEdges[i]-boundaries[i]) < 2 && !(math.Abs(newEdges[i]-oldEdges[i]) < 0.5) {
				return false
			}
		}
	}
	return true
}

// requested ports WindowAnimationWritePolicy.requested(_:).
func (p *winAnimWritePolicy) requested(frame Rect) {
	f := frame
	p.lastRequest = &f
}

// reset ports WindowAnimationWritePolicy.reset.
func (p *winAnimWritePolicy) reset() {
	p.confirmations = 0
	p.verifiedAt = p.now
	p.lastRequest = nil
}
