package main

import "math"

// The core's frame animation: each frame's write, the final placement and the handoff
// to the settlement. The timing model it runs on is in window_animation_frame.go.

// winAnimFrameRun is one frame animation of the core: the arguments of upstream
// DirectWindowAnimator.startAnimation and the locals its closures share.
type winAnimFrameRun struct {
	core        *winAnimDirect
	element     winAnimElement
	origin      Rect
	destination Rect
	resizeOnly  bool
	placement   *winAnimPlacement
	profile     winAnimProfile
	completion  func(Rect)

	// nativeResize leaves the resize to the application: one write, then alignment.
	nativeResize         bool
	nativeResizeAccepted bool
	needsSettlement      bool
	restoreAccessibility func()
	hint                 *winAnimSize

	previousFrame    Rect
	lastSampledFrame *Rect
	lastWriteTime    float64
	sizeFeedback     winAnimSizeFeedback
	resizePause      winAnimResizePause
	handoff          winAnimHandoff

	reachedDestination  bool
	finalized           bool
	finalResizeAccepted bool
	verifiedFinalFrame  *Rect
	finalFrame          *Rect
}

// startAnimation ports the private DirectWindowAnimator.startAnimation. It starts the
// frame animation, which writes each frame through the element, and then the settlement
// when the motion has a placement.
func (c *winAnimDirect) startAnimation(element winAnimElement, from *Rect, destination Rect, duration float64,
	resizeOnly bool, placement *winAnimPlacement, profile winAnimProfile, offset func() winAnimPoint,
	curve func(float64) float64, completion func(Rect)) {
	origin := element.frame()
	if from != nil {
		origin = *from
	}
	if !c.enabled() || !c.environmentIsSafe() || element.isFullScreen() ||
		!winAnimValid(origin) || !winAnimValid(destination) || origin == destination {
		completion(winAnimNullFrame)
		return
	}
	// Certain apps (such as IINA) apply their aspect ratio asynchronously. Resize once,
	// then align the settled size at completion without triggering another size change.
	nativeResize := winAnimSizeOf(origin) != winAnimSizeOf(destination) && c.isNativeResize(element)
	restoreAccessibility := element.beginAnimatedAdjustment()
	startedAt := c.clock()
	r := &winAnimFrameRun{
		core:                 c,
		element:              element,
		origin:               origin,
		destination:          destination,
		resizeOnly:           resizeOnly,
		placement:            placement,
		profile:              profile,
		completion:           completion,
		nativeResize:         nativeResize,
		needsSettlement:      placement != nil && !nativeResize,
		restoreAccessibility: restoreAccessibility,
		previousFrame:        origin,
		lastWriteTime:        c.clock(),
	}
	r.hint = c.minimumHint(element)
	st := element.state()
	c.lastEnvironmentCheck = c.clock()
	c.window = element

	frameCurve := curve
	if c.smoothResize && winAnimSizeOf(origin) != winAnimSizeOf(destination) {
		frameCurve = winAnimResizeValue
	}
	maximumDuration := winAnimMax(0.6, duration*2.5)
	c.animation = newWinAnimFrameAnimation(origin, destination, startedAt, duration, winAnimFrameAnimationConfig{
		offset:               offset,
		curve:                frameCurve,
		maximumFrameInterval: func() float64 { return 1.0 / 30 },
		maximumDuration:      &maximumDuration,
		didApplyFrame:        func() bool { return st.motionApplied },
		catchesUp:            true,
		write:                r.write,
		finishNotBefore:      r.finishNotBefore,
		finishedEarly:        func() bool { return r.reachedDestination },
		finalize:             r.finalize,
		cleanup:              r.cleanup,
		completion:           r.complete,
	})

	if nativeResize {
		if placement != nil {
			_, r.nativeResizeAccepted = element.setConstrainedAnimationFrame(destination, *placement, origin, 1, &origin, 0)
		} else {
			r.nativeResizeAccepted = element.setAnimationFrame(destination, resizeOnly)
		}
	}
	c.startDriving()
}

// write applies one frame of the motion. It reports false only when an unplaced write fails.
func (r *winAnimFrameRun) write(frame Rect, progress float64) bool {
	st := r.element.state()
	st.motionApplied = true
	st.intermediateStep = progress < 1
	defer func() { st.intermediateStep = false }()
	if st.needsRecovery {
		actual := r.element.frame()
		if st.observedFrame != nil {
			actual = *st.observedFrame
		}
		if !winAnimValid(actual) || st.yieldRequested {
			return true
		}
		r.previousFrame = actual
		st.needsRecovery = false
		r.sizeFeedback.reset()
	}
	if r.nativeResize {
		return true
	}
	if r.placement == nil {
		return r.element.setAnimationFrame(frame, r.resizeOnly)
	}
	r.writePlaced(frame, progress)
	return true
}

