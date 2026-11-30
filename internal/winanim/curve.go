package winanim

// Port of upstream Rectangle/WindowAnimation/WindowAnimationCurve.swift.
// Units: durations are seconds (upstream TimeInterval); progress and easing values
// are unitless. No coordinates are involved.

// curveDuration is WindowAnimationCurve.duration.
const curveDuration = 0.24

// unsnapPlaybackRate is WindowAnimationCurve.unsnapPlaybackRate.
const unsnapPlaybackRate = 1.2

// unsnapDuration is WindowAnimationCurve.unsnapDuration, 0.18 / unsnapPlaybackRate.
// The rate is read into a variable so the division is evaluated on float64 values, as
// upstream does, rather than as an exact constant expression.
func unsnapDuration() float64 {
	rate := unsnapPlaybackRate
	return 0.18 / rate
}

// clampUnit clamps progress to [0, 1] as upstream's min(1, max(0, progress)) does.
func clampUnit(progress float64) float64 {
	return swiftMin(1, swiftMax(0, progress))
}

// unsnapValue ports WindowAnimationCurve.unsnapValue, a quintic smoothstep with
// zero velocity and acceleration at both endpoints.
func unsnapValue(progress float64) float64 {
	t := clampUnit(progress)
	return t * t * t * (10 + t*(-15+6*t))
}

// curveValue ports WindowAnimationCurve.value, a cubic deceleration that reaches
// rest without an extended near-stationary tail. It is the default curve.
func curveValue(progress float64) float64 {
	t := clampUnit(progress)
	return t * (3 + t*(t-3))
}

// resizeValue ports WindowAnimationCurve.resizeValue, which starts at rest and
// leaves enough tail for screen-edge constraints to settle.
func resizeValue(progress float64) float64 {
	t := clampUnit(progress)
	return t * t * (10 + t*(-20+t*(15-4*t)))
}

// Profile ports WindowAnimationProfile. Upstream's constraintCorrection does not
// depend on the case, so both profiles share one implementation.
type Profile int

const (
	ProfileStandard Profile = iota
	ProfileKeyboard
)

// constraintCorrection ports WindowAnimationProfile.constraintCorrection(after:).
func (Profile) constraintCorrection(elapsed float64) float64 {
	return swiftMin(1, swiftMax(0, elapsed)*60)
}

// PreviewDecelerationDuration is WindowPreviewDeceleration.duration.
const PreviewDecelerationDuration = 0.20

// previewBezier evaluates one coordinate of WindowPreviewDeceleration's cubic
// Bezier with end points (0, 0) and (1, 1) and control points a and b.
func previewBezier(t, a, b float64) float64 {
	u := 1 - t
	return 3*u*u*t*a + 3*u*t*t*b + t*t*t
}

// PreviewDecelerationValue ports WindowPreviewDeceleration.value(at:). It solves
// the x coordinate of the Bezier with control points (0.1, 0.9) and (0.2, 1) by 40
// bisection steps, then returns the y coordinate. The CAMediaTimingFunction that upstream
// also builds from the same control points is AppKit and is not ported.
func PreviewDecelerationValue(time float64) float64 {
	x := clampUnit(time)
	if x == 0 || x == 1 {
		return x
	}
	lower, upper := 0.0, 1.0
	for range 40 {
		t := (lower + upper) / 2
		if previewBezier(t, 0.1, 0.2) < x {
			lower = t
		} else {
			upper = t
		}
	}
	return previewBezier((lower+upper)/2, 0.9, 1)
}
