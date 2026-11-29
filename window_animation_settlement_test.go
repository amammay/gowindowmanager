package main

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var winAnimSettlementScreen = Rect{0, 0, 1000, 800}

// winAnimSettlementRoundingPlacement mirrors upstream WindowAnimationSettlementRoundingTests.placement(gap:).
func winAnimSettlementRoundingPlacement(gap float64) winAnimPlacement {
	edges := winAnimEdges{Right: true}
	return winAnimPlacement{screenFrame: winAnimSettlementScreen, sharedEdges: &edges, constrainToScreen: true, gap: gap}
}

// winAnimSettlementPlainPlacement has no shared edges, so the aligned frame is the
// requested origin with the actual size, constrained to the screen.
func winAnimSettlementPlainPlacement() winAnimPlacement {
	return winAnimPlacement{screenFrame: winAnimSettlementScreen, constrainToScreen: true}
}

// winAnimSettlementTarget is GapCalculation.applyGaps(CGRect(500, 0, 500, 800),
// sharedEdges: .left, gapSize: gap) in AX space: inset by the full gap on every side,
// then the left edge grows back by half a gap.
func winAnimSettlementTarget(gap float64) Rect {
	half := gap / 2
	r := Rect{500, 0, 500, 800}.insetBy(gap, gap)
	r.X -= half
	r.Width += half
	return r
}

// TestWinAnimSettlementOddGapCompletesAfterOneRoundedPositionWrite ports upstream
// WindowAnimationSettlementRoundingTests.testOddGapCompletesAfterOneRoundedPositionWrite.
func TestWinAnimSettlementOddGapCompletesAfterOneRoundedPositionWrite(t *testing.T) {
	target := winAnimSettlementTarget(7)
	actual := Rect{504, 7, 490, 786}
	p := winAnimSettlementRoundingPlacement(7)
	s := newWinAnimSettlement(0, winAnimSettlementOptions{AlignmentTolerance: 0.001})
	first := s.observe(actual, &actual, target, p, actual, 1.0/60)
	require.Equalf(t, winAnimSettlementKind(winAnimSettlementAlign), first.kind, "first decision = %v, want an exact final position write", first.kind)
	require.Falsef(t, first.frame.X != target.X || first.frame.Y != target.Y, "requested origin = (%v, %v), want (%v, %v)", first.frame.X, first.frame.Y, target.X, target.Y)
	second := s.observe(actual, &actual, target, p, actual, 2.0/60)
	require.Equalf(t, winAnimSettlementKind(winAnimSettlementComplete), second.kind, "second decision = %v, want complete: a rounded placement must not retry", second.kind)
	assert.Equalf(t, actual, second.frame, "achieved = %+v, want %+v", second.frame, actual)
}

// TestWinAnimSettlementFractionalGapAcceptsHalfPointQuantizationAfterExactWrite ports
// testFractionalGapAcceptsHalfPointQuantizationAfterExactWrite.
func TestWinAnimSettlementFractionalGapAcceptsHalfPointQuantizationAfterExactWrite(t *testing.T) {
	target := winAnimSettlementTarget(7.5)
	actual := Rect{504, 7.5, 489, 785}
	p := winAnimSettlementRoundingPlacement(7.5)
	s := newWinAnimSettlement(0, winAnimSettlementOptions{AlignmentTolerance: 0.001})
	s.observe(actual, &actual, target, p, actual, 1.0/60)
	result := s.observe(actual, &actual, target, p, actual, 2.0/60)
	require.Equalf(t, winAnimSettlementKind(winAnimSettlementComplete), result.kind, "decision = %v, want complete", result.kind)
	assert.Equalf(t, actual, result.frame, "achieved = %+v, want %+v", result.frame, actual)
}

// TestWinAnimSettlementExactFractionalPositionIsUsedWhenAppAcceptsIt ports
// testExactFractionalPositionIsUsedWhenAppAcceptsIt.
func TestWinAnimSettlementExactFractionalPositionIsUsedWhenAppAcceptsIt(t *testing.T) {
	target := winAnimSettlementTarget(7)
	before := Rect{504, 7, 490, 786}
	p := winAnimSettlementRoundingPlacement(7)
	s := newWinAnimSettlement(0, winAnimSettlementOptions{AlignmentTolerance: 0.001})
	first := s.observe(before, &before, target, p, before, 1.0/60)
	require.Equalf(t, winAnimSettlementKind(winAnimSettlementAlign), first.kind, "first decision = %v, want exact alignment", first.kind)
	requested := first.frame
	result := s.observe(requested, &requested, target, p, before, 2.0/60)
	require.Equalf(t, winAnimSettlementKind(winAnimSettlementComplete), result.kind, "decision = %v, want complete", result.kind)
	assert.Falsef(t, result.frame.X != target.X || result.frame.Y != target.Y, "achieved origin = (%v, %v), want (%v, %v)", result.frame.X, result.frame.Y, target.X, target.Y)
}

