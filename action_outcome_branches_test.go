package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// Every error class has a fixed message and code, so structured output carries
// no path, configuration or window detail, and an exit status that matches.
func TestDiagnosticClassification(t *testing.T) {
	secret := errors.New("/Users/someone/secret window title")
	classified := func(code diagnosticCode) error { return &classifiedDiagnosticError{code, secret} }
	for _, tc := range []struct {
		name string
		err  error
		code diagnosticCode
		exit int
	}{
		{"invalid arguments", classified(diagnosticInvalidArguments), diagnosticInvalidArguments, exitFailed},
		{"config read", classified(diagnosticConfigRead), diagnosticConfigRead, exitFailed},
		{"invalid config", classified(diagnosticInvalidConfig), diagnosticInvalidConfig, exitFailed},
		{"accessibility", classified(diagnosticAccessibility), diagnosticAccessibility, exitNotAuthorized},
		{"registration", classified(diagnosticRegistration), diagnosticRegistration, exitFailed},
		{"code without a message", classified("a code without a message"), diagnosticUnknown, exitFailed},
		{"skipped for a disabled app", skipped(skipDisabledApp, secret), diagnosticSkipped, exitSkipped},
		{"skipped when not authorized", skipped(skipNotAuthorized, secret), diagnosticSkipped, exitNotAuthorized},
		{"constrained placement", &constrainedPlacementError{msg: secret.Error()}, diagnosticConstrained, exitConstrained},
		{"listener already running", &listenerRunningError{}, diagnosticAlreadyRunning, exitFailed},
		{"no displays", errNoDisplays, diagnosticNoDisplays, exitFailed},
		{"unclassified error", secret, diagnosticUnknown, exitFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, err := range []error{tc.err, fmt.Errorf("while placing: %w", tc.err)} {
				got := describeDiagnostic(err)
				if got.Code != tc.code || got.Message == "" || strings.Contains(got.Message, "secret") {
					t.Errorf("describeDiagnostic(%T) = %+v; want code %s with a fixed message", tc.err, got, tc.code)
				}
				{
					exit := exitCodeFor(err)
					assert.Equalf(t, tc.exit, exit, "exitCodeFor(%T %s) = %d; want %d", tc.err, tc.code, exit, tc.exit)
				}
			}
		})
	}
}

func TestDescribeSkipMessagesAreDistinct(t *testing.T) {
	seen := map[string]skipReason{}
	for _, reason := range []skipReason{skipDisabledApp, skipNoFocusedWindow, skipNotAuthorized, skipNoEligibleWindow, "other"} {
		message := describeSkip(reason)
		{
			previous, ok := seen[message]
			if ok || message == "" {
				t.Errorf("%s and %s share the message %q", previous, reason, message)
			}
		}
		seen[message] = reason
	}
}

func TestOutcomeSummary(t *testing.T) {
	for _, tc := range []struct {
		outcome placementOutcome
		want    string
	}{
		{placementOutcome{Action: "left-half", Status: "failed"}, "left-half failed"},
		{placementOutcome{Action: "left-half", Status: "skipped", Source: "menu"}, "left-half skipped from menu"},
		{placementOutcome{Action: "left-half", Status: "skipped", Source: "url", Reason: "disabled_app", Message: "Off."},
			"left-half skipped from url (disabled_app): Off."},
		{placementOutcome{Action: "left-half", Status: "failed", Message: "Broken."}, "left-half failed: Broken."},
	} {
		t.Run(tc.want, func(t *testing.T) {
			got := outcomeSummary(&tc.outcome)
			assert.Equalf(t, tc.want, got, "outcomeSummary = %q; want %q", got, tc.want)
		})
	}
}

