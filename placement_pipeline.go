package main

import (
	"errors"
	"fmt"
)

// placementPlan carries one placement action through the stages of
// performWindow. Each stage reads what earlier stages decided and fills in its
// own part; nothing here is stored in the session until recordPlacementHistory.
type placementPlan struct {
	w             historyWindow
	action        string
	d             ActionDefinition
	ok            bool // d names the action; "restore" from an action group counts
	source        coopSource
	outcome       *placementOutcome
	shortcutGroup string
	groupAction   string // the action an action group chose, or ""

	// idx is the window's index in the session history, or -1 for a window the
	// session has not placed. state is a working copy of its history: the
	// stored state changes only when the placement succeeds.
	idx       int
	state     *historyState
	unchanged historyState // the state an action that stays put keeps
	frame     Rect         // the window's frame before the action
	coopLast  *coopLastAction

	fractions      []float64
	baseCycleIndex int

	ds      []Display
	primary int

	repeated        bool // the window's last action again, from the frame it left
	restoreByRepeat bool // a repeated maximize that restores the pre-maximize frame
	repeatedRestore bool // restoreByRepeat took effect
	stayedPut       bool // the action keeps the window on its display and history

	target                  Rect
	resultingAction         string // the action the target counts as, for gaps and history
	resultingPositionAction string // the sub-position a repeat cycle reached
	subPositionApplied      bool   // a repeat cycle reached resultingPositionAction
	displayReplayApplied    bool
	displayReplaySub        string

	// Settlement of an animated placement, which may land after performWindow returns.
	settled           bool
	settledFrame      Rect
	historyRecorded   bool
	animationReported bool
}

// closeIfUntracked closes the window on a failure path when the session does not
// keep it; a tracked window's new handle is closed by performWindow's defer.
func (p *placementPlan) closeIfUntracked() {
	if p.idx < 0 {
		p.state.window.Close()
	}
}

func (p *placementPlan) isRestore() bool { return p.action == "restore" }

// sameAsLastFrame reports whether the window is still where its last action left it.
func (p *placementPlan) sameAsLastFrame() bool {
	return p.idx >= 0 && sameFrame(p.frame, p.state.lastFrame)
}

// resetCycleIndices returns every size cycle to its first entry.
func (p *placementPlan) resetCycleIndices() {
	p.state.halfCycleIndex = p.baseCycleIndex
	p.state.moveCycleIndex = p.baseCycleIndex
	p.state.centerHalfCycleIndex = p.baseCycleIndex
	p.state.cornerCycleIndex = p.baseCycleIndex
}

// loadPlacementState finds w in the session history, or starts a history for it,
// and takes a working copy along with the frame and cycle settings the action
// starts from.
func (s *actionSession) loadPlacementState(p *placementPlan) {
	w := p.w
	p.idx = s.find(w)
	if p.idx >= 0 {
		working := *s.states[p.idx]
		p.state = &working
	} else {
		p.state = &historyState{window: w, restoreFrame: s.frameOf(w), cycleSizes: s.selectedCycleSizes}
	}
	p.frame = s.frameOf(w)
	// The last action is read before a move the window made on its own clears it.
	p.coopLast = s.cooperativeLastAction(p.state, p.idx, p.frame)
	p.fractions = cycleSizeFractions(s.selectedCycleSizes)
	p.baseCycleIndex = firstCycleSizeIndex(p.fractions)
	if p.idx >= 0 && p.state.cycleSizes != s.selectedCycleSizes {
		p.resetCycleIndices()
	}
}

// resolveShortcutGroup picks the action of an action group: the entry after the
// one the group last ran on this window, while the window stays where it left it.
func (p *placementPlan) resolveShortcutGroup(actionGroup []string) error {
	if len(actionGroup) == 0 {
		return nil
	}
	p.action = actionGroup[0]
	if p.sameAsLastFrame() && p.state.lastShortcutGroup == p.shortcutGroup {
		for i, previous := range actionGroup {
			if previous == p.state.lastShortcutAction {
				p.action = actionGroup[(i+1)%len(actionGroup)]
				break
			}
		}
	}
	p.outcome.setAction(p.action)
	p.d, p.ok = LookupAction(p.action)
	if p.action == "restore" {
		p.ok = true
		p.d.Name = "restore"
	}
	if !p.ok {
		p.closeIfUntracked()
		return fmt.Errorf("invalid action: %s", p.action)
	}
	p.groupAction = p.action
	return nil
}

