package main

import (
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// reservedFakeWindow is a fake window of an unrelated application.
func reservedFakeWindow(id string, frame Rect) *fakeWindow {
	st := fakeState(id, frame)
	st.bundleID, st.bundleAvailable = "com.other", true
	return &fakeWindow{state: st, snapshot: frame}
}

// reservedTodoWindow is a fake window of the Todo application, identified as 7
// by fakeTodoNative.
func reservedTodoWindow(frame Rect) *fakeWindow {
	w := reservedFakeWindow("todo", frame)
	w.state.bundleID = todoTestApp
	return w
}

// reservedRig is a session whose focused window is focus, whose Todo window is
// todo, and whose all-application enumeration is todo followed by others.
type reservedRig struct {
	s      *actionSession
	native *fakeTodoNative
	todo   *fakeWindow
	focus  *fakeWindow
}

func newReservedRig(settings SettingsSnapshot, displays []Display, primary int, todoFrame, focusFrame Rect, others ...historyWindow) *reservedRig {
	todo := reservedTodoWindow(todoFrame)
	native := &fakeTodoNative{
		windows: map[string][]historyWindow{todoTestApp: {todo}},
		ids:     map[historyWindow]stackWindowID{todo: 7},
	}
	focus := reservedFakeWindow("focus", focusFrame)
	focus.allWindows = append([]historyWindow{todo}, others...)
	s := newActionSession(settings)
	s.open = func() (historyWindow, error) { return focus, nil }
	s.displays = func() ([]Display, int, error) { return displays, primary, nil }
	s.todoNative = native
	s.activeAppArrangement = s.arrangeMultiWindow
	return &reservedRig{s: s, native: native, todo: todo, focus: focus}
}

// reservedDisplay is a display whose usable frame equals its frame.
func reservedDisplay(frame Rect) Display {
	return Display{Frame: frame, Visible: frame}
}

func TestTodoReservedAreaConfinesSingleWindowOnTodoDisplay(t *testing.T) {
	tests := []struct {
		action string
		want   Rect
	}{
		{"maximize", Rect{0, 0, 600, 800}},
		{"left-half", Rect{0, 0, 300, 800}},
		{"right-half", Rect{300, 0, 300, 800}},
	}
	for _, tt := range tests {
		t.Run(tt.action, func(t *testing.T) {
			r := newReservedRig(todoTestSettings(), todoOneDisplay, 0, Rect{600, 100, 300, 500}, Rect{100, 100, 300, 300})
			mustPerform(t, r.s, tt.action)
			if want := []Rect{tt.want}; !slices.Equal(r.focus.state.applied, want) {
				assert.Failf(t, "test failure", "%s applied %v; want %v", tt.action, r.focus.state.applied, want)
			}
		})
	}
}

func TestTodoReservedAreaLeftSidebarStartsAfterSidebar(t *testing.T) {
	settings := todoTestSettings()
	settings.TodoSidebarSide = todoSideLeft
	r := newReservedRig(settings, todoOneDisplay, 0, Rect{100, 100, 300, 500}, Rect{600, 100, 300, 300})
	mustPerform(t, r.s, "maximize")
	if want := []Rect{{400, 0, 600, 800}}; !slices.Equal(r.focus.state.applied, want) {
		assert.Failf(t, "test failure", "maximize applied %v; want %v", r.focus.state.applied, want)
	}
}

func TestTodoReservedAreaDoesNotConfineTodoWindowItself(t *testing.T) {
	r := newReservedRig(todoTestSettings(), todoOneDisplay, 0, Rect{600, 100, 300, 500}, Rect{600, 100, 300, 500})
	r.s.open = func() (historyWindow, error) { return r.todo, nil }
	mustPerform(t, r.s, "maximize")
	if want := []Rect{{0, 0, 1000, 800}}; !slices.Equal(r.todo.state.applied, want) {
		assert.Failf(t, "test failure", "todo window maximized to %v; want %v", r.todo.state.applied, want)
	}
}

func TestTodoReservedAreaLeavesOtherDisplayUnaffected(t *testing.T) {
	displays := []Display{
		reservedDisplay(Rect{0, 0, 1000, 800}),
		reservedDisplay(Rect{1000, 0, 1000, 800}),
	}
	r := newReservedRig(todoTestSettings(), displays, 0, Rect{600, 100, 300, 500}, Rect{1100, 100, 300, 300})
	mustPerform(t, r.s, "maximize")
	if want := []Rect{{1000, 0, 1000, 800}}; !slices.Equal(r.focus.state.applied, want) {
		assert.Failf(t, "test failure", "maximize on the other display applied %v; want %v", r.focus.state.applied, want)
	}
}

func TestTodoReservedAreaNeedsTodoAndTodoMode(t *testing.T) {
	tests := map[string]func(*SettingsSnapshot){
		"todo mode off": func(s *SettingsSnapshot) { s.TodoMode = false },
		"todo off":      func(s *SettingsSnapshot) { s.Todo = false },
	}
	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			settings := todoTestSettings()
			change(&settings)
			r := newReservedRig(settings, todoOneDisplay, 0, Rect{600, 100, 300, 500}, Rect{100, 100, 300, 300})
			mustPerform(t, r.s, "maximize")
			if want := []Rect{{0, 0, 1000, 800}}; !slices.Equal(r.focus.state.applied, want) {
				assert.Failf(t, "test failure", "maximize applied %v; want the whole display %v", r.focus.state.applied, want)
			}
			if r.native.listCalls != 0 {
				assert.Failf(t, "test failure", "looked up the Todo window %d times with %s; want none", r.native.listCalls, name)
			}
		})
	}
}

