package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestDiagnosticReporterRedactsUnderlyingDetails(t *testing.T) {
	sensitive := errors.New("opening /private/config.json for a confidential window")
	err := fmt.Errorf("outer detail: %w", &classifiedDiagnosticError{diagnosticConfigRead, sensitive})
	for _, structured := range []bool{false, true} {
		var out bytes.Buffer
		diagnosticReporter(&out, structured)(err)
		if !structured {
			if want := "rectanglego: " + err.Error() + "\n"; out.String() != want {
				t.Fatalf("human diagnostics = %q, want %q", out.String(), want)
			}
			continue
		}
		if strings.Contains(out.String(), "private") || strings.Contains(out.String(), "confidential") {
			t.Fatalf("JSON exposed underlying details: %s", out.String())
		}
		var entry cliDiagnostic
		if err := json.Unmarshal(out.Bytes(), &entry); err != nil || entry.Code != diagnosticConfigRead || entry.Message == "" {
			t.Fatalf("JSON diagnostic = %+v, decode error %v", entry, err)
		}
	}
}

func TestExecuteAndListenerDiagnostics(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var out bytes.Buffer
	report := diagnosticReporter(&out, true)
	missing := filepath.Join(t.TempDir(), "private-config.json")
	err := executeWithDiagnostics([]string{"left-half", "--config", missing}, io.Discard, io.Discard, nil, nil, report, nil)
	if err == nil {
		t.Fatal("missing config unexpectedly succeeded")
	}
	report(err)
	err = executeWithDiagnostics([]string{"listen"}, io.Discard, io.Discard, nil,
		func(_ context.Context, _ listenerConfig, _ *listenerReload, _ listenOptions, report func(error)) error {
			report(errors.New("confidential private window title"))
			report(&constrainedPlacementError{msg: "another private window title"})
			return nil
		}, report, nil)
	if err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(&out)
	for _, want := range []diagnosticCode{diagnosticConfigRead, diagnosticUnknown, diagnosticConstrained} {
		var entry cliDiagnostic
		if err := decoder.Decode(&entry); err != nil || entry.Code != want || strings.Contains(entry.Message, "private") {
			t.Fatalf("JSON diagnostic = %+v, want code %q, decode error %v", entry, want, err)
		}
	}
	var extra cliDiagnostic
	if err := decoder.Decode(&extra); err != io.EOF {
		t.Fatalf("unexpected extra diagnostic: %+v, error %v", extra, err)
	}
}

type verifiedPlacementWindow struct{ *ffHandle }

func (w verifiedPlacementWindow) ApplyAchieved(target Rect) (Rect, error) {
	err := w.Apply(target)
	return w.state.frame, err
}

func TestOneShotPlacementOutcomes(t *testing.T) {
	start := Rect{100, 100, 300, 200}
	for _, tc := range []struct {
		name, action, canonical, status string
		verified                        bool
		writes                          []ffApply
		requested, observed             Rect
		wantError                       bool
	}{
		{"verified placement", "left", "left-half", "applied", true, nil, Rect{0, 0, 600, 800}, Rect{0, 0, 600, 800}, false},
		{"placement without read-back", "left", "left-half", "applied", false, nil, Rect{0, 0, 600, 800}, Rect{}, false},
		{"constrained center", "center", "center", "constrained", true, []ffApply{{kind: ffConstrain, frame: Rect{450, 300, 200, 200}}}, Rect{450, 300, 300, 200}, Rect{450, 300, 200, 200}, true},
		{"realigned constraint", "right-half", "right-half", "constrained", true, []ffApply{{kind: ffConstrain, frame: Rect{600, 0, 400, 800}}}, Rect{600, 0, 600, 800}, Rect{800, 0, 400, 800}, false},
		{"failed placement", "left", "left-half", "failed", true, []ffApply{{kind: ffReject, err: errors.New("private window details")}}, Rect{0, 0, 600, 800}, Rect{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := ffWin("fixture", start)
			state.script = tc.writes
			window := &ffHandle{state: state, snapshot: start}
			outcome := &placementOutcome{}
			var stderr, stdout bytes.Buffer
			report := diagnosticReporter(&stderr, true)
			err := executeWithDiagnostics([]string{tc.action}, &stdout, io.Discard, func(action string, settings SettingsSnapshot) error {
				return performOneShotPlacement(action, settings, func() (historyWindow, error) {
					if tc.verified {
						return verifiedPlacementWindow{window}, nil
					}
					return window, nil
				}, newFFBackend(state).displays, nil, nil, nil, outcome)
			}, nil, report, outcome)
			if (err != nil) != tc.wantError {
				t.Fatalf("execute error = %v, wanted error = %t", err, tc.wantError)
			}
			reportCommandResult(&stderr, report, outcome, err)
			if stdout.Len() != 0 || strings.Contains(stderr.String(), "private") {
				t.Fatalf("unexpected output: stdout=%q stderr=%q", &stdout, &stderr)
			}
			var got placementOutcome
			if err := json.Unmarshal(stderr.Bytes(), &got); err != nil {
				t.Fatalf("expected one outcome: %v", err)
			}
			if got.Type != "placement_outcome" || got.Action != tc.canonical || got.Status != tc.status ||
				!reflect.DeepEqual(got.RequestedFrame, placementFrameFrom(tc.requested)) || !reflect.DeepEqual(got.ObservedFrame, placementFrameFrom(tc.observed)) {
				t.Fatalf("unexpected outcome: %s", &stderr)
			}
		})
	}
}

func TestOneShotOutcomeCLISelection(t *testing.T) {
	for _, tc := range []struct {
		name, action, status string
		args                 []string
		code                 diagnosticCode
	}{
		{"multiple windows", "tile-all", "applied", []string{"tile-all"}, ""},
		{"URL action", "left-half", "applied", []string{"open-url", "rectangle://execute-action?name=left"}, ""},
		{"bad URL", "", "", []string{"open-url", "private-invalid-url"}, diagnosticUnknown},
		{"bad config", "left-half", "failed", []string{"left-half", "--config", filepath.Join(t.TempDir(), "private-config")}, diagnosticConfigRead},
	} {
		t.Run(tc.name, func(t *testing.T) {
			outcome := &placementOutcome{}
			var stderr bytes.Buffer
			report := diagnosticReporter(&stderr, true)
			err := executeWithDiagnostics(tc.args, io.Discard, io.Discard, func(string, SettingsSnapshot) error { return nil }, nil, report, outcome)
			reportCommandResult(&stderr, report, outcome, err)
			var got placementOutcome
			if err := json.Unmarshal(stderr.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
			if got.Action != tc.action || got.Status != tc.status || got.Code != tc.code ||
				got.RequestedFrame != nil || got.ObservedFrame != nil || strings.Contains(stderr.String(), "private") {
				t.Fatalf("unexpected diagnostic: %s", &stderr)
			}
		})
	}
}
