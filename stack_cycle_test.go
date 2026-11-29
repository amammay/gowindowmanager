package main

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeStackNative models the z-order of the on-screen windows. order is front
// to back, the focused window is the front one, and a raise moves its window to
// the front, as a successful raise does on screen.
type fakeStackNative struct {
	order      []stackCycleWindow
	windowErr  error
	listErr    error
	raiseErr   error
	raises     []stackWindowID
	raisePIDs  [][]int
	listCalls  int
	idCalls    int
	raiseCalls int
	// focusID, when set, is the window WindowID reports, standing in for a window
	// that is not at the front, such as the one under the pointer.
	focusID stackWindowID
}

func (f *fakeStackNative) Windows() ([]stackCycleWindow, error) {
	f.listCalls++
	return append([]stackCycleWindow(nil), f.order...), f.listErr
}

func (f *fakeStackNative) WindowID(historyWindow) (stackWindowID, error) {
	f.idCalls++
	if f.windowErr != nil {
		return 0, f.windowErr
	}
	if f.focusID != 0 {
		return f.focusID, nil
	}
	if len(f.order) == 0 {
		return 0, errors.New("no focused window")
	}
	return f.order[0].ID, nil
}

func (f *fakeStackNative) Raise(pid int, id stackWindowID, cyclePIDs []int) error {
	f.raiseCalls++
	f.raises = append(f.raises, id)
	f.raisePIDs = append(f.raisePIDs, append([]int(nil), cyclePIDs...))
	if f.raiseErr != nil {
		return f.raiseErr
	}
	index := slices.IndexFunc(f.order, func(w stackCycleWindow) bool { return w.ID == id })
	if index < 0 {
		return errors.New("window not in list")
	}
	front := f.order[index]
	f.order = append(f.order[:index], f.order[index+1:]...)
	f.order = append([]stackCycleWindow{front}, f.order...)
	return nil
}

// stackTestWindow is one window of a stack. Windows built with the same origin
// and size form one stack.
func stackTestWindow(id stackWindowID, pid int, width, height float64) stackCycleWindow {
	return stackCycleWindow{ID: id, PID: pid, Frame: Rect{X: 100, Y: 100, Width: width, Height: height}}
}

func stackTestThree() []stackCycleWindow {
	return []stackCycleWindow{
		stackTestWindow(1, 10, 800, 600),
		stackTestWindow(2, 20, 800, 600),
		stackTestWindow(3, 30, 800, 600),
	}
}

// newStackTestSession returns a session over native whose focused window is
// the front window, with the default settings.
func newStackTestSession(native stackCycleNative, state *fakeWindowState) *actionSession {
	s := newActionSession(DefaultSettings())
	s.open = func() (historyWindow, error) { return &fakeWindow{state: state, snapshot: state.frame}, nil }
	s.stackNative = native
	return s
}

func stackTestState() *fakeWindowState { return fakeState("focus", Rect{100, 100, 800, 600}) }

func TestCycleStackedWindowsForwardWalksRingAcrossPresses(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()}
	state := stackTestState()
	s := newStackTestSession(native, state)
	var got []stackWindowID
	for range 4 {
		noErr(t, s.cycleStackedWindows(true))
		got = append(got, native.raises[len(native.raises)-1])
		require.NotNil(t, s.stackSession, "session dropped between presses")
	}
	{
		want := []stackWindowID{3, 2, 1, 3}
		assert.Truef(t, slices.Equal(got, want), "forward raises = %v, want %v", got, want)
	}
	if native.listCalls != 4 {
		assert.Failf(t, "test failure", "window list read %d times, want once per press", native.listCalls)
	}
	if native.idCalls != 4 {
		assert.Failf(t, "test failure", "focused window read %d times, want once per press", native.idCalls)
	}
	if state.closed != 4 {
		assert.Failf(t, "test failure", "focused window closed %d times, want 4", state.closed)
	}
	if want := []int{10, 20, 30}; !slices.Equal(native.raisePIDs[0], want) {
		assert.Failf(t, "test failure", "cycle PIDs = %v, want %v", native.raisePIDs[0], want)
	}
	if len(s.states) != 0 {
		assert.Failf(t, "test failure", "stacked cycle recorded %d window histories, want none", len(s.states))
	}
}

