package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

// relaunchRecord is what a relaunch handler did.
type relaunchRecord struct {
	menus  int
	window fakeSettingsWindow
	opened []string
	logs   []string
}

func newRelaunchHandler(hasMenu, opensMenu bool, configPath string) (*relaunchHandler, *relaunchRecord) {
	rec := &relaunchRecord{}
	h := &relaunchHandler{
		configPath: configPath,
		opensMenu:  func() bool { return opensMenu },
		openFile: func(path string) error {
			rec.opened = append(rec.opened, path)
			return nil
		},
		logf: func(format string, args ...any) { rec.logs = append(rec.logs, fmt.Sprintf(format, args...)) },
	}
	if hasMenu {
		h.openMenu = func() error {
			rec.menus++
			return nil
		}
	}
	return h, rec
}

// withSettingsWindow gives the handler a menu bar controller's settings window
// backed by the record's fake, as the listener wires it.
func withSettingsWindow(h *relaunchHandler, rec *relaunchRecord) {
	menuBar := &menuBarController{native: &fakeMenuBar{}, settingsWindow: &rec.window}
	h.openSettings = menuBar.openSettings
}

func TestRelaunchRouteTable(t *testing.T) {
	cases := []struct {
		hasMenu, hasSettings, opensMenu, hasConfig bool
		want                                       relaunchAction
		note                                       bool
	}{
		{true, true, true, true, relaunchOpenMenu, false},
		{true, true, true, false, relaunchOpenMenu, false},
		{true, true, false, true, relaunchOpenSettings, false},
		{true, true, false, false, relaunchOpenSettings, false},
		{true, false, true, true, relaunchOpenMenu, false},
		{true, false, false, true, relaunchOpenConfig, true},
		{true, false, false, false, relaunchOpenMenu, true},
		{false, false, true, true, relaunchNothing, true},
		{false, false, true, false, relaunchNothing, true},
		{false, false, false, true, relaunchOpenConfig, true},
		{false, false, false, false, relaunchNothing, true},
	}
	for _, c := range cases {
		got, note := relaunchRoute(c.hasMenu, c.hasSettings, c.opensMenu, c.hasConfig)
		if got != c.want || (note != "") != c.note {
			t.Errorf("route(menu=%v settings=%v opens=%v config=%v) = %v note=%q; want %v note=%v",
				c.hasMenu, c.hasSettings, c.opensMenu, c.hasConfig, got, note, c.want, c.note)
		}
	}
}

func TestRelaunchOpensMenuWhenSettingOn(t *testing.T) {
	h, rec := newRelaunchHandler(true, true, filepath.Join(t.TempDir(), "settings.json"))
	if err := h.Handle(); err != nil {
		t.Fatal(err)
	}
	if rec.menus != 1 || len(rec.opened) != 0 || len(rec.logs) != 0 {
		t.Fatalf("menus=%d opened=%q logs=%q", rec.menus, rec.opened, rec.logs)
	}
}

func TestRelaunchShowsSettingsWindowWhenSettingOff(t *testing.T) {
	for _, configPath := range []string{"", filepath.Join(t.TempDir(), "settings.json")} {
		h, rec := newRelaunchHandler(true, false, configPath)
		withSettingsWindow(h, rec)
		if err := h.Handle(); err != nil {
			t.Fatal(err)
		}
		if len(rec.window.shows) != 1 || rec.menus != 0 || len(rec.opened) != 0 || len(rec.logs) != 0 {
			t.Fatalf("config %q: shows=%d menus=%d opened=%q logs=%q",
				configPath, len(rec.window.shows), rec.menus, rec.opened, rec.logs)
		}
	}
}

func TestRelaunchOpensMenuNotSettingsWindowWhenSettingOn(t *testing.T) {
	h, rec := newRelaunchHandler(true, true, filepath.Join(t.TempDir(), "settings.json"))
	withSettingsWindow(h, rec)
	if err := h.Handle(); err != nil {
		t.Fatal(err)
	}
	if rec.menus != 1 || len(rec.window.shows) != 0 || len(rec.opened) != 0 {
		t.Fatalf("menus=%d shows=%d opened=%q", rec.menus, len(rec.window.shows), rec.opened)
	}
}

func TestRelaunchFallsBackToConfigWhenSettingsWindowFails(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "settings.json")
	h, rec := newRelaunchHandler(true, false, configPath)
	withSettingsWindow(h, rec)
	rec.window.showErr = errors.New("no window server")
	if err := h.Handle(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(rec.opened, []string{configPath}) || rec.menus != 0 ||
		!logsContain(rec.logs, "no window server") || !logsContain(rec.logs, "--config file opened") {
		t.Fatalf("menus=%d opened=%q logs=%q", rec.menus, rec.opened, rec.logs)
	}
}

