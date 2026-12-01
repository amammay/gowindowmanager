package main

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// todoTestWindow is a fake window that also records bring-to-front calls and reports a
// process identifier. Frame is fixed at construction; applied frames land in
// state.applied, as fakeWindow records them.
type todoTestWindow struct {
	state    *fakeWindowState
	frame    Rect
	bundleID string
	pid      int
	brings   int
	bringErr error
}

// newTodoTestWindow returns a window of the Todo application unless bundleID is
// changed afterwards.
func newTodoTestWindow(id string, frame Rect) *todoTestWindow {
	return &todoTestWindow{state: fakeState(id, frame), frame: frame, bundleID: todoTestApp}
}

func (w *todoTestWindow) Frame() Rect                 { return w.frame }
func (w *todoTestWindow) AppBundleID() (string, bool) { return w.bundleID, true }
func (w *todoTestWindow) ProcessIdentifier() int      { return w.pid }
func (w *todoTestWindow) BringToFront() error {
	w.brings++
	return w.bringErr
}
func (w *todoTestWindow) Apply(r Rect) error {
	w.state.applyCalls++
	w.state.applied = append(w.state.applied, r)
	if w.state.applyErr != nil {
		e := w.state.applyErr
		w.state.applyErr = nil
		return e
	}
	w.state.frame = r
	return nil
}
func (w *todoTestWindow) Same(other historyWindow) bool {
	o, ok := other.(*todoTestWindow)
	return ok && o.state == w.state
}
func (w *todoTestWindow) Close() { w.state.closed++ }

// fakeTodoNative lists the Todo application's windows and their identifiers.
type fakeTodoNative struct {
	windows   map[string][]historyWindow
	ids       map[historyWindow]stackWindowID
	listErr   error
	idErr     error
	listCalls int
}

func (f *fakeTodoNative) TodoWindows(bundleID string) ([]historyWindow, error) {
	f.listCalls++
	if f.listErr != nil {
		return nil, f.listErr
	}
	return append([]historyWindow(nil), f.windows[bundleID]...), nil
}

func (f *fakeTodoNative) WindowID(w historyWindow) (stackWindowID, error) {
	if f.idErr != nil {
		return 0, f.idErr
	}
	id, ok := f.ids[w]
	if !ok {
		return 0, errors.New("no window identifier")
	}
	return id, nil
}

const todoTestApp = "com.todo"

var todoOneDisplay = []Display{{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}}}

// todoTestSettings enables the Todo feature and Todo mode with a 400 point
// right sidebar on the default settings.
func todoTestSettings() SettingsSnapshot {
	s := DefaultSettings()
	s.Todo, s.TodoMode = true, true
	s.TodoApplication = todoTestApp
	s.TodoSidebarWidth = 400
	s.TodoSidebarWidthUnit = todoWidthPixels
	s.TodoSidebarSide = todoSideRight
	return s
}

// todoTestRig is a session whose focused window belongs to com.focus, whose
// all-application enumeration is windows, and whose Todo application owns todo.
type todoTestRig struct {
	s       *actionSession
	native  *fakeTodoNative
	todo    *todoTestWindow
	focused *fakeWindowState
}

func newTodoTestRig(settings SettingsSnapshot, displays []Display, primary int, todo *todoTestWindow, others ...historyWindow) *todoTestRig {
	native := &fakeTodoNative{
		windows: map[string][]historyWindow{todoTestApp: {todo}},
		ids:     map[historyWindow]stackWindowID{todo: 7},
	}
	focused := fakeState("focus", Rect{})
	focused.bundleID, focused.bundleAvailable = "com.focus", true
	all := append([]historyWindow{todo}, others...)
	fw := &fakeWindow{state: focused, snapshot: Rect{}, allWindows: all}
	s := newActionSession(settings)
	s.open = func() (historyWindow, error) { return fw, nil }
	s.displays = func() ([]Display, int, error) { return displays, primary, nil }
	s.todoWindow.native = native
	return &todoTestRig{s: s, native: native, todo: todo, focused: focused}
}

