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

	"github.com/stretchr/testify/require"
)

func TestDiagnosticReporterRedactsUnderlyingDetails(t *testing.T) {
	sensitive := errors.New("opening /private/config.json for a confidential window")
	err := fmt.Errorf("outer detail: %w", &classifiedDiagnosticError{diagnosticConfigRead, sensitive})
	for _, structured := range []bool{false, true} {
		var out bytes.Buffer
		diagnosticReporter(&out, structured)(err)
		if !structured {
			if want := "gowindowmanager: " + err.Error() + "\n"; out.String() != want {
				require.FailNowf(t, "test failure", "human diagnostics = %q, want %q", out.String(), want)
			}
			continue
		}
		if strings.Contains(out.String(), "private") || strings.Contains(out.String(), "confidential") {
			require.FailNowf(t, "test failure", "JSON exposed underlying details: %s", out.String())
		}
		var entry cliDiagnostic
		{
			err := json.Unmarshal(out.Bytes(), &entry)
			require.Falsef(t, err != nil || entry.Code != diagnosticConfigRead || entry.Message == "", "JSON diagnostic = %+v, decode error %v", entry, err)
		}
	}
}

func TestExecuteAndListenerDiagnostics(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var out bytes.Buffer
	report := diagnosticReporter(&out, true)
	missing := filepath.Join(t.TempDir(), "private-config.json")
	err := executeWithDiagnostics([]string{"left-half", "--config", missing}, io.Discard, io.Discard, nil, nil, report, nil)
	require.Error(t, err, "missing config unexpectedly succeeded")
	report(err)
	err = executeWithDiagnostics([]string{"listen"}, io.Discard, io.Discard, nil,
		func(_ context.Context, _ listenerConfig, _ *listenerReload, _ listenOptions, report func(error)) error {
			report(errors.New("confidential private window title"))
			report(&constrainedPlacementError{msg: "another private window title"})
			return nil
		}, report, nil)
	require.NoError(t, err)
	decoder := json.NewDecoder(&out)
	for _, want := range []diagnosticCode{diagnosticConfigRead, diagnosticUnknown, diagnosticConstrained} {
		var entry cliDiagnostic
		{
			err := decoder.Decode(&entry)
			require.Falsef(t, err != nil || entry.Code != want || strings.Contains(entry.Message, "private"), "JSON diagnostic = %+v, want code %q, decode error %v", entry, want, err)
		}
	}
	var extra cliDiagnostic
	{
		err := decoder.Decode(&extra)
		require.Truef(t, (err) == (io.EOF), "unexpected extra diagnostic: %+v, error %v", extra, err)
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
				return performOneShotPlacement(action, settings, oneShotPlacementDeps{
					open: func() (historyWindow, error) {
						if tc.verified {
							return verifiedPlacementWindow{window}, nil
						}
						return window, nil
					},
					displays: newFFBackend(state).displays,
				}, outcome)
			}, nil, report, outcome)
			require.Equalf(t, tc.wantError, err != nil, "execute error = %v, wanted error = %t", err, tc.wantError)
			reportCommandResult(&stderr, report, outcome, err)
			require.Falsef(t, stdout.Len() != 0 || strings.Contains(stderr.String(), "private"), "unexpected output: stdout=%q stderr=%q", &stdout, &stderr)
			var got placementOutcome
			{
				err := json.Unmarshal(stderr.Bytes(), &got)
				require.NoErrorf(t, err, "expected one outcome: %v", err)
			}
			require.Falsef(t, got.Type != "placement_outcome" || got.Action != tc.canonical || got.Status != tc.status ||
				!reflect.DeepEqual(got.RequestedFrame, placementFrameFrom(tc.requested)) || !reflect.DeepEqual(got.ObservedFrame, placementFrameFrom(tc.observed)), "unexpected outcome: %s", &stderr)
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
			noErr(t, json.Unmarshal(stderr.Bytes(), &got))
			require.Falsef(t, got.Action != tc.action || got.Status != tc.status || got.Code != tc.code ||
				got.RequestedFrame != nil || got.ObservedFrame != nil || strings.Contains(stderr.String(), "private"), "unexpected diagnostic: %s", &stderr)
		})
	}
}

func TestListenerPlacementOutcomePreservesUnreportedErrors(t *testing.T) {
	var out bytes.Buffer
	report := diagnosticReporter(&out, true)
	var placement error = &reportedPlacementError{&constrainedPlacementError{msg: "window title"}}
	report(fmt.Errorf("placement: %w", placement))
	if out.Len() != 0 {
		require.FailNowf(t, "test failure", "placement error was reported twice: %s", out.String())
	}
	report(errors.Join(placement, &classifiedDiagnosticError{diagnosticConfigRead, errors.New("private path")}))
	var entry cliDiagnostic
	if err := json.Unmarshal(out.Bytes(), &entry); err != nil || entry.Code != diagnosticConfigRead || strings.Contains(out.String(), "private") {
		require.FailNowf(t, "test failure", "joined diagnostics = %s, error %v", out.String(), err)
	}
}

func TestListenerPlacementOutcomeLifecycle(t *testing.T) {
	start := Rect{100, 100, 200, 200}
	for _, mode := range []string{"immediate", "animated", "retarget", "cancel", "finish", "shutdown", "invalid settlement"} {
		t.Run(mode, func(t *testing.T) {
			r := newAnimRig(start, mode != "immediate")
			s := animSession(t, r, func() *animTestWindow { return r.window(7) }, singleDisplay, mode != "immediate")
			defer s.Close()
			var out bytes.Buffer
			s.reportPlacement = func(outcome *placementOutcome, err error) {
				writePlacementOutcome(&out, outcome, err)
			}
			if mode == "invalid settlement" {
				r.animator.core.missionControlActive = func() bool { return true }
			}
			mustPerform(t, s, "left-half")
			if mode != "immediate" && mode != "invalid settlement" && out.Len() != 0 {
				require.FailNowf(t, "test failure", "outcome emitted before settlement: %s", out.String())
			}
			want := []string{"applied"}
			switch mode {
			case "animated":
				r.settle(t)
			case "retarget":
				mustPerform(t, s, "right-half")
				r.settle(t)
				want = []string{"cancelled", "applied"}
			case "cancel":
				r.animator.Cancel()
				want = []string{"cancelled"}
			case "finish":
				r.animator.Finish()
				want = []string{"failed"}
			case "shutdown":
				s.Close()
				want = []string{"cancelled"}
			case "invalid settlement":
				want = []string{"failed"}
			}
			r.animator.Cancel()
			dec := json.NewDecoder(&out)
			for i, status := range want {
				action := "left-half"
				if i == 1 {
					action = "right-half"
				}
				var got placementOutcome
				{
					err := dec.Decode(&got)
					require.Falsef(t, err != nil || got.Action != action || got.Status != status || got.Source != "shortcut" || got.RequestedFrame == nil, "outcome = %+v, want %s %s shortcut, error %v", got, action, status, err)
				}
				verified := status == "applied" && mode != "immediate"
				require.Equalf(t, verified, got.ObservedFrame != nil, "unexpected frame verification %+v", got)
			}
			var extra placementOutcome
			{
				err := dec.Decode(&extra)
				require.Truef(t, (err) == (io.EOF), "unexpected extra result %+v, error %v", extra, err)
			}
		})
	}
}
