package winanim

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

func TestAxisRestAtRestIsSmoothstepWithHandComputedVelocity(t *testing.T) {
	a := newAxis(0, 100, 0, 0.18, 2)
	{
		p, v := a.sample(0)
		assert.Falsef(t, p != 0 || v != 0, "sample(0) = %v, %v; want 0, 0", p, v)
	}
	// At the midpoint, 3t^2 - 2t^3 = 0.5, so the position is 50, and the velocity is
	// 6 * delta * u * (1 - u) / duration = 6 * 100 * 0.25 / 0.18 = 150 / 0.18.
	p, v := a.sample(0.09)
	assert.Falsef(t, !Nearly(p, 50, 1e-9) || !Nearly(v, 150/0.18, 1e-9), "sample(0.09) = %v, %v; want 50, %v", p, v, 150/0.18)
	{
		p, v := a.sample(0.18)
		assert.Falsef(t, p != 100 || v != 0, "sample(duration) = %v, %v; want 100, 0", p, v)
	}
	{
		p, _ := a.sample(-1)
		assert.Equalf(t, float64(0), p, "negative elapsed must sample the origin, got %v", p)
	}
}

func TestAxisBrakesAgainstOpposingVelocity(t *testing.T) {
	a := newAxis(0, 100, -30, 0.18, 2)
	require.Falsef(t, a.brakingDuration != 0.03 || a.initialVelocity != -30, "braking = %v, initial velocity = %v", a.brakingDuration, a.initialVelocity)
	{
		p, v := a.sample(0)
		assert.Falsef(t, p != 0 || v != -30, "sample(0) = %v, %v; want 0, -30", p, v)
	}
	// Half way through braking, u = 0.5: displacement = -30 * 0.03 * (0.5 - 0.25 + 0.125 / 3).
	p, v := a.sample(0.015)
	wantP := -30 * 0.03 * (0.5 - 0.25 + 0.125/3)
	assert.Falsef(t, !Nearly(p, wantP, 1e-9) || !Nearly(v, -7.5, 1e-9), "sample(0.015) = %v, %v; want %v, -7.5", p, v, wantP)
	// At the end of braking the trajectory continues from -0.3 with zero velocity.
	{
		p, v := a.sample(0.03)
		assert.Falsef(t, !Nearly(p, -0.3, 1e-9) || v != 0, "sample(0.03) = %v, %v; want -0.3, 0", p, v)
	}
	{
		p, _ := a.sample(0.18)
		assert.Equalf(t, float64(100), p, "sample(duration) = %v, want 100", p)
	}
}

func TestAxisLimitsSpeedOnAShortDistance(t *testing.T) {
	// A 1 point move cannot absorb 100 points per second; its speed is capped at 3 * delta / duration.
	a := newAxis(0, 1, 100, 0.18, 2)
	{
		want := 3.0 / 0.18
		assert.Falsef(t, !Nearly(a.initialVelocity, want, 1e-9) || a.brakingDuration != 0, "initial velocity = %v (braking %v), want %v with no braking", a.initialVelocity, a.brakingDuration, want)
	}
	// A non-finite or zero-distance velocity is dropped.
	{
		b := newAxis(5, 5, 100, 0.18, 2)
		assert.Equalf(t, float64(0), b.initialVelocity, "zero distance kept velocity %v", b.initialVelocity)
	}
	{
		c := newAxis(0, 10, math.Inf(1), 0.18, 2)
		assert.Equalf(t, float64(0), c.initialVelocity, "infinite velocity kept as %v", c.initialVelocity)
	}
}

func TestKeyboardMotionSamplesEveryFrameComponent(t *testing.T) {
	from := geometry.Rect{X: 0, Y: 0, Width: 100, Height: 100}
	to := geometry.Rect{X: 100, Y: 0, Width: 200, Height: 100}
	m := newKeyboardMotion(from, to, [4]float64{}, 1, [4]float64{2, 2, 2, 2})
	s := m.sample(1.09)
	assert.Falsef(t, !Nearly(s.Frame.X, 50, 1e-9) || s.Frame.Y != 0, "origin = (%v, %v), want (50, 0)", s.Frame.X, s.Frame.Y)
	// Width moves 100 -> 200 with the same smoothstep: 100 + 100 * 0.5 = 150.
	assert.Falsef(t, !Nearly(s.Frame.Width, 150, 1e-9) || s.Frame.Height != 100, "size = (%v, %v), want (150, 100)", s.Frame.Width, s.Frame.Height)
	assert.Truef(t, Nearly(s.Progress, 0.5, 1e-9), "progress = %v, want 0.5", s.Progress)
	assert.NotEqualf(t, float64(0), s.Velocity[2], "width velocity should be non-zero mid-motion")
	end := m.sample(1.5)
	assert.Falsef(t, end.Frame != to || end.Progress != 1, "end sample = %+v, want frame %v progress 1", end, to)
	{
		before := m.sample(0.5)
		assert.Falsef(t, before.Frame != from || before.Progress != 0, "sample before start = %+v, want frame %v", before, from)
	}
}

