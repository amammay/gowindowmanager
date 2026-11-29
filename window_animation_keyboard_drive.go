package main

import (
	"math"
)

// The core's keyboard motion: each frame's write and the handoff to the settlement.

// advanceKeyboard ports the private DirectWindowAnimator.advanceKeyboard. It samples
// the keyboard motion at the visual time, writes the rounded frame when it changed, and
// finishes when the motion ends or the window reaches the destination.
func (c *winAnimDirect) advanceKeyboard(at, presentationTime float64) {
	session := c.keyboard
	window := c.window
	if session == nil || window == nil {
		return
	}
	window.state().motionApplied = true
	priorTime := winAnimMax(session.visualTime, session.motion.startedAt)
	delta := winAnimMax(0, at-session.lastTick)
	debt := winAnimMax(0, session.lastTick-priorTime)
	catchUp := 0.0
	if delta <= 0.025 {
		catchUp = winAnimMin(0.004, debt*0.25)
	}
	session.visualTime = priorTime + winAnimMin(1.0/30, delta+catchUp)
	session.lastTick = at

	sample := session.motion.sample(session.visualTime + winAnimMax(0, presentationTime-at))
	sampled := Rect{
		X:      math.Round(sample.Frame.X),
		Y:      math.Round(sample.Frame.Y),
		Width:  math.Round(sample.Frame.Width),
		Height: math.Round(sample.Frame.Height),
	}
	// Read the preceding frame before issuing another write, so the two window APIs
	// have time to acknowledge the same geometry.
	endingAt := session.motion.startedAt + winAnimKeyboardMotionDuration
	st := window.state()
	if st.observedFrame == nil && session.handoff.shouldSample(at, endingAt) {
		session.handoff.observe(window.frame(), c.serverFrame(window), at)
	}

	if session.lastSampledFrame == nil || *session.lastSampledFrame != sampled ||
		winAnimSizeOf(session.previousFrame) != winAnimSizeOf(sampled) {
		requested := sampled
		planned := winAnimAnimationSize(winAnimSizeOf(sampled), winAnimSizeOf(session.motion.origin), session.minimumHint)
		predicted := session.sizeFeedback.size(planned)
		if predicted != winAnimSizeOf(sampled) {
			requested = session.placement.frame(sampled, predicted, session.motion.origin, sample.Progress)
		}
		correction := winAnimMin(1, winAnimMax(0, at-session.lastWriteTime)*60)
		effective := requested
		var pausedVelocity *[4]*float64
		if motion := session.resizePause.motion; motion != nil {
			pausedFrame, velocity := motion.sample(requested, at)
			effective = pausedFrame
			pausedVelocity = &velocity
		}
		previous := session.previousFrame
		achieved, ok := window.setConstrainedAnimationFrame(effective, session.placement, session.motion.origin,
			sample.Progress, &previous, correction)
		if ok {
			values := [4]float64{achieved.X, achieved.Y, achieved.Width, achieved.Height}
			requestedValues := [4]float64{effective.X, effective.Y, effective.Width, effective.Height}
			var velocity [4]float64
			for index, value := range sample.Velocity {
				if math.Abs(values[index]-requestedValues[index]) <= 2 {
					if pausedVelocity != nil && pausedVelocity[index] != nil {
						value = *pausedVelocity[index]
					}
					velocity[index] = value
				}
			}
			c.observeResizePause(&session.resizePause, window, winAnimSizeOf(sampled), achieved,
				session.previousFrame, session.lastWriteTime, session.motion.destination, session.placement,
				session.motion.origin, at, endingAt)
			kept := session.recentWrites[:0]
			for _, w := range session.recentWrites {
				if !(at-w.time > 0.06) {
					kept = append(kept, w)
				}
			}
			session.recentWrites = append(kept, winAnimTimedWrite{time: at, values: values, velocity: velocity})
			session.previousFrame = achieved
			last := sampled
			session.lastSampledFrame = &last
			session.lastWriteTime = at
			if st.sizeDeferred {
				session.sizeFeedback.reset()
			} else if achieved.Width < sampled.Width-1 || achieved.Height < sampled.Height-1 {
				session.sizeFeedback.observe(winAnimSizeOf(sampled), window.frame(), c.serverFrame(window), at)
			} else {
				session.sizeFeedback.reset()
			}
		}
	}
	if !st.motionApplied {
		session.visualTime = priorTime
	}

	motionEndsAt := 0.0
	if session.resizePause.motion != nil {
		motionEndsAt = session.resizePause.motion.endsAt()
	}
	if at-session.motion.startedAt >= 0.6 ||
		(sample.Progress >= 1 && at >= motionEndsAt) ||
		(sampled == session.motion.destination && winAnimNear(window.frame(), sampled, 0.001) &&
			c.serverFrameNear(window, sampled, 0.001)) {
		c.finishKeyboard()
	}
}

