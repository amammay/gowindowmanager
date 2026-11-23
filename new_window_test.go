package main

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

type fakeNewWindowItem struct {
	created time.Time
	state   *fakeWindowState
	applied bool
}

type fakeNewWindowNative struct {
	startErr     error
	running      bool
	starts       int
	stops        int
	apps         []newWindowApp
	appsCalls    int
	script       map[int][]int
	observeCalls map[int]int
	observeTimes map[int][]time.Time
	unobserved   []int
	enqueued     []int
	enqueueErr   error
	// enqueueScript holds the results of the next EnqueueExisting calls, nil for
	// success. Once it is empty, enqueueErr applies.
	enqueueScript []error
	enqueueTimes  []time.Time
	queue         []fakeNewWindowItem
	takes         int
	// events are the workspace notifications the next TakeWorkspaceEvents returns.
	events     []newWindowWorkspaceEvent
	eventTakes int
	buttonDown bool
	clock      *time.Time
}

func (f *fakeNewWindowNative) Start() error {
	f.starts++
	if f.startErr != nil {
		return f.startErr
	}
	f.running = true
	return nil
}

func (f *fakeNewWindowNative) Stop() {
	f.stops++
	f.running = false
	f.events = nil
}

func (f *fakeNewWindowNative) TakeWorkspaceEvents() []newWindowWorkspaceEvent {
	f.eventTakes++
	events := f.events
	f.events = nil
	return events
}

func (f *fakeNewWindowNative) RunningApps() []newWindowApp {
	f.appsCalls++
	return append([]newWindowApp(nil), f.apps...)
}

func (f *fakeNewWindowNative) Observe(pid int) int {
	f.observeCalls[pid]++
	f.observeTimes[pid] = append(f.observeTimes[pid], *f.clock)
	if rc := f.script[pid]; len(rc) > 0 {
		f.script[pid] = rc[1:]
		return rc[0]
	}
	return 0
}

func (f *fakeNewWindowNative) Unobserve(pid int) { f.unobserved = append(f.unobserved, pid) }

func (f *fakeNewWindowNative) EnqueueExisting(pid int) error {
	f.enqueueTimes = append(f.enqueueTimes, *f.clock)
	if len(f.enqueueScript) > 0 {
		err := f.enqueueScript[0]
		f.enqueueScript = f.enqueueScript[1:]
		if err != nil {
			return err
		}
	} else if f.enqueueErr != nil {
		return f.enqueueErr
	}
	f.enqueued = append(f.enqueued, pid)
	return nil
}

func (f *fakeNewWindowNative) Take(minAge time.Duration) (historyWindow, bool, bool) {
	f.takes++
	if len(f.queue) == 0 || f.clock.Sub(f.queue[0].created) < minAge {
		return nil, false, false
	}
	item := f.queue[0]
	f.queue = f.queue[1:]
	if f.buttonDown || !item.applied {
		return nil, false, true
	}
	return &fakeWindow{state: item.state, snapshot: item.state.frame}, true, true
}

type newWindowFixture struct {
	t       *testing.T
	native  *fakeNewWindowNative
	session *actionSession
	ctrl    *newWindowController
	clock   time.Time
	logs    []string
	state   *fakeWindowState
}

func newWindowSettings(action string) SettingsSnapshot {
	s := DefaultSettings()
	s.NewWindowAction = action
	return s
}

// newNewWindowFixture starts the controller with settings s and reports a failed
// start. The session's only window is "w", at frame {10, 10, 20, 20} on a
// 100 x 100 display.
func newNewWindowFixture(t *testing.T, s SettingsSnapshot) *newWindowFixture {
	t.Helper()
	st := fakeState("w", Rect{10, 10, 20, 20})
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": st}}
	session := newFakeSession(backend, false)
	t.Cleanup(session.Close)
	f := &newWindowFixture{t: t, session: session, clock: time.Unix(1000, 0), state: st}
	f.native = &fakeNewWindowNative{
		script:       map[int][]int{},
		observeCalls: map[int]int{},
		observeTimes: map[int][]time.Time{},
		clock:        &f.clock,
	}
	f.ctrl = &newWindowController{
		native:  f.native,
		session: session,
		logf:    func(format string, args ...any) { f.logs = append(f.logs, fmt.Sprintf(format, args...)) },
		now:     func() time.Time { return f.clock },
	}
	if err := f.ctrl.Sync(s); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fakeNewWindowNative) queueWindow(created time.Time, st *fakeWindowState, applied bool) {
	f.queue = append(f.queue, fakeNewWindowItem{created: created, state: st, applied: applied})
}

