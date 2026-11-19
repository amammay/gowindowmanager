package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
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
	err := executeWithDiagnostics([]string{"left-half", "--config", missing}, io.Discard, io.Discard, nil, nil, report)
	if err == nil {
		t.Fatal("missing config unexpectedly succeeded")
	}
	report(err)
	err = executeWithDiagnostics([]string{"listen"}, io.Discard, io.Discard, nil,
		func(_ context.Context, _ listenerConfig, _ *listenerReload, _ listenOptions, report func(error)) error {
			report(errors.New("confidential private window title"))
			report(&constrainedPlacementError{msg: "another private window title"})
			return nil
		}, report)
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