func TestRelaunchFallsBackToMenuWhenSettingsWindowFailsWithoutConfig(t *testing.T) {
	h, rec := newRelaunchHandler(true, false, "")
	withSettingsWindow(h, rec)
	rec.window.showErr = errors.New("no window server")
	if err := h.Handle(); err != nil {
		t.Fatal(err)
	}
	if rec.menus != 1 || len(rec.opened) != 0 || !logsContain(rec.logs, "no window server") {
		t.Fatalf("menus=%d opened=%q logs=%q", rec.menus, rec.opened, rec.logs)
	}
}

func TestRelaunchWithoutSettingsWindowOpensConfig(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "settings.json")
	h, rec := newRelaunchHandler(true, false, configPath)
	if err := h.Handle(); err != nil {
		t.Fatal(err)
	}
	abs, err := filepath.Abs(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if rec.menus != 0 || !slices.Equal(rec.opened, []string{abs}) {
		t.Fatalf("menus=%d opened=%q, want the config file %q", rec.menus, rec.opened, abs)
	}
}

func TestRelaunchWithoutConfigOpensMenuAndLogs(t *testing.T) {
	h, rec := newRelaunchHandler(true, false, "")
	if err := h.Handle(); err != nil {
		t.Fatal(err)
	}
	if rec.menus != 1 || len(rec.opened) != 0 || !logsContain(rec.logs, "no settings window or --config file") {
		t.Fatalf("menus=%d opened=%q logs=%q", rec.menus, rec.opened, rec.logs)
	}
}

func TestRelaunchWithoutMenuBarOpensNothingWhenMenuRequested(t *testing.T) {
	h, rec := newRelaunchHandler(false, true, filepath.Join(t.TempDir(), "settings.json"))
	if err := h.Handle(); err != nil {
		t.Fatal(err)
	}
	if rec.menus != 0 || len(rec.opened) != 0 || !logsContain(rec.logs, "no menu bar item to open") {
		t.Fatalf("menus=%d opened=%q logs=%q", rec.menus, rec.opened, rec.logs)
	}
}

func TestRelaunchWithoutMenuBarOpensConfigWhenSettingOff(t *testing.T) {
	h, rec := newRelaunchHandler(false, false, filepath.Join(t.TempDir(), "settings.json"))
	if err := h.Handle(); err != nil {
		t.Fatal(err)
	}
	if len(rec.opened) != 1 || rec.menus != 0 || !logsContain(rec.logs, "no settings window") {
		t.Fatalf("menus=%d opened=%q logs=%q", rec.menus, rec.opened, rec.logs)
	}
}

func TestRelaunchReturnsOpenError(t *testing.T) {
	h, _ := newRelaunchHandler(false, false, filepath.Join(t.TempDir(), "settings.json"))
	want := errors.New("no default application")
	h.openFile = func(string) error { return want }
	if err := h.Handle(); !errors.Is(err, want) {
		t.Fatalf("err = %v, want the open error", err)
	}
}

func TestPollRelaunchRunsRouteOnSignal(t *testing.T) {
	h, rec := newRelaunchHandler(true, true, "")
	signals := make(chan os.Signal, 1)
	signals <- os.Interrupt
	if err := pollRelaunch(signals, h); err != nil {
		t.Fatal(err)
	}
	if rec.menus != 1 {
		t.Fatalf("menus = %d, want the route to run once", rec.menus)
	}
	if err := pollRelaunch(signals, h); err != nil || rec.menus != 1 {
		t.Fatalf("an idle poll ran the route again: menus=%d err=%v", rec.menus, err)
	}
	if err := pollRelaunch(nil, h); err != nil || rec.menus != 1 {
		t.Fatalf("a nil channel ran the route: menus=%d err=%v", rec.menus, err)
	}
}

// recordSignals replaces the signaller for one test and returns the PIDs it was
// asked to signal. A test never signals a real process.
func recordSignals(t *testing.T) *[]int {
	t.Helper()
	var sent []int
	saved := signalListener
	signalListener = func(pid int) error {
		sent = append(sent, pid)
		return nil
	}
	t.Cleanup(func() { signalListener = saved })
	return &sent
}

