package main

import (
	"github.com/amammay/gowindowmanager/internal/coop"
	"math"
)

// Session glue between performWindow and a cooperative move: starting it, releasing
// its window handles and storing the neighbours' history.

// firstActionCount is the action count of a window's first recorded action, and
// coopMinimumDimension the least width or height, in points, a cooperative window
// is planned with.
const (
	firstActionCount     = 1
	coopMinimumDimension = 1
)

// cooperativeMoveStart is one placement's input to beginCooperativeMove: the
// window and action being placed, the source of its window list, the frame it
// starts from and the target it moves to, the displays with the primary
// display's index, and the last cooperative action the history recorded.
type cooperativeMoveStart struct {
	window        historyWindow
	action        string
	source        coop.Source
	frame, target Rect
	displays      []Display
	primary       int
	last          *coopLastAction
}

// beginCooperativeMove starts the cooperative bookkeeping of a placement of
// req.window to req.target, or returns nil when cooperative corner resize cannot
// run here: the window is not an Accessibility window, or no window source is
// configured. The returned move is never nil in that case, so the caller can
// always release it.
func (s *actionSession) beginCooperativeMove(req cooperativeMoveStart) *coopMove {
	element, ok := req.window.(coopElement)
	if !ok || s.cooperativeWindows == nil || req.primary < 0 || req.primary >= len(req.displays) {
		return nil
	}
	dest := BestDisplay(req.target, req.displays, req.primary)
	if dest < 0 {
		return nil
	}
	current := s.currentDisplay(req.frame, req.displays, req.primary)
	visible := req.displays[dest].Visible
	focusedID, _ := element.windowID()
	traits := element.traits()
	rt := &coopRuntime{
		source: s.cooperativeWindows,
		cfg: coop.GeometryConfig{
			Split:             s.splitFor(visible).coopSplit(),
			CycleFractions:    cycleSizeFractions(s.selectedCycleSizes),
			CornerAxis:        s.cornerCycleExpansionAxis,
			GapSize:           max(0, s.gapSize),
			SkipGapTopEdge:    s.skipGapTopEdge,
			SubsequentResizes: subsequentModeResizes(s.subsequentExecutionMode),
		},
		switchSides: s.subsequentExecutionMode == SubsequentSwitchSides,
		primaryTop:  req.displays[req.primary].Frame.Height,
		minimum: coop.Size{
			Width:  math.Max(coopMinimumDimension, s.minimumWindowWidth),
			Height: math.Max(coopMinimumDimension, s.minimumWindowHeight),
		},
	}
	m := rt.beginMove(coopMoveRequest{
		focused:              element,
		focusedID:            focusedID,
		focusedFixed:         !traits.Resizable || traits.SystemDialog,
		focusedMinimum:       traits.MinimumSize,
		action:               req.action,
		source:               req.source,
		current:              rt.flip(req.frame),
		target:               rt.flip(req.target),
		screen:               rt.flip(visible),
		destinationIsCurrent: dest == current,
		last:                 req.last,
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
			count := firstActionCount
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
			actionCount:  firstActionCount,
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