func TestTodoReflowRightSidebarShiftsWindowsAndPlacesTodo(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{600, 100, 300, 500})
	shifted := newTodoTestWindow("a", Rect{0, 0, 800, 800})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo, shifted)
	noErr(t, r.s.reflowTodo(false))
	if want := []Rect{{0, 0, 600, 800}}; !slices.Equal(shifted.state.applied, want) {
		assert.Failf(t, "test failure", "shifted window applied %v; want %v", shifted.state.applied, want)
	}
	if want := []Rect{{600, 0, 400, 800}}; !slices.Equal(todo.state.applied, want) {
		assert.Failf(t, "test failure", "todo window applied %v; want %v", todo.state.applied, want)
	}
}

func TestTodoReflowLeftSidebarShiftsWindowsAndPlacesTodo(t *testing.T) {
	settings := todoTestSettings()
	settings.TodoSidebarSide = todoSideLeft
	todo := newTodoTestWindow("todo", Rect{100, 100, 300, 500})
	shifted := newTodoTestWindow("a", Rect{100, 0, 500, 800})
	r := newTodoTestRig(settings, todoOneDisplay, 0, todo, shifted)
	noErr(t, r.s.reflowTodo(false))
	if want := []Rect{{400, 0, 500, 800}}; !slices.Equal(shifted.state.applied, want) {
		assert.Failf(t, "test failure", "shifted window applied %v; want %v", shifted.state.applied, want)
	}
	if want := []Rect{{0, 0, 400, 800}}; !slices.Equal(todo.state.applied, want) {
		assert.Failf(t, "test failure", "todo window applied %v; want %v", todo.state.applied, want)
	}
}

func TestTodoReflowLeavesWindowsOnOtherDisplaysAlone(t *testing.T) {
	displays := []Display{
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
	}
	todo := newTodoTestWindow("todo", Rect{600, 0, 300, 800})
	elsewhere := newTodoTestWindow("b", Rect{1000, 0, 800, 800})
	r := newTodoTestRig(todoTestSettings(), displays, 0, todo, elsewhere)
	noErr(t, r.s.reflowTodo(false))
	if len(elsewhere.state.applied) != 0 {
		assert.Failf(t, "test failure", "window on another display applied %v", elsewhere.state.applied)
	}
}

func TestTodoReflowExcludesTodoWindowFromShifting(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{700, 0, 300, 800})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	noErr(t, r.s.reflowTodo(false))
	if len(todo.state.applied) != 1 {
		assert.Failf(t, "test failure", "todo window applied %d times; want only its own placement", len(todo.state.applied))
	}
}

func TestTodoReflowTodoModeOffMovesTodoWithoutShifting(t *testing.T) {
	settings := todoTestSettings()
	settings.TodoMode = false
	todo := newTodoTestWindow("todo", Rect{600, 0, 300, 800})
	shifted := newTodoTestWindow("a", Rect{0, 0, 800, 800})
	r := newTodoTestRig(settings, todoOneDisplay, 0, todo, shifted)
	noErr(t, r.s.reflowTodo(false))
	if len(shifted.state.applied) != 0 {
		assert.Failf(t, "test failure", "window shifted with Todo mode off: %v", shifted.state.applied)
	}
	if want := []Rect{{600, 0, 400, 800}}; !slices.Equal(todo.state.applied, want) {
		assert.Failf(t, "test failure", "todo window applied %v; want %v", todo.state.applied, want)
	}
}

func TestTodoReflowTodoOffMovesTodoWithoutShifting(t *testing.T) {
	settings := todoTestSettings()
	settings.Todo = false
	todo := newTodoTestWindow("todo", Rect{600, 0, 300, 800})
	shifted := newTodoTestWindow("a", Rect{0, 0, 800, 800})
	r := newTodoTestRig(settings, todoOneDisplay, 0, todo, shifted)
	noErr(t, r.s.reflowTodo(false))
	if len(shifted.state.applied) != 0 {
		assert.Failf(t, "test failure", "window shifted with the todo feature off: %v", shifted.state.applied)
	}
	if len(todo.state.applied) != 1 {
		assert.Failf(t, "test failure", "todo window applied %d times; want 1", len(todo.state.applied))
	}
}

