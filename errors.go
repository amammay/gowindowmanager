package main

import (
	"errors"
	"fmt"
)

var (
	errNoDisplays    = errors.New("no displays available")
	errUnknownAction = errors.New("unknown action")
)

// constrainedPlacementError reports a write that the application accepted only
// partially. Actual is the frame read back after attempting Requested.
type constrainedPlacementError struct {
	Requested Rect
	Actual    Rect
	msg       string
}

func (e *constrainedPlacementError) Error() string {
	return fmt.Sprintf("%s. Requested [%s], actual [%s] in points",
		e.msg, formatPlacementFrame(e.Requested), formatPlacementFrame(e.Actual))
}

func formatPlacementFrame(frame Rect) string {
	return fmt.Sprintf("x=%g y=%g width=%g height=%g", frame.X, frame.Y, frame.Width, frame.Height)
}
