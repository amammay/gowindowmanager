package main

import (
	"errors"
	"strings"
	"testing"
)

type fakeGreenButtonNative struct {
	startErr      error
	running       bool
	starts, stops int
	takes         int
	pending       []historyWindow
}

func (f *fakeGreenButtonNative) Start() error {
	f.starts++
	if f.startErr != nil {
		return f.startErr
	}
	f.running = true
	return nil
}

func (f *fakeGreenButtonNative) Stop() {
	f.stops++
	f.running = false
}

func (f *fakeGreenButtonNative) Take() (historyWindow, bool) {
	f.takes++
	if len(f.pending) == 0 {
		return nil, false
	}
	w := f.pending[0]
	f.pending = f.pending[1:]
	return w, true
}

type greenButtonFixture struct {
	native  *fakeGreenButtonNative
	backend *fakeHistoryBackend
	session *actionSession
	ctrl    *greenButtonController
	state   *fakeWindowState
	logs    []string
}

func greenButtonSettingsOn() SettingsSnapshot {
	s := DefaultSettings()
	s.GreenButtonOverride = true
	return s
}

func newGreenButtonFixture(t *testing.T, s SettingsSnapshot) *greenButtonFixture {
	t.Helper()
	st := fakeState("a", Rect{10, 10, 20, 20})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"a": st}}
	session := newFakeSession(backend, false)
	t.Cleanup(session.Close)
	f := &greenButtonFixture{native: &fakeGreenButtonNative{}, backend: backend, session: session, state: st}
	f.ctrl = &greenButtonController{native: f.native, session: session, logf: func(format string, args ...any) {
		f.logs = append(f.logs, format)
	}}
	if err := f.ctrl.Sync(s); err != nil {
		t.Fatal(err)
	}
	return f
}

// press queues a completed full-screen button click on the window at frame and
// runs one poll, as the listener does.
func (f *greenButtonFixture) press(frame Rect) {
	f.native.pending = append(f.native.pending, &fakeWindow{state: f.state, snapshot: frame})
	f.ctrl.Poll()
}

func TestGreenButtonSettingsDecodeEncode(t *testing.T) {
	if DefaultSettings().GreenButtonOverride {
		t.Fatal("DefaultSettings greenButtonOverride = true; want false")
	}
	got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
	if err != nil || got.GreenButtonOverride {
		t.Fatalf("omitted greenButtonOverride = %v, err %v; want false", got.GreenButtonOverride, err)
	}
	got, err = DecodeSettings(strings.NewReader(`{"version":1,"greenButtonOverride":true}`))
	if err != nil || !got.GreenButtonOverride {
		t.Fatalf("true decoded as %v, err %v", got.GreenButtonOverride, err)
	}
	got, err = DecodeSettings(strings.NewReader(`{"version":1,"greenButtonOverride":false}`))
	if err != nil || got.GreenButtonOverride {
		t.Fatalf("false decoded as %v, err %v", got.GreenButtonOverride, err)
	}
	for _, input := range []string{`{"version":1,"greenButtonOverride":null}`, `{"version":1,"greenButtonOverride":"yes"}`, `{"version":1,"greenButtonOverride":1}`} {
		_, err := DecodeSettings(strings.NewReader(input))
		if err == nil || !strings.Contains(err.Error(), "greenButtonOverride") {
			t.Fatalf("DecodeSettings(%s) error = %v; want error mentioning greenButtonOverride", input, err)
		}
	}
	if _, err := DecodeSettings(strings.NewReader(`{"greenButtonOverride":true}`)); err == nil {
		t.Fatal("legacy greenButtonOverride succeeded; want legacy rejection")
	}
	on := DefaultSettings()
	on.GreenButtonOverride = true
	data := mustEncode(t, on)
	if !strings.Contains(string(data), `"greenButtonOverride": true`) {
		t.Fatalf("encoded settings lack greenButtonOverride: %s", data)
	}
	back, err := DecodeSettings(strings.NewReader(string(data)))
	if err != nil || !back.GreenButtonOverride {
		t.Fatalf("round trip = %v, err %v; want true", back.GreenButtonOverride, err)
	}
}

func TestGreenButtonNotStartedWhenOverrideOff(t *testing.T) {
	native := &fakeGreenButtonNative{}
	c := &greenButtonController{native: native}
	if err := c.Sync(DefaultSettings()); err != nil {
		t.Fatal(err)
	}
	if native.starts != 0 || native.running {
		t.Errorf("tap started %d times while the override is off", native.starts)
	}
	c.Poll()
	if native.takes != 0 {
		t.Error("Poll consulted the tap while it was not installed")
	}
}

