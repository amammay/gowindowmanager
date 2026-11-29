package main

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
	candidates, byID, focusedLive := r.neighbours(m.windowsOn(r.flip(screen)), req.focusedID)
	observed, ok := coopCleanupSourceFrame(r.cfg, previous, oldFocused, candidates, screen, axis, edge, tolerance, captureTolerance)
	if !ok {
		return
	}

	targetCandidates := append([]coopCandidate(nil), candidates...)
	cleanupCandidates := append([]coopCandidate(nil), candidates...)
	focusedDestination := newFocused
	if focusedLive != nil {
		fc := r.candidate(*focusedLive)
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
	if !m.anyNeedsWrite(adjustments, screen) {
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
	m.applyBoth(adjustments, coopFocusedWindowIsExpanding(oldFocused, solvedFocused, axis),
		screen, sourceAction, edge, coopHistoryPreserve)
}
