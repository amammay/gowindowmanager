package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// fakeMouseButtonNative stands in for the active tap and the window lookup. The
// queue holds presses that Take pops, as the tap would have queued them.
type fakeMouseButtonNative struct {
	startErr  error
	bindErr   error
	running   bool
	starts    int
	stops     int
	bound     []mouseButtonBinding
	binds     int
	held      bool
	queue     []mouseButtonPress
	windowErr error
	// underState is the window the lookup finds, and lookups records each call.
	underState *fakeWindowState
	lookups    []mouseButtonLookup
	beeps      int
}

type mouseButtonLookup struct {
	at       Point
	windowID uint32
}

func (f *fakeMouseButtonNative) Start() error {
	f.starts++
	if f.startErr != nil {
		return f.startErr
	}
	f.running = true
	return nil
}

func (f *fakeMouseButtonNative) Stop() {
	f.stops++
	f.running = false
}

func (f *fakeMouseButtonNative) Bind(bindings []mouseButtonBinding) error {
	f.binds++
	if f.bindErr != nil {
		return f.bindErr
	}
	f.bound = append([]mouseButtonBinding(nil), bindings...)
	return nil
}

func (f *fakeMouseButtonNative) Held() bool { return f.held }

func (f *fakeMouseButtonNative) Take() (mouseButtonPress, bool) {
	if len(f.queue) == 0 {
		return mouseButtonPress{}, false
	}
	p := f.queue[0]
	f.queue = f.queue[1:]
	return p, true
}

func (f *fakeMouseButtonNative) WindowAt(at Point, windowID uint32, _ cursorLookupOptions) (historyWindow, error) {
	f.lookups = append(f.lookups, mouseButtonLookup{at: at, windowID: windowID})
	if f.windowErr != nil {
		return nil, f.windowErr
	}
	return &fakeWindow{state: f.underState, snapshot: f.underState.frame}, nil
}

func (f *fakeMouseButtonNative) Beep() { f.beeps++ }

type mouseButtonFixture struct {
	native       *fakeMouseButtonNative
	session      *actionSession
	ctrl         *mouseButtonController
	focused      *fakeWindowState
	under        *fakeWindowState
	focusedOpens int
	performs     []Shortcut
	logs         []string
}

// newMouseButtonFixture builds a session whose focused window is "focused" and
// whose window under the pointer is "under". Presses run through the focused
// path unless the test changes perform.
func newMouseButtonFixture(t *testing.T, underCursor bool) *mouseButtonFixture {
	t.Helper()
	f := &mouseButtonFixture{
		native:  &fakeMouseButtonNative{},
		focused: fakeState("focused", Rect{10, 10, 100, 100}),
		under:   fakeState("under", Rect{200, 200, 100, 100}),
	}
	f.native.underState = f.under
	backend := &fakeHistoryBackend{
		states:      map[string]*fakeWindowState{"focused": f.focused, "under": f.under},
		displayList: []Display{{Visible: Rect{0, 0, 1000, 1000}}},
	}
	f.session = newFakeSession(backend, false)
	f.session.open = func() (historyWindow, error) {
		f.focusedOpens++
		return backend.open()
	}
	backend.next = []string{"focused", "focused", "focused"}
	f.session.logf = func(format string, args ...any) { f.logs = append(f.logs, format) }
	t.Cleanup(f.session.Close)
	f.ctrl = &mouseButtonController{
		native:  f.native,
		session: f.session,
		logf:    func(format string, args ...any) { f.logs = append(f.logs, format) },
	}
	f.ctrl.perform = func(s Shortcut) error {
		f.performs = append(f.performs, s)
		return f.session.PerformShortcut(s)
	}
	s := DefaultSettings()
	s.MouseButtonShortcutsUseWindowUnderCursor = underCursor
	f.ctrl.Sync(s)
	return f
}

// bindAndPress binds shortcuts, queues one trigger for the shortcut at index, and polls.
func (f *mouseButtonFixture) bindAndPress(t *testing.T, shortcuts []Shortcut, index int, windowID uint32) {
	t.Helper()
	f.ctrl.SetShortcuts(shortcuts)
	f.native.queue = append(f.native.queue, mouseButtonPress{Index: index, Location: Point{250, 250}, WindowID: windowID})
	f.ctrl.Poll()
}

