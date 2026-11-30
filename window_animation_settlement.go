package main

import "math"

// Port of upstream Rectangle/WindowAnimation/WindowAnimationSettlement.swift, which
// holds three types: WindowAnimationSettlement, WindowReleasedSnapStability and
// WindowAnimationHandoff.
//
// Coordinates: AX space (top-left origin, y grows downward). Times are seconds.
// Native reads are parameters: the AX frame, the WindowServer frame (nil when the
// window has no WindowServer entry), and the clock. Nothing here touches a window.
//
// Observations belong to one placement. They never become size hints, and nothing
// here outlives the animation that created it.

// winAnimSettlementKind is the case of WindowAnimationSettlement.Decision.
type winAnimSettlementKind int

const (
	winAnimSettlementWaiting winAnimSettlementKind = iota
	winAnimSettlementRetrySize
	winAnimSettlementRetrySizeAt
	winAnimSettlementAlign
	winAnimSettlementComplete
	winAnimSettlementFailed
)

// winAnimSettlementDecision ports WindowAnimationSettlement.Decision. frame is the
// payload of align and complete, and position the payload of retrySizeAt.
type winAnimSettlementDecision struct {
	kind     winAnimSettlementKind
	frame    Rect
	position winAnimPoint
}

// winAnimAlignment ports WindowAnimationSettlement.Alignment: a position correction
// that animates from the observed frame to its target.
type winAnimAlignment struct {
	origin, target Rect
	duration       float64
	velocity       winAnimPoint
	elapsed        float64
	lastTick       float64
	expected       Rect
}

// winAnimAlignmentRequest is the last frame written for alignment, with the frame
// observed when it was written. A readback must corroborate both.
type winAnimAlignmentRequest struct {
	frame, observed Rect
}

// winAnimSettlement ports WindowAnimationSettlement. Use newWinAnimSettlement: the
// zero value has no alignment tolerance, which upstream sets to 1 by default.
type winAnimSettlement struct {
	startedAt                float64
	verificationStartedAt    float64
	previous                 *Rect
	stableSince              *float64
	sizeRetries              int
	alignment                *winAnimAlignment
	completionCandidate      *Rect
	lastAlignmentRequest     *winAnimAlignmentRequest
	handoff                  *winAnimHandoffEvidence
	reusedHandoff            bool
	alignmentTolerance       float64
	probeConstrainedPosition bool
}

// winAnimSettlementOptions holds the optional initializer arguments of upstream
// WindowAnimationSettlement.init. Upstream's default AlignmentTolerance is 1.
type winAnimSettlementOptions struct {
	// VerifiedFrame is a frame already confirmed for this placement, or nil.
	VerifiedFrame *Rect
	// AlignmentTolerance is the tolerance for the final comparisons.
	AlignmentTolerance float64
	// Handoff is evidence from the previous animation, or nil.
	Handoff *winAnimHandoffEvidence
	// ProbeConstrainedPosition enables the probes for a size limited by the screen edge.
	ProbeConstrainedPosition bool
	// InitialSizeRetry counts one size retry as already spent.
	InitialSizeRetry bool
}

// newWinAnimSettlement ports WindowAnimationSettlement.init.
func newWinAnimSettlement(startedAt float64, opts winAnimSettlementOptions) *winAnimSettlement {
	s := &winAnimSettlement{
		startedAt:                startedAt,
		verificationStartedAt:    startedAt,
		alignmentTolerance:       opts.AlignmentTolerance,
		probeConstrainedPosition: opts.ProbeConstrainedPosition,
		handoff:                  opts.Handoff,
	}
	if opts.InitialSizeRetry {
		s.sizeRetries = 1
	}
	if opts.VerifiedFrame != nil {
		s.completionCandidate = new(*opts.VerifiedFrame)
		s.previous = new(*opts.VerifiedFrame)
		s.stableSince = new(startedAt)
	}
	return s
}

// winAnimSizeOf returns the size of r, as CGRect.size.
func winAnimSizeOf(r Rect) winAnimSize { return winAnimSize{Width: r.Width, Height: r.Height} }

func winAnimComplete(frame Rect) winAnimSettlementDecision {
	return winAnimSettlementDecision{kind: winAnimSettlementComplete, frame: frame}
}

