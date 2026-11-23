package main

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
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
	s.todoNative = native
	return &todoTestRig{s: s, native: native, todo: todo, focused: focused}
}

func TestTodoReflowRightSidebarShiftsWindowsAndPlacesTodo(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{600, 100, 300, 500})
	shifted := newTodoTestWindow("a", Rect{0, 0, 800, 800})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo, shifted)
	if err := r.s.reflowTodo(false); err != nil {
		t.Fatal(err)
	}
	if want := []Rect{{0, 0, 600, 800}}; !slices.Equal(shifted.state.applied, want) {
		t.Errorf("shifted window applied %v; want %v", shifted.state.applied, want)
	}
	if want := []Rect{{600, 0, 400, 800}}; !slices.Equal(todo.state.applied, want) {
		t.Errorf("todo window applied %v; want %v", todo.state.applied, want)
	}
}

func TestTodoReflowLeftSidebarShiftsWindowsAndPlacesTodo(t *testing.T) {
	settings := todoTestSettings()
	settings.TodoSidebarSide = todoSideLeft
	todo := newTodoTestWindow("todo", Rect{100, 100, 300, 500})
	shifted := newTodoTestWindow("a", Rect{100, 0, 500, 800})
	r := newTodoTestRig(settings, todoOneDisplay, 0, todo, shifted)
	if err := r.s.reflowTodo(false); err != nil {
		t.Fatal(err)
	}
	if want := []Rect{{400, 0, 500, 800}}; !slices.Equal(shifted.state.applied, want) {
		t.Errorf("shifted window applied %v; want %v", shifted.state.applied, want)
	}
	if want := []Rect{{0, 0, 400, 800}}; !slices.Equal(todo.state.applied, want) {
		t.Errorf("todo window applied %v; want %v", todo.state.applied, want)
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
	if err := r.s.reflowTodo(false); err != nil {
		t.Fatal(err)
	}
	if len(elsewhere.state.applied) != 0 {
		t.Errorf("window on another display applied %v", elsewhere.state.applied)
	}
}

func TestTodoReflowExcludesTodoWindowFromShifting(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{700, 0, 300, 800})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	if err := r.s.reflowTodo(false); err != nil {
		t.Fatal(err)
	}
	if len(todo.state.applied) != 1 {
		t.Errorf("todo window applied %d times; want only its own placement", len(todo.state.applied))
	}
}

func TestTodoReflowTodoModeOffMovesTodoWithoutShifting(t *testing.T) {
	settings := todoTestSettings()
	settings.TodoMode = false
	todo := newTodoTestWindow("todo", Rect{600, 0, 300, 800})
	shifted := newTodoTestWindow("a", Rect{0, 0, 800, 800})
	r := newTodoTestRig(settings, todoOneDisplay, 0, todo, shifted)
	if err := r.s.reflowTodo(false); err != nil {
		t.Fatal(err)
	}
	if len(shifted.state.applied) != 0 {
		t.Errorf("window shifted with Todo mode off: %v", shifted.state.applied)
	}
	if want := []Rect{{600, 0, 400, 800}}; !slices.Equal(todo.state.applied, want) {
		t.Errorf("todo window applied %v; want %v", todo.state.applied, want)
	}
}

func TestTodoReflowTodoOffMovesTodoWithoutShifting(t *testing.T) {
	settings := todoTestSettings()
	settings.Todo = false
	todo := newTodoTestWindow("todo", Rect{600, 0, 300, 800})
	shifted := newTodoTestWindow("a", Rect{0, 0, 800, 800})
	r := newTodoTestRig(settings, todoOneDisplay, 0, todo, shifted)
	if err := r.s.reflowTodo(false); err != nil {
		t.Fatal(err)
	}
	if len(shifted.state.applied) != 0 {
		t.Errorf("window shifted with the todo feature off: %v", shifted.state.applied)
	}
	if len(todo.state.applied) != 1 {
		t.Errorf("todo window applied %d times; want 1", len(todo.state.applied))
	}
}

