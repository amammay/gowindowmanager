package main

import (
	"errors"
	"math"
)

// This file ports the runtime half of upstream Rectangle's
// CooperativeCornerResize/CooperativeResizeCoordinator.swift: finding the windows
// that cooperate in a move, writing their frames, recording their history, and
// tidying the layout a window leaves behind. The geometry is in
// cooperative_coordinator_geometry.go and cooperative_resize_plan.go.
//
// The runtime depends only on interfaces. The Accessibility windows come from a
// coopWindowSource and a coopElement, and the session history is written through
// the session glue at the bottom of this file, which performWindow calls. Tests
// substitute fakes for both.
//
// Coordinate spaces follow upstream. The planner works in y-up Cocoa space, so
// window frames and display visible frames are flipped with coopFlip (primaryTop
// is the primary display's height) on the way in, and flipped back before a write
// or a history record. History frames are top-left, as the rest of the session
// stores them.
//
// Deviations from upstream are listed on the functions that make them.

// coopLayoutTolerance is the layoutTolerance upstream passes the coordinator.
const coopLayoutTolerance = 4

// coopElement is an Accessibility window the cooperative coordinator reads and
// writes. The historyWindow methods serve the session's history, as Same and
// Close do for every tracked window.
type coopElement interface {
	historyWindow
	// freshFrame reads the window's frame now, in top-left coordinates.
	freshFrame() (Rect, bool)
	// writeFrame sets the window's frame in upstream's setFrame order: size, then
	// position and size. It is not verified.
	writeFrame(frame Rect) error
	// windowID is the CGWindowID of the window, false when none is vended.
	windowID() (uint32, bool)
	// traits reports whether the window can be resized, its minimum size and
	// whether it is a system dialog.
	traits() coopWindowTraits
}

// coopWindowTraits is what the coordinator reads from a window's Accessibility
// attributes. A nil minimumSize is a window that reports none.
type coopWindowTraits struct {
	resizable    bool
	minimumSize  *coopSize
	systemDialog bool
}

// coopLiveWindow is one enumerated window. Frame is the top-left frame when the
// enumeration read it. Window is the handle the caller owns and releases unless a
// history state takes it over.
type coopLiveWindow struct {
	ID          uint32
	Frame       Rect
	Resizable   bool
	MinimumSize *coopSize
	Window      coopElement
}

// coopWindowSource enumerates every eligible window of the running applications.
// It is the native enumeration in production. Upstream's Candidates filter is
// applied by the runtime, not here.
type coopWindowSource interface {
	Windows() ([]coopLiveWindow, error)
}

// coopHistoryUpdate is CooperativeHistoryUpdate: whether a write advances the
// window's action count, keeps it, or records nothing.
type coopHistoryUpdate int

const (
	coopHistoryNone coopHistoryUpdate = iota
	coopHistoryAdvance
	coopHistoryPreserve
)

// coopLastAction is the window's last recorded action, as upstream's
// RectangleAction has it, without the rect the caller already compares. It is nil
// when the window has no action or moved since its last one.
type coopLastAction struct {
	action string
	count  int
}

// coopMoveRequest is WindowMoveRequest in this repo's terms. current, target and
// screen are in y-up space. focused is the window being moved, and focusedID its
// CGWindowID, or 0 when none is vended, which turns cooperation off.
type coopMoveRequest struct {
	focused              coopElement
	focusedID            uint32
	focusedFixed         bool
	focusedMinimum       *coopSize
	action               string
	source               coopSource
	current              Rect
	target               Rect
	screen               Rect
	destinationIsCurrent bool
	last                 *coopLastAction
}

// coopRuntime holds what a move needs from the configuration and the display.
type coopRuntime struct {
	source      coopWindowSource
	cfg         coopGeometryConfig
	switchSides bool
	primaryTop  float64
	minimum     coopSize
}

// coopApplicationAdjustment is CooperativeCornerWindowAdjustment: a planned frame
// for one window, with the window to write it to.
type coopApplicationAdjustment struct {
	id       uint32
	window   coopElement
	newFrame Rect
	kind     coopAdjustmentKind
}

