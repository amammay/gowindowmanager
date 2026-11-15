package main

import (
	"context"
	"time"
)

type hotkeySource interface {
	Start() error
	Next(time.Duration) (string, error)
	Stop() error
}

const hotkeyPollInterval = 100 * time.Millisecond

func runListener(ctx context.Context, source hotkeySource, action func(string) error, report func(error)) (result error) {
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
		name, err := source.Next(hotkeyPollInterval)
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return nil
		}
		if name == "" {
			continue
		}
		if err := action(name); err != nil {
			report(err)
		}
	}
	return nil
}
