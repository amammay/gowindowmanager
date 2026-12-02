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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
		name                                       string
		hasMenu, hasSettings, opensMenu, hasConfig bool
		want                                       relaunchAction
		note                                       bool
	}{
		{"menu settings opens-menu config", true, true, true, true, relaunchOpenMenu, false},
		{"menu settings opens-menu", true, true, true, false, relaunchOpenMenu, false},
		{"menu settings config", true, true, false, true, relaunchOpenSettings, false},
		{"menu settings", true, true, false, false, relaunchOpenSettings, false},
		{"menu opens-menu config", true, false, true, true, relaunchOpenMenu, false},
		{"menu config", true, false, false, true, relaunchOpenConfig, true},
		{"menu only", true, false, false, false, relaunchOpenMenu, true},
		{"opens-menu config", false, false, true, true, relaunchNothing, true},
		{"opens-menu only", false, false, true, false, relaunchNothing, true},
		{"config only", false, false, false, true, relaunchOpenConfig, true},
		{"nothing", false, false, false, false, relaunchNothing, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, note := relaunchRoute(c.hasMenu, c.hasSettings, c.opensMenu, c.hasConfig)
			assert.Falsef(t, got != c.want || (note != "") != c.note, "route(menu=%v settings=%v opens=%v config=%v) = %v note=%q; want %v note=%v", c.hasMenu, c.hasSettings, c.opensMenu, c.hasConfig, got, note, c.want, c.note)
		})
	}
}

func TestRelaunchOpensMenuWhenSettingOn(t *testing.T) {
	h, rec := newRelaunchHandler(true, true, filepath.Join(t.TempDir(), "settings.json"))
	noErr(t, h.Handle())
	if rec.menus != 1 || len(rec.opened) != 0 || len(rec.logs) != 0 {
		require.FailNowf(t, "test failure", "menus=%d opened=%q logs=%q", rec.menus, rec.opened, rec.logs)
	}
}

func TestRelaunchShowsSettingsWindowWhenSettingOff(t *testing.T) {
	for _, configPath := range []string{"", filepath.Join(t.TempDir(), "settings.json")} {
		h, rec := newRelaunchHandler(true, false, configPath)
		withSettingsWindow(h, rec)
		noErr(t, h.Handle())
		if len(rec.window.shows) != 1 || rec.menus != 0 || len(rec.opened) != 0 || len(rec.logs) != 0 {
			require.FailNowf(t, "test failure", "config %q: shows=%d menus=%d opened=%q logs=%q", configPath, len(rec.window.shows), rec.menus, rec.opened, rec.logs)
		}
	}
}

func TestRelaunchOpensMenuNotSettingsWindowWhenSettingOn(t *testing.T) {
	h, rec := newRelaunchHandler(true, true, filepath.Join(t.TempDir(), "settings.json"))
	withSettingsWindow(h, rec)
	noErr(t, h.Handle())
	if rec.menus != 1 || len(rec.window.shows) != 0 || len(rec.opened) != 0 {
		require.FailNowf(t, "test failure", "menus=%d shows=%d opened=%q", rec.menus, len(rec.window.shows), rec.opened)
	}
}

func TestRelaunchFallsBackToConfigWhenSettingsWindowFails(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "settings.json")
	h, rec := newRelaunchHandler(true, false, configPath)
	withSettingsWindow(h, rec)
	rec.window.showErr = errors.New("no window server")
	noErr(t, h.Handle())
	if !slices.Equal(rec.opened, []string{configPath}) || rec.menus != 0 ||
		!logsContain(rec.logs, "no window server") || !logsContain(rec.logs, "--config file opened") {
		require.FailNowf(t, "test failure", "menus=%d opened=%q logs=%q", rec.menus, rec.opened, rec.logs)
	}
}

func TestRelaunchFallsBackToMenuWhenSettingsWindowFailsWithoutConfig(t *testing.T) {
	h, rec := newRelaunchHandler(true, false, "")
	withSettingsWindow(h, rec)
	rec.window.showErr = errors.New("no window server")
	noErr(t, h.Handle())
	if rec.menus != 1 || len(rec.opened) != 0 || !logsContain(rec.logs, "no window server") {
		require.FailNowf(t, "test failure", "menus=%d opened=%q logs=%q", rec.menus, rec.opened, rec.logs)
	}
}

func TestRelaunchWithoutSettingsWindowOpensConfig(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "settings.json")
	h, rec := newRelaunchHandler(true, false, configPath)
	noErr(t, h.Handle())
	abs, err := filepath.Abs(configPath)
	require.NoError(t, err)
	if rec.menus != 0 || !slices.Equal(rec.opened, []string{abs}) {
		require.FailNowf(t, "test failure", "menus=%d opened=%q, want the config file %q", rec.menus, rec.opened, abs)
	}
}

func TestRelaunchWithoutConfigOpensMenuAndLogs(t *testing.T) {
	h, rec := newRelaunchHandler(true, false, "")
	noErr(t, h.Handle())
	if rec.menus != 1 || len(rec.opened) != 0 || !logsContain(rec.logs, "no settings window or --config file") {
		require.FailNowf(t, "test failure", "menus=%d opened=%q logs=%q", rec.menus, rec.opened, rec.logs)
	}
}

func TestRelaunchWithoutMenuBarOpensNothingWhenMenuRequested(t *testing.T) {
	h, rec := newRelaunchHandler(false, true, filepath.Join(t.TempDir(), "settings.json"))
	noErr(t, h.Handle())
	if rec.menus != 0 || len(rec.opened) != 0 || !logsContain(rec.logs, "no menu bar item to open") {
		require.FailNowf(t, "test failure", "menus=%d opened=%q logs=%q", rec.menus, rec.opened, rec.logs)
	}
}

