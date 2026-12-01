package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/amammay/gowindowmanager/internal/coop"
	"io"
	"time"
)

type diagnosticCode string

const (
	diagnosticInvalidArguments diagnosticCode = "invalid_arguments"
	diagnosticConfigRead       diagnosticCode = "config_read_failed"
	diagnosticInvalidConfig    diagnosticCode = "invalid_config"
	diagnosticAccessibility    diagnosticCode = "accessibility_denied"
	diagnosticRegistration     diagnosticCode = "shortcut_registration_failed"
	diagnosticAlreadyRunning   diagnosticCode = "listener_already_running"
	diagnosticConstrained      diagnosticCode = "placement_constrained"
	diagnosticNoDisplays       diagnosticCode = "no_displays"
	diagnosticUnknown          diagnosticCode = "operation_failed"
)

type classifiedDiagnosticError struct {
	code diagnosticCode
	err  error
}

func (e *classifiedDiagnosticError) Error() string { return e.err.Error() }
func (e *classifiedDiagnosticError) Unwrap() error { return e.err }

type cliDiagnostic struct {
	Code    diagnosticCode `json:"code"`
	Message string         `json:"message"`
}

// describeDiagnostic uses fixed messages. Raw errors can contain paths, user
// configuration, or details about the application or window being placed.
func describeDiagnostic(err error) cliDiagnostic {
	var categorized *classifiedDiagnosticError
	var constrained *constrainedPlacementError
	var running *listenerRunningError
	var skip *skippedActionError
	switch {
	case errors.As(err, &categorized):
		switch categorized.code {
		case diagnosticInvalidArguments:
			return cliDiagnostic{diagnosticInvalidArguments, "Invalid arguments. See the command help for usage."}
		case diagnosticConfigRead:
			return cliDiagnostic{diagnosticConfigRead, "The configuration file could not be read."}
		case diagnosticInvalidConfig:
			return cliDiagnostic{diagnosticInvalidConfig, "The configuration file contains invalid settings."}
		case diagnosticAccessibility:
			return cliDiagnostic{diagnosticAccessibility, "Grant Accessibility access in macOS Privacy & Security and retry."}
		case diagnosticRegistration:
			return cliDiagnostic{diagnosticRegistration, "Global shortcut registration failed. Check for conflicting keyboard shortcuts."}
		}
	case errors.As(err, &skip):
		return cliDiagnostic{diagnosticSkipped, describeSkip(skip.reason)}
	case errors.As(err, &constrained):
		return cliDiagnostic{diagnosticConstrained, "The window accepted a different frame than requested."}
	case errors.As(err, &running):
		return cliDiagnostic{diagnosticAlreadyRunning, "A listener is already running."}
	case errors.Is(err, errNoDisplays):
		return cliDiagnostic{diagnosticNoDisplays, "No displays are available."}
	}
	return cliDiagnostic{diagnosticUnknown, "The operation failed. Use human-readable diagnostics for details."}
}

func diagnosticReporter(out io.Writer, structured bool) func(error) {
	if !structured {
		return func(err error) { fmt.Fprintln(out, "gowindowmanager:", err) }
	}
	return func(err error) {
		if err = unreportedDiagnosticError(err); err != nil {
			_ = json.NewEncoder(out).Encode(describeDiagnostic(err))
		}
	}
}

// A placement outcome is emitted when the request finishes. Frame fields are
// restricted to single-window placements with geometry available.
type placementOutcome struct {
	Type           string          `json:"type"`
	Action         string          `json:"action"`
	Source         string          `json:"source,omitempty"`
	Status         string          `json:"status"`
	RequestedFrame *placementFrame `json:"requested_frame,omitempty"`
	ObservedFrame  *placementFrame `json:"observed_frame,omitempty"`
	Code           diagnosticCode  `json:"code,omitempty"`
	Message        string          `json:"message,omitempty"`
	// Time is the RFC 3339 completion time. AppBundleID names the target
	// application; window titles are never recorded. Reason qualifies a
	// skipped or constrained status.
	Time        string `json:"time,omitempty"`
	AppBundleID string `json:"app_bundle_id,omitempty"`
	Reason      string `json:"reason,omitempty"`
	DurationMS  int64  `json:"duration_ms"`
	constrained bool
	started     time.Time
}