// coopApplicationPlan is CooperativeCornerApplicationPlan. The frames are y-up.
type coopApplicationPlan struct {
	oldFocused, requested, focused, screen Rect
	candidates                             []coopCandidate
	axis                                   int
	tolerance, captureTolerance            float64
	minimum                                coopSize
	focusedMinimum                         *coopSize
	gap                                    float64
	movedEdge                              coopMovedEdge
	action                                 string
	discovery                              Rect
	description                            string
	adjustments                            []coopApplicationAdjustment
}

// coopNeighbourRecord is one history update for a window other than the focused
// one. frame is the window's top-left frame after its write, and restore the frame
// it had before the move, which a new history state keeps as its restore frame.
type coopNeighbourRecord struct {
	window  coopElement
	frame   Rect
	restore Rect
	action  string
	advance bool
}

// coopMove is one window move under cooperative corner resize. plan is nil when
// the window moves alone. The cleanup of the layout the window left still runs
// after such a move, as upstream's cleanUp does.
type coopMove struct {
	rt       *coopRuntime
	req      coopMoveRequest
	plan     *coopApplicationPlan
	achieved bool
	// screenTL is the visible frame of the destination display, top-left.
	screenTL Rect
	// live holds every enumerated handle. The caller releases each one that no
	// history state took over.
	live       []coopLiveWindow
	liveFrames map[uint32]Rect
	records    []coopNeighbourRecord
}

// flip converts between top-left and y-up frames. It is its own inverse.
func (r *coopRuntime) flip(f Rect) Rect { return coopFlip(f, r.primaryTop) }

// windowsOn enumerates the windows and keeps those upstream's Candidates filter
// keeps: an identified, resizable window with a readable frame that intersects
// screen (top-left). The focused window is among them, as in upstream's cleanup.
// The native enumeration applies upstream's isWindow, minimized, full-screen and
// hidden checks. A window whose CGWindowID is unavailable arrives with a derived
// stand-in identifier, as upstream's getWindowId chain gives it; an ID of 0 is skipped.
func (m *coopMove) windowsOn(screen Rect) []coopLiveWindow {
	all, err := m.rt.source.Windows()
	if err != nil {
		return nil
	}
	m.live = append(m.live, all...)
	seen := map[uint32]bool{}
	var out []coopLiveWindow
	for _, w := range all {
		if w.ID == 0 || !w.Resizable || w.Frame.isNull() || !screen.intersects(w.Frame) || seen[w.ID] {
			continue
		}
		seen[w.ID] = true
		if _, ok := m.liveFrames[w.ID]; !ok {
			m.liveFrames[w.ID] = w.Frame
		}
		out = append(out, w)
	}
	return out
}

// freshYUp reads a window's frame now, in y-up space. A window whose frame cannot
// be read has a null frame, which the planner treats as unknown, as upstream's
// element.frame does.
func (m *coopMove) freshYUp(w coopElement) Rect {
	f, ok := w.freshFrame()
	if !ok {
		return coopNullRect()
	}
	return m.rt.flip(f)
}