var mouseLeftHalf = Shortcut{Key: "Button4", Action: "left-half"}
var mouseRightHalf = Shortcut{Key: "Button4", Modifiers: []string{"Option"}, Action: "right-half"}

func TestMouseButtonTapFollowsBindings(t *testing.T) {
	f := newMouseButtonFixture(t, false)
	f.ctrl.SetShortcuts([]Shortcut{mouseLeftHalf})
	if !f.native.running || f.native.starts != 1 {
		require.FailNowf(t, "test failure", "bound shortcut: running=%v starts=%d; want a started tap", f.native.running, f.native.starts)
	}
	if len(f.native.bound) != 1 || f.native.bound[0].Button != 3 {
		require.FailNowf(t, "test failure", "native bound %+v; want one Button4 binding", f.native.bound)
	}
	f.ctrl.SetShortcuts(nil)
	if f.native.running || f.native.stops != 1 {
		require.FailNowf(t, "test failure", "cleared set: running=%v stops=%d; want the tap stopped", f.native.running, f.native.stops)
	}
}

func TestMouseButtonKeyboardOnlySetLeavesTapOff(t *testing.T) {
	f := newMouseButtonFixture(t, false)
	f.ctrl.SetShortcuts([]Shortcut{{Key: "A", Modifiers: []string{"Control"}, Action: "left-half"}})
	if f.native.starts != 0 || f.native.running || len(f.native.bound) != 0 {
		require.FailNowf(t, "test failure", "keyboard-only set started the tap: starts=%d bound=%+v", f.native.starts, f.native.bound)
	}
}

func TestMouseButtonTapStaysUpWhilePressIsHeld(t *testing.T) {
	f := newMouseButtonFixture(t, false)
	f.ctrl.SetShortcuts([]Shortcut{mouseLeftHalf})
	f.native.held = true
	f.ctrl.SetShortcuts(nil)
	f.ctrl.Poll()
	require.True(t, f.native.running, "tap stopped while a swallowed press was still held")
	f.native.held = false
	f.ctrl.Poll()
	require.False(t, f.native.running, "tap still running after the held press was released")
}

func TestMouseButtonStartFailureIsLoggedOnce(t *testing.T) {
	f := newMouseButtonFixture(t, false)
	f.native.startErr = errors.New("no input monitoring")
	f.ctrl.SetShortcuts([]Shortcut{mouseLeftHalf})
	f.ctrl.Poll()
	f.ctrl.Poll()
	require.False(t, f.native.running, "tap reported running after a failed start")
	{
		n := countLogs(f.logs, "mouse button shortcuts unavailable")
		require.Equalf(t, 1, n, "start failure logged %d times; want once", n)
	}
	f.native.startErr = nil
	f.ctrl.Poll()
	require.True(t, f.native.running, "poll did not retry the start")
}

func TestMouseButtonBindFailureKeepsPreviousSet(t *testing.T) {
	f := newMouseButtonFixture(t, false)
	f.ctrl.SetShortcuts([]Shortcut{mouseLeftHalf})
	f.native.bindErr = errors.New("too many")
	f.ctrl.SetShortcuts([]Shortcut{mouseRightHalf})
	if len(f.ctrl.shortcuts) != 1 || f.ctrl.shortcuts[0].Action != "left-half" {
		require.FailNowf(t, "test failure", "bind failure changed the bound set to %+v", f.ctrl.shortcuts)
	}
	if countLogs(f.logs, "not bound") != 1 {
		require.FailNowf(t, "test failure", "bind failure not logged: %v", f.logs)
	}
}

func TestMouseButtonPressRunsFocusedWindowByDefault(t *testing.T) {
	f := newMouseButtonFixture(t, false)
	f.bindAndPress(t, []Shortcut{mouseLeftHalf}, 0, 77)
	if len(f.performs) != 1 || f.focused.applyCalls != 1 {
		require.FailNowf(t, "test failure", "performs=%d focused applies=%d; want the focused path", len(f.performs), f.focused.applyCalls)
	}
	if len(f.native.lookups) != 0 || f.under.applyCalls != 0 {
		require.FailNowf(t, "test failure", "the window under the pointer was used with the setting off: lookups=%+v", f.native.lookups)
	}
}