// writePlaced applies one frame of a motion that has a placement, holding it to the
// placement's constraints and learning from the size the window takes.
func (r *winAnimFrameRun) writePlaced(frame Rect, progress float64) {
	c, element, st := r.core, r.element, r.element.state()
	// Intermediate AX frames use whole points. Once motion rounds to the same frame,
	// leave it alone until the next distinct sample. Final placement uses the exact
	// destination in the settlement.
	sampledFrame := winAnimRoundedFrame(frame)
	now := c.clock()
	endingAt := now
	if c.animation != nil {
		endingAt += c.animation.remainingDuration()
	}
	if st.observedFrame == nil && r.handoff.shouldSample(now, endingAt) {
		actual := element.frame()
		if st.yieldRequested {
			return
		}
		r.handoff.observe(actual, c.serverFrame(element), now)
	}
	if r.lastSampledFrame == nil || *r.lastSampledFrame != sampledFrame ||
		winAnimSizeOf(r.previousFrame) != winAnimSizeOf(sampledFrame) {
		p := *r.placement
		requested := sampledFrame
		planned := winAnimAnimationSize(winAnimSizeOf(sampledFrame), winAnimSizeOf(r.origin), r.hint)
		predicted := r.sizeFeedback.size(planned)
		if predicted != winAnimSizeOf(sampledFrame) {
			requested = p.frame(sampledFrame, predicted, r.origin, progress)
		}
		correction := r.profile.constraintCorrection(now - r.lastWriteTime)
		effective := requested
		if motion := r.resizePause.motion; motion != nil {
			effective, _ = motion.sample(requested, now)
		}
		previous := r.previousFrame
		if achieved, ok := element.setConstrainedAnimationFrame(effective, p, r.origin, progress, &previous, correction); ok {
			if r.profile == winAnimProfileStandard && !r.resizeOnly {
				c.observeResizePause(&r.resizePause, element, winAnimSizeOf(sampledFrame), achieved,
					r.previousFrame, r.lastWriteTime, r.destination, p, r.origin, now, endingAt)
			}
			r.previousFrame = achieved
			last := sampledFrame
			r.lastSampledFrame = &last
			r.lastWriteTime = now
			if st.yieldRequested {
				return
			}
			if st.sizeDeferred {
				r.sizeFeedback.reset()
			} else if achieved.Width < sampledFrame.Width-1 || achieved.Height < sampledFrame.Height-1 {
				actual := element.frame()
				if st.yieldRequested {
					return
				}
				r.sizeFeedback.observe(winAnimSizeOf(sampledFrame), actual, c.serverFrame(element), now)
			} else {
				r.sizeFeedback.observe(winAnimSizeOf(sampledFrame), achieved, &achieved, now)
			}
		}
	}
	if st.yieldRequested || st.needsRecovery {
		return
	}
	if st.observedFrame == nil && sampledFrame == r.destination {
		r.reachedDestination = winAnimNear(element.frame(), r.destination, 0.001) &&
			c.serverFrameNear(element, r.destination, 0.001)
	}
}

// finishNotBefore keeps the motion running until a held dimension has caught up.
func (r *winAnimFrameRun) finishNotBefore() float64 {
	if r.resizePause.motion != nil {
		return r.resizePause.motion.endsAt()
	}
	return math.Inf(-1)
}

// finalize makes the last writes of the motion at its destination frame.
func (r *winAnimFrameRun) finalize(frame Rect) {
	r.finalized = true
	if motion := r.resizePause.motion; motion != nil {
		if _, ok := r.core.writePausedPosition(r.element, motion.destination, r.previousFrame, true); !ok {
			return
		}
	}
	if r.nativeResize {
		r.finalizeNativeResize(frame)
	} else if r.placement != nil {
		r.finalizePlaced(frame)
	}
}

// finalizeNativeResize aligns the size the application settled on.
func (r *winAnimFrameRun) finalizeNativeResize(frame Rect) {
	if !r.nativeResizeAccepted {
		return
	}
	element, placement := r.element, r.placement
	actual := element.frame()
	if !winAnimValid(actual) {
		return
	}
	// Restore requests carry a previously achieved size. If the native resize app
	// rejected that growth, let the ordinary mover retry it.
	sharedEdgesUnset := placement == nil || placement.sharedEdges == nil
	if sharedEdgesUnset && (math.Abs(actual.Width-frame.Width) > 1 || math.Abs(actual.Height-frame.Height) > 1) {
		return
	}
	aligned := Rect{X: frame.X, Y: frame.Y, Width: actual.Width, Height: actual.Height}
	if r.resizeOnly {
		aligned.X, aligned.Y = actual.X, actual.Y
	}
	if placement != nil {
		aligned = placement.frame(frame, winAnimSizeOf(actual), r.origin, 1)
	}
	if aligned.X != actual.X || aligned.Y != actual.Y {
		if element.writeAnimationPosition(winAnimPoint{X: aligned.X, Y: aligned.Y}) != winAnimAXSuccess {
			return
		}
	}
	achieved := element.frame()
	if winAnimValid(achieved) && math.Abs(achieved.X-aligned.X) <= 1 && math.Abs(achieved.Y-aligned.Y) <= 1 &&
		math.Abs(achieved.Width-aligned.Width) <= 1 && math.Abs(achieved.Height-aligned.Height) <= 1 {
		r.finalFrame = &achieved
	}
}