// TestWinAnimSettlementDisagreeingServerGeometryDoesNotEstablishRounding ports
// testDisagreeingServerGeometryDoesNotEstablishRounding.
func TestWinAnimSettlementDisagreeingServerGeometryDoesNotEstablishRounding(t *testing.T) {
	target := winAnimSettlementTarget(7)
	actual := Rect{504, 7, 490, 786}
	p := winAnimSettlementRoundingPlacement(7)
	s := newWinAnimSettlement(0, winAnimSettlementOptions{AlignmentTolerance: 0.001})
	first := s.observe(actual, &actual, target, p, actual, 1.0/60)
	require.Equalf(t, winAnimSettlementKind(winAnimSettlementAlign), first.kind, "first decision = %v, want exact alignment", first.kind)
	requested := first.frame
	result := s.observe(actual, &requested, target, p, actual, 2.0/60)
	assert.NotEqual(t, winAnimSettlementKind(winAnimSettlementComplete), result.kind, "different AX and server positions can still be in flight")
}

// TestWinAnimSettlementIntegerTargetStillRequiresExactPosition ports
// testIntegerTargetStillRequiresExactPosition.
func TestWinAnimSettlementIntegerTargetStillRequiresExactPosition(t *testing.T) {
	target := Rect{503, 7, 490, 786}
	actual := Rect{504, 7, 490, 786}
	p := winAnimSettlementRoundingPlacement(7)
	s := newWinAnimSettlement(0, winAnimSettlementOptions{AlignmentTolerance: 0.001})
	for step := 1; step <= 3; step++ {
		result := s.observe(actual, &actual, target, p, actual, float64(step)/60)
		require.NotEqualf(t, winAnimSettlementKind(winAnimSettlementComplete), result.kind, "step %d: a full-point residual must still be corrected", step)
	}
}

// TestWinAnimSettlementSettledImmediately covers the first branch: the window already
// matches the destination, so no request is written.
func TestWinAnimSettlementSettledImmediately(t *testing.T) {
	dest := Rect{100, 100, 400, 300}
	s := newWinAnimSettlement(0, winAnimSettlementDefaults())
	result := s.observe(dest, &dest, dest, winAnimSettlementPlainPlacement(), dest, 0.05)
	require.Falsef(t, result.kind != winAnimSettlementComplete || result.frame != dest, "decision = %+v, want complete at the destination", result)
}

// TestWinAnimSettlementWaitsForTheAppThenRetriesTheSize covers waiting for a
// stable size, one size retry, and completion once the application agrees.
func TestWinAnimSettlementWaitsForTheAppThenRetriesTheSize(t *testing.T) {
	dest := Rect{0, 0, 400, 300}
	wide := Rect{0, 0, 500, 300}
	p := winAnimSettlementPlainPlacement()
	s := newWinAnimSettlement(0, winAnimSettlementDefaults())

	{
		r := s.observe(wide, &wide, dest, p, wide, 0.1)
		require.Equalf(t, winAnimSettlementKind(winAnimSettlementWaiting), r.kind, "first sample = %v, want waiting for the first readback to be confirmed", r.kind)
	}
	{
		r := s.observe(wide, &wide, dest, p, wide, 0.12)
		require.Equalf(t, winAnimSettlementKind(winAnimSettlementWaiting), r.kind, "inside the 80 ms grace period = %v, want waiting", r.kind)
	}
	{
		r := s.observe(wide, &wide, dest, p, wide, 0.19)
		require.Equalf(t, winAnimSettlementKind(winAnimSettlementRetrySize), r.kind, "after the grace period = %v, want one size retry", r.kind)
	}
	{
		r := s.observe(dest, &dest, dest, p, dest, 0.2)
		require.Falsef(t, r.kind != winAnimSettlementComplete || r.frame != dest, "after the application resized = %+v, want complete", r)
	}
}