func TestTodoReflowPercentSidebarWidth(t *testing.T) {
	settings := todoTestSettings()
	settings.TodoSidebarWidth = 25
	settings.TodoSidebarWidthUnit = todoWidthPercent
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(settings, todoOneDisplay, 0, todo)
	if err := r.s.reflowTodo(false); err != nil {
		t.Fatal(err)
	}
	if want := []Rect{{750, 0, 250, 800}}; !slices.Equal(todo.state.applied, want) {
		t.Errorf("todo window applied %v; want %v", todo.state.applied, want)
	}
}

func TestTodoReflowAppliesEdgeGapsToSidebarTarget(t *testing.T) {
	settings := todoTestSettings()
	settings.ScreenEdgeGapTop, settings.ScreenEdgeGapBottom = 10, 20
	settings.ScreenEdgeGapLeft, settings.ScreenEdgeGapRight = 30, 40
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	shifted := newTodoTestWindow("a", Rect{0, 0, 800, 800})
	r := newTodoTestRig(settings, todoOneDisplay, 0, todo, shifted)
	if err := r.s.reflowTodo(false); err != nil {
		t.Fatal(err)
	}
	// The usable frame is {30 10 930 770}, so the strip is 400 wide at its right
	// edge, and the other window is shifted to end at the reserved edge 560.
	if want := []Rect{{560, 10, 400, 770}}; !slices.Equal(todo.state.applied, want) {
		t.Errorf("todo window applied %v; want %v", todo.state.applied, want)
	}
	if want := []Rect{{0, 0, 560, 800}}; !slices.Equal(shifted.state.applied, want) {
		t.Errorf("shifted window applied %v; want %v", shifted.state.applied, want)
	}
}

func TestTodoReflowGapSizeInsetsSidebarTarget(t *testing.T) {
	settings := todoTestSettings()
	settings.GapSize = 10
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(settings, todoOneDisplay, 0, todo)
	if err := r.s.reflowTodo(false); err != nil {
		t.Fatal(err)
	}
	want := todoWindowTarget(Rect{0, 0, 1000, 800}, 400, todoSideRight, 10)
	if len(todo.state.applied) != 1 || todo.state.applied[0] != want {
		t.Errorf("todo window applied %v; want %v", todo.state.applied, want)
	}
	if want == (Rect{600, 0, 400, 800}) {
		t.Fatal("gap size did not change the sidebar target")
	}
}

func TestTodoReflowSidebarSideComesFromSettingNotAction(t *testing.T) {
	left := todoTestSettings()
	left.TodoSidebarSide = todoSideLeft
	first := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	second := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	a := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, first)
	b := newTodoTestRig(left, todoOneDisplay, 0, second)
	if err := a.s.Perform("left-todo"); err != nil {
		t.Fatal(err)
	}
	if err := b.s.Perform("right-todo"); err != nil {
		t.Fatal(err)
	}
	if first.state.applied[0] != (Rect{600, 0, 400, 800}) || second.state.applied[0] != (Rect{0, 0, 400, 800}) {
		t.Errorf("sides = %v and %v; want the setting to pick the side", first.state.applied, second.state.applied)
	}
}

func TestTodoReflowNoTodoApplicationIsError(t *testing.T) {
	settings := todoTestSettings()
	settings.TodoApplication = ""
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(settings, todoOneDisplay, 0, todo)
	if err := r.s.reflowTodo(true); !errors.Is(err, errTodoApplicationUnset) {
		t.Fatalf("error = %v; want errTodoApplicationUnset", err)
	}
	if r.native.listCalls != 0 || len(todo.state.applied) != 0 {
		t.Error("reflow touched windows without a Todo application")
	}
}

func TestTodoReflowAppWithoutWindowsIsError(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	r.native.windows = map[string][]historyWindow{}
	err := r.s.reflowTodo(true)
	if err == nil || !strings.Contains(err.Error(), "todo application com.todo has no window") {
		t.Fatalf("error = %v; want no-window error", err)
	}
	if r.focused.closed != 1 {
		t.Errorf("focused window closed %d times; want 1", r.focused.closed)
	}
}