func winAnimAlignDecision(frame Rect) winAnimSettlementDecision {
	return winAnimSettlementDecision{kind: winAnimSettlementAlign, frame: frame}
}

func winAnimDecision(kind winAnimSettlementKind) winAnimSettlementDecision {
	return winAnimSettlementDecision{kind: kind}
}

// Timing, retry and tolerance constants of WindowAnimationSettlement.observe. Times
// are seconds and lengths are points. Each keeps the value upstream uses.
const (
	// winAnimSettlementDeadline bounds the whole settlement: resize retries, position
	// motion and final verification all end by this time after the animation starts.
	winAnimSettlementDeadline = 1.2
	// winAnimVerificationGrace is how long a settlement waits for a late acknowledgment
	// after its last readback before it fails.
	winAnimVerificationGrace = 0.2
	// winAnimMaxSizeRetries is how many size retries a settlement may spend.
	winAnimMaxSizeRetries = 2
	// winAnimSizeTolerance is the difference, in points, at or below which two sizes or
	// positions count as the same.
	winAnimSizeTolerance = 1
	// winAnimQuantizedTolerance is how closely a quantized alignment must corroborate.
	winAnimQuantizedTolerance = 0.001
	// winAnimRemainderLimit is the largest remaining distance, in points, that is settled
	// with one exact write. The slack absorbs float error.
	winAnimRemainderLimit = 1.000001
	// winAnimStabilityEpsilon absorbs float error when a stable interval is compared.
	winAnimStabilityEpsilon = 0.000001
	// winAnimProbeNudge is the one-point inward move of a constrained-edge probe.
	winAnimProbeNudge = 1
	// winAnimRetryStepLimit caps how far one size retry moves the origin, in points.
	winAnimRetryStepLimit = 1
	// winAnimHandoffMaxAge is how old a handoff sample may be and still continue the
	// previous animation: one frame at 30 Hz.
	winAnimHandoffMaxAge = 1.0 / 30
	// winAnimMaxAlignmentStep caps how much time one observation advances an alignment,
	// so a late observer does not jump to the end of it: one frame at 30 Hz.
	winAnimMaxAlignmentStep = 1.0 / 30
	// winAnimMinCorrectionDuration is the shortest animated position correction: one
	// frame at 30 Hz.
	winAnimMinCorrectionDuration = 1.0 / 30
	// winAnimFirstOrdinaryStep is the time advanced on the first tick of a settled
	// correction that has no size change: one frame at 60 Hz.
	winAnimFirstOrdinaryStep = 1.0 / 60
	// winAnimLargeCorrectionDistance is the distance, in points, beyond which a
	// size-changing correction takes the longer minimum duration.
	winAnimLargeCorrectionDistance = 8
	// winAnimLargeCorrectionMinDuration is that longer minimum duration, in seconds.
	winAnimLargeCorrectionMinDuration = 0.18
	// winAnimSizeCorrectionMaxDuration caps a size-changing correction, in seconds.
	winAnimSizeCorrectionMaxDuration = 0.3
	// winAnimSizeCorrectionPointsPerSecond divides a size-changing distance into a duration.
	winAnimSizeCorrectionPointsPerSecond = 140
	// winAnimOrdinaryCorrectionMaxDuration caps a correction with no size change, in seconds.
	winAnimOrdinaryCorrectionMaxDuration = 0.12
	// winAnimOrdinaryCorrectionPointsPerSecond divides an ordinary distance into a duration.
	winAnimOrdinaryCorrectionPointsPerSecond = 700
	// winAnimFirstResizeSettle is how long a frame must hold still before the first size
	// retry, so a short in-flight resize response can arrive first.
	winAnimFirstResizeSettle = 0.08
	// winAnimRetryResizeSettle is the same hold before a later size retry.
	winAnimRetryResizeSettle = 0.05
)

// winAnimContinuation is the motion a handoff carries into a new alignment: its
// velocity, and how long the previous animation has already been running.
type winAnimContinuation struct {
	velocity winAnimPoint
	elapsed  float64
}