// TestWinAnimSettlementConstrainedWindowIsAcceptedAtItsAchievedFrame covers a window
// that keeps a wider minimum width: two size retries are spent, then the achieved
// frame is accepted.
func TestWinAnimSettlementConstrainedWindowIsAcceptedAtItsAchievedFrame(t *testing.T) {
	dest := Rect{0, 0, 400, 300}
	stuck := Rect{0, 0, 600, 300}
	p := winAnimSettlementPlainPlacement()
	s := newWinAnimSettlement(0, winAnimSettlementDefaults())
	steps := []struct {
		at   float64
		want winAnimSettlementKind
	}{
		{0.1, winAnimSettlementWaiting},
		{0.19, winAnimSettlementRetrySize},
		{0.2, winAnimSettlementWaiting},
		{0.28, winAnimSettlementRetrySize},
		{0.29, winAnimSettlementWaiting},
		{0.37, winAnimSettlementComplete},
	}
	for _, step := range steps {
		r := s.observe(stuck, &stuck, dest, p, stuck, step.at)
		require.Equalf(t, step.want, r.kind, "at %v: decision = %v, want %v", step.at, r.kind, step.want)
		assert.Falsef(t, r.kind == winAnimSettlementComplete && r.frame != stuck, "accepted frame = %+v, want the achieved %+v", r.frame, stuck)
	}
}

// TestWinAnimSettlementProbesAnEdgeClampBeforeWaiting covers the constrained-position
// probe: a window clamped by the right screen edge is nudged one point inward first.
func TestWinAnimSettlementProbesAnEdgeClampBeforeWaiting(t *testing.T) {
	dest := Rect{600, 0, 400, 300}
	clamped := Rect{600, 0, 500, 300}
	s := newWinAnimSettlement(0, winAnimSettlementOptions{AlignmentTolerance: 1, ProbeConstrainedPosition: true})
	r := s.observe(clamped, &clamped, dest, winAnimSettlementPlainPlacement(), clamped, 0.1)
	require.Equalf(t, winAnimSettlementKind(winAnimSettlementRetrySizeAt), r.kind, "decision = %v, want a retry at a moved origin", r.kind)
	assert.Equalf(t, winAnimPoint{X: 599, Y: 0}, r.position, "position = %+v, want (599, 0)", r.position)
}

// TestWinAnimSettlementInitialSizeRetryIsAlreadySpent covers the initial size retry:
// with one retry counted, the first corrective write is the second and last one.
func TestWinAnimSettlementInitialSizeRetryIsAlreadySpent(t *testing.T) {
	dest := Rect{0, 0, 400, 300}
	wide := Rect{0, 0, 600, 300}
	p := winAnimSettlementPlainPlacement()
	s := newWinAnimSettlement(0, winAnimSettlementOptions{AlignmentTolerance: 1, InitialSizeRetry: true})
	{
		r := s.observe(wide, &wide, dest, p, wide, 0.1)
		require.Equalf(t, winAnimSettlementKind(winAnimSettlementWaiting), r.kind, "first sample = %v, want waiting", r.kind)
	}
	{
		r := s.observe(wide, &wide, dest, p, wide, 0.19)
		require.Equalf(t, winAnimSettlementKind(winAnimSettlementRetrySize), r.kind, "after the grace period = %v, want the second and last size retry", r.kind)
	}
	{
		r := s.observe(wide, &wide, dest, p, wide, 0.2)
		require.Equalf(t, winAnimSettlementKind(winAnimSettlementWaiting), r.kind, "next sample = %v, want waiting", r.kind)
	}
	{
		r := s.observe(wide, &wide, dest, p, wide, 0.28)
		require.Equalf(t, winAnimSettlementKind(winAnimSettlementComplete), r.kind, "after the spent retries = %v, want complete at the achieved frame", r.kind)
	}
}

