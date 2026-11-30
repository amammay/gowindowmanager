package winanim

import (
	"math"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

// Port of upstream Rectangle/WindowAnimation/WindowFrameAnimation.swift. Coordinates:
// AX space (top-left origin, y grows downward). Times are seconds.
//
// The upstream class holds AX and Accessibility callbacks. Here they are plain
// function fields, so the timing and frame sequence are testable without a window.

// FrameAnimationConfig holds the optional behavior of a FrameAnimation.
// A nil field takes upstream's default: no offset, WindowAnimationCurve.value,
// a frame that always applies, no early finish, and finishing at any time.
type FrameAnimationConfig struct {
	// offset is added to every frame and to the final frame. Default: zero.
	offset func() Point
	// curve maps progress in [0, 1] to eased progress. Default: CurveValue.
	curve func(progress float64) float64
	// maximumFrameInterval, when set, bounds how far one tick may advance elapsed time.
	maximumFrameInterval func() float64
	// maximumDuration, when set, finishes the animation once this much time has passed.
	maximumDuration *float64
	// didApplyFrame reports whether the last write took effect. When false, elapsed
	// time is rolled back so the frame is retried. Default: always true.
	didApplyFrame func() bool
	// independentSizeProgress advances the size on wall-clock time, not elapsed time.
	independentSizeProgress bool
	// catchesUp lets a short gap between ticks recover a small amount of debt.
	catchesUp bool
	// write applies one frame and reports whether the window accepted it.
	write func(frame geometry.Rect, eased float64) bool
	// finishNotBefore, when set, delays finishing until the given time. Default: never delayed.
	finishNotBefore func() float64
	// finishedEarly reports that the window finished on its own. Default: false.
	finishedEarly func() bool
	// finalize receives the final frame before cleanup. Optional.
	finalize func(final geometry.Rect)
	// cleanup runs once, when the animation finishes or is cancelled.
	cleanup func()
	// completion receives the final frame after cleanup. Optional.
	completion func(final geometry.Rect)
}

// FrameAnimation ports WindowFrameAnimation. It advances by elapsed time and
// skips missed frames. It writes the destination exactly once, through finalize, and
// never on cancellation.
type FrameAnimation struct {
	destination  geometry.Rect
	origin       geometry.Rect
	startTime    float64
	duration     float64
	cfg          FrameAnimationConfig
	previousTime float64
	elapsed      float64
	isFinished   bool
}

// newFrameAnimation ports WindowFrameAnimation.init. The animation moves from
// origin to destination over duration seconds starting at startTime.
func newFrameAnimation(from, to geometry.Rect, startTime, duration float64, cfg FrameAnimationConfig) *FrameAnimation {
	if cfg.offset == nil {
		cfg.offset = func() Point { return Point{} }
	}
	if cfg.curve == nil {
		cfg.curve = CurveValue
	}
	if cfg.didApplyFrame == nil {
		cfg.didApplyFrame = func() bool { return true }
	}
	if cfg.finishNotBefore == nil {
		cfg.finishNotBefore = func() float64 { return math.Inf(-1) }
	}
	if cfg.finishedEarly == nil {
		cfg.finishedEarly = func() bool { return false }
	}
	return &FrameAnimation{
		origin:       from,
		destination:  to,
		startTime:    startTime,
		duration:     duration,
		cfg:          cfg,
		previousTime: startTime,
	}
}

// remainingDuration ports WindowFrameAnimation.remainingDuration.
func (a *FrameAnimation) remainingDuration() float64 {
	return swiftMax(0, a.duration-a.elapsed)
}

// tick ports WindowFrameAnimation.tick(at:). It advances the animation to time and
// writes one frame, or finishes the animation when its time is up.
func (a *FrameAnimation) tick(at float64) {
	if a.isFinished {
		return
	}
	if a.cfg.maximumDuration != nil && at-a.startTime >= *a.cfg.maximumDuration {
		a.finish()
		return
	}
	previousElapsed := a.elapsed
	if a.cfg.maximumFrameInterval != nil {
		// Slow Accessibility replies must not turn the next frame into a catch-up jump
		// when a caller opts into bounded playback steps.
		delta := swiftMax(0, at-a.previousTime)
		debt := swiftMax(0, a.previousTime-a.startTime-a.elapsed)
		catchUp := 0.0
		if a.cfg.catchesUp && delta <= 0.025 {
			catchUp = swiftMin(0.004, debt*0.25)
		}
		a.elapsed += swiftMin(delta+catchUp, swiftMax(0, a.cfg.maximumFrameInterval()))
	} else {
		a.elapsed = swiftMax(0, at-a.startTime)
	}
	a.previousTime = swiftMax(a.previousTime, at)
	progress := 1.0
	if a.duration > 0 {
		progress = swiftMin(1, a.elapsed/a.duration)
	}
	if progress >= 1 && at >= a.cfg.finishNotBefore() {
		a.finish()
		return
	}
	eased := a.cfg.curve(progress)
	sizeProgress := progress
	if a.cfg.independentSizeProgress && a.duration > 0 {
		sizeProgress = swiftMin(1, swiftMax(progress, (at-a.startTime)/a.duration))
	}
	sizeEased := a.cfg.curve(sizeProgress)
	delta := a.cfg.offset()
	frame := geometry.Rect{
		X:      a.origin.X + (a.destination.X-a.origin.X)*eased + delta.X,
		Y:      a.origin.Y + (a.destination.Y-a.origin.Y)*eased + delta.Y,
		Width:  a.origin.Width + (a.destination.Width-a.origin.Width)*sizeEased,
		Height: a.origin.Height + (a.destination.Height-a.origin.Height)*sizeEased,
	}
	accepted := a.cfg.write(frame, eased)
	if !a.cfg.didApplyFrame() {
		a.elapsed = previousElapsed
	}
	if !accepted || a.cfg.finishedEarly() {
		// Let the normal mover settle the destination after a refused AX write.
		a.finish()
	}
}

// finish ports WindowFrameAnimation.finish. It applies the final frame through
// finalize, then runs cleanup and completion, once.
func (a *FrameAnimation) finish() {
	if a.isFinished {
		return
	}
	delta := a.cfg.offset()
	a.isFinished = true
	final := geometry.Rect{
		X:      a.destination.X + delta.X,
		Y:      a.destination.Y + delta.Y,
		Width:  a.destination.Width,
		Height: a.destination.Height,
	}
	if a.cfg.finalize != nil {
		a.cfg.finalize(final)
	}
	if a.cfg.cleanup != nil {
		a.cfg.cleanup()
	}
	if a.cfg.completion != nil {
		a.cfg.completion(final)
	}
}

// cancel ports WindowFrameAnimation.cancel. It runs cleanup and never writes the
// destination.
func (a *FrameAnimation) cancel() {
	if a.isFinished {
		return
	}
	a.isFinished = true
	if a.cfg.cleanup != nil {
		a.cfg.cleanup()
	}
}
