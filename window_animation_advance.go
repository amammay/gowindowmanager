package main

// One frame of the core: the window readbacks, the environment checks and the step of
// whichever motion or wait is active.

// advance ports DirectWindowAnimator.advance(at:presentationTime:). It reads the window,
// then moves the active motion one step, or waits for the released snap. The owner calls
// it; it is not reentrant, and a nested call returns at once.
func (c *winAnimDirect) advance(at float64, presentationTime *float64) {
	if c.advancing {
		return
	}
	c.advancing = true
	observed := c.window
	var st *winAnimWindowState
	var deferredResize *winAnimSize
	if observed != nil {
		st = observed.state()
		st.reads = &winAnimReadCache{}
		st.intermediateStep = c.animation != nil || c.keyboard != nil
	}
	defer func() {
		if observed != nil && c.isWindow(observed) && deferredResize != nil {
			if pending, ok := st.resizeResponse.pendingSize(); ok && pending == *deferredResize &&
				st.resizeNotified && !st.needsRecovery && observed.animationAllowsSizeRead(false) {
				c.acknowledgeResize(observed, at)
			}
		}
		if observed != nil {
			st.reads = nil
			st.intermediateStep = false
		}
		c.advancing = false
	}()

	if observed != nil && st.intermediateStep {
		now := at
		if st.verificationTime != nil {
			now = *st.verificationTime
		}
		if _, ok := st.resizeResponse.pendingSize(); !ok {
			st.resizeNotified = false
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
		if !st.yieldRequested && (st.observedFrame == nil || st.needsRecovery || st.needsFreshGeometry ||
			resizeResponseDue || growthReadbackDue || age >= response.readbackInterval()) {
			if actual := c.serverFrame(observed); actual != nil && winAnimValid(*actual) {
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
			} else {
				st.observedFrame = nil
			}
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
			if observed.animationAllowsSizeRead(true) {
				c.acknowledgeResize(observed, now)
			} else {
				deferredResize = &pending
			}
		}
	} else if observed != nil && st.policy != nil {
		policy := *st.policy
		st.observedFrame = nil
		verificationTime := at
		if st.verificationTime != nil {
			verificationTime = *st.verificationTime
		}
		policy.now = verificationTime
		if policy.needsVerification() {
			actual := observed.frame()
			if st.yieldRequested {
				return
			}
			policy.observe(actual, c.serverFrame(observed), verificationTime)
		}
		st.policy = &policy
	}

	if at-c.lastEnvironmentCheck >= 0.1 {
		c.lastEnvironmentCheck = at
		if !c.environmentIsSafe() {
			c.cancel()
			return
		}
	}
	if !c.enabled() {
		c.finish()
		return
	}

	presentation := at
	if presentationTime != nil {
		presentation = *presentationTime
	}

	if pending := c.pendingSettlement; pending != nil && c.window != nil {
		window := c.window
		actual := window.frame()
		server := c.serverFrame(window)
		decision := pending.stability.observe(actual, server, pending.destination, pending.placement,
			pending.origin, c.clock())
		switch decision.kind {
		case winAnimSettlementWaiting:
		case winAnimSettlementRetrySize:
			if window.writeAnimationSize(winAnimSizeOf(pending.destination)) != winAnimAXSuccess {
				c.completeSettlement(winAnimNullFrame)
			}
		case winAnimSettlementRetrySizeAt:
			// Retry the size at this small offset only. Aligning the achieved size here
			// would bypass the settlement trajectory.
			if window.writeAnimationPosition(decision.position) != winAnimAXSuccess ||
				window.writeAnimationSize(winAnimSizeOf(pending.destination)) != winAnimAXSuccess {
				c.completeSettlement(winAnimNullFrame)
				return
			}
		case winAnimSettlementAlign:
			if window.writeAnimationPosition(winAnimPoint{X: decision.frame.X, Y: decision.frame.Y}) != winAnimAXSuccess {
				c.completeSettlement(winAnimNullFrame)
			}
		case winAnimSettlementComplete:
			c.completeSettlement(decision.frame)
		case winAnimSettlementFailed:
			c.completeSettlement(winAnimNullFrame)
		}
		return
	}
	if pending := c.pendingRelease; pending != nil && c.window != nil {
		ax := c.window.frame()
		server := c.serverFrame(c.window)
		decision := pending.stability.observe(ax, server, at)
		if decision == winAnimReleasedSnapWaiting {
			return
		}
		c.clearPendingRelease()
		if decision == winAnimReleasedSnapReady {
			pending.start(ax)
		} else {
			pending.fallback()
		}
		return
	}
	if c.keyboard != nil {
		c.advanceKeyboard(at, presentation)
	} else if c.animation != nil {
		c.animation.tick(presentation)
	}
}