func (f *newWindowFixture) advance(d time.Duration) { f.clock = f.clock.Add(d) }

func TestNewWindowActionNameResolution(t *testing.T) {
	accepted := map[string]string{
		"left-half":        "left-half",
		"leftHalf":         "left-half",
		"LEFT-HALF":        "left-half",
		"  Left-Half  ":    "left-half",
		"leftSide":         "left-half",
		"left-side":        "left-half",
		"centerSection":    "center-half",
		"maximize":         "maximize",
		"maximize-height":  "maximize-height",
		"specified":        "specified",
		"larger":           "larger",
		"first-third":      "first-third",
		"topLeftSixteenth": "top-left-sixteenth",
		"almost-maximize":  "almost-maximize",
	}
	for in, want := range accepted {
		got, ok := newWindowActionName(in)
		if !ok || got != want {
			t.Errorf("newWindowActionName(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	rejected := []string{
		"", "   ", "no-such-action", "left", "max", "tile-all", "tileAll", "tile-rows",
		"tile-columns", "cascade-all", "cascadeActiveApp", "tile-active-app", "reverse-all",
		"restore", "left-todo", "rightTodo", "cycle-stacked-windows", "next-display", "nextDisplay",
		"previous-display", "display-one", "displayOne", "display-9", "display-nine",
	}
	for _, in := range rejected {
		if got, ok := newWindowActionName(in); ok {
			t.Errorf("newWindowActionName(%q) = %q; want rejected", in, got)
		}
	}
}

func TestNewWindowActionNameMatchesCatalogueRows(t *testing.T) {
	excluded := map[string]bool{"reverse-all": true, "tile-all": true, "tile-rows": true, "tile-columns": true, "cascade-all": true, "cascade-active-app": true, "tile-active-app": true, "restore": true, "cycle-stacked-windows": true, "cycle-stacked-windows-backward": true}
	for _, u := range upstreamWindowActions {
		if u.CLI == "" {
			continue
		}
		if newWindowURLName(u.Upstream) != u.CLI {
			t.Errorf("URL form of %s is %q; the CLI name is %q", u.Upstream, newWindowURLName(u.Upstream), u.CLI)
		}
		d, known := LookupAction(u.CLI)
		display := known && isDisplayActionKind(d.kind)
		multi := known && (d.kind == kindMultiWindow || d.kind == kindStackCycle || d.kind == kindTodo)
		want := !excluded[u.CLI] && !display && !multi && known
		got, ok := newWindowActionName(u.Upstream)
		if ok != want || (ok && got != u.CLI) {
			t.Errorf("newWindowActionName(%s) = %q, %v; want accepted=%v for %s", u.Upstream, got, ok, want, u.CLI)
		}
	}
}

func TestNewWindowSettingsDecodeEncode(t *testing.T) {
	if DefaultSettings().NewWindowAction != "" {
		t.Fatal("DefaultSettings newWindowAction is not off")
	}
	got, err := DecodeSettings(strings.NewReader(`{"version":1}`))
	if err != nil || got.NewWindowAction != "" {
		t.Fatalf("omitted newWindowAction = %q, err %v; want off", got.NewWindowAction, err)
	}
	for in, want := range map[string]string{
		`{"version":1,"newWindowAction":"leftHalf"}`:    "left-half",
		`{"version":1,"newWindowAction":"  Maximize "}`: "maximize",
		`{"version":1,"newWindowAction":""}`:            "",
	} {
		got, err := DecodeSettings(strings.NewReader(in))
		if err != nil || got.NewWindowAction != want {
			t.Errorf("DecodeSettings(%s) = %q, err %v; want %q", in, got.NewWindowAction, err, want)
		}
	}
	for _, input := range []string{
		`{"version":1,"newWindowAction":null}`,
		`{"version":1,"newWindowAction":1}`,
		`{"version":1,"newWindowAction":"tile-all"}`,
		`{"version":1,"newWindowAction":"next-display"}`,
		`{"version":1,"newWindowAction":"   "}`,
		`{"version":1,"newWindowAction":"no-such-action"}`,
	} {
		_, err := DecodeSettings(strings.NewReader(input))
		if err == nil || !strings.Contains(err.Error(), "newWindowAction") {
			t.Fatalf("DecodeSettings(%s) error = %v; want error naming newWindowAction", input, err)
		}
	}
	if _, err := DecodeSettings(strings.NewReader(`{"newWindowAction":"left-half"}`)); err == nil {
		t.Fatal("legacy newWindowAction succeeded; want legacy rejection")
	}
	on := DefaultSettings()
	on.NewWindowAction = "right-half"
	data := mustEncode(t, on)
	if !strings.Contains(string(data), `"newWindowAction": "right-half"`) {
		t.Fatalf("encoded settings lack newWindowAction: %s", data)
	}
	back, err := DecodeSettings(strings.NewReader(string(data)))
	if err != nil || back.NewWindowAction != "right-half" {
		t.Fatalf("round trip = %q, err %v; want right-half", back.NewWindowAction, err)
	}
	if _, err := EncodeSettings(SettingsSnapshot{ShortcutPreset: shortcutPresetGo, NewWindowAction: "tile-all"}); err == nil {
		t.Fatal("EncodeSettings accepted an unusable newWindowAction")
	}
}

func TestNewWindowOffStartsNothing(t *testing.T) {
	native := &fakeNewWindowNative{}
	c := &newWindowController{native: native}
	if err := c.Sync(DefaultSettings()); err != nil {
		t.Fatal(err)
	}
	c.Poll()
	if native.starts != 0 || native.appsCalls != 0 || native.takes != 0 {
		t.Fatalf("off source touched the native layer: starts %d, apps %d, takes %d", native.starts, native.appsCalls, native.takes)
	}
}

func TestNewWindowSyncStartFailureIsReported(t *testing.T) {
	native := &fakeNewWindowNative{startErr: errors.New("no observer thread")}
	c := &newWindowController{native: native}
	if err := c.Sync(newWindowSettings("left-half")); err == nil {
		t.Fatal("start failure was not reported")
	}
	c.Poll()
	if native.appsCalls != 0 || native.takes != 0 {
		t.Error("Poll ran after a failed start")
	}
}

func TestNewWindowSyncRejectsUnusableActionWithoutStarting(t *testing.T) {
	native := &fakeNewWindowNative{}
	c := &newWindowController{native: native}
	if err := c.Sync(newWindowSettings("tile-all")); err == nil {
		t.Fatal("multi-window action was accepted")
	}
	if native.starts != 0 {
		t.Fatal("source started for an unusable action")
	}
}

func TestNewWindowPreExistingAppsObservedWithoutEnqueue(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.native.apps = []newWindowApp{{PID: 100, Finished: true}, {PID: 200, Finished: false}}
	f.ctrl.Stop()
	f.ctrl = &newWindowController{native: f.native, session: f.session, now: func() time.Time { return f.clock }}
	if err := f.ctrl.Sync(newWindowSettings("left-half")); err != nil {
		t.Fatal(err)
	}
	if f.native.observeCalls[100] != 1 || f.native.observeCalls[200] != 0 {
		t.Errorf("observe calls 100=%d 200=%d; want 1 and 0", f.native.observeCalls[100], f.native.observeCalls[200])
	}
	if len(f.native.enqueued) != 0 {
		t.Errorf("pre-existing windows were enqueued: %v", f.native.enqueued)
	}
}

func TestNewWindowNewAppObservedAndExistingWindowsQueued(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.native.apps = []newWindowApp{{PID: 100, Finished: true}}
	f.ctrl.Stop()
	f.ctrl = &newWindowController{native: f.native, session: f.session, now: func() time.Time { return f.clock }}
	if err := f.ctrl.Sync(newWindowSettings("left-half")); err != nil {
		t.Fatal(err)
	}
	f.advance(time.Second)
	f.native.apps = []newWindowApp{{PID: 100, Finished: true}, {PID: 300, Finished: true}}
	f.ctrl.Poll()
	if f.native.observeCalls[300] != 1 {
		t.Fatalf("new pid observed %d times; want 1", f.native.observeCalls[300])
	}
	if len(f.native.enqueued) != 1 || f.native.enqueued[0] != 300 {
		t.Fatalf("enqueued %v; want the new app's windows only", f.native.enqueued)
	}
	if f.native.observeCalls[100] != 1 {
		t.Errorf("pre-existing pid observed again: %d", f.native.observeCalls[100])
	}
}

func TestNewWindowExistingEnqueueWaitsForObserver(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.native.apps = []newWindowApp{{PID: 100, Finished: true}}
	f.native.script[100] = []int{1, 0}
	f.advance(time.Second)
	f.ctrl.Poll()
	if len(f.native.enqueueTimes) != 0 {
		t.Fatal("existing windows were read before observation was ready")
	}
	f.advance(newWindowRetryBase)
	f.ctrl.Poll()
	if len(f.native.enqueued) != 1 || f.native.enqueued[0] != 100 {
		t.Fatalf("existing windows after observation becomes ready: %v, want [100]", f.native.enqueued)
	}
}

func TestNewWindowExistingEnqueueRetriesWithBackoffThenSucceeds(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.native.enqueueScript = []error{errors.New("not ready"), errors.New("not ready"), nil}
	f.native.apps = []newWindowApp{{PID: 100, Finished: true}}
	f.advance(time.Second)
	f.ctrl.Poll()
	if len(f.native.enqueueTimes) != 1 {
		t.Fatalf("enqueue calls after scan = %d; want 1", len(f.native.enqueueTimes))
	}
	start := f.clock
	for _, step := range []struct {
		advance time.Duration
		calls   int
	}{
		{199 * time.Millisecond, 1},
		{time.Millisecond, 2},
		{399 * time.Millisecond, 2},
		{time.Millisecond, 3},
		{time.Hour, 3},
	} {
		f.advance(step.advance)
		f.ctrl.Poll()
		if len(f.native.enqueueTimes) != step.calls {
			t.Fatalf("at %v: enqueue calls = %d; want %d", f.clock.Sub(start), len(f.native.enqueueTimes), step.calls)
		}
	}
	if got := f.native.enqueueTimes[1].Sub(f.native.enqueueTimes[0]); got != 200*time.Millisecond {
		t.Errorf("first retry after %v; want 200ms", got)
	}
	if got := f.native.enqueueTimes[2].Sub(f.native.enqueueTimes[1]); got != 400*time.Millisecond {
		t.Errorf("second retry after %v; want 400ms", got)
	}
	if len(f.native.enqueued) != 1 || f.native.enqueued[0] != 100 {
		t.Errorf("enqueued %v; want [100] once", f.native.enqueued)
	}
	if len(f.logs) != 0 {
		t.Errorf("logged on a retry that succeeded: %v", f.logs)
	}
}

func TestNewWindowExistingEnqueueGivesUpWithOneLog(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.native.enqueueErr = errors.New("no window list")
	f.native.apps = []newWindowApp{{PID: 100, Finished: true}}
	f.advance(time.Second)
	f.ctrl.Poll()
	for i := 0; i < newWindowAttachRetries; i++ {
		f.advance(time.Hour)
		f.ctrl.Poll()
	}
	if got := len(f.native.enqueueTimes); got != newWindowAttachRetries+1 {
		t.Fatalf("enqueue calls = %d; want %d", got, newWindowAttachRetries+1)
	}
	if len(f.logs) != 1 || f.logs[0] != "new window action could not read the windows of pid 100 after 7 attempts: no window list" {
		t.Fatalf("logs = %q; want one give-up line", f.logs)
	}
	f.advance(time.Hour)
	f.ctrl.Poll()
	if got := len(f.native.enqueueTimes); got != newWindowAttachRetries+1 {
		t.Errorf("enqueue retried after giving up: calls = %d", got)
	}
	if len(f.logs) != 1 {
		t.Errorf("logs after giving up = %q; want still one line", f.logs)
	}
}

func TestNewWindowQuitDuringExistingRetryStopsRetries(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.native.enqueueErr = errors.New("not ready")
	f.native.apps = []newWindowApp{{PID: 100, Finished: true}}
	f.advance(time.Second)
	f.ctrl.Poll()
	if len(f.native.enqueueTimes) != 1 {
		t.Fatalf("enqueue calls after scan = %d; want 1", len(f.native.enqueueTimes))
	}
	f.native.apps = nil
	f.advance(time.Second)
	f.ctrl.Poll()
	if len(f.native.unobserved) != 1 || f.native.unobserved[0] != 100 {
		t.Fatalf("unobserved %v; want [100]", f.native.unobserved)
	}
	f.advance(time.Hour)
	f.ctrl.Poll()
	if got := len(f.native.enqueueTimes); got != 1 {
		t.Errorf("enqueue retried after the app quit: calls = %d", got)
	}
	if len(f.logs) != 0 {
		t.Errorf("logged for an app that quit: %v", f.logs)
	}
}

func TestNewWindowAppLaunchingAtStartIsTreatedAsNew(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.native.apps = []newWindowApp{{PID: 500, Finished: false}}
	f.ctrl.Poll()
	f.advance(time.Second)
	f.native.apps = []newWindowApp{{PID: 500, Finished: true}}
	f.ctrl.Poll()
	if f.native.observeCalls[500] != 1 || len(f.native.enqueued) != 1 || f.native.enqueued[0] != 500 {
		t.Fatalf("observe %d, enqueued %v; want the finished launch treated as new", f.native.observeCalls[500], f.native.enqueued)
	}
}

func TestNewWindowScanRunsAtMostOncePerSecond(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.native.apps = []newWindowApp{{PID: 300, Finished: true}}
	f.ctrl.Poll()
	f.ctrl.Poll()
	if f.native.observeCalls[300] != 0 {
		t.Fatal("app was scanned before one second had passed")
	}
	f.advance(time.Second)
	f.ctrl.Poll()
	f.ctrl.Poll()
	if f.native.observeCalls[300] != 1 {
		t.Fatalf("observe calls = %d after one scan; want 1", f.native.observeCalls[300])
	}
}

func TestNewWindowVanishedAppIsUnobserved(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.native.apps = []newWindowApp{{PID: 300, Finished: true}}
	f.advance(time.Second)
	f.ctrl.Poll()
	f.advance(time.Second)
	f.native.apps = nil
	f.ctrl.Poll()
	if len(f.native.unobserved) != 1 || f.native.unobserved[0] != 300 {
		t.Fatalf("unobserved %v; want [300]", f.native.unobserved)
	}
	if _, ok := f.ctrl.observed[300]; ok {
		t.Fatal("vanished app still tracked")
	}
}

func TestNewWindowObserveRetriesWithBackoffThenGivesUp(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.native.script[400] = []int{1, 1, 1, 1, 1, 1, 1, 1}
	f.native.apps = []newWindowApp{{PID: 400, Finished: true}}
	f.advance(time.Second)
	f.ctrl.Poll()
	if f.native.observeCalls[400] != 1 {
		t.Fatalf("first attempt count = %d; want 1", f.native.observeCalls[400])
	}
	for i, delay := range []time.Duration{200, 400, 800, 1600, 3200, 6400} {
		d := delay * time.Millisecond
		f.advance(d - time.Millisecond)
		f.ctrl.Poll()
		if f.native.observeCalls[400] != i+1 {
			t.Fatalf("retry %d ran early: calls = %d", i+1, f.native.observeCalls[400])
		}
		f.advance(time.Millisecond)
		f.ctrl.Poll()
		if f.native.observeCalls[400] != i+2 {
			t.Fatalf("retry %d did not run after %v: calls = %d", i+1, d, f.native.observeCalls[400])
		}
	}
	f.advance(time.Hour)
	f.ctrl.Poll()
	if f.native.observeCalls[400] != 7 {
		t.Fatalf("observe calls = %d; want 7 (one attempt and six retries)", f.native.observeCalls[400])
	}
	if len(f.logs) == 0 {
		t.Error("giving up was not logged")
	}
}

func TestNewWindowObserveSucceedsAfterRetry(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.native.script[400] = []int{1, 1, 0}
	f.native.apps = []newWindowApp{{PID: 400, Finished: true}}
	f.advance(time.Second)
	f.ctrl.Poll()
	f.advance(time.Second)
	f.ctrl.Poll()
	f.advance(time.Second)
	f.ctrl.Poll()
	if f.native.observeCalls[400] != 3 {
		t.Fatalf("observe calls = %d; want 3", f.native.observeCalls[400])
	}
	f.advance(time.Hour)
	f.ctrl.Poll()
	if f.native.observeCalls[400] != 3 {
		t.Fatalf("observed app retried after success: %d", f.native.observeCalls[400])
	}
}

func TestNewWindowObserveImpossibleIsNotRetried(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.native.script[400] = []int{-1}
	f.native.apps = []newWindowApp{{PID: 400, Finished: true}}
	f.advance(time.Second)
	f.ctrl.Poll()
	f.advance(time.Hour)
	f.ctrl.Poll()
	if f.native.observeCalls[400] != 1 {
		t.Fatalf("observe calls = %d; want 1", f.native.observeCalls[400])
	}
}

func TestNewWindowTakeRespectsMinimumAge(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("right-half"))
	f.native.queueWindow(f.clock, f.state, true)
	f.ctrl.Poll()
	if f.state.applyCalls != 0 {
		t.Fatal("window placed before its minimum age")
	}
	f.advance(newWindowMinAge - time.Millisecond)
	f.ctrl.Poll()
	if f.state.applyCalls != 0 {
		t.Fatal("window placed 1 ms early")
	}
	f.advance(time.Millisecond)
	f.ctrl.Poll()
	if f.state.applyCalls != 1 {
		t.Fatalf("window not placed at its minimum age; apply calls = %d", f.state.applyCalls)
	}
}

func TestNewWindowSkipsCandidatesDueWhileDragging(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("right-half"))
	young := &fakeWindowState{frame: f.state.frame}
	f.native.queueWindow(f.clock.Add(-time.Second), f.state, true)
	f.native.queueWindow(f.clock, young, true)
	f.native.buttonDown = true
	f.ctrl.Poll()
	if f.state.applyCalls != 0 || len(f.native.queue) != 1 || f.native.queue[0].state != young {
		t.Fatalf("button down: applies %d, queued %v; want only the young candidate left", f.state.applyCalls, f.native.queue)
	}
	f.native.buttonDown = false
	f.advance(newWindowMinAge)
	f.ctrl.Poll()
	if f.state.applyCalls != 0 || young.applyCalls != 1 {
		t.Fatalf("after release: skipped candidate applied %d times, young candidate %d times", f.state.applyCalls, young.applyCalls)
	}
}

