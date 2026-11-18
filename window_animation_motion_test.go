package main

import (
	"math"
	"testing"
)

func TestWinAnimAxisRestAtRestIsSmoothstepWithHandComputedVelocity(t *testing.T) {
	a := newWinAnimAxis(0, 100, 0, 0.18, 2)
	if p, v := a.sample(0); p != 0 || v != 0 {
		t.Errorf("sample(0) = %v, %v; want 0, 0", p, v)
	}
	// At the midpoint, 3t^2 - 2t^3 = 0.5, so the position is 50, and the velocity is
	// 6 * delta * u * (1 - u) / duration = 6 * 100 * 0.25 / 0.18 = 150 / 0.18.
	p, v := a.sample(0.09)
	if !winAnimNearly(p, 50, 1e-9) || !winAnimNearly(v, 150/0.18, 1e-9) {
		t.Errorf("sample(0.09) = %v, %v; want 50, %v", p, v, 150/0.18)
	}
	if p, v := a.sample(0.18); p != 100 || v != 0 {
		t.Errorf("sample(duration) = %v, %v; want 100, 0", p, v)
	}
	if p, _ := a.sample(-1); p != 0 {
		t.Errorf("negative elapsed must sample the origin, got %v", p)
	}
}

func TestWinAnimAxisBrakesAgainstOpposingVelocity(t *testing.T) {
	a := newWinAnimAxis(0, 100, -30, 0.18, 2)
	if a.brakingDuration != 0.03 || a.initialVelocity != -30 {
		t.Fatalf("braking = %v, initial velocity = %v", a.brakingDuration, a.initialVelocity)
	}
	if p, v := a.sample(0); p != 0 || v != -30 {
		t.Errorf("sample(0) = %v, %v; want 0, -30", p, v)
	}
	// Half way through braking, u = 0.5: displacement = -30 * 0.03 * (0.5 - 0.25 + 0.125 / 3).
	p, v := a.sample(0.015)
	wantP := -30 * 0.03 * (0.5 - 0.25 + 0.125/3)
	if !winAnimNearly(p, wantP, 1e-9) || !winAnimNearly(v, -7.5, 1e-9) {
		t.Errorf("sample(0.015) = %v, %v; want %v, -7.5", p, v, wantP)
	}
	// At the end of braking the trajectory continues from -0.3 with zero velocity.
	if p, v := a.sample(0.03); !winAnimNearly(p, -0.3, 1e-9) || v != 0 {
		t.Errorf("sample(0.03) = %v, %v; want -0.3, 0", p, v)
	}
	if p, _ := a.sample(0.18); p != 100 {
		t.Errorf("sample(duration) = %v, want 100", p)
	}
}

func TestWinAnimAxisLimitsSpeedOnAShortDistance(t *testing.T) {
	// A 1 point move cannot absorb 100 points per second; its speed is capped at 3 * delta / duration.
	a := newWinAnimAxis(0, 1, 100, 0.18, 2)
	if want := 3.0 / 0.18; !winAnimNearly(a.initialVelocity, want, 1e-9) || a.brakingDuration != 0 {
		t.Errorf("initial velocity = %v (braking %v), want %v with no braking", a.initialVelocity, a.brakingDuration, want)
	}
	// A non-finite or zero-distance velocity is dropped.
	if b := newWinAnimAxis(5, 5, 100, 0.18, 2); b.initialVelocity != 0 {
		t.Errorf("zero distance kept velocity %v", b.initialVelocity)
	}
	if c := newWinAnimAxis(0, 10, math.Inf(1), 0.18, 2); c.initialVelocity != 0 {
		t.Errorf("infinite velocity kept as %v", c.initialVelocity)
	}
}

func TestWinAnimKeyboardMotionSamplesEveryFrameComponent(t *testing.T) {
	from := Rect{0, 0, 100, 100}
	to := Rect{100, 0, 200, 100}
	m := newWinAnimKeyboardMotion(from, to, [4]float64{}, 1, [4]float64{2, 2, 2, 2})
	s := m.sample(1.09)
	if !winAnimNearly(s.Frame.X, 50, 1e-9) || s.Frame.Y != 0 {
		t.Errorf("origin = (%v, %v), want (50, 0)", s.Frame.X, s.Frame.Y)
	}
	// Width moves 100 -> 200 with the same smoothstep: 100 + 100 * 0.5 = 150.
	if !winAnimNearly(s.Frame.Width, 150, 1e-9) || s.Frame.Height != 100 {
		t.Errorf("size = (%v, %v), want (150, 100)", s.Frame.Width, s.Frame.Height)
	}
	if !winAnimNearly(s.Progress, 0.5, 1e-9) {
		t.Errorf("progress = %v, want 0.5", s.Progress)
	}
	if s.Velocity[2] == 0 {
		t.Errorf("width velocity should be non-zero mid-motion")
	}
	end := m.sample(1.5)
	if end.Frame != to || end.Progress != 1 {
		t.Errorf("end sample = %+v, want frame %v progress 1", end, to)
	}
	if before := m.sample(0.5); before.Frame != from || before.Progress != 0 {
		t.Errorf("sample before start = %+v, want frame %v", before, from)
	}
}

