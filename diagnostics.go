package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
		return func(err error) { fmt.Fprintln(out, "rectanglego:", err) }
	}
	return func(err error) { _ = json.NewEncoder(out).Encode(describeDiagnostic(err)) }
}

// A one-shot outcome is emitted after the command finishes. Frame fields are
// restricted to single-window placements with geometry available.
type placementOutcome struct {
	Type           string          `json:"type"`
	Action         string          `json:"action"`
	Status         string          `json:"status"`
	RequestedFrame *placementFrame `json:"requested_frame,omitempty"`
	ObservedFrame  *placementFrame `json:"observed_frame,omitempty"`
	Code           diagnosticCode  `json:"code,omitempty"`
	Message        string          `json:"message,omitempty"`
	constrained    bool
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

func reportCommandResult(out io.Writer, report func(error), outcome *placementOutcome, err error) {
	if outcome == nil || outcome.Action == "" {
		if err != nil {
			report(err)
		}
		return
	}
	outcome.Type = "placement_outcome"
	outcome.Status = "applied"
	if err != nil {
		outcome.Status = "failed"
		diagnostic := describeDiagnostic(err)
		outcome.Code, outcome.Message = diagnostic.Code, diagnostic.Message
	}
	if outcome.constrained {
		outcome.Status = "constrained"
		outcome.Code, outcome.Message = diagnosticConstrained, "The window accepted a different frame than requested."
	}
	_ = json.NewEncoder(out).Encode(outcome)
}