func TestCycleStackedWindowsBackwardWalksRing(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()}
	s := newStackTestSession(native, stackTestState())
	for range 4 {
		noErr(t, s.cycleStackedWindows(false))
	}
	if want := []stackWindowID{2, 3, 1, 2}; !slices.Equal(native.raises, want) {
		assert.Failf(t, "test failure", "backward raises = %v, want %v", native.raises, want)
	}
}

func TestCycleStackedWindowsSkipsWindowRaisedByHand(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()}
	s := newStackTestSession(native, stackTestState())
	noErr(t, s.cycleStackedWindows(false))
	// The walk raised 2 with cursor 2. The user then brings 1 forward by hand, so
	// the forward step from cursor 2 lands on 1, the focused window. Raising it
	// again would look like the press did nothing, so the press steps on to 3.
	native.order = []stackCycleWindow{stackTestWindow(1, 10, 800, 600), stackTestWindow(2, 20, 800, 600), stackTestWindow(3, 30, 800, 600)}
	noErr(t, s.cycleStackedWindows(true))
	if want := []stackWindowID{2, 3}; !slices.Equal(native.raises, want) {
		assert.Failf(t, "test failure", "raises = %v, want %v", native.raises, want)
	}
}

func TestCycleStackedWindowsSameSizeChangeRestartsWalk(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()}
	s := newStackTestSession(native, stackTestState())
	noErr(t, s.cycleStackedWindows(false))
	// The user raises 3 by hand. Without a reset, the old ring continues from its
	// cursor 2 and raises 3; a fresh walk starts from the focused 3 and raises 2.
	native.order = []stackCycleWindow{stackTestWindow(3, 30, 800, 600), stackTestWindow(2, 20, 800, 600), stackTestWindow(1, 10, 800, 600)}
	s.stackSameSizeOnly = true
	noErr(t, s.cycleStackedWindows(false))
	assert.True(t, s.stackSessionSameSizeOnly, "session not planned with same-size on after the setting changed")
	if want := []stackWindowID{2, 2}; !slices.Equal(native.raises, want) {
		assert.Failf(t, "test failure", "raises = %v, want %v (fresh walk from the focused window)", native.raises, want)
	}
}

func TestCycleStackedWindowsSameSizeLimitsStack(t *testing.T) {
	native := &fakeStackNative{order: []stackCycleWindow{
		stackTestWindow(1, 10, 800, 600),
		stackTestWindow(2, 20, 800, 600),
		stackTestWindow(4, 40, 1200, 900),
	}}
	s := newStackTestSession(native, stackTestState())
	s.stackSameSizeOnly = true
	noErr(t, s.cycleStackedWindows(true))
	if want := []stackWindowID{2}; !slices.Equal(native.raises, want) {
		assert.Failf(t, "test failure", "same-size raises = %v, want %v", native.raises, want)
	}
	if len(s.stackSession.Ring) != 2 {
		assert.Failf(t, "test failure", "same-size ring = %v, want the two same-size windows", s.stackSession.Ring)
	}
}

func TestCycleStackedWindowsRefusesDisabledApp(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()}
	state := stackTestState()
	state.bundleID, state.bundleAvailable = "com.example.blocked", true
	s := newStackTestSession(native, state)
	s.disabledApps = []string{"com.example.blocked"}
	err := s.cycleStackedWindows(true)
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "disabledApps"), "error = %v, want disabledApps refusal", err)
	if native.raiseCalls != 0 {
		assert.Failf(t, "test failure", "raised %d windows for a disabled app", native.raiseCalls)
	}
	if state.closed != 1 {
		assert.Failf(t, "test failure", "refused window closed %d times, want 1", state.closed)
	}
}

