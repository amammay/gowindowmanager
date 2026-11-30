package winanim

import (
	"math"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

// The core's keyboard motion: each frame's write and the handoff to the settlement.

// advanceKeyboard ports the private DirectWindowAnimator.advanceKeyboard. It samples
// the keyboard motion at the visual time, writes the rounded frame when it changed, and
// finishes when the motion ends or the window reaches the destination.
func (c *Direct) advanceKeyboard(at, presentationTime float64) {
	session := c.activity.keyboard
	window := c.activity.window
	if session == nil || window == nil {
		return
	}
	window.state().motionApplied = true
	priorTime := swiftMax(session.visualTime, session.motion.startedAt)
	delta := swiftMax(0, at-session.lastTick)
	debt := swiftMax(0, session.lastTick-priorTime)
	catchUp := 0.0
	if delta <= 0.025 {
		catchUp = swiftMin(0.004, debt*0.25)
	}
	session.visualTime = priorTime + swiftMin(1.0/30, delta+catchUp)
	session.lastTick = at

	sample := session.motion.sample(session.visualTime + swiftMax(0, presentationTime-at))
	sampled := RoundedFrame(sample.Frame)
	// Read the preceding frame before issuing another write, so the two window APIs
	// have time to acknowledge the same geometry.
	endingAt := session.motion.startedAt + KeyboardMotionDuration
	st := window.state()
	if st.observedFrame == nil && session.handoff.shouldSample(at, endingAt) {
		session.handoff.observe(window.frame(), c.serverFrame(window), at)
	}

	if session.lastSampledFrame == nil || *session.lastSampledFrame != sampled ||
		SizeOf(session.previousFrame) != SizeOf(sampled) {
		requested := sampled
		planned := AnimationSize(SizeOf(sampled), SizeOf(session.motion.origin), session.minimumHint)
		predicted := session.sizeFeedback.size(planned)
		if predicted != SizeOf(sampled) {
			requested = session.placement.frame(sampled, predicted, session.motion.origin, sample.Progress)
		}
		correction := swiftMin(1, swiftMax(0, at-session.lastWriteTime)*60)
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
			c.observeResizePause(&session.resizePause, window, SizeOf(sampled), achieved,
				session.previousFrame, session.lastWriteTime, session.motion.destination, session.placement,
				session.motion.origin, at, endingAt)
			kept := session.recentWrites[:0]
			for _, w := range session.recentWrites {
				if !(at-w.time > WriteMemory) {
					kept = append(kept, w)
				}
			}
			session.recentWrites = append(kept, TimedWrite{time: at, values: values, velocity: velocity})
			session.previousFrame = achieved
			last := sampled
			session.lastSampledFrame = &last
			session.lastWriteTime = at
			if st.sizeDeferred {
				session.sizeFeedback.reset()
			} else if achieved.Width < sampled.Width-1 || achieved.Height < sampled.Height-1 {
				session.sizeFeedback.observe(SizeOf(sampled), window.frame(), c.serverFrame(window), at)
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
		(sampled == session.motion.destination && Near(window.frame(), sampled, 0.001) &&
			c.serverFrameNear(window, sampled, 0.001)) {
		c.finishKeyboard()
	}
}

// finishKeyboard ports the private DirectWindowAnimator.finishKeyboard. It writes the
// destination size and position once, then hands the motion to the settlement.
func (c *Direct) finishKeyboard() {
	session, window := c.takeKeyboard()
	if session == nil || window == nil {
		return
	}
	destination := session.motion.destination
	if observed := window.state().observedFrame; observed != nil {
		c.finishKeyboardObserved(session, window, *observed)
		return
	}
	if motion := session.resizePause.motion; motion != nil {
		if _, ok := c.writePausedPosition(window, motion.destination, session.previousFrame, true); !ok {
			c.abandonKeyboard(session)
			return
		}
	}
	actual := window.frame()
	sizeAlreadyMatches := Valid(actual) && SizeOf(actual) == SizeOf(destination)
	if !sizeAlreadyMatches && window.writeAnimationSize(SizeOf(destination)) != AXSuccess {
		c.abandonKeyboard(session)
		return
	}
	resized := window.frame()
	if Valid(resized) && SizeOf(resized) == SizeOf(destination) &&
		(resized.X != destination.X || resized.Y != destination.Y) {
		if window.writeAnimationPosition(Point{X: destination.X, Y: destination.Y}) != AXSuccess {
			c.abandonKeyboard(session)
			return
		}
	}
	placed := window.frame()
	confirmed := c.serverFrame(window)
	now := c.clock()
	session.handoff.observe(placed, confirmed, now)
	verified := Near(placed, destination, 0.001) && confirmed != nil && Near(*confirmed, destination, 0.001)
	var verifiedFrame *geometry.Rect
	if verified {
		frame := placed
		verifiedFrame = &frame
	}
	c.settleKeyboard(session, now, SettlementOptions{
		VerifiedFrame:            verifiedFrame,
		AlignmentTolerance:       0.001,
		Handoff:                  session.handoff.evidence(destination, now),
		ProbeConstrainedPosition: session.resizePause.motion != nil,
	})
}

// finishKeyboardObserved finishes a keyboard motion whose window has an observed frame:
// it writes a differing size and leaves the rest to the settlement's later readbacks.
func (c *Direct) finishKeyboardObserved(session *KeyboardSession, window Element, observed geometry.Rect) {
	destination := session.motion.destination
	result := AXSuccess
	if SizeOf(observed) != SizeOf(destination) {
		result = window.writeAnimationSize(SizeOf(destination))
	}
	if result != AXSuccess && result != AXCannotComplete {
		c.abandonKeyboard(session)
		return
	}
	c.settleKeyboard(session, c.clock(), SettlementOptions{
		AlignmentTolerance:       0.001,
		ProbeConstrainedPosition: true,
		InitialSizeRetry:         window.state().edgeProbeSent,
	})
}

// settleKeyboard hands a finished keyboard motion to the settlement.
func (c *Direct) settleKeyboard(session *KeyboardSession, now float64, options SettlementOptions) {
	c.beginSettlement(c.activity.window, &PendingSettlement{
		fromKeyboard: true,
		destination:  session.motion.destination,
		origin:       session.motion.origin,
		placement:    session.placement,
		stability:    newSettlement(now, options),
		cleanup:      session.cleanup,
		completion:   session.completion,
	})
}
