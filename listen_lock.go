//go:build darwin || linux

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// listenLock is the single-instance guard of listen. Upstream is an app bundle,
// which macOS keeps to one running instance; this command-line port takes an
// exclusive, non-blocking flock on a lock file instead. The kernel drops the lock
// when the process exits, even after a crash, so a stale file never blocks a new
// listener.
type listenLock struct {
	file *os.File
}

// listenLockFileName is the lock file inside the rectanglego cache directory.
const listenLockFileName = "listen.lock"

// listenLockPath returns the lock file for a listener. Tests replace it so they
// never touch the user's cache directory.
var listenLockPath = defaultListenLockPath

// defaultListenLockPath is <os.UserCacheDir()>/rectanglego/listen.lock.
func defaultListenLockPath() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("locate the listener lock directory: %w", err)
	}
	return filepath.Join(dir, "rectanglego", listenLockFileName), nil
}

// acquireListenLock takes the exclusive lock at path and writes this process's PID
// into the file. The directory is created with mode 0700 and the file with 0600.
// A second listener fails at once, naming the PID the holder wrote, and omits the
// PID when the file cannot be read.
func acquireListenLock(path string) (*listenLock, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create listener lock directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open listener lock: %w", err)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, listenerRunningError(path)
		}
		return nil, fmt.Errorf("lock listener: %w", err)
	}
	if err := file.Truncate(0); err != nil {
		syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		file.Close()
		return nil, fmt.Errorf("write listener lock: %w", err)
	}
	if _, err := file.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0); err != nil {
		syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		file.Close()
		return nil, fmt.Errorf("write listener lock: %w", err)
	}
	return &listenLock{file: file}, nil
}

// listenerRunningError names the holder's PID when the lock file holds a readable
// positive PID.
func listenerRunningError(path string) error {
	data, err := os.ReadFile(path)
	if err == nil {
		if pid, convErr := strconv.Atoi(strings.TrimSpace(string(data))); convErr == nil && pid > 0 {
			return fmt.Errorf("another rectanglego listener is already running (pid %d)", pid)
		}
	}
	return errors.New("another rectanglego listener is already running")
}

// Release drops the lock and closes the file. It is safe to call on a nil lock.
// The lock file stays in place, so no path can race with another listener's
// open-and-lock.
func (l *listenLock) Release() error {
	if l == nil || l.file == nil {
		return nil
	}
	err := syscall.Flock(int(l.file.Fd()), syscall.LOCK_UN)
	closeErr := l.file.Close()
	l.file = nil
	return errors.Join(err, closeErr)
}