// forgetUserMove drops the repeat state of a window the user moved since its last
// action, and takes the new frame as the one to restore.
func (p *placementPlan) forgetUserMove() {
	if p.idx < 0 || p.isRestore() || sameFrame(p.frame, p.state.lastFrame) {
		return
	}
	state := p.state
	// A displacement to the frame our own constrained write left is ours, not the user's.
	if !(state.constrainedValid && sameFrame(p.frame, state.constrainedFrame)) {
		state.restoreFrame = p.frame
	}
	state.preMaxValid = false
	state.lastAction = ""
	state.lastShortcutGroup = ""
	state.lastShortcutAction = ""
	state.cornerSubValid = false
	state.lastSubPosition = ""
	p.resetCycleIndices()
}

// resolvePlacementDisplays reads the displays, reserves the Todo sidebar, and
// selects the cursor's display. A restore reads none, and a repeated maximize
// that restores reads them only to select the cursor's display.
func (s *actionSession) resolvePlacementDisplays(p *placementPlan) error {
	if p.isRestore() || (p.restoreByRepeat && !s.cursorScreenSelectionApplies(p.d, p.ok)) {
		return nil
	}
	ds, primary, err := s.displays()
	if err != nil {
		p.closeIfUntracked()
		return err
	}
	// The Todo sidebar is reserved on its display unless w is the Todo window.
	ds, err = s.placementDisplays(ds, primary, s.todoReservationFor(ds, primary, p.w), p.ok && centerKind(p.d.kind))
	if err != nil {
		p.closeIfUntracked()
		return err
	}
	p.ds, p.primary = ds, primary
	forget := s.selectCursorScreen(p.d, p.ok, p.action, p.idx, p.state, p.frame, ds, primary)
	p.unchanged.cursorScreenFrame, p.unchanged.cursorCommand, p.unchanged.cursorScreenSet = p.state.cursorScreenFrame, p.state.cursorCommand, p.state.cursorScreenSet
	if forget {
		// A first press on the cursor's display is not a repeat of the window's last action.
		forgetLastAction(p.state, p.baseCycleIndex)
		forgetLastAction(&p.unchanged, p.baseCycleIndex)
		p.coopLast = nil
		p.repeated, p.restoreByRepeat = false, false
	}
	if p.restoreByRepeat {
		// The displays were read only to choose the cursor's display.
		p.ds, p.primary = nil, 0
	}
	return nil
}

// planTarget computes the ungapped target of the action.
func (s *actionSession) planTarget(p *placementPlan) error {
	if p.isRestore() {
		if p.idx < 0 {
			p.w.Close()
			return fmt.Errorf("restore unavailable: this window has no successful placement in the current listener session")
		}
		if rectIsEmpty(p.state.restoreFrame) {
			return fmt.Errorf("restore unavailable: this window has no saved frame")
		}
		p.target = p.state.restoreFrame
		return nil
	}
	if p.restoreByRepeat {
		p.target = p.state.preMaxFrame
		p.repeatedRestore = true
		return nil
	}
	return s.planLayoutTarget(p)
}