// holdLock holds the lock at path for the test and then writes content as the
// lock file's contents. The holder is this test, so a probe in the same process
// conflicts with it, as a second process would.
func holdLock(t *testing.T, path, content string) {
	t.Helper()
	lock, err := acquireListenLock(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lock.Release() })
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAskRunningListenerSignalsHeldHolder(t *testing.T) {
	path := lockPathIn(t)
	holdLock(t, path, "424242\n")
	sent := recordSignals(t)
	var out bytes.Buffer
	running := errors.New("already running")
	if err := askRunningListener(path, true, &out, running); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(*sent, []int{424242}) {
		t.Fatalf("signalled %v, want [424242]", *sent)
	}
	if want := "asked the running listener (pid 424242) to open its menu\n"; out.String() != want {
		t.Fatalf("message = %q, want %q", out.String(), want)
	}
}

func TestAskRunningListenerNamesSettingsWhenMenuOff(t *testing.T) {
	path := lockPathIn(t)
	holdLock(t, path, "424242\n")
	recordSignals(t)
	var out bytes.Buffer
	if err := askRunningListener(path, false, &out, errors.New("already running")); err != nil {
		t.Fatal(err)
	}
	if want := "asked the running listener (pid 424242) to open its settings\n"; out.String() != want {
		t.Fatalf("message = %q, want %q", out.String(), want)
	}
}

func TestAskRunningListenerNeverSignalsWhenLockFree(t *testing.T) {
	missing := lockPathIn(t)
	released := lockPathIn(t)
	first, err := acquireListenLock(released)
	if err != nil {
		t.Fatal(err)
	}
	first.Release()
	for _, path := range []string{missing, released} {
		sent := recordSignals(t)
		running := errors.New("already running")
		if err := askRunningListener(path, true, io.Discard, running); err != running {
			t.Fatalf("%s: err = %v, want the original error", path, err)
		}
		if len(*sent) != 0 {
			t.Fatalf("%s: signalled %v while the lock was free", path, *sent)
		}
	}
}

func TestAskRunningListenerNeverSignalsUnreadablePID(t *testing.T) {
	path := lockPathIn(t)
	holdLock(t, path, "not a pid\n")
	sent := recordSignals(t)
	running := errors.New("already running")
	if err := askRunningListener(path, true, io.Discard, running); err != running {
		t.Fatalf("err = %v, want the original error", err)
	}
	if len(*sent) != 0 {
		t.Fatalf("signalled %v with an unreadable PID", *sent)
	}
}

func TestAskRunningListenerNeverSignalsItself(t *testing.T) {
	path := lockPathIn(t)
	holdLock(t, path, strconv.Itoa(os.Getpid())+"\n")
	sent := recordSignals(t)
	running := errors.New("already running")
	if err := askRunningListener(path, true, io.Discard, running); err != running {
		t.Fatalf("err = %v, want the original error", err)
	}
	if len(*sent) != 0 {
		t.Fatalf("signalled its own PID: %v", *sent)
	}
}

func TestAskRunningListenerWrapsFailedSignal(t *testing.T) {
	path := lockPathIn(t)
	holdLock(t, path, "424242\n")
	saved := signalListener
	signalListener = func(int) error { return errors.New("operation not permitted") }
	t.Cleanup(func() { signalListener = saved })
	running := errors.New("already running")
	err := askRunningListener(path, true, io.Discard, running)
	if !errors.Is(err, running) {
		t.Fatalf("err = %v, want it to wrap the original error", err)
	}
}

func TestListenLockHolderMissingFileIsNotHeld(t *testing.T) {
	pid, held, err := listenLockHolder(lockPathIn(t))
	if err != nil || held || pid != 0 {
		t.Fatalf("pid=%d held=%v err=%v", pid, held, err)
	}
}

func TestExecuteSecondLaunchAsksHolder(t *testing.T) {
	path := lockPathIn(t)
	holdLock(t, path, "424242\n")
	saved := listenLockPath
	listenLockPath = func() (string, error) { return path, nil }
	t.Cleanup(func() { listenLockPath = saved })
	sent := recordSignals(t)

	configPath := filepath.Join(t.TempDir(), "settings.json")
	settings := DefaultSettings()
	settings.RelaunchOpensMenu = true
	if err := WriteSettingsFile(configPath, settings); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	listened := false
	err := execute([]string{"listen", "--config", configPath}, &out, io.Discard, func(string, SettingsSnapshot) error { return nil }, func(context.Context, listenerConfig, *listenerReload, listenOptions, func(error)) error {
		listened = true
		return nil
	})
	if err != nil {
		t.Fatalf("execute error = %v, want success", err)
	}
	if listened {
		t.Fatal("second launch started a listener")
	}
	if !slices.Equal(*sent, []int{424242}) || out.String() != "asked the running listener (pid 424242) to open its menu\n" {
		t.Fatalf("signalled %v, message %q", *sent, out.String())
	}
}
