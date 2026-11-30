package main

import (
	"errors"
	"github.com/amammay/gowindowmanager/internal/coop"
)

// Carrying out a planned move: the order of the writes, the settling pass and the
// neighbour history it gathers.

// coopWritePass is one pass of writes. screen is the visible frame the frames are
// compared on, sourceAction and edge name the neighbours' history, and history is
// the update each recorded neighbour takes.
type coopWritePass struct {
	screen       Rect
	sourceAction string
	edge         coop.MovedEdge
	history      coopHistoryUpdate
}

// writes is the write pass of a planned move under the given history update.
func (p *coopApplicationPlan) writes(history coopHistoryUpdate) coopWritePass {
	return coopWritePass{screen: p.screen, sourceAction: p.action, edge: p.movedEdge, history: history}
}

// needsWrites reports whether the focused window or a cooperating one is off its
// planned frame, as upstream's needsApplication does.
func (m *coopMove) needsWrites(p *coopApplicationPlan) bool {
	return coop.FrameNeedsApplication(coop.Rect(m.req.current), coop.Rect(p.focused), coop.Rect(p.screen), coopLayoutTolerance) ||
		m.anyNeedsWrite(p.adjustments, p.screen)
}

// anyNeedsWrite reports whether a planned window, read now, is off its frame.
func (m *coopMove) anyNeedsWrite(adjustments []coopApplicationAdjustment, screen Rect) bool {
	for _, a := range adjustments {
		if coop.FrameNeedsApplication(coop.Rect(m.freshYUp(a.window)), coop.Rect(a.newFrame), coop.Rect(screen), coopLayoutTolerance) {
			return true
		}
	}
	return false
}

// run carries out a planned move and returns the focused window's top-left frame
// after it. Upstream's place: the expanding case writes the neighbours first and
// the focused window after them, and the shrinking case the reverse. Either way a
// settling pass corrects a plan that the applications refused in part. A move that
// needs no writes returns the current frame.
func (m *coopMove) run() (Rect, error) {
	if m.plan == nil || m.achieved {
		return m.rt.flip(m.req.current), nil
	}
	p := m.plan
	if coop.FocusedWindowIsExpanding(coop.Rect(m.req.current), coop.Rect(p.focused), p.axis) {
		m.applyBoth(p.adjustments, true, p.writes(coopHistoryAdvance))
		if corrected, ok := m.correctionAfterCooperating(p); ok {
			p = corrected
			m.applyBoth(p.adjustments, true, p.writes(coopHistoryPreserve))
		}
		if err := m.placeFocused(p.focused, p.screen); err != nil {
			return Rect{}, err
		}
	} else {
		if err := m.placeFocused(p.focused, p.screen); err != nil {
			return Rect{}, err
		}
		m.applyBoth(p.adjustments, false, p.writes(coopHistoryAdvance))
	}
	if err := m.settle(p); err != nil {
		return Rect{}, err
	}
	return m.focusedNow(), nil
}

// focusedNow is the focused window's top-left frame now. When it cannot be read,
// the planned frame stands in for it.
func (m *coopMove) focusedNow() Rect {
	if f, ok := m.req.focused.freshFrame(); ok {
		return f
	}
	if m.plan != nil {
		return m.rt.flip(m.plan.focused)
	}
	return m.rt.flip(m.req.current)
}

// placeFocused writes the focused window to frame, y-up, when it is off it. A
// constrained write is not an error: the caller reads back the frame the window
// took, as upstream's moveWindow result is ignored.
func (m *coopMove) placeFocused(frame, screen Rect) error {
	if !coop.FrameNeedsApplication(coop.Rect(m.freshYUp(m.req.focused)), coop.Rect(frame), coop.Rect(screen), coopLayoutTolerance) {
		return nil
	}
	err := m.req.focused.Apply(m.rt.flip(frame))
	var constrained *constrainedPlacementError
	if err != nil && !errors.As(err, &constrained) {
		return err
	}
	return nil
}