func TestCycleStackedWindowsLoneWindowClearsSession(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()}
	s := newStackTestSession(native, stackTestState())
	noErr(t, s.cycleStackedWindows(true))
	require.NotNil(t, s.stackSession, "no session after a successful press")
	native.order = native.order[:1]
	err := s.cycleStackedWindows(true)
	require.ErrorIsf(t, err, errNoStackedWindows, "error = %v, want errNoStackedWindows", err)
	assert.Nil(t, s.stackSession, "session kept after a lone window")
	if native.raiseCalls != 1 {
		assert.Failf(t, "test failure", "raise calls = %d, want only the first press", native.raiseCalls)
	}
}

func TestCycleStackedWindowsRaiseErrorClearsSession(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree(), raiseErr: errors.New("raise refused")}
	s := newStackTestSession(native, stackTestState())
	err := s.cycleStackedWindows(true)
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "raise refused"), "error = %v, want the raise error", err)
	assert.Nil(t, s.stackSession, "session kept after a raise error")
}

func TestCycleStackedWindowsListErrorClearsSession(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()}
	s := newStackTestSession(native, stackTestState())
	noErr(t, s.cycleStackedWindows(true))
	native.listErr = errors.New("window list unavailable")
	{
		err := s.cycleStackedWindows(true)
		require.Error(t, err, "list error not reported")
	}
	assert.Nil(t, s.stackSession, "session kept after a list error")
}

func TestCycleStackedWindowsWithoutNativeIsUnavailable(t *testing.T) {
	state := stackTestState()
	s := newStackTestSession(nil, state)
	{
		err := s.cycleStackedWindows(true)
		require.ErrorIsf(t, err, errStackCycleUnavailable, "error = %v, want errStackCycleUnavailable", err)
	}
	{
		err := s.Perform("cycle-stacked-windows")
		require.ErrorIsf(t, err, errStackCycleUnavailable, "Perform error = %v, want errStackCycleUnavailable", err)
	}
}

func TestPerformDispatchesStackCycleToBothDirections(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()}
	s := newStackTestSession(native, stackTestState())
	mustPerform(t, s, "cycle-stacked-windows")
	mustShortcut(t, s, Shortcut{Key: "Left", Modifiers: []string{"Control"}, Action: "cycle-stacked-windows-backward"})
	if want := []stackWindowID{3, 1}; !slices.Equal(native.raises, want) {
		assert.Failf(t, "test failure", "raises = %v, want %v", native.raises, want)
	}
}

func TestUpdateSettingsKeepsNativeAndResetsWalk(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()}
	s := newStackTestSession(native, stackTestState())
	noErr(t, s.cycleStackedWindows(true))
	next := DefaultSettings()
	next.StackSameSizeOnly = true
	s.UpdateSettings(next)
	assert.Nil(t, s.stackSession, "reload kept the stacked walk")
	assert.False(t, s.stackNative == nil || !s.stackSameSizeOnly, "reload dropped the stack source or the new setting")
}

func TestPlainCycleStackedWindowsOneShotStartsFresh(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()}
	state := stackTestState()
	open := func() (historyWindow, error) { return &fakeWindow{state: state, snapshot: state.frame}, nil }
	noErr(t, performStackCycleOneShot(false, DefaultSettings(), open, native))
	noErr(t, performStackCycleOneShot(false, DefaultSettings(), open, native))
	// Each run starts a fresh walk from the window in front: 2, then 1 from 2's
	// new front position.
	if want := []stackWindowID{2, 1}; !slices.Equal(native.raises, want) {
		assert.Failf(t, "test failure", "one-shot raises = %v, want %v", native.raises, want)
	}
	if state.closed != 2 {
		assert.Failf(t, "test failure", "focused window closed %d times, want 2", state.closed)
	}
}

func TestPlainCycleStackedWindowsOneShotNoStack(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()[:1]}
	state := stackTestState()
	open := func() (historyWindow, error) { return &fakeWindow{state: state, snapshot: state.frame}, nil }
	err := performStackCycleOneShot(true, DefaultSettings(), open, native)
	require.ErrorIsf(t, err, errNoStackedWindows, "error = %v, want errNoStackedWindows", err)
	if native.raiseCalls != 0 {
		assert.Failf(t, "test failure", "raised %d windows with no stack", native.raiseCalls)
	}
}