// observe ports WindowAnimationSettlement.observe(ax:server:destination:placement:origin:at:).
// ax is the AX frame, and server the WindowServer frame or nil.
//
// The stages run in a fixed order. A stage that decides returns at once, so the
// later stages never see the state an earlier one would have changed.
func (s *winAnimSettlement) observe(ax Rect, server *Rect, destination Rect,
	placement winAnimPlacement, origin Rect, now float64) winAnimSettlementDecision {
	if !(now-s.startedAt < winAnimSettlementDeadline) {
		return winAnimDecision(winAnimSettlementFailed)
	}
	if server == nil || !winAnimValid(ax) || !winAnimValid(*server) || !winAnimNear(ax, *server, winAnimSizeTolerance) {
		return s.observeUncorroborated(ax, now)
	}
	sizeDiffers := math.Abs(ax.Width-destination.Width) > winAnimSizeTolerance ||
		math.Abs(ax.Height-destination.Height) > winAnimSizeTolerance
	if !sizeDiffers && winAnimNear(ax, destination, s.alignmentTolerance) {
		return winAnimComplete(ax)
	}
	if decision, ok := s.acceptQuantizedAlignment(ax, *server, destination, placement, origin, sizeDiffers); ok {
		return decision
	}
	continuation := s.reuseHandoff(ax, destination, placement, origin, sizeDiffers, now)
	if decision, ok := s.acceptCompletionCandidate(ax, destination, placement, origin, sizeDiffers); ok {
		return decision
	}
	if s.alignment != nil {
		return s.advanceAlignment(ax, sizeDiffers, now)
	}
	if !(now-s.verificationStartedAt < winAnimVerificationGrace) {
		return winAnimDecision(winAnimSettlementFailed)
	}
	if decision, ok := s.probeConstrainedEdge(ax, destination, placement, sizeDiffers, now); ok {
		return decision
	}
	if decision, ok := s.waitForStableFrame(ax, sizeDiffers, now); ok {
		return decision
	}
	aligned := placement.frame(destination, winAnimSizeOf(ax), origin, 1)
	if sizeDiffers && s.sizeRetries < winAnimMaxSizeRetries {
		aligned = winAnimAlignedBeforeGrowing(aligned, destination, placement)
	}
	if decision, ok := s.settleSize(ax, aligned, placement, destination, sizeDiffers, now); ok {
		return decision
	}
	return s.approachAligned(ax, aligned, sizeDiffers, now, continuation)
}

// observeUncorroborated handles a readback that AX and WindowServer do not agree on,
// or that is not valid. It drops the observation and fails only after the grace period.
func (s *winAnimSettlement) observeUncorroborated(ax Rect, now float64) winAnimSettlementDecision {
	s.previous = nil
	s.stableSince = nil
	s.completionCandidate = nil
	s.handoff = nil
	if s.alignment != nil {
		s.alignment.lastTick = now
	}
	if now-s.verificationStartedAt < winAnimVerificationGrace {
		return winAnimDecision(winAnimSettlementWaiting)
	}
	return winAnimDecision(winAnimSettlementFailed)
}

// acceptQuantizedAlignment accepts a final position that an app quantized, once an
// exact position write has left corroborated geometry unchanged.
func (s *winAnimSettlement) acceptQuantizedAlignment(ax Rect, server Rect, destination Rect,
	placement winAnimPlacement, origin Rect, sizeDiffers bool) (winAnimSettlementDecision, bool) {
	req := s.lastAlignmentRequest
	if req == nil || (sizeDiffers && s.sizeRetries < winAnimMaxSizeRetries) {
		return winAnimSettlementDecision{}, false
	}
	// Some apps quantize fractional gap coordinates. Accept that result
	// only after an exact final position write leaves corroborated geometry unchanged.
	aligned := placement.frame(destination, winAnimSizeOf(ax), origin, 1)
	if winAnimNear(ax, server, winAnimQuantizedTolerance) && winAnimNear(ax, req.observed, winAnimQuantizedTolerance) &&
		winAnimNear(req.frame, aligned, winAnimQuantizedTolerance) && winAnimMatchesPixelRoundedFrame(ax, aligned) {
		return winAnimComplete(ax), true
	}
	return winAnimSettlementDecision{}, false
}

