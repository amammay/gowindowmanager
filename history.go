package main

import "math"

const maxTrackedWindows = 128

type historyWindow interface {
	Frame() Rect
	Apply(Rect) error
	Same(historyWindow) bool
	Close()
}

type historyState struct {
	window               historyWindow
	restoreFrame         Rect
	lastFrame            Rect
	lastAction           string
	lastShortcutGroup    string
	lastShortcutAction   string
	preMaxFrame          Rect
	preMaxValid          bool
	halfCycleIndex       int
	moveCycleIndex       int
	centerHalfCycleIndex int
	cornerCycleIndex     int
	cycleSizes           int
	cornerSubPosition    int
	cornerSubValid       bool
	lastSubPosition      string
	// constrainedFrame is the frame our last failed, app-constrained write left
	// this window at; constrainedValid is false when no such write is pending.
	constrainedFrame Rect
	constrainedValid bool
	// actionCount is how many times lastAction has run in a row on this window,
	// as upstream's RectangleAction.count, which cooperative cleanup reads.
	actionCount int
	// cursorScreenFrame and cursorCommand are upstream 2.0.5 CursorScreenHistory for
	// this window: the frame of the display under the cursor and the command pressed
	// when cursor screen detection last chose the window's display. cursorScreenSet
	// is false until the first such press.
	cursorScreenFrame Rect
	cursorCommand     string
	cursorScreenSet   bool
}

func (s *actionSession) Close() {
	for _, state := range s.states {
		state.window.Close()
	}
	s.states = nil
	if s.animator != nil {
		s.animator.Close()
	}
}

func sameFrame(a, b Rect) bool {
	return math.Abs(a.X-b.X) <= 2 && math.Abs(a.Y-b.Y) <= 2 && math.Abs(a.Width-b.Width) <= 2 && math.Abs(a.Height-b.Height) <= 2
}

func (s *actionSession) find(w historyWindow) int {
	for i, state := range s.states {
		if state.window.Same(w) {
			return i
		}
	}
	return -1
}

// A successful batch placement invalidates repeat state but preserves the
// original restore frame of any window already tracked by this session.
func (s *actionSession) recordBatchPlacement(w historyWindow, frame Rect) {
	idx := s.find(w)
	if idx < 0 {
		return
	}
	old := s.states[idx]
	s.states[idx] = &historyState{window: old.window, restoreFrame: old.restoreFrame, lastFrame: frame}
}

// track retains the history of a newly seen window, evicting the oldest one past
// maxTrackedWindows.
func (s *actionSession) track(state *historyState) {
	s.states = append(s.states, state)
	if len(s.states) > maxTrackedWindows {
		s.states[0].window.Close()
		s.states = s.states[1:]
	}
}

// tracksVerticalBand reports whether a repeat of action records the vertical
// band it reached: the first and last sixth and eighth always do, and with
// verticalSixthsCycleTwelfths every vertical sixth does.
func (s *actionSession) tracksVerticalBand(action string) bool {
	return isTrackedVerticalBandAction(action) || (s.verticalSixthsCycleTwelfths && isVerticalSixthAction(action))
}