// beginMove starts a move, planning for other windows to cooperate in it where
// they can. It ports CooperativeResizeCoordinator.beginMove together with its
// cooperativeCornerResizePlan, and it returns the move whether or not a plan was
// made, so that cleanUp can run after either.
//
// Deviation: upstream's sideSplitRecordingFrame from a cycle look-ahead is not
// kept. It only shapes the initial rect of an animated placement, and animations
// are not ported; the split is recorded from the achieved frame.
func (r *coopRuntime) beginMove(req coopMoveRequest) *coopMove {
	m := &coopMove{rt: r, req: req, liveFrames: map[uint32]Rect{}}
	if !coopAllowsResize(req.source) || req.focusedID == 0 || req.focusedFixed || !req.destinationIsCurrent {
		return m
	}
	axis, ok := coopAxisFor(req.action, r.cfg, req.screen)
	if !ok {
		return m
	}
	movedEdge, ok := coopMovedEdgeFor(req.action, axis)
	if !ok {
		return m
	}
	gap := r.cfg.GapSize
	tolerance := coopDetectionTolerance(req.screen, gap)
	captureTolerance := coopCaptureTolerance(req.screen, axis)
	isRepeated := req.last != nil && req.last.action == req.action
	if isRepeated && !coopIsCornerAction(req.action) && r.switchSides &&
		coopIsSideSwitch(req.current, req.target, axis, tolerance) {
		// A repeated half action that switched sides is a move, not a resize.
		return m
	}
	description := "initial corner/side cooperative placement"
	if isRepeated {
		description = "repeated cooperative resize"
	}

	m.screenTL = r.flip(req.screen)
	var candidates []coopCandidate
	byID := map[uint32]coopElement{}
	for _, w := range m.windowsOn(m.screenTL) {
		if w.ID == req.focusedID {
			continue
		}
		candidates = append(candidates, coopCandidate{ID: w.ID, Frame: r.flip(w.Frame), MinimumSize: w.MinimumSize})
		byID[w.ID] = w.Window
	}

	requested := req.target
	if !isRepeated && coopIsCornerAction(req.action) {
		requested = coopFocusedFrameResolvingRealizedCornerBoundary(requested, req.screen, candidates, axis, movedEdge, tolerance, gap)
	}
	if isRepeated {
		if look, ok := coopCycleLookAheadTargetForMinimumRestrictedAdjacent(r.cfg, req.action, req.current, requested,
			req.screen, candidates, axis, movedEdge, tolerance); ok {
			requested = look.gappedFrame
		}
	}
	discovery := requested
	if isRepeated {
		discovery = req.current
	}
	plan := coopPlan(req.current, requested, req.screen, candidates, axis, tolerance, r.minimum, coopPlanOptions{
		FocusedMinimumSize:      req.focusedMinimum,
		GapSize:                 gap,
		CaptureTolerance:        &captureTolerance,
		MovedEdgeOverride:       &movedEdge,
		CandidateDiscoveryFrame: &discovery,
		ActionDescription:       description,
	})
	if plan == nil {
		return m
	}
	adjustments := adjustmentsFor(plan.Adjustments, byID)
	if len(adjustments) == 0 {
		return m
	}
	application := &coopApplicationPlan{
		oldFocused:       req.current,
		requested:        requested,
		focused:          plan.FocusedFrame,
		screen:           req.screen,
		candidates:       candidates,
		axis:             axis,
		tolerance:        tolerance,
		captureTolerance: captureTolerance,
		minimum:          r.minimum,
		focusedMinimum:   req.focusedMinimum,
		gap:              gap,
		movedEdge:        movedEdge,
		action:           req.action,
		discovery:        discovery,
		description:      description,
		adjustments:      adjustments,
	}
	m.plan = application
	m.achieved = !m.needsWrites(application)
	return m
}

