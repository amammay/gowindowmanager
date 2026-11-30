package winanim

// Port of upstream Rectangle/WindowAnimation/WindowAnimationCurve.swift.
// Units: durations are seconds (upstream TimeInterval); progress and easing values
// are unitless. No coordinates are involved.

// CurveDuration is WindowAnimationCurve.duration.
const CurveDuration = 0.24

// UnsnapPlaybackRate is WindowAnimationCurve.unsnapPlaybackRate.
const UnsnapPlaybackRate = 1.2

// UnsnapDuration is WindowAnimationCurve.unsnapDuration, 0.18 / unsnapPlaybackRate.
// The rate is read into a variable so the division is evaluated on float64 values, as
// upstream does, rather than as an exact constant expression.
func UnsnapDuration() float64 {
	rate := UnsnapPlaybackRate
	return 0.18 / rate
}

// ClampUnit clamps progress to [0, 1] as upstream's min(1, max(0, progress)) does.
func ClampUnit(progress float64) float64 {
	return swiftMin(1, swiftMax(0, progress))
}

// UnsnapValue ports WindowAnimationCurve.unsnapValue, a quintic smoothstep with
// zero velocity and acceleration at both endpoints.
func UnsnapValue(progress float64) float64 {
	t := ClampUnit(progress)
	return t * t * t * (10 + t*(-15+6*t))
}

// CurveValue ports WindowAnimationCurve.value, a cubic deceleration that reaches
// rest without an extended near-stationary tail. It is the default curve.
func CurveValue(progress float64) float64 {
	t := ClampUnit(progress)
	return t * (3 + t*(t-3))
}

// ResizeValue ports WindowAnimationCurve.resizeValue, which starts at rest and
// leaves enough tail for screen-edge constraints to settle.
func ResizeValue(progress float64) float64 {
	t := ClampUnit(progress)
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

// PreviewBezier evaluates one coordinate of WindowPreviewDeceleration's cubic
// Bezier with end points (0, 0) and (1, 1) and control points a and b.
func PreviewBezier(t, a, b float64) float64 {
	u := 1 - t
	return 3*u*u*t*a + 3*u*t*t*b + t*t*t
}

// PreviewDecelerationValue ports WindowPreviewDeceleration.value(at:). It solves
// the x coordinate of the Bezier with control points (0.1, 0.9) and (0.2, 1) by 40
// bisection steps, then returns the y coordinate. The CAMediaTimingFunction that upstream
// also builds from the same control points is AppKit and is not ported.
func PreviewDecelerationValue(time float64) float64 {
	x := ClampUnit(time)
	if x == 0 || x == 1 {
		return x
	}
	lower, upper := 0.0, 1.0
	for range 40 {
		t := (lower + upper) / 2
		if PreviewBezier(t, 0.1, 0.2) < x {
			lower = t
		} else {
			upper = t
		}
	}
	return PreviewBezier((lower+upper)/2, 0.9, 1)
}
