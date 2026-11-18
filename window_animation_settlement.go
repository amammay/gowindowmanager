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
// WindowAnimationSettlement.init. Use winAnimSettlementDefaults for the defaults.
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

// winAnimSettlementDefaults returns upstream's default initializer arguments.
func winAnimSettlementDefaults() winAnimSettlementOptions {
	return winAnimSettlementOptions{AlignmentTolerance: 1}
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
		s.completionCandidate = winAnimRectPtr(*opts.VerifiedFrame)
		s.previous = winAnimRectPtr(*opts.VerifiedFrame)
		s.stableSince = winAnimPtr(startedAt)
	}
	return s
}

// winAnimRectPtr returns a pointer to a copy of r.
func winAnimRectPtr(r Rect) *Rect { return &r }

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

// observe ports WindowAnimationSettlement.observe(ax:server:destination:placement:origin:at:).
// ax is the AX frame, and server the WindowServer frame or nil.
func (s *winAnimSettlement) observe(ax Rect, server *Rect, destination Rect,
	placement winAnimPlacement, origin Rect, now float64) winAnimSettlementDecision {
	// Two bounded resize retries, position motion and final verification
	// share one deadline. A missing acknowledgment also has its own limit.
	if !(now-s.startedAt < 1.2) {
		return winAnimDecision(winAnimSettlementFailed)
	}
	if server == nil || !winAnimValid(ax) || !winAnimValid(*server) || !winAnimNear(ax, *server, 1) {
		s.previous = nil
		s.stableSince = nil
		s.completionCandidate = nil
		s.handoff = nil
		if s.alignment != nil {
			s.alignment.lastTick = now
		}
		if now-s.verificationStartedAt < 0.2 {
			return winAnimDecision(winAnimSettlementWaiting)
		}
		return winAnimDecision(winAnimSettlementFailed)
	}
	sizeDiffers := math.Abs(ax.Width-destination.Width) > 1 || math.Abs(ax.Height-destination.Height) > 1
	if !sizeDiffers && winAnimNear(ax, destination, s.alignmentTolerance) {
		return winAnimComplete(ax)
	}
	if req := s.lastAlignmentRequest; req != nil && (!sizeDiffers || s.sizeRetries >= 2) {
		aligned := placement.frame(destination, winAnimSizeOf(ax), origin, 1)
		// Some apps quantize fractional gap coordinates. Accept that result
		// only after an exact final position write leaves corroborated geometry unchanged.
		if winAnimNear(ax, *server, 0.001) && winAnimNear(ax, req.observed, 0.001) &&
			winAnimNear(req.frame, aligned, 0.001) && winAnimMatchesPixelRoundedFrame(ax, aligned) {
			return winAnimComplete(ax)
		}
	}
	var continuingVelocity winAnimPoint
	var continuationElapsed float64
	if ev := s.handoff; ev != nil {
		s.handoff = nil
		aligned := placement.frame(destination, winAnimSizeOf(ax), origin, 1)
		delta := winAnimPoint{X: aligned.X - ax.X, Y: aligned.Y - ax.Y}
		sameDirection := delta.X*ev.velocity.X >= 0 && delta.Y*ev.velocity.Y >= 0
		if ev.destination == destination && now >= ev.sampledAt && now-ev.sampledAt <= 1.0/30 &&
			winAnimNear(ax, ev.frame, 1) && sameDirection {
			s.reusedHandoff = true
			s.previous = winAnimRectPtr(ax)
			// Earlier intermediate sizes cannot prove that the final
			// resize has finished responding. Keep its full grace period.
			if sizeDiffers {
				s.stableSince = winAnimPtr(winAnimMax(s.startedAt, ev.stableSince))
			} else {
				s.stableSince = winAnimPtr(ev.stableSince)
			}
			if !sizeDiffers {
				continuingVelocity = winAnimPoint{X: 0, Y: 0}
				if delta.X*ev.velocity.X > 0 {
					continuingVelocity.X = ev.velocity.X
				}
				if delta.Y*ev.velocity.Y > 0 {
					continuingVelocity.Y = ev.velocity.Y
				}
				continuationElapsed = now - ev.sampledAt
			}
		}
	}
	if cand := s.completionCandidate; cand != nil {
		s.completionCandidate = nil
		// Reuse the final readback only when a fresh AX/WindowServer pair
		// still confirms the requested size and aligned position.
		aligned := placement.frame(destination, winAnimSizeOf(ax), origin, 1)
		if !sizeDiffers && winAnimNear(ax, *cand, s.alignmentTolerance) &&
			winAnimNear(ax, aligned, s.alignmentTolerance) {
			return winAnimComplete(ax)
		}
	}
	if m := s.alignment; m != nil {
		if !winAnimNear(ax, m.expected, 1) {
			// A resize or external move invalidates the trajectory. Recompute
			// from the geometry reported by both AX and WindowServer.
			s.alignment = nil
			s.resetObservation(now)
			return winAnimDecision(winAnimSettlementWaiting)
		}
		m.elapsed += winAnimMin(1.0/30, winAnimMax(0, now-m.lastTick))
		m.lastTick = now
		t := winAnimMin(1, m.elapsed/m.duration)
		next := s.alignmentFrame(*m, m.elapsed, winAnimSizeOf(ax))
		m.expected = next
		if t >= 1 {
			s.alignment = nil
		}
		s.resetObservation(now)
		if t >= 1 && !sizeDiffers {
			s.completionCandidate = winAnimRectPtr(next)
		}
		return s.requestAlignment(next, ax)
	}
	if !(now-s.verificationStartedAt < 0.2) {
		return winAnimDecision(winAnimSettlementFailed)
	}
	if sizeDiffers && s.sizeRetries == 0 && s.probeConstrainedPosition && placement.constrainToScreen &&
		math.Abs(ax.X-destination.X) <= 1 && math.Abs(ax.Y-destination.Y) <= 1 {
		bounds := winAnimInset(placement.screenFrame, placement.gap, placement.gap)
		position := winAnimPoint{X: ax.X, Y: ax.Y}
		if ax.Width > destination.Width+1 && ax.maxX() > bounds.maxX()+1 {
			position.X -= 1
		} else if ax.Height > destination.Height+1 && ax.maxY() > bounds.maxY()+1 {
			position.Y -= 1
		}
		if position != (winAnimPoint{X: ax.X, Y: ax.Y}) {
			// Release an edge clamp at the requested origin before waiting
			// for a stable size. This probe does not establish a minimum.
			s.sizeRetries++
			s.resetObservation(now)
			return winAnimSettlementDecision{kind: winAnimSettlementRetrySizeAt, position: position}
		}
	}
	if sizeDiffers {
		if !(s.previous != nil && winAnimNear(*s.previous, ax, 1)) {
			s.previous = winAnimRectPtr(ax)
			s.stableSince = winAnimPtr(now)
			return winAnimDecision(winAnimSettlementWaiting)
		}
	} else if s.stableSince == nil {
		s.previous = winAnimRectPtr(ax)
		s.stableSince = winAnimPtr(now)
	}
	// Allow a short in-flight resize response to arrive before issuing
	// another size write or aligning to a temporarily stale width.
	stabilityInterval := 0.0
	if sizeDiffers {
		stabilityInterval = 0.05
		if s.sizeRetries == 0 {
			stabilityInterval = 0.08
		}
	}
	if s.stableSince == nil || !(now-*s.stableSince+0.000001 >= stabilityInterval) {
		return winAnimDecision(winAnimSettlementWaiting)
	}
	aligned := placement.frame(destination, winAnimSizeOf(ax), origin, 1)
	if sizeDiffers && s.sizeRetries < 2 {
		if position, ok := placement.positionBeforeGrowing(aligned, destination); ok {
			aligned.X = position.X
			aligned.Y = position.Y
		}
		if s.sizeRetries == 0 {
			s.sizeRetries++
			s.resetObservation(now)
			// A small move may release a temporary edge clamp. Count it as
			// a size retry and leave final alignment to the motion phase.
			step := func(current, target float64) float64 {
				return current + winAnimMin(1, winAnimMax(-1, target-current))
			}
			position := winAnimPoint{X: step(ax.X, aligned.X), Y: step(ax.Y, aligned.Y)}
			if position == (winAnimPoint{X: ax.X, Y: ax.Y}) && s.probeConstrainedPosition && placement.constrainToScreen {
				// Correct alignment can hide a temporary screen-edge size limit.
				// Try a small inward move before accepting the constrained size.
				bounds := winAnimInset(placement.screenFrame, placement.gap, placement.gap)
				if ax.Width > destination.Width+1 && ax.Width < bounds.Width-1 {
					if ax.maxX() >= bounds.maxX()-1 {
						position.X -= 1
					} else {
						position.X += 1
					}
				} else if ax.Height > destination.Height+1 && ax.Height < bounds.Height-1 {
					if ax.maxY() >= bounds.maxY()-1 {
						position.Y -= 1
					} else {
						position.Y += 1
					}
				}
			}
			if position == (winAnimPoint{X: ax.X, Y: ax.Y}) {
				return winAnimDecision(winAnimSettlementRetrySize)
			}
			return winAnimSettlementDecision{kind: winAnimSettlementRetrySizeAt, position: position}
		}
		if winAnimNear(ax, aligned, s.alignmentTolerance) {
			s.sizeRetries++
			s.resetObservation(now)
			return winAnimDecision(winAnimSettlementRetrySize)
		}
	} else if winAnimNear(ax, aligned, s.alignmentTolerance) {
		return winAnimComplete(ax)
	}
	distance := winAnimMax(math.Abs(aligned.X-ax.X), math.Abs(aligned.Y-ax.Y))
	if distance <= 1.000001 && (!sizeDiffers || (s.probeConstrainedPosition && s.sizeRetries > 0)) {
		// A one-point remainder needs one exact write. Fractional steps
		// may round back to the same pixel and create an idle tail.
		s.resetObservation(now)
		if !sizeDiffers {
			s.completionCandidate = winAnimRectPtr(aligned)
		}
		return s.requestAlignment(aligned, ax)
	}
	// Preserve the gentle constrained-size recovery. Only an ordinary
	// position residual with no size retries uses the shorter correction.
	minimumDuration := 1.0 / 30
	if sizeDiffers && distance > 8 {
		minimumDuration = 0.18
	}
	// Releasing an edge constraint can require another position correction.
	// Animate that correction from the newly observed frame.
	var duration float64
	if sizeDiffers {
		duration = winAnimMin(0.3, winAnimMax(minimumDuration, distance/140))
	} else {
		duration = winAnimMin(0.12, winAnimMax(minimumDuration, distance/700))
	}
	s.alignment = &winAnimAlignment{
		origin:   ax,
		target:   aligned,
		duration: duration,
		velocity: continuingVelocity,
		lastTick: now,
		expected: ax,
	}
	s.resetObservation(now)
	if continuationElapsed > 0 {
		m := s.alignment
		m.elapsed = winAnimMin(1.0/30, continuationElapsed)
		next := s.alignmentFrame(*m, m.elapsed, winAnimSizeOf(ax))
		m.expected = next
		if m.elapsed >= m.duration {
			s.alignment = nil
			s.completionCandidate = winAnimRectPtr(next)
		}
		return s.requestAlignment(next, ax)
	}
	if !sizeDiffers {
		m := s.alignment
		m.elapsed = winAnimMin(1.0/60, m.duration)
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
			s.stableSince = winAnimPtr(now)
		}
		s.previous = winAnimRectPtr(*server)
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
	h.lastAttempt = winAnimPtr(now)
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