// finalizePlaced writes the destination size of a placed motion. The settlement
// aligns the position and verifies the result.
func (r *winAnimFrameRun) finalizePlaced(frame Rect) {
	element := r.element
	if observed := element.state().observedFrame; observed != nil {
		actual := *observed
		if winAnimNear(actual, frame, 0.5) {
			r.finalResizeAccepted = true
		} else if winAnimSizeOf(actual) == winAnimSizeOf(frame) {
			r.finalResizeAccepted = true
		} else {
			result := element.writeAnimationSize(winAnimSizeOf(frame))
			// A timeout may already have applied the resize. The next settlement
			// tick verifies it before any retry.
			r.finalResizeAccepted = result == winAnimAXSuccess || result == winAnimAXCannotComplete
		}
		return
	}
	// Do not align a possibly stale size and immediately report success. The
	// settlement verifies the achieved frame on later ticks.
	actual := element.frame()
	r.finalResizeAccepted = (winAnimValid(actual) && winAnimSizeOf(actual) == winAnimSizeOf(frame)) ||
		element.writeAnimationSize(winAnimSizeOf(frame)) == winAnimAXSuccess
	if r.finalResizeAccepted {
		placed := element.frame()
		confirmed := r.core.serverFrame(element)
		r.handoff.observe(placed, confirmed, r.core.clock())
		if winAnimNear(placed, frame, 0.001) && confirmed != nil && winAnimNear(*confirmed, frame, 0.001) {
			verified := placed
			r.verifiedFinalFrame = &verified
		}
	}
}

// cleanup ends the motion. The accessibility policy stays while a settlement follows.
func (r *winAnimFrameRun) cleanup() {
	r.core.stopDriving()
	r.core.animation = nil
	r.core.window = nil
	if !r.finalized || !r.needsSettlement {
		r.restoreAccessibility()
	}
}

// complete hands a finished motion to the settlement, or reports its frame.
func (r *winAnimFrameRun) complete(requested Rect) {
	if r.needsSettlement {
		r.settle(requested)
		return
	}
	if r.placement == nil && !r.nativeResize {
		// Restore the normal AX timeout before settling native display adjustments.
		r.element.setFrame(requested, false, !r.resizeOnly)
		achieved := r.element.frame()
		sizeMatches := math.Abs(achieved.Width-requested.Width) <= 1 && math.Abs(achieved.Height-requested.Height) <= 1
		positionMatches := r.resizeOnly || (math.Abs(achieved.X-requested.X) <= 1 && math.Abs(achieved.Y-requested.Y) <= 1)
		if winAnimFiniteRect(achieved) && sizeMatches && positionMatches {
			r.finalFrame = &achieved
		}
	}
	frame := winAnimNullFrame
	if r.finalFrame != nil {
		frame = *r.finalFrame
	}
	r.completion(frame)
}

// settle starts the settlement of a placed motion whose final resize was accepted.
func (r *winAnimFrameRun) settle(requested Rect) {
	if !r.finalResizeAccepted {
		r.restoreAccessibility()
		r.completion(winAnimNullFrame)
		return
	}
	c, st := r.core, r.element.state()
	c.window = r.element
	now := c.clock()
	tolerance := 1.0
	probe := false
	if r.resizePause.motion != nil || st.observedFrame != nil {
		tolerance = 0.001
		probe = true
	}
	c.pendingSettlement = &winAnimPendingSettlement{
		destination: requested,
		origin:      r.origin,
		placement:   *r.placement,
		stability: newWinAnimSettlement(now, winAnimSettlementOptions{
			VerifiedFrame:            r.verifiedFinalFrame,
			AlignmentTolerance:       tolerance,
			Handoff:                  r.handoff.evidence(requested, now),
			ProbeConstrainedPosition: probe,
			InitialSizeRetry:         st.edgeProbeSent,
		}),
		cleanup:    r.restoreAccessibility,
		completion: r.completion,
	}
	c.startDriving()
}