// reuseHandoff takes over the previous animation's handoff, if it still describes this
// placement and direction. It returns the continuation to use for a new alignment,
// which is zero when there is none.
func (s *winAnimSettlement) reuseHandoff(ax Rect, destination Rect, placement winAnimPlacement,
	origin Rect, sizeDiffers bool, now float64) winAnimContinuation {
	ev := s.handoff
	if ev == nil {
		return winAnimContinuation{}
	}
	s.handoff = nil
	aligned := placement.frame(destination, winAnimSizeOf(ax), origin, 1)
	delta := winAnimPoint{X: aligned.X - ax.X, Y: aligned.Y - ax.Y}
	sameDirection := delta.X*ev.velocity.X >= 0 && delta.Y*ev.velocity.Y >= 0
	if !(ev.destination == destination && now >= ev.sampledAt && now-ev.sampledAt <= winAnimHandoffMaxAge &&
		winAnimNear(ax, ev.frame, winAnimSizeTolerance) && sameDirection) {
		return winAnimContinuation{}
	}
	s.reusedHandoff = true
	s.previous = new(ax)
	// Earlier intermediate sizes cannot prove that the final
	// resize has finished responding. Keep its full grace period.
	if sizeDiffers {
		s.stableSince = new(winAnimMax(s.startedAt, ev.stableSince))
		return winAnimContinuation{}
	}
	s.stableSince = new(ev.stableSince)
	var continuation winAnimContinuation
	if delta.X*ev.velocity.X > 0 {
		continuation.velocity.X = ev.velocity.X
	}
	if delta.Y*ev.velocity.Y > 0 {
		continuation.velocity.Y = ev.velocity.Y
	}
	continuation.elapsed = now - ev.sampledAt
	return continuation
}

// acceptCompletionCandidate reuses the final readback from an earlier alignment, but
// only when a fresh AX reading still confirms the requested size and aligned position.
func (s *winAnimSettlement) acceptCompletionCandidate(ax Rect, destination Rect,
	placement winAnimPlacement, origin Rect, sizeDiffers bool) (winAnimSettlementDecision, bool) {
	cand := s.completionCandidate
	if cand == nil {
		return winAnimSettlementDecision{}, false
	}
	s.completionCandidate = nil
	aligned := placement.frame(destination, winAnimSizeOf(ax), origin, 1)
	if !sizeDiffers && winAnimNear(ax, *cand, s.alignmentTolerance) &&
		winAnimNear(ax, aligned, s.alignmentTolerance) {
		return winAnimComplete(ax), true
	}
	return winAnimSettlementDecision{}, false
}

// advanceAlignment moves the running alignment trajectory forward by the time since
// the last observation and requests its next frame. A resize or external move that
// has broken the trajectory restarts observation instead.
func (s *winAnimSettlement) advanceAlignment(ax Rect, sizeDiffers bool, now float64) winAnimSettlementDecision {
	m := s.alignment
	if !winAnimNear(ax, m.expected, winAnimSizeTolerance) {
		// A resize or external move invalidates the trajectory. Recompute
		// from the geometry reported by both AX and WindowServer.
		s.alignment = nil
		s.resetObservation(now)
		return winAnimDecision(winAnimSettlementWaiting)
	}
	m.elapsed += winAnimMin(winAnimMaxAlignmentStep, winAnimMax(0, now-m.lastTick))
	m.lastTick = now
	t := winAnimMin(1, m.elapsed/m.duration)
	next := s.alignmentFrame(*m, m.elapsed, winAnimSizeOf(ax))
	m.expected = next
	if t >= 1 {
		s.alignment = nil
	}
	s.resetObservation(now)
	if t >= 1 && !sizeDiffers {
		s.completionCandidate = new(next)
	}
	return s.requestAlignment(next, ax)
}

