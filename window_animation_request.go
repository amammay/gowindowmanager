package main

import "sync"

// Port of the pure state of upstream Rectangle/WindowAnimation/WindowAnimationRequest.swift.
// The AX observer and process identity helpers in that file are not ported: they
// call Accessibility and proc_pidinfo. Notifications only schedule readback; they do
// not prove a frame was displayed. No coordinates are involved.

// winAnimRequest ports WindowAnimationRequest. It records geometry notifications for
// one animation and runs the cancellation callback at most once. Upstream guards it
// with an NSLock, and so does this port, since notifications arrive on other threads.
type winAnimRequest struct {
	mu           sync.Mutex
	terminated   bool
	cancellation func()
	changed      bool
	resized      bool
}

// newWinAnimRequest ports WindowAnimationRequest.init(cancellation:). cancellation may be nil.
func newWinAnimRequest(cancellation func()) *winAnimRequest {
	return &winAnimRequest{cancellation: cancellation}
}

// geometryChanged ports WindowAnimationRequest.geometryChanged(resized:).
func (r *winAnimRequest) geometryChanged(resized bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.changed = true
	r.resized = r.resized || resized
}

// consumeGeometryChange ports WindowAnimationRequest.consumeGeometryChange. It returns
// whether a change was recorded since the last call, and clears it.
func (r *winAnimRequest) consumeGeometryChange() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	result := r.changed
	r.changed = false
	return result
}

// consumeResizeChange ports WindowAnimationRequest.consumeResizeChange.
func (r *winAnimRequest) consumeResizeChange() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	result := r.resized
	r.resized = false
	return result
}

// cancel ports WindowAnimationRequest.cancel. It terminates the request and runs the
// cancellation callback once, outside the lock.
func (r *winAnimRequest) cancel() {
	r.mu.Lock()
	if r.terminated {
		r.mu.Unlock()
		return
	}
	r.terminated = true
	callback := r.cancellation
	r.cancellation = nil
	r.mu.Unlock()
	if callback != nil {
		callback()
	}
}

// complete ports WindowAnimationRequest.complete. It terminates the request without
// running the cancellation callback.
func (r *winAnimRequest) complete() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.terminated = true
	r.cancellation = nil
}

// isCurrent ports WindowAnimationRequest.isCurrent.
func (r *winAnimRequest) isCurrent() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return !r.terminated
}
