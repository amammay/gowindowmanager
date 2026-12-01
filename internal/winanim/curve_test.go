package winanim

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// Expected values are computed by hand from the polynomials, not from the Go code:
//
//	value(0.5)   = 0.5 * (3 + 0.5 * (0.5 - 3))                     = 0.875
//	value(0.25)  = 0.25 * (3 + 0.25 * (-2.75))                     = 0.578125
//	value(0.75)  = 0.75 * (3 + 0.75 * (-2.25))                     = 0.984375
//	unsnap(0.5)  = 0.125 * (10 + 0.5 * (-15 + 3))                  = 0.5
//	unsnap(0.25) = 0.015625 * (10 + 0.25 * (-13.5))                = 0.103515625
//	resize(0.5)  = 0.25 * (10 + 0.5 * (-20 + 0.5 * (15 - 2)))      = 0.8125
//	resize(0.25) = 0.0625 * (10 + 0.25 * (-20 + 0.25 * 14))        = 0.3671875
const CurveTolerance = 1e-9

func TestCurveValuesMatchHandComputedPolynomials(t *testing.T) {
	cases := []struct {
		name string
		got  float64
		want float64
	}{
		{"value(0.5)", curveValue(0.5), 0.875},
		{"value(0.25)", curveValue(0.25), 0.578125},
		{"value(0.75)", curveValue(0.75), 0.984375},
		{"unsnap(0.5)", unsnapValue(0.5), 0.5},
		{"unsnap(0.25)", unsnapValue(0.25), 0.103515625},
		{"resize(0.5)", resizeValue(0.5), 0.8125},
		{"resize(0.25)", resizeValue(0.25), 0.3671875},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			{
				d := c.got - c.want
				assert.Falsef(t, d > CurveTolerance || d < -CurveTolerance, "%s = %.12f, want %.12f", c.name, c.got, c.want)
			}
		})
	}
}

func TestCurvesFixEndpointsAndClampProgress(t *testing.T) {
	curves := map[string]func(float64) float64{
		"value": curveValue, "unsnap": unsnapValue, "resize": resizeValue,
	}
	for name, curve := range curves {
		if curve(0) != 0 {
			assert.Failf(t, "test failure", "%s(0) = %v, want 0", name, curve(0))
		}
		if curve(1) != 1 {
			assert.Failf(t, "test failure", "%s(1) = %v, want 1", name, curve(1))
		}
		if curve(-3) != 0 || curve(7) != 1 {
			assert.Failf(t, "test failure", "%s does not clamp progress: %v, %v", name, curve(-3), curve(7))
		}
	}
}

func TestCurveTimingConstants(t *testing.T) {
	assert.Equalf(t, 0.24, curveDuration, "duration = %v", curveDuration)
	if d := unsnapDuration() - 0.15; d > CurveTolerance || d < -CurveTolerance {
		assert.Failf(t, "test failure", "unsnapDuration = %.12f, want 0.15", unsnapDuration())
	}
}

func TestProfileConstraintCorrectionRampsOverOneSixtieth(t *testing.T) {
	for _, profile := range []Profile{ProfileStandard, ProfileKeyboard} {
		{
			got := profile.constraintCorrection(-1)
			assert.Equalf(t, float64(0), got, "negative elapsed = %v, want 0", got)
		}
		{
			got := profile.constraintCorrection(1.0 / 120)
			assert.Equalf(t, float64(0.5), got, "half a sixtieth = %v, want 0.5", got)
		}
		{
			got := profile.constraintCorrection(1)
			assert.Equalf(t, float64(1), got, "one second = %v, want 1", got)
		}
	}
}

func TestPreviewDecelerationSolvesTheBezierX(t *testing.T) {
	assert.Equalf(t, 0.20, PreviewDecelerationDuration, "duration = %v", PreviewDecelerationDuration)
	if PreviewDecelerationValue(0) != 0 || PreviewDecelerationValue(1) != 1 {
		assert.Failf(t, "test failure", "endpoints: %v, %v", PreviewDecelerationValue(0), PreviewDecelerationValue(1))
	}
	// Reference values from a Newton solve of the x coordinate, independent of the bisection.
	cases := map[float64]float64{
		0.25: 0.8494695047481902,
		0.5:  0.9662364338970932,
		0.75: 0.9949325787041305,
	}
	for x, want := range cases {
		if d := PreviewDecelerationValue(x) - want; d > 1e-9 || d < -1e-9 {
			assert.Failf(t, "test failure", "value(%v) = %.12f, want %.12f", x, PreviewDecelerationValue(x), want)
		}
	}
}