// probeConstrainedEdge handles a size that may be limited by the screen edge. It nudges
// the window one point inward, to release the clamp, before the size is accepted.
// This probe does not establish a minimum size.
func (s *winAnimSettlement) probeConstrainedEdge(ax Rect, destination Rect, placement winAnimPlacement,
	sizeDiffers bool, now float64) (winAnimSettlementDecision, bool) {
	if !(sizeDiffers && s.sizeRetries == 0 && s.probeConstrainedPosition && placement.constrainToScreen &&
		math.Abs(ax.X-destination.X) <= winAnimSizeTolerance && math.Abs(ax.Y-destination.Y) <= winAnimSizeTolerance) {
		return winAnimSettlementDecision{}, false
	}
	bounds := winAnimInset(placement.screenFrame, placement.gap, placement.gap)
	position := winAnimPoint{X: ax.X, Y: ax.Y}
	if ax.Width > destination.Width+winAnimSizeTolerance && ax.maxX() > bounds.maxX()+winAnimSizeTolerance {
		position.X -= winAnimProbeNudge
	} else if ax.Height > destination.Height+winAnimSizeTolerance && ax.maxY() > bounds.maxY()+winAnimSizeTolerance {
		position.Y -= winAnimProbeNudge
	}
	if position == (winAnimPoint{X: ax.X, Y: ax.Y}) {
		return winAnimSettlementDecision{}, false
	}
	// Release an edge clamp at the requested origin before waiting
	// for a stable size.
	s.sizeRetries++
	s.resetObservation(now)
	return winAnimSettlementDecision{kind: winAnimSettlementRetrySizeAt, position: position}, true
}

// waitForStableFrame tracks how long the readback has held still. It returns true
// with a waiting decision while the frame has not yet held still long enough.
// A short in-flight resize response gets time to arrive before the next size write.
func (s *winAnimSettlement) waitForStableFrame(ax Rect, sizeDiffers bool, now float64) (winAnimSettlementDecision, bool) {
	if sizeDiffers {
		if !(s.previous != nil && winAnimNear(*s.previous, ax, winAnimSizeTolerance)) {
			s.previous = new(ax)
			s.stableSince = new(now)
			return winAnimDecision(winAnimSettlementWaiting), true
		}
	} else if s.stableSince == nil {
		s.previous = new(ax)
		s.stableSince = new(now)
	}
	stabilityInterval := 0.0
	if sizeDiffers {
		stabilityInterval = winAnimRetryResizeSettle
		if s.sizeRetries == 0 {
			stabilityInterval = winAnimFirstResizeSettle
		}
	}
	if s.stableSince == nil || !(now-*s.stableSince+winAnimStabilityEpsilon >= stabilityInterval) {
		return winAnimDecision(winAnimSettlementWaiting), true
	}
	return winAnimSettlementDecision{}, false
}

// winAnimAlignedBeforeGrowing returns aligned with the origin that a resize needs
// first, so the window does not clip at its old origin while it grows. It returns
// aligned unchanged when no such move is needed.
func winAnimAlignedBeforeGrowing(aligned, destination Rect, placement winAnimPlacement) Rect {
	if position, ok := placement.positionBeforeGrowing(aligned, destination); ok {
		aligned.X = position.X
		aligned.Y = position.Y
	}
	return aligned
}

// settleSize spends the size retries, and completes when a settled size already
// matches its aligned position. It returns false when the position must be approached.
func (s *winAnimSettlement) settleSize(ax Rect, aligned Rect, placement winAnimPlacement,
	destination Rect, sizeDiffers bool, now float64) (winAnimSettlementDecision, bool) {
	if sizeDiffers && s.sizeRetries < winAnimMaxSizeRetries {
		if s.sizeRetries == 0 {
			return s.beginFirstSizeRetry(ax, aligned, destination, placement, now), true
		}
		if winAnimNear(ax, aligned, s.alignmentTolerance) {
			s.sizeRetries++
			s.resetObservation(now)
			return winAnimDecision(winAnimSettlementRetrySize), true
		}
		return winAnimSettlementDecision{}, false
	}
	if winAnimNear(ax, aligned, s.alignmentTolerance) {
		return winAnimComplete(ax), true
	}
	return winAnimSettlementDecision{}, false
}

