package main

// Port of upstream Rectangle/WindowAnimation/WindowAnimationCurve.swift.
// Units: durations are seconds (upstream TimeInterval); progress and easing values
// are unitless. No coordinates are involved.

// winAnimCurveDuration is WindowAnimationCurve.duration.
const winAnimCurveDuration = 0.24

// winAnimUnsnapPlaybackRate is WindowAnimationCurve.unsnapPlaybackRate.
const winAnimUnsnapPlaybackRate = 1.2

// winAnimUnsnapDuration is WindowAnimationCurve.unsnapDuration, 0.18 / unsnapPlaybackRate.
// The rate is read into a variable so the division is evaluated on float64 values, as
// upstream does, rather than as an exact constant expression.
func winAnimUnsnapDuration() float64 {
	rate := winAnimUnsnapPlaybackRate
	return 0.18 / rate
}

// winAnimClampUnit clamps progress to [0, 1] as upstream's min(1, max(0, progress)) does.
func winAnimClampUnit(progress float64) float64 {
	return winAnimMin(1, winAnimMax(0, progress))
}

// winAnimUnsnapValue ports WindowAnimationCurve.unsnapValue, a quintic smoothstep with
// zero velocity and acceleration at both endpoints.
func winAnimUnsnapValue(progress float64) float64 {
	t := winAnimClampUnit(progress)
	return t * t * t * (10 + t*(-15+6*t))
}

// winAnimCurveValue ports WindowAnimationCurve.value, a cubic deceleration that reaches
// rest without an extended near-stationary tail. It is the default curve.
func winAnimCurveValue(progress float64) float64 {
	t := winAnimClampUnit(progress)
	return t * (3 + t*(t-3))
}

// winAnimResizeValue ports WindowAnimationCurve.resizeValue, which starts at rest and
// leaves enough tail for screen-edge constraints to settle.
func winAnimResizeValue(progress float64) float64 {
	t := winAnimClampUnit(progress)
	return t * t * (10 + t*(-20+t*(15-4*t)))
}

// winAnimProfile ports WindowAnimationProfile. Upstream's constraintCorrection does not
// depend on the case, so both profiles share one implementation.
type winAnimProfile int

const (
	winAnimProfileStandard winAnimProfile = iota
	winAnimProfileKeyboard
)

// constraintCorrection ports WindowAnimationProfile.constraintCorrection(after:).
func (winAnimProfile) constraintCorrection(elapsed float64) float64 {
	return winAnimMin(1, winAnimMax(0, elapsed)*60)
}

// winAnimPreviewDecelerationDuration is WindowPreviewDeceleration.duration.
const winAnimPreviewDecelerationDuration = 0.20

// winAnimPreviewBezier evaluates one coordinate of WindowPreviewDeceleration's cubic
// Bezier with end points (0, 0) and (1, 1) and control points a and b.
func winAnimPreviewBezier(t, a, b float64) float64 {
	u := 1 - t
	return 3*u*u*t*a + 3*u*t*t*b + t*t*t
}

// winAnimPreviewDecelerationValue ports WindowPreviewDeceleration.value(at:). It solves
// the x coordinate of the Bezier with control points (0.1, 0.9) and (0.2, 1) by 40
// bisection steps, then returns the y coordinate. The CAMediaTimingFunction that upstream
// also builds from the same control points is AppKit and is not ported.
func winAnimPreviewDecelerationValue(time float64) float64 {
	x := winAnimClampUnit(time)
	if x == 0 || x == 1 {
		return x
	}
	lower, upper := 0.0, 1.0
	for range 40 {
		t := (lower + upper) / 2
		if winAnimPreviewBezier(t, 0.1, 0.2) < x {
			lower = t
		} else {
			upper = t
		}
	}
	return winAnimPreviewBezier((lower+upper)/2, 0.9, 1)
}
