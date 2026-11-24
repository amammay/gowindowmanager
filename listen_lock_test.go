package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// mainThreadChecks are run by TestMain before the tests, on the main thread. A test
// file adds to it in an init function and reports the result from a normal test.
var mainThreadChecks []func()

// TestMain points the listener lock at a temporary directory, so tests that run
// listen through execute never take the user's real lock.
func TestMain(m *testing.M) {
	// Checks that need AppKit run here, on the main thread that init locked.
	for _, run := range mainThreadChecks {
		run()
	}
	dir, err := os.MkdirTemp("", "rectanglego-listen-lock")
	if err != nil {
		panic(err)
	}
	listenLockPath = func() (string, error) { return filepath.Join(dir, listenLockFileName), nil }
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func lockPathIn(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "rectanglego", listenLockFileName)
}

func TestListenLockSecondAcquireNamesHolderPID(t *testing.T) {
	path := lockPathIn(t)
	first, err := acquireListenLock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Release()
	second, err := acquireListenLock(path)
	if err == nil {
		second.Release()
		t.Fatal("second acquire succeeded while the first holds the lock")
	}
	want := "another rectanglego listener is already running (pid " + strconv.Itoa(os.Getpid()) + ")"
	if err.Error() != want {
		t.Fatalf("error = %q, want %q", err, want)
	}
}

func TestListenLockReleaseAllowsReacquire(t *testing.T) {
	path := lockPathIn(t)
	first, err := acquireListenLock(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Release(); err != nil {
		t.Fatal(err)
	}
	second, err := acquireListenLock(path)
	if err != nil {
		t.Fatalf("acquire after release: %v", err)
	}
	second.Release()
}

func TestListenLockCreatesPrivateDirectoryAndFile(t *testing.T) {
	path := lockPathIn(t)
	lock, err := acquireListenLock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Release()
	dirInfo, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if got := dirInfo.Mode().Perm(); got != 0o700 {
		t.Fatalf("directory mode = %o, want 700", got)
	}
	fileInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := fileInfo.Mode().Perm(); got != 0o600 {
		t.Fatalf("file mode = %o, want 600", got)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(data)) != strconv.Itoa(os.Getpid()) {
		t.Fatalf("lock file = %q, want this process's PID", data)
	}
}

func TestListenLockOmitsPIDWhenUnreadable(t *testing.T) {
	path := lockPathIn(t)
	first, err := acquireListenLock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Release()
	// Replacing the contents leaves the lock held, so the second listener cannot
	// read a PID from the file.
	if err := os.WriteFile(path, []byte("not a pid\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = acquireListenLock(path)
	if err == nil || err.Error() != "another rectanglego listener is already running" {
		t.Fatalf("error = %v", err)
	}
}

func TestListenLockNilReleaseIsSafe(t *testing.T) {
	var lock *listenLock
	if err := lock.Release(); err != nil {
		t.Fatal(err)
	}
}

func TestExecuteListenRefusesSecondInstanceBeforeListening(t *testing.T) {
	path := lockPathIn(t)
	holder, err := acquireListenLock(path)
	if err != nil {
		t.Fatal(err)
	}
	defer holder.Release()
	saved := listenLockPath
	listenLockPath = func() (string, error) { return path, nil }
	t.Cleanup(func() { listenLockPath = saved })

	configPath := filepath.Join(t.TempDir(), "settings.json")
	if err := WriteSettingsFile(configPath, DefaultSettings()); err != nil {
		t.Fatal(err)
	}
	listened := false
	err = execute([]string{"listen", "--config", configPath}, io.Discard, io.Discard, func(string, SettingsSnapshot) error { return nil }, func(context.Context, listenerConfig, *listenerReload, listenOptions, func(error)) error {
		listened = true
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "another rectanglego listener is already running") {
		t.Fatalf("execute error = %v", err)
	}
	if listened {
		t.Fatal("listener started while another holds the lock")
	}
}
