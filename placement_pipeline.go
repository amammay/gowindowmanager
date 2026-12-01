package main

import (
	"fmt"
	"github.com/amammay/gowindowmanager/internal/coop"
)

// placementPlan holds the resolved context, speculative history changes, and
// calculated target for a listener placement. Application and animation settlement
// live in placement_application.go; planning never commits this working history.
type placementPlan struct {
	context placementContext
	history placementHistory
	target  placementTarget
	outcome *placementOutcome
}

// placementContext describes the selected action, window and display environment.
// Action groups resolve the action before display selection and target calculation.
type placementContext struct {
	window        historyWindow
	action        string
	definition    ActionDefinition
	known         bool // includes restore when selected by an action group
	source        coop.Source
	shortcutGroup string
	groupAction   string // the action an action group chose, or ""
	frame         Rect   // the window's frame before the action
	displays      []Display
	primary       int
}

// placementHistory holds speculative repeat and restore changes. Successful
// placements commit state; constrained failures preserve restore information
// and record an observed-frame marker instead.
type placementHistory struct {
	index           int // -1 for an untracked window
	state           *historyState
	unchanged       historyState // history to keep when a display action stays put
	cooperativeLast *coopLastAction
	fractions       []float64
	baseCycleIndex  int
	repeated        bool // same action again, from the frame it left
	restoreByRepeat bool // repeated maximize can restore its pre-maximize frame
}

// placementTarget records the target and the action it counts as for gaps and
// history. Application can refine frame after a cooperative or realigned write.
type placementTarget struct {
	frame                Rect
	action               string
	positionAction       string
	subPositionApplied   bool
	displayReplayApplied bool
	displayReplaySub     string
	repeatedRestore      bool // restoreByRepeat took effect
	stayedPut            bool // preserve the last layout action on this display
}

// resolvePlacement selects the action and takes speculative history, preserving
// the ordering of application exclusions, preview dismissal and action-group lookup.
func (s *actionSession) resolvePlacement(p *placementPlan, actionGroup []string) error {
	s.hideSizeWarning()
	p.context.definition, p.context.known = LookupAction(p.context.action)
	if err := s.checkPlacementApplication(p.context.window, p.context.source); err != nil {
		return err
	}
	if s.animator != nil && p.context.source != coop.SourceDragToSnap {
		s.animator.DismissHeldPreview()
	}
	s.loadPlacementState(p)
	if err := p.resolveShortcutGroup(actionGroup); err != nil {
		return err
	}
	p.forgetUserMove()
	p.history.unchanged = *p.history.state
	p.history.repeated = p.sameAsLastFrame() && p.history.state.lastAction == p.context.action
	p.target.action, p.target.positionAction = p.context.action, p.context.action
	p.history.restoreByRepeat = s.repeatedMaximizeRestoresPrevious &&
		(p.context.action == "maximize" || p.context.action == "almost-maximize") &&
		p.history.repeated && p.history.state.preMaxValid
	return nil
}

// calculatePlacementTarget selects the displays and then computes the ungapped
// target. A restore avoids display reads unless repeat/cursor selection requires them.
func (s *actionSession) calculatePlacementTarget(p *placementPlan) error {
	if err := s.resolvePlacementDisplays(p); err != nil {
		return err
	}
	p.target.stayedPut = s.targetsCurrentDisplay(p.context.definition, p.context.frame, p.context.displays, p.context.primary)
	return s.planTarget(p)
}

func (p *placementPlan) isRestore() bool { return p.context.action == "restore" }

// sameAsLastFrame reports whether the window is still where its last action left it.
func (p *placementPlan) sameAsLastFrame() bool {
	return p.history.index >= 0 && sameFrame(p.context.frame, p.history.state.lastFrame)
}

// resetCycleIndices returns every size cycle to its first entry.
func (p *placementPlan) resetCycleIndices() {
	p.history.state.halfCycleIndex = p.history.baseCycleIndex
	p.history.state.moveCycleIndex = p.history.baseCycleIndex
	p.history.state.centerHalfCycleIndex = p.history.baseCycleIndex
	p.history.state.cornerCycleIndex = p.history.baseCycleIndex
}