func TestNewWindowAppliedWindowGetsActionAndLogsBundle(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("right-half"))
	f.state.bundleID = "com.example.editor"
	f.state.bundleAvailable = true
	f.native.queueWindow(f.clock.Add(-time.Second), f.state, true)
	f.ctrl.Poll()
	if f.state.frame != (Rect{50, 0, 50, 100}) {
		t.Fatalf("frame = %v; want the right half", f.state.frame)
	}
	if len(f.logs) != 1 || f.logs[0] != "applying right-half to a new window of com.example.editor" {
		t.Fatalf("logs = %q", f.logs)
	}
	f.session.Close()
	if f.state.closed != 1 {
		t.Errorf("handle closed %d times; want 1", f.state.closed)
	}
}

func TestNewWindowDisabledAppIsNotMovedAndHandleIsClosed(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("right-half"))
	f.session.disabledApps = []string{"com.example.app"}
	f.state.bundleID = "com.example.app"
	f.state.bundleAvailable = true
	f.native.queueWindow(f.clock.Add(-time.Second), f.state, true)
	f.ctrl.Poll()
	if f.state.applyCalls != 0 {
		t.Errorf("disabled application was moved: %v", f.state.applied)
	}
	if f.state.closed != 1 {
		t.Errorf("handle closed %d times; want 1", f.state.closed)
	}
	if len(f.logs) != 1 || !strings.HasPrefix(f.logs[0], "new window action skipped for com.example.app") {
		t.Errorf("refusal not logged as a skip: %v", f.logs)
	}
}

