//go:build !darwin && !linux

package main

// On platforms without syscall.Flock the listener runs without the single-instance
// guard. The listener has no native shortcut support there anyway.

type listenLock struct{}

var listenLockPath = func() (string, error) { return "", nil }

func acquireListenLock(string) (*listenLock, error) { return &listenLock{}, nil }

func (*listenLock) Release() error { return nil }
