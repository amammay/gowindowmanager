//go:build darwin || linux

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/signal"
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

// listenLockFileName is the lock file inside the gowindowmanager cache directory.
const listenLockFileName = "listen.lock"

// listenLockPath returns the lock file for a listener. Tests replace it so they
// never touch the user's cache directory.
var listenLockPath = defaultListenLockPath

// defaultListenLockPath is <os.UserCacheDir()>/gowindowmanager/listen.lock.
func defaultListenLockPath() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("locate the listener lock directory: %w", err)
	}
	return filepath.Join(dir, "gowindowmanager", listenLockFileName), nil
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
			return nil, newListenerRunningError(path)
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

// listenerRunningError is returned when another listener holds the lock. PID is
// the holder's PID from the lock file, or zero when the file cannot be read. A
// second launch uses it to ask the holder to open its menu (relaunch.go).
type listenerRunningError struct {
	PID int
}

func (e *listenerRunningError) Error() string {
	if e.PID > 0 {
		return fmt.Sprintf("another gowindowmanager listener is already running (pid %d)", e.PID)
	}
	return "another gowindowmanager listener is already running"
}

// newListenerRunningError reads the holder's PID from the lock file.
func newListenerRunningError(path string) error {
	pid, _, _ := listenLockHolder(path)
	return &listenerRunningError{PID: pid}
}

// listenLockHolder reports whether the lock at path is held by another process and,
// when it is, the PID the holder wrote. A missing lock file is not held. The
// probe takes the lock without blocking and gives it back at once: a failure to
// take it means a holder has it. The PID is read only after that, so it is the
// holder's, and a zero PID means the file does not hold a positive number.
func listenLockHolder(path string) (pid int, held bool, err error) {
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("open listener lock: %w", err)
	}
	defer file.Close()
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
		syscall.Flock(int(file.Fd()), syscall.LOCK_UN)
		return 0, false, nil
	} else if !errors.Is(err, syscall.EWOULDBLOCK) {
		return 0, false, fmt.Errorf("probe listener lock: %w", err)
	}
	data, readErr := os.ReadFile(path)
	if readErr != nil {
		return 0, true, nil
	}
	pid, convErr := strconv.Atoi(strings.TrimSpace(string(data)))
	if convErr != nil || pid <= 0 {
		return 0, true, nil
	}
	return pid, true, nil
}

// signalListener sends SIGUSR1 to a listener, which opens its menu or settings.
// Tests replace it, so they never signal a real process.
var signalListener = func(pid int) error {
	return syscall.Kill(pid, syscall.SIGUSR1)
}

// notifyListenerRelaunch routes SIGUSR1 to the returned channel until stop is
// called. A listener installs it before it takes the lock, so a signal from a
// second launch never reaches a process without the handler.
func notifyListenerRelaunch() (<-chan os.Signal, func()) {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGUSR1)
	return signals, func() { signal.Stop(signals) }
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