func TestTodoReflowPercentSidebarWidth(t *testing.T) {
	settings := todoTestSettings()
	settings.TodoSidebarWidth = 25
	settings.TodoSidebarWidthUnit = todoWidthPercent
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(settings, todoOneDisplay, 0, todo)
	noErr(t, r.s.reflowTodo(false))
	if want := []Rect{{750, 0, 250, 800}}; !slices.Equal(todo.state.applied, want) {
		assert.Failf(t, "test failure", "todo window applied %v; want %v", todo.state.applied, want)
	}
}

func TestTodoReflowAppliesEdgeGapsToSidebarTarget(t *testing.T) {
	settings := todoTestSettings()
	settings.ScreenEdgeGapTop, settings.ScreenEdgeGapBottom = 10, 20
	settings.ScreenEdgeGapLeft, settings.ScreenEdgeGapRight = 30, 40
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	shifted := newTodoTestWindow("a", Rect{0, 0, 800, 800})
	r := newTodoTestRig(settings, todoOneDisplay, 0, todo, shifted)
	noErr(t, r.s.reflowTodo(false))
	// The usable frame is {30 10 930 770}, so the strip is 400 wide at its right
	// edge, and the other window is shifted to end at the reserved edge 560.
	if want := []Rect{{560, 10, 400, 770}}; !slices.Equal(todo.state.applied, want) {
		assert.Failf(t, "test failure", "todo window applied %v; want %v", todo.state.applied, want)
	}
	if want := []Rect{{0, 0, 560, 800}}; !slices.Equal(shifted.state.applied, want) {
		assert.Failf(t, "test failure", "shifted window applied %v; want %v", shifted.state.applied, want)
	}
}

func TestTodoReflowGapSizeInsetsSidebarTarget(t *testing.T) {
	settings := todoTestSettings()
	settings.GapSize = 10
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(settings, todoOneDisplay, 0, todo)
	noErr(t, r.s.reflowTodo(false))
	want := todoWindowTarget(Rect{0, 0, 1000, 800}, 400, todoSideRight, 10)
	if len(todo.state.applied) != 1 || todo.state.applied[0] != want {
		assert.Failf(t, "test failure", "todo window applied %v; want %v", todo.state.applied, want)
	}
	require.NotEqual(t, Rect{600, 0, 400, 800}, want, "gap size did not change the sidebar target")
}

func TestTodoReflowSidebarSideComesFromSettingNotAction(t *testing.T) {
	left := todoTestSettings()
	left.TodoSidebarSide = todoSideLeft
	first := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	second := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	a := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, first)
	b := newTodoTestRig(left, todoOneDisplay, 0, second)
	mustPerform(t, a.s, "left-todo")
	mustPerform(t, b.s, "right-todo")
	if first.state.applied[0] != (Rect{600, 0, 400, 800}) || second.state.applied[0] != (Rect{0, 0, 400, 800}) {
		assert.Failf(t, "test failure", "sides = %v and %v; want the setting to pick the side", first.state.applied, second.state.applied)
	}
}

func TestTodoReflowNoTodoApplicationIsError(t *testing.T) {
	settings := todoTestSettings()
	settings.TodoApplication = ""
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(settings, todoOneDisplay, 0, todo)
	{
		err := r.s.reflowTodo(true)
		require.ErrorIsf(t, err, errTodoApplicationUnset, "error = %v; want errTodoApplicationUnset", err)
	}
	assert.False(t, r.native.listCalls != 0 || len(todo.state.applied) != 0, "reflow touched windows without a Todo application")
}

func TestTodoReflowAppWithoutWindowsIsError(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	r.native.windows = map[string][]historyWindow{}
	err := r.s.reflowTodo(true)
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "todo application com.todo has no window"), "error = %v; want no-window error", err)
	if r.focused.closed != 1 {
		assert.Failf(t, "test failure", "focused window closed %d times; want 1", r.focused.closed)
	}
}

