package winanim

import (
	"math"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

// The animate request and its routing to the keyboard motion, the released-snap wait
// or the frame animation.

// AnimateRequest holds the arguments of upstream DirectWindowAnimator.animate.
type AnimateRequest struct {
	// From is the starting frame. Nil reads the element's frame.
	From *geometry.Rect
	// To is the destination frame.
	To geometry.Rect
	// Duration is in seconds. Zero selects curveDuration.
	Duration float64
	// ResizeOnly animates the size and leaves the position alone.
	ResizeOnly bool
	// ReleasedSnap waits for WindowServer to settle, then animates from the frame it reports.
	ReleasedSnap bool
	// ReleasedSnapFallback places the window immediately when a released snap cannot animate.
	// Nil completes with a null frame.
	ReleasedSnapFallback func() geometry.Rect
	// Placement places the window at the end of the motion. Nil moves it directly.
	Placement *Placement
	// Profile is the standard or keyboard profile.
	Profile Profile
	// Offset is added to every frame. Nil is zero.
	Offset func() Point
	// Curve maps progress to eased progress. Nil is curveValue.
	Curve func(progress float64) float64
	// Completion receives the placed frame, or a null frame when the window was not
	// placed. It is not called when the animation is cancelled or replaced.
	Completion func(geometry.Rect)
	// Cancelled is called when the motion is cancelled. Nil means no callback.
	Cancelled func()
}

// pendingRelease is the released-snap wait, upstream's pendingRelease.
type pendingRelease struct {
	destination geometry.Rect
	stability   *releasedSnapStability
	start       func(origin geometry.Rect)
	fallback    func()
}

// animate ports DirectWindowAnimator.animate. It replaces the active motion of any
// window, starting from the frame it has now, and it makes the requested window the
// active one.
func (c *direct) animate(element element, req AnimateRequest) {
	completion := req.Completion
	if completion == nil {
		completion = func(geometry.Rect) {}
	}
	duration := req.Duration
	if duration == 0 {
		duration = curveDuration
	}
	offset := req.Offset
	if offset == nil {
		offset = func() Point { return Point{} }
	}
	curve := req.Curve
	if curve == nil {
		curve = curveValue
	}

	c.generation++
	generation := c.generation
	c.intent = generation
	st := element.state()
	policy := newWritePolicy()
	st.policy = &policy
	st.resizeResponse = newResizeResponse()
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

	if req.Profile == ProfileKeyboard && !req.ReleasedSnap && !req.ResizeOnly && !c.isNativeResize(element) {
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
			frame := nullFrame
			if req.ReleasedSnapFallback != nil {
				frame = req.ReleasedSnapFallback()
			}
			completion(frame)
		}
		c.waitForRelease(element, req.To, func(origin geometry.Rect) {
			if c.intent != generation {
				return
			}
			// Native display adjustments can replay old geometry during direct
			// motion. Let the caller place a cross-display snap normally.
			if c.crossesDisplays != nil && c.crossesDisplays(origin, req.To) {
				fallback()
				return
			}
			c.startAnimation(element, motionStart{
				from: &origin, destination: req.To, duration: duration, resizeOnly: req.ResizeOnly,
				placement: req.Placement, profile: req.Profile, offset: offset, curve: curve, completion: completion,
			})
		}, fallback)
		return
	}
	c.startAnimation(element, motionStart{
		from: req.From, destination: req.To, duration: duration, resizeOnly: req.ResizeOnly,
		placement: req.Placement, profile: req.Profile, offset: offset, curve: curve, completion: completion,
	})
}

// advanceRelease is the released-snap step of advance: once the window is stable it
// starts the motion from the frame it reports, or places it immediately.
func (c *direct) advanceRelease(at float64) {
	pending := c.activity.pendingRelease
	ax := c.activity.window.frame()
	server := c.serverFrame(c.activity.window)
	decision := pending.stability.observe(ax, server, at)
	if decision == releasedSnapWaiting {
		return
	}
	c.clearPendingRelease()
	if decision == releasedSnapReady {
		pending.start(ax)
	} else {
		pending.fallback()
	}
}