func TestNewWindowRejectedVerdictDoesNothing(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("right-half"))
	f.native.queueWindow(f.clock.Add(-time.Second), f.state, false)
	f.native.queueWindow(f.clock.Add(-time.Second), f.state, true)
	f.ctrl.Poll()
	if f.state.applyCalls != 1 {
		t.Fatalf("apply calls = %d; want only the accepted window placed", f.state.applyCalls)
	}
	if f.native.takes < 2 {
		t.Errorf("drain stopped at the rejected window: takes = %d", f.native.takes)
	}
}

func TestNewWindowReloadToOffStops(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	if err := f.ctrl.Sync(newWindowSettings("left-half")); err != nil {
		t.Fatal(err)
	}
	if f.native.starts != 1 {
		t.Fatalf("starts = %d; want one start across a same-action reload", f.native.starts)
	}
	if err := f.ctrl.Sync(DefaultSettings()); err != nil {
		t.Fatal(err)
	}
	if f.native.stops != 1 || f.native.running {
		t.Fatalf("stops = %d, running = %v; want the reload to stop the source", f.native.stops, f.native.running)
	}
	if err := f.ctrl.Sync(newWindowSettings("maximize")); err != nil {
		t.Fatal(err)
	}
	if f.native.starts != 2 || !f.native.running || f.ctrl.action != "maximize" {
		t.Fatalf("starts = %d, running = %v, action %q; want a restart with the new action", f.native.starts, f.native.running, f.ctrl.action)
	}
	f.ctrl.Stop()
	f.ctrl.Stop()
	if f.native.stops != 2 {
		t.Errorf("stops = %d after Stop twice; want 2", f.native.stops)
	}
}