// planLayoutTarget computes the target of a layout action. The first mode that
// applies wins, in upstream's order: display transfers, the preserved-axis
// halves, the subsequent-execution repeat modes, and last the static placement.
func (s *actionSession) planLayoutTarget(p *placementPlan) error {
	frame, ds, primary, action, d, state := p.frame, p.ds, p.primary, p.action, p.d, p.state
	if replay, ok := s.displayMatchReplay(d, frame, ds, primary, p.idx, state); ok {
		// Replays the last layout action on the destination display; the sub-position is recorded after apply.
		p.target = replay.target
		p.resultingAction = replay.action
		p.displayReplaySub = replay.subPosition
		p.displayReplayApplied = true
		p.resetCycleIndices()
		// The pre-maximize frame belongs to the source display.
		state.preMaxValid = false
		return nil
	}
	if moveTarget, moveMaximized, moved := s.displayMoveTarget(d, frame, ds, primary, p.sameAsLastFrame() && state.lastAction == "maximize"); moved {
		// Centers, relative-matches or maximizes on the destination; the ordinary transfer applies otherwise.
		p.target = moveTarget
		if moveMaximized {
			p.resultingAction = "maximize"
		}
		p.resetCycleIndices()
		state.preMaxValid = false
		return nil
	}
	if s.halvesPreserveOtherAxisSize && isHalf(action) && len(ds) > 0 {
		visible := s.selectedVisibleFrame(frame, ds, primary)
		if target, resulting, ok := halvesPreserveOtherAxisRectSplit(frame, visible, action, s.halvesPreserveSettings(visible)); ok {
			// As upstream, the preserved-axis result takes precedence over every repeat mode.
			p.target = target
			p.resultingAction = resulting
			state.preMaxValid = false
			state.halfCycleIndex = p.baseCycleIndex
			return nil
		}
	}
	if handled, err := s.planRepeatTarget(p); handled || err != nil {
		if err != nil {
			p.closeIfUntracked()
		}
		return err
	}
	return s.planStaticTarget(p)
}

