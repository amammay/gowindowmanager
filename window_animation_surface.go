package main

import "math"

// The values the DirectWindowAnimator core exchanges with its injected window element
// and frame-loop driver. The core is in window_animation_direct.go.

// winAnimNullFrame stands in for CGRect.null. Use winAnimValid to test a frame.
var winAnimNullFrame = Rect{X: math.Inf(1), Y: math.Inf(1)}

// winAnimAXResult is the result of an Accessibility write, with the raw AXError values.
type winAnimAXResult int32

const (
	winAnimAXSuccess        winAnimAXResult = 0
	winAnimAXFailure        winAnimAXResult = -25200
	winAnimAXCannotComplete winAnimAXResult = -25204
)

// winAnimReadCache holds readbacks reused within one advance. A write clears the reads
// it affects. A nil field is not read. Upstream WindowAnimationReadCache.
type winAnimReadCache struct {
	position *winAnimPoint
	size     *winAnimSize
	server   *Rect
}

// invalidate ports WindowAnimationReadCache.invalidate.
func (c *winAnimReadCache) invalidate() {
	c.position, c.size, c.server = nil, nil, nil
}

// winAnimWindowState is the per-window animation state that upstream keeps as stored
// properties of WindowAnimationElement. The core reads and writes it, and so do the
// element's native writes, so each element embeds one. Use newWinAnimWindowState.
type winAnimWindowState struct {
	reads              *winAnimReadCache
	policy             *winAnimWritePolicy
	sizeInterval       float64
	lastSizeWrite      float64
	sizeDeferred       bool
	needsPositionStep  bool
	verificationTime   *float64
	intermediateStep   bool
	yieldRequested     bool
	needsRecovery      bool
	observedFrame      *Rect
	observedAt         float64
	expectedOrigin     *winAnimPoint
	needsFreshGeometry bool
	resizeNotified     bool
	destination        *Rect
	edgeProbeSent      bool
	resizeResponse     winAnimResizeResponse
	motionApplied      bool
}

// newWinAnimWindowState returns upstream's initial values for the stored properties.
func newWinAnimWindowState() winAnimWindowState {
	return winAnimWindowState{
		lastSizeWrite:  math.Inf(-1),
		observedAt:     math.Inf(-1),
		resizeResponse: newWinAnimResizeResponse(),
		motionApplied:  true,
	}
}

// winAnimElement is the window the core drives. It mirrors the members of
// WindowAnimationElement that DirectWindowAnimator uses. Frame reads are AX reads.
// The writes and the constrained write are native, and their pure policy (the size
// deferral, the observed-frame path and the probes) stays with the element.
type winAnimElement interface {
	// windowID is the CGWindowID, or 0 when none is vended. The core does not read it.
	windowID() uint32
	// pid is the owning process, false when unknown. Upstream's pid_t?.
	pid() (int32, bool)
	// bundleIdentifier is the bundle identifier, false when unknown. Upstream's String?.
	bundleIdentifier() (string, bool)
	// isFullScreen reports the full-screen state. Unknown is false.
	isFullScreen() bool
	// minimumSize is the minimum size hint read before the animation, false when none.
	minimumSize() (winAnimSize, bool)
	// frame is the AX frame, or a non-finite Rect when it cannot be read.
	frame() Rect
	// size is the AX size, false when it cannot be read.
	size() (winAnimSize, bool)
	// state is the element's animation state. It must return the same storage each time.
	state() *winAnimWindowState
	// animationAllowsSizeRead reports whether a size read fits this frame's budget.
	animationAllowsSizeRead(reservingMotion bool) bool
	// writeAnimationPosition and writeAnimationSize clear the element's reads they affect.
	writeAnimationPosition(position winAnimPoint) winAnimAXResult
	writeAnimationSize(size winAnimSize) winAnimAXResult
	// setFrame is AccessibilityElement.setFrame: size first if adjustSizeFirst, position
	// if adjustPosition, then size again.
	setFrame(frame Rect, adjustSizeFirst, adjustPosition bool)
	// setAnimationFrame writes one frame without readback: size, then position unless
	// resizeOnly. It reports whether both writes succeeded.
	setAnimationFrame(frame Rect, resizeOnly bool) bool
	// setConstrainedAnimationFrame is WindowAnimationElement.setConstrainedAnimationFrame.
	// It returns the frame the window achieved, and false when the write did not take.
	setConstrainedAnimationFrame(frame Rect, placement winAnimPlacement, origin Rect, progress float64,
		previousFrame *Rect, maximumCorrection float64) (Rect, bool)
	// beginAnimatedAdjustment keeps the application's Enhanced UI policy for the whole
	// animation, and returns the function that restores it.
	beginAnimatedAdjustment() func()
}

// winAnimDriver runs the frame loop, which upstream's startDriving and stopDriving set up
// with a display link or a timer. start is called when a motion begins, with the
// destination of the active motion (winAnimNullFrame when there is none), and returns
// the display's maximum frame rate, or 0 when it is unknown. The core then drives at
// that rate, capped at 120 and 60 by default. stop ends the loop. The runtime also
// wires the screen-change notification to finish and the left mouse-down to mouseDown,
// and calls drive from its timer.
type winAnimDriver interface {
	start(destination Rect) int
	stop()
}

// winAnimRoundedFrame is frame in whole points, as intermediate AX writes use.
func winAnimRoundedFrame(frame Rect) Rect {
	return Rect{
		X:      math.Round(frame.X),
		Y:      math.Round(frame.Y),
		Width:  math.Round(frame.Width),
		Height: math.Round(frame.Height),
	}
}
