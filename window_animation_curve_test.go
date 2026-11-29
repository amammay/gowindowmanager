package main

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
const winAnimCurveTolerance = 1e-9

func TestWinAnimCurveValuesMatchHandComputedPolynomials(t *testing.T) {
	cases := []struct {
		name string
		got  float64
		want float64
	}{
		{"value(0.5)", winAnimCurveValue(0.5), 0.875},
		{"value(0.25)", winAnimCurveValue(0.25), 0.578125},
		{"value(0.75)", winAnimCurveValue(0.75), 0.984375},
		{"unsnap(0.5)", winAnimUnsnapValue(0.5), 0.5},
		{"unsnap(0.25)", winAnimUnsnapValue(0.25), 0.103515625},
		{"resize(0.5)", winAnimResizeValue(0.5), 0.8125},
		{"resize(0.25)", winAnimResizeValue(0.25), 0.3671875},
	}
	for _, c := range cases {
		{
			d := c.got - c.want
			assert.Falsef(t, d > winAnimCurveTolerance || d < -winAnimCurveTolerance, "%s = %.12f, want %.12f", c.name, c.got, c.want)
		}
	}
}

func TestWinAnimCurvesFixEndpointsAndClampProgress(t *testing.T) {
	curves := map[string]func(float64) float64{
		"value": winAnimCurveValue, "unsnap": winAnimUnsnapValue, "resize": winAnimResizeValue,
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

func TestWinAnimCurveTimingConstants(t *testing.T) {
	assert.Truef(t, (winAnimCurveDuration) == (0.24), "duration = %v", winAnimCurveDuration)
	if d := winAnimUnsnapDuration() - 0.15; d > winAnimCurveTolerance || d < -winAnimCurveTolerance {
		assert.Failf(t, "test failure", "unsnapDuration = %.12f, want 0.15", winAnimUnsnapDuration())
	}
}

func TestWinAnimProfileConstraintCorrectionRampsOverOneSixtieth(t *testing.T) {
	for _, profile := range []winAnimProfile{winAnimProfileStandard, winAnimProfileKeyboard} {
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

func TestWinAnimPreviewDecelerationSolvesTheBezierX(t *testing.T) {
	assert.Truef(t, (winAnimPreviewDecelerationDuration) == (0.20), "duration = %v", winAnimPreviewDecelerationDuration)
	if winAnimPreviewDecelerationValue(0) != 0 || winAnimPreviewDecelerationValue(1) != 1 {
		assert.Failf(t, "test failure", "endpoints: %v, %v", winAnimPreviewDecelerationValue(0), winAnimPreviewDecelerationValue(1))
	}
	// Reference values from a Newton solve of the x coordinate, independent of the bisection.
	cases := map[float64]float64{
		0.25: 0.8494695047481902,
		0.5:  0.9662364338970932,
		0.75: 0.9949325787041305,
	}
	for x, want := range cases {
		if d := winAnimPreviewDecelerationValue(x) - want; d > 1e-9 || d < -1e-9 {
			assert.Failf(t, "test failure", "value(%v) = %.12f, want %.12f", x, winAnimPreviewDecelerationValue(x), want)
		}
	}
}