// A denied Accessibility grant is a skip, and a constraint outranks the error
// status, whichever way the action ended.
func TestWritePlacementOutcomeStatus(t *testing.T) {
	for _, tc := range []struct {
		name           string
		err            error
		constrained    bool
		status, reason string
	}{
		{name: "applied", status: "applied"},
		{name: "failed", err: errors.New("x"), status: "failed"},
		{name: "denied", err: &classifiedDiagnosticError{diagnosticAccessibility, errors.New("x")},
			status: "skipped", reason: string(skipNotAuthorized)},
		{name: "skip", err: skipped(skipDisabledApp, errors.New("x")), status: "skipped", reason: string(skipDisabledApp)},
		{name: "constrained", constrained: true, status: "constrained"},
		{name: "constrained with an error", err: errors.New("x"), constrained: true, status: "constrained"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			outcome := &placementOutcome{Action: "left-half", constrained: tc.constrained}
			writePlacementOutcome(&out, outcome, tc.err)
			var got placementOutcome
			noErr(t, json.Unmarshal(out.Bytes(), &got))
			if got.Status != tc.status || got.Reason != tc.reason || got.Type != "placement_outcome" || got.Time == "" {
				t.Errorf("record = %+v; want status %q reason %q", got, tc.status, tc.reason)
			}
		})
	}
}

// Outcome methods are called on paths that may report nothing.
func TestNilOutcomeIsIgnored(t *testing.T) {
	var o *placementOutcome
	o.setSource("menu")
	o.setApp(nil)
	o.setAction("left-half")
}

func TestPlacementFrameFromRejectsUnusableFrames(t *testing.T) {
	{
		got := placementFrameFrom(Rect{})
		assert.Nilf(t, got, "empty frame recorded as %+v", got)
	}
	{
		got := placementFrameFrom(Rect{-10, 0, 20, 30})
		if got == nil || *got != (placementFrame{-10, 0, 20, 30}) {
			t.Errorf("frame = %+v", got)
		}
	}
}

func TestParseExportFilterBoundaries(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, tc := range []struct {
		args    []string
		want    exportFilter
		wantErr string
	}{
		{args: nil},
		{args: []string{"--since=0s"}, want: exportFilter{since: now}},
		{args: []string{"--since", "2026-01-01T00:00:00Z"}, want: exportFilter{since: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}},
		{args: []string{"--source=menu", "--outcome", "failed"}, want: exportFilter{source: "menu", outcome: "failed"}},
		{args: []string{"--source", "menu", "--source", "url"}, want: exportFilter{source: "url"}},
		{args: []string{"--since=-1h"}, wantErr: "invalid --since"},
		{args: []string{"--since=yesterday"}, wantErr: "invalid --since"},
		{args: []string{"--since"}, wantErr: "requires a value"},
		{args: []string{"--source="}, wantErr: "requires a value"},
		{args: []string{"--outcome", ""}, wantErr: "requires a value"},
		{args: []string{"--limit=1"}, wantErr: "unknown diagnostics export option"},
		{args: []string{"menu"}, wantErr: "unknown diagnostics export option"},
	} {
		t.Run(tc.wantErr, func(t *testing.T) {
			got, err := parseExportFilter(tc.args, now)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Errorf("%q: error = %v; want %q", tc.args, err, tc.wantErr)
				}
				return
			}
			if err != nil || !got.since.Equal(tc.want.since) || got.source != tc.want.source || got.outcome != tc.want.outcome {
				t.Errorf("%q = %+v, %v; want %+v", tc.args, got, err, tc.want)
			}
		})
	}
}

// The since bound is inclusive, and a record whose time cannot be read, or a
// line that is no record, does not pass an active filter.
func TestFilterDiagnosticsSinceBoundary(t *testing.T) {
	at := func(stamp string) string { return `{"status":"applied","time":"` + stamp + `"}` + "\n" }
	kept := at("2026-01-02T03:04:05Z") + at("2026-01-02T03:04:05.000000001Z")
	data := at("2026-01-02T03:04:04.999999999Z") + kept + at("soon") + `{"status":"applied"}` + "\n" +
		`{"time":"2027-01-01T00:00:00Z"}` + "\nnot json\n"
	got := filterDiagnostics([]byte(data), exportFilter{since: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)})
	assert.Equalf(t, kept, string(got), "filtered:\n%s\nwant:\n%s", got, kept)
	{
		all := filterDiagnostics([]byte(data), exportFilter{})
		assert.Equal(t, data, string(all), "an inactive filter changed the data")
	}
}