func TestTodoReflowRemembersAndReusesWindowID(t *testing.T) {
	first := newTodoTestWindow("first", Rect{0, 0, 100, 100})
	second := newTodoTestWindow("second", Rect{0, 0, 100, 100})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, first)
	r.native.ids[second] = 8
	if err := r.s.reflowTodo(false); err != nil {
		t.Fatal(err)
	}
	if !r.s.todoWindowKnown || r.s.todoWindowID != 7 {
		t.Fatalf("remembered = %v, %d; want 7", r.s.todoWindowKnown, r.s.todoWindowID)
	}
	// The application now lists the second window first, but 7 still exists.
	r.native.windows[todoTestApp] = []historyWindow{second, first}
	if err := r.s.reflowTodo(false); err != nil {
		t.Fatal(err)
	}
	if len(first.state.applied) != 2 || len(second.state.applied) != 0 {
		t.Errorf("remembered window not reused: first %d, second %d placements", len(first.state.applied), len(second.state.applied))
	}
	// Window 7 disappears, so the first listed window becomes the Todo window.
	r.native.windows[todoTestApp] = []historyWindow{second}
	if err := r.s.reflowTodo(false); err != nil {
		t.Fatal(err)
	}
	if r.s.todoWindowID != 8 || len(second.state.applied) != 1 {
		t.Errorf("after reset: id %d, second placements %d; want 8 and 1", r.s.todoWindowID, len(second.state.applied))
	}
}

func TestTodoReflowForgetsWindowWhenAppHasNone(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	if err := r.s.reflowTodo(false); err != nil {
		t.Fatal(err)
	}
	r.native.windows = map[string][]historyWindow{}
	if err := r.s.reflowTodo(false); err == nil {
		t.Fatal("reflow succeeded with no Todo window")
	}
	if r.s.todoWindowKnown {
		t.Error("remembered window kept after the application lost its windows")
	}
}

func TestTodoReflowNativeUnavailableIsError(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	r.s.todoNative = nil
	if err := r.s.reflowTodo(true); !errors.Is(err, errTodoUnavailable) {
		t.Fatalf("error = %v; want errTodoUnavailable", err)
	}
}

func TestTodoReflowListErrorIsReturned(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	r.native.listErr = errors.New("accessibility off")
	if err := r.s.reflowTodo(true); err == nil || !strings.Contains(err.Error(), "accessibility off") {
		t.Fatalf("error = %v; want the listing error", err)
	}
}

func TestTodoReflowDisabledFocusedAppRefused(t *testing.T) {
	settings := todoTestSettings()
	settings.DisabledApps = []string{"com.focus"}
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	shifted := newTodoTestWindow("a", Rect{0, 0, 800, 800})
	r := newTodoTestRig(settings, todoOneDisplay, 0, todo, shifted)
	err := r.s.reflowTodo(true)
	if err == nil || !strings.Contains(err.Error(), "disabledApps") {
		t.Fatalf("error = %v; want the disabledApps refusal", err)
	}
	if len(todo.state.applied) != 0 || len(shifted.state.applied) != 0 || todo.brings != 0 {
		t.Error("refused reflow still moved or brought windows to front")
	}
	if r.focused.closed != 1 {
		t.Errorf("focused window closed %d times; want 1", r.focused.closed)
	}
}

func TestTodoReflowDisabledTodoAppStillPlaced(t *testing.T) {
	// Upstream checks disabledApps only for the frontmost application, so a
	// disabled Todo application's window is still placed in the sidebar.
	settings := todoTestSettings()
	settings.DisabledApps = []string{todoTestApp}
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(settings, todoOneDisplay, 0, todo)
	if err := r.s.reflowTodo(false); err != nil {
		t.Fatalf("reflowTodo: %v", err)
	}
	if len(todo.state.applied) != 1 {
		t.Errorf("todo placements = %d; want 1", len(todo.state.applied))
	}
}