func TestTodoReflowRemembersAndReusesWindowID(t *testing.T) {
	first := newTodoTestWindow("first", Rect{0, 0, 100, 100})
	second := newTodoTestWindow("second", Rect{0, 0, 100, 100})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, first)
	r.native.ids[second] = 8
	noErr(t, r.s.reflowTodo(false))
	if !r.s.todoWindow.known || r.s.todoWindow.id != 7 {
		require.FailNowf(t, "test failure", "remembered = %v, %d; want 7", r.s.todoWindow.known, r.s.todoWindow.id)
	}
	// The application now lists the second window first, but 7 still exists.
	r.native.windows[todoTestApp] = []historyWindow{second, first}
	noErr(t, r.s.reflowTodo(false))
	if len(first.state.applied) != 2 || len(second.state.applied) != 0 {
		assert.Failf(t, "test failure", "remembered window not reused: first %d, second %d placements", len(first.state.applied), len(second.state.applied))
	}
	// Window 7 disappears, so the first listed window becomes the Todo window.
	r.native.windows[todoTestApp] = []historyWindow{second}
	noErr(t, r.s.reflowTodo(false))
	if r.s.todoWindow.id != 8 || len(second.state.applied) != 1 {
		assert.Failf(t, "test failure", "after reset: id %d, second placements %d; want 8 and 1", r.s.todoWindow.id, len(second.state.applied))
	}
}

func TestTodoReflowForgetsWindowWhenAppHasNone(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	noErr(t, r.s.reflowTodo(false))
	r.native.windows = map[string][]historyWindow{}
	{
		err := r.s.reflowTodo(false)
		require.Error(t, err, "reflow succeeded with no Todo window")
	}
	assert.False(t, r.s.todoWindow.known, "remembered window kept after the application lost its windows")
}

func TestTodoReflowNativeUnavailableIsError(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	r.s.todoWindow.native = nil
	{
		err := r.s.reflowTodo(true)
		require.ErrorIsf(t, err, errTodoUnavailable, "error = %v; want errTodoUnavailable", err)
	}
}

func TestTodoReflowListErrorIsReturned(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	r.native.listErr = errors.New("accessibility off")
	{
		err := r.s.reflowTodo(true)
		require.Falsef(t, err == nil || !strings.Contains(err.Error(), "accessibility off"), "error = %v; want the listing error", err)
	}
}

func TestTodoReflowDisabledFocusedAppRefused(t *testing.T) {
	settings := todoTestSettings()
	settings.DisabledApps = []string{"com.focus"}
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	shifted := newTodoTestWindow("a", Rect{0, 0, 800, 800})
	r := newTodoTestRig(settings, todoOneDisplay, 0, todo, shifted)
	err := r.s.reflowTodo(true)
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "disabledApps"), "error = %v; want the disabledApps refusal", err)
	assert.False(t, len(todo.state.applied) != 0 || len(shifted.state.applied) != 0 || todo.brings != 0, "refused reflow still moved or brought windows to front")
	if r.focused.closed != 1 {
		assert.Failf(t, "test failure", "focused window closed %d times; want 1", r.focused.closed)
	}
}

func TestTodoReflowDisabledTodoAppStillPlaced(t *testing.T) {
	// Upstream checks disabledApps only for the frontmost application, so a
	// disabled Todo application's window is still placed in the sidebar.
	settings := todoTestSettings()
	settings.DisabledApps = []string{todoTestApp}
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(settings, todoOneDisplay, 0, todo)
	{
		err := r.s.reflowTodo(false)
		require.NoErrorf(t, err, "reflowTodo: %v", err)
	}
	if len(todo.state.applied) != 1 {
		assert.Failf(t, "test failure", "todo placements = %d; want 1", len(todo.state.applied))
	}
}

func TestTodoReflowPartialFailureKeepsGoing(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{600, 0, 300, 800})
	bad := newTodoTestWindow("bad", Rect{0, 0, 800, 800})
	bad.state.applyErr = errors.New("write refused")
	good := newTodoTestWindow("good", Rect{100, 0, 800, 800})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo, bad, good)
	err := r.s.reflowTodo(false)
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "write refused") || !strings.Contains(err.Error(), "todo placement failures"), "error = %v; want the joined placement failure", err)
	if len(good.state.applied) != 1 || len(todo.state.applied) != 1 {
		assert.Failf(t, "test failure", "good window %d and todo %d placements; want both attempted", len(good.state.applied), len(todo.state.applied))
	}
}