// beginFirstSizeRetry spends the first size retry. A small move toward the aligned
// origin may release a temporary edge clamp, so it counts as a size retry, and final
// alignment is left to the motion phase.
func (s *winAnimSettlement) beginFirstSizeRetry(ax Rect, aligned Rect, destination Rect,
	placement winAnimPlacement, now float64) winAnimSettlementDecision {
	s.sizeRetries++
	s.resetObservation(now)
	step := func(current, target float64) float64 {
		return current + winAnimMin(winAnimRetryStepLimit, winAnimMax(-winAnimRetryStepLimit, target-current))
	}
	position := winAnimPoint{X: step(ax.X, aligned.X), Y: step(ax.Y, aligned.Y)}
	if position == (winAnimPoint{X: ax.X, Y: ax.Y}) && s.probeConstrainedPosition && placement.constrainToScreen {
		// Correct alignment can hide a temporary screen-edge size limit.
		// Try a small inward move before accepting the constrained size.
		bounds := winAnimInset(placement.screenFrame, placement.gap, placement.gap)
		if ax.Width > destination.Width+winAnimSizeTolerance && ax.Width < bounds.Width-winAnimSizeTolerance {
			if ax.maxX() >= bounds.maxX()-winAnimSizeTolerance {
				position.X -= winAnimProbeNudge
			} else {
				position.X += winAnimProbeNudge
			}
		} else if ax.Height > destination.Height+winAnimSizeTolerance && ax.Height < bounds.Height-winAnimSizeTolerance {
			if ax.maxY() >= bounds.maxY()-winAnimSizeTolerance {
				position.Y -= winAnimProbeNudge
			} else {
				position.Y += winAnimProbeNudge
			}
		}
	}
	if position == (winAnimPoint{X: ax.X, Y: ax.Y}) {
		return winAnimDecision(winAnimSettlementRetrySize)
	}
	return winAnimSettlementDecision{kind: winAnimSettlementRetrySizeAt, position: position}
}

// approachAligned starts or continues a position correction toward aligned. A
// remainder of one point or less is written exactly, in one step.
func (s *winAnimSettlement) approachAligned(ax Rect, aligned Rect, sizeDiffers bool, now float64,
	continuation winAnimContinuation) winAnimSettlementDecision {
	distance := winAnimMax(math.Abs(aligned.X-ax.X), math.Abs(aligned.Y-ax.Y))
	if distance <= winAnimRemainderLimit && (!sizeDiffers || (s.probeConstrainedPosition && s.sizeRetries > 0)) {
		// A one-point remainder needs one exact write. Fractional steps
		// may round back to the same pixel and create an idle tail.
		s.resetObservation(now)
		if !sizeDiffers {
			s.completionCandidate = new(aligned)
		}
		return s.requestAlignment(aligned, ax)
	}
	// Preserve the gentle constrained-size recovery. Only an ordinary
	// position residual with no size retries uses the shorter correction.
	minimumDuration := winAnimMinCorrectionDuration
	if sizeDiffers && distance > winAnimLargeCorrectionDistance {
		minimumDuration = winAnimLargeCorrectionMinDuration
	}
	// Releasing an edge constraint can require another position correction.
	// Animate that correction from the newly observed frame.
	var duration float64
	if sizeDiffers {
		duration = winAnimMin(winAnimSizeCorrectionMaxDuration, winAnimMax(minimumDuration, distance/winAnimSizeCorrectionPointsPerSecond))
	} else {
		duration = winAnimMin(winAnimOrdinaryCorrectionMaxDuration, winAnimMax(minimumDuration, distance/winAnimOrdinaryCorrectionPointsPerSecond))
	}
	s.alignment = &winAnimAlignment{
		origin:   ax,
		target:   aligned,
		duration: duration,
		velocity: continuation.velocity,
		lastTick: now,
		expected: ax,
	}
	s.resetObservation(now)
	if continuation.elapsed > 0 {
		m := s.alignment
		m.elapsed = winAnimMin(winAnimMaxAlignmentStep, continuation.elapsed)
		next := s.alignmentFrame(*m, m.elapsed, winAnimSizeOf(ax))
		m.expected = next
		if m.elapsed >= m.duration {
			s.alignment = nil
			s.completionCandidate = new(next)
		}
		return s.requestAlignment(next, ax)
	}
	if !sizeDiffers {
		m := s.alignment
		m.elapsed = winAnimMin(winAnimFirstOrdinaryStep, m.duration)
		next := s.alignmentFrame(*m, m.elapsed, winAnimSizeOf(ax))
		m.expected = next
		return s.requestAlignment(next, ax)
	}
	return winAnimDecision(winAnimSettlementWaiting)
}

