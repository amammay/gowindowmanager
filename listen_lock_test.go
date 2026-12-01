package main

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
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
	dir, err := os.MkdirTemp("", "gowindowmanager-listen-lock")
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
	return filepath.Join(t.TempDir(), "gowindowmanager", listenLockFileName)
}

func TestListenLockSecondAcquireNamesHolderPID(t *testing.T) {
	path := lockPathIn(t)
	first, err := acquireListenLock(path)
	require.NoError(t, err)
	defer first.Release()
	second, err := acquireListenLock(path)
	if err == nil {
		second.Release()
		require.FailNow(t, "second acquire succeeded while the first holds the lock")
	}
	want := "another gowindowmanager listener is already running (pid " + strconv.Itoa(os.Getpid()) + ")"
	require.Equalf(t, want, err.Error(), "error = %q, want %q", err, want)
}

func TestListenLockReleaseAllowsReacquire(t *testing.T) {
	path := lockPathIn(t)
	first, err := acquireListenLock(path)
	require.NoError(t, err)
	noErr(t, first.Release())
	second, err := acquireListenLock(path)
	require.NoErrorf(t, err, "acquire after release: %v", err)
	second.Release()
}

func TestListenLockCreatesPrivateDirectoryAndFile(t *testing.T) {
	path := lockPathIn(t)
	lock, err := acquireListenLock(path)
	require.NoError(t, err)
	defer lock.Release()
	dirInfo, err := os.Stat(filepath.Dir(path))
	require.NoError(t, err)
	{
		got := dirInfo.Mode().Perm()
		require.Equalf(t, os.FileMode(0o700), got, "directory mode = %o, want 700", got)
	}
	fileInfo, err := os.Stat(path)
	require.NoError(t, err)
	{
		got := fileInfo.Mode().Perm()
		require.Equalf(t, os.FileMode(0o600), got, "file mode = %o, want 600", got)
	}
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equalf(t, strconv.Itoa(os.Getpid()), strings.TrimSpace(string(data)), "lock file = %q, want this process's PID", data)
}

func TestListenLockOmitsPIDWhenUnreadable(t *testing.T) {
	path := lockPathIn(t)
	first, err := acquireListenLock(path)
	require.NoError(t, err)
	defer first.Release()
	// Replacing the contents leaves the lock held, so the second listener cannot
	// read a PID from the file.
	noErr(t, os.WriteFile(path, []byte("not a pid\n"), 0o600))
	_, err = acquireListenLock(path)
	require.Falsef(t, err == nil || err.Error() != "another gowindowmanager listener is already running", "error = %v", err)
}

func TestListenLockNilReleaseIsSafe(t *testing.T) {
	var lock *listenLock
	noErr(t, lock.Release())
}

func TestExecuteListenRefusesSecondInstanceBeforeListening(t *testing.T) {
	path := lockPathIn(t)
	holder, err := acquireListenLock(path)
	require.NoError(t, err)
	defer holder.Release()
	saved := listenLockPath
	listenLockPath = func() (string, error) { return path, nil }
	t.Cleanup(func() { listenLockPath = saved })

	configPath := filepath.Join(t.TempDir(), "settings.json")
	noErr(t, WriteSettingsFile(configPath, DefaultSettings()))
	listened := false
	err = execute([]string{"listen", "--config", configPath}, io.Discard, io.Discard, func(string, SettingsSnapshot) error { return nil }, func(context.Context, listenerConfig, *listenerReload, listenOptions, func(error)) error {
		listened = true
		return nil
	})
	require.Falsef(t, err == nil || !strings.Contains(err.Error(), "another gowindowmanager listener is already running"), "execute error = %v", err)
	require.False(t, listened, "listener started while another holds the lock")
}