func TestTitleBarStackCycleActionCyclesFocusedStack(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()}
	s := newStackTestSession(native, stackTestState())
	state := stackTestState()
	noErr(t, s.performTitleBarAction(&fakeWindow{state: state, snapshot: state.frame}, "cycle-stacked-windows", true))
	if want := []stackWindowID{3}; !slices.Equal(native.raises, want) {
		assert.Failf(t, "test failure", "title bar raises = %v, want %v", native.raises, want)
	}
	if state.closed != 1 {
		assert.Failf(t, "test failure", "title bar window closed %d times, want 1", state.closed)
	}
	{
		got, ok := titleBarActionName(131)
		assert.Falsef(t, !ok || got != "cycle-stacked-windows", "upstream cycleStackedWindows resolves to %q, %v", got, ok)
	}
}

func TestStackCycleCatalogue(t *testing.T) {
	forward, ok := LookupAction("cycle-stacked-windows")
	assert.Falsef(t, !ok || forward.kind != kindStackCycle || forward.direction != "forward", "cycle-stacked-windows = %+v, %v", forward, ok)
	backward, ok := LookupAction("cycle-stacked-windows-backward")
	assert.Falsef(t, !ok || backward.kind != kindStackCycle || backward.direction != "backward", "cycle-stacked-windows-backward = %+v, %v", backward, ok)
	for _, name := range []string{"cycle-stacked-windows", "cycle-stacked-windows-backward"} {
		assert.Truef(t, IsAction(name), "IsAction(%q) = false", name)
		assert.Containsf(t, FormatActionList(), name+" ", "actions listing omits %q", name)
	}
	{
		name, rejected, _, ok := rectangleActionFor("cycleStackedWindowsBackward")
		assert.Falsef(t, !ok || name != "cycle-stacked-windows-backward" || !rejected, "rectangleActionFor(cycleStackedWindowsBackward) = %q, rejected %v, %v", name, rejected, ok)
	}
	{
		name, _, _, ok := rectangleActionFor("cycleStackedWindows")
		assert.Falsef(t, !ok || name != "cycle-stacked-windows", "rectangleActionFor(cycleStackedWindows) = %q, %v", name, ok)
	}
	for _, name := range []string{"cycle-stacked-windows", "cycle-stacked-windows-backward", "cycleStackedWindows", "cycleStackedWindowsBackward"} {
		{
			got, ok := newWindowActionName(name)
			assert.Falsef(t, ok, "newWindowActionName(%q) = %q; want rejected", name, got)
		}
	}
	{
		_, err := validateShortcuts([]Shortcut{{Key: "Left", Modifiers: []string{"Control"}, Action: "cycle-stacked-windows"}})
		assert.NoErrorf(t, err, "single stacked-window shortcut rejected: %v", err)
	}
	for _, group := range [][]string{{"left-half", "cycle-stacked-windows"}, {"cycle-stacked-windows-backward", "right-half"}} {
		_, err := validateShortcuts([]Shortcut{{Key: "Left", Modifiers: []string{"Control"}, Actions: group}})
		assert.Falsef(t, err == nil || !strings.Contains(err.Error(), "cannot be used in an action cycle"), "group %v error = %v, want cycle rejection", group, err)
	}
	{
		_, err := placementWithCurrentDisplay(Rect{0, 0, 10, 10}, []Display{{Visible: Rect{0, 0, 100, 100}}}, 0, "cycle-stacked-windows", 0, 0)
		assert.Error(t, err, "stacked-window action was placed as a window placement")
	}
	{
		_, _, _, err := parseCommand([]string{"cycle-stacked-windows"})
		assert.NoErrorf(t, err, "CLI rejects cycle-stacked-windows: %v", err)
	}
}

func TestStackCycleSettingsDefaults(t *testing.T) {
	d := DefaultSettings()
	assert.Falsef(t, d.CyclingOverlapOffsetSize != 11 || d.CyclingOverlapMaxCascade != 1 || d.StackSameSizeOnly, "defaults = %v, %d, %v; want 11, 1, false", d.CyclingOverlapOffsetSize, d.CyclingOverlapMaxCascade, d.StackSameSizeOnly)
}

