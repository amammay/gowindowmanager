package main

import "math"

// Port of upstream Rectangle/WindowAnimation/WindowAnimationResizeResponse.swift.
// Coordinates: sizes only. Times are seconds.

// winAnimResizeRequest is one outstanding size request.
type winAnimResizeRequest struct {
	size         winAnimSize
	previous     winAnimSize
	sentAt       float64
	acknowledged bool
	progressed   bool
}

// winAnimAccepted is a size the application accepted, and when.
type winAnimAccepted struct {
	size winAnimSize
	time float64
}

// winAnimResizeResponse ports WindowAnimationResizeResponse. It tracks one outstanding
// resize without reading a delayed delivery as a limit.
//
// Use newWinAnimResizeResponse: upstream's latency and frameInterval start at 1/60 s.
type winAnimResizeResponse struct {
	pending       *winAnimResizeRequest
	accepted      *winAnimAccepted
	latency       float64
	frameInterval float64
}

// newWinAnimResizeResponse returns the upstream initial state.
func newWinAnimResizeResponse() winAnimResizeResponse {
	return winAnimResizeResponse{latency: 1.0 / 60, frameInterval: 1.0 / 60}
}

// period ports the private WindowAnimationResizeResponse.period.
func (r winAnimResizeResponse) period() float64 {
	return winAnimMin(0.05, winAnimMax(1.0/120, r.frameInterval))
}

// pendingSize ports WindowAnimationResizeResponse.pendingSize.
func (r winAnimResizeResponse) pendingSize() (winAnimSize, bool) {
	if r.pending == nil {
		return winAnimSize{}, false
	}
	return r.pending.size, true
}

// freshnessInterval ports WindowAnimationResizeResponse.freshnessInterval.
func (r winAnimResizeResponse) freshnessInterval() float64 { return r.period() * 1.25 }

// readbackInterval ports WindowAnimationResizeResponse.readbackInterval.
func (r winAnimResizeResponse) readbackInterval() float64 {
	return winAnimMin(0.1, winAnimMax(r.period()*2, r.latency))
}

// responseInterval ports WindowAnimationResizeResponse.responseInterval.
func (r winAnimResizeResponse) responseInterval() float64 {
	return winAnimMin(0.15, winAnimMax(r.period()*2, r.latency*2))
}

// planningSize ports WindowAnimationResizeResponse.planningSize. A size accepted within
// 150 ms is planned from, in place of the size observed.
func (r winAnimResizeResponse) planningSize(observed winAnimSize, at float64) winAnimSize {
	if r.accepted == nil || !(at-r.accepted.time <= 0.15) {
		return observed
	}
	return r.accepted.size
}

// hasRecentAcceptance ports WindowAnimationResizeResponse.hasRecentAcceptance.
func (r winAnimResizeResponse) hasRecentAcceptance(at float64) bool {
	return r.accepted != nil && at-r.accepted.time <= r.freshnessInterval()
}

// requested ports WindowAnimationResizeResponse.requested. A retry that still has no
// response raises the latency estimate, so requests do not stack up.
func (r *winAnimResizeResponse) requested(size, previous winAnimSize, at float64) {
	if p := r.pending; p != nil && !p.acknowledged && !p.progressed {
		r.latency = winAnimMax(r.latency, winAnimMin(0.15, at-p.sentAt))
	}
	r.pending = &winAnimResizeRequest{size: size, previous: previous, sentAt: at}
}

// observe ports WindowAnimationResizeResponse.observe(_:at:). It reports whether a
// size observation counts as progress. A delayed intermediate size is progress, not
// delivery of the latest request.
func (r *winAnimResizeResponse) observe(size winAnimSize, at float64) bool {
	if r.accepted != nil && winAnimSizeMatches(size, r.accepted.size) {
		r.accepted = nil
	}
	p := r.pending
	if p == nil || !(at >= p.sentAt) {
		return false
	}
	if !winAnimSizeMatches(size, p.size) {
		progressed := !p.progressed && !winAnimSizeMatches(size, p.previous)
		p.progressed = p.progressed || progressed
		return progressed
	}
	if !p.acknowledged {
		r.latency = r.latency*0.75 + winAnimMin(0.15, at-p.sentAt)*0.25
	}
	r.pending = nil
	r.accepted = nil
	return true
}

// acknowledge ports WindowAnimationResizeResponse.acknowledge. It records a size the
// application accepted, when that size is the request or a valid intermediate size.
func (r *winAnimResizeResponse) acknowledge(size winAnimSize, at float64) bool {
	p := r.pending
	if p == nil || p.acknowledged || !(at >= p.sentAt) ||
		!winAnimFinite(size.Width) || !winAnimFinite(size.Height) || !(size.Width > 0) || !(size.Height > 0) {
		return false
	}
	delivered := winAnimSizeMatches(size, p.size)
	if !(delivered || !winAnimSizeMatches(size, p.previous)) {
		return false
	}
	if r.accepted != nil && winAnimSizeMatches(size, r.accepted.size) && !delivered {
		return false
	}
	if delivered {
		r.latency = r.latency*0.75 + winAnimMin(0.15, at-p.sentAt)*0.25
	}
	p.acknowledged = delivered
	p.progressed = true
	r.accepted = &winAnimAccepted{size: size, time: at}
	return true
}

// mayRequest ports WindowAnimationResizeResponse.mayRequest. A new request is allowed
// with nothing pending, or once the pending one has been acknowledged, has progressed,
// or has waited for responseInterval.
func (r winAnimResizeResponse) mayRequest(at float64) bool {
	if r.pending == nil {
		return true
	}
	return r.pending.acknowledged || r.pending.progressed || at-r.pending.sentAt >= r.responseInterval()
}

// winAnimSizeMatches ports the private WindowAnimationResizeResponse.matches, which
// compares two sizes to within half a point.
func winAnimSizeMatches(a, b winAnimSize) bool {
	return math.Abs(a.Width-b.Width) <= 0.5 && math.Abs(a.Height-b.Height) <= 0.5
}