func TestWinAnimResizePauseHoldsARefusedShrink(t *testing.T) {
	var p winAnimResizePause
	actual := Rect{0, 0, 700, 400}
	server := actual
	dest := Rect{0, 0, 500, 400}
	origin := actual
	placement := winAnimPlacement{screenFrame: Rect{0, 0, 1440, 900}}
	const t0 = 10.0
	endingAt := t0 + 0.2
	observe := func(requestedWidth, now float64) {
		p.observe(winAnimSize{requestedWidth, 400}, actual, &server, dest, placement, origin,
			winAnimPoint{}, now, endingAt)
	}
	observe(500, t0) // first refusal: recorded, not yet blocked
	if p.motion != nil {
		t.Fatalf("first refusal must not hold")
	}
	observe(400, t0+0.01) // second request, but only 10 ms old
	if p.motion != nil {
		t.Fatalf("a refusal younger than 30 ms must not hold")
	}
	observe(400, t0+0.04) // third request, confirmed refusal after 30 ms
	if p.motion == nil {
		t.Fatalf("a repeated refusal should hold the width")
	}
	if p.motion.width == nil || *p.motion.width != 700 {
		t.Errorf("held width = %v, want 700", p.motion.width)
	}
	if p.motion.height != nil {
		t.Errorf("the accepted height must keep following the trajectory")
	}
	if want := endingAt; !winAnimNearly(p.motion.endsAt(), want, 1e-9) {
		t.Errorf("endsAt = %v, want %v", p.motion.endsAt(), want)
	}
	frame, velocity := p.motion.sample(dest, endingAt)
	if frame.Width != 700 || velocity[2] == nil || *velocity[2] != 0 {
		t.Errorf("sample at end: width %v, velocity %v", frame.Width, velocity)
	}
}

func TestWinAnimResizePauseWithoutTimeLeftHoldsNothing(t *testing.T) {
	var p winAnimResizePause
	actual := Rect{0, 0, 700, 400}
	server := actual
	dest := Rect{0, 0, 500, 400}
	placement := winAnimPlacement{screenFrame: Rect{0, 0, 1440, 900}}
	const t0 = 10.0
	for i, now := range []float64{t0, t0 + 0.01, t0 + 0.04} {
		p.observe(winAnimSize{500 - float64(i)*50, 400}, actual, &server, dest, placement, actual,
			winAnimPoint{}, now, t0) // endingAt is not after now
	}
	if p.motion != nil {
		t.Errorf("a finished motion must not start a hold")
	}
}

func TestWinAnimResizeResponseAcknowledgesAndPlans(t *testing.T) {
	r := newWinAnimResizeResponse()
	prev := winAnimSize{800, 600}
	want := winAnimSize{600, 400}
	r.requested(want, prev, 0)
	if r.mayRequest(0) {
		t.Errorf("a request must wait for its response interval")
	}
	if !r.mayRequest(0.04) {
		t.Errorf("after the response interval a new request is allowed")
	}
	if !r.acknowledge(want, 0.01) {
		t.Fatalf("delivered size should acknowledge")
	}
	if !r.hasRecentAcceptance(0.01) || r.hasRecentAcceptance(0.05) {
		t.Errorf("freshness should last 1.25 frame periods")
	}
	if got := r.planningSize(prev, 0.1); got != want {
		t.Errorf("planningSize = %v, want the accepted %v", got, want)
	}
	if got := r.planningSize(prev, 0.2); got != prev {
		t.Errorf("planningSize after 150 ms = %v, want the observed %v", got, prev)
	}
}

func TestWinAnimResizeResponseRejectsStaleAndInvalidAcknowledgements(t *testing.T) {
	r := newWinAnimResizeResponse()
	prev := winAnimSize{800, 600}
	r.requested(winAnimSize{600, 400}, prev, 0)
	if r.acknowledge(prev, 0.01) {
		t.Errorf("the previous size is not an acknowledgment of the request")
	}
	if r.acknowledge(winAnimSize{0, 400}, 0.01) {
		t.Errorf("a zero width is not acknowledged")
	}
	if r.acknowledge(winAnimSize{600, 400}, -1) {
		t.Errorf("an acknowledgment before the request was sent is rejected")
	}
}

func TestWinAnimResizeResponseIntermediateSizeIsProgressNotDelivery(t *testing.T) {
	r := newWinAnimResizeResponse()
	prev := winAnimSize{800, 600}
	r.requested(winAnimSize{600, 400}, prev, 0)
	if !r.observe(winAnimSize{700, 500}, 0.01) {
		t.Fatalf("an intermediate size between previous and requested is progress")
	}
	if !r.mayRequest(0.001) {
		t.Errorf("progress allows a new request before the response interval")
	}
	if _, ok := r.pendingSize(); !ok {
		t.Errorf("the request is still pending after intermediate progress")
	}
	if !r.observe(winAnimSize{600, 400}, 0.02) {
		t.Fatalf("the requested size completes the request")
	}
	if _, ok := r.pendingSize(); ok {
		t.Errorf("request should be complete")
	}
}
