package main

import "math"

// Port of upstream Rectangle/WindowAnimation/WindowKeyboardMotion.swift. Coordinates:
// AX space (top-left origin, y grows downward). Each axis is one of the four frame
// components (x, y, width, height), in that order. Times are seconds.

// winAnimKeyboardMotionDuration is WindowKeyboardMotion.duration.
const winAnimKeyboardMotionDuration = 0.18

// winAnimAxis ports WindowKeyboardMotion.Axis: a one-dimensional trajectory that
// starts with an initial velocity and reaches its destination with zero velocity.
// When the incoming velocity opposes the motion, a braking phase of at most 30 ms
// limits how far the value drifts first.
type winAnimAxis struct {
	origin, destination, initialVelocity float64
	brakingDuration, duration            float64
}

// newWinAnimAxis ports WindowKeyboardMotion.Axis.init. maximumDrift is the largest
// overshoot the braking phase may allow; zero or less disables braking.
func newWinAnimAxis(origin, destination, velocity, duration, maximumDrift float64) winAnimAxis {
	a := winAnimAxis{origin: origin, destination: destination, duration: duration}
	delta := destination - origin
	if !(winAnimFinite(velocity) && delta != 0) {
		velocity = 0
	}
	if velocity*delta < 0 && maximumDrift > 0 {
		a.initialVelocity = velocity
		a.brakingDuration = winAnimMin(0.03, 3*maximumDrift/math.Abs(velocity))
		return a
	}
	// A short remaining distance may not accommodate the incoming speed. Prefer a
	// monotonic path to crossing the new destination.
	limit := 3 * math.Abs(delta) / duration
	if velocity*delta > 0 {
		sign := 1.0
		if delta < 0 {
			sign = -1
		}
		a.initialVelocity = winAnimMin(math.Abs(velocity), limit) * sign
	}
	a.brakingDuration = 0
	return a
}

// sample ports WindowKeyboardMotion.Axis.sample(at:). It returns the position and
// velocity after elapsed seconds.
func (a winAnimAxis) sample(elapsed float64) (position, velocity float64) {
	if elapsed >= a.duration {
		return a.destination, 0
	}
	elapsed = winAnimMax(0, elapsed)
	if a.brakingDuration > 0 && elapsed < a.brakingDuration {
		u := elapsed / a.brakingDuration
		displacement := a.initialVelocity * a.brakingDuration * (u - u*u + u*u*u/3)
		return a.origin + displacement, a.initialVelocity * (1 - u) * (1 - u)
	}
	start := a.origin + a.initialVelocity*a.brakingDuration/3
	seconds := a.duration - a.brakingDuration
	u := (elapsed - a.brakingDuration) / (a.duration - a.brakingDuration)
	v := a.initialVelocity
	if a.brakingDuration > 0 {
		v = 0
	}
	delta := a.destination - start
	position = start + delta*u*u*(3-2*u) + seconds*v*u*(1-u)*(1-u)
	velocity = delta*6*u*(1-u)/seconds + v*(1-4*u+3*u*u)
	return position, velocity
}

// winAnimKeyboardSample ports WindowKeyboardMotion.Sample.
type winAnimKeyboardSample struct {
	Frame    Rect
	Velocity [4]float64
	Progress float64
}

// winAnimKeyboardMotion ports WindowKeyboardMotion. A finite trajectory can be replaced
// without estimating velocity from rounded AX frames.
type winAnimKeyboardMotion struct {
	origin, destination Rect
	startedAt           float64
	axes                [4]winAnimAxis
}

// newWinAnimKeyboardMotion ports WindowKeyboardMotion.init(from:to:velocity:at:driftLimits:).
// Upstream's defaults are zero velocity and a drift limit of 2 on every axis.
func newWinAnimKeyboardMotion(from, to Rect, velocity [4]float64, at float64, driftLimits [4]float64) winAnimKeyboardMotion {
	starts := [4]float64{from.X, from.Y, from.Width, from.Height}
	ends := [4]float64{to.X, to.Y, to.Width, to.Height}
	m := winAnimKeyboardMotion{origin: from, destination: to, startedAt: at}
	for i := range starts {
		m.axes[i] = newWinAnimAxis(starts[i], ends[i], velocity[i], winAnimKeyboardMotionDuration, driftLimits[i])
	}
	return m
}

// sample ports WindowKeyboardMotion.sample(at:).
func (m winAnimKeyboardMotion) sample(at float64) winAnimKeyboardSample {
	elapsed := winAnimMax(0, at-m.startedAt)
	var values [4]struct{ position, velocity float64 }
	var s winAnimKeyboardSample
	for i, axis := range m.axes {
		values[i].position, values[i].velocity = axis.sample(elapsed)
		s.Velocity[i] = values[i].velocity
	}
	s.Frame = Rect{X: values[0].position, Y: values[1].position, Width: values[2].position, Height: values[3].position}
	s.Progress = winAnimMin(1, elapsed/winAnimKeyboardMotionDuration)
	return s
}