func TestNewWindowEligibilityShortCircuitsProbes(t *testing.T) {
	for _, tc := range []struct {
		name                            string
		window, standard, sheet         bool
		minimized, fullscreen, readable bool
		eligible                        bool
		probes                          string
	}{
		{name: "unavailable role"},
		{name: "unavailable subrole", window: true},
		{name: "sheet", window: true, standard: true, sheet: true},
		{name: "minimized", window: true, standard: true, minimized: true, probes: "m"},
		{name: "fullscreen", window: true, standard: true, fullscreen: true, probes: "mf"},
		{name: "unreadable frame", window: true, standard: true, probes: "mfr"},
		{name: "ordinary or unavailable state", window: true, standard: true, readable: true, eligible: true, probes: "mfr"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probes := ""
			read := func(name string, value bool) func() bool {
				return func() bool {
					probes += name
					return value
				}
			}
			got := newWindowEligible(tc.window, tc.standard, tc.sheet,
				read("m", tc.minimized), read("f", tc.fullscreen), read("r", tc.readable))
			if got != tc.eligible || probes != tc.probes {
				t.Fatalf("eligible=%t probes=%q, want eligible=%t probes=%q", got, probes, tc.eligible, tc.probes)
			}
		})
	}
}

// workspaceEvents queues notifications for the next Poll.
func (f *fakeNewWindowNative) workspaceEvents(events ...newWindowWorkspaceEvent) {
	f.events = append(f.events, events...)
}

