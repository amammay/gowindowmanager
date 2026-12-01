package winanim

import (
	"github.com/amammay/gowindowmanager/internal/geometry"
)

// The settlement the core holds after a motion. The decisions are in
// settlement.go.

// pendingSettlement is the settlement after a motion, upstream's pendingSettlement.
type pendingSettlement struct {
	// fromKeyboard keeps the current driver and accessibility adjustment when
	// another keyboard request retargets this settlement.
	fromKeyboard bool
	destination  geometry.Rect
	origin       geometry.Rect
	placement    Placement
	stability    *settlement
	cleanup      func()
	completion   func(geometry.Rect)
}

// advanceSettlement is the settlement step of advance: it reads the window and carries
// out the settlement's next decision.
func (c *direct) advanceSettlement() {
	pending, window := c.activity.pendingSettlement, c.activity.window
	actual := window.frame()
	server := c.serverFrame(window)
	decision := pending.stability.observe(actual, server, pending.destination, pending.placement,
		pending.origin, c.clock())
	switch decision.kind {
	case settlementWaiting:
	case settlementRetrySize:
		if window.writeAnimationSize(sizeOf(pending.destination)) != AXSuccess {
			c.completeSettlement(nullFrame)
		}
	case settlementRetrySizeAt:
		// Retry the size at this small offset only. Aligning the achieved size here
		// would bypass the settlement trajectory.
		if window.writeAnimationPosition(decision.position) != AXSuccess ||
			window.writeAnimationSize(sizeOf(pending.destination)) != AXSuccess {
			c.completeSettlement(nullFrame)
		}
	case settlementAlign:
		if window.writeAnimationPosition(Point{X: decision.frame.X, Y: decision.frame.Y}) != AXSuccess {
			c.completeSettlement(nullFrame)
		}
	case settlementComplete:
		c.completeSettlement(decision.frame)
	case settlementFailed:
		c.completeSettlement(nullFrame)
	}
}