// needsWrites reports whether the focused window or a cooperating one is off its
// planned frame, as upstream's needsApplication does.
func (m *coopMove) needsWrites(p *coopApplicationPlan) bool {
	if coopFrameNeedsApplication(m.req.current, p.focused, p.screen, coopLayoutTolerance) {
		return true
	}
	for _, a := range p.adjustments {
		if coopFrameNeedsApplication(m.freshYUp(a.window), a.newFrame, p.screen, coopLayoutTolerance) {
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
	if coopFocusedWindowIsExpanding(m.req.current, p.focused, p.axis) {
		m.apply(p.adjustments, coopKindAdjacent, p.screen, p.action, p.movedEdge, coopHistoryAdvance)
		m.apply(p.adjustments, coopKindMatchingFocusedFrame, p.screen, p.action, p.movedEdge, coopHistoryAdvance)
		if corrected, ok := m.correctionAfterCooperating(p); ok {
			p = corrected
			m.apply(p.adjustments, coopKindAdjacent, p.screen, p.action, p.movedEdge, coopHistoryPreserve)
			m.apply(p.adjustments, coopKindMatchingFocusedFrame, p.screen, p.action, p.movedEdge, coopHistoryPreserve)
		}
		if err := m.placeFocused(p.focused, p.screen); err != nil {
			return Rect{}, err
		}
		if err := m.settle(p); err != nil {
			return Rect{}, err
		}
	} else {
		if err := m.placeFocused(p.focused, p.screen); err != nil {
			return Rect{}, err
		}
		m.apply(p.adjustments, coopKindMatchingFocusedFrame, p.screen, p.action, p.movedEdge, coopHistoryAdvance)
		m.apply(p.adjustments, coopKindAdjacent, p.screen, p.action, p.movedEdge, coopHistoryAdvance)
		if err := m.settle(p); err != nil {
			return Rect{}, err
		}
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
	if !coopFrameNeedsApplication(m.freshYUp(m.req.focused), frame, screen, coopLayoutTolerance) {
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
	correction := coopCorrectionPlan(p.oldFocused, p.requested, p.geometry(), p.screen, p.candidates,
		p.focused, actual, p.axis, p.tolerance, coopLayoutTolerance, p.minimum, p.options())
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
	correction := coopCorrectionPlan(p.oldFocused, p.requested, p.geometry(), p.screen, p.candidates,
		actualFocused, m.actualFrames(p.adjustments), p.axis, p.tolerance, coopLayoutTolerance, p.minimum, p.options())
	if correction == nil {
		return nil
	}
	adjustments := adjustmentsFor(correction.Adjustments, adjustmentWindows(p.adjustments))
	if coopFocusedWindowIsExpanding(p.oldFocused, correction.FocusedFrame, p.axis) {
		m.apply(adjustments, coopKindAdjacent, p.screen, p.action, p.movedEdge, coopHistoryPreserve)
		m.apply(adjustments, coopKindMatchingFocusedFrame, p.screen, p.action, p.movedEdge, coopHistoryPreserve)
		return m.placeFocused(correction.FocusedFrame, p.screen)
	}
	if err := m.placeFocused(correction.FocusedFrame, p.screen); err != nil {
		return err
	}
	m.apply(adjustments, coopKindMatchingFocusedFrame, p.screen, p.action, p.movedEdge, coopHistoryPreserve)
	m.apply(adjustments, coopKindAdjacent, p.screen, p.action, p.movedEdge, coopHistoryPreserve)
	return nil
}

// actualFrames reads the planned windows now, y-up, keyed by identifier.
func (m *coopMove) actualFrames(adjustments []coopApplicationAdjustment) map[uint32]Rect {
	actual := make(map[uint32]Rect, len(adjustments))
	for _, a := range adjustments {
		actual[a.id] = m.freshYUp(a.window)
	}
	return actual
}

// apply ports CooperativeResizeCoordinator.apply: every adjustment of the given
// kind is written when its window is off the solved frame, and then recorded.
// Write errors are ignored, as upstream's setFrame ignores them.
func (m *coopMove) apply(adjustments []coopApplicationAdjustment, kind coopAdjustmentKind, screen Rect,
	sourceAction string, edge coopMovedEdge, history coopHistoryUpdate) {
	for _, a := range adjustments {
		if a.kind != kind {
			continue
		}
		if coopFrameNeedsApplication(m.freshYUp(a.window), a.newFrame, screen, coopLayoutTolerance) {
			_ = a.window.writeFrame(m.rt.flip(a.newFrame))
		}
		m.record(a, sourceAction, edge, history)
	}
}

// record ports recordCooperativeHistory. The focused window's own history is
// recorded by the session when the move ends, which overrides this entry, so it
// is skipped here.
func (m *coopMove) record(a coopApplicationAdjustment, sourceAction string, edge coopMovedEdge, history coopHistoryUpdate) {
	if history == coopHistoryNone || a.id == m.req.focusedID {
		return
	}
	action, ok := coopHistoryActionFor(a.kind, sourceAction, edge)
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
		advance: history == coopHistoryAdvance,
	})
}

// coopHistoryActionFor ports cooperativeHistoryAction: a matching window takes the
// source action, and an adjacent one the action on its far side. ok is false when
// no such action exists.
func coopHistoryActionFor(kind coopAdjustmentKind, sourceAction string, edge coopMovedEdge) (string, bool) {
	if kind == coopKindMatchingFocusedFrame {
		return sourceAction, true
	}
	return coopAdjacentCycleAction(sourceAction, edge)
}

// cleanUp ports CooperativeResizeCoordinator.applyCooperativeCornerCleanupIfNeeded.
// After a move, the layout the focused window left is tidied: the windows that
// filled its old place are resized to the target the departing window leaves
// behind. resultingTL is the focused window's top-left frame after the move.
//
// Deviation: upstream recomputes its enumeration here with the same filter; this
// does too, and the candidate list excludes the focused window, as upstream does.
func (m *coopMove) cleanUp(resultingTL Rect) {
	r, req := m.rt, m.req
	last := req.last
	if !coopAllowsResize(req.source) || last == nil || last.action == req.action || req.focusedID == 0 {
		return
	}
	previous := last.action
	axis, ok := coopAxisFor(previous, r.cfg, req.screen)
	if !ok {
		return
	}
	edge, ok := coopMovedEdgeFor(previous, axis)
	if !ok {
		return
	}
	oldFocused := req.current
	newFocused := r.flip(resultingTL)
	screen := req.screen
	if oldFocused.isNull() || newFocused.isNull() || screen.isNull() || !screen.intersects(oldFocused) {
		return
	}
	gap := r.cfg.GapSize
	tolerance := coopDetectionTolerance(screen, gap)
	captureTolerance := coopCaptureTolerance(screen, axis)
	live := m.windowsOn(r.flip(screen))
	var candidates []coopCandidate
	byID := map[uint32]coopElement{}
	var focusedLive *coopLiveWindow
	for i := range live {
		w := live[i]
		if w.ID == req.focusedID {
			focusedLive = &live[i]
			continue
		}
		candidates = append(candidates, coopCandidate{ID: w.ID, Frame: r.flip(w.Frame), MinimumSize: w.MinimumSize})
		byID[w.ID] = w.Window
	}
	observed, ok := coopCleanupSourceFrame(r.cfg, previous, oldFocused, candidates, screen, axis, edge, tolerance, captureTolerance)
	if !ok {
		return
	}

	targetCandidates := append([]coopCandidate(nil), candidates...)
	cleanupCandidates := append([]coopCandidate(nil), candidates...)
	focusedDestination := newFocused
	if focusedLive != nil {
		fc := coopCandidate{ID: req.focusedID, Frame: r.flip(focusedLive.Frame), MinimumSize: focusedLive.MinimumSize}
		targetCandidates = append(targetCandidates, fc)
		cleanupCandidates = append(cleanupCandidates, fc)
		byID[req.focusedID] = focusedLive.Window
		focusedDestination = fc.Frame
	}
	target, ok := coopCleanupTargetFrame(r.cfg, previous, observed, screen, axis, edge, tolerance, last.count > 1, targetCandidates)
	if !ok {
		return
	}
	if !coopCleanupDestinationAllowsSourceResize(r.cfg, previous, observed, target, focusedDestination, screen, axis, edge, tolerance) {
		return
	}

	synthetic := coopSize{Width: 1, Height: 1}
	cleanupOptions := coopPlanOptions{
		FocusedMinimumSize:      &synthetic,
		GapSize:                 gap,
		CaptureTolerance:        &captureTolerance,
		MovedEdgeOverride:       &edge,
		CandidateDiscoveryFrame: &observed,
	}
	cleanupOptions.ActionDescription = "cooperative resize cleanup after focused window left source"
	cleanupPlan := coopPlan(observed, target, screen, cleanupCandidates, axis, tolerance, r.minimum, cleanupOptions)
	if cleanupPlan == nil {
		return
	}
	adjustments := adjustmentsFor(cleanupPlan.Adjustments, byID)
	needed := false
	for _, a := range adjustments {
		if coopFrameNeedsApplication(m.freshYUp(a.window), a.newFrame, screen, coopLayoutTolerance) {
			needed = true
			break
		}
	}
	if !needed {
		return
	}
	m.applyCleanup(adjustments, observed, cleanupPlan.FocusedFrame, previous, edge, axis, screen)

	cleanupOptions.ActionDescription = "cooperative resize cleanup settling pass"
	correction := coopCorrectionPlan(observed, target, cleanupPlan, screen, cleanupCandidates, cleanupPlan.FocusedFrame,
		m.actualFrames(adjustments), axis, tolerance, coopLayoutTolerance, r.minimum, cleanupOptions)
	if correction == nil {
		return
	}
	m.applyCleanup(adjustmentsFor(correction.Adjustments, byID), observed, correction.FocusedFrame, previous, edge, axis, screen)
}

// applyCleanup ports applyCleanupAdjustments: the cleanup writes its windows in
// the order the solved focused frame's direction calls for, and records them as
// preserved history.
func (m *coopMove) applyCleanup(adjustments []coopApplicationAdjustment, oldFocused, solvedFocused Rect,
	sourceAction string, edge coopMovedEdge, axis int, screen Rect) {
	if coopFocusedWindowIsExpanding(oldFocused, solvedFocused, axis) {
		m.apply(adjustments, coopKindAdjacent, screen, sourceAction, edge, coopHistoryPreserve)
		m.apply(adjustments, coopKindMatchingFocusedFrame, screen, sourceAction, edge, coopHistoryPreserve)
		return
	}
	m.apply(adjustments, coopKindMatchingFocusedFrame, screen, sourceAction, edge, coopHistoryPreserve)
	m.apply(adjustments, coopKindAdjacent, screen, sourceAction, edge, coopHistoryPreserve)
}

// adjustmentsFor maps planned adjustments onto their windows. A planned window
// without a handle is dropped, as upstream's compactMap drops it.
func adjustmentsFor(planned []coopAdjustment, windows map[uint32]coopElement) []coopApplicationAdjustment {
	out := make([]coopApplicationAdjustment, 0, len(planned))
	for _, a := range planned {
		w, ok := windows[a.ID]
		if !ok {
			continue
		}
		out = append(out, coopApplicationAdjustment{id: a.ID, window: w, newFrame: a.NewFrame, kind: a.Kind})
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
func (p *coopApplicationPlan) geometry() *coopResizePlan {
	adjustments := make([]coopAdjustment, 0, len(p.adjustments))
	for _, a := range p.adjustments {
		adjustments = append(adjustments, coopAdjustment{ID: a.id, NewFrame: a.newFrame, Kind: a.kind})
	}
	return &coopResizePlan{FocusedFrame: p.focused, Adjustments: adjustments}
}

// options are the planner options a plan was made with.
func (p *coopApplicationPlan) options() coopPlanOptions {
	captureTolerance := p.captureTolerance
	movedEdge := p.movedEdge
	discovery := p.discovery
	return coopPlanOptions{
		FocusedMinimumSize:      p.focusedMinimum,
		GapSize:                 p.gap,
		CaptureTolerance:        &captureTolerance,
		MovedEdgeOverride:       &movedEdge,
		CandidateDiscoveryFrame: &discovery,
		ActionDescription:       p.description,
	}
}

// replacingGeometry ports CooperativeCornerApplicationPlan.replacingGeometry. It
// returns nil when no planned window remains.
func (p *coopApplicationPlan) replacingGeometry(correction *coopResizePlan) *coopApplicationPlan {
	adjustments := adjustmentsFor(correction.Adjustments, adjustmentWindows(p.adjustments))
	if len(adjustments) == 0 {
		return nil
	}
	next := *p
	next.focused = correction.FocusedFrame
	next.adjustments = adjustments
	return &next
}

// --- Session glue ----------------------------------------------------------

// beginCooperativeMove starts the cooperative bookkeeping of a placement of w to
// target, or returns nil when cooperative corner resize cannot run here: the
// window is not an Accessibility window, or no window source is configured. The
// returned move is never nil in that case, so the caller can always release it.
func (s *actionSession) beginCooperativeMove(w historyWindow, action string, source coopSource, frame, target Rect,
	ds []Display, primary int, last *coopLastAction) *coopMove {
	element, ok := w.(coopElement)
	if !ok || s.cooperativeWindows == nil || primary < 0 || primary >= len(ds) {
		return nil
	}
	dest := BestDisplay(target, ds, primary)
	if dest < 0 {
		return nil
	}
	current := s.currentDisplay(frame, ds, primary)
	visible := ds[dest].Visible
	focusedID, _ := element.windowID()
	traits := element.traits()
	rt := &coopRuntime{
		source: s.cooperativeWindows,
		cfg: coopGeometryConfig{
			Split:             s.splitFor(visible),
			CycleFractions:    cycleSizeFractions(s.selectedCycleSizes),
			CornerAxis:        s.cornerCycleExpansionAxis,
			GapSize:           max(0, s.gapSize),
			SkipGapTopEdge:    s.skipGapTopEdge,
			SubsequentResizes: subsequentModeResizes(s.subsequentExecutionMode),
		},
		switchSides: s.subsequentExecutionMode == SubsequentSwitchSides,
		primaryTop:  ds[primary].Frame.Height,
		minimum: coopSize{
			Width:  math.Max(1, s.minimumWindowWidth),
			Height: math.Max(1, s.minimumWindowHeight),
		},
	}
	m := rt.beginMove(coopMoveRequest{
		focused:              element,
		focusedID:            focusedID,
		focusedFixed:         !traits.resizable || traits.systemDialog,
		focusedMinimum:       traits.minimumSize,
		action:               action,
		source:               source,
		current:              rt.flip(frame),
		target:               rt.flip(target),
		screen:               rt.flip(visible),
		destinationIsCurrent: dest == current,
		last:                 last,
	})
	m.screenTL = visible
	return m
}

// crossesDisplays reports whether the move put the window on another display.
// Cooperative cleanup does not run for such a move, as upstream skips it.
func (m *coopMove) crossesDisplays() bool { return !m.req.destinationIsCurrent }

// alreadyAtTarget reports whether upstream's WindowManager would return before
// the move's completion ("Window is already at its target frame"): a planned move
// that needs no write, or an unplanned one whose window is exactly at its target.
// Such a move runs no cleanup of the layout it left.
func (m *coopMove) alreadyAtTarget(frame, target Rect) bool {
	if m.plan != nil {
		return m.achieved
	}
	return frame == target
}

// planned reports whether the move has a cooperative plan to carry out.
func (m *coopMove) planned() bool { return m != nil && m.plan != nil }

// release closes every enumerated handle that no history state holds. It is safe
// on a nil move, and it must run on every path, after any history update.
func (m *coopMove) release(s *actionSession) {
	if m == nil {
		return
	}
	for _, w := range m.live {
		if w.Window == nil || s.holds(w.Window) {
			continue
		}
		w.Window.Close()
	}
	m.live = nil
}

// holds reports whether a tracked state keeps w as its window.
func (s *actionSession) holds(w historyWindow) bool {
	for _, state := range s.states {
		if state.window == w {
			return true
		}
	}
	return false
}

// applyCooperativeRecords writes the neighbours' history after the focused
// window's own state is stored. An untracked neighbour gets a state that takes
// over its handle, as the snap-drag adapter does for the windows it tracks, and
// a tracked one keeps its state and gets the new frame and action. Each state
// starts its cycles from the base size, as a placement does.
func (s *actionSession) applyCooperativeRecords(m *coopMove) {
	if m == nil {
		return
	}
	base := firstCycleSizeIndex(cycleSizeFractions(s.selectedCycleSizes))
	for _, rec := range m.records {
		if idx := s.find(rec.window); idx >= 0 {
			state := s.states[idx]
			count := 1
			if state.lastAction == rec.action {
				count = state.actionCount
				if rec.advance {
					count++
				}
			}
			state.lastFrame = rec.frame
			state.lastAction = rec.action
			state.actionCount = count
			state.resetCycles(base)
			continue
		}
		state := &historyState{
			window:       rec.window,
			restoreFrame: rec.restore,
			cycleSizes:   s.selectedCycleSizes,
			lastFrame:    rec.frame,
			lastAction:   rec.action,
			actionCount:  1,
		}
		state.resetCycles(base)
		s.trackWindow(state)
	}
	m.records = nil
}

// resetCycles returns the cycle counters of a state to their base index and clears
// the sub-position memory, as a placement that changed the window does.
func (state *historyState) resetCycles(base int) {
	state.halfCycleIndex = base
	state.moveCycleIndex = base
	state.centerHalfCycleIndex = base
	state.cornerCycleIndex = base
	state.cornerSubValid = false
	state.lastSubPosition = ""
	state.lastShortcutGroup = ""
	state.lastShortcutAction = ""
	state.preMaxValid = false
}

// cooperativeLastAction returns the window's last action when it has one and has
// not moved since, which is what upstream's lastRectangleAction is. It returns nil
// otherwise.
func (s *actionSession) cooperativeLastAction(state *historyState, idx int, frame Rect) *coopLastAction {
	if idx < 0 || state.lastAction == "" || !sameFrame(frame, state.lastFrame) {
		return nil
	}
	return &coopLastAction{action: state.lastAction, count: state.actionCount}
}