func launchEvent(pid int) newWindowWorkspaceEvent {
	return newWindowWorkspaceEvent{Kind: workspaceLaunch, PID: pid, Regular: true}
}

func activateEvent(pid int) newWindowWorkspaceEvent {
	return newWindowWorkspaceEvent{Kind: workspaceActivate, PID: pid, Regular: true}
}

func terminateEvent(pid int) newWindowWorkspaceEvent {
	return newWindowWorkspaceEvent{Kind: workspaceTerminate, PID: pid, Regular: true}
}

func TestNewWindowLaunchObservesUnknownAppAndQueuesExistingBeforeScan(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	scansBefore := f.native.appsCalls
	f.native.workspaceEvents(launchEvent(600))
	f.ctrl.Poll()
	if f.native.observeCalls[600] != 1 {
		t.Fatalf("observe calls = %d; want 1", f.native.observeCalls[600])
	}
	if !reflect.DeepEqual(f.native.enqueued, []int{600}) {
		t.Fatalf("enqueued %v; want [600] in the same pass as the launch", f.native.enqueued)
	}
	if f.native.appsCalls != scansBefore {
		t.Errorf("scan ran %d times; the launch should not need one", f.native.appsCalls-scansBefore)
	}
	if !reflect.DeepEqual(f.logs, []string{"new window action: observing pid 600 after launch"}) {
		t.Errorf("logs = %q", f.logs)
	}
}