// planRepeatTarget applies the first subsequent-execution mode that matches the
// action, and reports whether one did.
func (s *actionSession) planRepeatTarget(p *placementPlan) (bool, error) {
	frame, ds, primary, action, d, state := p.frame, p.ds, p.primary, p.action, p.d, p.state
	mode, repeated := s.subsequentExecutionMode, p.repeated
	enabled := subsequentModeEnabled(mode)
	bounds := func() Rect { return s.selectedVisibleFrame(frame, ds, primary) }
	switch {
	case mode == SubsequentSwitchSides && repeated && oppositeHalf(action) != "":
		return true, s.planSwitchSides(p)
	case (mode == SubsequentResize || mode == SubsequentResizeAndCycleQuadrants) && repeated && isHalf(action):
		s.planHalfResizeRepeat(p)
	case (mode == SubsequentResize || mode == SubsequentAcrossAndResize) && repeated && isCornerHalf(action):
		s.planCornerResizeRepeat(p)
	case mode == SubsequentResizeAndCycleQuadrants && isCornerHalf(action):
		s.planQuadrantCycle(p)
	case s.traverseSingleScreen && mode == SubsequentAcrossMonitor && repeated && len(ds) == 1 && (action == "left-half" || action == "right-half"):
		// As upstream ScreenDetection, a lone display is its own adjacent display.
		p.resultingAction = oppositeHalf(action)
		p.target = placeOnSplit(frame, ds[0].Visible, mustAction(p.resultingAction), s.splitFor(ds[0].Visible))
	case (mode == SubsequentAcrossMonitor || mode == SubsequentAcrossAndResize) && repeated && isHalf(action):
		p.target, p.resultingAction = planAcrossHalf(frame, ds, s.currentDisplay(frame, ds, primary), action, mode, s.screensOrderedByX, state, p.fractions, cycleEnv{split: s.splitFor, cooperative: s.cooperativeCornerResize})
	case mode == SubsequentCycleMonitor && repeated && (len(ds) > 1 || s.traverseSingleScreen) && cycleMonitorEligible(d):
		s.planCycleMonitor(p)
	case enabled && s.verticalSixthsCycleTwelfths && isVerticalSixthAction(action):
		p.target, p.resultingPositionAction = verticalSixthCyclePlacement(action, state.lastSubPosition, repeated, frame, bounds())
		p.subPositionApplied = true
	case enabled && isTrackedVerticalBandAction(action):
		p.target, p.resultingPositionAction = verticalBandRepeatPlacement(action, state.lastSubPosition, repeated, frame, bounds())
		p.subPositionApplied = true
	case enabled && isTrackedVerticalThirdAction(action):
		b := bounds()
		lastSub := state.lastSubPosition
		if b.Width <= b.Height {
			if lastSub == "two-start" {
				lastSub = "top-vertical-two-thirds"
			} else if lastSub == "two-end" {
				lastSub = "bottom-vertical-two-thirds"
			}
		}
		p.target, p.resultingPositionAction = verticalThirdRepeatPlacement(action, state.lastAction, lastSub, p.sameAsLastFrame(), frame, b)
		p.subPositionApplied = true
	case enabled && isTrackedGridAction(gridEighthRepeatOrder, action):
		p.target, p.resultingPositionAction = gridEighthPlacement(action, state.lastSubPosition, repeated, frame, bounds())
		p.subPositionApplied = true
	case enabled && isTrackedGridAction(gridNinthRepeatOrder, action):
		b := ds[s.currentDisplay(frame, ds, primary)].Visible
		p.target, p.resultingPositionAction = gridNinthPlacement(action, state.lastSubPosition, repeated, frame, b)
		p.subPositionApplied = true
	case enabled && isTrackedGridAction(gridTwelfthRepeatOrder, action):
		p.target, p.resultingPositionAction = gridTwelfthPlacement(action, state.lastSubPosition, repeated, frame, bounds())
		p.subPositionApplied = true
	case enabled && isTrackedGridAction(gridSixteenthRepeatOrder, action):
		p.target, p.resultingPositionAction = gridSixteenthPlacement(action, state.lastSubPosition, repeated, frame, bounds())
		p.subPositionApplied = true
	case s.thirdsAndFourthsAcrossDisplays && mode == SubsequentAcrossMonitor && len(ds) > 1 && isAcrossEdgeThirdFourthAction(action):
		if repeated {
			p.target, p.resultingAction = planAcrossThirdFourth(frame, ds, s.currentDisplay(frame, ds, primary), action, s.screensOrderedByX)
			p.resultingPositionAction = p.resultingAction
		} else {
			p.target = placeOn(frame, bounds(), d)
		}
	case enabled && isTrackedCornerThirdAction(action):
		p.target, p.resultingPositionAction = cornerThirdPlacement(action, state.lastAction, state.lastSubPosition, p.sameAsLastFrame(), frame, bounds())
		p.subPositionApplied = true
	case enabled && isTrackedCornerSixthAction(action):
		p.target, p.resultingPositionAction = cornerSixthPlacement(action, state.lastAction, state.lastSubPosition, p.sameAsLastFrame(), frame, bounds())
		p.subPositionApplied = true
	case enabled && isTrackedCenterSixthAction(action):
		p.target, p.resultingPositionAction = centerSixthPlacement(action, state.lastSubPosition, p.sameAsLastFrame(), frame, bounds())
		p.subPositionApplied = true
	case enabled && isTrackedThirdFourthAction(action):
		lastSub := state.lastSubPosition
		if lastSub == "top-vertical-two-thirds" {
			lastSub = "two-start"
		} else if lastSub == "bottom-vertical-two-thirds" {
			lastSub = "two-end"
		}
		p.target, p.resultingPositionAction = thirdFourthPlacement(action, state.lastAction, lastSub, p.sameAsLastFrame(), frame, bounds())
	case (mode == SubsequentAcrossMonitor || mode == SubsequentAcrossAndResize) && repeated && len(ds) > 1 && (action == "move-left" || action == "move-right"):
		s.planAcrossMoveRepeat(p)
	case s.resizeOnDirectionalMove && d.kind == kindMove:
		s.planResizingMove(p)
	case (s.centerHalfCycles || subsequentModeResizes(mode)) && action == "center-half":
		s.planCenterHalfCycle(p)
	default:
		return false, nil
	}
	return true, nil
}

// planSwitchSides places a repeated half on the opposite half.
func (s *actionSession) planSwitchSides(p *placementPlan) error {
	p.resultingAction = oppositeHalf(p.action)
	var err error
	p.target, err = placementWithCurrentDisplaySplit(p.frame, p.ds, s.currentDisplay(p.frame, p.ds, p.primary), p.resultingAction, s.screensOrderedByX, displayMoveTolerance, s.splitFor)
	return err
}

