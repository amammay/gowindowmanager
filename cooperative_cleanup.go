package main

import (
	"github.com/amammay/gowindowmanager/internal/coop"
)

// Tidying the layout the focused window left behind.

// cleanupFocusedMinimum stands in for the focused window's minimum size while the
// cleanup plans. The window has already left the layout, so the planner is given
// a 1x1 minimum rather than the window's real one.
var cleanupFocusedMinimum = coop.Size{Width: 1, Height: 1}

// cleanupSetup is what a cleanup of the layout a window left needs before it
// plans. previous is the action that placed the window before this move, and geo
// is that action's geometry on the screen. oldFocused and newFocused are the
// window's y-up frames before and after the move, and screen is the visible frame
// of the display it moved on.
type cleanupSetup struct {
	previous   string
	geo        moveGeometry
	oldFocused Rect
	newFocused Rect
	screen     Rect
}

// writes is the write pass of a cleanup: its windows are written and recorded as
// preserved history under the previous action.
func (s cleanupSetup) writes() coopWritePass {
	return coopWritePass{screen: s.screen, sourceAction: s.previous, edge: s.geo.movedEdge, history: coopHistoryPreserve}
}

// cleanupSetupFor reads the setup of a cleanup of the layout last left by
// previous. resultingTL is the focused window's top-left frame after the move. ok
// is false when the cleanup has nothing to tidy.
func (m *coopMove) cleanupSetupFor(previous string, resultingTL Rect) (cleanupSetup, bool) {
	req := m.req
	geo, ok := m.rt.geometryFor(previous, req.screen)
	if !ok {
		return cleanupSetup{}, false
	}
	setup := cleanupSetup{
		previous:   previous,
		geo:        geo,
		oldFocused: req.current,
		newFocused: m.rt.flip(resultingTL),
		screen:     req.screen,
	}
	if setup.oldFocused.isNull() || setup.newFocused.isNull() || setup.screen.isNull() || !setup.screen.intersects(setup.oldFocused) {
		return cleanupSetup{}, false
	}
	return setup, true
}

// cleanUp ports CooperativeResizeCoordinator.applyCooperativeCornerCleanupIfNeeded.
// After a move, the layout the focused window left is tidied: the windows that
// filled its old place are resized to the target the departing window leaves
// behind. resultingTL is the focused window's top-left frame after the move.
//
// The phases are: gate the cleanup, read the source frame it tidies from, read the
// target it tidies toward, plan and write, and then settle the plan once more.
//
// Deviation: upstream recomputes its enumeration here with the same filter; this
// does too, and the candidate list excludes the focused window, as upstream does.
func (m *coopMove) cleanUp(resultingTL Rect) {
	r, req := m.rt, m.req
	last := req.last
	if !coop.AllowsResize(req.source) || last == nil || last.action == req.action || req.focusedID == 0 {
		return
	}
	setup, ok := m.cleanupSetupFor(last.action, resultingTL)
	if !ok {
		return
	}
	geo := setup.geo
	candidates, byID, focusedLive := r.neighbours(m.windowsOn(r.flip(setup.screen)), req.focusedID)
	observed, ok := coop.CleanupSourceFrame(r.cfg, setup.previous, coop.Rect(setup.oldFocused), candidates, coop.Rect(setup.screen), geo.axis, geo.movedEdge, geo.tolerance, geo.captureTolerance)
	if !ok {
		return
	}

	targetCandidates := append([]coop.Candidate(nil), candidates...)
	cleanupCandidates := append([]coop.Candidate(nil), candidates...)
	focusedDestination := setup.newFocused
	if focusedLive != nil {
		fc := r.candidate(*focusedLive)
		targetCandidates = append(targetCandidates, fc)
		cleanupCandidates = append(cleanupCandidates, fc)
		byID[req.focusedID] = focusedLive.Window
		focusedDestination = Rect(fc.Frame)
	}
	// A window whose last action was repeated may also target the cycle sizes.
	repeatedLast := last.count > 1
	target, ok := coop.CleanupTargetFrame(r.cfg, setup.previous, observed, coop.Rect(setup.screen), geo.axis, geo.movedEdge, geo.tolerance, repeatedLast, targetCandidates)
	if !ok {
		return
	}
	if !coop.CleanupDestinationAllowsSourceResize(r.cfg, setup.previous, observed, target, coop.Rect(focusedDestination), coop.Rect(setup.screen), geo.axis, geo.movedEdge, geo.tolerance) {
		return
	}

	focusedMinimum := cleanupFocusedMinimum
	cleanupOptions := geo.planOptions(&focusedMinimum, Rect(observed), "cooperative resize cleanup after focused window left source")
	cleanupPlan := coop.Plan(observed, target, coop.Rect(setup.screen), cleanupCandidates, geo.axis, geo.tolerance, r.minimum, cleanupOptions)
	if cleanupPlan == nil {
		return
	}
	adjustments := adjustmentsFor(cleanupPlan.Adjustments, byID)
	if !m.anyNeedsWrite(adjustments, setup.screen) {
		return
	}
	m.applyCleanup(adjustments, Rect(observed), Rect(cleanupPlan.FocusedFrame), setup)

	// The settling pass corrects the plan against the frames the cleanup reached.
	cleanupOptions.ActionDescription = "cooperative resize cleanup settling pass"
	correction := coop.CorrectionPlan(coop.CorrectionRequest{
		OldFocusedFrame: observed, RequestedFocusedFrame: target, PlannedPlan: cleanupPlan, ScreenFrame: coop.Rect(setup.screen),
		Candidates: cleanupCandidates, ActualFocusedFrame: cleanupPlan.FocusedFrame, ActualCandidateFramesByID: m.actualFrames(adjustments),
		Axis: geo.axis, Tolerance: geo.tolerance, LayoutTolerance: coopLayoutTolerance, MinimumSize: r.minimum, Options: cleanupOptions,
	})
	if correction == nil {
		return
	}
	m.applyCleanup(adjustmentsFor(correction.Adjustments, byID), Rect(observed), Rect(correction.FocusedFrame), setup)
}

// applyCleanup ports applyCleanupAdjustments: the cleanup writes its windows in
// the order the solved focused frame's direction calls for, and records them as
// preserved history.
func (m *coopMove) applyCleanup(adjustments []coopApplicationAdjustment, oldFocused, solvedFocused Rect, setup cleanupSetup) {
	expanding := coop.FocusedWindowIsExpanding(coop.Rect(oldFocused), coop.Rect(solvedFocused), setup.geo.axis)
	m.applyBoth(adjustments, expanding, setup.writes())
}