func TestMouseButtonPressUnderCursorActsWithoutFocus(t *testing.T) {
	f := newMouseButtonFixture(t, true)
	f.bindAndPress(t, []Shortcut{mouseLeftHalf}, 0, 77)
	if len(f.native.lookups) != 1 || f.native.lookups[0].windowID != 77 || f.native.lookups[0].at != (Point{250, 250}) {
		require.FailNowf(t, "test failure", "lookup = %+v; want the press location and window id", f.native.lookups)
	}
	if f.under.applyCalls != 1 || f.under.frame.X != 0 || f.under.frame.Width != 500 {
		require.FailNowf(t, "test failure", "window under the pointer: applies=%d frame=%+v; want the left half", f.under.applyCalls, f.under.frame)
	}
	if f.focusedOpens != 0 || f.focused.applyCalls != 0 {
		require.FailNowf(t, "test failure", "focused window was opened or moved (opens=%d applies=%d); the press must not focus or act on it", f.focusedOpens, f.focused.applyCalls)
	}
	if len(f.performs) != 0 {
		require.FailNowf(t, "test failure", "focused path ran with the setting on: %+v", f.performs)
	}
}

func TestMouseButtonUnderCursorCycleStaysOnThatWindow(t *testing.T) {
	f := newMouseButtonFixture(t, true)
	group := Shortcut{Key: "Button4", Modifiers: []string{"Option"}, Actions: []string{"left-half", "right-half"}}
	f.bindAndPress(t, []Shortcut{group}, 0, 77)
	f.bindAndPress(t, []Shortcut{group}, 0, 77)
	if f.under.applyCalls != 2 {
		require.FailNowf(t, "test failure", "applies on the window under the pointer = %d; want 2", f.under.applyCalls)
	}
	first, second := f.under.applied[0], f.under.applied[1]
	require.Falsef(t, first.X != 0 || first.Width != 500 || second.X != 500 || second.Width != 500, "cycle applied %+v then %+v; want left half then right half", first, second)
	if f.focused.applyCalls != 0 || f.focusedOpens != 0 {
		require.FailNowf(t, "test failure", "cycle touched the focused window: applies=%d opens=%d", f.focused.applyCalls, f.focusedOpens)
	}
}

func TestMouseButtonUnderCursorWithNoWindowBeeps(t *testing.T) {
	f := newMouseButtonFixture(t, true)
	f.native.windowErr = errors.New("no window under the pointer")
	f.bindAndPress(t, []Shortcut{mouseLeftHalf}, 0, 0)
	if f.native.beeps != 1 {
		require.FailNowf(t, "test failure", "beeps = %d; want 1", f.native.beeps)
	}
	require.False(t, f.under.applyCalls != 0 || f.focused.applyCalls != 0 || f.focusedOpens != 0, "a press with no window still acted on a window")
}

func TestMouseButtonTodoBindingUsesFocusedPath(t *testing.T) {
	f := newMouseButtonFixture(t, true)
	var got []Shortcut
	f.ctrl.perform = func(s Shortcut) error {
		got = append(got, s)
		return nil
	}
	toggle := Shortcut{Key: "Button4", Action: todoToggleMarker}
	f.bindAndPress(t, []Shortcut{toggle}, 0, 77)
	require.Falsef(t, len(got) != 1 || got[0].Action != todoToggleMarker, "Todo binding was not handed to the Todo path: %+v", got)
	if len(f.native.lookups) != 0 {
		require.FailNowf(t, "test failure", "Todo binding looked up a window under the pointer: %+v", f.native.lookups)
	}
}

func TestMouseButtonUnderCursorHonorsMissionControl(t *testing.T) {
	f := newMouseButtonFixture(t, true)
	f.session.ignoreShortcutsInMissionControl = true
	f.session.missionControlActive = func() bool { return true }
	f.bindAndPress(t, []Shortcut{mouseLeftHalf}, 0, 77)
	if len(f.native.lookups) != 0 || f.under.applyCalls != 0 {
		require.FailNowf(t, "test failure", "shortcut ran while Mission Control was active: lookups=%d applies=%d", len(f.native.lookups), f.under.applyCalls)
	}
}

