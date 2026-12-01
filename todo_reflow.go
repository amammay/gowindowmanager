package main

import (
	"errors"
	"fmt"
	"github.com/amammay/gowindowmanager/internal/coop"
	"os"
)

// Todo reflow (upstream issue #15, TodoManager.moveAll). left-todo and right-todo
// both run this reflow, and the sidebar side comes from todoSidebarSide, not from
// the action name. The Todo window is placed as a full-height strip at that side
// of its display. When Todo mode is on, the other windows on the display are
// shifted off the strip, and the strip is reserved from the usable frame of that
// display for the other actions. The reserved area is not applied to the other
// actions yet, so this reflow alone uses it.
//
// Upstream silently does nothing without a Todo application. This port returns
// an error instead, which is more useful to a command-line caller.
//
// errTodoApplicationUnset is returned when no Todo application is configured.
var errTodoApplicationUnset = errors.New("todo reflow requires todoApplication to be set")

// errTodoUnavailable is returned when a session has no Todo source.
var errTodoUnavailable = errors.New("todo reflow is unavailable in this session")

// todoNative finds the windows of the Todo application. The other windows come
// from the focused window's all-application enumeration, as tile-all uses it.
// Tests substitute a fake.
type todoNative interface {
	// TodoWindows lists the windows of the first running application with the
	// bundle identifier, in Accessibility order. It returns no windows when the
	// application is not running.
	TodoWindows(bundleID string) ([]historyWindow, error)
	// WindowID returns the window identifier of w, which the caller still owns.
	WindowID(w historyWindow) (stackWindowID, error)
}

// reflowTodo runs the Todo reflow from a fresh focused window. It is the path
// for keyboard shortcuts and one-shot commands.
func (s *actionSession) reflowTodo(bringToFront bool) error {
	if s.open == nil {
		return errTodoUnavailable
	}
	focused, err := s.open()
	if err != nil {
		return s.recordNonWindowAction(todoReflowAction, coop.SourceMenuItem, nil, func() error { return err })
	}
	return s.reflowTodoFrom(focused, bringToFront, coop.SourceMenuItem)
}

// reflowTodoFrom runs the Todo reflow with focused, which the session takes
// ownership of. The source determines the application exclusion policy, and its
// all-application enumeration supplies the other windows. The Todo window is
// brought to the front last, as bringWindowToFront does, when bringToFront is set.
func (s *actionSession) reflowTodoFrom(focused historyWindow, bringToFront bool, source coop.Source) error {
	return s.recordNonWindowAction(todoReflowAction, source, focused, func() error {
		return todoReflower{session: s}.run(focused, bringToFront, source)
	})
}

// todoReflowAction is the action name the Todo reflow records its outcome under.
const todoReflowAction = "reflow-todo"

// todoReflower runs one Todo reflow for a session. It keeps a pointer back to
// the session rather than copies of its fields, because the remembered Todo
// window, which a reflow can change, is shared with the menu and other actions.
type todoReflower struct {
	session *actionSession
}

// todoReflowPlan is the geometry a reflow works from. It is computed before any
// window moves, so every phase reads the same displays and sidebar.
type todoReflowPlan struct {
	displays   []Display
	primary    int
	todoScreen int
	side       todoSide
	// reserved is the usable frame of todoScreen with the sidebar reserved. The
	// windows that reach into the strip are shifted off this frame.
	reserved Rect
}

// run performs the reflow in upstream's order. Each phase is a method below. The
// deferred closes run last in, first out, as the windows they close were opened.
func (r todoReflower) run(focused historyWindow, bringToFront bool, source coop.Source) error {
	defer focused.Close()
	provider, err := r.checkReady(focused, source)
	if err != nil {
		return err
	}
	displays, primary, err := r.displaysForReflow()
	if err != nil {
		return err
	}
	todoWin, todoWindows, err := r.session.todoWindow.find(r.session.todoApplication)
	if err != nil {
		return err
	}
	defer closeHistoryWindows(todoWindows)

	plan := r.planFor(todoWin, displays, primary)
	windows, err := provider.AllWindows()
	if err != nil {
		closeHistoryWindows(windows)
		return err
	}
	defer closeHistoryWindows(windows)

	failures := r.shiftWindowsOffSidebar(windows, todoWin, plan)
	failures = append(failures, r.placeTodoWindow(todoWin, plan)...)
	if bringToFront {
		bringWindowToFront(todoWin)
	}
	if len(failures) > 0 {
		return fmt.Errorf("todo placement failures: %w", errors.Join(failures...))
	}
	return nil
}