// correctionAfterCooperating ports correctionPlanAfterApplyingCooperatingWindows:
// the cooperating windows as they now stand, with the focused window at its
// planned frame, may call for a different plan.
func (m *coopMove) correctionAfterCooperating(p *coopApplicationPlan) (*coopApplicationPlan, bool) {
	actual := m.actualFrames(p.adjustments)
	correction := coop.CorrectionPlan(coop.CorrectionRequest{
		OldFocusedFrame: coop.Rect(p.oldFocused), RequestedFocusedFrame: coop.Rect(p.requested), PlannedPlan: p.geometry(),
		ScreenFrame: coop.Rect(p.screen), Candidates: p.candidates, ActualFocusedFrame: coop.Rect(p.focused),
		ActualCandidateFramesByID: actual, Axis: p.axis, Tolerance: p.tolerance, LayoutTolerance: coopLayoutTolerance,
		MinimumSize: p.minimum, Options: p.options(),
	})
	if correction == nil {
		return nil, false
	}
	next := p.replacingGeometry(correction)
	return next, next != nil
}

// settle ports settleCooperativeCornerResizeIfNeeded: after the writes, the
// frames the applications accepted may call for a corrected plan, which is
// written in the same order as the plan.
func (m *coopMove) settle(p *coopApplicationPlan) error {
	actualFocused := m.freshYUp(m.req.focused)
	correction := coop.CorrectionPlan(coop.CorrectionRequest{
		OldFocusedFrame: coop.Rect(p.oldFocused), RequestedFocusedFrame: coop.Rect(p.requested), PlannedPlan: p.geometry(),
		ScreenFrame: coop.Rect(p.screen), Candidates: p.candidates, ActualFocusedFrame: coop.Rect(actualFocused),
		ActualCandidateFramesByID: m.actualFrames(p.adjustments), Axis: p.axis, Tolerance: p.tolerance,
		LayoutTolerance: coopLayoutTolerance, MinimumSize: p.minimum, Options: p.options(),
	})
	if correction == nil {
		return nil
	}
	adjustments := adjustmentsFor(correction.Adjustments, adjustmentWindows(p.adjustments))
	if coop.FocusedWindowIsExpanding(coop.Rect(p.oldFocused), correction.FocusedFrame, p.axis) {
		m.applyBoth(adjustments, true, p.writes(coopHistoryPreserve))
		return m.placeFocused(Rect(correction.FocusedFrame), p.screen)
	}
	if err := m.placeFocused(Rect(correction.FocusedFrame), p.screen); err != nil {
		return err
	}
	m.applyBoth(adjustments, false, p.writes(coopHistoryPreserve))
	return nil
}

// actualFrames reads the planned windows now, y-up, keyed by identifier.
func (m *coopMove) actualFrames(adjustments []coopApplicationAdjustment) map[uint32]coop.Rect {
	actual := make(map[uint32]coop.Rect, len(adjustments))
	for _, a := range adjustments {
		actual[a.id] = coop.Rect(m.freshYUp(a.window))
	}
	return actual
}

// applyBoth applies the adjustments of both kinds: the adjacent windows first when
// the focused window is expanding, so that they give up room before it is taken,
// and the matching windows first otherwise.
func (m *coopMove) applyBoth(adjustments []coopApplicationAdjustment, expanding bool, pass coopWritePass) {
	first, second := coop.KindMatchingFocusedFrame, coop.KindAdjacent
	if expanding {
		first, second = second, first
	}
	m.apply(adjustments, first, pass)
	m.apply(adjustments, second, pass)
}

// apply ports CooperativeResizeCoordinator.apply: every adjustment of the given
// kind is written when its window is off the solved frame, and then recorded.
// Write errors are ignored, as upstream's setFrame ignores them.
func (m *coopMove) apply(adjustments []coopApplicationAdjustment, kind coop.AdjustmentKind, pass coopWritePass) {
	for _, a := range adjustments {
		if a.kind != kind {
			continue
		}
		if coop.FrameNeedsApplication(coop.Rect(m.freshYUp(a.window)), coop.Rect(a.newFrame), coop.Rect(pass.screen), coopLayoutTolerance) {
			_ = a.window.writeFrame(m.rt.flip(a.newFrame))
		}
		m.record(a, pass)
	}
}

