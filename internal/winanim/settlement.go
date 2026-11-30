package winanim

import (
	"math"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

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

// settlementKind is the case of WindowAnimationSettlement.Decision.
type settlementKind int

const (
	SettlementWaiting settlementKind = iota
	SettlementRetrySize
	SettlementRetrySizeAt
	SettlementAlign
	SettlementComplete
	SettlementFailed
)

// settlementDecision ports WindowAnimationSettlement.Decision. frame is the
// payload of align and complete, and position the payload of retrySizeAt.
type settlementDecision struct {
	kind     settlementKind
	frame    geometry.Rect
	position Point
}

// alignment ports WindowAnimationSettlement.Alignment: a position correction
// that animates from the observed frame to its target.
type alignment struct {
	origin, target geometry.Rect
	duration       float64
	velocity       Point
	elapsed        float64
	lastTick       float64
	expected       geometry.Rect
}

// alignmentRequest is the last frame written for alignment, with the frame
// observed when it was written. A readback must corroborate both.
type alignmentRequest struct {
	frame, observed geometry.Rect
}

// settlement ports WindowAnimationSettlement. Use newSettlement: the
// zero value has no alignment tolerance, which upstream sets to 1 by default.
type settlement struct {
	startedAt                float64
	verificationStartedAt    float64
	previous                 *geometry.Rect
	stableSince              *float64
	sizeRetries              int
	alignment                *alignment
	completionCandidate      *geometry.Rect
	lastAlignmentRequest     *alignmentRequest
	handoff                  *handoffEvidence
	reusedHandoff            bool
	alignmentTolerance       float64
	probeConstrainedPosition bool
}

// settlementOptions holds the optional initializer arguments of upstream
// WindowAnimationSettlement.init. Upstream's default AlignmentTolerance is 1.
type settlementOptions struct {
	// VerifiedFrame is a frame already confirmed for this placement, or nil.
	VerifiedFrame *geometry.Rect
	// AlignmentTolerance is the tolerance for the final comparisons.
	AlignmentTolerance float64
	// Handoff is evidence from the previous animation, or nil.
	Handoff *handoffEvidence
	// ProbeConstrainedPosition enables the probes for a size limited by the screen edge.
	ProbeConstrainedPosition bool
	// InitialSizeRetry counts one size retry as already spent.
	InitialSizeRetry bool
}

// newSettlement ports WindowAnimationSettlement.init.
func newSettlement(startedAt float64, opts settlementOptions) *settlement {
	s := &settlement{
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

// sizeOf returns the size of r, as CGRect.size.
func sizeOf(r geometry.Rect) Size { return Size{Width: r.Width, Height: r.Height} }

func complete(frame geometry.Rect) settlementDecision {
	return settlementDecision{kind: SettlementComplete, frame: frame}
}

func alignDecision(frame geometry.Rect) settlementDecision {
	return settlementDecision{kind: SettlementAlign, frame: frame}
}

func decision(kind settlementKind) settlementDecision {
	return settlementDecision{kind: kind}
}

// Timing, retry and tolerance constants of WindowAnimationSettlement.observe. Times
// are seconds and lengths are points. Each keeps the value upstream uses.
const (
	// SettlementDeadline bounds the whole settlement: resize retries, position
	// motion and final verification all end by this time after the animation starts.
	SettlementDeadline = 1.2
	// VerificationGrace is how long a settlement waits for a late acknowledgment
	// after its last readback before it fails.
	VerificationGrace = 0.2
	// MaxSizeRetries is how many size retries a settlement may spend.
	MaxSizeRetries = 2
	// SizeTolerance is the difference, in points, at or below which two sizes or
	// positions count as the same.
	SizeTolerance = 1
	// QuantizedTolerance is how closely a quantized alignment must corroborate.
	QuantizedTolerance = 0.001
	// RemainderLimit is the largest remaining distance, in points, that is settled
	// with one exact write. The slack absorbs float error.
	RemainderLimit = 1.000001
	// StabilityEpsilon absorbs float error when a stable interval is compared.
	StabilityEpsilon = 0.000001
	// ProbeNudge is the one-point inward move of a constrained-edge probe.
	ProbeNudge = 1
	// RetryStepLimit caps how far one size retry moves the origin, in points.
	RetryStepLimit = 1
	// HandoffMaxAge is how old a handoff sample may be and still continue the
	// previous animation: one frame at 30 Hz.
	HandoffMaxAge = 1.0 / 30
	// MaxAlignmentStep caps how much time one observation advances an alignment,
	// so a late observer does not jump to the end of it: one frame at 30 Hz.
	MaxAlignmentStep = 1.0 / 30
	// MinCorrectionDuration is the shortest animated position correction: one
	// frame at 30 Hz.
	MinCorrectionDuration = 1.0 / 30
	// FirstOrdinaryStep is the time advanced on the first tick of a settled
	// correction that has no size change: one frame at 60 Hz.
	FirstOrdinaryStep = 1.0 / 60
	// LargeCorrectionDistance is the distance, in points, beyond which a
	// size-changing correction takes the longer minimum duration.
	LargeCorrectionDistance = 8
	// LargeCorrectionMinDuration is that longer minimum duration, in seconds.
	LargeCorrectionMinDuration = 0.18
	// SizeCorrectionMaxDuration caps a size-changing correction, in seconds.
	SizeCorrectionMaxDuration = 0.3
	// SizeCorrectionPointsPerSecond divides a size-changing distance into a duration.
	SizeCorrectionPointsPerSecond = 140
	// OrdinaryCorrectionMaxDuration caps a correction with no size change, in seconds.
	OrdinaryCorrectionMaxDuration = 0.12
	// OrdinaryCorrectionPointsPerSecond divides an ordinary distance into a duration.
	OrdinaryCorrectionPointsPerSecond = 700
	// FirstResizeSettle is how long a frame must hold still before the first size
	// retry, so a short in-flight resize response can arrive first.
	FirstResizeSettle = 0.08
	// RetryResizeSettle is the same hold before a later size retry.
	RetryResizeSettle = 0.05
)

// continuation is the motion a handoff carries into a new alignment: its
// velocity, and how long the previous animation has already been running.
type continuation struct {
	velocity Point
	elapsed  float64
}

// observe ports WindowAnimationSettlement.observe(ax:server:destination:placement:origin:at:).
// ax is the AX frame, and server the WindowServer frame or nil.
//
// The stages run in a fixed order. A stage that decides returns at once, so the
// later stages never see the state an earlier one would have changed.
func (s *settlement) observe(ax geometry.Rect, server *geometry.Rect, destination geometry.Rect,
	placement Placement, origin geometry.Rect, now float64) settlementDecision {
	if !(now-s.startedAt < SettlementDeadline) {
		return decision(SettlementFailed)
	}
	if server == nil || !Valid(ax) || !Valid(*server) || !near(ax, *server, SizeTolerance) {
		return s.observeUncorroborated(ax, now)
	}
	sizeDiffers := math.Abs(ax.Width-destination.Width) > SizeTolerance ||
		math.Abs(ax.Height-destination.Height) > SizeTolerance
	if !sizeDiffers && near(ax, destination, s.alignmentTolerance) {
		return complete(ax)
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
	if !(now-s.verificationStartedAt < VerificationGrace) {
		return decision(SettlementFailed)
	}
	if decision, ok := s.probeConstrainedEdge(ax, destination, placement, sizeDiffers, now); ok {
		return decision
	}
	if decision, ok := s.waitForStableFrame(ax, sizeDiffers, now); ok {
		return decision
	}
	aligned := placement.frame(destination, sizeOf(ax), origin, 1)
	if sizeDiffers && s.sizeRetries < MaxSizeRetries {
		aligned = alignedBeforeGrowing(aligned, destination, placement)
	}
	if decision, ok := s.settleSize(ax, aligned, placement, destination, sizeDiffers, now); ok {
		return decision
	}
	return s.approachAligned(ax, aligned, sizeDiffers, now, continuation)
}

// observeUncorroborated handles a readback that AX and WindowServer do not agree on,
// or that is not valid. It drops the observation and fails only after the grace period.
func (s *settlement) observeUncorroborated(ax geometry.Rect, now float64) settlementDecision {
	s.previous = nil
	s.stableSince = nil
	s.completionCandidate = nil
	s.handoff = nil
	if s.alignment != nil {
		s.alignment.lastTick = now
	}
	if now-s.verificationStartedAt < VerificationGrace {
		return decision(SettlementWaiting)
	}
	return decision(SettlementFailed)
}

// acceptQuantizedAlignment accepts a final position that an app quantized, once an
// exact position write has left corroborated geometry unchanged.
func (s *settlement) acceptQuantizedAlignment(ax geometry.Rect, server geometry.Rect, destination geometry.Rect,
	placement Placement, origin geometry.Rect, sizeDiffers bool) (settlementDecision, bool) {
	req := s.lastAlignmentRequest
	if req == nil || (sizeDiffers && s.sizeRetries < MaxSizeRetries) {
		return settlementDecision{}, false
	}
	// Some apps quantize fractional gap coordinates. Accept that result
	// only after an exact final position write leaves corroborated geometry unchanged.
	aligned := placement.frame(destination, sizeOf(ax), origin, 1)
	if near(ax, server, QuantizedTolerance) && near(ax, req.observed, QuantizedTolerance) &&
		near(req.frame, aligned, QuantizedTolerance) && matchesPixelRoundedFrame(ax, aligned) {
		return complete(ax), true
	}
	return settlementDecision{}, false
}

// reuseHandoff takes over the previous animation's handoff, if it still describes this
// placement and direction. It returns the continuation to use for a new alignment,
// which is zero when there is none.
func (s *settlement) reuseHandoff(ax geometry.Rect, destination geometry.Rect, placement Placement,
	origin geometry.Rect, sizeDiffers bool, now float64) continuation {
	ev := s.handoff
	if ev == nil {
		return continuation{}
	}
	s.handoff = nil
	aligned := placement.frame(destination, sizeOf(ax), origin, 1)
	delta := Point{X: aligned.X - ax.X, Y: aligned.Y - ax.Y}
	sameDirection := delta.X*ev.velocity.X >= 0 && delta.Y*ev.velocity.Y >= 0
	if !(ev.destination == destination && now >= ev.sampledAt && now-ev.sampledAt <= HandoffMaxAge &&
		near(ax, ev.frame, SizeTolerance) && sameDirection) {
		return continuation{}
	}
	s.reusedHandoff = true
	s.previous = new(ax)
	// Earlier intermediate sizes cannot prove that the final
	// resize has finished responding. Keep its full grace period.
	if sizeDiffers {
		s.stableSince = new(swiftMax(s.startedAt, ev.stableSince))
		return continuation{}
	}
	s.stableSince = new(ev.stableSince)
	var continuation continuation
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
func (s *settlement) acceptCompletionCandidate(ax geometry.Rect, destination geometry.Rect,
	placement Placement, origin geometry.Rect, sizeDiffers bool) (settlementDecision, bool) {
	cand := s.completionCandidate
	if cand == nil {
		return settlementDecision{}, false
	}
	s.completionCandidate = nil
	aligned := placement.frame(destination, sizeOf(ax), origin, 1)
	if !sizeDiffers && near(ax, *cand, s.alignmentTolerance) &&
		near(ax, aligned, s.alignmentTolerance) {
		return complete(ax), true
	}
	return settlementDecision{}, false
}

// advanceAlignment moves the running alignment trajectory forward by the time since
// the last observation and requests its next frame. A resize or external move that
// has broken the trajectory restarts observation instead.
func (s *settlement) advanceAlignment(ax geometry.Rect, sizeDiffers bool, now float64) settlementDecision {
	m := s.alignment
	if !near(ax, m.expected, SizeTolerance) {
		// A resize or external move invalidates the trajectory. Recompute
		// from the geometry reported by both AX and WindowServer.
		s.alignment = nil
		s.resetObservation(now)
		return decision(SettlementWaiting)
	}
	m.elapsed += swiftMin(MaxAlignmentStep, swiftMax(0, now-m.lastTick))
	m.lastTick = now
	t := swiftMin(1, m.elapsed/m.duration)
	next := s.alignmentFrame(*m, m.elapsed, sizeOf(ax))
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
func (s *settlement) probeConstrainedEdge(ax geometry.Rect, destination geometry.Rect, placement Placement,
	sizeDiffers bool, now float64) (settlementDecision, bool) {
	if !(sizeDiffers && s.sizeRetries == 0 && s.probeConstrainedPosition && placement.constrainToScreen &&
		math.Abs(ax.X-destination.X) <= SizeTolerance && math.Abs(ax.Y-destination.Y) <= SizeTolerance) {
		return settlementDecision{}, false
	}
	bounds := inset(placement.screenFrame, placement.gap, placement.gap)
	position := Point{X: ax.X, Y: ax.Y}
	if ax.Width > destination.Width+SizeTolerance && ax.EndX() > bounds.EndX()+SizeTolerance {
		position.X -= ProbeNudge
	} else if ax.Height > destination.Height+SizeTolerance && ax.EndY() > bounds.EndY()+SizeTolerance {
		position.Y -= ProbeNudge
	}
	if position == (Point{X: ax.X, Y: ax.Y}) {
		return settlementDecision{}, false
	}
	// Release an edge clamp at the requested origin before waiting
	// for a stable size.
	s.sizeRetries++
	s.resetObservation(now)
	return settlementDecision{kind: SettlementRetrySizeAt, position: position}, true
}

// waitForStableFrame tracks how long the readback has held still. It returns true
// with a waiting decision while the frame has not yet held still long enough.
// A short in-flight resize response gets time to arrive before the next size write.
func (s *settlement) waitForStableFrame(ax geometry.Rect, sizeDiffers bool, now float64) (settlementDecision, bool) {
	if sizeDiffers {
		if !(s.previous != nil && near(*s.previous, ax, SizeTolerance)) {
			s.previous = new(ax)
			s.stableSince = new(now)
			return decision(SettlementWaiting), true
		}
	} else if s.stableSince == nil {
		s.previous = new(ax)
		s.stableSince = new(now)
	}
	stabilityInterval := 0.0
	if sizeDiffers {
		stabilityInterval = RetryResizeSettle
		if s.sizeRetries == 0 {
			stabilityInterval = FirstResizeSettle
		}
	}
	if s.stableSince == nil || !(now-*s.stableSince+StabilityEpsilon >= stabilityInterval) {
		return decision(SettlementWaiting), true
	}
	return settlementDecision{}, false
}

// alignedBeforeGrowing returns aligned with the origin that a resize needs
// first, so the window does not clip at its old origin while it grows. It returns
// aligned unchanged when no such move is needed.
func alignedBeforeGrowing(aligned, destination geometry.Rect, placement Placement) geometry.Rect {
	if position, ok := placement.positionBeforeGrowing(aligned, destination); ok {
		aligned.X = position.X
		aligned.Y = position.Y
	}
	return aligned
}

// settleSize spends the size retries, and completes when a settled size already
// matches its aligned position. It returns false when the position must be approached.
func (s *settlement) settleSize(ax geometry.Rect, aligned geometry.Rect, placement Placement,
	destination geometry.Rect, sizeDiffers bool, now float64) (settlementDecision, bool) {
	if sizeDiffers && s.sizeRetries < MaxSizeRetries {
		if s.sizeRetries == 0 {
			return s.beginFirstSizeRetry(ax, aligned, destination, placement, now), true
		}
		if near(ax, aligned, s.alignmentTolerance) {
			s.sizeRetries++
			s.resetObservation(now)
			return decision(SettlementRetrySize), true
		}
		return settlementDecision{}, false
	}
	if near(ax, aligned, s.alignmentTolerance) {
		return complete(ax), true
	}
	return settlementDecision{}, false
}

// beginFirstSizeRetry spends the first size retry. A small move toward the aligned
// origin may release a temporary edge clamp, so it counts as a size retry, and final
// alignment is left to the motion phase.
func (s *settlement) beginFirstSizeRetry(ax geometry.Rect, aligned geometry.Rect, destination geometry.Rect,
	placement Placement, now float64) settlementDecision {
	s.sizeRetries++
	s.resetObservation(now)
	step := func(current, target float64) float64 {
		return current + swiftMin(RetryStepLimit, swiftMax(-RetryStepLimit, target-current))
	}
	position := Point{X: step(ax.X, aligned.X), Y: step(ax.Y, aligned.Y)}
	if position == (Point{X: ax.X, Y: ax.Y}) && s.probeConstrainedPosition && placement.constrainToScreen {
		// Correct alignment can hide a temporary screen-edge size limit.
		// Try a small inward move before accepting the constrained size.
		bounds := inset(placement.screenFrame, placement.gap, placement.gap)
		if ax.Width > destination.Width+SizeTolerance && ax.Width < bounds.Width-SizeTolerance {
			if ax.EndX() >= bounds.EndX()-SizeTolerance {
				position.X -= ProbeNudge
			} else {
				position.X += ProbeNudge
			}
		} else if ax.Height > destination.Height+SizeTolerance && ax.Height < bounds.Height-SizeTolerance {
			if ax.EndY() >= bounds.EndY()-SizeTolerance {
				position.Y -= ProbeNudge
			} else {
				position.Y += ProbeNudge
			}
		}
	}
	if position == (Point{X: ax.X, Y: ax.Y}) {
		return decision(SettlementRetrySize)
	}
	return settlementDecision{kind: SettlementRetrySizeAt, position: position}
}

// approachAligned starts or continues a position correction toward aligned. A
// remainder of one point or less is written exactly, in one step.
func (s *settlement) approachAligned(ax geometry.Rect, aligned geometry.Rect, sizeDiffers bool, now float64,
	continuation continuation) settlementDecision {
	distance := swiftMax(math.Abs(aligned.X-ax.X), math.Abs(aligned.Y-ax.Y))
	if distance <= RemainderLimit && (!sizeDiffers || (s.probeConstrainedPosition && s.sizeRetries > 0)) {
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
	minimumDuration := MinCorrectionDuration
	if sizeDiffers && distance > LargeCorrectionDistance {
		minimumDuration = LargeCorrectionMinDuration
	}
	// Releasing an edge constraint can require another position correction.
	// Animate that correction from the newly observed frame.
	var duration float64
	if sizeDiffers {
		duration = swiftMin(SizeCorrectionMaxDuration, swiftMax(minimumDuration, distance/SizeCorrectionPointsPerSecond))
	} else {
		duration = swiftMin(OrdinaryCorrectionMaxDuration, swiftMax(minimumDuration, distance/OrdinaryCorrectionPointsPerSecond))
	}
	s.alignment = &alignment{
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
		m.elapsed = swiftMin(MaxAlignmentStep, continuation.elapsed)
		next := s.alignmentFrame(*m, m.elapsed, sizeOf(ax))
		m.expected = next
		if m.elapsed >= m.duration {
			s.alignment = nil
			s.completionCandidate = new(next)
		}
		return s.requestAlignment(next, ax)
	}
	if !sizeDiffers {
		m := s.alignment
		m.elapsed = swiftMin(FirstOrdinaryStep, m.duration)
		next := s.alignmentFrame(*m, m.elapsed, sizeOf(ax))
		m.expected = next
		return s.requestAlignment(next, ax)
	}
	return decision(SettlementWaiting)
}

// requestAlignment ports WindowAnimationSettlement.requestAlignment.
func (s *settlement) requestAlignment(frame, observed geometry.Rect) settlementDecision {
	s.lastAlignmentRequest = &alignmentRequest{frame: frame, observed: observed}
	return alignDecision(frame)
}

// matchesPixelRoundedFrame ports WindowAnimationSettlement.matchesPixelRoundedFrame.
// The actual frame matches the target exactly, or is within half a pixel of it on a
// whole-point or half-point grid, with every component on that grid.
func matchesPixelRoundedFrame(actual, target geometry.Rect) bool {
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
func (s *settlement) alignmentFrame(m alignment, elapsed float64, size Size) geometry.Rect {
	position := func(origin, target, velocity float64) float64 {
		pos, _ := newAxis(origin, target, velocity, m.duration, 0).sample(elapsed)
		return pos
	}
	return geometry.Rect{
		X:      position(m.origin.X, m.target.X, m.velocity.X),
		Y:      position(m.origin.Y, m.target.Y, m.velocity.Y),
		Width:  size.Width,
		Height: size.Height,
	}
}

// resetObservation ports WindowAnimationSettlement.resetObservation.
func (s *settlement) resetObservation(now float64) {
	s.previous = nil
	s.stableSince = nil
	s.verificationStartedAt = now
}

// releasedSnapDecision ports WindowReleasedSnapStability.Decision.
type releasedSnapDecision int

const (
	ReleasedSnapWaiting releasedSnapDecision = iota
	ReleasedSnapReady
	ReleasedSnapTimedOut
)

// releasedSnapStability ports WindowReleasedSnapStability. It waits for a
// released snap's WindowServer frame to agree with AX and stop moving.
type releasedSnapStability struct {
	startedAt   float64
	previous    *geometry.Rect
	stableSince *float64
}

// newReleasedSnapStability ports WindowReleasedSnapStability.init.
func newReleasedSnapStability(startedAt float64) *releasedSnapStability {
	return &releasedSnapStability{startedAt: startedAt}
}

// observe ports WindowReleasedSnapStability.observe(ax:server:at:).
func (s *releasedSnapStability) observe(ax geometry.Rect, server *geometry.Rect, now float64) releasedSnapDecision {
	if server != nil && Valid(ax) && Valid(*server) && near(ax, *server, 1) {
		if s.previous != nil && near(*s.previous, *server, 1) {
			if s.stableSince != nil && now-*s.stableSince >= 1.0/30 {
				return ReleasedSnapReady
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
		return ReleasedSnapTimedOut
	}
	return ReleasedSnapWaiting
}

// handoffEvidence ports WindowAnimationHandoff.Evidence: the final geometry
// of a previous animation, with the velocity of its last samples.
type handoffEvidence struct {
	destination geometry.Rect
	frame       geometry.Rect
	sampledAt   float64
	stableSince float64
	velocity    Point
}

// handoffSample is one readback kept by WindowAnimationHandoff.
type handoffSample struct {
	frame             geometry.Rect
	time              float64
	positionConfirmed bool
}

// Handoff ports WindowAnimationHandoff. The zero value is the upstream
// initial state. It samples only the last 80 ms of a previous animation, at most
// three times and no faster than 30 Hz, and keeps the last four readbacks.
type Handoff struct {
	samples     []handoffSample
	lastAttempt *float64
	attempts    int
}

// shouldSample ports WindowAnimationHandoff.shouldSample(at:endingAt:). It records
// the attempt when it returns true.
func (h *Handoff) shouldSample(now, end float64) bool {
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
func (h *Handoff) observe(ax geometry.Rect, server *geometry.Rect, now float64) {
	if !finite(now) || server == nil || !Valid(ax) || !Valid(*server) ||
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
	h.samples = append(h.samples, handoffSample{
		frame: ax, time: now, positionConfirmed: near(ax, *server, 1),
	})
	if len(h.samples) > 4 {
		h.samples = h.samples[1:]
	}
}

// evidence ports WindowAnimationHandoff.evidence(for:at:). It returns nil unless
// three samples over at least 1/30 s end within 1/30 s of now, with the last one
// corroborated by WindowServer.
func (h Handoff) evidence(destination geometry.Rect, now float64) *handoffEvidence {
	n := len(h.samples)
	if n < 3 {
		return nil
	}
	first, last := h.samples[0], h.samples[n-1]
	if !last.positionConfirmed || !(now >= last.time) || !(now-last.time <= 1.0/30) ||
		!(last.time-first.time >= 1.0/30) {
		return nil
	}
	velocity := func(coordinate func(geometry.Rect) float64) float64 {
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
		return swiftMin(140, swiftMax(-140, delta/(last.time-first.time)))
	}
	return &handoffEvidence{
		destination: destination,
		frame:       last.frame,
		sampledAt:   last.time,
		stableSince: first.time,
		velocity: Point{
			X: velocity(func(r geometry.Rect) float64 { return r.X }),
			Y: velocity(func(r geometry.Rect) float64 { return r.Y }),
		},
	}
}