// checkReady rejects a reflow that cannot run. It then dismisses the held snap
// preview, unless the reflow comes from a drag-to-snap, which owns that preview.
// It returns the all-application enumeration of focused.
func (r todoReflower) checkReady(focused historyWindow, source coop.Source) (allWindowsProvider, error) {
	s := r.session
	if s.todoApplication == "" {
		return nil, errTodoApplicationUnset
	}
	if s.todoWindow.native == nil {
		return nil, errTodoUnavailable
	}
	if err := s.checkPlacementApplication(focused, source); err != nil {
		return nil, err
	}
	if s.animator != nil && source != coop.SourceDragToSnap {
		s.animator.DismissHeldPreview()
	}
	provider, ok := focused.(allWindowsProvider)
	if !ok {
		return nil, fmt.Errorf("todo reflow requires all-application window enumeration")
	}
	return provider, nil
}

// displaysForReflow returns the displays and the primary display index, and it
// fails when there are none.
func (r todoReflower) displaysForReflow() ([]Display, int, error) {
	s := r.session
	if s.displays == nil {
		return nil, 0, errNoDisplays
	}
	displays, primary, err := s.displays()
	if err != nil {
		return nil, 0, err
	}
	if len(displays) == 0 {
		return nil, 0, errNoDisplays
	}
	return displays, primary, nil
}

// planFor works out the Todo display and the usable frame with the sidebar
// reserved, which the other windows are shifted off.
func (r todoReflower) planFor(todoWin historyWindow, displays []Display, primary int) todoReflowPlan {
	s := r.session
	todoScreen := BestDisplay(todoWin.Frame(), displays, primary)
	active := s.todoEnabled && s.todoModeOn
	reserved := applyScreenEdgeGaps(displays, primary, s.todoGaps(active, todoScreen))[todoScreen].Visible
	return todoReflowPlan{
		displays:   displays,
		primary:    primary,
		todoScreen: todoScreen,
		side:       s.todoSidebarSide,
		reserved:   reserved,
	}
}

// shiftWindowsOffSidebar moves the other windows of the Todo display off the
// sidebar and returns the failures. Only the windows on the Todo display are
// shifted, and never the Todo window. As upstream, the shift always runs: with
// Todo mode off the frame is not reserved, so only windows reaching past the
// usable frame move.
func (r todoReflower) shiftWindowsOffSidebar(windows []historyWindow, todoWin historyWindow, plan todoReflowPlan) []error {
	s := r.session
	var failures []error
	for index, w := range eligibleWindowsOnDisplay(windows, plan.displays, plan.primary, plan.todoScreen) {
		if isOwnProcess(w) || w.Same(todoWin) || s.todoWindow.contains(w) {
			continue
		}
		frame, ok := todoShiftOffSidebar(w.Frame(), plan.reserved, plan.side, s.gapSize)
		if !ok {
			continue
		}
		s.cancelAnimationFor(w)
		if err := w.Apply(frame); err != nil {
			failures = append(failures, fmt.Errorf("window %d: %w", index+1, err))
		}
	}
	return failures
}

// placeTodoWindow places the Todo strip and returns its failures. The strip is
// placed within the usable frame that ignores the Todo sidebar, with the sidebar
// width measured against that frame.
//
// A window that the application constrains keeps the size it accepted. As
// upstream's keepOnScreen does, it is then aligned with the outer edge of its
// zone and kept on screen. A successful write is not re-read: Frame is a
// snapshot from enumeration, so the target is taken as achieved, which needs
// no correction.
func (r todoReflower) placeTodoWindow(todoWin historyWindow, plan todoReflowPlan) []error {
	s := r.session
	ignoring := applyScreenEdgeGaps(plan.displays, plan.primary, s.todoGaps(false, plan.todoScreen))[plan.todoScreen].Visible
	target := todoWindowTarget(ignoring, todoSidebarWidthFor(s.todoSidebarWidth, s.todoWidthUnit, ignoring.Width), plan.side, s.gapSize)
	s.cancelAnimationFor(todoWin)
	if err := todoWin.Apply(target); err != nil {
		var constrained *constrainedPlacementError
		if !errors.As(err, &constrained) {
			return []error{fmt.Errorf("todo window: %w", err)}
		}
		corrected, ok := todoKeepOnScreen(constrained.Actual, target, ignoring, plan.side == todoSideRight, s.gapSize)
		if !ok {
			return nil
		}
		// A constrained second write is accepted, as the first one is.
		var again *constrainedPlacementError
		if err := todoWin.Apply(corrected); err != nil && !errors.As(err, &again) {
			return []error{fmt.Errorf("todo window kept on screen: %w", err)}
		}
	}
	return nil
}

