package winanim

import "math"

// Port of upstream Rectangle/WindowAnimation/WindowAnimationResizeResponse.swift.
// Coordinates: sizes only. Times are seconds.

// ResizeRequest is one outstanding size request.
type ResizeRequest struct {
	size         Size
	previous     Size
	sentAt       float64
	acknowledged bool
	progressed   bool
}

// Accepted is a size the application accepted, and when.
type Accepted struct {
	size Size
	time float64
}

// ResizeResponse ports WindowAnimationResizeResponse. It tracks one outstanding
// resize without reading a delayed delivery as a limit.
//
// Use newResizeResponse: upstream's latency and frameInterval start at 1/60 s.
type ResizeResponse struct {
	pending       *ResizeRequest
	accepted      *Accepted
	latency       float64
	frameInterval float64
}

// newResizeResponse returns the upstream initial state.
func newResizeResponse() ResizeResponse {
	return ResizeResponse{latency: 1.0 / 60, frameInterval: 1.0 / 60}
}

// period ports the private WindowAnimationResizeResponse.period.
func (r ResizeResponse) period() float64 {
	return swiftMin(0.05, swiftMax(1.0/120, r.frameInterval))
}

// pendingSize ports WindowAnimationResizeResponse.pendingSize.
func (r ResizeResponse) pendingSize() (Size, bool) {
	if r.pending == nil {
		return Size{}, false
	}
	return r.pending.size, true
}

// freshnessInterval ports WindowAnimationResizeResponse.freshnessInterval.
func (r ResizeResponse) freshnessInterval() float64 { return r.period() * 1.25 }

// readbackInterval ports WindowAnimationResizeResponse.readbackInterval.
func (r ResizeResponse) readbackInterval() float64 {
	return swiftMin(0.1, swiftMax(r.period()*2, r.latency))
}

// responseInterval ports WindowAnimationResizeResponse.responseInterval.
func (r ResizeResponse) responseInterval() float64 {
	return swiftMin(0.15, swiftMax(r.period()*2, r.latency*2))
}

// planningSize ports WindowAnimationResizeResponse.planningSize. A size accepted within
// 150 ms is planned from, in place of the size observed.
func (r ResizeResponse) planningSize(observed Size, at float64) Size {
	if r.accepted == nil || !(at-r.accepted.time <= 0.15) {
		return observed
	}
	return r.accepted.size
}

// hasRecentAcceptance ports WindowAnimationResizeResponse.hasRecentAcceptance.
func (r ResizeResponse) hasRecentAcceptance(at float64) bool {
	return r.accepted != nil && at-r.accepted.time <= r.freshnessInterval()
}

// requested ports WindowAnimationResizeResponse.requested. A retry that still has no
// response raises the latency estimate, so requests do not stack up.
func (r *ResizeResponse) requested(size, previous Size, at float64) {
	if p := r.pending; p != nil && !p.acknowledged && !p.progressed {
		r.latency = swiftMax(r.latency, swiftMin(0.15, at-p.sentAt))
	}
	r.pending = &ResizeRequest{size: size, previous: previous, sentAt: at}
}

// observe ports WindowAnimationResizeResponse.observe(_:at:). It reports whether a
// size observation counts as progress. A delayed intermediate size is progress, not
// delivery of the latest request.
func (r *ResizeResponse) observe(size Size, at float64) bool {
	if r.accepted != nil && SizeMatches(size, r.accepted.size) {
		r.accepted = nil
	}
	p := r.pending
	if p == nil || !(at >= p.sentAt) {
		return false
	}
	if !SizeMatches(size, p.size) {
		progressed := !p.progressed && !SizeMatches(size, p.previous)
		p.progressed = p.progressed || progressed
		return progressed
	}
	if !p.acknowledged {
		r.latency = r.latency*0.75 + swiftMin(0.15, at-p.sentAt)*0.25
	}
	r.pending = nil
	r.accepted = nil
	return true
}

// acknowledge ports WindowAnimationResizeResponse.acknowledge. It records a size the
// application accepted, when that size is the request or a valid intermediate size.
func (r *ResizeResponse) acknowledge(size Size, at float64) bool {
	p := r.pending
	if p == nil || p.acknowledged || !(at >= p.sentAt) ||
		!Finite(size.Width) || !Finite(size.Height) || !(size.Width > 0) || !(size.Height > 0) {
		return false
	}
	delivered := SizeMatches(size, p.size)
	if !(delivered || !SizeMatches(size, p.previous)) {
		return false
	}
	if r.accepted != nil && SizeMatches(size, r.accepted.size) && !delivered {
		return false
	}
	if delivered {
		r.latency = r.latency*0.75 + swiftMin(0.15, at-p.sentAt)*0.25
	}
	p.acknowledged = delivered
	p.progressed = true
	r.accepted = &Accepted{size: size, time: at}
	return true
}

// mayRequest ports WindowAnimationResizeResponse.mayRequest. A new request is allowed
// with nothing pending, or once the pending one has been acknowledged, has progressed,
// or has waited for responseInterval.
func (r ResizeResponse) mayRequest(at float64) bool {
	if r.pending == nil {
		return true
	}
	return r.pending.acknowledged || r.pending.progressed || at-r.pending.sentAt >= r.responseInterval()
}

// SizeMatches ports the private WindowAnimationResizeResponse.matches, which
// compares two sizes to within half a point.
func SizeMatches(a, b Size) bool {
	return math.Abs(a.Width-b.Width) <= 0.5 && math.Abs(a.Height-b.Height) <= 0.5
}
