package main

// winAnimActivity holds the window and the phase that currently owns it. At
// request/tick boundaries, at most one phase payload is non-nil:
//
//	Phase                  Next phase
//	Released-snap wait     Frame motion, or idle after fallback
//	Keyboard motion       Settlement, or idle after a failed final write
//	Frame motion          Settlement, or idle after placement/failure
//	Settlement            Idle, or keyboard motion on a keyboard retarget
//
// Retargeting can reuse a keyboard motion or its settlement. Resize pauses live
// inside motion payloads and are not separate phases. There is no independent
// phase tag to synchronize with the payloads.
//
// Handoffs can temporarily have no payload: keyboard finalization keeps the
// window bound while it writes, while frame cleanup unbinds before completion
// installs a settlement. Cleanup must detach state before invoking callbacks,
// since completion can synchronously submit a newer request (guarded by intent).
type winAnimActivity struct {
	window            winAnimElement
	keyboard          *winAnimKeyboardSession
	animation         *winAnimFrameAnimation
	pendingRelease    *winAnimPendingRelease
	pendingSettlement *winAnimPendingSettlement
}

func (a *winAnimActivity) active() bool {
	return a.keyboard != nil || a.animation != nil || a.pendingRelease != nil || a.pendingSettlement != nil
}

// destination is shared by logical-frame lookup and the frame driver. It keeps
// their existing priority while handoffs replace the owning phase.
func (a *winAnimActivity) destination() (Rect, bool) {
	switch {
	case a.pendingRelease != nil:
		return a.pendingRelease.destination, true
	case a.pendingSettlement != nil:
		return a.pendingSettlement.destination, true
	case a.keyboard != nil:
		return a.keyboard.motion.destination, true
	case a.animation != nil:
		return a.animation.destination, true
	default:
		return Rect{}, false
	}
}

// waitForRelease binds the window until both geometry sources settle. No animated
// accessibility adjustment starts while the release remains pending.
func (c *winAnimDirect) waitForRelease(element winAnimElement, destination Rect, start func(Rect), fallback func()) {
	c.activity.window = element
	c.lastEnvironmentCheck = c.clock()
	c.activity.pendingRelease = &winAnimPendingRelease{
		destination: destination,
		stability:   newWinAnimReleasedSnapStability(c.clock()),
		start:       start,
		fallback:    fallback,
	}
	c.startDriving()
	c.advance(c.clock(), nil)
}

// clearPendingRelease detaches the wait before its start or fallback callback.
func (c *winAnimDirect) clearPendingRelease() {
	c.activity.pendingRelease = nil
	c.activity.window = nil
	c.stopDriving()
}

// takeKeyboard transfers a session to its finalizer. The window and driver stay
// bound until settlement takes over or abandonKeyboard releases them.
func (c *winAnimDirect) takeKeyboard() (*winAnimKeyboardSession, winAnimElement) {
	session, window := c.activity.keyboard, c.activity.window
	if session == nil || window == nil {
		return nil, nil
	}
	c.activity.keyboard = nil
	return session, window
}

// cancelKeyboard releases an active keyboard motion without invoking completion.
func (c *winAnimDirect) cancelKeyboard() {
	if session := c.activity.keyboard; session != nil {
		c.activity.keyboard = nil
		c.activity.window = nil
		c.stopDriving()
		session.cleanup()
	}
}

// abandonKeyboard releases a finalizing keyboard motion whose last write failed.
func (c *winAnimDirect) abandonKeyboard(session *winAnimKeyboardSession) {
	c.activity.window = nil
	c.stopDriving()
	session.cleanup()
	session.completion(winAnimNullFrame)
}

// clearFrameAnimation runs from the frame animation's cleanup, before completion
// can hand its accessibility adjustment over to settlement.
func (c *winAnimDirect) clearFrameAnimation() {
	c.stopDriving()
	c.activity.animation = nil
	c.activity.window = nil
}

// beginSettlement transfers the motion's cleanup and completion to settlement.
// Keyboard motion keeps its driver; frame cleanup stopped it, so that path rebinds.
func (c *winAnimDirect) beginSettlement(window winAnimElement, pending *winAnimPendingSettlement) {
	c.activity.window = window
	c.activity.pendingSettlement = pending
	if !pending.fromKeyboard {
		c.startDriving()
	}
}

// takeSettlement transfers ownership of cleanup to a retarget or finalizer. It
// deliberately retains the window and driver so a keyboard retarget can reuse them.
func (c *winAnimDirect) takeSettlement() *winAnimPendingSettlement {
	pending := c.activity.pendingSettlement
	c.activity.pendingSettlement = nil
	return pending
}

// clearSettlement releases state and driver before restoring accessibility. It
// never calls completion, so cancellation cannot report a successful placement.
func (c *winAnimDirect) clearSettlement() {
	pending := c.takeSettlement()
	c.activity.window = nil
	c.stopDriving()
	if pending != nil {
		pending.cleanup()
	}
}

// completeSettlement detaches and cleans up before invoking the completion,
// which may synchronously start another motion.
func (c *winAnimDirect) completeSettlement(frame Rect) {
	pending := c.activity.pendingSettlement
	if pending == nil {
		return
	}
	c.clearSettlement()
	pending.completion(frame)
}