// todoGaps returns the session's edge gaps with the Todo sidebar reserved on
// display when active. The reservation uses the session's sidebar settings.
func (s *actionSession) todoGaps(active bool, display int) screenEdgeGaps {
	g := s.edgeGaps
	g.Todo = todoReservation{Active: active, Display: display, Width: s.todoSidebarWidth, Unit: s.todoWidthUnit, Side: s.todoSidebarSide}
	return g
}

// useTodoWindow remembers the valid window captured when the menu opened. If
// it closed while the menu was open, the existing selection is kept.
func (s *actionSession) useTodoWindow(bundleID string, id stackWindowID) error {
	if !s.todoEnabled || id == 0 || bundleID == "" || bundleID != s.todoApplication {
		return nil
	}
	remembered, err := s.todoWindow.use(bundleID, id)
	if err != nil || !remembered {
		return err
	}
	if s.todoModeOn {
		return s.reflowTodo(true)
	}
	return nil
}

func todoWindowIndex(native todoNative, windows []historyWindow, want stackWindowID) int {
	for i, w := range windows {
		if id, err := native.WindowID(w); err == nil && id == want {
			return i
		}
	}
	return -1
}

// todoWindowTracker remembers which window of the Todo application is the Todo
// window. The remembered window is kept while it exists; otherwise the
// application's first window is taken and remembered.
type todoWindowTracker struct {
	native todoNative
	// id is the remembered window, meaningful only while known is set.
	id    stackWindowID
	known bool
}

// find chooses the Todo window among application's windows. It returns every
// window listed, which the caller closes, and the chosen one among them.
func (t *todoWindowTracker) find(application string) (historyWindow, []historyWindow, error) {
	windows, err := t.native.TodoWindows(application)
	if err != nil {
		closeHistoryWindows(windows)
		return nil, nil, err
	}
	if len(windows) == 0 {
		closeHistoryWindows(windows)
		t.known = false
		return nil, nil, fmt.Errorf("todo application %s has no window", application)
	}
	chosen := -1
	if t.known {
		chosen = todoWindowIndex(t.native, windows, t.id)
	}
	if chosen < 0 {
		id, err := t.native.WindowID(windows[0])
		if err != nil {
			closeHistoryWindows(windows)
			t.known = false
			return nil, nil, fmt.Errorf("todo window identifier is unavailable: %w", err)
		}
		t.id, t.known = id, true
		chosen = 0
	}
	return windows[chosen], windows, nil
}

// contains reports whether w is the remembered Todo window. A window whose
// identifier cannot be read is not the Todo window.
func (t *todoWindowTracker) contains(w historyWindow) bool {
	if !t.known || t.native == nil {
		return false
	}
	id, err := t.native.WindowID(w)
	return err == nil && id == t.id
}

// use remembers window id of application when it still exists, and reports
// whether it did.
func (t *todoWindowTracker) use(application string, id stackWindowID) (bool, error) {
	if t.native == nil {
		return false, nil
	}
	windows, err := t.native.TodoWindows(application)
	defer closeHistoryWindows(windows)
	if err != nil {
		return false, err
	}
	if todoWindowIndex(t.native, windows, id) < 0 {
		return false, nil
	}
	t.id, t.known = id, true
	return true, nil
}

// todoWindowInfo is the Todo window that a layout action works around: its
// identifier and its frame at the time of the lookup.
type todoWindowInfo struct {
	id    stackWindowID
	frame Rect
}

