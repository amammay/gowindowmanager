package main

import (
	"os"

	"github.com/amammay/gowindowmanager/internal/coop"
	"github.com/amammay/gowindowmanager/internal/geometry"
	"github.com/amammay/gowindowmanager/internal/winanim"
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
		if aw, ok := w.(winanim.Window); ok {
			if frame, ok := s.animator.LogicalFrame(aw); ok {
				return Rect(frame)
			}
		}
	}
	return w.Frame()
}

// cancelAnimationFor stops a motion on w, for a placement that is not animated, as upstream's
// winanim.Animator.cancel(for:) does before the immediate write.
func (s *actionSession) cancelAnimationFor(w historyWindow) {
	if s.animator == nil {
		return
	}
	if aw, ok := w.(winanim.Window); ok {
		s.animator.CancelFor(aw)
	}
}

// animatableWindow checks the session gate and the window's resize capability.
func (s *actionSession) animatableWindow(w historyWindow) (winanim.Window, bool) {
	if s.animator == nil || !s.animationEnabled() {
		return nil, false
	}
	aw, ok := w.(winanim.Window)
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
func (s *actionSession) animatedMove(w historyWindow, m animatedMoveRequest) bool {
	action, source, initial, target, frame, ds, primary, completion, cancelled :=
		m.action, m.source, m.initial, m.target, m.frame, m.displays, m.primary, m.completion, m.cancelled
	aw, ok := s.animatableWindow(w)
	if !ok {
		return false
	}
	restore := action == "restore"
	if !restore && source != coop.SourceDragToSnap && len(ds) > 0 {
		if winanim.CrossesDisplays(geometry.Rect(frame), geometry.Rect(target), displayFrames(ds)) {
			return false
		}
	}
	req := winanim.AnimateRequest{
		To:           geometry.Rect(target),
		ReleasedSnap: source == coop.SourceDragToSnap,
		Profile:      winanim.ProfileStandard,
		Completion:   completionOf(completion),
	}
	if source == coop.SourceKeyboardShortcut {
		req.Profile = winanim.ProfileKeyboard
	}
	if !restore && len(ds) > 0 {
		visible := ds[BestDisplay(target, ds, primary)].Visible
		separate := s.separateSpaces != nil && s.separateSpaces()
		options := winanim.PlacementOptions{
			ScreenFrame:       geometry.Rect(visible),
			ConstrainToScreen: !(actionAllowedToExtendOutsideScreen(action) && !separate),
			Gap:               max(s.gapSize, 0),
		}
		if actionResizes(action, s.resizeOnDirectionalMove) {
			edges := alignmentEdgesFor(s.moveFixedSizeToEdge, initial, visible)
			options.SharedEdges = &winanim.Edges{Left: edges.left, Right: edges.right, Top: edges.top, Bottom: edges.bottom}
		}
		req.Placement = winanim.NewPlacement(options)
	}
	req.Cancelled = cancelled
	return s.animator.Animate(aw, req)
}

// animatedMoveRequest is one placement offered to the animator: the action and its source, the
// frame the window started from, the target and the frame it is shaped by, the displays and
// the primary one, and the callbacks for its end.
type animatedMoveRequest struct {
	action     string
	source     coop.Source
	initial    Rect
	target     Rect
	frame      Rect
	displays   []Display
	primary    int
	completion func(Rect)
	cancelled  func()
}

// displayFrames returns the full frames of the displays in the flipped top-left space.
func displayFrames(ds []Display) []geometry.Rect {
	out := make([]geometry.Rect, len(ds))
	for i, d := range ds {
		out[i] = geometry.Rect(d.Frame)
	}
	return out
}

// completionOf adapts a completion that takes the main package's Rect to the animator's
// callback, keeping a nil completion nil.
func completionOf(completion func(Rect)) func(geometry.Rect) {
	if completion == nil {
		return nil
	}
	return func(frame geometry.Rect) { completion(Rect(frame)) }
}
