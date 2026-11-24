package main

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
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
		if err := s.cycleStackedWindows(true); err != nil {
			t.Fatal(err)
		}
		got = append(got, native.raises[len(native.raises)-1])
		if s.stackSession == nil {
			t.Fatal("session dropped between presses")
		}
	}
	if want := []stackWindowID{3, 2, 1, 3}; !slices.Equal(got, want) {
		t.Errorf("forward raises = %v, want %v", got, want)
	}
	if native.listCalls != 4 {
		t.Errorf("window list read %d times, want once per press", native.listCalls)
	}
	if native.idCalls != 4 {
		t.Errorf("focused window read %d times, want once per press", native.idCalls)
	}
	if state.closed != 4 {
		t.Errorf("focused window closed %d times, want 4", state.closed)
	}
	if want := []int{10, 20, 30}; !slices.Equal(native.raisePIDs[0], want) {
		t.Errorf("cycle PIDs = %v, want %v", native.raisePIDs[0], want)
	}
	if len(s.states) != 0 {
		t.Errorf("stacked cycle recorded %d window histories, want none", len(s.states))
	}
}

func TestCycleStackedWindowsBackwardWalksRing(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()}
	s := newStackTestSession(native, stackTestState())
	for range 4 {
		if err := s.cycleStackedWindows(false); err != nil {
			t.Fatal(err)
		}
	}
	if want := []stackWindowID{2, 3, 1, 2}; !slices.Equal(native.raises, want) {
		t.Errorf("backward raises = %v, want %v", native.raises, want)
	}
}

func TestCycleStackedWindowsSkipsWindowRaisedByHand(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()}
	s := newStackTestSession(native, stackTestState())
	if err := s.cycleStackedWindows(false); err != nil {
		t.Fatal(err)
	}
	// The walk raised 2 with cursor 2. The user then brings 1 forward by hand, so
	// the forward step from cursor 2 lands on 1, the focused window. Raising it
	// again would look like the press did nothing, so the press steps on to 3.
	native.order = []stackCycleWindow{stackTestWindow(1, 10, 800, 600), stackTestWindow(2, 20, 800, 600), stackTestWindow(3, 30, 800, 600)}
	if err := s.cycleStackedWindows(true); err != nil {
		t.Fatal(err)
	}
	if want := []stackWindowID{2, 3}; !slices.Equal(native.raises, want) {
		t.Errorf("raises = %v, want %v", native.raises, want)
	}
}

func TestCycleStackedWindowsSameSizeChangeRestartsWalk(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()}
	s := newStackTestSession(native, stackTestState())
	if err := s.cycleStackedWindows(false); err != nil {
		t.Fatal(err)
	}
	// The user raises 3 by hand. Without a reset, the old ring continues from its
	// cursor 2 and raises 3; a fresh walk starts from the focused 3 and raises 2.
	native.order = []stackCycleWindow{stackTestWindow(3, 30, 800, 600), stackTestWindow(2, 20, 800, 600), stackTestWindow(1, 10, 800, 600)}
	s.stackSameSizeOnly = true
	if err := s.cycleStackedWindows(false); err != nil {
		t.Fatal(err)
	}
	if !s.stackSessionSameSizeOnly {
		t.Error("session not planned with same-size on after the setting changed")
	}
	if want := []stackWindowID{2, 2}; !slices.Equal(native.raises, want) {
		t.Errorf("raises = %v, want %v (fresh walk from the focused window)", native.raises, want)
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
	if err := s.cycleStackedWindows(true); err != nil {
		t.Fatal(err)
	}
	if want := []stackWindowID{2}; !slices.Equal(native.raises, want) {
		t.Errorf("same-size raises = %v, want %v", native.raises, want)
	}
	if len(s.stackSession.Ring) != 2 {
		t.Errorf("same-size ring = %v, want the two same-size windows", s.stackSession.Ring)
	}
}

