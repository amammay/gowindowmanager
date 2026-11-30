package winanim

import (
	"math"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

// The core's frame animation: each frame's write, the final placement and the handoff
// to the settlement. The timing model it runs on is in frame.go.

// FrameRun is one frame animation of the core: the arguments of upstream
// DirectWindowAnimator.startAnimation and the locals its closures share.
type FrameRun struct {
	core        *Direct
	element     Element
	origin      geometry.Rect
	destination geometry.Rect
	resizeOnly  bool
	placement   *Placement
	profile     Profile
	completion  func(geometry.Rect)

	// nativeResize leaves the resize to the application: one write, then alignment.
	nativeResize         bool
	nativeResizeAccepted bool
	needsSettlement      bool
	restoreAccessibility func()
	hint                 *Size

	previousFrame    geometry.Rect
	lastSampledFrame *geometry.Rect
	lastWriteTime    float64
	sizeFeedback     SizeFeedback
	resizePause      ResizePause
	handoff          Handoff

	reachedDestination  bool
	finalized           bool
	finalResizeAccepted bool
	verifiedFinalFrame  *geometry.Rect
	finalFrame          *geometry.Rect
}

// startAnimation ports the private DirectWindowAnimator.startAnimation. It starts the
// frame animation, which writes each frame through the element, and then the settlement
// when the motion has a placement.
func (c *Direct) startAnimation(element Element, from *geometry.Rect, destination geometry.Rect, duration float64,
	resizeOnly bool, placement *Placement, profile Profile, offset func() Point,
	curve func(float64) float64, completion func(geometry.Rect)) {
	origin := element.frame()
	if from != nil {
		origin = *from
	}
	if !c.enabled() || !c.environmentIsSafe() || element.isFullScreen() ||
		!Valid(origin) || !Valid(destination) || origin == destination {
		completion(NullFrame)
		return
	}
	// Certain apps (such as IINA) apply their aspect ratio asynchronously. Resize once,
	// then align the settled size at completion without triggering another size change.
	nativeResize := SizeOf(origin) != SizeOf(destination) && c.isNativeResize(element)
	restoreAccessibility := element.beginAnimatedAdjustment()
	startedAt := c.clock()
	r := &FrameRun{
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
	c.activity.window = element

	frameCurve := curve
	if c.smoothResize && SizeOf(origin) != SizeOf(destination) {
		frameCurve = ResizeValue
	}
	maximumDuration := swiftMax(0.6, duration*2.5)
	c.activity.animation = newFrameAnimation(origin, destination, startedAt, duration, FrameAnimationConfig{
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
func (r *FrameRun) write(frame geometry.Rect, progress float64) bool {
	st := r.element.state()
	st.motionApplied = true
	st.intermediateStep = progress < 1
	defer func() { st.intermediateStep = false }()
	if st.needsRecovery {
		actual := r.element.frame()
		if st.observedFrame != nil {
			actual = *st.observedFrame
		}
		if !Valid(actual) || st.yieldRequested {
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
func (r *FrameRun) writePlaced(frame geometry.Rect, progress float64) {
	c, element, st := r.core, r.element, r.element.state()
	// Intermediate AX frames use whole points. Once motion rounds to the same frame,
	// leave it alone until the next distinct sample. Final placement uses the exact
	// destination in the settlement.
	sampledFrame := RoundedFrame(frame)
	now := c.clock()
	endingAt := now
	if c.activity.animation != nil {
		endingAt += c.activity.animation.remainingDuration()
	}
	if st.observedFrame == nil && r.handoff.shouldSample(now, endingAt) {
		actual := element.frame()
		if st.yieldRequested {
			return
		}
		r.handoff.observe(actual, c.serverFrame(element), now)
	}
	if r.lastSampledFrame == nil || *r.lastSampledFrame != sampledFrame ||
		SizeOf(r.previousFrame) != SizeOf(sampledFrame) {
		p := *r.placement
		requested := sampledFrame
		planned := AnimationSize(SizeOf(sampledFrame), SizeOf(r.origin), r.hint)
		predicted := r.sizeFeedback.size(planned)
		if predicted != SizeOf(sampledFrame) {
			requested = p.frame(sampledFrame, predicted, r.origin, progress)
		}
		correction := r.profile.constraintCorrection(now - r.lastWriteTime)
		effective := requested
		if motion := r.resizePause.motion; motion != nil {
			effective, _ = motion.sample(requested, now)
		}
		previous := r.previousFrame
		if achieved, ok := element.setConstrainedAnimationFrame(effective, p, r.origin, progress, &previous, correction); ok {
			if r.profile == ProfileStandard && !r.resizeOnly {
				c.observeResizePause(&r.resizePause, element, SizeOf(sampledFrame), achieved,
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
				r.sizeFeedback.observe(SizeOf(sampledFrame), actual, c.serverFrame(element), now)
			} else {
				r.sizeFeedback.observe(SizeOf(sampledFrame), achieved, &achieved, now)
			}
		}
	}
	if st.yieldRequested || st.needsRecovery {
		return
	}
	if st.observedFrame == nil && sampledFrame == r.destination {
		r.reachedDestination = Near(element.frame(), r.destination, 0.001) &&
			c.serverFrameNear(element, r.destination, 0.001)
	}
}

// finishNotBefore keeps the motion running until a held dimension has caught up.
func (r *FrameRun) finishNotBefore() float64 {
	if r.resizePause.motion != nil {
		return r.resizePause.motion.endsAt()
	}
	return math.Inf(-1)
}

// finalize makes the last writes of the motion at its destination frame.
func (r *FrameRun) finalize(frame geometry.Rect) {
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
func (r *FrameRun) finalizeNativeResize(frame geometry.Rect) {
	if !r.nativeResizeAccepted {
		return
	}
	element, placement := r.element, r.placement
	actual := element.frame()
	if !Valid(actual) {
		return
	}
	// Restore requests carry a previously achieved size. If the native resize app
	// rejected that growth, let the ordinary mover retry it.
	sharedEdgesUnset := placement == nil || placement.sharedEdges == nil
	if sharedEdgesUnset && (math.Abs(actual.Width-frame.Width) > 1 || math.Abs(actual.Height-frame.Height) > 1) {
		return
	}
	aligned := geometry.Rect{X: frame.X, Y: frame.Y, Width: actual.Width, Height: actual.Height}
	if r.resizeOnly {
		aligned.X, aligned.Y = actual.X, actual.Y
	}
	if placement != nil {
		aligned = placement.frame(frame, SizeOf(actual), r.origin, 1)
	}
	if aligned.X != actual.X || aligned.Y != actual.Y {
		if element.writeAnimationPosition(Point{X: aligned.X, Y: aligned.Y}) != AXSuccess {
			return
		}
	}
	achieved := element.frame()
	if Valid(achieved) && math.Abs(achieved.X-aligned.X) <= 1 && math.Abs(achieved.Y-aligned.Y) <= 1 &&
		math.Abs(achieved.Width-aligned.Width) <= 1 && math.Abs(achieved.Height-aligned.Height) <= 1 {
		r.finalFrame = &achieved
	}
}

// finalizePlaced writes the destination size of a placed motion. The settlement
// aligns the position and verifies the result.
func (r *FrameRun) finalizePlaced(frame geometry.Rect) {
	element := r.element
	if observed := element.state().observedFrame; observed != nil {
		actual := *observed
		if Near(actual, frame, 0.5) {
			r.finalResizeAccepted = true
		} else if SizeOf(actual) == SizeOf(frame) {
			r.finalResizeAccepted = true
		} else {
			result := element.writeAnimationSize(SizeOf(frame))
			// A timeout may already have applied the resize. The next settlement
			// tick verifies it before any retry.
			r.finalResizeAccepted = result == AXSuccess || result == AXCannotComplete
		}
		return
	}
	// Do not align a possibly stale size and immediately report success. The
	// settlement verifies the achieved frame on later ticks.
	actual := element.frame()
	r.finalResizeAccepted = (Valid(actual) && SizeOf(actual) == SizeOf(frame)) ||
		element.writeAnimationSize(SizeOf(frame)) == AXSuccess
	if r.finalResizeAccepted {
		placed := element.frame()
		confirmed := r.core.serverFrame(element)
		r.handoff.observe(placed, confirmed, r.core.clock())
		if Near(placed, frame, 0.001) && confirmed != nil && Near(*confirmed, frame, 0.001) {
			verified := placed
			r.verifiedFinalFrame = &verified
		}
	}
}

// cleanup ends the motion. The accessibility policy stays while a settlement follows.
func (r *FrameRun) cleanup() {
	r.core.clearFrameAnimation()
	if !r.finalized || !r.needsSettlement {
		r.restoreAccessibility()
	}
}

// complete hands a finished motion to the settlement, or reports its frame.
func (r *FrameRun) complete(requested geometry.Rect) {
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
		if FiniteRect(achieved) && sizeMatches && positionMatches {
			r.finalFrame = &achieved
		}
	}
	frame := NullFrame
	if r.finalFrame != nil {
		frame = *r.finalFrame
	}
	r.completion(frame)
}

// settle starts the settlement of a placed motion whose final resize was accepted.
func (r *FrameRun) settle(requested geometry.Rect) {
	if !r.finalResizeAccepted {
		r.restoreAccessibility()
		r.completion(NullFrame)
		return
	}
	c, st := r.core, r.element.state()
	now := c.clock()
	tolerance := 1.0
	probe := false
	if r.resizePause.motion != nil || st.observedFrame != nil {
		tolerance = 0.001
		probe = true
	}
	c.beginSettlement(r.element, &PendingSettlement{
		destination: requested,
		origin:      r.origin,
		placement:   *r.placement,
		stability: newSettlement(now, SettlementOptions{
			VerifiedFrame:            r.verifiedFinalFrame,
			AlignmentTolerance:       tolerance,
			Handoff:                  r.handoff.evidence(requested, now),
			ProbeConstrainedPosition: probe,
			InitialSizeRetry:         st.edgeProbeSent,
		}),
		cleanup:    r.restoreAccessibility,
		completion: r.completion,
	})
}