func TestRelaunchWithoutMenuBarOpensConfigWhenSettingOff(t *testing.T) {
	h, rec := newRelaunchHandler(false, false, filepath.Join(t.TempDir(), "settings.json"))
	noErr(t, h.Handle())
	if len(rec.opened) != 1 || rec.menus != 0 || !logsContain(rec.logs, "no settings window") {
		require.FailNowf(t, "test failure", "menus=%d opened=%q logs=%q", rec.menus, rec.opened, rec.logs)
	}
}

func TestRelaunchReturnsOpenError(t *testing.T) {
	h, _ := newRelaunchHandler(false, false, filepath.Join(t.TempDir(), "settings.json"))
	want := errors.New("no default application")
	h.openFile = func(string) error { return want }
	{
		err := h.Handle()
		require.ErrorIsf(t, err, want, "err = %v, want the open error", err)
	}
}

func TestPollRelaunchRunsRouteOnSignal(t *testing.T) {
	h, rec := newRelaunchHandler(true, true, "")
	signals := make(chan os.Signal, 1)
	signals <- os.Interrupt
	noErr(t, pollRelaunch(signals, h))
	if rec.menus != 1 {
		require.FailNowf(t, "test failure", "menus = %d, want the route to run once", rec.menus)
	}
	if err := pollRelaunch(signals, h); err != nil || rec.menus != 1 {
		require.FailNowf(t, "test failure", "an idle poll ran the route again: menus=%d err=%v", rec.menus, err)
	}
	if err := pollRelaunch(nil, h); err != nil || rec.menus != 1 {
		require.FailNowf(t, "test failure", "a nil channel ran the route: menus=%d err=%v", rec.menus, err)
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
	require.NoError(t, err)
	t.Cleanup(func() { lock.Release() })
	noErr(t, os.WriteFile(path, []byte(content), 0o600))
}

func TestAskRunningListenerSignalsHeldHolder(t *testing.T) {
	path := lockPathIn(t)
	holdLock(t, path, "424242\n")
	sent := recordSignals(t)
	var out bytes.Buffer
	running := errors.New("already running")
	noErr(t, askRunningListener(path, true, &out, running))
	if !slices.Equal(*sent, []int{424242}) {
		require.FailNowf(t, "test failure", "signalled %v, want [424242]", *sent)
	}
	if want := "asked the running listener (pid 424242) to open its menu\n"; out.String() != want {
		require.FailNowf(t, "test failure", "message = %q, want %q", out.String(), want)
	}
}

func TestAskRunningListenerNamesSettingsWhenMenuOff(t *testing.T) {
	path := lockPathIn(t)
	holdLock(t, path, "424242\n")
	recordSignals(t)
	var out bytes.Buffer
	noErr(t, askRunningListener(path, false, &out, errors.New("already running")))
	if want := "asked the running listener (pid 424242) to open its settings\n"; out.String() != want {
		require.FailNowf(t, "test failure", "message = %q, want %q", out.String(), want)
	}
}

func TestAskRunningListenerNeverSignalsWhenLockFree(t *testing.T) {
	missing := lockPathIn(t)
	released := lockPathIn(t)
	first, err := acquireListenLock(released)
	require.NoError(t, err)
	first.Release()
	for _, path := range []string{missing, released} {
		sent := recordSignals(t)
		running := errors.New("already running")
		{
			err := askRunningListener(path, true, io.Discard, running)
			require.Equalf(t, running, err, "%s: want the original error", path)
		}
		if len(*sent) != 0 {
			require.FailNowf(t, "test failure", "%s: signalled %v while the lock was free", path, *sent)
		}
	}
}

func TestAskRunningListenerNeverSignalsUnreadablePID(t *testing.T) {
	path := lockPathIn(t)
	holdLock(t, path, "not a pid\n")
	sent := recordSignals(t)
	running := errors.New("already running")
	{
		err := askRunningListener(path, true, io.Discard, running)
		require.Equal(t, running, err, "want the original error")
	}
	if len(*sent) != 0 {
		require.FailNowf(t, "test failure", "signalled %v with an unreadable PID", *sent)
	}
}

func TestAskRunningListenerNeverSignalsItself(t *testing.T) {
	path := lockPathIn(t)
	holdLock(t, path, strconv.Itoa(os.Getpid())+"\n")
	sent := recordSignals(t)
	running := errors.New("already running")
	{
		err := askRunningListener(path, true, io.Discard, running)
		require.Equal(t, running, err, "want the original error")
	}
	if len(*sent) != 0 {
		require.FailNowf(t, "test failure", "signalled its own PID: %v", *sent)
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
	require.ErrorIsf(t, err, running, "err = %v, want it to wrap the original error", err)
}

func TestListenLockHolderMissingFileIsNotHeld(t *testing.T) {
	pid, held, err := listenLockHolder(lockPathIn(t))
	require.Falsef(t, err != nil || held || pid != 0, "pid=%d held=%v err=%v", pid, held, err)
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
	noErr(t, WriteSettingsFile(configPath, settings))
	var out bytes.Buffer
	listened := false
	err := execute([]string{"listen", "--config", configPath}, &out, io.Discard, func(string, SettingsSnapshot) error { return nil }, func(context.Context, listenerConfig, *listenerReload, listenOptions, func(error)) error {
		listened = true
		return nil
	})
	require.NoErrorf(t, err, "execute error = %v, want success", err)
	require.False(t, listened, "second launch started a listener")
	if !slices.Equal(*sent, []int{424242}) || out.String() != "asked the running listener (pid 424242) to open its menu\n" {
		require.FailNowf(t, "test failure", "signalled %v, message %q", *sent, out.String())
	}
}