// TestWinAnimSettlementWindowDisappearsThenFails covers a window whose WindowServer
// entry is gone: the settlement waits briefly, then fails.
func TestWinAnimSettlementWindowDisappearsThenFails(t *testing.T) {
	dest := Rect{0, 0, 400, 300}
	ax := Rect{10, 0, 400, 300}
	p := winAnimSettlementPlainPlacement()
	s := newWinAnimSettlement(0, winAnimSettlementDefaults())
	{
		r := s.observe(ax, nil, dest, p, ax, 0.1)
		require.Equalf(t, winAnimSettlementKind(winAnimSettlementWaiting), r.kind, "missing server frame at 0.1 = %v, want waiting", r.kind)
	}
	{
		r := s.observe(ax, nil, dest, p, ax, 0.25)
		require.Equalf(t, winAnimSettlementKind(winAnimSettlementFailed), r.kind, "missing server frame at 0.25 = %v, want failed", r.kind)
	}
}

// TestWinAnimSettlementUnstableSizeFailsAfterItsVerificationWindow covers a size that
// keeps changing: the verification window of 0.2 s runs out before it settles.
func TestWinAnimSettlementUnstableSizeFailsAfterItsVerificationWindow(t *testing.T) {
	dest := Rect{0, 0, 400, 300}
	p := winAnimSettlementPlainPlacement()
	s := newWinAnimSettlement(0, winAnimSettlementDefaults())
	widths := []float64{500, 502, 500}
	for i, w := range widths {
		ax := Rect{0, 0, w, 300}
		{
			r := s.observe(ax, &ax, dest, p, ax, 0.05*float64(i+1))
			require.Equalf(t, winAnimSettlementKind(winAnimSettlementWaiting), r.kind, "step %d = %v, want waiting", i, r.kind)
		}
	}
	ax := Rect{0, 0, 500, 300}
	{
		r := s.observe(ax, &ax, dest, p, ax, 0.2)
		require.Equalf(t, winAnimSettlementKind(winAnimSettlementFailed), r.kind, "at 0.2 = %v, want failed", r.kind)
	}
}

// TestWinAnimSettlementDeadlineFailsAtTheSharedDeadline covers the shared deadline:
// every decision fails at or after 1.2 s.
func TestWinAnimSettlementDeadlineFailsAtTheSharedDeadline(t *testing.T) {
	dest := Rect{0, 0, 400, 300}
	ax := Rect{10, 0, 400, 300}
	s := newWinAnimSettlement(0, winAnimSettlementDefaults())
	{
		r := s.observe(ax, &ax, dest, winAnimSettlementPlainPlacement(), ax, 1.2)
		require.Equalf(t, winAnimSettlementKind(winAnimSettlementFailed), r.kind, "at 1.2 = %v, want failed", r.kind)
	}
}

// TestWinAnimSettlementExternalMoveInvalidatesTheTrajectory covers interruption: a
// move by something other than the animation drops the running correction, and the
// next readback starts a new one from the observed frame.
func TestWinAnimSettlementExternalMoveInvalidatesTheTrajectory(t *testing.T) {
	dest := Rect{0, 0, 400, 300}
	start := Rect{10, 0, 400, 300}
	p := winAnimSettlementPlainPlacement()
	s := newWinAnimSettlement(0, winAnimSettlementDefaults())

	first := s.observe(start, &start, dest, p, start, 0.1)
	require.Equalf(t, winAnimSettlementKind(winAnimSettlementAlign), first.kind, "first decision = %v, want align", first.kind)
	require.Falsef(t, math.Abs(first.frame.X-5) > 1e-9, "first aligned X = %v, want 5 (half of a 10-point move at 1/30 s)", first.frame.X)
	moved := Rect{30, 0, 400, 300}
	{
		r := s.observe(moved, &moved, dest, p, start, 0.12)
		require.Equalf(t, winAnimSettlementKind(winAnimSettlementWaiting), r.kind, "external move = %v, want waiting", r.kind)
	}
	r := s.observe(moved, &moved, dest, p, start, 0.14)
	require.Equalf(t, winAnimSettlementKind(winAnimSettlementAlign), r.kind, "after the move settles = %v, want a new align", r.kind)
	assert.Truef(t, r.frame.X > 0 && r.frame.X < 30, "new aligned X = %v, want a step from 30 toward 0", r.frame.X)
}