// todoWindowInfoFor looks up the Todo window for a layout action. It returns
// false, which the action treats as no Todo window, when the todo setting is
// off, no Todo application is set, the session has no Todo source, or the
// lookup fails. A failed lookup never fails the action. Callers check todoMode
// themselves, since the exclusions apply with todoMode off too.
func (s *actionSession) todoWindowInfoFor() (todoWindowInfo, bool) {
	if !s.todoEnabled || s.todoApplication == "" || s.todoWindow.native == nil {
		return todoWindowInfo{}, false
	}
	w, windows, err := s.todoWindow.find(s.todoApplication)
	if err != nil {
		return todoWindowInfo{}, false
	}
	defer closeHistoryWindows(windows)
	return todoWindowInfo{id: s.todoWindow.id, frame: w.Frame()}, true
}

// todoReservationFor returns the Todo sidebar reservation for a layout action
// on actedOn over displays, the displays before any gap. It is inactive unless
// Todo mode is on and the Todo window is found, and it is inactive when actedOn
// is the Todo window itself, which may use the whole screen. actedOn may be nil
// for an action that acts on many windows.
func (s *actionSession) todoReservationFor(displays []Display, primary int, actedOn historyWindow) todoReservation {
	if !s.todoEnabled || !s.todoModeOn || len(displays) == 0 {
		return todoReservation{}
	}
	info, ok := s.todoWindowInfoFor()
	if !ok {
		return todoReservation{}
	}
	return s.todoReservationOn(info, displays, primary, actedOn != nil && s.todoWindow.contains(actedOn))
}

// todoReservationOn is todoReservationFor with the Todo window already found.
// actedOnTodo is true when the acted-on window is the Todo window.
func (s *actionSession) todoReservationOn(info todoWindowInfo, displays []Display, primary int, actedOnTodo bool) todoReservation {
	if !s.todoEnabled || !s.todoModeOn || len(displays) == 0 {
		return todoReservation{}
	}
	if actedOnTodo {
		return todoReservation{}
	}
	return todoReservation{
		Active:  true,
		Display: BestDisplay(info.frame, displays, primary),
		Width:   s.todoSidebarWidth,
		Unit:    s.todoWidthUnit,
		Side:    s.todoSidebarSide,
	}
}

// excludeTodoWindow returns the exclusion of the Todo window with identifier
// id, for multi-window candidates. native must be the session's Todo source.
func excludeTodoWindow(native todoNative, id stackWindowID) windowExclusion {
	return func(w historyWindow) bool {
		wid, err := native.WindowID(w)
		return err == nil && wid == id
	}
}

// withoutTodoStackWindow drops the Todo window from a stack-cycle window list
// when the Todo window is known, as upstream's StackCycleManager does whenever
// the todo setting is on. Other lists are returned as they are.
func (s *actionSession) withoutTodoStackWindow(windows []stackCycleWindow) []stackCycleWindow {
	info, ok := s.todoWindowInfoFor()
	if !ok {
		return windows
	}
	kept := make([]stackCycleWindow, 0, len(windows))
	for _, w := range windows {
		if w.ID != info.id {
			kept = append(kept, w)
		}
	}
	return kept
}

// isOwnProcess reports whether w belongs to this process, which owns no window
// the reflow should move.
func isOwnProcess(w historyWindow) bool {
	p, ok := w.(interface{ ProcessIdentifier() int })
	return ok && p.ProcessIdentifier() == os.Getpid()
}

// isTodoModeWindow reports whether w belongs to the Todo application while Todo
// mode is on. Upstream's NewWindowActionManager leaves those windows alone, so the
// new window action skips them.
func (s *actionSession) isTodoModeWindow(w historyWindow) bool {
	if !s.todoEnabled || !s.todoModeOn || s.todoApplication == "" {
		return false
	}
	identified, ok := w.(bundleIdentifierWindow)
	if !ok {
		return false
	}
	bundleID, available := identified.AppBundleID()
	return available && bundleID == s.todoApplication
}

// performTodoOneShot runs a Todo reflow as a one-shot command. It has no earlier
// press, so the remembered Todo window is unknown and the first window is used.
func performTodoOneShot(settings SettingsSnapshot, open func() (historyWindow, error), getDisplays func() ([]Display, int, error), native todoNative) error {
	session := newActionSession(settings)
	session.open = open
	session.displays = getDisplays
	session.todoWindow.native = native
	return session.reflowTodo(true)
}
