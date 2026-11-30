package winanim

import (
	"math"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

// The core's side of the resize pause, for both motions: noting refused sizes and
// writing the position of a held dimension.

// observeResizePause ports the private DirectWindowAnimator.observeResizePause. It notes
// a size the application refused to shrink, while the motion is running, and holds that
// dimension once the refusal repeats.
func (c *Direct) observeResizePause(pause *ResizePause, window Element, requested Size,
	achieved, previous geometry.Rect, previousTime float64, destination geometry.Rect, placement Placement, origin geometry.Rect,
	now, endingAt float64) {
	st := window.state()
	if st.observedFrame != nil || st.sizeDeferred {
		return
	}
	if !(achieved.Width > requested.Width+1 || achieved.Height > requested.Height+1) {
		*pause = ResizePause{}
		return
	}
	if motion := pause.motion; motion != nil {
		widthHeld := motion.width == nil || (math.Abs(achieved.Width-*motion.width) <= 1 && requested.Width < *motion.width-1)
		heightHeld := motion.height == nil || (math.Abs(achieved.Height-*motion.height) <= 1 && requested.Height < *motion.height-1)
		if widthHeld && heightHeld {
			// The size read already confirms held axes. Do not add another AX or
			// WindowServer round trip while the other axis keeps resizing.
			widthStillFree := motion.width == nil && achieved.Width > requested.Width+1
			heightStillFree := motion.height == nil && achieved.Height > requested.Height+1
			if !widthStillFree && !heightStillFree {
				return
			}
		}
	}
	elapsed := swiftMax(1.0/120, now-previousTime)
	velocity := Point{
		X: (achieved.X - previous.X) / elapsed,
		Y: (achieved.Y - previous.Y) / elapsed,
	}
	actual := window.frame()
	if st.yieldRequested {
		return
	}
	server := c.serverFrame(window)
	pause.observe(requested, actual, server, destination, placement, origin, velocity, c.clock(), endingAt)
}

// writePausedPosition ports the private DirectWindowAnimator.writePausedPosition. It
// writes the origin of a held motion, rounded unless exact, and reports the frame it
// wrote, or false when the write failed.
func (c *Direct) writePausedPosition(window Element, frame geometry.Rect, previous geometry.Rect, exact bool) (geometry.Rect, bool) {
	if !exact {
		frame.X = math.Round(frame.X)
		frame.Y = math.Round(frame.Y)
	}
	if frame.X == previous.X && frame.Y == previous.Y {
		return frame, true
	}
	if window.writeAnimationPosition(Point{X: frame.X, Y: frame.Y}) != AXSuccess {
		return frame, false
	}
	return frame, true
}
