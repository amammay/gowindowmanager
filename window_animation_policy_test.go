package main

import (
	"testing"
)

func TestWinAnimRequestCancelRunsOnceAndCompleteSuppressesIt(t *testing.T) {
	calls := 0
	r := newWinAnimRequest(func() { calls++ })
	r.cancel()
	r.cancel()
	if calls != 1 {
		t.Errorf("cancellation ran %d times, want 1", calls)
	}
	if r.isCurrent() {
		t.Errorf("a cancelled request is not current")
	}

	calls = 0
	c := newWinAnimRequest(func() { calls++ })
	c.complete()
	c.cancel()
	if calls != 0 {
		t.Errorf("a completed request must not run cancellation, ran %d", calls)
	}
}

func TestWinAnimRequestGeometryChangesAreConsumed(t *testing.T) {
	r := newWinAnimRequest(nil)
	if r.consumeGeometryChange() || r.consumeResizeChange() {
		t.Errorf("a new request has no changes")
	}
	r.geometryChanged(false)
	r.geometryChanged(true)
	r.geometryChanged(false)
	if !r.consumeGeometryChange() || r.consumeGeometryChange() {
		t.Errorf("geometry change should be reported once")
	}
	if !r.consumeResizeChange() || r.consumeResizeChange() {
		t.Errorf("resize change should be reported once")
	}
	if !r.isCurrent() {
		t.Errorf("an uncompleted request is current")
	}
}

func TestWinAnimInterruptionPolicy(t *testing.T) {
	if !winAnimIsMissionControlElement("AXGroup", "mc") {
		t.Errorf("the mc group should be Mission Control")
	}
	if winAnimIsMissionControlElement("AXGroup", "") || winAnimIsMissionControlElement("AXButton", "mc") {
		t.Errorf("an ordinary Dock group must not match")
	}
	pid := int32(42)
	if winAnimShouldCancel(nil, 7) {
		t.Errorf("no activated application must not cancel")
	}
	if winAnimShouldCancel(&pid, 42) {
		t.Errorf("the target staying active must not cancel")
	}
	if !winAnimShouldCancel(&pid, 7) {
		t.Errorf("a different activated application must cancel")
	}
}

func TestWinAnimWritePolicyConfirmsThenPredicts(t *testing.T) {
	p := newWinAnimWritePolicy()
	frame := Rect{100, 100, 200, 200}
	if p.needsVerification() {
		t.Errorf("no request means no verification")
	}
	p.requested(frame)
	if !p.needsVerification() {
		t.Errorf("a new request needs its first readback")
	}
	p.observe(frame, &frame, 0.1)
	if p.confirmations != 1 || p.needsVerification() {
		t.Errorf("first confirmation = %d, needs verification = %v", p.confirmations, p.needsVerification())
	}
	p.observe(frame, &frame, 0.2)
	if p.confirmations != 2 {
		t.Fatalf("confirmations = %d, want 2", p.confirmations)
	}
	next := Rect{110, 100, 200, 200}
	unconstrained := winAnimPlacement{}
	if !p.mayPredict(next, &frame, unconstrained, 0.5) {
		t.Errorf("two confirmations allow prediction before 90 percent progress")
	}
	if p.mayPredict(next, &frame, unconstrained, 0.95) {
		t.Errorf("prediction is not allowed near the end")
	}
	// A readback that disagrees with the request resets the policy.
	other := Rect{300, 300, 200, 200}
	p.observe(frame, &other, 0.3)
	if p.confirmations != 0 || p.lastRequest != nil {
		t.Errorf("a disagreeing readback must reset: %d confirmations", p.confirmations)
	}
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
	if p.mayPredict(atEdge, &start, placement, 0.5) {
		t.Errorf("an edge moving onto the screen boundary must be read back")
	}
	// A stationary edge at the boundary is safe.
	stationary := Rect{0, 100, 200, 200}
	if !p.mayPredict(stationary, &stationary, placement, 0.5) {
		t.Errorf("a stationary edge on the boundary is safe to predict")
	}
}