func TestCycleStackedWindowsRefusesDisabledApp(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()}
	state := stackTestState()
	state.bundleID, state.bundleAvailable = "com.example.blocked", true
	s := newStackTestSession(native, state)
	s.disabledApps = []string{"com.example.blocked"}
	err := s.cycleStackedWindows(true)
	if err == nil || !strings.Contains(err.Error(), "disabledApps") {
		t.Fatalf("error = %v, want disabledApps refusal", err)
	}
	if native.raiseCalls != 0 {
		t.Errorf("raised %d windows for a disabled app", native.raiseCalls)
	}
	if state.closed != 1 {
		t.Errorf("refused window closed %d times, want 1", state.closed)
	}
}

func TestCycleStackedWindowsLoneWindowClearsSession(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()}
	s := newStackTestSession(native, stackTestState())
	if err := s.cycleStackedWindows(true); err != nil {
		t.Fatal(err)
	}
	if s.stackSession == nil {
		t.Fatal("no session after a successful press")
	}
	native.order = native.order[:1]
	err := s.cycleStackedWindows(true)
	if !errors.Is(err, errNoStackedWindows) {
		t.Fatalf("error = %v, want errNoStackedWindows", err)
	}
	if s.stackSession != nil {
		t.Error("session kept after a lone window")
	}
	if native.raiseCalls != 1 {
		t.Errorf("raise calls = %d, want only the first press", native.raiseCalls)
	}
}

func TestCycleStackedWindowsRaiseErrorClearsSession(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree(), raiseErr: errors.New("raise refused")}
	s := newStackTestSession(native, stackTestState())
	err := s.cycleStackedWindows(true)
	if err == nil || !strings.Contains(err.Error(), "raise refused") {
		t.Fatalf("error = %v, want the raise error", err)
	}
	if s.stackSession != nil {
		t.Error("session kept after a raise error")
	}
}

func TestCycleStackedWindowsListErrorClearsSession(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()}
	s := newStackTestSession(native, stackTestState())
	if err := s.cycleStackedWindows(true); err != nil {
		t.Fatal(err)
	}
	native.listErr = errors.New("window list unavailable")
	if err := s.cycleStackedWindows(true); err == nil {
		t.Fatal("list error not reported")
	}
	if s.stackSession != nil {
		t.Error("session kept after a list error")
	}
}

func TestCycleStackedWindowsWithoutNativeIsUnavailable(t *testing.T) {
	state := stackTestState()
	s := newStackTestSession(nil, state)
	if err := s.cycleStackedWindows(true); !errors.Is(err, errStackCycleUnavailable) {
		t.Fatalf("error = %v, want errStackCycleUnavailable", err)
	}
	if err := s.Perform("cycle-stacked-windows"); !errors.Is(err, errStackCycleUnavailable) {
		t.Fatalf("Perform error = %v, want errStackCycleUnavailable", err)
	}
}

func TestPerformDispatchesStackCycleToBothDirections(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()}
	s := newStackTestSession(native, stackTestState())
	if err := s.Perform("cycle-stacked-windows"); err != nil {
		t.Fatal(err)
	}
	if err := s.PerformShortcut(Shortcut{Key: "Left", Modifiers: []string{"Control"}, Action: "cycle-stacked-windows-backward"}); err != nil {
		t.Fatal(err)
	}
	if want := []stackWindowID{3, 1}; !slices.Equal(native.raises, want) {
		t.Errorf("raises = %v, want %v", native.raises, want)
	}
}

func TestUpdateSettingsKeepsNativeAndResetsWalk(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()}
	s := newStackTestSession(native, stackTestState())
	if err := s.cycleStackedWindows(true); err != nil {
		t.Fatal(err)
	}
	next := DefaultSettings()
	next.StackSameSizeOnly = true
	s.UpdateSettings(next)
	if s.stackSession != nil {
		t.Error("reload kept the stacked walk")
	}
	if s.stackNative == nil || !s.stackSameSizeOnly {
		t.Error("reload dropped the stack source or the new setting")
	}
}