func TestTodoReflowPartialFailureKeepsGoing(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{600, 0, 300, 800})
	bad := newTodoTestWindow("bad", Rect{0, 0, 800, 800})
	bad.state.applyErr = errors.New("write refused")
	good := newTodoTestWindow("good", Rect{100, 0, 800, 800})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo, bad, good)
	err := r.s.reflowTodo(false)
	if err == nil || !strings.Contains(err.Error(), "write refused") || !strings.Contains(err.Error(), "todo placement failures") {
		t.Fatalf("error = %v; want the joined placement failure", err)
	}
	if len(good.state.applied) != 1 || len(todo.state.applied) != 1 {
		t.Errorf("good window %d and todo %d placements; want both attempted", len(good.state.applied), len(todo.state.applied))
	}
}

func TestTodoReflowConstrainedTodoWindowIsAccepted(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	todo.state.applyErr = &constrainedPlacementError{Actual: Rect{600, 0, 420, 800}, msg: "minimum width"}
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	if err := r.s.reflowTodo(false); err != nil {
		t.Fatalf("constrained Todo placement reported %v", err)
	}
}

func TestTodoReflowRaisesTodoWindowOnlyWhenAsked(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	if err := r.s.reflowTodo(false); err != nil {
		t.Fatal(err)
	}
	if todo.brings != 0 {
		t.Fatalf("brought to front %d times without bringToFront", todo.brings)
	}
	if err := r.s.reflowTodo(true); err != nil {
		t.Fatal(err)
	}
	if todo.brings != 1 {
		t.Fatalf("brought to front %d times with bringToFront; want 1", todo.brings)
	}
	todo.bringErr = errors.New("bring refused")
	if err := r.s.reflowTodo(true); err != nil {
		t.Fatalf("a failed bring-to-front failed the reflow: %v", err)
	}
}

func TestTodoReflowIsNotRecordedInHistory(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	if err := r.s.Perform("right-todo"); err != nil {
		t.Fatal(err)
	}
	if len(r.s.states) != 0 {
		t.Errorf("reflow recorded %d history entries", len(r.s.states))
	}
}

func TestTodoPerformNamesDispatchIdentically(t *testing.T) {
	left := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	right := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	a := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, left)
	b := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, right)
	if err := a.s.PerformShortcut(Shortcut{Key: "Left", Modifiers: []string{"Control"}, Action: "left-todo"}); err != nil {
		t.Fatal(err)
	}
	if err := b.s.PerformShortcut(Shortcut{Key: "Right", Modifiers: []string{"Control"}, Action: "right-todo"}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(left.state.applied, right.state.applied) || left.brings != right.brings {
		t.Errorf("left-todo %v brings %d; right-todo %v brings %d", left.state.applied, left.brings, right.state.applied, right.brings)
	}
}

