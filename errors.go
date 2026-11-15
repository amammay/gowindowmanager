package main

import "errors"

var (
	errNoDisplays    = errors.New("no displays available")
	errUnknownAction = errors.New("unknown action")
)

// constrainedPlacementError reports a write that the application accepted only
// partially: the window now sits at Actual, not at the requested frame.
type constrainedPlacementError struct {
	Actual Rect
	msg    string
}

func (e *constrainedPlacementError) Error() string { return e.msg }