func TestGreenButtonSyncStartsAndStopsOnReload(t *testing.T) {
	native := &fakeGreenButtonNative{}
	c := &greenButtonController{native: native}
	if err := c.Sync(greenButtonSettingsOn()); err != nil {
		t.Fatal(err)
	}
	if err := c.Sync(greenButtonSettingsOn()); err != nil {
		t.Fatal(err)
	}
	if native.starts != 1 || !native.running {
		t.Fatalf("starts = %d, running = %v; want one start that stays running", native.starts, native.running)
	}
	if err := c.Sync(DefaultSettings()); err != nil {
		t.Fatal(err)
	}
	if native.stops != 1 || native.running {
		t.Fatalf("stops = %d, running = %v; want the reload to stop the tap", native.stops, native.running)
	}
	if err := c.Sync(greenButtonSettingsOn()); err != nil {
		t.Fatal(err)
	}
	if native.starts != 2 || !native.running {
		t.Fatalf("starts = %d; want a second start after re-enabling", native.starts)
	}
	c.Stop()
	c.Stop()
	if native.stops != 2 {
		t.Errorf("stops = %d after Stop twice; want 2", native.stops)
	}
}

func TestGreenButtonSyncReportsStartFailure(t *testing.T) {
	native := &fakeGreenButtonNative{startErr: errors.New("no event tap")}
	c := &greenButtonController{native: native}
	if err := c.Sync(greenButtonSettingsOn()); err == nil {
		t.Fatal("start failure was not reported")
	}
	c.Poll()
	if native.takes != 0 {
		t.Error("Poll ran after a failed start")
	}
}

func TestGreenButtonPollWithNothingPendingDoesNothing(t *testing.T) {
	f := newGreenButtonFixture(t, greenButtonSettingsOn())
	f.ctrl.Poll()
	if f.native.takes != 1 {
		t.Fatalf("takes = %d; want 1", f.native.takes)
	}
	if len(f.state.applied) != 0 || len(f.session.states) != 0 || len(f.logs) != 0 {
		t.Errorf("idle poll acted: applied=%v states=%d logs=%v", f.state.applied, len(f.session.states), f.logs)
	}
}

func TestGreenButtonClickMaximizesClickedWindow(t *testing.T) {
	f := newGreenButtonFixture(t, greenButtonSettingsOn())
	f.press(Rect{10, 10, 20, 20})
	if f.state.frame != (Rect{0, 0, 100, 100}) {
		t.Fatalf("click left frame %v; want maximized", f.state.frame)
	}
	if len(f.session.states) != 1 || f.session.states[0].lastAction != "maximize" {
		t.Fatalf("history not recorded: %+v", f.session.states)
	}
}

func TestGreenButtonSecondClickRestoresUnchangedWindow(t *testing.T) {
	f := newGreenButtonFixture(t, greenButtonSettingsOn())
	f.press(Rect{10, 10, 20, 20})
	f.press(Rect{0, 0, 100, 100})
	if f.state.frame != (Rect{10, 10, 20, 20}) {
		t.Fatalf("second click left frame %v; want the original restored", f.state.frame)
	}
}

func TestGreenButtonSecondClickAfterMoveMaximizesAgain(t *testing.T) {
	f := newGreenButtonFixture(t, greenButtonSettingsOn())
	f.press(Rect{10, 10, 20, 20})
	moved := Rect{5, 5, 30, 30}
	f.state.frame = moved
	f.press(moved)
	if f.state.frame != (Rect{0, 0, 100, 100}) {
		t.Fatalf("click after a move left frame %v; want maximized", f.state.frame)
	}
}

func TestGreenButtonDisabledAppIsNotMovedAndHandleIsClosed(t *testing.T) {
	f := newGreenButtonFixture(t, greenButtonSettingsOn())
	f.session.disabledApps = []string{"com.example.app"}
	f.state.bundleID = "com.example.app"
	f.state.bundleAvailable = true
	f.press(Rect{10, 10, 20, 20})
	if len(f.state.applied) != 0 {
		t.Errorf("disabled application was moved: %v", f.state.applied)
	}
	if f.state.closed != 1 {
		t.Errorf("handle closed %d times; want 1", f.state.closed)
	}
	if len(f.logs) != 1 {
		t.Errorf("refusal not logged: %v", f.logs)
	}
}

func TestGreenButtonEveryTakenHandleClosedOnce(t *testing.T) {
	f := newGreenButtonFixture(t, greenButtonSettingsOn())
	f.press(Rect{10, 10, 20, 20})
	f.press(Rect{0, 0, 100, 100})
	f.press(Rect{10, 10, 20, 20})
	f.session.Close()
	if f.native.takes != 3 {
		t.Fatalf("takes = %d; want 3", f.native.takes)
	}
	if f.state.closed != 3 {
		t.Errorf("handles closed %d times for 3 takes; want exactly one close each", f.state.closed)
	}
}
