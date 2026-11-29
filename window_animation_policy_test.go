package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWinAnimRequestCancelRunsOnceAndCompleteSuppressesIt(t *testing.T) {
	calls := 0
	r := newWinAnimRequest(func() { calls++ })
	r.cancel()
	r.cancel()
	assert.Equalf(t, 1, calls, "cancellation ran %d times, want 1", calls)
	assert.Falsef(t, r.isCurrent(), "a cancelled request is not current")

	calls = 0
	c := newWinAnimRequest(func() { calls++ })
	c.complete()
	c.cancel()
	assert.Equalf(t, 0, calls, "a completed request must not run cancellation, ran %d", calls)
}

func TestWinAnimRequestGeometryChangesAreConsumed(t *testing.T) {
	r := newWinAnimRequest(nil)
	assert.Falsef(t, r.consumeGeometryChange() || r.consumeResizeChange(), "a new request has no changes")
	r.geometryChanged(false)
	r.geometryChanged(true)
	r.geometryChanged(false)
	assert.Falsef(t, !r.consumeGeometryChange() || r.consumeGeometryChange(), "geometry change should be reported once")
	assert.Falsef(t, !r.consumeResizeChange() || r.consumeResizeChange(), "resize change should be reported once")
	assert.Truef(t, r.isCurrent(), "an uncompleted request is current")
}

func TestWinAnimInterruptionPolicy(t *testing.T) {
	assert.Truef(t, winAnimIsMissionControlElement("AXGroup", "mc"), "the mc group should be Mission Control")
	assert.Falsef(t, winAnimIsMissionControlElement("AXGroup", "") || winAnimIsMissionControlElement("AXButton", "mc"), "an ordinary Dock group must not match")
	pid := int32(42)
	assert.Falsef(t, winAnimShouldCancel(nil, 7), "no activated application must not cancel")
	assert.Falsef(t, winAnimShouldCancel(&pid, 42), "the target staying active must not cancel")
	assert.Truef(t, winAnimShouldCancel(&pid, 7), "a different activated application must cancel")
}

func TestWinAnimWritePolicyConfirmsThenPredicts(t *testing.T) {
	p := newWinAnimWritePolicy()
	frame := Rect{100, 100, 200, 200}
	assert.Falsef(t, p.needsVerification(), "no request means no verification")
	p.requested(frame)
	assert.Truef(t, p.needsVerification(), "a new request needs its first readback")
	p.observe(frame, &frame, 0.1)
	if p.confirmations != 1 || p.needsVerification() {
		assert.Failf(t, "test failure", "first confirmation = %d, needs verification = %v", p.confirmations, p.needsVerification())
	}
	p.observe(frame, &frame, 0.2)
	require.Equalf(t, 2, p.confirmations, "confirmations = %d, want 2", p.confirmations)
	next := Rect{110, 100, 200, 200}
	unconstrained := winAnimPlacement{}
	assert.Truef(t, p.mayPredict(next, &frame, unconstrained, 0.5), "two confirmations allow prediction before 90 percent progress")
	assert.Falsef(t, p.mayPredict(next, &frame, unconstrained, 0.95), "prediction is not allowed near the end")
	// A readback that disagrees with the request resets the policy.
	other := Rect{300, 300, 200, 200}
	p.observe(frame, &other, 0.3)
	assert.Falsef(t, p.confirmations != 0 || p.lastRequest != nil, "a disagreeing readback must reset: %d confirmations", p.confirmations)
}

func TestWinAnimWritePolicyDoesNotPredictAMovingEdgeAtTheBoundary(t *testing.T) {
	screen := Rect{0, 0, 1000, 800}
	placement := winAnimPlacement{screenFrame: screen, constrainToScreen: true}
	p := newWinAnimWritePolicy()
	start := Rect{50, 100, 200, 200}
	p.requested(start)
	p.observe(start, &start, 0.1)
	p.requested(start)
	p.observe(start, &start, 0.2)
	// A left edge moving onto the boundary still needs a readback.
	atEdge := Rect{0, 100, 200, 200}
	assert.Falsef(t, p.mayPredict(atEdge, &start, placement, 0.5), "an edge moving onto the screen boundary must be read back")
	// A stationary edge at the boundary is safe.
	stationary := Rect{0, 100, 200, 200}
	assert.Truef(t, p.mayPredict(stationary, &stationary, placement, 0.5), "a stationary edge on the boundary is safe to predict")
}

func TestWinAnimDisplayTransition(t *testing.T) {
	left := Rect{0, 0, 1000, 800}
	right := Rect{1000, 0, 1000, 800}
	displays := []Rect{left, right}
	{
		d, ok := winAnimDisplayContaining(Rect{950, 0, 200, 100}, displays)
		assert.Falsef(t, !ok || d != right, "largest overlap should win, got %v", d)
	}
	{
		d, ok := winAnimDisplayContaining(Rect{900, 0, 200, 100}, displays)
		assert.Falsef(t, !ok || d != left, "a tie keeps the first display, got %v", d)
	}
	{
		_, ok := winAnimDisplayContaining(Rect{5000, 0, 10, 10}, displays)
		assert.Falsef(t, ok, "a frame on no display has no display")
	}
	assert.Truef(t, winAnimCrossesDisplays(Rect{100, 0, 100, 100}, Rect{1100, 0, 100, 100}, displays), "a move between displays must cross")
	assert.Falsef(t, winAnimCrossesDisplays(Rect{100, 0, 100, 100}, Rect{300, 0, 100, 100}, displays), "a move within one display must not cross")
	assert.Falsef(t, winAnimCrossesDisplays(Rect{5000, 0, 10, 10}, Rect{100, 0, 100, 100}, displays), "a frame on no display must not cross")
}