func TestTodoReflowConstrainedTodoWindowIsAccepted(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	todo.state.applyErr = &constrainedPlacementError{Actual: Rect{600, 0, 420, 800}, msg: "minimum width"}
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	{
		err := r.s.reflowTodo(false)
		require.NoErrorf(t, err, "constrained Todo placement reported %v", err)
	}
}

func TestTodoReflowRaisesTodoWindowOnlyWhenAsked(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	noErr(t, r.s.reflowTodo(false))
	if todo.brings != 0 {
		require.FailNowf(t, "test failure", "brought to front %d times without bringToFront", todo.brings)
	}
	noErr(t, r.s.reflowTodo(true))
	if todo.brings != 1 {
		require.FailNowf(t, "test failure", "brought to front %d times with bringToFront; want 1", todo.brings)
	}
	todo.bringErr = errors.New("bring refused")
	{
		err := r.s.reflowTodo(true)
		require.NoErrorf(t, err, "a failed bring-to-front failed the reflow: %v", err)
	}
}

func TestTodoReflowIsNotRecordedInHistory(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	mustPerform(t, r.s, "right-todo")
	if len(r.s.states) != 0 {
		assert.Failf(t, "test failure", "reflow recorded %d history entries", len(r.s.states))
	}
}

func TestTodoPerformNamesDispatchIdentically(t *testing.T) {
	left := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	right := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	a := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, left)
	b := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, right)
	mustShortcut(t, a.s, Shortcut{Key: "Left", Modifiers: []string{"Control"}, Action: "left-todo"})
	mustShortcut(t, b.s, Shortcut{Key: "Right", Modifiers: []string{"Control"}, Action: "right-todo"})
	if !slices.Equal(left.state.applied, right.state.applied) || left.brings != right.brings {
		assert.Failf(t, "test failure", "left-todo %v brings %d; right-todo %v brings %d", left.state.applied, left.brings, right.state.applied, right.brings)
	}
}

func TestTodoReflowTitleBarRunsWithFocusedWindow(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	focused := &fakeWindow{state: fakeState("focus", Rect{}), snapshot: Rect{}}
	focused.state.bundleID, focused.state.bundleAvailable = "com.focus", true
	focused.allWindows = []historyWindow{todo}
	noErr(t, r.s.performTitleBarAction(focused, "left-todo", false))
	if want := []Rect{{600, 0, 400, 800}}; !slices.Equal(todo.state.applied, want) || todo.brings != 1 {
		assert.Failf(t, "test failure", "title bar reflow applied %v brings %d; want %v and one bring", todo.state.applied, todo.brings, want)
	}
	if focused.state.closed != 1 {
		assert.Failf(t, "test failure", "focused window closed %d times; want 1", focused.state.closed)
	}
}

func TestTodoOneShotReflowsWithFreshSession(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	shifted := newTodoTestWindow("a", Rect{0, 0, 800, 800})
	focused := &fakeWindow{state: fakeState("focus", Rect{}), snapshot: Rect{}, allWindows: []historyWindow{todo, shifted}}
	focused.state.bundleID, focused.state.bundleAvailable = "com.focus", true
	native := &fakeTodoNative{windows: map[string][]historyWindow{todoTestApp: {todo}}, ids: map[historyWindow]stackWindowID{todo: 7}}
	open := func() (historyWindow, error) { return focused, nil }
	displays := func() ([]Display, int, error) { return todoOneDisplay, 0, nil }
	noErr(t, performTodoOneShot(todoTestSettings(), open, displays, native))
	if want := []Rect{{600, 0, 400, 800}}; !slices.Equal(todo.state.applied, want) {
		assert.Failf(t, "test failure", "one-shot todo applied %v; want %v", todo.state.applied, want)
	}
	if want := []Rect{{0, 0, 600, 800}}; !slices.Equal(shifted.state.applied, want) {
		assert.Failf(t, "test failure", "one-shot shifted applied %v; want %v", shifted.state.applied, want)
	}
	if todo.brings != 1 {
		assert.Failf(t, "test failure", "one-shot brought to front %d times; want 1", todo.brings)
	}
}