// planHalfResizeRepeat steps a repeated half through the cycle sizes.
func (s *actionSession) planHalfResizeRepeat(p *placementPlan) {
	frame, action := p.frame, p.action
	bounds := s.selectedVisibleFrame(frame, p.ds, p.primary)
	split := s.splitFor(bounds)
	// The base half is the split ratio; a cycled 1/2 entry is the same base.
	fraction, next, _ := s.repeatCycleStep(frame, bounds, p.fractions, p.state.halfCycleIndex, true, action,
		func(f float64) Rect { return halfCycleRect(frame, bounds, action, f, split) }, nil)
	p.state.halfCycleIndex = next
	p.target = halfCycleRect(frame, bounds, action, fraction, split)
}

// planCornerResizeRepeat steps a repeated corner through the cycle sizes.
func (s *actionSession) planCornerResizeRepeat(p *placementPlan) {
	frame, action, ds, primary := p.frame, p.action, p.ds, p.primary
	bounds := s.selectedVisibleFrame(frame, ds, primary)
	split := s.splitFor(bounds)
	gapped := func(r Rect) Rect { return s.gapTarget(r, ds, primary, action) }
	// The base corner is the split ratio; a cycled 1/2 entry is the same base.
	axis := cornerCycleAxisFor(s.cornerCycleExpansionAxis, bounds)
	fraction, next, _ := s.repeatCycleStep(frame, bounds, p.fractions, p.state.cornerCycleIndex, false, action,
		func(f float64) Rect {
			return cornerCycleTarget(frame, bounds, action, f, axis, split)
		}, gapped)
	p.state.cornerCycleIndex = next
	p.target = cornerCycleTarget(frame, bounds, action, fraction, axis, split)
}

// planQuadrantCycle moves a corner to the next quadrant on a repeat.
func (s *actionSession) planQuadrantCycle(p *placementPlan) {
	state := p.state
	requested := cornerPosition(p.action)
	next := requested
	if p.sameAsLastFrame() && state.cornerSubValid && (state.lastAction == p.action || state.cornerSubPosition == requested) {
		next = (state.cornerSubPosition + 1) % 4
	}
	bounds := s.selectedVisibleFrame(p.frame, p.ds, p.primary)
	p.target = cornerSplitPlacement(p.frame, bounds, cornerAction(next), s.splitFor(bounds))
	state.cornerSubPosition = next
	state.cornerSubValid = true
}

// planCycleMonitor places a repeated action on the next display.
func (s *actionSession) planCycleMonitor(p *placementPlan) {
	action := p.action
	p.state.centerHalfCycleIndex = p.baseCycleIndex
	if isTrackedVerticalThirdAction(action) || s.tracksVerticalBand(action) ||
		isTrackedCornerThirdAction(action) ||
		isTrackedCornerSixthAction(action) || isTrackedCenterSixthAction(action) {
		p.subPositionApplied = true
	}
	ordered := OrderedDisplaysByX(p.ds, s.screensOrderedByX)
	if len(ordered) == 1 {
		p.target = s.placeOnDisplay(p.frame, ordered[0].Visible, p.d)
		return
	}
	current := orderedDisplayIndex(p.ds, ordered, s.currentDisplay(p.frame, p.ds, p.primary))
	next := (current + 1) % len(ordered)
	p.target = s.placeOnDisplay(p.frame, ordered[next].Visible, p.d)
}

// planAcrossMoveRepeat traverses a repeated move to the adjacent display. As
// upstream MoveLeftRightCalculation, it wraps at the ends and runs the opposite
// move there as a first placement. The recorded opposite action makes the next
// press a first move.
func (s *actionSession) planAcrossMoveRepeat(p *placementPlan) {
	destIndex, opposite := planAcrossMove(p.ds, s.currentDisplay(p.frame, p.ds, p.primary), p.action, s.screensOrderedByX)
	ordered := OrderedDisplaysByX(p.ds, s.screensOrderedByX)
	p.resultingAction = opposite
	p.target = s.placeOnDisplay(p.frame, ordered[destIndex].Visible, mustAction(opposite))
	p.state.moveCycleIndex = firstCycleSizeIndex(p.fractions)
	p.state.preMaxValid = false
	p.state.halfCycleIndex = 0
}

