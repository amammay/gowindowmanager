package main

import "math"

// The animate request and its routing to the keyboard motion, the released-snap wait
// or the frame animation.

// winAnimAnimateRequest holds the arguments of upstream DirectWindowAnimator.animate.
type winAnimAnimateRequest struct {
	// From is the starting frame. Nil reads the element's frame.
	From *Rect
	// To is the destination frame.
	To Rect
	// Duration is in seconds. Zero selects winAnimCurveDuration.
	Duration float64
	// ResizeOnly animates the size and leaves the position alone.
	ResizeOnly bool
	// ReleasedSnap waits for WindowServer to settle, then animates from the frame it reports.
	ReleasedSnap bool
	// ReleasedSnapFallback places the window immediately when a released snap cannot animate.
	// Nil completes with a null frame.
	ReleasedSnapFallback func() Rect
	// Placement places the window at the end of the motion. Nil moves it directly.
	Placement *winAnimPlacement
	// Profile is the standard or keyboard profile.
	Profile winAnimProfile
	// Offset is added to every frame. Nil is zero.
	Offset func() winAnimPoint
	// Curve maps progress to eased progress. Nil is winAnimCurveValue.
	Curve func(progress float64) float64
	// Completion receives the placed frame, or a null frame when the window was not
	// placed. It is not called when the animation is cancelled or replaced.
	Completion func(Rect)
}

// winAnimPendingRelease is the released-snap wait, upstream's PendingRelease.
type winAnimPendingRelease struct {
	destination Rect
	stability   *winAnimReleasedSnapStability
	start       func(origin Rect)
	fallback    func()
}

// animate ports DirectWindowAnimator.animate. It replaces the active motion of any
// window, starting from the frame it has now, and it makes the requested window the
// active one.
func (c *winAnimDirect) animate(element winAnimElement, req winAnimAnimateRequest) {
	completion := req.Completion
	if completion == nil {
		completion = func(Rect) {}
	}
	duration := req.Duration
	if duration == 0 {
		duration = winAnimCurveDuration
	}
	offset := req.Offset
	if offset == nil {
		offset = func() winAnimPoint { return winAnimPoint{} }
	}
	curve := req.Curve
	if curve == nil {
		curve = winAnimCurveValue
	}

	c.generation++
	generation := c.generation
	c.intent = generation
	st := element.state()
	policy := newWinAnimWritePolicy()
	st.policy = &policy
	st.resizeResponse = newWinAnimResizeResponse()
	st.observedFrame = nil
	st.observedAt = math.Inf(-1)
	st.expectedOrigin = nil
	st.needsFreshGeometry = false
	st.resizeNotified = false
	destination := req.To
	st.destination = &destination
	st.edgeProbeSent = false
	st.needsPositionStep = false
	st.needsRecovery = false
	st.motionApplied = true

	if req.Profile == winAnimProfileKeyboard && !req.ReleasedSnap && !req.ResizeOnly && !c.isNativeResize(element) {
		c.animateKeyboard(element, req.To, req.Placement, generation, completion)
		return
	}
	if c.isWindow(element) {
		c.cancel()
	} else {
		c.finish()
	}
	// Finishing the previous window can synchronously submit a newer request.
	if c.intent != generation {
		return
	}

	if req.ReleasedSnap && !req.ResizeOnly {
		fallback := func() {
			frame := winAnimNullFrame
			if req.ReleasedSnapFallback != nil {
				frame = req.ReleasedSnapFallback()
			}
			completion(frame)
		}
		c.window = element
		c.lastEnvironmentCheck = c.clock()
		c.pendingRelease = &winAnimPendingRelease{
			destination: req.To,
			stability:   newWinAnimReleasedSnapStability(c.clock()),
			start: func(origin Rect) {
				if c.intent != generation {
					return
				}
				// Native display adjustments can replay old geometry during direct
				// motion. Let the caller place a cross-display snap normally.
				if c.crossesDisplays != nil && c.crossesDisplays(origin, req.To) {
					fallback()
					return
				}
				c.startAnimation(element, &origin, req.To, duration, req.ResizeOnly, req.Placement,
					req.Profile, offset, curve, completion)
			},
			fallback: fallback,
		}
		c.startDriving()
		c.advance(c.clock(), nil)
		return
	}
	c.startAnimation(element, req.From, req.To, duration, req.ResizeOnly, req.Placement, req.Profile,
		offset, curve, completion)
}

// clearPendingRelease ports the private DirectWindowAnimator.clearPendingRelease.
func (c *winAnimDirect) clearPendingRelease() {
	c.pendingRelease = nil
	c.window = nil
	c.stopDriving()
}

// advanceRelease is the released-snap step of advance: once the window is stable it
// starts the motion from the frame it reports, or places it immediately.
func (c *winAnimDirect) advanceRelease(at float64) {
	pending := c.pendingRelease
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
}
