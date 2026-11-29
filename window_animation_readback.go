package main

// The core's reads of the window it drives, and what they confirm about its writes.

// serverFrame ports the private DirectWindowAnimator.serverFrame. It reuses a reading
// from the current advance, and returns nil when the window has no WindowServer entry.
func (c *winAnimDirect) serverFrame(element winAnimElement) *Rect {
	st := element.state()
	if st.reads != nil && st.reads.server != nil {
		return st.reads.server
	}
	if c.readServerFrame == nil {
		return nil
	}
	frame, ok := c.readServerFrame(element)
	if !ok {
		return nil
	}
	if st.reads != nil {
		st.reads.server = &frame
	}
	return &frame
}

// serverFrameNear reports whether the WindowServer frame is near target.
func (c *winAnimDirect) serverFrameNear(element winAnimElement, target Rect, tolerance float64) bool {
	server := c.serverFrame(element)
	return server != nil && winAnimNear(*server, target, tolerance)
}

// acknowledgeResize ports DirectWindowAnimator.acknowledgeResize. The resize stays
// pending until WindowServer confirms it, even after AX accepts the write.
func (c *winAnimDirect) acknowledgeResize(element winAnimElement, at float64) {
	size, ok := element.size()
	if !ok {
		return
	}
	st := element.state()
	if !st.resizeResponse.acknowledge(size, at) {
		return
	}
	st.resizeNotified = false
}

// refreshMotionReadback is the readback of advance while a motion runs. It samples the
// WindowServer frame when one is due and acknowledges a notified resize. It returns the
// resize whose acknowledgement the end of the advance should retry, when the frame had
// no budget for it yet.
func (c *winAnimDirect) refreshMotionReadback(window winAnimElement, at float64) (deferredResize *winAnimSize) {
	st := window.state()
	now := at
	if st.verificationTime != nil {
		now = *st.verificationTime
	}
	if _, ok := st.resizeResponse.pendingSize(); !ok {
		st.resizeNotified = false
	}
	if winAnimReadbackDue(st, now) {
		c.sampleServerFrame(window, now)
	} else if st.expectedOrigin != nil {
		// Successful position writes are usable between bounded samples. An
		// unacknowledged size is never substituted for the observed size.
		if st.observedFrame != nil {
			st.observedFrame.X = st.expectedOrigin.X
			st.observedFrame.Y = st.expectedOrigin.Y
		}
	}
	if pending, ok := st.resizeResponse.pendingSize(); ok && st.resizeNotified &&
		st.observedFrame != nil && !st.needsRecovery {
		// Server geometry can satisfy the notification without an AX round trip. A
		// slower fallback must leave enough time for the window to move.
		if window.animationAllowsSizeRead(true) {
			c.acknowledgeResize(window, now)
		} else {
			return &pending
		}
	}
	return nil
}

// winAnimReadbackDue reports whether a running motion needs a new WindowServer sample.
func winAnimReadbackDue(st *winAnimWindowState, now float64) bool {
	if st.yieldRequested {
		return false
	}
	response := st.resizeResponse
	age := now - st.observedAt
	needsGrowth := false
	if st.observedFrame != nil {
		size := response.planningSize(winAnimSizeOf(*st.observedFrame), now)
		if st.destination != nil {
			needsGrowth = st.destination.Width > size.Width+0.5 || st.destination.Height > size.Height+0.5
		}
	}
	growthReadbackDue := needsGrowth && age > response.freshnessInterval() && !response.hasRecentAcceptance(now)
	_, hasPending := response.pendingSize()
	resizeResponseDue := st.resizeNotified && hasPending && age >= response.frameInterval
	return st.observedFrame == nil || st.needsRecovery || st.needsFreshGeometry ||
		resizeResponseDue || growthReadbackDue || age >= response.readbackInterval()
}

// sampleServerFrame records a WindowServer sample as the observed frame, or forgets the
// observed frame when there is no usable one.
func (c *winAnimDirect) sampleServerFrame(window winAnimElement, now float64) {
	st := window.state()
	actual := c.serverFrame(window)
	if actual == nil || !winAnimValid(*actual) {
		st.observedFrame = nil
		return
	}
	frame := *actual
	st.observedFrame = &frame
	st.observedAt = now
	st.expectedOrigin = nil
	progressed := st.resizeResponse.observe(winAnimSizeOf(frame), now)
	st.needsRecovery = false
	st.needsFreshGeometry = false
	// An unchanged readback must not consume a resize notification.
	if _, stillPending := st.resizeResponse.pendingSize(); progressed || !stillPending {
		st.resizeNotified = false
	}
}

// verifyWrites is the readback of advance outside a motion: it lets the write policy
// check the AX frame when it asks to. It reports false when the window asked to yield
// during the read, which ends the advance.
func (c *winAnimDirect) verifyWrites(window winAnimElement, at float64) bool {
	st := window.state()
	policy := *st.policy
	st.observedFrame = nil
	verificationTime := at
	if st.verificationTime != nil {
		verificationTime = *st.verificationTime
	}
	policy.now = verificationTime
	if policy.needsVerification() {
		actual := window.frame()
		if st.yieldRequested {
			return false
		}
		policy.observe(actual, c.serverFrame(window), verificationTime)
	}
	st.policy = &policy
	return true
}