// planResizingMove moves the window to an edge and resizes it, stepping the cycle
// sizes on a repeat.
func (s *actionSession) planResizingMove(p *placementPlan) {
	frame, action, d, state := p.frame, p.action, p.d, p.state
	bounds := s.selectedVisibleFrame(frame, p.ds, p.primary)
	fraction := .5
	if p.repeated {
		var ok bool
		fraction, state.moveCycleIndex, ok = s.repeatCycleStep(frame, bounds, p.fractions, state.moveCycleIndex, false, action,
			func(f float64) Rect {
				return moveWindowResized(frame, bounds, d.direction, f, !s.uncenteredDirectionalMove)
			}, nil)
		if !ok {
			fraction = .5
		}
	} else {
		state.moveCycleIndex = firstCycleSizeIndex(p.fractions)
	}
	p.target = moveWindowResized(frame, bounds, d.direction, fraction, !s.uncenteredDirectionalMove)
	state.preMaxValid = false
	state.halfCycleIndex = 0
}

// planCenterHalfCycle steps a repeated center-half through the cycle sizes.
func (s *actionSession) planCenterHalfCycle(p *placementPlan) {
	frame, action, state := p.frame, p.action, p.state
	bounds := s.selectedVisibleFrame(frame, p.ds, p.primary)
	fraction := .5
	if p.repeated {
		var ok bool
		fraction, state.centerHalfCycleIndex, ok = s.repeatCycleStep(frame, bounds, p.fractions, state.centerHalfCycleIndex, false, action,
			func(f float64) Rect { return centerHalfCycleRect(bounds, f) }, nil)
		if !ok {
			fraction = .5
		}
	} else {
		state.centerHalfCycleIndex = firstCycleSizeIndex(p.fractions)
	}
	p.target = centerHalfCycleRect(bounds, fraction)
	state.preMaxValid = false
	state.halfCycleIndex = 0
}

// planStaticTarget places a first press, or an action no repeat mode cycles, and
// resets the cycles the action leaves.
func (s *actionSession) planStaticTarget(p *placementPlan) error {
	frame, ds, primary, action, d, state := p.frame, p.ds, p.primary, p.action, p.d, p.state
	base := p.baseCycleIndex
	target, err := s.staticPlacement(frame, ds, primary, action)
	if err != nil {
		p.closeIfUntracked()
		return err
	}
	p.target = target
	if action == "center-half" {
		state.centerHalfCycleIndex = base
	}
	if centerExceedsBothAxes(d, frame, s.selectedVisibleFrame(frame, ds, primary)) {
		// As upstream CenterCalculation: a window larger than the usable frame on
		// both axes is maximized, and the result counts as a maximize for the
		// gaps (applyGapsToMaximize) and the recorded last action.
		p.resultingAction = "maximize"
	}
	if action == "maximize" || action == "almost-maximize" {
		state.preMaxFrame = frame
		state.preMaxValid = true
	} else {
		state.preMaxValid = false
	}
	mode := s.subsequentExecutionMode
	if (mode == SubsequentResize || mode == SubsequentResizeAndCycleQuadrants || mode == SubsequentAcrossAndResize) && isHalf(action) {
		state.halfCycleIndex = base
	} else if !isHalf(action) {
		state.halfCycleIndex = base
	}
	if (mode == SubsequentResize || mode == SubsequentAcrossAndResize) && isCornerHalf(action) {
		state.cornerCycleIndex = base
	} else if !isCornerHalf(action) {
		state.cornerCycleIndex = base
	}
	if !isCornerHalf(action) {
		state.cornerSubValid = false
	}
	return nil
}

