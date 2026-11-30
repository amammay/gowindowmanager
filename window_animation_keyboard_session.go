package main

import "math"

// The core's keyboard motion: starting a session and retargeting the active one.

// winAnimTimedWrite is one recent keyboard write, with its velocity.
type winAnimTimedWrite struct {
	time     float64
	values   [4]float64
	velocity [4]float64
}

// winAnimKeyboardSession is one keyboard motion, upstream's KeyboardSession.
type winAnimKeyboardSession struct {
	minimumHint      *winAnimSize
	motion           winAnimKeyboardMotion
	placement        winAnimPlacement
	completion       func(Rect)
	cleanup          func()
	previousFrame    Rect
	lastSampledFrame *Rect
	lastWriteTime    float64
	visualTime       float64
	lastTick         float64
	sizeFeedback     winAnimSizeFeedback
	resizePause      winAnimResizePause
	handoff          winAnimHandoff
	recentWrites     []winAnimTimedWrite
}

// newWinAnimKeyboardSession ports KeyboardSession.init.
func newWinAnimKeyboardSession(origin, destination Rect, placement winAnimPlacement, at float64,
	cleanup func(), completion func(Rect)) *winAnimKeyboardSession {
	return &winAnimKeyboardSession{
		motion:        newWinAnimKeyboardMotion(origin, destination, [4]float64{}, at, [4]float64{2, 2, 2, 2}),
		placement:     placement,
		cleanup:       cleanup,
		completion:    completion,
		previousFrame: origin,
		lastWriteTime: at,
		visualTime:    at,
		lastTick:      at,
	}
}

// animateKeyboard ports the private DirectWindowAnimator.animateKeyboard. A keyboard
// request on the active window retargets its session, and a request during the keyboard
// settlement keeps it when the destination and placement are unchanged.
func (c *winAnimDirect) animateKeyboard(element winAnimElement, destination Rect, placement *winAnimPlacement,
	generation uint64, completion func(Rect)) {
	if !c.enabled() || !c.environmentIsSafe() || element.isFullScreen() || !winAnimValid(destination) {
		completion(winAnimNullFrame)
		return
	}
	p := winAnimPlacement{}
	if placement != nil {
		p = *placement
	}
	now := c.clock()

	if c.isWindow(element) && c.activity.keyboard != nil {
		c.retargetKeyboard(element, destination, p, now, completion)
		return
	}

	var restoreAccessibility func()
	rebindDriver := true
	if pending := c.activity.pendingSettlement; c.isWindow(element) && pending != nil && pending.fromKeyboard {
		if pending.destination == destination && winAnimPlacementEqual(pending.placement, p) {
			pending.completion = completion
			return
		}
		restoreAccessibility = pending.cleanup
		rebindDriver = pending.placement.screenFrame != p.screenFrame
		c.takeSettlement()
	} else if c.isWindow(element) {
		c.cancel()
	} else {
		c.finish()
	}
	// Finishing the previous window can synchronously submit a newer request.
	if c.intent != generation {
		if restoreAccessibility != nil {
			restoreAccessibility()
		}
		return
	}
	ax := element.frame()
	origin := ax
	if server := c.serverFrame(element); server != nil && winAnimValid(*server) {
		origin = *server
	}
	if !winAnimValid(origin) {
		if restoreAccessibility != nil {
			restoreAccessibility()
		}
		c.activity.window = nil
		c.stopDriving()
		completion(winAnimNullFrame)
		return
	}
	cleanup := restoreAccessibility
	if cleanup == nil {
		cleanup = element.beginAnimatedAdjustment()
	}
	c.activity.keyboard = newWinAnimKeyboardSession(origin, destination, p, now, cleanup, completion)
	c.activity.keyboard.minimumHint = c.minimumHint(element)
	c.activity.window = element
	c.lastEnvironmentCheck = now
	if rebindDriver {
		c.startDriving()
	}
}

