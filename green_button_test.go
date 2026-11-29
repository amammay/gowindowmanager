package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
	noErr(t, f.ctrl.Sync(s))
	return f
}

// press queues a completed full-screen button click on the window at frame and
// runs one poll, as the listener does.
func (f *greenButtonFixture) press(frame Rect) {
	f.native.pending = append(f.native.pending, &fakeWindow{state: f.state, snapshot: frame})
	f.ctrl.Poll()
}

func TestGreenButtonSettingsDecodeEncode(t *testing.T) {
	require.False(t, DefaultSettings().GreenButtonOverride, "DefaultSettings greenButtonOverride = true; want false")
	got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
	require.Falsef(t, err != nil || got.GreenButtonOverride, "omitted greenButtonOverride = %v, err %v; want false", got.GreenButtonOverride, err)
	got, err = DecodeSettings(strings.NewReader(`{"version":1,"greenButtonOverride":true}`))
	require.Falsef(t, err != nil || !got.GreenButtonOverride, "true decoded as %v, err %v", got.GreenButtonOverride, err)
	got, err = DecodeSettings(strings.NewReader(`{"version":1,"greenButtonOverride":false}`))
	require.Falsef(t, err != nil || got.GreenButtonOverride, "false decoded as %v, err %v", got.GreenButtonOverride, err)
	for _, input := range []string{`{"version":1,"greenButtonOverride":null}`, `{"version":1,"greenButtonOverride":"yes"}`, `{"version":1,"greenButtonOverride":1}`} {
		_, err := DecodeSettings(strings.NewReader(input))
		require.Falsef(t, err == nil || !strings.Contains(err.Error(), "greenButtonOverride"), "DecodeSettings(%s) error = %v; want error mentioning greenButtonOverride", input, err)
	}
	{
		_, err := DecodeSettings(strings.NewReader(`{"greenButtonOverride":true}`))
		require.Error(t, err, "legacy greenButtonOverride succeeded; want legacy rejection")
	}
	on := DefaultSettings()
	on.GreenButtonOverride = true
	data := mustEncode(t, on)
	require.Containsf(t, string(data), `"greenButtonOverride": true`, "encoded settings lack greenButtonOverride: %s", data)
	back, err := DecodeSettings(strings.NewReader(string(data)))
	require.Falsef(t, err != nil || !back.GreenButtonOverride, "round trip = %v, err %v; want true", back.GreenButtonOverride, err)
}

func TestGreenButtonNotStartedWhenOverrideOff(t *testing.T) {
	native := &fakeGreenButtonNative{}
	c := &greenButtonController{native: native}
	noErr(t, c.Sync(DefaultSettings()))
	if native.starts != 0 || native.running {
		assert.Failf(t, "test failure", "tap started %d times while the override is off", native.starts)
	}
	c.Poll()
	assert.Equal(t, 0, native.takes, "Poll consulted the tap while it was not installed")
}

func TestGreenButtonSyncStartsAndStopsOnReload(t *testing.T) {
	native := &fakeGreenButtonNative{}
	c := &greenButtonController{native: native}
	noErr(t, c.Sync(greenButtonSettingsOn()))
	noErr(t, c.Sync(greenButtonSettingsOn()))
	if native.starts != 1 || !native.running {
		require.FailNowf(t, "test failure", "starts = %d, running = %v; want one start that stays running", native.starts, native.running)
	}
	noErr(t, c.Sync(DefaultSettings()))
	if native.stops != 1 || native.running {
		require.FailNowf(t, "test failure", "stops = %d, running = %v; want the reload to stop the tap", native.stops, native.running)
	}
	noErr(t, c.Sync(greenButtonSettingsOn()))
	if native.starts != 2 || !native.running {
		require.FailNowf(t, "test failure", "starts = %d; want a second start after re-enabling", native.starts)
	}
	c.Stop()
	c.Stop()
	if native.stops != 2 {
		assert.Failf(t, "test failure", "stops = %d after Stop twice; want 2", native.stops)
	}
}

func TestGreenButtonSyncReportsStartFailure(t *testing.T) {
	native := &fakeGreenButtonNative{startErr: errors.New("no event tap")}
	c := &greenButtonController{native: native}
	{
		err := c.Sync(greenButtonSettingsOn())
		require.Error(t, err, "start failure was not reported")
	}
	c.Poll()
	assert.Equal(t, 0, native.takes, "Poll ran after a failed start")
}

func TestGreenButtonPollWithNothingPendingDoesNothing(t *testing.T) {
	f := newGreenButtonFixture(t, greenButtonSettingsOn())
	f.ctrl.Poll()
	if f.native.takes != 1 {
		require.FailNowf(t, "test failure", "takes = %d; want 1", f.native.takes)
	}
	if len(f.state.applied) != 0 || len(f.session.states) != 0 || len(f.logs) != 0 {
		assert.Failf(t, "test failure", "idle poll acted: applied=%v states=%d logs=%v", f.state.applied, len(f.session.states), f.logs)
	}
}

func TestGreenButtonClickMaximizesClickedWindow(t *testing.T) {
	f := newGreenButtonFixture(t, greenButtonSettingsOn())
	f.press(Rect{10, 10, 20, 20})
	wantFrame(t, f.state, Rect{0, 0, 100, 100}, "click left")
	if len(f.session.states) != 1 || f.session.states[0].lastAction != "maximize" {
		require.FailNowf(t, "test failure", "history not recorded: %+v", f.session.states)
	}
}

func TestGreenButtonSecondClickRestoresUnchangedWindow(t *testing.T) {
	f := newGreenButtonFixture(t, greenButtonSettingsOn())
	f.press(Rect{10, 10, 20, 20})
	f.press(Rect{0, 0, 100, 100})
	wantFrame(t, f.state, Rect{10, 10, 20, 20}, "second click left")
}

func TestGreenButtonSecondClickAfterMoveMaximizesAgain(t *testing.T) {
	f := newGreenButtonFixture(t, greenButtonSettingsOn())
	f.press(Rect{10, 10, 20, 20})
	moved := Rect{5, 5, 30, 30}
	f.state.frame = moved
	f.press(moved)
	wantFrame(t, f.state, Rect{0, 0, 100, 100}, "click after a move left")
}

func TestGreenButtonDisabledAppIsNotMovedAndHandleIsClosed(t *testing.T) {
	f := newGreenButtonFixture(t, greenButtonSettingsOn())
	f.session.disabledApps = []string{"com.example.app"}
	f.state.bundleID = "com.example.app"
	f.state.bundleAvailable = true
	f.press(Rect{10, 10, 20, 20})
	if len(f.state.applied) != 0 {
		assert.Failf(t, "test failure", "disabled application was moved: %v", f.state.applied)
	}
	if f.state.closed != 1 {
		assert.Failf(t, "test failure", "handle closed %d times; want 1", f.state.closed)
	}
	if len(f.logs) != 1 {
		assert.Failf(t, "test failure", "refusal not logged: %v", f.logs)
	}
}

func TestGreenButtonEveryTakenHandleClosedOnce(t *testing.T) {
	f := newGreenButtonFixture(t, greenButtonSettingsOn())
	f.press(Rect{10, 10, 20, 20})
	f.press(Rect{0, 0, 100, 100})
	f.press(Rect{10, 10, 20, 20})
	f.session.Close()
	if f.native.takes != 3 {
		require.FailNowf(t, "test failure", "takes = %d; want 3", f.native.takes)
	}
	if f.state.closed != 3 {
		assert.Failf(t, "test failure", "handles closed %d times for 3 takes; want exactly one close each", f.state.closed)
	}
}