func TestMouseButtonUnderCursorHonorsDisabledApps(t *testing.T) {
	f := newMouseButtonFixture(t, true)
	f.session.disabledApps = []string{"com.example.off"}
	f.under.bundleID = "com.example.off"
	f.under.bundleAvailable = true
	f.bindAndPress(t, []Shortcut{mouseLeftHalf}, 0, 77)
	if f.under.applyCalls != 0 {
		require.FailNowf(t, "test failure", "disabled application's window was moved %d times", f.under.applyCalls)
	}
	require.NotEqual(t, 0, f.under.closed, "the refused window handle was not closed")
	if countLogs(f.logs, "mouse button shortcut failed") != 1 {
		require.FailNowf(t, "test failure", "refusal not reported: %v", f.logs)
	}
}

func TestMouseButtonSyncReadsTheSetting(t *testing.T) {
	c := &mouseButtonController{native: &fakeMouseButtonNative{}}
	s := DefaultSettings()
	c.Sync(s)
	require.False(t, c.underCursor, "default setting turned window-under-cursor on")
	s.MouseButtonShortcutsUseWindowUnderCursor = true
	c.Sync(s)
	require.True(t, c.underCursor, "setting not read")
}

// carbonFake is a keyboard registrar whose Stop clears the registration, as Carbon does.
type carbonFake struct {
	fakeReconfigurableHotkeys
}

func (f *carbonFake) Stop() error {
	f.registered = nil
	return f.fakeReconfigurableHotkeys.Stop()
}

// mouseRegistrationRig is a Todo-capable listener with a fake keyboard registrar and
// a fake mouse-button native. The registrar starts with the set the darwin start
// registers, which is carbonRegistrationSet of the listener's set.
type mouseRegistrationRig struct {
	h     *todoHotkeys
	reg   *carbonFake
	mouse *fakeMouseButtonNative
	ctrl  *mouseButtonController
	s     *actionSession
	back  *fakeHistoryBackend
}

func newMouseRegistrationRig(t *testing.T, config listenerConfig) *mouseRegistrationRig {
	t.Helper()
	back := &fakeHistoryBackend{states: map[string]*fakeWindowState{"focused": fakeState("focused", Rect{})}, displayList: []Display{{Visible: Rect{0, 0, 1000, 1000}}}}
	s := newFakeSession(back, false)
	t.Cleanup(s.Close)
	h := newTodoHotkeys(s, config)
	reg := &carbonFake{}
	start, err := carbonRegistrationSet(h.registered)
	require.NoError(t, err)
	reg.registered = start
	h.registrar = reg
	mouse := &fakeMouseButtonNative{}
	ctrl := &mouseButtonController{native: mouse, session: s}
	ctrl.perform = s.PerformShortcut
	h.mouse = ctrl
	ctrl.SetShortcuts(h.registered)
	return &mouseRegistrationRig{h: h, reg: reg, mouse: mouse, ctrl: ctrl, s: s, back: back}
}

func mouseMixedConfig() listenerConfig {
	c := DefaultSettings()
	c.Shortcuts = []Shortcut{
		{Key: "A", Modifiers: []string{"Control"}, Action: "left-half"},
		{Key: "Button4", Action: "right-half"},
		{Key: "MiddleButton", Modifiers: []string{"Command"}, Actions: []string{"maximize", "restore"}},
	}
	return c
}

func TestMouseButtonsStayOutOfCarbonRegistration(t *testing.T) {
	rig := newMouseRegistrationRig(t, mouseMixedConfig())
	if len(rig.reg.registered) != 1 || rig.reg.registered[0].Key != "A" {
		require.FailNowf(t, "test failure", "Carbon registered %+v; want only the keyboard shortcut", rig.reg.registered)
	}
	assertNoMouseInCarbon(t, rig.reg)
	if len(rig.mouse.bound) != 2 || rig.mouse.bound[0].Button != 3 || rig.mouse.bound[1].Button != 2 {
		require.FailNowf(t, "test failure", "native bound %+v; want Button4 then MiddleButton+Command", rig.mouse.bound)
	}
}

