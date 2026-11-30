package winanim

import (
	"math"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

// The core's keyboard motion: starting a session and retargeting the active one.

// timedWrite is one recent keyboard write, with its velocity.
type timedWrite struct {
	time     float64
	values   [4]float64
	velocity [4]float64
}

// keyboardSession is one keyboard motion, upstream's keyboardSession.
type keyboardSession struct {
	minimumHint      *Size
	motion           keyboardMotion
	placement        Placement
	completion       func(geometry.Rect)
	cleanup          func()
	previousFrame    geometry.Rect
	lastSampledFrame *geometry.Rect
	lastWriteTime    float64
	visualTime       float64
	lastTick         float64
	sizeFeedback     sizeFeedback
	resizePause      resizePause
	handoff          Handoff
	recentWrites     []timedWrite
}

// newKeyboardSession ports keyboardSession.init.
func newKeyboardSession(origin, destination geometry.Rect, placement Placement, at float64,
	cleanup func(), completion func(geometry.Rect)) *keyboardSession {
	return &keyboardSession{
		motion:        newKeyboardMotion(origin, destination, [4]float64{}, at, [4]float64{2, 2, 2, 2}),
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
func (c *direct) animateKeyboard(element element, destination geometry.Rect, placement *Placement,
	generation uint64, completion func(geometry.Rect)) {
	if !c.enabled() || !c.environmentIsSafe() || element.isFullScreen() || !Valid(destination) {
		completion(nullFrame)
		return
	}
	p := Placement{}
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
		if pending.destination == destination && placementEqual(pending.placement, p) {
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
	if server := c.serverFrame(element); server != nil && Valid(*server) {
		origin = *server
	}
	if !Valid(origin) {
		if restoreAccessibility != nil {
			restoreAccessibility()
		}
		c.activity.window = nil
		c.stopDriving()
		completion(nullFrame)
		return
	}
	cleanup := restoreAccessibility
	if cleanup == nil {
		cleanup = element.beginAnimatedAdjustment()
	}
	c.activity.keyboard = newKeyboardSession(origin, destination, p, now, cleanup, completion)
	c.activity.keyboard.minimumHint = c.minimumHint(element)
	c.activity.window = element
	c.lastEnvironmentCheck = now
	if rebindDriver {
		c.startDriving()
	}
}

// retargetKeyboard turns the running keyboard motion toward a new destination, keeping
// the velocity that the recent writes confirm.
func (c *direct) retargetKeyboard(element element, destination geometry.Rect, p Placement,
	now float64, completion func(geometry.Rect)) {
	session := c.activity.keyboard
	session.completion = completion
	if session.motion.destination == destination && placementEqual(session.placement, p) {
		return
	}
	ax := element.frame()
	var visible *geometry.Rect
	if server := c.serverFrame(element); server != nil && Valid(*server) {
		visible = server
	}
	// Continue after the latest acknowledged write. Replaying a delayed compositor
	// frame would move the window back along the old path.
	actual := ax
	if !Valid(ax) && visible != nil {
		actual = *visible
	}
	if !Valid(actual) {
		c.cancel()
		completion(nullFrame)
		return
	}
	observed := [4]float64{actual.X, actual.Y, actual.Width, actual.Height}
	corroborating := actual
	if visible != nil {
		corroborating = *visible
	}
	accessible := [4]float64{corroborating.X, corroborating.Y, corroborating.Width, corroborating.Height}
	velocity := retargetVelocity(session.recentWrites, now, observed, accessible)
	driftLimits := driftLimits(p, velocity, actual)
	screenChanged := session.placement.screenFrame != p.screenFrame
	session.motion = newKeyboardMotion(actual, destination, velocity, now, driftLimits)
	session.minimumHint = c.minimumHint(element)
	session.placement = p
	session.previousFrame = actual
	session.lastSampledFrame = nil
	session.lastWriteTime = now
	session.sizeFeedback.reset()
	session.resizePause = resizePause{}
	session.recentWrites = session.recentWrites[:0]
	session.handoff = Handoff{}
	if screenChanged {
		c.startDriving()
	}
}

// writeMemory is how long, in seconds, a keyboard write counts as recent.
const writeMemory = 0.06

// retargetVelocity is the velocity a retargeted motion starts with, per value
// of the frame. WindowServer may still show an earlier successful AX write, so recent
// geometry is matched before treating that delay as an external change: a value keeps
// the velocity of the latest recent write near observed, when accessible is also near
// some recent write.
func retargetVelocity(writes []timedWrite, now float64, observed, accessible [4]float64) [4]float64 {
	var recent []timedWrite
	for _, w := range writes {
		if now-w.time <= writeMemory {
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

// driftLimits is how far each value may drift past its target: 2 points, and
// no further than the screen allows in the direction of travel when the placement
// keeps the window on screen.
func driftLimits(p Placement, velocity [4]float64, actual geometry.Rect) [4]float64 {
	limits := [4]float64{2, 2, 2, 2}
	if !p.constrainToScreen {
		return limits
	}
	bounds := inset(p.screenFrame, p.gap, p.gap)
	limit := func(room float64) float64 { return swiftMin(2, swiftMax(0, room)) }
	if velocity[0] > 0 {
		limits[0] = limit(bounds.EndX() - actual.EndX())
	} else {
		limits[0] = limit(actual.X - bounds.X)
	}
	if velocity[1] > 0 {
		limits[1] = limit(bounds.EndY() - actual.EndY())
	} else {
		limits[1] = limit(actual.Y - bounds.Y)
	}
	if velocity[2] > 0 {
		limits[2] = limit(bounds.EndX() - actual.EndX())
	}
	if velocity[3] > 0 {
		limits[3] = limit(bounds.EndY() - actual.EndY())
	}
	return limits
}