func TestNewWindowLaunchWaitsForObserverBeforeQueueingExisting(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.native.script[600] = []int{1, 0}
	f.native.workspaceEvents(launchEvent(600))
	f.ctrl.Poll()
	if len(f.native.enqueueTimes) != 0 {
		t.Fatal("existing windows were read before the observer was ready")
	}
	f.advance(newWindowRetryBase)
	f.ctrl.Poll()
	if !reflect.DeepEqual(f.native.enqueued, []int{600}) {
		t.Fatalf("enqueued %v after the observer became ready; want [600]", f.native.enqueued)
	}
}

func TestNewWindowActivateObservesUnknownAppWithoutExisting(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.native.workspaceEvents(activateEvent(610))
	f.ctrl.Poll()
	f.advance(time.Second)
	f.ctrl.Poll()
	if f.native.observeCalls[610] != 1 {
		t.Fatalf("observe calls = %d; want 1", f.native.observeCalls[610])
	}
	if len(f.native.enqueued) != 0 {
		t.Fatalf("activation enqueued existing windows: %v", f.native.enqueued)
	}
	if !reflect.DeepEqual(f.logs, []string{"new window action: observing pid 610 after activation"}) {
		t.Errorf("logs = %q", f.logs)
	}
}

func TestNewWindowActivateThenLaunchUpgradesToExisting(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.native.workspaceEvents(activateEvent(620))
	f.ctrl.Poll()
	if len(f.native.enqueued) != 0 {
		t.Fatal("activation queued existing windows")
	}
	f.native.workspaceEvents(launchEvent(620))
	f.ctrl.Poll()
	if f.native.observeCalls[620] != 1 {
		t.Errorf("observe calls = %d; the upgrade should not observe again", f.native.observeCalls[620])
	}
	if !reflect.DeepEqual(f.native.enqueued, []int{620}) {
		t.Fatalf("enqueued %v after launch; want [620]", f.native.enqueued)
	}
}

func TestNewWindowGivenUpAppGetsFreshAttachOnActivate(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.native.script[630] = []int{-1, 0}
	f.native.workspaceEvents(activateEvent(630))
	f.ctrl.Poll()
	if f.ctrl.observed[630].state != attachGivenUp {
		t.Fatal("impossible observe did not give up")
	}
	f.native.workspaceEvents(activateEvent(630))
	f.ctrl.Poll()
	if f.native.observeCalls[630] != 2 || f.ctrl.observed[630].state != attachActive {
		t.Fatalf("observe calls %d, state %v; want a second attempt that succeeds", f.native.observeCalls[630], f.ctrl.observed[630].state)
	}
	if len(f.native.enqueued) != 0 {
		t.Errorf("activation queued existing windows of a given-up app: %v", f.native.enqueued)
	}
}

