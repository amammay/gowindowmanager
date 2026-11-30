package main

import (
	"github.com/amammay/gowindowmanager/internal/coop"
)

// Tidying the layout the focused window left behind.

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
	if !coop.AllowsResize(req.source) || last == nil || last.action == req.action || req.focusedID == 0 {
		return
	}
	previous := last.action
	axis, ok := coop.AxisFor(previous, r.cfg, coop.Rect(req.screen))
	if !ok {
		return
	}
	edge, ok := coop.MovedEdgeFor(previous, axis)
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
	tolerance := coop.DetectionTolerance(coop.Rect(screen), gap)
	captureTolerance := coop.CaptureTolerance(coop.Rect(screen), axis)
	candidates, byID, focusedLive := r.neighbours(m.windowsOn(r.flip(screen)), req.focusedID)
	observed, ok := coop.CleanupSourceFrame(r.cfg, previous, coop.Rect(oldFocused), candidates, coop.Rect(screen), axis, edge, tolerance, captureTolerance)
	if !ok {
		return
	}

	targetCandidates := append([]coop.Candidate(nil), candidates...)
	cleanupCandidates := append([]coop.Candidate(nil), candidates...)
	focusedDestination := newFocused
	if focusedLive != nil {
		fc := r.candidate(*focusedLive)
		targetCandidates = append(targetCandidates, fc)
		cleanupCandidates = append(cleanupCandidates, fc)
		byID[req.focusedID] = focusedLive.Window
		focusedDestination = Rect(fc.Frame)
	}
	target, ok := coop.CleanupTargetFrame(r.cfg, previous, observed, coop.Rect(screen), axis, edge, tolerance, last.count > 1, targetCandidates)
	if !ok {
		return
	}
	if !coop.CleanupDestinationAllowsSourceResize(r.cfg, previous, observed, target, coop.Rect(focusedDestination), coop.Rect(screen), axis, edge, tolerance) {
		return
	}

	synthetic := coop.Size{Width: 1, Height: 1}
	cleanupOptions := coop.PlanOptions{
		FocusedMinimumSize:      &synthetic,
		GapSize:                 gap,
		CaptureTolerance:        &captureTolerance,
		MovedEdgeOverride:       &edge,
		CandidateDiscoveryFrame: &observed,
	}
	cleanupOptions.ActionDescription = "cooperative resize cleanup after focused window left source"
	cleanupPlan := coop.Plan(observed, target, coop.Rect(screen), cleanupCandidates, axis, tolerance, r.minimum, cleanupOptions)
	if cleanupPlan == nil {
		return
	}
	adjustments := adjustmentsFor(cleanupPlan.Adjustments, byID)
	if !m.anyNeedsWrite(adjustments, screen) {
		return
	}
	m.applyCleanup(adjustments, Rect(observed), Rect(cleanupPlan.FocusedFrame), previous, edge, axis, screen)

	cleanupOptions.ActionDescription = "cooperative resize cleanup settling pass"
	correction := coop.CorrectionPlan(coop.CorrectionRequest{
		OldFocusedFrame: observed, RequestedFocusedFrame: target, PlannedPlan: cleanupPlan, ScreenFrame: coop.Rect(screen),
		Candidates: cleanupCandidates, ActualFocusedFrame: cleanupPlan.FocusedFrame, ActualCandidateFramesByID: m.actualFrames(adjustments),
		Axis: axis, Tolerance: tolerance, LayoutTolerance: coopLayoutTolerance, MinimumSize: r.minimum, Options: cleanupOptions,
	})
	if correction == nil {
		return
	}
	m.applyCleanup(adjustmentsFor(correction.Adjustments, byID), Rect(observed), Rect(correction.FocusedFrame), previous, edge, axis, screen)
}

// applyCleanup ports applyCleanupAdjustments: the cleanup writes its windows in
// the order the solved focused frame's direction calls for, and records them as
// preserved history.
func (m *coopMove) applyCleanup(adjustments []coopApplicationAdjustment, oldFocused, solvedFocused Rect,
	sourceAction string, edge coop.MovedEdge, axis int, screen Rect) {
	m.applyBoth(adjustments, coop.FocusedWindowIsExpanding(coop.Rect(oldFocused), coop.Rect(solvedFocused), axis),
		screen, sourceAction, edge, coopHistoryPreserve)
}