// record ports recordCooperativeHistory. The focused window's own history is
// recorded by the session when the move ends, which overrides this entry, so it
// is skipped here.
func (m *coopMove) record(a coopApplicationAdjustment, pass coopWritePass) {
	if pass.history == coopHistoryNone || a.id == m.req.focusedID {
		return
	}
	action, ok := coopHistoryActionFor(a.kind, pass.sourceAction, pass.edge)
	if !ok {
		return
	}
	frame, ok := a.window.freshFrame()
	if !ok {
		return
	}
	restore, ok := m.liveFrames[a.id]
	if !ok {
		restore = frame
	}
	m.records = append(m.records, coopNeighbourRecord{
		window:  a.window,
		frame:   frame,
		restore: restore,
		action:  action,
		advance: pass.history == coopHistoryAdvance,
	})
}

// coopHistoryActionFor ports cooperativeHistoryAction: a matching window takes the
// source action, and an adjacent one the action on its far side. ok is false when
// no such action exists.
func coopHistoryActionFor(kind coop.AdjustmentKind, sourceAction string, edge coop.MovedEdge) (string, bool) {
	if kind == coop.KindMatchingFocusedFrame {
		return sourceAction, true
	}
	return coop.AdjacentCycleAction(sourceAction, edge)
}

// adjustmentsFor maps planned adjustments onto their windows. A planned window
// without a handle is dropped, as upstream's compactMap drops it.
func adjustmentsFor(planned []coop.Adjustment, windows map[uint32]coopElement) []coopApplicationAdjustment {
	out := make([]coopApplicationAdjustment, 0, len(planned))
	for _, a := range planned {
		w, ok := windows[a.ID]
		if !ok {
			continue
		}
		out = append(out, coopApplicationAdjustment{id: a.ID, window: w, newFrame: Rect(a.NewFrame), kind: a.Kind})
	}
	return out
}

// adjustmentWindows is the identifier-to-window map of a set of adjustments.
func adjustmentWindows(adjustments []coopApplicationAdjustment) map[uint32]coopElement {
	windows := make(map[uint32]coopElement, len(adjustments))
	for _, a := range adjustments {
		windows[a.id] = a.window
	}
	return windows
}

// geometry is the plan as the planner's correction takes it.
func (p *coopApplicationPlan) geometry() *coop.ResizePlan {
	adjustments := make([]coop.Adjustment, 0, len(p.adjustments))
	for _, a := range p.adjustments {
		adjustments = append(adjustments, coop.Adjustment{ID: a.id, NewFrame: coop.Rect(a.newFrame), Kind: a.kind})
	}
	return &coop.ResizePlan{FocusedFrame: coop.Rect(p.focused), Adjustments: adjustments}
}

// options are the planner options a plan was made with.
func (p *coopApplicationPlan) options() coop.PlanOptions {
	captureTolerance := p.captureTolerance
	movedEdge := p.movedEdge
	discovery := p.discovery
	return coop.PlanOptions{
		FocusedMinimumSize:      p.focusedMinimum,
		GapSize:                 p.gap,
		CaptureTolerance:        &captureTolerance,
		MovedEdgeOverride:       &movedEdge,
		CandidateDiscoveryFrame: coopRectPtr(discovery),
		ActionDescription:       p.description,
	}
}

// replacingGeometry ports CooperativeCornerApplicationPlan.replacingGeometry. It
// returns nil when no planned window remains.
func (p *coopApplicationPlan) replacingGeometry(correction *coop.ResizePlan) *coopApplicationPlan {
	adjustments := adjustmentsFor(correction.Adjustments, adjustmentWindows(p.adjustments))
	if len(adjustments) == 0 {
		return nil
	}
	next := *p
	next.focused = Rect(correction.FocusedFrame)
	next.adjustments = adjustments
	return &next
}