// finishPlacementTarget applies the gaps of gapAction, the action the target
// counts as, and then the overlap offset, as upstream's WindowManager applies it
// to the gapped rect. The listener and the one-shot command both take it.
func (s *actionSession) finishPlacementTarget(w historyWindow, action, gapAction string, target Rect, ds []Display, primary int) Rect {
	target = s.gapTarget(target, ds, primary, gapAction)
	if overlapOffsetApplies(action) {
		target = s.overlapOffsetTarget(w, target, ds, primary)
	}
	return target
}

// settlementHandlers returns the callbacks of an animated placement: one for the
// frame the animation settled on, and one for a cancelled animation. requested
// is the target the size warning compares the settled frame with.
func (s *actionSession) settlementHandlers(p *placementPlan, requested Rect) (onSettlement func(Rect), onCancelled func()) {
	outcome := p.outcome
	if outcome != nil {
		onCancelled = func() {
			p.animationReported = true
			outcome.Status = "cancelled"
			s.reportPlacement(outcome, nil)
		}
	}
	warningGeneration := s.sizeWarningGeneration
	resizes := sizeWarningActionResizes(p.action, s.resizeOnDirectionalMove)
	onSettlement = func(actual Rect) {
		if outcome != nil && !p.animationReported {
			p.animationReported = true
			outcome.ObservedFrame = placementFrameFrom(actual)
			if outcome.ObservedFrame == nil {
				s.reportPlacement(outcome, errUnverifiedAnimation)
			} else {
				outcome.constrained = !sameFrame(requested, actual)
				s.reportPlacement(outcome, nil)
			}
		}
		if !winAnimValid(actual) {
			return
		}
		p.settledFrame, p.settled = actual, true
		if p.historyRecorded {
			p.state.lastFrame = actual
		}
		if warningGeneration == s.sizeWarningGeneration {
			s.postProcessSizeWarning(resizes, requested, actual, p.ds, p.primary, sizeWarningBundleID(p.w))
		}
	}
	return onSettlement, onCancelled
}

// applyPlacement moves the window to p.target: through the cooperative move, an
// animation, or an immediate write. It returns the frame the window reached and
// whether an animation took over, which then records the frame on settlement.
func (s *actionSession) applyPlacement(p *placementPlan, coop *coopMove, fixedSize bool, initial Rect, onSettlement func(Rect), onCancelled func()) (achieved Rect, applyErr error, animated bool) {
	if coop.planned() {
		if s.animator != nil {
			s.animator.Cancel()
		}
		p.target, applyErr = coop.run()
		return p.target, applyErr, false
	}
	if !fixedSize && s.animatedMove(p.w, p.action, p.source, initial, p.target, p.frame, p.ds, p.primary, onSettlement, onCancelled) {
		// The animator records the achieved frame and handles the notice on settlement.
		return p.target, nil, true
	}
	s.cancelAnimationFor(p.w)
	achieved, applyErr = s.writePlacementImmediately(p, initial)
	return achieved, applyErr, false
}

// writePlacementImmediately writes p.target in the order upstream's
// ImmediateFrameOrder picks, and realigns a constrained resizing write inside
// the gapped target.
//
// The one-shot command keeps its own write in performOneShotPlacement on
// purpose: its realigned retry is an ordered size-first write that records each
// write on the outcome, while this one retries through Apply (or an unordered
// read-back write when an outcome is reported) and records the realignment's
// final error. The two differ in the observed frame a failed retry reports.
func (s *actionSession) writePlacementImmediately(p *placementPlan, initial Rect) (Rect, error) {
	w, outcome := p.w, p.outcome
	achieved, applyErr := writeAchievedFrameOrdered(w, p.target, s.immediateWriteSizeFirst(p.action, p.frame, p.target, p.ds, p.primary))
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
	realigned, realignErr := s.realignConstrained(apply, applyErr, p.action, initial, p.target, p.ds, p.primary)
	if outcome != nil {
		outcome.recordConstraint(realignErr)
	}
	if realignErr != nil {
		return achieved, realignErr
	}
	// The realigned write keeps the size the application gave the window.
	p.target = realigned
	achieved.X, achieved.Y = realigned.X, realigned.Y
	return achieved, nil
}

