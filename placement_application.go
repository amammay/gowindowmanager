package main

import (
	"errors"
	"github.com/amammay/gowindowmanager/internal/coop"

	"github.com/amammay/gowindowmanager/internal/winanim"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

// placementWrite is the adjusted target's application policy. initial is the
// ungapped target; requested is the gapped target before cooperative/fixed-size
// adjustments, which diagnostics and size warnings compare with the achieved frame.
type placementWrite struct {
	initial     Rect
	requested   Rect
	cooperative *coopMove
	fixedSize   bool
	settlement  *placementSettlement
}

// placementResult reports what application achieved. An animated result's frame
// is its destination; settlement supplies the verified frame later.
type placementResult struct {
	frame    Rect
	animated bool
}

// placementSettlement outlives application when an animation is pending. A valid
// frame can arrive before history is committed or update that history afterward.
// Callbacks capture the working history, not the mutable placement plan.
type placementSettlement struct {
	frame             *Rect
	historyRecorded   bool
	animationReported bool
	onSettlement      func(Rect)
	onCancelled       func()
}

// preparePlacementWrite applies gaps and overlap, starts cooperative planning,
// and then aligns fixed-size windows. The caller releases cooperative handles
// after recording history, including on failure.
func (s *actionSession) preparePlacementWrite(p *placementPlan) placementWrite {
	write := placementWrite{initial: p.target.frame}
	layout := !p.isRestore() && !p.target.repeatedRestore
	if layout {
		p.target.frame = s.finishPlacementTarget(p.context.window, p.context.action, p.target.action,
			p.target.frame, p.context.displays, p.context.primary)
	}
	if s.cooperativeCornerResize && layout && len(p.context.displays) > 0 {
		write.cooperative = s.beginCooperativeMove(cooperativeMoveStart{
			window:   p.context.window,
			action:   p.context.action,
			source:   p.context.source,
			frame:    p.context.frame,
			target:   p.target.frame,
			displays: p.context.displays,
			primary:  p.context.primary,
			last:     p.history.cooperativeLast,
		})
	}
	write.requested = p.target.frame
	if write.cooperative.planned() {
		p.outcome = nil
	}
	if p.outcome != nil {
		p.outcome.RequestedFrame = placementFrameFrom(write.requested)
	}
	write.settlement = s.newPlacementSettlement(p, write.requested)
	// Cooperative moves plan their own frames. Other fixed-size windows keep
	// their size, align within the requested zone, and never animate.
	if !write.cooperative.planned() && layout {
		p.target.frame, write.fixedSize = s.fixedSizeTarget(p.context.window, p.context.action,
			write.initial, p.target.frame, p.context.frame, p.context.displays, p.context.primary)
	}
	return write
}

// newPlacementSettlement captures reporting and history for a possible animation.
// requested is the gapped target before cooperative or fixed-size adjustments.
func (s *actionSession) newPlacementSettlement(p *placementPlan, requested Rect) *placementSettlement {
	settlement := &placementSettlement{}
	outcome := p.outcome
	if outcome != nil {
		settlement.onCancelled = func() {
			settlement.animationReported = true
			outcome.Status = "cancelled"
			s.reportPlacement(outcome, nil)
		}
	}
	state := p.history.state
	window, displays, primary := p.context.window, p.context.displays, p.context.primary
	warningGeneration := s.sizeWarningGeneration
	resizes := sizeWarningActionResizes(p.context.action, s.resizeOnDirectionalMove)
	settlement.onSettlement = func(actual Rect) {
		if outcome != nil && !settlement.animationReported {
			settlement.animationReported = true
			outcome.ObservedFrame = placementFrameFrom(actual)
			if outcome.ObservedFrame == nil {
				s.reportPlacement(outcome, errUnverifiedAnimation)
			} else {
				outcome.constrained = !sameFrame(requested, actual)
				s.reportPlacement(outcome, nil)
			}
		}
		if !winanim.Valid(geometry.Rect(actual)) {
			return
		}
		settlement.frame = &actual
		if settlement.historyRecorded {
			state.lastFrame = actual
		}
		if warningGeneration == s.sizeWarningGeneration {
			s.postProcessSizeWarning(resizes, requested, actual, displays, primary, sizeWarningBundleID(window))
		}
	}
	return settlement
}

// applyPlacement chooses a cooperative move, animation, or immediate write.
// Its result carries the achieved frame and animation ownership separately from error.
func (s *actionSession) applyPlacement(p *placementPlan, write placementWrite) (placementResult, error) {
	if write.cooperative.planned() {
		if s.animator != nil {
			s.animator.Cancel()
		}
		frame, err := write.cooperative.run()
		p.target.frame = frame
		return placementResult{frame: frame}, err
	}
	if !write.fixedSize && s.animatedMove(p.context.window, animatedMoveRequest{
		action: p.context.action, source: p.context.source, initial: write.initial, target: p.target.frame,
		frame: p.context.frame, displays: p.context.displays, primary: p.context.primary,
		completion: write.settlement.onSettlement, cancelled: write.settlement.onCancelled,
	}) {
		return placementResult{frame: p.target.frame, animated: true}, nil
	}
	s.cancelAnimationFor(p.context.window)
	frame, err := s.writePlacementImmediately(p, write.initial)
	return placementResult{frame: frame}, err
}

// recordPlacementResult handles notices and commits the result. It returns
// whether the incoming window handle transferred into session history.
func (s *actionSession) recordPlacementResult(p *placementPlan, write placementWrite, applied placementResult, applyErr error) bool {
	if write.fixedSize {
		p.outcome.recordFixedSize(applyErr)
	}
	var constrained *constrainedPlacementError
	if errors.As(applyErr, &constrained) {
		applied.frame = constrained.Actual
	}
	if !applied.animated && (applyErr == nil || constrained != nil) {
		s.postProcessSizeWarning(sizeWarningActionResizes(p.context.action, s.resizeOnDirectionalMove),
			write.requested, applied.frame, p.context.displays, p.context.primary, sizeWarningBundleID(p.context.window))
	}
	if applyErr != nil {
		return s.recordFailedPlacement(p, applyErr)
	}
	s.learnPlacementSplit(p, write.cooperative, write.initial, write.requested)
	s.recordPlacementHistory(p, write.settlement)
	retained := p.history.index < 0
	if retained {
		s.track(p.history.state)
	} else {
		s.states[p.history.index] = p.history.state
	}
	s.applyCooperativeRecords(write.cooperative)
	if !p.target.stayedPut {
		keyboard := p.context.source == coop.SourceKeyboardShortcut
		s.warpCursorAfterFor(p.history.state, p.context.frame, p.target.frame, p.context.displays, p.context.primary, keyboard)
	}
	return retained
}

// writePlacementImmediately writes p.target.frame in the order upstream's
// ImmediateFrameOrder picks, and realigns a constrained resizing write inside
// the gapped target.
//
// The one-shot command keeps its own write in performOneShotPlacement on
// purpose: its realigned retry is an ordered size-first write that records each
// write on the outcome, while this one retries through Apply (or an unordered
// read-back write when an outcome is reported) and records the realignment's
// final error. The two differ in the observed frame a failed retry reports.
func (s *actionSession) writePlacementImmediately(p *placementPlan, initial Rect) (Rect, error) {
	w, outcome := p.context.window, p.outcome
	achieved, applyErr := writeAchievedFrameOrdered(w, p.target.frame, s.immediateWriteSizeFirst(p.context.action, p.context.frame, p.target.frame, p.context.displays, p.context.primary))
	if outcome != nil {
		outcome.recordConstraint(applyErr)
		if _, verifies := w.(achievedWriter); verifies && applyErr == nil {
			outcome.ObservedFrame = placementFrameFrom(achieved)
		}
	}
	if applyErr == nil {
		return achieved, nil
	}
	// A constrained resizing write may be realigned inside the gapped target; success then counts as the action's success.
	apply := w.Apply
	if outcome != nil {
		apply = func(frame Rect) error {
			actual, err := writeAchievedFrame(w, frame)
			if err == nil {
				outcome.ObservedFrame = nil
				if _, verifies := w.(achievedWriter); verifies {
					outcome.ObservedFrame = placementFrameFrom(actual)
				}
			}
			return err
		}
	}
	realigned, realignErr := s.realignConstrained(apply, applyErr, p.context.action, initial, p.target.frame, p.context.displays, p.context.primary)
	if outcome != nil {
		outcome.recordConstraint(realignErr)
	}
	if realignErr != nil {
		return achieved, realignErr
	}
	// The realigned write keeps the size the application gave the window.
	p.target.frame = realigned
	achieved.X, achieved.Y = realigned.X, realigned.Y
	return achieved, nil
}

// recordFailedPlacement keeps what a failed write leaves behind: a window whose
// write the application constrained is tracked with the frame it reached, so the
// next action does not take that frame for a move the user made. Its return value
// reports whether it transferred ownership of the incoming p.context.window into history.
func (s *actionSession) recordFailedPlacement(p *placementPlan, applyErr error) (retained bool) {
	var constrained *constrainedPlacementError
	if p.history.index < 0 {
		if errors.As(applyErr, &constrained) {
			// Upstream records the restore frame before it moves a window, so a
			// first placement the application constrained still restores.
			s.track(&historyState{window: p.context.window, restoreFrame: p.history.state.restoreFrame, lastFrame: p.context.frame,
				cycleSizes: s.selectedCycleSizes, constrainedFrame: constrained.Actual, constrainedValid: true})
			retained = true
		}
	} else if errors.As(applyErr, &constrained) {
		// Record only the marker on the stored state; the working copy holds speculative changes.
		stored := *s.states[p.history.index]
		stored.constrainedFrame = constrained.Actual
		stored.constrainedValid = true
		s.states[p.history.index] = &stored
	}
	return retained
}

// learnPlacementSplit records the side split a successful placement achieved, and
// tidies the layout a cooperative move left.
func (s *actionSession) learnPlacementSplit(p *placementPlan, move *coopMove, initial, requested Rect) {
	if move.planned() {
		// Learns the split from the frame the placement achieved, before the cleanup of the layout it left.
		s.sideRatioStore().recordAchievedCooperativeAction(p.context.action, p.target.frame, move.screenTL, move.rt.cfg.GapSize, s.configuredSplitPercents())
	} else if s.cooperativeCornerResize && !p.isRestore() && !p.target.repeatedRestore {
		// Learns the side split of a successful placement on the display it landed on.
		screen := p.context.displays[BestDisplay(p.target.frame, p.context.displays, p.context.primary)].Visible
		s.sideRatioStore().recordSideAction(p.target.action, initial, screen, s.configuredSplitPercents())
	}
	if move != nil && !move.crossesDisplays() && !move.alreadyAtTarget(p.context.frame, requested) {
		// Tidies the layout the window left, then reads the frame it now has, as upstream's completion does.
		// A move that needs no write returns before upstream's completion, so it tidies nothing.
		move.cleanUp(move.focusedNow())
		p.target.frame = move.focusedNow()
	}
}

// recordPlacementHistory updates the working state after a successful placement:
// the frame it left, the action it counts as, and the repeat cycles it reached.
func (s *actionSession) recordPlacementHistory(p *placementPlan, settlement *placementSettlement) {
	state := p.history.state
	state.lastFrame = p.target.frame
	if settlement.frame != nil {
		state.lastFrame = *settlement.frame
	}
	settlement.historyRecorded = true
	state.cycleSizes = s.selectedCycleSizes
	state.constrainedFrame = Rect{}
	state.constrainedValid = false
	nextCount := 1
	if !p.target.repeatedRestore && !p.isRestore() && state.lastAction == p.target.action {
		nextCount = state.actionCount + 1
	}
	if p.target.repeatedRestore || p.isRestore() {
		state.lastAction = ""
		state.preMaxValid = false
	} else {
		state.lastAction = p.target.action
	}
	state.actionCount = nextCount
	state.lastShortcutGroup = p.context.shortcutGroup
	state.lastShortcutAction = p.context.groupAction
	if p.isRestore() || !isCornerHalf(p.context.action) {
		state.cornerSubValid = false
		state.cornerCycleIndex = p.history.baseCycleIndex
	}
	if p.target.subPositionApplied {
		state.lastSubPosition = p.target.positionAction
	} else if subsequentModeEnabled(s.subsequentExecutionMode) && isTrackedThirdFourthAction(p.context.action) {
		state.lastSubPosition = thirdFourthSubPosition(p.target.positionAction)
	} else {
		state.lastSubPosition = ""
	}
	if p.target.displayReplayApplied {
		state.lastSubPosition = p.target.displayReplaySub
	}
	if p.target.stayedPut {
		// Only the shortcut cycle advances; the window's last action stays replayable.
		p.history.unchanged.lastFrame = state.lastFrame
		p.history.unchanged.lastShortcutGroup, p.history.unchanged.lastShortcutAction = p.context.shortcutGroup, p.context.groupAction
		*state = p.history.unchanged
	}
}