func TestResizePauseHoldsARefusedShrink(t *testing.T) {
	var p resizePause
	actual := geometry.Rect{X: 0, Y: 0, Width: 700, Height: 400}
	server := actual
	dest := geometry.Rect{X: 0, Y: 0, Width: 500, Height: 400}
	origin := actual
	placement := Placement{screenFrame: geometry.Rect{X: 0, Y: 0, Width: 1440, Height: 900}}
	const t0 = 10.0
	endingAt := t0 + 0.2
	observe := func(requestedWidth, now float64) {
		p.observe(resizePauseObservation{requested: Size{requestedWidth, 400}, actual: actual, server: &server, velocity: Point{}},
			resizePauseTarget{destination: dest, placement: placement, origin: origin, endingAt: endingAt}, now)
	}
	observe(500, t0) // first refusal: recorded, not yet blocked
	require.Nilf(t, p.motion, "first refusal must not hold")
	observe(400, t0+0.01) // second request, but only 10 ms old
	require.Nilf(t, p.motion, "a refusal younger than 30 ms must not hold")
	observe(400, t0+0.04) // third request, confirmed refusal after 30 ms
	require.NotNilf(t, p.motion, "a repeated refusal should hold the width")
	if p.motion.width == nil || *p.motion.width != 700 {
		assert.Failf(t, "test failure", "held width = %v, want 700", p.motion.width)
	}
	assert.Nilf(t, p.motion.height, "the accepted height must keep following the trajectory")
	if want := endingAt; !Nearly(p.motion.endsAt(), want, 1e-9) {
		assert.Failf(t, "test failure", "endsAt = %v, want %v", p.motion.endsAt(), want)
	}
	frame, velocity := p.motion.sample(dest, endingAt)
	assert.Falsef(t, frame.Width != 700 || velocity[2] == nil || *velocity[2] != 0, "sample at end: width %v, velocity %v", frame.Width, velocity)
}

func TestResizePauseWithoutTimeLeftHoldsNothing(t *testing.T) {
	var p resizePause
	actual := geometry.Rect{X: 0, Y: 0, Width: 700, Height: 400}
	server := actual
	dest := geometry.Rect{X: 0, Y: 0, Width: 500, Height: 400}
	placement := Placement{screenFrame: geometry.Rect{X: 0, Y: 0, Width: 1440, Height: 900}}
	const t0 = 10.0
	for i, now := range []float64{t0, t0 + 0.01, t0 + 0.04} {
		p.observe(resizePauseObservation{requested: Size{500 - float64(i)*50, 400}, actual: actual, server: &server, velocity: Point{}},
			resizePauseTarget{destination: dest, placement: placement, origin: actual, endingAt: t0}, now) // endingAt is not after now
	}
	assert.Nilf(t, p.motion, "a finished motion must not start a hold")
}

func TestResizeResponseAcknowledgesAndPlans(t *testing.T) {
	r := newResizeResponse()
	prev := Size{800, 600}
	want := Size{600, 400}
	r.requested(want, prev, 0)
	assert.Falsef(t, r.mayRequest(0), "a request must wait for its response interval")
	assert.Truef(t, r.mayRequest(0.04), "after the response interval a new request is allowed")
	require.Truef(t, r.acknowledge(want, 0.01), "delivered size should acknowledge")
	assert.Falsef(t, !r.hasRecentAcceptance(0.01) || r.hasRecentAcceptance(0.05), "freshness should last 1.25 frame periods")
	{
		got := r.planningSize(prev, 0.1)
		assert.Equalf(t, want, got, "planningSize = %v, want the accepted %v", got, want)
	}
	{
		got := r.planningSize(prev, 0.2)
		assert.Equalf(t, prev, got, "planningSize after 150 ms = %v, want the observed %v", got, prev)
	}
}

func TestResizeResponseRejectsStaleAndInvalidAcknowledgements(t *testing.T) {
	r := newResizeResponse()
	prev := Size{800, 600}
	r.requested(Size{600, 400}, prev, 0)
	assert.Falsef(t, r.acknowledge(prev, 0.01), "the previous size is not an acknowledgment of the request")
	assert.Falsef(t, r.acknowledge(Size{0, 400}, 0.01), "a zero width is not acknowledged")
	assert.Falsef(t, r.acknowledge(Size{600, 400}, -1), "an acknowledgment before the request was sent is rejected")
}

func TestResizeResponseIntermediateSizeIsProgressNotDelivery(t *testing.T) {
	r := newResizeResponse()
	prev := Size{800, 600}
	r.requested(Size{600, 400}, prev, 0)
	require.Truef(t, r.observe(Size{700, 500}, 0.01), "an intermediate size between previous and requested is progress")
	assert.Truef(t, r.mayRequest(0.001), "progress allows a new request before the response interval")
	{
		_, ok := r.pendingSize()
		assert.Truef(t, ok, "the request is still pending after intermediate progress")
	}
	require.Truef(t, r.observe(Size{600, 400}, 0.02), "the requested size completes the request")
	{
		_, ok := r.pendingSize()
		assert.Falsef(t, ok, "request should be complete")
	}
}