func TestWinAnimDisplayTransition(t *testing.T) {
	left := Rect{0, 0, 1000, 800}
	right := Rect{1000, 0, 1000, 800}
	displays := []Rect{left, right}
	if d, ok := winAnimDisplayContaining(Rect{950, 0, 200, 100}, displays); !ok || d != right {
		t.Errorf("largest overlap should win, got %v", d)
	}
	if d, ok := winAnimDisplayContaining(Rect{900, 0, 200, 100}, displays); !ok || d != left {
		t.Errorf("a tie keeps the first display, got %v", d)
	}
	if _, ok := winAnimDisplayContaining(Rect{5000, 0, 10, 10}, displays); ok {
		t.Errorf("a frame on no display has no display")
	}
	if !winAnimCrossesDisplays(Rect{100, 0, 100, 100}, Rect{1100, 0, 100, 100}, displays) {
		t.Errorf("a move between displays must cross")
	}
	if winAnimCrossesDisplays(Rect{100, 0, 100, 100}, Rect{300, 0, 100, 100}, displays) {
		t.Errorf("a move within one display must not cross")
	}
	if winAnimCrossesDisplays(Rect{5000, 0, 10, 10}, Rect{100, 0, 100, 100}, displays) {
		t.Errorf("a frame on no display must not cross")
	}
}

func TestWinAnimFrameAnimationFinalFrameIsAppliedBeforeCleanupOnce(t *testing.T) {
	var events []string
	destination := Rect{700, 29, 700, 869}
	animation := newWinAnimFrameAnimation(Rect{}, destination, 0, 0.34, winAnimFrameAnimationConfig{
		write: func(Rect, float64) bool { events = append(events, "tick"); return true },
		finalize: func(frame Rect) {
			if frame != destination {
				t.Errorf("finalize frame = %v, want %v", frame, destination)
			}
			events = append(events, "final")
		},
		cleanup:    func() { events = append(events, "cleanup") },
		completion: func(Rect) { events = append(events, "completion") },
	})
	animation.tick(0.1)
	animation.tick(0.5)
	animation.finish()
	want := []string{"tick", "final", "cleanup", "completion"}
	if len(events) != len(want) {
		t.Fatalf("events = %v, want %v", events, want)
	}
	for i := range want {
		if events[i] != want[i] {
			t.Fatalf("events = %v, want %v", events, want)
		}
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
	if len(events) != 1 || events[0] != "cleanup" {
		t.Errorf("events = %v, want [cleanup]", events)
	}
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
	if got := frames[0]; got.X != 35 || got.Y != 5 || got.Width != 125 {
		t.Errorf("frame at 0.25 = %v, want X 35, Y 5, width 125 (offset applied)", got)
	}
	// A frame the window did not apply is retried: elapsed time is rolled back.
	applied = false
	a.tick(0.5)
	if !winAnimNearly(a.remainingDuration(), 0.75, 1e-9) {
		t.Errorf("remaining after a rolled-back frame = %v, want 0.75", a.remainingDuration())
	}
	applied = true
	a.finish()
	if len(finals) != 1 || finals[0] != (Rect{110, 5, 200, 100}) {
		t.Errorf("final = %v, want the destination offset by (10, 5)", finals)
	}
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
		t.Errorf("one tick advanced %v with %d writes, want 0.01 and 1", a.elapsed, writes)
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
		t.Errorf("finished early: isFinished %v, cleanup %v, writes %d", a.isFinished, finished, writes)
	}
	a.tick(2.5)
	if !a.isFinished || !finished {
		t.Errorf("the animation should finish once finishNotBefore is reached")
	}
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
	if writes != 0 || !finished {
		t.Errorf("writes = %d, finished = %v; want 0, true", writes, finished)
	}
}