// TestWinAnimSettlementRepeatedRequestsReplaceTheUnsettledOne follows a window that
// moves exactly where each request asks. Every request replaces the last, and the
// settlement completes at the destination.
func TestWinAnimSettlementRepeatedRequestsReplaceTheUnsettledOne(t *testing.T) {
	dest := Rect{0, 0, 400, 300}
	ax := Rect{10, 0, 400, 300}
	p := winAnimSettlementPlainPlacement()
	s := newWinAnimSettlement(0, winAnimSettlementDefaults())
	now := 0.1
	lastX := math.Inf(1)
	for step := 0; step < 30; step++ {
		r := s.observe(ax, &ax, dest, p, ax, now)
		switch r.kind {
		case winAnimSettlementAlign:
			require.Falsef(t, r.frame.X > lastX || r.frame.X < -1e-9, "step %d: aligned X = %v after %v, want a non-increasing path to 0", step, r.frame.X, lastX)
			lastX = r.frame.X
			ax = r.frame
		case winAnimSettlementComplete:
			require.Falsef(t, math.Abs(r.frame.X-dest.X) > 1 || math.Abs(r.frame.Y-dest.Y) > 1, "complete at %+v, want the destination %+v", r.frame, dest)
			return
		case winAnimSettlementWaiting:
		default:
			require.FailNowf(t, "test failure", "step %d: decision = %v, want align or complete", step, r.kind)
		}
		now += 1.0 / 60
	}
	require.FailNow(t, "settlement did not complete within 30 readbacks")
}

// TestWinAnimSettlementContinuesTheHandoffVelocity covers reuse of the previous
// animation's final geometry: the new correction continues from the sampled frame
// with its velocity instead of restarting from rest.
func TestWinAnimSettlementContinuesTheHandoffVelocity(t *testing.T) {
	dest := Rect{200, 0, 400, 300}
	var h winAnimHandoff
	for i := 0; i < 3; i++ {
		frame := Rect{100 + float64(i), 0, 400, 300}
		h.observe(frame, &frame, 0.9+float64(i)/30)
	}
	ev := h.evidence(dest, 0.9+2.0/30)
	require.NotNil(t, ev, "evidence = nil, want corroborated samples")
	if math.Abs(ev.velocity.X-30) > 1e-6 || ev.velocity.Y != 0 {
		require.FailNowf(t, "test failure", "velocity = %+v, want (30, 0)", ev.velocity)
	}
	now := 0.9 + 2.0/30 + 0.01
	ax := ev.frame
	s := newWinAnimSettlement(0.97, winAnimSettlementOptions{AlignmentTolerance: 1, Handoff: ev})
	r := s.observe(ax, &ax, dest, winAnimSettlementPlainPlacement(), ax, now)
	require.Equalf(t, winAnimSettlementKind(winAnimSettlementAlign), r.kind, "decision = %v, want align", r.kind)
	assert.True(t, s.reusedHandoff, "reusedHandoff = false, want the handoff to be reused")
	assert.Truef(t, r.frame.X > ax.X && r.frame.X < dest.X, "continued X = %v, want a step from %v toward %v", r.frame.X, ax.X, dest.X)
}

// TestWinAnimSettlementRejectsHandoffAgainstItsDirection covers a handoff whose
// velocity opposes the new destination: it is not reused.
func TestWinAnimSettlementRejectsHandoffAgainstItsDirection(t *testing.T) {
	var h winAnimHandoff
	for i := 0; i < 3; i++ {
		frame := Rect{100 + float64(i), 0, 400, 300}
		h.observe(frame, &frame, 0.9+float64(i)/30)
	}
	ev := h.evidence(Rect{0, 0, 400, 300}, 0.9+2.0/30)
	require.NotNil(t, ev, "evidence = nil, want corroborated samples")
	ax := ev.frame
	s := newWinAnimSettlement(0.97, winAnimSettlementOptions{AlignmentTolerance: 1, Handoff: ev})
	s.observe(ax, &ax, Rect{0, 0, 400, 300}, winAnimSettlementPlainPlacement(), ax, 0.98)
	assert.False(t, s.reusedHandoff, "reusedHandoff = true, want the opposing handoff rejected")
}

// TestWinAnimHandoffSamplingWindow covers WindowAnimationHandoff.shouldSample: samples
// come only in the final 80 ms, at most every 1/30 s, and at most three times.
func TestWinAnimHandoffSamplingWindow(t *testing.T) {
	var h winAnimHandoff
	const end = 1.0
	assert.False(t, h.shouldSample(0.91, end), "sampled before the final 80 ms")
	assert.True(t, h.shouldSample(0.92, end), "did not sample at the start of the final 80 ms")
	assert.False(t, h.shouldSample(0.93, end), "sampled again within 1/30 s")
	assert.True(t, h.shouldSample(0.92+1.0/30, end), "did not sample after 1/30 s")
	assert.False(t, h.shouldSample(1.0, end), "sampled at the end")
}