func TestTodoReservedAreaLookupFailureProceedsUnreserved(t *testing.T) {
	tests := map[string]func(*fakeTodoNative){
		"native error": func(f *fakeTodoNative) { f.listErr = errors.New("accessibility unavailable") },
		"no windows":   func(f *fakeTodoNative) { f.windows = map[string][]historyWindow{} },
	}
	for name, breakNative := range tests {
		t.Run(name, func(t *testing.T) {
			r := newReservedRig(todoTestSettings(), todoOneDisplay, 0, Rect{600, 100, 300, 500}, Rect{100, 100, 300, 300})
			breakNative(r.native)
			{
				err := r.s.Perform("maximize")
				require.NoErrorf(t, err, "maximize failed: %v", err)
			}
			if want := []Rect{{0, 0, 1000, 800}}; !slices.Equal(r.focus.state.applied, want) {
				assert.Failf(t, "test failure", "maximize applied %v; want %v", r.focus.state.applied, want)
			}
		})
	}
}

func TestTodoReservedAreaMultiWindowTilesReservedFrameAndSkipsTodo(t *testing.T) {
	a := reservedFakeWindow("a", Rect{0, 0, 400, 400})
	b := reservedFakeWindow("b", Rect{500, 300, 300, 300})
	r := newReservedRig(todoTestSettings(), todoOneDisplay, 0, Rect{600, 100, 300, 500}, Rect{100, 100, 300, 300}, a, b)
	mustPerform(t, r.s, "tile-all")
	if len(r.todo.state.applied) != 0 {
		assert.Failf(t, "test failure", "tile-all moved the Todo window to %v", r.todo.state.applied)
	}
	want, err := PlanWindowFrames(Rect{0, 0, 600, 800}, 2)
	require.NoError(t, err)
	if !slices.Equal(a.state.applied, want[:1]) || !slices.Equal(b.state.applied, want[1:]) {
		assert.Failf(t, "test failure", "tile-all applied a=%v b=%v; want %v", a.state.applied, b.state.applied, want)
	}
}

func TestTodoReservedAreaMultiWindowWithoutTodoModeExcludesOnly(t *testing.T) {
	settings := todoTestSettings()
	settings.TodoMode = false
	a := reservedFakeWindow("a", Rect{0, 0, 400, 400})
	r := newReservedRig(settings, todoOneDisplay, 0, Rect{600, 100, 300, 500}, Rect{100, 100, 300, 300}, a)
	mustPerform(t, r.s, "tile-all")
	if len(r.todo.state.applied) != 0 {
		assert.Failf(t, "test failure", "tile-all moved the Todo window to %v with todoMode off", r.todo.state.applied)
	}
	want, err := PlanWindowFrames(Rect{0, 0, 1000, 800}, 1)
	require.NoError(t, err)
	if !slices.Equal(a.state.applied, want) {
		assert.Failf(t, "test failure", "tile-all applied %v with todoMode off; want the whole display %v", a.state.applied, want)
	}
}

func TestTodoReservedAreaMultiWindowLookupFailureKeepsTodoWindow(t *testing.T) {
	a := reservedFakeWindow("a", Rect{0, 0, 400, 400})
	r := newReservedRig(todoTestSettings(), todoOneDisplay, 0, Rect{600, 100, 300, 500}, Rect{100, 100, 300, 300}, a)
	r.native.listErr = errors.New("accessibility unavailable")
	{
		err := r.s.Perform("tile-all")
		require.NoErrorf(t, err, "tile-all failed: %v", err)
	}
	if len(a.state.applied) != 1 {
		assert.Failf(t, "test failure", "tile-all placed %d windows; want 1", len(a.state.applied))
	}
	assert.True(t, (len(r.todo.state.applied)) != (0), "tile-all skipped the Todo window although the lookup failed")
}