func TestTodoReflowTitleBarRunsWithFocusedWindow(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	focused := &fakeWindow{state: fakeState("focus", Rect{}), snapshot: Rect{}}
	focused.state.bundleID, focused.state.bundleAvailable = "com.focus", true
	focused.allWindows = []historyWindow{todo}
	if err := r.s.performTitleBarAction(focused, "left-todo", false); err != nil {
		t.Fatal(err)
	}
	if want := []Rect{{600, 0, 400, 800}}; !slices.Equal(todo.state.applied, want) || todo.brings != 1 {
		t.Errorf("title bar reflow applied %v brings %d; want %v and one bring", todo.state.applied, todo.brings, want)
	}
	if focused.state.closed != 1 {
		t.Errorf("focused window closed %d times; want 1", focused.state.closed)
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
	if err := performTodoOneShot(todoTestSettings(), open, displays, native); err != nil {
		t.Fatal(err)
	}
	if want := []Rect{{600, 0, 400, 800}}; !slices.Equal(todo.state.applied, want) {
		t.Errorf("one-shot todo applied %v; want %v", todo.state.applied, want)
	}
	if want := []Rect{{0, 0, 600, 800}}; !slices.Equal(shifted.state.applied, want) {
		t.Errorf("one-shot shifted applied %v; want %v", shifted.state.applied, want)
	}
	if todo.brings != 1 {
		t.Errorf("one-shot brought to front %d times; want 1", todo.brings)
	}
}

func TestTodoOneShotWithoutApplicationIsError(t *testing.T) {
	settings := todoTestSettings()
	settings.TodoApplication = ""
	open := func() (historyWindow, error) { return &fakeWindow{state: fakeState("focus", Rect{})}, nil }
	displays := func() ([]Display, int, error) { return todoOneDisplay, 0, nil }
	err := performTodoOneShot(settings, open, displays, &fakeTodoNative{})
	if !errors.Is(err, errTodoApplicationUnset) {
		t.Fatalf("error = %v; want errTodoApplicationUnset", err)
	}
}

func TestTodoReflowRemembersIDAcrossSettingsReload(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	if err := r.s.reflowTodo(false); err != nil {
		t.Fatal(err)
	}
	r.s.UpdateSettings(todoTestSettings())
	if !r.s.todoWindowKnown || r.s.todoWindowID != 7 || r.s.todoNative == nil {
		t.Errorf("reload lost the Todo window: known %v id %d native %v", r.s.todoWindowKnown, r.s.todoWindowID, r.s.todoNative != nil)
	}
	changed := todoTestSettings()
	changed.TodoApplication = "com.other.todo"
	r.s.UpdateSettings(changed)
	if r.s.todoWindowKnown {
		t.Error("remembered window kept after the Todo application changed")
	}
}

// The reservation is computed per action from the Todo window (see
// todoReservationFor), so the session's configured gaps never carry it.
func TestTodoSettingsLeaveSessionEdgeGapsUnreserved(t *testing.T) {
	s := newActionSession(todoTestSettings())
	if s.edgeGaps.Todo.Active {
		t.Fatal("settings activated the Todo reservation in the session gaps")
	}
	if !withoutStage(s.edgeGaps).isZero() {
		t.Fatal("Todo settings changed the zero gaps of other actions")
	}
}

func TestTodoIsCatalogueKindRejectedWhereStackCycleIs(t *testing.T) {
	for _, name := range []string{"left-todo", "right-todo"} {
		d, ok := LookupAction(name)
		if !ok || d.kind != kindTodo {
			t.Fatalf("%s = %+v, %v; want kindTodo", name, d, ok)
		}
		if _, err := placementWithCurrentDisplay(Rect{0, 0, 10, 10}, todoOneDisplay, 0, name, 0, 0); err == nil {
			t.Errorf("%s placed a window", name)
		}
		if _, _, _, err := parseCommand([]string{name}); err != nil {
			t.Errorf("CLI rejects %s: %v", name, err)
		}
		if _, err := validateShortcuts([]Shortcut{{Key: "Left", Modifiers: []string{"Control"}, Action: name}}); err != nil {
			t.Errorf("single %s shortcut rejected: %v", name, err)
		}
		for _, group := range [][]string{{"left-half", name}, {name, "right-half"}} {
			if _, err := validateShortcuts([]Shortcut{{Key: "Left", Modifiers: []string{"Control"}, Actions: group}}); err == nil {
				t.Errorf("%s accepted inside action group %v", name, group)
			}
		}
		if _, ok := newWindowActionName(name); ok {
			t.Errorf("newWindowAction accepted %s", name)
		}
		upstream := map[string]string{"left-todo": "leftTodo", "right-todo": "rightTodo"}[name]
		if _, rejected, _, ok := rectangleActionFor(upstream); !ok || !rejected {
			t.Errorf("rectangle import %s = rejected %v, ok %v; want rejected in cycles", upstream, rejected, ok)
		}
	}
	if name, ok := titleBarActionName(68); !ok || name != "left-todo" {
		t.Errorf("title bar raw 68 = %q, %v", name, ok)
	}
	if name, ok := titleBarActionName(69); !ok || name != "right-todo" {
		t.Errorf("title bar raw 69 = %q, %v", name, ok)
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
		t.Errorf("Todo window: applies %d closes %d; want 0 and 1", todoState.applyCalls, todoState.closed)
	}

	otherState := fakeState("other", Rect{10, 10, 20, 20})
	otherState.bundleID, otherState.bundleAvailable = "com.other", true
	f.ctrl.apply(&fakeWindow{state: otherState, snapshot: otherState.frame})
	if otherState.applyCalls != 1 {
		t.Errorf("other window applied %d times; want 1", otherState.applyCalls)
	}
}

func TestTodoNewWindowAppliedWithTodoModeOff(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.session.todoEnabled, f.session.todoModeOn, f.session.todoApplication = true, false, todoTestApp
	st := fakeState("todo", Rect{10, 10, 20, 20})
	st.bundleID, st.bundleAvailable = todoTestApp, true
	f.ctrl.apply(&fakeWindow{state: st, snapshot: st.frame})
	if st.applyCalls != 1 {
		t.Errorf("Todo application window with Todo mode off applied %d times; want 1", st.applyCalls)
	}
}

func TestTodoNewWindowExclusionNeedsBundleIdentifier(t *testing.T) {
	s := newActionSession(todoTestSettings())
	unknown := fakeState("u", Rect{})
	w := &fakeWindow{state: unknown}
	if s.isTodoModeWindow(w) {
		t.Error("window with an unknown bundle identifier was excluded")
	}
}

func TestTodoOwnProcessWindowIsNotShifted(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{600, 0, 300, 800})
	own := newTodoTestWindow("own", Rect{0, 0, 800, 800})
	own.pid = os.Getpid()
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo, own)
	if err := r.s.reflowTodo(false); err != nil {
		t.Fatal(err)
	}
	if len(own.state.applied) != 0 {
		t.Errorf("own-process window shifted to %v", own.state.applied)
	}
}