// finishKeyboard ports the private DirectWindowAnimator.finishKeyboard. It writes the
// destination size and position once, then hands the motion to the settlement.
func (c *winAnimDirect) finishKeyboard() {
	session := c.keyboard
	window := c.window
	if session == nil || window == nil {
		return
	}
	c.keyboard = nil
	destination := session.motion.destination
	st := window.state()
	if observed := st.observedFrame; observed != nil {
		result := winAnimAXSuccess
		if winAnimSizeOf(*observed) != winAnimSizeOf(destination) {
			result = window.writeAnimationSize(winAnimSizeOf(destination))
		}
		if result != winAnimAXSuccess && result != winAnimAXCannotComplete {
			c.window = nil
			c.stopDriving()
			session.cleanup()
			session.completion(winAnimNullFrame)
			return
		}
		c.pendingSettlement = &winAnimPendingSettlement{
			destination: destination,
			origin:      session.motion.origin,
			placement:   session.placement,
			stability: newWinAnimSettlement(c.clock(), winAnimSettlementOptions{
				AlignmentTolerance:       0.001,
				ProbeConstrainedPosition: true,
				InitialSizeRetry:         st.edgeProbeSent,
			}),
			cleanup:    session.cleanup,
			completion: session.completion,
		}
		c.settlementIsKeyboard = true
		return
	}
	if motion := session.resizePause.motion; motion != nil {
		if _, ok := c.writePausedPosition(window, motion.destination, session.previousFrame, true); !ok {
			c.window = nil
			c.stopDriving()
			session.cleanup()
			session.completion(winAnimNullFrame)
			return
		}
	}
	actual := window.frame()
	sizeAlreadyMatches := winAnimValid(actual) && winAnimSizeOf(actual) == winAnimSizeOf(destination)
	if !sizeAlreadyMatches && window.writeAnimationSize(winAnimSizeOf(destination)) != winAnimAXSuccess {
		c.window = nil
		c.stopDriving()
		session.cleanup()
		session.completion(winAnimNullFrame)
		return
	}
	resized := window.frame()
	if winAnimValid(resized) && winAnimSizeOf(resized) == winAnimSizeOf(destination) &&
		(resized.X != destination.X || resized.Y != destination.Y) {
		if window.writeAnimationPosition(winAnimPoint{X: destination.X, Y: destination.Y}) != winAnimAXSuccess {
			c.window = nil
			c.stopDriving()
			session.cleanup()
			session.completion(winAnimNullFrame)
			return
		}
	}
	placed := window.frame()
	confirmed := c.serverFrame(window)
	now := c.clock()
	session.handoff.observe(placed, confirmed, now)
	verified := winAnimNear(placed, destination, 0.001) && confirmed != nil && winAnimNear(*confirmed, destination, 0.001)
	var verifiedFrame *Rect
	if verified {
		frame := placed
		verifiedFrame = &frame
	}
	c.pendingSettlement = &winAnimPendingSettlement{
		destination: destination,
		origin:      session.motion.origin,
		placement:   session.placement,
		stability: newWinAnimSettlement(now, winAnimSettlementOptions{
			VerifiedFrame:            verifiedFrame,
			AlignmentTolerance:       0.001,
			Handoff:                  session.handoff.evidence(destination, now),
			ProbeConstrainedPosition: session.resizePause.motion != nil,
		}),
		cleanup:    session.cleanup,
		completion: session.completion,
	}
	c.settlementIsKeyboard = true
}