func TestTodoReservedAreaReverseAllSkipsTodoWindow(t *testing.T) {
	a := reservedFakeWindow("a", Rect{0, 0, 400, 400})
	r := newReservedRig(todoTestSettings(), todoOneDisplay, 0, Rect{600, 100, 300, 500}, Rect{100, 100, 300, 300}, a)
	mustPerform(t, r.s, "reverse-all")
	if len(r.todo.state.applied) != 0 {
		assert.Failf(t, "test failure", "reverse-all moved the Todo window to %v", r.todo.state.applied)
	}
	want, err := PlanReverseAllFrames(Rect{0, 0, 600, 800}, []Rect{a.Frame()})
	require.NoError(t, err)
	if !slices.Equal(a.state.applied, want) {
		assert.Failf(t, "test failure", "reverse-all applied %v; want %v within the reserved frame", a.state.applied, want)
	}
}

func TestTodoReservedAreaStackCycleSkipsTodoWindow(t *testing.T) {
	same := Rect{0, 0, 500, 500}
	order := []stackCycleWindow{{ID: 1, PID: 1, Frame: same}, {ID: 7, PID: 2, Frame: same}, {ID: 2, PID: 3, Frame: same}}
	run := func(settings SettingsSnapshot) []stackWindowID {
		r := newReservedRig(settings, todoOneDisplay, 0, Rect{600, 100, 300, 500}, same)
		native := &fakeStackNative{order: append([]stackCycleWindow(nil), order...)}
		r.s.stackNative = native
		// Backward from the focused window 1 reaches 7 first when it is in the stack.
		noErr(t, r.s.cycleStackedWindows(false))
		return native.raises
	}
	{
		got := run(DefaultSettings())
		require.Equalf(t, []stackWindowID{7}, got, "control cycle raised %v; want the Todo window 7 when todo is off", got)
	}
	{
		got := run(todoTestSettings())
		assert.Equalf(t, []stackWindowID{2}, got, "cycle with todo on raised %v; want 2 with the Todo window skipped", got)
	}
}

func TestTodoReservedAreaOneShotPlacementRespectsReservation(t *testing.T) {
	focus := reservedFakeWindow("focus", Rect{100, 100, 300, 300})
	todo := reservedTodoWindow(Rect{600, 100, 300, 500})
	native := &fakeTodoNative{windows: map[string][]historyWindow{todoTestApp: {todo}}, ids: map[historyWindow]stackWindowID{todo: 7}}
	open := func() (historyWindow, error) { return focus, nil }
	displays := func() ([]Display, int, error) { return todoOneDisplay, 0, nil }
	noCursor := func() (float64, float64, bool) { return 0, 0, false }
	noWarp := func(x, y float64) bool { return false }
	noErr(t, performOneShotPlacement("maximize", todoTestSettings(), oneShotPlacementDeps{
		open:           open,
		displays:       displays,
		cursorLocation: noCursor,
		warpCursor:     noWarp,
		todoNative:     native,
	}, nil))
	if want := []Rect{{0, 0, 600, 800}}; !slices.Equal(focus.state.applied, want) {
		assert.Failf(t, "test failure", "one-shot maximize applied %v; want %v", focus.state.applied, want)
	}
	// Without a Todo source, the one-shot path keeps the whole display.
	focus.state.applied = nil
	noErr(t, performOneShotPlacement("maximize", todoTestSettings(), oneShotPlacementDeps{
		open:           open,
		displays:       displays,
		cursorLocation: noCursor,
		warpCursor:     noWarp,
	}, nil))
	if want := []Rect{{0, 0, 1000, 800}}; !slices.Equal(focus.state.applied, want) {
		assert.Failf(t, "test failure", "one-shot maximize without a Todo source applied %v; want %v", focus.state.applied, want)
	}
}

func TestTodoReservedAreaOneShotMultiWindowSkipsTodo(t *testing.T) {
	a := reservedFakeWindow("a", Rect{0, 0, 400, 400})
	todo := reservedTodoWindow(Rect{600, 100, 300, 500})
	focus := reservedFakeWindow("focus", Rect{100, 100, 300, 300})
	focus.allWindows = []historyWindow{todo, a}
	native := &fakeTodoNative{windows: map[string][]historyWindow{todoTestApp: {todo}}, ids: map[historyWindow]stackWindowID{todo: 7}}
	open := func() (historyWindow, error) { return focus, nil }
	displays := func() ([]Display, int, error) { return todoOneDisplay, 0, nil }
	noErr(t, performMultiWindowOneShot("tile-all", todoTestSettings(), open, displays, native))
	if len(todo.state.applied) != 0 {
		assert.Failf(t, "test failure", "one-shot tile-all moved the Todo window to %v", todo.state.applied)
	}
	want, err := PlanWindowFrames(Rect{0, 0, 600, 800}, 1)
	require.NoError(t, err)
	if !slices.Equal(a.state.applied, want) {
		assert.Failf(t, "test failure", "one-shot tile-all applied %v; want %v", a.state.applied, want)
	}
}
