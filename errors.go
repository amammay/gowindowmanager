package main

import "errors"

var (
	errNoDisplays    = errors.New("no displays available")
	errUnknownAction = errors.New("unknown action")
)
