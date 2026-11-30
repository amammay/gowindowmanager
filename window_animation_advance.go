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
	observed := c.activity.window
	var st *winAnimWindowState
	var deferredResize *winAnimSize
	if observed != nil {
		st = observed.state()
		st.reads = &winAnimReadCache{}
		st.intermediateStep = c.activity.animation != nil || c.activity.keyboard != nil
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
		deferredResize = c.refreshMotionReadback(observed, at)
	} else if observed != nil && st.policy != nil {
		if !c.verifyWrites(observed, at) {
			return
		}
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

	switch {
	case c.activity.pendingSettlement != nil && c.activity.window != nil:
		c.advanceSettlement()
	case c.activity.pendingRelease != nil && c.activity.window != nil:
		c.advanceRelease(at)
	case c.activity.keyboard != nil:
		c.advanceKeyboard(at, presentation)
	case c.activity.animation != nil:
		c.activity.animation.tick(presentation)
	}
}