// loadPlacementState finds w in the session history, or starts a history for it,
// and takes a working copy along with the frame and cycle settings the action
// starts from.
func (s *actionSession) loadPlacementState(p *placementPlan) {
	w := p.context.window
	p.history.index = s.find(w)
	if p.history.index >= 0 {
		working := *s.states[p.history.index]
		p.history.state = &working
	} else {
		p.history.state = &historyState{window: w, restoreFrame: s.frameOf(w), cycleSizes: s.selectedCycleSizes}
	}
	p.context.frame = s.frameOf(w)
	// The last action is read before a move the window made on its own clears it.
	p.history.cooperativeLast = s.cooperativeLastAction(p.history.state, p.history.index, p.context.frame)
	p.history.fractions = cycleSizeFractions(s.selectedCycleSizes)
	p.history.baseCycleIndex = firstCycleSizeIndex(p.history.fractions)
	if p.history.index >= 0 && p.history.state.cycleSizes != s.selectedCycleSizes {
		p.resetCycleIndices()
	}
}

// resolveShortcutGroup picks the action of an action group: the entry after the
// one the group last ran on this window, while the window stays where it left it.
func (p *placementPlan) resolveShortcutGroup(actionGroup []string) error {
	if len(actionGroup) == 0 {
		return nil
	}
	p.context.action = actionGroup[0]
	if p.sameAsLastFrame() && p.history.state.lastShortcutGroup == p.context.shortcutGroup {
		for i, previous := range actionGroup {
			if previous == p.history.state.lastShortcutAction {
				p.context.action = actionGroup[(i+1)%len(actionGroup)]
				break
			}
		}
	}
	p.outcome.setAction(p.context.action)
	p.context.definition, p.context.known = LookupAction(p.context.action)
	if p.context.action == "restore" {
		p.context.known = true
		p.context.definition.Name = "restore"
	}
	if !p.context.known {
		return fmt.Errorf("invalid action: %s", p.context.action)
	}
	p.context.groupAction = p.context.action
	return nil
}