func decodeStackSettings(t *testing.T, body string) (SettingsSnapshot, error) {
	t.Helper()
	return DecodeSettings(strings.NewReader(`{"version":1,` + body + `}`))
}

func TestStackCycleSettingsDecode(t *testing.T) {
	s, err := decodeStackSettings(t, `"cyclingOverlapOffsetSize":20,"cyclingOverlapMaxCascade":3,"stackSameSizeOnly":true`)
	require.NoError(t, err)
	assert.Falsef(t, s.CyclingOverlapOffsetSize != 20 || s.CyclingOverlapMaxCascade != 3 || !s.StackSameSizeOnly, "decoded %v, %d, %v", s.CyclingOverlapOffsetSize, s.CyclingOverlapMaxCascade, s.StackSameSizeOnly)
	// Any integer is accepted; the planner clamps it.
	for _, value := range []string{"0", "9", "-3"} {
		{
			_, err := decodeStackSettings(t, `"cyclingOverlapMaxCascade":`+value)
			assert.NoErrorf(t, err, "cyclingOverlapMaxCascade %s rejected: %v", value, err)
		}
	}
	rejected := []string{
		`"cyclingOverlapOffsetSize":null`,
		`"cyclingOverlapOffsetSize":"11"`,
		`"cyclingOverlapMaxCascade":1.5`,
		`"cyclingOverlapMaxCascade":null`,
		`"cyclingOverlapMaxCascade":"2"`,
		`"stackSameSizeOnly":null`,
		`"stackSameSizeOnly":"yes"`,
	}
	for _, body := range rejected {
		{
			_, err := decodeStackSettings(t, body)
			assert.Errorf(t, err, "%s accepted; want rejected", body)
		}
	}
}

func TestStackCycleSettingsValidationRejectsNonFinite(t *testing.T) {
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		s := DefaultSettings()
		s.CyclingOverlapOffsetSize = value
		{
			_, err := EncodeSettings(s)
			assert.Falsef(t, err == nil || !strings.Contains(err.Error(), "cyclingOverlapOffsetSize"), "offset %v: error = %v, want cyclingOverlapOffsetSize rejection", value, err)
		}
	}
}

func TestStackCycleSettingsRoundTrip(t *testing.T) {
	s := DefaultSettings()
	s.CyclingOverlapOffsetSize = 17.5
	s.CyclingOverlapMaxCascade = 4
	s.StackSameSizeOnly = true
	data, err := EncodeSettings(s)
	require.NoError(t, err)
	got, err := DecodeSettings(strings.NewReader(string(data)))
	require.NoError(t, err)
	assert.Falsef(t, got.CyclingOverlapOffsetSize != 17.5 || got.CyclingOverlapMaxCascade != 4 || !got.StackSameSizeOnly, "round trip = %v, %d, %v", got.CyclingOverlapOffsetSize, got.CyclingOverlapMaxCascade, got.StackSameSizeOnly)
}

// A window under the pointer that is not at the front of its stack counts as the
// front window, so the walk starts from the front rather than from the hovered
// window, as upstream's windowIsFocused: false does.
func TestCycleStackedWindowFromUnfocusedWindowStartsFromFront(t *testing.T) {
	for _, tc := range []struct {
		name      string
		isFocused bool
		want      stackWindowID
	}{
		{"focused window steps from itself", true, 2},
		{"unfocused window steps from the stack front", false, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			native := &fakeStackNative{order: stackTestThree(), focusID: 3}
			s := newStackTestSession(native, &fakeWindowState{})
			w, _ := s.open()
			noErr(t, s.cycleStackedWindowFrom(w, true, tc.isFocused))
			if len(native.raises) != 1 || native.raises[0] != tc.want {
				require.FailNowf(t, "test failure", "raises = %v, want [%d]", native.raises, tc.want)
			}
		})
	}
}
