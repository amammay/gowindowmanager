package main

import (
	"github.com/amammay/gowindowmanager/internal/coop"
	"os"
)

// The session's side of the window animator: the gate that upstream's WindowAnimator.enabled
// and WindowManager.execute apply, and the routing of one placement to the animator.

// resizableWindow is a window that reports whether its size can change. A fixed-size
// window is never animated, as upstream's isFixedSize is.
type resizableWindow interface {
	traits() coop.WindowTraits
}

// animationEnabled ports WindowAnimator.enabled over the settings the session holds: the
// experimentalWindowAnimations setting, off while cooperative corner resize is on, and off
// while the accessibility gate reports Reduce Motion, VoiceOver or Switch Control.
func (s *actionSession) animationEnabled() bool {
	if !s.experimentalWindowAnimations || s.cooperativeCornerResize {
		return false
	}
	return s.animationAccessibility == nil || !s.animationAccessibility()
}

// frameOf is the frame history reads for w. While the animator drives w, that is the
// destination of its motion, so an intermediate frame is never read as the user's move.
func (s *actionSession) frameOf(w historyWindow) Rect {
	if s.animator != nil {
		if aw, ok := w.(animationWindow); ok {
			if frame, ok := s.animator.LogicalFrame(aw); ok {
				return frame
			}
		}
	}
	return w.Frame()
}

// cancelAnimationFor stops a motion on w, for a placement that is not animated, as upstream's
// windowAnimator.cancel(for:) does before the immediate write.
func (s *actionSession) cancelAnimationFor(w historyWindow) {
	if s.animator == nil {
		return
	}
	if aw, ok := w.(animationWindow); ok {
		s.animator.CancelFor(aw)
	}
}

// animatableWindow checks the session gate and the window's resize capability.
func (s *actionSession) animatableWindow(w historyWindow) (animationWindow, bool) {
	if s.animator == nil || !s.animationEnabled() {
		return nil, false
	}
	aw, ok := w.(animationWindow)
	if !ok {
		return nil, false
	}
	if r, ok := w.(resizableWindow); ok && !r.traits().Resizable {
		return nil, false
	}
	if aw.ProcessIdentifier() == os.Getpid() {
		// Upstream 2.0.5 AccessibilityElement.canAnimate (d3cded5): this process's own
		// windows, such as Settings, are placed immediately. Animator writes run off the
		// main thread, and AX writes to our own windows are carried out in-process there.
		return nil, false
	}
	return aw, true
}

// animatedMove routes one placement through the animator, as upstream's WindowManager does.
// It reports true when the animator took the move. It reports false, and the caller writes
// the frame at once, when animation is off, the window is fixed-size, not identified or one of
// this process's own, or the
// move leaves its display and is not a drag to snap. A restore is animated without placement
// and without the display check, as upstream's restore is.
func (s *actionSession) animatedMove(w historyWindow, action string, source coop.Source, initial, target, frame Rect, ds []Display, primary int, completion func(Rect), cancelled func()) bool {
	aw, ok := s.animatableWindow(w)
	if !ok {
		return false
	}
	restore := action == "restore"
	if !restore && source != coop.SourceDragToSnap && len(ds) > 0 {
		if winAnimCrossesDisplays(frame, target, displayFrames(ds)) {
			return false
		}
	}
	req := winAnimAnimateRequest{
		To:           target,
		ReleasedSnap: source == coop.SourceDragToSnap,
		Profile:      winAnimProfileStandard,
		Completion:   completion,
	}
	if source == coop.SourceKeyboardShortcut {
		req.Profile = winAnimProfileKeyboard
	}
	if !restore && len(ds) > 0 {
		visible := ds[BestDisplay(target, ds, primary)].Visible
		separate := s.separateSpaces != nil && s.separateSpaces()
		placement := winAnimPlacement{
			screenFrame:       visible,
			constrainToScreen: !(actionAllowedToExtendOutsideScreen(action) && !separate),
			gap:               max(s.gapSize, 0),
		}
		if actionResizes(action, s.resizeOnDirectionalMove) {
			edges := alignmentEdgesFor(s.moveFixedSizeToEdge, initial, visible)
			placement.sharedEdges = &winAnimEdges{Left: edges.left, Right: edges.right, Top: edges.top, Bottom: edges.bottom}
		}
		req.Placement = &placement
	}
	return s.animator.animate(aw, req, cancelled)
}

// displayFrames returns the full frames of the displays in the flipped top-left space.
func displayFrames(ds []Display) []Rect {
	out := make([]Rect, len(ds))
	for i, d := range ds {
		out[i] = d.Frame
	}
	return out
}
