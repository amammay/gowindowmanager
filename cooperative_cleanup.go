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
