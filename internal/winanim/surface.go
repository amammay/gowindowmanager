package winanim

import (
	"math"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

// The values the DirectWindowAnimator core exchanges with its injected window element
// and frame-loop driver. The core is in direct.go.

// NullFrame stands in for CGRect.null. Use Valid to test a frame.
var NullFrame = geometry.Rect{X: math.Inf(1), Y: math.Inf(1)}

// AXResult is the result of an Accessibility write, with the raw AXError values.
type AXResult int32

const (
	AXSuccess        AXResult = 0
	AXFailure        AXResult = -25200
	AXCannotComplete AXResult = -25204
)

// ReadCache holds readbacks reused within one advance. A write clears the reads
// it affects. A nil field is not read. Upstream WindowAnimationReadCache.
type ReadCache struct {
	position *Point
	size     *Size
	server   *geometry.Rect
}

// invalidate ports WindowAnimationReadCache.invalidate.
func (c *ReadCache) invalidate() {
	c.position, c.size, c.server = nil, nil, nil
}

// WindowState is the per-window animation state that upstream keeps as stored
// properties of WindowAnimationElement. The core reads and writes it, and so do the
// element's native writes, so each element embeds one. Use newWindowState.
type WindowState struct {
	reads              *ReadCache
	policy             *WritePolicy
	sizeInterval       float64
	lastSizeWrite      float64
	sizeDeferred       bool
	needsPositionStep  bool
	verificationTime   *float64
	intermediateStep   bool
	yieldRequested     bool
	needsRecovery      bool
	observedFrame      *geometry.Rect
	observedAt         float64
	expectedOrigin     *Point
	needsFreshGeometry bool
	resizeNotified     bool
	destination        *geometry.Rect
	edgeProbeSent      bool
	resizeResponse     ResizeResponse
	motionApplied      bool
}

// newWindowState returns upstream's initial values for the stored properties.
func newWindowState() WindowState {
	return WindowState{
		lastSizeWrite:  math.Inf(-1),
		observedAt:     math.Inf(-1),
		resizeResponse: newResizeResponse(),
		motionApplied:  true,
	}
}

// Element is the window the core drives. It mirrors the members of
// WindowAnimationElement that DirectWindowAnimator uses. Frame reads are AX reads.
// The writes and the constrained write are native, and their pure policy (the size
// deferral, the observed-frame path and the probes) stays with the element.
type Element interface {
	// windowID is the CGWindowID, or 0 when none is vended. The core does not read it.
	windowID() uint32
	// pid is the owning process, false when unknown. Upstream's pid_t?.
	pid() (int32, bool)
	// bundleIdentifier is the bundle identifier, false when unknown. Upstream's String?.
	bundleIdentifier() (string, bool)
	// isFullScreen reports the full-screen state. Unknown is false.
	isFullScreen() bool
	// minimumSize is the minimum size hint read before the animation, false when none.
	minimumSize() (Size, bool)
	// frame is the AX frame, or a non-finite Rect when it cannot be read.
	frame() geometry.Rect
	// size is the AX size, false when it cannot be read.
	size() (Size, bool)
	// state is the element's animation state. It must return the same storage each time.
	state() *WindowState
	// animationAllowsSizeRead reports whether a size read fits this frame's budget.
	animationAllowsSizeRead(reservingMotion bool) bool
	// writeAnimationPosition and writeAnimationSize clear the element's reads they affect.
	writeAnimationPosition(position Point) AXResult
	writeAnimationSize(size Size) AXResult
	// setFrame is AccessibilityElement.setFrame: size first if adjustSizeFirst, position
	// if adjustPosition, then size again.
	setFrame(frame geometry.Rect, adjustSizeFirst, adjustPosition bool)
	// setAnimationFrame writes one frame without readback: size, then position unless
	// resizeOnly. It reports whether both writes succeeded.
	setAnimationFrame(frame geometry.Rect, resizeOnly bool) bool
	// setConstrainedAnimationFrame is WindowAnimationElement.setConstrainedAnimationFrame.
	// It returns the frame the window achieved, and false when the write did not take.
	setConstrainedAnimationFrame(frame geometry.Rect, placement Placement, origin geometry.Rect, progress float64,
		previousFrame *geometry.Rect, maximumCorrection float64) (geometry.Rect, bool)
	// beginAnimatedAdjustment keeps the application's Enhanced UI policy for the whole
	// animation, and returns the function that restores it.
	beginAnimatedAdjustment() func()
}

// Driver runs the frame loop, which upstream's startDriving and stopDriving set up
// with a display link or a timer. start is called when a motion begins, with the
// destination of the active motion (NullFrame when there is none), and returns
// the display's maximum frame rate, or 0 when it is unknown. The core then drives at
// that rate, capped at 120 and 60 by default. stop ends the loop. The runtime also
// wires the screen-change notification to finish and the left mouse-down to mouseDown,
// and calls drive from its timer.
type Driver interface {
	start(destination geometry.Rect) int
	stop()
}

// RoundedFrame is frame in whole points, as intermediate AX writes use.
func RoundedFrame(frame geometry.Rect) geometry.Rect {
	return geometry.Rect{
		X:      math.Round(frame.X),
		Y:      math.Round(frame.Y),
		Width:  math.Round(frame.Width),
		Height: math.Round(frame.Height),
	}
}
