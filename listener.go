package main

import (
	"context"
	"time"
)

type hotkeySource interface {
	Start() error
	Next(time.Duration) (Shortcut, error)
	Stop() error
}

const hotkeyPollInterval = 100 * time.Millisecond

func runListener(ctx context.Context, source hotkeySource, action func(Shortcut) error, report func(error)) (result error) {
	if ctx.Err() != nil {
		return nil
	}
	if err := source.Start(); err != nil {
		return err
	}
	defer func() {
		if err := source.Stop(); err != nil && result == nil {
			result = err
		}
	}()
	for ctx.Err() == nil {
		shortcut, err := source.Next(hotkeyPollInterval)
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return nil
		}
		if shortcut.Key == "" {
			continue
		}
		if err := action(shortcut); err != nil {
			report(err)
		}
	}
	return nil
}