func TestMouseButtonsFollowSuspensionAndReload(t *testing.T) {
	rig := newMouseRegistrationRig(t, mouseMixedConfig())
	rig.s.disabledApps = []string{"com.example.off"}
	rig.h.frontmost = func() (string, bool) { return "com.example.off", true }
	noErr(t, rig.h.Poll())
	if len(rig.mouse.bound) != 0 || rig.mouse.running {
		require.FailNowf(t, "test failure", "suspended application: bound=%+v running=%v; want no mouse shortcut", rig.mouse.bound, rig.mouse.running)
	}
	if len(rig.reg.registered) != 0 {
		require.FailNowf(t, "test failure", "suspended application left keyboard shortcuts registered: %+v", rig.reg.registered)
	}
	// Suspension keeps Todo bindings only; with none configured, Carbon is stopped.
	require.NotEqual(t, 0, rig.reg.stopCalls, "suspension did not stop the keyboard registration")
	rig.h.frontmost = func() (string, bool) { return "com.example.other", true }
	noErr(t, rig.h.Poll())
	if len(rig.mouse.bound) != 2 || !rig.mouse.running {
		require.FailNowf(t, "test failure", "resumed: bound=%+v running=%v; want the mouse shortcuts back", rig.mouse.bound, rig.mouse.running)
	}

	// A reload that drops every mouse shortcut clears the native bindings.
	next := mouseMixedConfig()
	next.Shortcuts = next.Shortcuts[:1]
	{
		err := rig.h.replace(next)
		require.NoErrorf(t, err, "replace: %v", err)
	}
	if len(rig.mouse.bound) != 0 {
		require.FailNowf(t, "test failure", "reload without mouse shortcuts left bound=%+v", rig.mouse.bound)
	}
	if len(rig.reg.registered) != 1 {
		require.FailNowf(t, "test failure", "keyboard registration after reload = %+v", rig.reg.registered)
	}
	assertNoMouseInCarbon(t, rig.reg)
}

// assertNoMouseInCarbon fails when any registration handed to Carbon holds a mouse shortcut.
func assertNoMouseInCarbon(t *testing.T, reg *carbonFake) {
	t.Helper()
	for _, call := range reg.startCalls {
		for _, s := range call {
			require.Falsef(t, isMouseButtonKey(s.Key), "a mouse shortcut reached Carbon: %+v", call)
		}
	}
}

func TestMouseButtonsOnlyConfigStartsWithNoCarbonShortcut(t *testing.T) {
	c := DefaultSettings()
	c.Shortcuts = []Shortcut{{Key: "Button4", Action: "left-half"}}
	rig := newMouseRegistrationRig(t, c)
	if len(rig.reg.registered) != 0 {
		require.FailNowf(t, "test failure", "mouse-only configuration registered %+v with Carbon", rig.reg.registered)
	}
	if len(rig.mouse.bound) != 1 || !rig.mouse.running {
		require.FailNowf(t, "test failure", "mouse-only configuration: bound=%+v running=%v", rig.mouse.bound, rig.mouse.running)
	}
}

func TestMouseButtonUnderCursorSettingRoundTrip(t *testing.T) {
	require.False(t, DefaultSettings().MouseButtonShortcutsUseWindowUnderCursor, "default mouseButtonShortcutsUseWindowUnderCursor = true; want false")
	got, err := DecodeSettings(strings.NewReader(`{"version":1,"mouseButtonShortcutsUseWindowUnderCursor":true}`))
	require.Falsef(t, err != nil || !got.MouseButtonShortcutsUseWindowUnderCursor, "true decoded as %v, err %v", got.MouseButtonShortcutsUseWindowUnderCursor, err)
	for _, input := range []string{`{"version":1,"mouseButtonShortcutsUseWindowUnderCursor":null}`, `{"version":1,"mouseButtonShortcutsUseWindowUnderCursor":"yes"}`} {
		{
			_, err := DecodeSettings(strings.NewReader(input))
			require.Falsef(t, err == nil || !strings.Contains(err.Error(), "mouseButtonShortcutsUseWindowUnderCursor"), "DecodeSettings(%s) error = %v; want rejection naming the key", input, err)
		}
	}
}

func countLogs(logs []string, substr string) int {
	n := 0
	for _, l := range logs {
		if strings.Contains(l, substr) {
			n++
		}
	}
	return n
}
