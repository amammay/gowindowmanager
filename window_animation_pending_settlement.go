package main

// The settlement the core holds after a motion. The decisions are in
// window_animation_settlement.go.

// winAnimPendingSettlement is the settlement after a motion, upstream's PendingSettlement.
type winAnimPendingSettlement struct {
	destination Rect
	origin      Rect
	placement   winAnimPlacement
	stability   *winAnimSettlement
	cleanup     func()
	completion  func(Rect)
}

// clearSettlement ports the private DirectWindowAnimator.clearSettlement. It runs the
// cleanup of the settlement, and never its completion.
func (c *winAnimDirect) clearSettlement() {
	pending := c.pendingSettlement
	c.pendingSettlement = nil
	c.settlementIsKeyboard = false
	c.window = nil
	c.stopDriving()
	if pending != nil {
		pending.cleanup()
	}
}

// completeSettlement ports the private DirectWindowAnimator.completeSettlement. It
// clears the settlement, then runs its completion with frame.
func (c *winAnimDirect) completeSettlement(frame Rect) {
	pending := c.pendingSettlement
	if pending == nil {
		return
	}
	c.clearSettlement()
	pending.completion(frame)
}