func TestTodoReflowConstrainedRightSidebarAlignsToZoneEdge(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	todo.state.applyErr = &constrainedPlacementError{Actual: Rect{600, 0, 500, 800}, msg: "minimum width"}
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	if err := r.s.reflowTodo(false); err != nil {
		t.Fatal(err)
	}
	want := []Rect{{600, 0, 400, 800}, {500, 0, 500, 800}}
	if !slices.Equal(todo.state.applied, want) {
		t.Errorf("todo window applied %v; want %v", todo.state.applied, want)
	}
	if got := todo.state.frame; got.maxX() > 1000 || got.X < 0 {
		t.Errorf("todo window ends at %+v, not on screen", got)
	}
}

func TestTodoReflowConstrainedLeftSidebarAlignsToZoneEdge(t *testing.T) {
	settings := todoTestSettings()
	settings.TodoSidebarSide = todoSideLeft
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	todo.state.applyErr = &constrainedPlacementError{Actual: Rect{100, 0, 500, 800}, msg: "minimum width"}
	r := newTodoTestRig(settings, todoOneDisplay, 0, todo)
	if err := r.s.reflowTodo(false); err != nil {
		t.Fatal(err)
	}
	want := []Rect{{0, 0, 400, 800}, {0, 0, 500, 800}}
	if !slices.Equal(todo.state.applied, want) {
		t.Errorf("todo window applied %v; want %v", todo.state.applied, want)
	}
}

func TestTodoReflowSuccessfulWriteIsNotCorrected(t *testing.T) {
	todo := newTodoTestWindow("todo", Rect{0, 0, 100, 100})
	r := newTodoTestRig(todoTestSettings(), todoOneDisplay, 0, todo)
	if err := r.s.reflowTodo(false); err != nil {
		t.Fatal(err)
	}
	if want := []Rect{{600, 0, 400, 800}}; !slices.Equal(todo.state.applied, want) {
		t.Errorf("todo window applied %v; want one write %v", todo.state.applied, want)
	}
}