func TestNewWindowGivenUpAppGetsFreshAttachOnLaunch(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.native.script[640] = []int{-1, 0}
	f.native.workspaceEvents(activateEvent(640))
	f.ctrl.Poll()
	if f.ctrl.observed[640].state != attachGivenUp {
		t.Fatal("impossible observe did not give up")
	}
	f.native.workspaceEvents(launchEvent(640))
	f.ctrl.Poll()
	if f.native.observeCalls[640] != 2 || f.ctrl.observed[640].state != attachActive {
		t.Fatalf("observe calls %d, state %v; want a second attempt that succeeds", f.native.observeCalls[640], f.ctrl.observed[640].state)
	}
	if !reflect.DeepEqual(f.native.enqueued, []int{640}) {
		t.Fatalf("enqueued %v; want [640] from the launch", f.native.enqueued)
	}
}

func TestNewWindowActiveOrRetryingAppIgnoresActivation(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.native.script[650] = []int{1, 0}
	f.native.workspaceEvents(launchEvent(650))
	f.ctrl.Poll()
	f.native.workspaceEvents(activateEvent(650))
	f.ctrl.Poll()
	if f.native.observeCalls[650] != 1 {
		t.Fatalf("activation attempted a retrying observer again: calls %d", f.native.observeCalls[650])
	}
	f.advance(newWindowRetryBase)
	f.ctrl.Poll()
	f.native.workspaceEvents(activateEvent(650))
	f.ctrl.Poll()
	if f.native.observeCalls[650] != 2 || len(f.logs) != 1 {
		t.Fatalf("active observer re-attached: calls %d, logs %q", f.native.observeCalls[650], f.logs)
	}
}

func TestNewWindowTerminateUnobservesAndForgets(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.native.workspaceEvents(launchEvent(660), terminateEvent(660))
	f.ctrl.Poll()
	if f.native.observeCalls[660] != 1 {
		t.Fatalf("launch before terminate: observe calls %d; want 1 (events apply in order)", f.native.observeCalls[660])
	}
	if !reflect.DeepEqual(f.native.unobserved, []int{660}) {
		t.Fatalf("unobserved %v; want [660]", f.native.unobserved)
	}
	if _, ok := f.ctrl.observed[660]; ok {
		t.Fatal("terminated app still tracked")
	}
	f.advance(time.Second)
	f.ctrl.Poll()
	if !reflect.DeepEqual(f.native.unobserved, []int{660}) {
		t.Errorf("scan unobserved the terminated app again: %v", f.native.unobserved)
	}
}

func TestNewWindowIgnoresOwnAndNonRegularEvents(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.native.workspaceEvents(
		launchEvent(os.Getpid()),
		activateEvent(os.Getpid()),
		newWindowWorkspaceEvent{Kind: workspaceLaunch, PID: 670, Regular: false},
		newWindowWorkspaceEvent{Kind: workspaceActivate, PID: 671, Regular: false},
		newWindowWorkspaceEvent{Kind: workspaceLaunch, PID: 0, Regular: true},
	)
	f.ctrl.Poll()
	if len(f.ctrl.observed) != 0 || len(f.native.enqueued) != 0 || len(f.logs) != 0 {
		t.Fatalf("observed %v, enqueued %v, logs %q; want nothing", f.ctrl.observed, f.native.enqueued, f.logs)
	}
	for _, pid := range []int{os.Getpid(), 670, 671} {
		if f.native.observeCalls[pid] != 0 {
			t.Errorf("pid %d observed %d times", pid, f.native.observeCalls[pid])
		}
	}
}

func TestNewWindowScanDoesNotTreatActivatedAppAsLaunched(t *testing.T) {
	f := newNewWindowFixture(t, newWindowSettings("left-half"))
	f.native.workspaceEvents(activateEvent(680))
	f.native.apps = []newWindowApp{{PID: 680, Finished: true}}
	f.ctrl.Poll()
	f.advance(time.Second)
	f.ctrl.Poll()
	if f.native.observeCalls[680] != 1 {
		t.Fatalf("observe calls = %d; the scan should not observe a known app again", f.native.observeCalls[680])
	}
	if len(f.native.enqueued) != 0 {
		t.Fatalf("scan treated an activated app as launched: enqueued %v", f.native.enqueued)
	}
}