func TestPlainCycleStackedWindowsOneShotStartsFresh(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()}
	state := stackTestState()
	open := func() (historyWindow, error) { return &fakeWindow{state: state, snapshot: state.frame}, nil }
	if err := performStackCycleOneShot(false, DefaultSettings(), open, native); err != nil {
		t.Fatal(err)
	}
	if err := performStackCycleOneShot(false, DefaultSettings(), open, native); err != nil {
		t.Fatal(err)
	}
	// Each run starts a fresh walk from the window in front: 2, then 1 from 2's
	// new front position.
	if want := []stackWindowID{2, 1}; !slices.Equal(native.raises, want) {
		t.Errorf("one-shot raises = %v, want %v", native.raises, want)
	}
	if state.closed != 2 {
		t.Errorf("focused window closed %d times, want 2", state.closed)
	}
}

func TestPlainCycleStackedWindowsOneShotNoStack(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()[:1]}
	state := stackTestState()
	open := func() (historyWindow, error) { return &fakeWindow{state: state, snapshot: state.frame}, nil }
	err := performStackCycleOneShot(true, DefaultSettings(), open, native)
	if !errors.Is(err, errNoStackedWindows) {
		t.Fatalf("error = %v, want errNoStackedWindows", err)
	}
	if native.raiseCalls != 0 {
		t.Errorf("raised %d windows with no stack", native.raiseCalls)
	}
}

func TestTitleBarStackCycleActionCyclesFocusedStack(t *testing.T) {
	native := &fakeStackNative{order: stackTestThree()}
	s := newStackTestSession(native, stackTestState())
	state := stackTestState()
	if err := s.performTitleBarAction(&fakeWindow{state: state, snapshot: state.frame}, "cycle-stacked-windows", true); err != nil {
		t.Fatal(err)
	}
	if want := []stackWindowID{3}; !slices.Equal(native.raises, want) {
		t.Errorf("title bar raises = %v, want %v", native.raises, want)
	}
	if state.closed != 1 {
		t.Errorf("title bar window closed %d times, want 1", state.closed)
	}
	if got, ok := titleBarActionName(131); !ok || got != "cycle-stacked-windows" {
		t.Errorf("upstream cycleStackedWindows resolves to %q, %v", got, ok)
	}
}

func TestStackCycleCatalogue(t *testing.T) {
	forward, ok := LookupAction("cycle-stacked-windows")
	if !ok || forward.kind != kindStackCycle || forward.direction != "forward" {
		t.Errorf("cycle-stacked-windows = %+v, %v", forward, ok)
	}
	backward, ok := LookupAction("cycle-stacked-windows-backward")
	if !ok || backward.kind != kindStackCycle || backward.direction != "backward" {
		t.Errorf("cycle-stacked-windows-backward = %+v, %v", backward, ok)
	}
	for _, name := range []string{"cycle-stacked-windows", "cycle-stacked-windows-backward"} {
		if !IsAction(name) {
			t.Errorf("IsAction(%q) = false", name)
		}
		if !strings.Contains(FormatActionList(), name+" ") {
			t.Errorf("actions listing omits %q", name)
		}
	}
	if name, rejected, _, ok := rectangleActionFor("cycleStackedWindowsBackward"); !ok || name != "cycle-stacked-windows-backward" || !rejected {
		t.Errorf("rectangleActionFor(cycleStackedWindowsBackward) = %q, rejected %v, %v", name, rejected, ok)
	}
	if name, _, _, ok := rectangleActionFor("cycleStackedWindows"); !ok || name != "cycle-stacked-windows" {
		t.Errorf("rectangleActionFor(cycleStackedWindows) = %q, %v", name, ok)
	}
	for _, name := range []string{"cycle-stacked-windows", "cycle-stacked-windows-backward", "cycleStackedWindows", "cycleStackedWindowsBackward"} {
		if got, ok := newWindowActionName(name); ok {
			t.Errorf("newWindowActionName(%q) = %q; want rejected", name, got)
		}
	}
	if _, err := validateShortcuts([]Shortcut{{Key: "Left", Modifiers: []string{"Control"}, Action: "cycle-stacked-windows"}}); err != nil {
		t.Errorf("single stacked-window shortcut rejected: %v", err)
	}
	for _, group := range [][]string{{"left-half", "cycle-stacked-windows"}, {"cycle-stacked-windows-backward", "right-half"}} {
		_, err := validateShortcuts([]Shortcut{{Key: "Left", Modifiers: []string{"Control"}, Actions: group}})
		if err == nil || !strings.Contains(err.Error(), "cannot be used in an action cycle") {
			t.Errorf("group %v error = %v, want cycle rejection", group, err)
		}
	}
	if _, err := placementWithCurrentDisplay(Rect{0, 0, 10, 10}, []Display{{Visible: Rect{0, 0, 100, 100}}}, 0, "cycle-stacked-windows", 0, 0); err == nil {
		t.Error("stacked-window action was placed as a window placement")
	}
	if _, _, _, err := parseCommand([]string{"cycle-stacked-windows"}); err != nil {
		t.Errorf("CLI rejects cycle-stacked-windows: %v", err)
	}
}