func TestWinAnimFrameAnimationFinalFrameIsAppliedBeforeCleanupOnce(t *testing.T) {
	var events []string
	destination := Rect{700, 29, 700, 869}
	animation := newWinAnimFrameAnimation(Rect{}, destination, 0, 0.34, winAnimFrameAnimationConfig{
		write: func(Rect, float64) bool { events = append(events, "tick"); return true },
		finalize: func(frame Rect) {
			assert.Equalf(t, destination, frame, "finalize frame = %v, want %v", frame, destination)
			events = append(events, "final")
		},
		cleanup:    func() { events = append(events, "cleanup") },
		completion: func(Rect) { events = append(events, "completion") },
	})
	animation.tick(0.1)
	animation.tick(0.5)
	animation.finish()
	want := []string{"tick", "final", "cleanup", "completion"}
	require.Lenf(t, events, len(want), "events = %v, want %v", events, want)
	for i := range want {
		require.Equalf(t, want[i], events[i], "events = %v, want %v", events, want)
	}
}

func TestWinAnimFrameAnimationCancellationDoesNotWriteTheDestination(t *testing.T) {
	var events []string
	animation := newWinAnimFrameAnimation(Rect{}, Rect{0, 0, 100, 100}, 0, 0.34, winAnimFrameAnimationConfig{
		write:    func(Rect, float64) bool { return true },
		finalize: func(Rect) { events = append(events, "final") },
		cleanup:  func() { events = append(events, "cleanup") },
		completion: func(Rect) {
			events = append(events, "completion")
		},
	})
	animation.cancel()
	animation.finish()
	assert.Falsef(t, len(events) != 1 || events[0] != "cleanup", "events = %v, want [cleanup]", events)
}

func TestWinAnimFrameAnimationLinearStepsOffsetsAndRollback(t *testing.T) {
	linear := func(p float64) float64 { return p }
	var frames []Rect
	offset := winAnimPoint{X: 10, Y: 5}
	applied := true
	var finals []Rect
	a := newWinAnimFrameAnimation(Rect{0, 0, 100, 100}, Rect{100, 0, 200, 100}, 0, 1, winAnimFrameAnimationConfig{
		curve:         linear,
		offset:        func() winAnimPoint { return offset },
		didApplyFrame: func() bool { return applied },
		write: func(f Rect, _ float64) bool {
			frames = append(frames, f)
			return true
		},
		cleanup:    func() {},
		completion: func(f Rect) { finals = append(finals, f) },
	})
	a.tick(0.25)
	{
		got := frames[0]
		assert.Falsef(t, got.X != 35 || got.Y != 5 || got.Width != 125, "frame at 0.25 = %v, want X 35, Y 5, width 125 (offset applied)", got)
	}
	// A frame the window did not apply is retried: elapsed time is rolled back.
	applied = false
	a.tick(0.5)
	if !winAnimNearly(a.remainingDuration(), 0.75, 1e-9) {
		assert.Failf(t, "test failure", "remaining after a rolled-back frame = %v, want 0.75", a.remainingDuration())
	}
	applied = true
	a.finish()
	assert.Falsef(t, len(finals) != 1 || finals[0] != (Rect{110, 5, 200, 100}), "final = %v, want the destination offset by (10, 5)", finals)
}

func TestWinAnimFrameAnimationCapsElapsedPerTick(t *testing.T) {
	writes := 0
	a := newWinAnimFrameAnimation(Rect{}, Rect{100, 0, 100, 100}, 0, 1, winAnimFrameAnimationConfig{
		curve:                func(p float64) float64 { return p },
		maximumFrameInterval: func() float64 { return 0.01 },
		write:                func(Rect, float64) bool { writes++; return true },
		cleanup:              func() {},
	})
	a.tick(1) // one second of wall time, but one tick may only advance 10 ms
	if writes != 1 || !winAnimNearly(a.elapsed, 0.01, 1e-12) {
		assert.Failf(t, "test failure", "one tick advanced %v with %d writes, want 0.01 and 1", a.elapsed, writes)
	}
}

func TestWinAnimFrameAnimationFinishNotBeforeDelaysFinishing(t *testing.T) {
	writes := 0
	finished := false
	a := newWinAnimFrameAnimation(Rect{}, Rect{100, 0, 100, 100}, 0, 1, winAnimFrameAnimationConfig{
		curve:           func(p float64) float64 { return p },
		finishNotBefore: func() float64 { return 2 },
		write:           func(Rect, float64) bool { writes++; return true },
		cleanup:         func() { finished = true },
	})
	a.tick(1) // progress reaches 1, but the finish waits until 2 s
	if a.isFinished || finished || writes != 1 {
		assert.Failf(t, "test failure", "finished early: isFinished %v, cleanup %v, writes %d", a.isFinished, finished, writes)
	}
	a.tick(2.5)
	assert.Falsef(t, !a.isFinished || !finished, "the animation should finish once finishNotBefore is reached")
}

func TestWinAnimFrameAnimationMaximumDurationFinishesWithoutWriting(t *testing.T) {
	writes := 0
	maximum := 0.5
	finished := false
	a := newWinAnimFrameAnimation(Rect{}, Rect{100, 0, 100, 100}, 0, 1, winAnimFrameAnimationConfig{
		maximumDuration: &maximum,
		write:           func(Rect, float64) bool { writes++; return true },
		cleanup:         func() { finished = true },
	})
	a.tick(0.6)
	assert.Falsef(t, writes != 0 || !finished, "writes = %d, finished = %v; want 0, true", writes, finished)
}
