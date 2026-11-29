//go:build !darwin && !linux

package main

import (
	"errors"
	"os"
)

// On platforms without syscall.Flock the listener runs without the single-instance
// guard. The listener has no native shortcut support there anyway.

type listenLock struct{}

type listenerRunningError struct {
	PID int
}

func (e *listenerRunningError) Error() string {
	return "another gowindowmanager listener is already running"
}

var listenLockPath = func() (string, error) { return "", nil }

func acquireListenLock(string) (*listenLock, error) { return &listenLock{}, nil }

func (*listenLock) Release() error { return nil }

// Without the guard no lock is ever held, so nothing is signalled.
func listenLockHolder(string) (int, bool, error) { return 0, false, nil }

var signalListener = func(int) error { return errors.New("signals are not supported on this platform") }

func notifyListenerRelaunch() (<-chan os.Signal, func()) { return nil, func() {} }