func TestStackCycleSettingsDefaults(t *testing.T) {
	d := DefaultSettings()
	if d.CyclingOverlapOffsetSize != 11 || d.CyclingOverlapMaxCascade != 1 || d.StackSameSizeOnly {
		t.Errorf("defaults = %v, %d, %v; want 11, 1, false", d.CyclingOverlapOffsetSize, d.CyclingOverlapMaxCascade, d.StackSameSizeOnly)
	}
}

func decodeStackSettings(t *testing.T, body string) (SettingsSnapshot, error) {
	t.Helper()
	return DecodeSettings(strings.NewReader(`{"version":1,` + body + `}`))
}

func TestStackCycleSettingsDecode(t *testing.T) {
	s, err := decodeStackSettings(t, `"cyclingOverlapOffsetSize":20,"cyclingOverlapMaxCascade":3,"stackSameSizeOnly":true`)
	if err != nil {
		t.Fatal(err)
	}
	if s.CyclingOverlapOffsetSize != 20 || s.CyclingOverlapMaxCascade != 3 || !s.StackSameSizeOnly {
		t.Errorf("decoded %v, %d, %v", s.CyclingOverlapOffsetSize, s.CyclingOverlapMaxCascade, s.StackSameSizeOnly)
	}
	// Any integer is accepted; the planner clamps it.
	for _, value := range []string{"0", "9", "-3"} {
		if _, err := decodeStackSettings(t, `"cyclingOverlapMaxCascade":`+value); err != nil {
			t.Errorf("cyclingOverlapMaxCascade %s rejected: %v", value, err)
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
		if _, err := decodeStackSettings(t, body); err == nil {
			t.Errorf("%s accepted; want rejected", body)
		}
	}
}

func TestStackCycleSettingsValidationRejectsNonFinite(t *testing.T) {
	for _, value := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		s := DefaultSettings()
		s.CyclingOverlapOffsetSize = value
		if _, err := EncodeSettings(s); err == nil || !strings.Contains(err.Error(), "cyclingOverlapOffsetSize") {
			t.Errorf("offset %v: error = %v, want cyclingOverlapOffsetSize rejection", value, err)
		}
	}
}

func TestStackCycleSettingsRoundTrip(t *testing.T) {
	s := DefaultSettings()
	s.CyclingOverlapOffsetSize = 17.5
	s.CyclingOverlapMaxCascade = 4
	s.StackSameSizeOnly = true
	data, err := EncodeSettings(s)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeSettings(strings.NewReader(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	if got.CyclingOverlapOffsetSize != 17.5 || got.CyclingOverlapMaxCascade != 4 || !got.StackSameSizeOnly {
		t.Errorf("round trip = %v, %d, %v", got.CyclingOverlapOffsetSize, got.CyclingOverlapMaxCascade, got.StackSameSizeOnly)
	}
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
			if err := s.cycleStackedWindowFrom(w, true, tc.isFocused); err != nil {
				t.Fatal(err)
			}
			if len(native.raises) != 1 || native.raises[0] != tc.want {
				t.Fatalf("raises = %v, want [%d]", native.raises, tc.want)
			}
		})
	}
}