// recordFailedPlacement keeps what a failed write leaves behind: a window whose
// write the application constrained is tracked with the frame it reached, so the
// next action does not take that frame for a move the user made.
func (s *actionSession) recordFailedPlacement(p *placementPlan, applyErr error) {
	var constrained *constrainedPlacementError
	if p.idx < 0 {
		if errors.As(applyErr, &constrained) {
			// Upstream records the restore frame before it moves a window, so a
			// first placement the application constrained still restores.
			s.track(&historyState{window: p.w, restoreFrame: p.state.restoreFrame, lastFrame: p.frame,
				cycleSizes: s.selectedCycleSizes, constrainedFrame: constrained.Actual, constrainedValid: true})
		} else {
			p.state.window.Close()
		}
	} else if errors.As(applyErr, &constrained) {
		// Record only the marker on the stored state; the working copy holds speculative changes.
		stored := *s.states[p.idx]
		stored.constrainedFrame = constrained.Actual
		stored.constrainedValid = true
		s.states[p.idx] = &stored
	}
}

// learnPlacementSplit records the side split a successful placement achieved, and
// tidies the layout a cooperative move left.
func (s *actionSession) learnPlacementSplit(p *placementPlan, coop *coopMove, initial, requested Rect) {
	if coop.planned() {
		// Learns the split from the frame the placement achieved, before the cleanup of the layout it left.
		s.sideRatioStore().recordAchievedCooperativeAction(p.action, p.target, coop.screenTL, coop.rt.cfg.GapSize, s.configuredSplitPercents())
	} else if s.cooperativeCornerResize && !p.isRestore() && !p.repeatedRestore {
		// Learns the side split of a successful placement on the display it landed on.
		screen := p.ds[BestDisplay(p.target, p.ds, p.primary)].Visible
		s.sideRatioStore().recordSideAction(p.resultingAction, initial, screen, s.configuredSplitPercents())
	}
	if coop != nil && !coop.crossesDisplays() && !coop.alreadyAtTarget(p.frame, requested) {
		// Tidies the layout the window left, then reads the frame it now has, as upstream's completion does.
		// A move that needs no write returns before upstream's completion, so it tidies nothing.
		coop.cleanUp(coop.focusedNow())
		p.target = coop.focusedNow()
	}
}

// recordPlacementHistory updates the working state after a successful placement:
// the frame it left, the action it counts as, and the repeat cycles it reached.
func (s *actionSession) recordPlacementHistory(p *placementPlan) {
	state := p.state
	state.lastFrame = p.target
	if p.settled {
		state.lastFrame = p.settledFrame
	}
	p.historyRecorded = true
	state.cycleSizes = s.selectedCycleSizes
	state.constrainedFrame = Rect{}
	state.constrainedValid = false
	nextCount := 1
	if !p.repeatedRestore && !p.isRestore() && state.lastAction == p.resultingAction {
		nextCount = state.actionCount + 1
	}
	if p.repeatedRestore || p.isRestore() {
		state.lastAction = ""
		state.preMaxValid = false
	} else {
		state.lastAction = p.resultingAction
	}
	state.actionCount = nextCount
	state.lastShortcutGroup = p.shortcutGroup
	state.lastShortcutAction = p.groupAction
	if p.isRestore() || !isCornerHalf(p.action) {
		state.cornerSubValid = false
		state.cornerCycleIndex = p.baseCycleIndex
	}
	if p.subPositionApplied {
		state.lastSubPosition = p.resultingPositionAction
	} else if subsequentModeEnabled(s.subsequentExecutionMode) && isTrackedThirdFourthAction(p.action) {
		state.lastSubPosition = thirdFourthSubPosition(p.resultingPositionAction)
	} else {
		state.lastSubPosition = ""
	}
	if p.displayReplayApplied {
		state.lastSubPosition = p.displayReplaySub
	}
	if p.stayedPut {
		// Only the shortcut cycle advances; the window's last action stays replayable.
		p.unchanged.lastFrame = state.lastFrame
		p.unchanged.lastShortcutGroup, p.unchanged.lastShortcutAction = p.shortcutGroup, p.groupAction
		*state = p.unchanged
	}
}