func TestTodoOneShotWithoutApplicationIsError(t *testing.T) {
	settings := todoTestSettings()
	settings.TodoApplication = ""
	open := func() (historyWindow, error) { return &fakeWindow{state: fakeState("focus", Rect{})}, nil }
	displays := func() ([]Display, int, error) { return todoOneDisplay, 0, nil }
	err := performTodoOneShot(settings, open, displays, &fakeTodoNative{})
	require.ErrorIsf(t, err, errTodoApplicationUnset, "error = %v; want errTodoApplicationUnset", err)
}

func TestTodoReflowRemembersIDAcrossSettingsReload(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	noErr(t, r.s.reflowTodo(false))
	r.s.UpdateSettings(todoTestSettings())
	if !r.s.todoWindow.known || r.s.todoWindow.id != 7 || r.s.todoWindow.native == nil {
		assert.Failf(t, "test failure", "reload lost the Todo window: known %v id %d native %v", r.s.todoWindow.known, r.s.todoWindow.id, r.s.todoWindow.native != nil)
	}
	changed := todoTestSettings()
	changed.TodoApplication = "com.other.todo"
	r.s.UpdateSettings(changed)
	assert.False(t, r.s.todoWindow.known, "remembered window kept after the Todo application changed")
}

// The reservation is computed per action from the Todo window (see
// todoReservationFor), so the session's configured gaps never carry it.
func TestTodoSettingsLeaveSessionEdgeGapsUnreserved(t *testing.T) {
	s := newActionSession(todoTestSettings())
	require.False(t, s.edgeGaps.Todo.Active, "settings activated the Todo reservation in the session gaps")
	require.True(t, withoutStage(s.edgeGaps).isZero(), "Todo settings changed the zero gaps of other actions")
}

func TestTodoIsCatalogueKindRejectedWhereStackCycleIs(t *testing.T) {
	for _, name := range []string{"left-todo", "right-todo"} {
		d, ok := LookupAction(name)
		require.Falsef(t, !ok || d.kind != kindTodo, "%s = %+v, %v; want kindTodo", name, d, ok)
		{
			_, err := placementWithCurrentDisplay(Rect{0, 0, 10, 10}, todoOneDisplay, 0, name, 0, 0)
			require.Errorf(t, err, "%s placed a window", name)
		}
		{
			_, _, _, err := parseCommand([]string{name})
			require.NoErrorf(t, err, "CLI rejects %s: %v", name, err)
		}
		{
			_, err := validateShortcuts([]Shortcut{{Key: "Left", Modifiers: []string{"Control"}, Action: name}})
			require.NoErrorf(t, err, "single %s shortcut rejected: %v", name, err)
		}
		for _, group := range [][]string{{"left-half", name}, {name, "right-half"}} {
			{
				_, err := validateShortcuts([]Shortcut{{Key: "Left", Modifiers: []string{"Control"}, Actions: group}})
				require.Errorf(t, err, "%s accepted inside action group %v", name, group)
			}
		}
		{
			_, ok := newWindowActionName(name)
			assert.Falsef(t, ok, "newWindowAction accepted %s", name)
		}
		upstream := map[string]string{"left-todo": "leftTodo", "right-todo": "rightTodo"}[name]
		{
			_, rejected, _, ok := rectangleActionFor(upstream)
			assert.Falsef(t, !ok || !rejected, "rectangle import %s = rejected %v, ok %v; want rejected in cycles", upstream, rejected, ok)
		}
	}
	{
		name, ok := titleBarActionName(68)
		assert.Falsef(t, !ok || name != "left-todo", "title bar raw 68 = %q, %v", name, ok)
	}
	{
		name, ok := titleBarActionName(69)
		assert.Falsef(t, !ok || name != "right-todo", "title bar raw 69 = %q, %v", name, ok)
	}
}

