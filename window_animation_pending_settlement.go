package main

// The settlement the core holds after a motion. The decisions are in
// window_animation_settlement.go.

// winAnimPendingSettlement is the settlement after a motion, upstream's PendingSettlement.
type winAnimPendingSettlement struct {
	// fromKeyboard keeps the current driver and accessibility adjustment when
	// another keyboard request retargets this settlement.
	fromKeyboard bool
	destination  Rect
	origin       Rect
	placement    winAnimPlacement
	stability    *winAnimSettlement
	cleanup      func()
	completion   func(Rect)
}

// advanceSettlement is the settlement step of advance: it reads the window and carries
// out the settlement's next decision.
func (c *winAnimDirect) advanceSettlement() {
	pending, window := c.activity.pendingSettlement, c.activity.window
	actual := window.frame()
	server := c.serverFrame(window)
	decision := pending.stability.observe(actual, server, pending.destination, pending.placement,
		pending.origin, c.clock())
	switch decision.kind {
	case winAnimSettlementWaiting:
	case winAnimSettlementRetrySize:
		if window.writeAnimationSize(winAnimSizeOf(pending.destination)) != winAnimAXSuccess {
			c.completeSettlement(winAnimNullFrame)
		}
	case winAnimSettlementRetrySizeAt:
		// Retry the size at this small offset only. Aligning the achieved size here
		// would bypass the settlement trajectory.
		if window.writeAnimationPosition(decision.position) != winAnimAXSuccess ||
			window.writeAnimationSize(winAnimSizeOf(pending.destination)) != winAnimAXSuccess {
			c.completeSettlement(winAnimNullFrame)
		}
	case winAnimSettlementAlign:
		if window.writeAnimationPosition(winAnimPoint{X: decision.frame.X, Y: decision.frame.Y}) != winAnimAXSuccess {
			c.completeSettlement(winAnimNullFrame)
		}
	case winAnimSettlementComplete:
		c.completeSettlement(decision.frame)
	case winAnimSettlementFailed:
		c.completeSettlement(winAnimNullFrame)
	}
}