// TestWinAnimHandoffEvidenceNeedsCorroboratedSamples covers the evidence gates: three
// samples, and the last one confirmed by WindowServer.
func TestWinAnimHandoffEvidenceNeedsCorroboratedSamples(t *testing.T) {
	var h winAnimHandoff
	dest := Rect{0, 0, 400, 300}
	for i := 0; i < 2; i++ {
		frame := Rect{float64(i), 0, 400, 300}
		h.observe(frame, &frame, float64(i)/30)
	}
	assert.Nil(t, h.evidence(dest, 1.0/30), "evidence from two samples, want nil")
	frame := Rect{2, 0, 400, 300}
	h.observe(frame, &frame, 2.0/30)
	require.NotNil(t, h.evidence(dest, 2.0/30), "evidence from three corroborated samples = nil")
	other := Rect{2, 0, 300, 300}
	h.observe(Rect{3, 0, 400, 300}, &other, 3.0/30)
	assert.Nil(t, h.evidence(dest, 3.0/30), "evidence with a disagreeing server frame, want nil")
}

// TestWinAnimReleasedSnapStabilityIsReadyAfterAStableFrame covers the ready path: the
// WindowServer frame must agree with AX and hold for at least 1/30 s.
func TestWinAnimReleasedSnapStabilityIsReadyAfterAStableFrame(t *testing.T) {
	frame := Rect{0, 0, 400, 300}
	s := newWinAnimReleasedSnapStability(0)
	{
		r := s.observe(frame, &frame, 0.01)
		require.Equalf(t, winAnimReleasedSnapDecision(winAnimReleasedSnapWaiting), r, "first sample = %v, want waiting", r)
	}
	{
		r := s.observe(frame, &frame, 0.02)
		require.Equalf(t, winAnimReleasedSnapDecision(winAnimReleasedSnapWaiting), r, "held for 10 ms = %v, want waiting", r)
	}
	{
		r := s.observe(frame, &frame, 0.05)
		require.Equalf(t, winAnimReleasedSnapDecision(winAnimReleasedSnapReady), r, "held for 40 ms = %v, want ready", r)
	}
}

// TestWinAnimReleasedSnapStabilityRestartsAfterAMismatch covers the reset: a frame where
// AX and WindowServer disagree clears the stable period.
func TestWinAnimReleasedSnapStabilityRestartsAfterAMismatch(t *testing.T) {
	frame := Rect{0, 0, 400, 300}
	other := Rect{5, 0, 400, 300}
	s := newWinAnimReleasedSnapStability(0)
	s.observe(frame, &frame, 0.01)
	{
		r := s.observe(frame, &other, 0.03)
		require.Equalf(t, winAnimReleasedSnapDecision(winAnimReleasedSnapWaiting), r, "mismatch = %v, want waiting", r)
	}
	{
		r := s.observe(frame, &frame, 0.05)
		require.Equalf(t, winAnimReleasedSnapDecision(winAnimReleasedSnapWaiting), r, "after the mismatch = %v, want waiting for a new stable period", r)
	}
	{
		r := s.observe(frame, &frame, 0.1)
		require.Equalf(t, winAnimReleasedSnapDecision(winAnimReleasedSnapReady), r, "after a new stable period = %v, want ready", r)
	}
}

// TestWinAnimReleasedSnapStabilityTimesOut covers the 150 ms limit.
func TestWinAnimReleasedSnapStabilityTimesOut(t *testing.T) {
	frame := Rect{0, 0, 400, 300}
	s := newWinAnimReleasedSnapStability(0)
	{
		r := s.observe(frame, nil, 0.1)
		require.Equalf(t, winAnimReleasedSnapDecision(winAnimReleasedSnapWaiting), r, "at 0.1 = %v, want waiting", r)
	}
	{
		r := s.observe(frame, nil, 0.15)
		require.Equalf(t, winAnimReleasedSnapDecision(winAnimReleasedSnapTimedOut), r, "at 0.15 = %v, want timed out", r)
	}
}

// winAnimSettlementDefaults returns upstream's default initializer arguments.
func winAnimSettlementDefaults() winAnimSettlementOptions {
	return winAnimSettlementOptions{AlignmentTolerance: 1}
}