type placementFrame struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

func placementFrameFrom(frame Rect) *placementFrame {
	if !validSizeWarningRect(frame) {
		return nil
	}
	return &placementFrame{frame.X, frame.Y, frame.Width, frame.Height}
}

func (o *placementOutcome) setAction(name string) {
	if o == nil {
		return
	}
	o.Action = name
	if definition, ok := LookupAction(name); ok {
		o.Action = definition.Name
	}
}

func (o *placementOutcome) recordConstraint(err error) {
	var constrained *constrainedPlacementError
	if errors.As(err, &constrained) {
		o.constrained = true
		o.ObservedFrame = placementFrameFrom(constrained.Actual)
	}
}

// recordFixedSize annotates the placement of a window the fixed-size mover placed,
// given the final write error. A write that failed outright is not a constraint:
// its record stays failed, as its exit status says.
func (o *placementOutcome) recordFixedSize(writeErr error) {
	var constrained *constrainedPlacementError
	if o == nil || writeErr != nil && !errors.As(writeErr, &constrained) {
		return
	}
	o.Reason, o.constrained = reasonFixedSize, true
}

func reportCommandResult(out io.Writer, report func(error), outcome *placementOutcome, err error) {
	if outcome == nil || outcome.Action == "" {
		if err != nil {
			report(err)
		}
		return
	}
	writePlacementOutcome(out, outcome, err)
}

func writePlacementOutcome(out io.Writer, outcome *placementOutcome, err error) {
	outcome.Type = "placement_outcome"
	if outcome.Status == "" {
		outcome.Status = "applied"
	}
	if err != nil {
		outcome.Status = "failed"
		diagnostic := describeDiagnostic(err)
		outcome.Code, outcome.Message = diagnostic.Code, diagnostic.Message
		var skip *skippedActionError
		var categorized *classifiedDiagnosticError
		if errors.As(err, &skip) {
			outcome.Status, outcome.Reason = "skipped", string(skip.reason)
		} else if errors.As(err, &categorized) && categorized.code == diagnosticAccessibility {
			outcome.Status, outcome.Reason = "skipped", string(skipNotAuthorized)
		}
	}
	if outcome.constrained {
		outcome.Status = "constrained"
		outcome.Code, outcome.Message = diagnosticConstrained, "The window accepted a different frame than requested."
	}
	outcome.finish()
	_ = json.NewEncoder(out).Encode(outcome)
}

// reportedPlacementError lets the listener retain its error handling without
// emitting a second JSON record for an already reported placement.
type reportedPlacementError struct{ error }

func (e *reportedPlacementError) Unwrap() error { return e.error }

// Poll can join placement and unrelated errors. Keep the latter reportable
// even when a placement in the same poll already has a terminal record.
func unreportedDiagnosticError(err error) error {
	for cause := err; cause != nil; cause = errors.Unwrap(cause) {
		switch cause := cause.(type) { //nolint:errorlint // the loop walks the chain itself, one link at a time
		case *reportedPlacementError:
			return nil
		case interface{ Unwrap() []error }:
			var remaining []error
			for _, part := range cause.Unwrap() {
				if part = unreportedDiagnosticError(part); part != nil {
					remaining = append(remaining, part)
				}
			}
			return errors.Join(remaining...)
		}
	}
	return err
}

var errUnverifiedAnimation = errors.New("animation ended without a verified frame")

func listenerPlacementOutcome(action string, source coop.Source) *placementOutcome {
	outcome := newPlacementOutcome("")
	outcome.setAction(action)
	switch source {
	case coop.SourceKeyboardShortcut:
		outcome.Source = "shortcut"
	case coop.SourceMenuItem:
		outcome.Source = "menu"
	case coop.SourceURL:
		outcome.Source = "url"
	case coop.SourceDragToSnap:
		outcome.Source = "drag_snap"
	case coop.SourceTitleBar:
		outcome.Source = "title_bar"
	case coop.SourceNewWindow:
		outcome.Source = "new_window"
	}
	return outcome
}