func TestTodoNewWindowSkipsTodoApplicationInTodoMode(t *testing.T) {
	settings := newWindowSettings("left-half")
	f := newNewWindowFixture(t, settings)
	f.session.todoEnabled, f.session.todoModeOn, f.session.todoApplication = true, true, todoTestApp
	todoState := fakeState("todo", Rect{10, 10, 20, 20})
	todoState.bundleID, todoState.bundleAvailable = todoTestApp, true
	f.ctrl.apply(&fakeWindow{state: todoState, snapshot: todoState.frame})
	if todoState.applyCalls != 0 || todoState.closed != 1 {
		assert.Failf(t, "test failure", "Todo window: applies %d closes %d; want 0 and 1", todoState.applyCalls, todoState.closed)
	}

	otherState := fakeState("other", Rect{10, 10, 20, 20})
	otherState.bundleID, otherState.bundleAvailable = "com.other", true
	f.ctrl.apply(&fakeWindow{state: otherState, snapshot: otherState.frame})
	if otherState.applyCalls != 1 {
		assert.Failf(t, "test failure", "other window applied %d times; want 1", otherState.applyCalls)
	}
}

func TestTodoNewWindowAppliedWithTodoModeOff(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.session.todoEnabled, f.session.todoModeOn, f.session.todoApplication = true, false, todoTestApp
	st := fakeState("todo", Rect{10, 10, 20, 20})
	st.bundleID, st.bundleAvailable = todoTestApp, true
	f.ctrl.apply(&fakeWindow{state: st, snapshot: st.frame})
	if st.applyCalls != 1 {
		assert.Failf(t, "test failure", "Todo application window with Todo mode off applied %d times; want 1", st.applyCalls)
	}
}

func TestTodoNewWindowExclusionNeedsBundleIdentifier(t *testing.T) {
	s := newActionSession(todoTestSettings())
	unknown := fakeState("u", Rect{})
	w := &fakeWindow{state: unknown}
	assert.False(t, s.isTodoModeWindow(w), "window with an unknown bundle identifier was excluded")
}

func TestTodoOwnProcessWindowIsNotShifted(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{600, 0, 300, 800})
	own := newTodoTestWindow("own", Rect{0, 0, 800, 800})
	own.pid = os.Getpid()
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo, own)
	noErr(t, r.s.reflowTodo(false))
	if len(own.state.applied) != 0 {
		assert.Failf(t, "test failure", "own-process window shifted to %v", own.state.applied)
	}
}

func TestTodoReflowConstrainedRightSidebarAlignsToZoneEdge(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	todo.state.applyErr = &constrainedPlacementError{Actual: Rect{600, 0, 500, 800}, msg: "minimum width"}
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	noErr(t, r.s.reflowTodo(false))
	want := []Rect{{600, 0, 400, 800}, {500, 0, 500, 800}}
	if !slices.Equal(todo.state.applied, want) {
		assert.Failf(t, "test failure", "todo window applied %v; want %v", todo.state.applied, want)
	}
	{
		got := todo.state.frame
		assert.Falsef(t, got.EndX() > 1000 || got.X < 0, "todo window ends at %+v, not on screen", got)
	}
}

func TestTodoReflowConstrainedLeftSidebarAlignsToZoneEdge(t *testing.T) {
	settings := todoTestSettings()
	settings.TodoSidebarSide = todoSideLeft
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	todo.state.applyErr = &constrainedPlacementError{Actual: Rect{100, 0, 500, 800}, msg: "minimum width"}
	r := newTodoTestRig(settings, todoOneDisplay, 0, todo)
	noErr(t, r.s.reflowTodo(false))
	want := []Rect{{0, 0, 400, 800}, {0, 0, 500, 800}}
	if !slices.Equal(todo.state.applied, want) {
		assert.Failf(t, "test failure", "todo window applied %v; want %v", todo.state.applied, want)
	}
}

func TestTodoReflowSuccessfulWriteIsNotCorrected(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	noErr(t, r.s.reflowTodo(false))
	if want := []Rect{{600, 0, 400, 800}}; !slices.Equal(todo.state.applied, want) {
		assert.Failf(t, "test failure", "todo window applied %v; want one write %v", todo.state.applied, want)
	}
}