// retargetKeyboard turns the running keyboard motion toward a new destination, keeping
// the velocity that the recent writes confirm.
func (c *winAnimDirect) retargetKeyboard(element winAnimElement, destination Rect, p winAnimPlacement,
	now float64, completion func(Rect)) {
	session := c.activity.keyboard
	session.completion = completion
	if session.motion.destination == destination && winAnimPlacementEqual(session.placement, p) {
		return
	}
	ax := element.frame()
	var visible *Rect
	if server := c.serverFrame(element); server != nil && winAnimValid(*server) {
		visible = server
	}
	// Continue after the latest acknowledged write. Replaying a delayed compositor
	// frame would move the window back along the old path.
	actual := ax
	if !winAnimValid(ax) && visible != nil {
		actual = *visible
	}
	if !winAnimValid(actual) {
		c.cancel()
		completion(winAnimNullFrame)
		return
	}
	observed := [4]float64{actual.X, actual.Y, actual.Width, actual.Height}
	corroborating := actual
	if visible != nil {
		corroborating = *visible
	}
	accessible := [4]float64{corroborating.X, corroborating.Y, corroborating.Width, corroborating.Height}
	velocity := winAnimRetargetVelocity(session.recentWrites, now, observed, accessible)
	driftLimits := winAnimDriftLimits(p, velocity, actual)
	screenChanged := session.placement.screenFrame != p.screenFrame
	session.motion = newWinAnimKeyboardMotion(actual, destination, velocity, now, driftLimits)
	session.minimumHint = c.minimumHint(element)
	session.placement = p
	session.previousFrame = actual
	session.lastSampledFrame = nil
	session.lastWriteTime = now
	session.sizeFeedback.reset()
	session.resizePause = winAnimResizePause{}
	session.recentWrites = session.recentWrites[:0]
	session.handoff = winAnimHandoff{}
	if screenChanged {
		c.startDriving()
	}
}

// winAnimWriteMemory is how long, in seconds, a keyboard write counts as recent.
const winAnimWriteMemory = 0.06

// winAnimRetargetVelocity is the velocity a retargeted motion starts with, per value
// of the frame. WindowServer may still show an earlier successful AX write, so recent
// geometry is matched before treating that delay as an external change: a value keeps
// the velocity of the latest recent write near observed, when accessible is also near
// some recent write.
func winAnimRetargetVelocity(writes []winAnimTimedWrite, now float64, observed, accessible [4]float64) [4]float64 {
	var recent []winAnimTimedWrite
	for _, w := range writes {
		if now-w.time <= winAnimWriteMemory {
			recent = append(recent, w)
		}
	}
	var velocity [4]float64
	for index := range velocity {
		matchesAccessible := false
		for _, w := range recent {
			if math.Abs(w.values[index]-accessible[index]) <= 2 {
				matchesAccessible = true
				break
			}
		}
		if !matchesAccessible {
			continue
		}
		for i := len(recent) - 1; i >= 0; i-- {
			if math.Abs(recent[i].values[index]-observed[index]) <= 2 {
				velocity[index] = recent[i].velocity[index]
				break
			}
		}
	}
	return velocity
}

// winAnimDriftLimits is how far each value may drift past its target: 2 points, and
// no further than the screen allows in the direction of travel when the placement
// keeps the window on screen.
func winAnimDriftLimits(p winAnimPlacement, velocity [4]float64, actual Rect) [4]float64 {
	limits := [4]float64{2, 2, 2, 2}
	if !p.constrainToScreen {
		return limits
	}
	bounds := winAnimInset(p.screenFrame, p.gap, p.gap)
	limit := func(room float64) float64 { return winAnimMin(2, winAnimMax(0, room)) }
	if velocity[0] > 0 {
		limits[0] = limit(bounds.maxX() - actual.maxX())
	} else {
		limits[0] = limit(actual.X - bounds.X)
	}
	if velocity[1] > 0 {
		limits[1] = limit(bounds.maxY() - actual.maxY())
	} else {
		limits[1] = limit(actual.Y - bounds.Y)
	}
	if velocity[2] > 0 {
		limits[2] = limit(bounds.maxX() - actual.maxX())
	}
	if velocity[3] > 0 {
		limits[3] = limit(bounds.maxY() - actual.maxY())
	}
	return limits
}
