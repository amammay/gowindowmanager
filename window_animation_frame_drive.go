package main

import (
	"math"
)

// The core's frame animation: each frame's write, the final placement and the handoff
// to the settlement. The timing model it runs on is in window_animation_frame.go.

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
	nativeResizeAccepted := false
	restoreAccessibility := element.beginAnimatedAdjustment()
	var finalFrame *Rect
	previousFrame := origin
	var lastSampledFrame *Rect
	sizeFeedback := winAnimSizeFeedback{}
	resizePause := winAnimResizePause{}
	handoff := winAnimHandoff{}
	startedAt := c.clock()
	lastWriteTime := c.clock()
	reachedDestination := false
	var verifiedFinalFrame *Rect
	hint := c.minimumHint(element)
	finalized := false
	needsSettlement := placement != nil && !nativeResize
	finalResizeAccepted := false
	st := element.state()
	c.lastEnvironmentCheck = c.clock()
	c.window = element

	frameCurve := curve
	if c.smoothResize && winAnimSizeOf(origin) != winAnimSizeOf(destination) {
		frameCurve = winAnimResizeValue
	}
	maximumDuration := winAnimMax(0.6, duration*2.5)
	frameInterval := func() float64 { return 1.0 / 30 }
	cfg := winAnimFrameAnimationConfig{
		offset:               offset,
		curve:                frameCurve,
		maximumFrameInterval: frameInterval,
		maximumDuration:      &maximumDuration,
		didApplyFrame:        func() bool { return st.motionApplied },
		catchesUp:            true,
	}
	cfg.write = func(frame Rect, progress float64) bool {
		st.motionApplied = true
		st.intermediateStep = progress < 1
		defer func() { st.intermediateStep = false }()
		if st.needsRecovery {
			actual := element.frame()
			if st.observedFrame != nil {
				actual = *st.observedFrame
			}
			if !winAnimValid(actual) || st.yieldRequested {
				return true
			}
			previousFrame = actual
			st.needsRecovery = false
			sizeFeedback.reset()
		}
		if nativeResize {
			return true
		}
		if placement == nil {
			return element.setAnimationFrame(frame, resizeOnly)
		}
		p := *placement
		// Intermediate AX frames use whole points. Once motion rounds to the same frame,
		// leave it alone until the next distinct sample. Final placement uses the exact
		// destination in the settlement.
		sampledFrame := Rect{
			X:      math.Round(frame.X),
			Y:      math.Round(frame.Y),
			Width:  math.Round(frame.Width),
			Height: math.Round(frame.Height),
		}
		now := c.clock()
		endingAt := now
		if c.animation != nil {
			endingAt += c.animation.remainingDuration()
		}
		if st.observedFrame == nil && handoff.shouldSample(now, endingAt) {
			actual := element.frame()
			if st.yieldRequested {
				return true
			}
			handoff.observe(actual, c.serverFrame(element), now)
		}
		if lastSampledFrame == nil || *lastSampledFrame != sampledFrame ||
			winAnimSizeOf(previousFrame) != winAnimSizeOf(sampledFrame) {
			requested := sampledFrame
			planned := winAnimAnimationSize(winAnimSizeOf(sampledFrame), winAnimSizeOf(origin), hint)
			predicted := sizeFeedback.size(planned)
			if predicted != winAnimSizeOf(sampledFrame) {
				requested = p.frame(sampledFrame, predicted, origin, progress)
			}
			correction := profile.constraintCorrection(now - lastWriteTime)
			effective := requested
			if motion := resizePause.motion; motion != nil {
				effective, _ = motion.sample(requested, now)
			}
			previous := previousFrame
			if achieved, ok := element.setConstrainedAnimationFrame(effective, p, origin, progress, &previous, correction); ok {
				if profile == winAnimProfileStandard && !resizeOnly {
					c.observeResizePause(&resizePause, element, winAnimSizeOf(sampledFrame), achieved,
						previousFrame, lastWriteTime, destination, p, origin, now, endingAt)
				}
				previousFrame = achieved
				last := sampledFrame
				lastSampledFrame = &last
				lastWriteTime = now
				if st.yieldRequested {
					return true
				}
				if st.sizeDeferred {
					sizeFeedback.reset()
				} else if achieved.Width < sampledFrame.Width-1 || achieved.Height < sampledFrame.Height-1 {
					actual := element.frame()
					if st.yieldRequested {
						return true
					}
					sizeFeedback.observe(winAnimSizeOf(sampledFrame), actual, c.serverFrame(element), now)
				} else {
					sizeFeedback.observe(winAnimSizeOf(sampledFrame), achieved, &achieved, now)
				}
			}
		}
		if st.yieldRequested || st.needsRecovery {
			return true
		}
		if st.observedFrame == nil && sampledFrame == destination {
			reachedDestination = winAnimNear(element.frame(), destination, 0.001) &&
				c.serverFrameNear(element, destination, 0.001)
		}
		return true
	}
	cfg.finishNotBefore = func() float64 {
		if resizePause.motion != nil {
			return resizePause.motion.endsAt()
		}
		return math.Inf(-1)
	}
	cfg.finishedEarly = func() bool { return reachedDestination }
	cfg.finalize = func(frame Rect) {
		finalized = true
		if motion := resizePause.motion; motion != nil {
			if _, ok := c.writePausedPosition(element, motion.destination, previousFrame, true); !ok {
				return
			}
		}
		if nativeResize {
			if !nativeResizeAccepted {
				return
			}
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
			if resizeOnly {
				aligned.X, aligned.Y = actual.X, actual.Y
			}
			if placement != nil {
				aligned = placement.frame(frame, winAnimSizeOf(actual), origin, 1)
			}
			if aligned.X != actual.X || aligned.Y != actual.Y {
				if element.writeAnimationPosition(winAnimPoint{X: aligned.X, Y: aligned.Y}) != winAnimAXSuccess {
					return
				}
			}
			achieved := element.frame()
			if winAnimValid(achieved) && math.Abs(achieved.X-aligned.X) <= 1 && math.Abs(achieved.Y-aligned.Y) <= 1 &&
				math.Abs(achieved.Width-aligned.Width) <= 1 && math.Abs(achieved.Height-aligned.Height) <= 1 {
				finalFrame = &achieved
			}
		} else if placement != nil {
			if observed := st.observedFrame; observed != nil {
				actual := *observed
				if winAnimNear(actual, frame, 0.5) {
					finalResizeAccepted = true
				} else if winAnimSizeOf(actual) == winAnimSizeOf(frame) {
					finalResizeAccepted = true
				} else {
					result := element.writeAnimationSize(winAnimSizeOf(frame))
					// A timeout may already have applied the resize. The next settlement
					// tick verifies it before any retry.
					finalResizeAccepted = result == winAnimAXSuccess || result == winAnimAXCannotComplete
				}
				return
			}
			// Do not align a possibly stale size and immediately report success. The
			// settlement verifies the achieved frame on later ticks.
			actual := element.frame()
			finalResizeAccepted = (winAnimValid(actual) && winAnimSizeOf(actual) == winAnimSizeOf(frame)) ||
				element.writeAnimationSize(winAnimSizeOf(frame)) == winAnimAXSuccess
			if finalResizeAccepted {
				placed := element.frame()
				confirmed := c.serverFrame(element)
				handoff.observe(placed, confirmed, c.clock())
				if winAnimNear(placed, frame, 0.001) && confirmed != nil && winAnimNear(*confirmed, frame, 0.001) {
					verified := placed
					verifiedFinalFrame = &verified
				}
			}
		}
	}
	cfg.cleanup = func() {
		c.stopDriving()
		c.animation = nil
		c.window = nil
		if !finalized || !needsSettlement {
			restoreAccessibility()
		}
	}
	cfg.completion = func(requested Rect) {
		if needsSettlement {
			if !finalResizeAccepted {
				restoreAccessibility()
				completion(winAnimNullFrame)
				return
			}
			c.window = element
			now := c.clock()
			tolerance := 1.0
			probe := false
			if resizePause.motion != nil || st.observedFrame != nil {
				tolerance = 0.001
				probe = true
			}
			c.pendingSettlement = &winAnimPendingSettlement{
				destination: requested,
				origin:      origin,
				placement:   *placement,
				stability: newWinAnimSettlement(now, winAnimSettlementOptions{
					VerifiedFrame:            verifiedFinalFrame,
					AlignmentTolerance:       tolerance,
					Handoff:                  handoff.evidence(requested, now),
					ProbeConstrainedPosition: probe,
					InitialSizeRetry:         st.edgeProbeSent,
				}),
				cleanup:    restoreAccessibility,
				completion: completion,
			}
			c.startDriving()
			return
		}
		if placement == nil && !nativeResize {
			// Restore the normal AX timeout before settling native display adjustments.
			element.setFrame(requested, false, !resizeOnly)
			achieved := element.frame()
			sizeMatches := math.Abs(achieved.Width-requested.Width) <= 1 && math.Abs(achieved.Height-requested.Height) <= 1
			positionMatches := resizeOnly || (math.Abs(achieved.X-requested.X) <= 1 && math.Abs(achieved.Y-requested.Y) <= 1)
			if winAnimFiniteRect(achieved) && sizeMatches && positionMatches {
				finalFrame = &achieved
			}
		}
		frame := winAnimNullFrame
		if finalFrame != nil {
			frame = *finalFrame
		}
		completion(frame)
	}
	c.animation = newWinAnimFrameAnimation(origin, destination, startedAt, duration, cfg)

	if nativeResize {
		if placement != nil {
			_, nativeResizeAccepted = element.setConstrainedAnimationFrame(destination, *placement, origin, 1, &origin, 0)
		} else {
			nativeResizeAccepted = element.setAnimationFrame(destination, resizeOnly)
		}
	}
	c.startDriving()
}