// forgetUserMove drops the repeat state of a window the user moved since its last
// action, and takes the new frame as the one to restore.
func (p *placementPlan) forgetUserMove() {
	if p.history.index < 0 || p.isRestore() || sameFrame(p.context.frame, p.history.state.lastFrame) {
		return
	}
	state := p.history.state
	// A displacement to the frame our own constrained write left is ours, not the user's.
	if !(state.constrainedValid && sameFrame(p.context.frame, state.constrainedFrame)) {
		state.restoreFrame = p.context.frame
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
	if p.isRestore() || (p.history.restoreByRepeat && !s.cursorScreenSelectionApplies(p.context.definition, p.context.known)) {
		return nil
	}
	ds, primary, err := s.displays()
	if err != nil {
		return err
	}
	// The Todo sidebar is reserved on its display unless w is the Todo window.
	ds, err = s.placementDisplays(ds, primary, s.todoReservationFor(ds, primary, p.context.window), p.context.known && centerKind(p.context.definition.kind))
	if err != nil {
		return err
	}
	p.context.displays, p.context.primary = ds, primary
	forget := s.selectCursorScreen(p.context.definition, p.context.known, p.context.action, p.history.index, p.history.state, p.context.frame, ds, primary)
	p.history.unchanged.cursorScreenFrame, p.history.unchanged.cursorCommand, p.history.unchanged.cursorScreenSet = p.history.state.cursorScreenFrame, p.history.state.cursorCommand, p.history.state.cursorScreenSet
	if forget {
		// A first press on the cursor's display is not a repeat of the window's last action.
		forgetLastAction(p.history.state, p.history.baseCycleIndex)
		forgetLastAction(&p.history.unchanged, p.history.baseCycleIndex)
		p.history.cooperativeLast = nil
		p.history.repeated, p.history.restoreByRepeat = false, false
	}
	if p.history.restoreByRepeat {
		// The displays were read only to choose the cursor's display.
		p.context.displays, p.context.primary = nil, 0
	}
	return nil
}

// planTarget computes the ungapped target of the action.
func (s *actionSession) planTarget(p *placementPlan) error {
	if p.isRestore() {
		if p.history.index < 0 {
			return fmt.Errorf("restore unavailable: this window has no successful placement in the current listener session")
		}
		if p.history.state.restoreFrame.IsEmpty() {
			return fmt.Errorf("restore unavailable: this window has no saved frame")
		}
		p.target.frame = p.history.state.restoreFrame
		return nil
	}
	if p.history.restoreByRepeat {
		p.target.frame = p.history.state.preMaxFrame
		p.target.repeatedRestore = true
		return nil
	}
	return s.planLayoutTarget(p)
}

// planLayoutTarget computes the target of a layout action. The first mode that
// applies wins, in upstream's order: display transfers, the preserved-axis
// halves, the subsequent-execution repeat modes, and last the static placement.
func (s *actionSession) planLayoutTarget(p *placementPlan) error {
	frame, ds, primary, action, d, state := p.context.frame, p.context.displays, p.context.primary, p.context.action, p.context.definition, p.history.state
	if replay, ok := s.displayMatchReplay(d, frame, ds, primary, p.history.index, state); ok {
		// Replays the last layout action on the destination display; the sub-position is recorded after apply.
		p.target.frame = replay.target
		p.target.action = replay.action
		p.target.displayReplaySub = replay.subPosition
		p.target.displayReplayApplied = true
		p.resetCycleIndices()
		// The pre-maximize frame belongs to the source display.
		state.preMaxValid = false
		return nil
	}
	if moveTarget, moveMaximized, moved := s.displayMoveTarget(d, frame, ds, primary, p.sameAsLastFrame() && state.lastAction == "maximize"); moved {
		// Centers, relative-matches or maximizes on the destination; the ordinary transfer applies otherwise.
		p.target.frame = moveTarget
		if moveMaximized {
			p.target.action = "maximize"
		}
		p.resetCycleIndices()
		state.preMaxValid = false
		return nil
	}
	if s.halvesPreserveOtherAxisSize && isHalf(action) && len(ds) > 0 {
		visible := s.selectedVisibleFrame(frame, ds, primary)
		if target, resulting, ok := halvesPreserveOtherAxisRectSplit(frame, visible, action, s.halvesPreserveSettings(visible)); ok {
			// As upstream, the preserved-axis result takes precedence over every repeat mode.
			p.target.frame = target
			p.target.action = resulting
			state.preMaxValid = false
			state.halfCycleIndex = p.history.baseCycleIndex
			return nil
		}
	}
	if handled, err := s.planRepeatTarget(p); handled || err != nil {
		return err
	}
	return s.planStaticTarget(p)
}

// planRepeatTarget applies the first subsequent-execution mode that matches the
// action, and reports whether one did. The cases form one ordered chain, split
// into phases that run in sequence; the first case to match wins, so the phase
// order is significant.
func (s *actionSession) planRepeatTarget(p *placementPlan) (bool, error) {
	if handled, err := s.planRepeatHalfPhase(p); handled || err != nil {
		return true, err
	}
	if handled, err := s.planRepeatMonitorPhase(p); handled || err != nil {
		return true, err
	}
	if handled, err := s.planRepeatSubPositionPhase(p); handled || err != nil {
		return true, err
	}
	if handled, err := s.planRepeatTrackedPhase(p); handled || err != nil {
		return true, err
	}
	return s.planRepeatMovePhase(p)
}

// planRepeatHalfPhase handles a repeated half or corner half: switching sides,
// resizing, and cycling quadrants.
func (s *actionSession) planRepeatHalfPhase(p *placementPlan) (bool, error) {
	mode, repeated, action := s.subsequentExecutionMode, p.history.repeated, p.context.action
	switch {
	case mode == SubsequentSwitchSides && repeated && oppositeHalf(action) != "":
		return true, s.planSwitchSides(p)
	case (mode == SubsequentResize || mode == SubsequentResizeAndCycleQuadrants) && repeated && isHalf(action):
		s.planHalfResizeRepeat(p)
	case (mode == SubsequentResize || mode == SubsequentAcrossAndResize) && repeated && isCornerHalf(action):
		s.planCornerResizeRepeat(p)
	case mode == SubsequentResizeAndCycleQuadrants && isCornerHalf(action):
		s.planQuadrantCycle(p)
	default:
		return false, nil
	}
	return true, nil
}

// planRepeatMonitorPhase handles repeats that move a half or a cycle between
// displays.
func (s *actionSession) planRepeatMonitorPhase(p *placementPlan) (bool, error) { //nolint:unparam // every repeat phase shares one signature
	frame, ds, primary, action, d, state := p.context.frame, p.context.displays, p.context.primary, p.context.action, p.context.definition, p.history.state
	mode, repeated := s.subsequentExecutionMode, p.history.repeated
	switch {
	case s.traverseSingleScreen && mode == SubsequentAcrossMonitor && repeated && len(ds) == 1 && (action == "left-half" || action == "right-half"):
		// As upstream ScreenDetection, a lone display is its own adjacent display.
		p.target.action = oppositeHalf(action)
		p.target.frame = placeOnSplit(frame, ds[0].Visible, mustAction(p.target.action), s.splitFor(ds[0].Visible))
	case (mode == SubsequentAcrossMonitor || mode == SubsequentAcrossAndResize) && repeated && isHalf(action):
		p.target.frame, p.target.action = planAcrossHalf(acrossHalfRequest{
			Window:       frame,
			Displays:     ds,
			CurrentIndex: s.currentDisplay(frame, ds, primary),
			Action:       action,
			Mode:         mode,
			Ordering:     s.screensOrderedByX,
			State:        state,
			Fractions:    p.history.fractions,
			Env:          cycleEnv{split: s.splitFor, cooperative: s.cooperativeCornerResize},
		})
	case mode == SubsequentCycleMonitor && repeated && (len(ds) > 1 || s.traverseSingleScreen) && cycleMonitorEligible(d):
		s.planCycleMonitor(p)
	default:
		return false, nil
	}
	return true, nil
}

// planRepeatSubPositionPhase handles the tracked sub-position cycles: vertical
// sixths, vertical bands and thirds, and the grid cells. Each one applies only
// when its mode is enabled.
func (s *actionSession) planRepeatSubPositionPhase(p *placementPlan) (bool, error) { //nolint:unparam // every repeat phase shares one signature
	frame, ds, primary, action, state := p.context.frame, p.context.displays, p.context.primary, p.context.action, p.history.state
	repeated := p.history.repeated
	enabled := subsequentModeEnabled(s.subsequentExecutionMode)
	bounds := func() Rect { return s.selectedVisibleFrame(frame, ds, primary) }
	switch {
	case enabled && s.verticalSixthsCycleTwelfths && isVerticalSixthAction(action):
		p.target.frame, p.target.positionAction = verticalSixthCyclePlacement(action, state.lastSubPosition, repeated, frame, bounds())
		p.target.subPositionApplied = true
	case enabled && isTrackedVerticalBandAction(action):
		p.target.frame, p.target.positionAction = verticalBandRepeatPlacement(action, state.lastSubPosition, repeated, frame, bounds())
		p.target.subPositionApplied = true
	case enabled && isTrackedVerticalThirdAction(action):
		b := bounds()
		lastSub := state.lastSubPosition
		if b.Width <= b.Height {
			switch lastSub {
			case "two-start":
				lastSub = "top-vertical-two-thirds"
			case "two-end":
				lastSub = "bottom-vertical-two-thirds"
			}
		}
		p.target.frame, p.target.positionAction = verticalThirdRepeatPlacement(action, state.lastAction, lastSub, p.sameAsLastFrame(), frame, b)
		p.target.subPositionApplied = true
	case enabled && isTrackedGridAction(gridEighthRepeatOrder, action):
		p.target.frame, p.target.positionAction = gridEighthPlacement(action, state.lastSubPosition, repeated, frame, bounds())
		p.target.subPositionApplied = true
	case enabled && isTrackedGridAction(gridNinthRepeatOrder, action):
		b := ds[s.currentDisplay(frame, ds, primary)].Visible
		p.target.frame, p.target.positionAction = gridNinthPlacement(action, state.lastSubPosition, repeated, frame, b)
		p.target.subPositionApplied = true
	case enabled && isTrackedGridAction(gridTwelfthRepeatOrder, action):
		p.target.frame, p.target.positionAction = gridTwelfthPlacement(action, state.lastSubPosition, repeated, frame, bounds())
		p.target.subPositionApplied = true
	case enabled && isTrackedGridAction(gridSixteenthRepeatOrder, action):
		p.target.frame, p.target.positionAction = gridSixteenthPlacement(action, state.lastSubPosition, repeated, frame, bounds())
		p.target.subPositionApplied = true
	default:
		return false, nil
	}
	return true, nil
}

// planRepeatTrackedPhase handles the corner, center and third/fourth cycles, plus
// first/last-edge thirds and fourths that cross displays.
func (s *actionSession) planRepeatTrackedPhase(p *placementPlan) (bool, error) { //nolint:unparam // every repeat phase shares one signature
	frame, ds, primary, action, d, state := p.context.frame, p.context.displays, p.context.primary, p.context.action, p.context.definition, p.history.state
	mode, repeated := s.subsequentExecutionMode, p.history.repeated
	enabled := subsequentModeEnabled(mode)
	bounds := func() Rect { return s.selectedVisibleFrame(frame, ds, primary) }
	switch {
	case s.thirdsAndFourthsAcrossDisplays && mode == SubsequentAcrossMonitor && len(ds) > 1 && isAcrossEdgeThirdFourthAction(action):
		if repeated {
			p.target.frame, p.target.action = planAcrossThirdFourth(frame, ds, s.currentDisplay(frame, ds, primary), action, s.screensOrderedByX)
			p.target.positionAction = p.target.action
		} else {
			p.target.frame = placeOn(frame, bounds(), d)
		}
	case enabled && isTrackedCornerThirdAction(action):
		p.target.frame, p.target.positionAction = cornerThirdPlacement(action, state.lastAction, state.lastSubPosition, p.sameAsLastFrame(), frame, bounds())
		p.target.subPositionApplied = true
	case enabled && isTrackedCornerSixthAction(action):
		p.target.frame, p.target.positionAction = cornerSixthPlacement(action, state.lastAction, state.lastSubPosition, p.sameAsLastFrame(), frame, bounds())
		p.target.subPositionApplied = true
	case enabled && isTrackedCenterSixthAction(action):
		p.target.frame, p.target.positionAction = centerSixthPlacement(action, state.lastSubPosition, p.sameAsLastFrame(), frame, bounds())
		p.target.subPositionApplied = true
	case enabled && isTrackedThirdFourthAction(action):
		lastSub := state.lastSubPosition
		switch lastSub {
		case "top-vertical-two-thirds":
			lastSub = "two-start"
		case "bottom-vertical-two-thirds":
			lastSub = "two-end"
		}
		p.target.frame, p.target.positionAction = thirdFourthPlacement(action, thirdFourthHistory{
			Action:      state.lastAction,
			SubPosition: lastSub,
			Valid:       p.sameAsLastFrame(),
		}, frame, bounds())
	default:
		return false, nil
	}
	return true, nil
}

// planRepeatMovePhase handles repeated directional moves across displays, moves
// that resize, and the repeated center half.
func (s *actionSession) planRepeatMovePhase(p *placementPlan) (bool, error) {
	mode, repeated, action, d := s.subsequentExecutionMode, p.history.repeated, p.context.action, p.context.definition
	switch {
	case (mode == SubsequentAcrossMonitor || mode == SubsequentAcrossAndResize) && repeated && len(p.context.displays) > 1 && (action == "move-left" || action == "move-right"):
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
	p.target.action = oppositeHalf(p.context.action)
	var err error
	p.target.frame, err = placementWithCurrentDisplaySplit(p.context.frame, p.context.displays, s.currentDisplay(p.context.frame, p.context.displays, p.context.primary), p.target.action, s.screensOrderedByX, displayMoveTolerance, s.splitFor)
	return err
}

// planHalfResizeRepeat steps a repeated half through the cycle sizes.
func (s *actionSession) planHalfResizeRepeat(p *placementPlan) {
	frame, action := p.context.frame, p.context.action
	bounds := s.selectedVisibleFrame(frame, p.context.displays, p.context.primary)
	split := s.splitFor(bounds)
	// The base half is the split ratio; a cycled 1/2 entry is the same base.
	fraction, next, _ := s.repeatCycleStep(repeatCycleRequest{
		current: frame,
		bounds:  bounds,
		table: cycleTable{
			fractions: p.history.fractions,
			last:      p.history.state.halfCycleIndex,
			sizeRect:  func(f float64) Rect { return halfCycleRect(frame, bounds, action, f, split) },
		},
		half:   true,
		action: action,
	})
	p.history.state.halfCycleIndex = next
	p.target.frame = halfCycleRect(frame, bounds, action, fraction, split)
}

// planCornerResizeRepeat steps a repeated corner through the cycle sizes.
func (s *actionSession) planCornerResizeRepeat(p *placementPlan) {
	frame, action, ds, primary := p.context.frame, p.context.action, p.context.displays, p.context.primary
	bounds := s.selectedVisibleFrame(frame, ds, primary)
	split := s.splitFor(bounds)
	gapped := func(r Rect) Rect { return s.gapTarget(r, ds, primary, action) }
	// The base corner is the split ratio; a cycled 1/2 entry is the same base.
	axis := coop.CornerCycleAxisFor(s.cornerCycleExpansionAxis, coop.Rect(bounds))
	fraction, next, _ := s.repeatCycleStep(repeatCycleRequest{
		current: frame,
		bounds:  bounds,
		table: cycleTable{
			fractions: p.history.fractions,
			last:      p.history.state.cornerCycleIndex,
			sizeRect: func(f float64) Rect {
				return cornerCycleTarget(frame, bounds, action, f, axis, split)
			},
		},
		action: action,
		gapped: gapped,
	})
	p.history.state.cornerCycleIndex = next
	p.target.frame = cornerCycleTarget(frame, bounds, action, fraction, axis, split)
}

// planQuadrantCycle moves a corner to the next quadrant on a repeat.
func (s *actionSession) planQuadrantCycle(p *placementPlan) {
	state := p.history.state
	requested := cornerPosition(p.context.action)
	next := requested
	if p.sameAsLastFrame() && state.cornerSubValid && (state.lastAction == p.context.action || state.cornerSubPosition == requested) {
		next = (state.cornerSubPosition + 1) % 4
	}
	bounds := s.selectedVisibleFrame(p.context.frame, p.context.displays, p.context.primary)
	p.target.frame = cornerSplitPlacement(p.context.frame, bounds, cornerAction(next), s.splitFor(bounds))
	state.cornerSubPosition = next
	state.cornerSubValid = true
}

// planCycleMonitor places a repeated action on the next display.
func (s *actionSession) planCycleMonitor(p *placementPlan) {
	action := p.context.action
	p.history.state.centerHalfCycleIndex = p.history.baseCycleIndex
	if isTrackedVerticalThirdAction(action) || s.tracksVerticalBand(action) ||
		isTrackedCornerThirdAction(action) ||
		isTrackedCornerSixthAction(action) || isTrackedCenterSixthAction(action) {
		p.target.subPositionApplied = true
	}
	ordered := OrderedDisplaysByX(p.context.displays, s.screensOrderedByX)
	if len(ordered) == 1 {
		p.target.frame = s.placeOnDisplay(p.context.frame, ordered[0].Visible, p.context.definition)
		return
	}
	current := orderedDisplayIndex(p.context.displays, ordered, s.currentDisplay(p.context.frame, p.context.displays, p.context.primary))
	next := (current + 1) % len(ordered)
	p.target.frame = s.placeOnDisplay(p.context.frame, ordered[next].Visible, p.context.definition)
}

// planAcrossMoveRepeat traverses a repeated move to the adjacent display. As
// upstream MoveLeftRightCalculation, it wraps at the ends and runs the opposite
// move there as a first placement. The recorded opposite action makes the next
// press a first move.
func (s *actionSession) planAcrossMoveRepeat(p *placementPlan) {
	destIndex, opposite := planAcrossMove(p.context.displays, s.currentDisplay(p.context.frame, p.context.displays, p.context.primary), p.context.action, s.screensOrderedByX)
	ordered := OrderedDisplaysByX(p.context.displays, s.screensOrderedByX)
	p.target.action = opposite
	p.target.frame = s.placeOnDisplay(p.context.frame, ordered[destIndex].Visible, mustAction(opposite))
	p.history.state.moveCycleIndex = firstCycleSizeIndex(p.history.fractions)
	p.history.state.preMaxValid = false
	p.history.state.halfCycleIndex = 0
}

// planResizingMove moves the window to an edge and resizes it, stepping the cycle
// sizes on a repeat.
func (s *actionSession) planResizingMove(p *placementPlan) {
	frame, action, d, state := p.context.frame, p.context.action, p.context.definition, p.history.state
	bounds := s.selectedVisibleFrame(frame, p.context.displays, p.context.primary)
	fraction := .5
	if p.history.repeated {
		var ok bool
		fraction, state.moveCycleIndex, ok = s.repeatCycleStep(repeatCycleRequest{
			current: frame,
			bounds:  bounds,
			table: cycleTable{
				fractions: p.history.fractions,
				last:      state.moveCycleIndex,
				sizeRect: func(f float64) Rect {
					return moveWindowResized(frame, bounds, d.direction, f, !s.uncenteredDirectionalMove)
				},
			},
			action: action,
		})
		if !ok {
			fraction = .5
		}
	} else {
		state.moveCycleIndex = firstCycleSizeIndex(p.history.fractions)
	}
	p.target.frame = moveWindowResized(frame, bounds, d.direction, fraction, !s.uncenteredDirectionalMove)
	state.preMaxValid = false
	state.halfCycleIndex = 0
}

// planCenterHalfCycle steps a repeated center-half through the cycle sizes.
func (s *actionSession) planCenterHalfCycle(p *placementPlan) {
	frame, action, state := p.context.frame, p.context.action, p.history.state
	bounds := s.selectedVisibleFrame(frame, p.context.displays, p.context.primary)
	fraction := .5
	if p.history.repeated {
		var ok bool
		fraction, state.centerHalfCycleIndex, ok = s.repeatCycleStep(repeatCycleRequest{
			current: frame,
			bounds:  bounds,
			table: cycleTable{
				fractions: p.history.fractions,
				last:      state.centerHalfCycleIndex,
				sizeRect:  func(f float64) Rect { return centerHalfCycleRect(bounds, f) },
			},
			action: action,
		})
		if !ok {
			fraction = .5
		}
	} else {
		state.centerHalfCycleIndex = firstCycleSizeIndex(p.history.fractions)
	}
	p.target.frame = centerHalfCycleRect(bounds, fraction)
	state.preMaxValid = false
	state.halfCycleIndex = 0
}

// planStaticTarget places a first press, or an action no repeat mode cycles, and
// resets the cycles the action leaves.
func (s *actionSession) planStaticTarget(p *placementPlan) error {
	frame, ds, primary, action, d, state := p.context.frame, p.context.displays, p.context.primary, p.context.action, p.context.definition, p.history.state
	base := p.history.baseCycleIndex
	target, err := s.staticPlacement(frame, ds, primary, action)
	if err != nil {
		return err
	}
	p.target.frame = target
	if action == "center-half" {
		state.centerHalfCycleIndex = base
	}
	if centerExceedsBothAxes(d, frame, s.selectedVisibleFrame(frame, ds, primary)) {
		// As upstream CenterCalculation: a window larger than the usable frame on
		// both axes is maximized, and the result counts as a maximize for the
		// gaps (applyGapsToMaximize) and the recorded last action.
		p.target.action = "maximize"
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