// requestAlignment ports WindowAnimationSettlement.requestAlignment.
func (s *winAnimSettlement) requestAlignment(frame, observed Rect) winAnimSettlementDecision {
	s.lastAlignmentRequest = &winAnimAlignmentRequest{frame: frame, observed: observed}
	return winAnimAlignDecision(frame)
}

// winAnimMatchesPixelRoundedFrame ports WindowAnimationSettlement.matchesPixelRoundedFrame.
// The actual frame matches the target exactly, or is within half a pixel of it on a
// whole-point or half-point grid, with every component on that grid.
func winAnimMatchesPixelRoundedFrame(actual, target Rect) bool {
	values := [4]float64{actual.X, actual.Y, actual.Width, actual.Height}
	targets := [4]float64{target.X, target.Y, target.Width, target.Height}
	for _, pixel := range [2]float64{1, 0.5} {
		ok := true
		for i := range values {
			v, t := values[i], targets[i]
			exact := math.Abs(v-t) <= 0.001
			rounded := math.Abs(v-t) <= pixel/2+0.001 &&
				math.Abs(v/pixel-math.Round(v/pixel)) <= 0.001
			if !(exact || rounded) {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}

// alignmentFrame ports WindowAnimationSettlement.alignmentFrame. Each position axis
// follows a WindowKeyboardMotion axis without braking.
func (s *winAnimSettlement) alignmentFrame(m winAnimAlignment, elapsed float64, size winAnimSize) Rect {
	position := func(origin, target, velocity float64) float64 {
		pos, _ := newWinAnimAxis(origin, target, velocity, m.duration, 0).sample(elapsed)
		return pos
	}
	return Rect{
		X:      position(m.origin.X, m.target.X, m.velocity.X),
		Y:      position(m.origin.Y, m.target.Y, m.velocity.Y),
		Width:  size.Width,
		Height: size.Height,
	}
}

// resetObservation ports WindowAnimationSettlement.resetObservation.
func (s *winAnimSettlement) resetObservation(now float64) {
	s.previous = nil
	s.stableSince = nil
	s.verificationStartedAt = now
}

// winAnimReleasedSnapDecision ports WindowReleasedSnapStability.Decision.
type winAnimReleasedSnapDecision int

const (
	winAnimReleasedSnapWaiting winAnimReleasedSnapDecision = iota
	winAnimReleasedSnapReady
	winAnimReleasedSnapTimedOut
)

// winAnimReleasedSnapStability ports WindowReleasedSnapStability. It waits for a
// released snap's WindowServer frame to agree with AX and stop moving.
type winAnimReleasedSnapStability struct {
	startedAt   float64
	previous    *Rect
	stableSince *float64
}

// newWinAnimReleasedSnapStability ports WindowReleasedSnapStability.init.
func newWinAnimReleasedSnapStability(startedAt float64) *winAnimReleasedSnapStability {
	return &winAnimReleasedSnapStability{startedAt: startedAt}
}

// observe ports WindowReleasedSnapStability.observe(ax:server:at:).
func (s *winAnimReleasedSnapStability) observe(ax Rect, server *Rect, now float64) winAnimReleasedSnapDecision {
	if server != nil && winAnimValid(ax) && winAnimValid(*server) && winAnimNear(ax, *server, 1) {
		if s.previous != nil && winAnimNear(*s.previous, *server, 1) {
			if s.stableSince != nil && now-*s.stableSince >= 1.0/30 {
				return winAnimReleasedSnapReady
			}
		} else {
			s.stableSince = new(now)
		}
		s.previous = new(*server)
	} else {
		s.previous = nil
		s.stableSince = nil
	}
	if now-s.startedAt >= 0.15 {
		return winAnimReleasedSnapTimedOut
	}
	return winAnimReleasedSnapWaiting
}

// winAnimHandoffEvidence ports WindowAnimationHandoff.Evidence: the final geometry
// of a previous animation, with the velocity of its last samples.
type winAnimHandoffEvidence struct {
	destination Rect
	frame       Rect
	sampledAt   float64
	stableSince float64
	velocity    winAnimPoint
}

// winAnimHandoffSample is one readback kept by WindowAnimationHandoff.
type winAnimHandoffSample struct {
	frame             Rect
	time              float64
	positionConfirmed bool
}

// winAnimHandoff ports WindowAnimationHandoff. The zero value is the upstream
// initial state. It samples only the last 80 ms of a previous animation, at most
// three times and no faster than 30 Hz, and keeps the last four readbacks.
type winAnimHandoff struct {
	samples     []winAnimHandoffSample
	lastAttempt *float64
	attempts    int
}

// shouldSample ports WindowAnimationHandoff.shouldSample(at:endingAt:). It records
// the attempt when it returns true.
func (h *winAnimHandoff) shouldSample(now, end float64) bool {
	if !(now >= end-0.08 && now < end && h.attempts < 3) {
		return false
	}
	if h.lastAttempt != nil && !(now-*h.lastAttempt >= 1.0/30-0.000001) {
		return false
	}
	h.attempts++
	h.lastAttempt = new(now)
	return true
}

// observe ports WindowAnimationHandoff.observe(ax:server:at:). A missing or
// disagreeing sample, or a gap or size change, starts the window again.
func (h *winAnimHandoff) observe(ax Rect, server *Rect, now float64) {
	if !winAnimFinite(now) || server == nil || !winAnimValid(ax) || !winAnimValid(*server) ||
		!(math.Abs(ax.Width-server.Width) <= 1) || !(math.Abs(ax.Height-server.Height) <= 1) {
		h.samples = h.samples[:0]
		return
	}
	if n := len(h.samples); n > 0 {
		first, last := h.samples[0], h.samples[n-1]
		if now <= last.time || now-last.time > 0.05 ||
			math.Abs(ax.Width-first.frame.Width) > 1 || math.Abs(ax.Height-first.frame.Height) > 1 {
			h.samples = h.samples[:0]
		}
	}
	// Size acknowledgments remain useful while position writes are still
	// in flight. Velocity requires corroborated positions throughout.
	h.samples = append(h.samples, winAnimHandoffSample{
		frame: ax, time: now, positionConfirmed: winAnimNear(ax, *server, 1),
	})
	if len(h.samples) > 4 {
		h.samples = h.samples[1:]
	}
}

// evidence ports WindowAnimationHandoff.evidence(for:at:). It returns nil unless
// three samples over at least 1/30 s end within 1/30 s of now, with the last one
// corroborated by WindowServer.
func (h winAnimHandoff) evidence(destination Rect, now float64) *winAnimHandoffEvidence {
	n := len(h.samples)
	if n < 3 {
		return nil
	}
	first, last := h.samples[0], h.samples[n-1]
	if !last.positionConfirmed || !(now >= last.time) || !(now-last.time <= 1.0/30) ||
		!(last.time-first.time >= 1.0/30) {
		return nil
	}
	velocity := func(coordinate func(Rect) float64) float64 {
		for _, sample := range h.samples {
			if !sample.positionConfirmed {
				return 0
			}
		}
		delta := coordinate(last.frame) - coordinate(first.frame)
		lastMovement := -1
		for i := 0; i+1 < n; i++ {
			if coordinate(h.samples[i].frame) != coordinate(h.samples[i+1].frame) {
				lastMovement = i
			}
		}
		if lastMovement < 0 || !(last.time-h.samples[lastMovement+1].time <= 1.0/30) {
			return 0
		}
		for i := 0; i+1 < n; i++ {
			if !((coordinate(h.samples[i+1].frame)-coordinate(h.samples[i].frame))*delta >= 0) {
				return 0
			}
		}
		return winAnimMin(140, winAnimMax(-140, delta/(last.time-first.time)))
	}
	return &winAnimHandoffEvidence{
		destination: destination,
		frame:       last.frame,
		sampledAt:   last.time,
		stableSince: first.time,
		velocity: winAnimPoint{
			X: velocity(func(r Rect) float64 { return r.X }),
			Y: velocity(func(r Rect) float64 { return r.Y }),
		},
	}
}
