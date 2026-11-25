package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

type bundledWindow struct {
	*ffHandle
	bundle string
}

func (w bundledWindow) AppBundleID() (string, bool) { return w.bundle, true }

func outcomeRecords(t *testing.T, out *bytes.Buffer) []placementOutcome {
	t.Helper()
	var records []placementOutcome
	dec := json.NewDecoder(out)
	for dec.More() {
		var r placementOutcome
		if err := dec.Decode(&r); err != nil {
			t.Fatal(err)
		}
		records = append(records, r)
	}
	return records
}

func recordingSession(t *testing.T, out *bytes.Buffer, bundle string) (*actionSession, *ffBackend) {
	state := ffWin("secret window title", Rect{100, 100, 300, 200})
	b := newFFBackend(state)
	s := ffSession(b, false, SubsequentResize)
	s.open = func() (historyWindow, error) {
		if b.openErr == nil {
			b.queue("secret window title")
		}
		h, err := b.open()
		if err != nil {
			return nil, err
		}
		return bundledWindow{h.(*ffHandle), bundle}, nil
	}
	s.reportPlacement = func(o *placementOutcome, err error) { writePlacementOutcome(out, o, err) }
	return s, b
}

func TestEverySourceProducesOneRecord(t *testing.T) {
	for _, tc := range []struct {
		source string
		run    func(*actionSession) error
	}{
		{"shortcut", func(s *actionSession) error { return s.Perform("left-half") }},
		{"menu", func(s *actionSession) error { return s.PerformMenu("left-half") }},
		{"url", func(s *actionSession) error { return s.PerformURL("left-half") }},
		{"title_bar", func(s *actionSession) error {
			w, _ := s.open()
			return s.performTitleBarAction(w, "left-half", false)
		}},
		{"drag_snap", func(s *actionSession) error {
			w, _ := s.open()
			return s.performWindow(w, "left-half", nil, "", coopSourceDragToSnap)
		}},
		{"new_window", func(s *actionSession) error {
			w, _ := s.open()
			return s.performWindow(w, "left-half", nil, "", coopSourceNewWindow)
		}},
	} {
		t.Run(tc.source, func(t *testing.T) {
			var out bytes.Buffer
			s, _ := recordingSession(t, &out, "com.example.app")
			if err := tc.run(s); err != nil {
				t.Fatal(err)
			}
			got := outcomeRecords(t, &out)
			if len(got) != 1 || got[0].Source != tc.source || got[0].Action != "left-half" || got[0].Status != "applied" ||
				got[0].AppBundleID != "com.example.app" || got[0].RequestedFrame == nil || got[0].Time == "" {
				t.Fatalf("records = %+v", got)
			}
			if strings.Contains(out.String(), "secret") {
				t.Fatalf("record leaks a window title: %s", &out)
			}
		})
	}
}

func TestNonWindowActionsRecordOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name, action, status, reason string
		arrange                      error
	}{
		{"multi-window applied", "tile-all", "applied", "", nil},
		{"multi-window no windows", "tile-all", "skipped", "no_eligible_windows", skipped(skipNoEligibleWindow, errors.New("tile-all found no eligible windows on the focused display"))},
		{"multi-window failed", "tile-all", "failed", "", errors.New("boom")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			s, _ := recordingSession(t, &out, "com.example.app")
			s.frontmostBundle = func() (string, bool) { return "com.front.app", true }
			s.activeAppArrangement = func(string, []string, float64, screenEdgeGaps) error { return tc.arrange }
			err := s.PerformMenu(tc.action)
			if (err != nil) != (tc.arrange != nil) {
				t.Fatalf("err = %v", err)
			}
			got := outcomeRecords(t, &out)
			if len(got) != 1 || got[0].Status != tc.status || got[0].Reason != tc.reason || got[0].Source != "menu" || got[0].AppBundleID != "com.front.app" {
				t.Fatalf("records = %+v", got)
			}
		})
	}
}

func TestTodoRecordsOutcome(t *testing.T) {
	var out bytes.Buffer
	s, _ := recordingSession(t, &out, "com.example.app")
	if err := s.reflowTodo(true); !errors.Is(err, errTodoApplicationUnset) {
		t.Fatalf("err = %v", err)
	}
	got := outcomeRecords(t, &out)
	if len(got) != 1 || got[0].Action != "reflow-todo" || got[0].Status != "failed" || got[0].AppBundleID != "com.example.app" {
		t.Fatalf("records = %+v", got)
	}
}

func TestSkipReasons(t *testing.T) {
	var out bytes.Buffer
	s, b := recordingSession(t, &out, "com.excluded.app")
	s.disabledApps = []string{"com.excluded.app"}
	err := s.Perform("left-half")
	if err == nil || !strings.Contains(err.Error(), "action skipped: disabledApps") || exitCodeFor(err) != exitSkipped {
		t.Fatalf("err = %v, exit %d", err, exitCodeFor(err))
	}
	b.openErr = skipped(skipNoFocusedWindow, errors.New("no focused window"))
	s.disabledApps = nil
	s.Perform("left-half")
	b.openErr = &classifiedDiagnosticError{diagnosticAccessibility, errors.New("denied")}
	s.Perform("left-half")
	got := outcomeRecords(t, &out)
	want := []string{"disabled_app", "no_focused_window", "not_authorized"}
	if len(got) != 3 {
		t.Fatalf("records = %+v", got)
	}
	for i, r := range got {
		if r.Status != "skipped" || r.Reason != want[i] || r.Code == "" {
			t.Fatalf("record %d = %+v", i, r)
		}
	}
	if got[0].AppBundleID != "com.excluded.app" {
		t.Fatalf("skipped record lost the bundle: %+v", got[0])
	}
}

func TestExitCodes(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want int
	}{
		{errors.New("x"), exitFailed},
		{skipped(skipDisabledApp, errors.New("x")), exitSkipped},
		{skipped(skipNoEligibleWindow, errors.New("x")), exitSkipped},
		{&classifiedDiagnosticError{diagnosticAccessibility, errors.New("x")}, exitNotAuthorized},
		{fmt.Errorf("w: %w", &constrainedPlacementError{msg: "x"}), exitConstrained},
	} {
		if got := exitCodeFor(tc.err); got != tc.want {
			t.Errorf("exitCodeFor(%v) = %d, want %d", tc.err, got, tc.want)
		}
	}
}

func TestOutcomeRecordsTimingAndOrdering(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	outcomeClock = func() time.Time { return now }
	defer func() { outcomeClock = time.Now }()
	var out bytes.Buffer
	s, _ := recordingSession(t, &out, "a.b")
	s.reportPlacement = func(o *placementOutcome, err error) {
		now = now.Add(40 * time.Millisecond)
		writePlacementOutcome(&out, o, err)
	}
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	got := outcomeRecords(t, &out)
	if len(got) != 1 || got[0].DurationMS != 40 || got[0].Time != "2026-01-02T03:04:05.04Z" {
		t.Fatalf("records = %+v", got)
	}
}

func TestLoggingSinkDoesNotChangePlacement(t *testing.T) {
	run := func(report bool) (Rect, []historyState) {
		var out bytes.Buffer
		s, _ := recordingSession(t, &out, "a.b")
		if !report {
			s.reportPlacement = nil
		}
		for _, a := range []string{"left-half", "maximize"} {
			if err := s.Perform(a); err != nil {
				t.Fatal(err)
			}
		}
		st := ffSnapshot(s)
		return st[0].lastFrame, st
	}
	f1, s1 := run(true)
	f2, s2 := run(false)
	if f1 != f2 || len(s1) != len(s2) || s1[0].lastAction != s2[0].lastAction {
		t.Fatalf("placement differs: %+v vs %+v", s1, s2)
	}
}

func TestExportFilters(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	rec := func(ts time.Time, source, status string) string {
		return fmt.Sprintf(`{"type":"placement_outcome","action":"left-half","source":%q,"status":%q,"time":%q}`+"\n", source, status, ts.Format(time.RFC3339Nano))
	}
	data := []byte(rec(now.Add(-3*time.Hour), "menu", "applied") +
		rec(now.Add(-30*time.Minute), "shortcut", "skipped") +
		rec(now.Add(-time.Minute), "shortcut", "applied") +
		`{"code":"invalid_config","message":"m"}` + "\n")
	for _, tc := range []struct {
		args []string
		want int
	}{
		{nil, 4},
		{[]string{"--since", "1h"}, 2},
		{[]string{"--since=" + now.Add(-2*time.Minute).Format(time.RFC3339)}, 1},
		{[]string{"--source", "shortcut"}, 2},
		{[]string{"--outcome", "skipped"}, 1},
		{[]string{"--source", "shortcut", "--outcome", "applied", "--since", "1h"}, 1},
	} {
		f, err := parseExportFilter(tc.args, now)
		if err != nil {
			t.Fatal(err)
		}
		if got := bytes.Count(filterDiagnostics(data, f), []byte("\n")); got != tc.want {
			t.Errorf("%v kept %d lines, want %d", tc.args, got, tc.want)
		}
	}
	for _, bad := range []struct {
		args []string
		want string
	}{
		{[]string{"--since"}, "--since requires a value"},
		{[]string{"--source="}, "--source requires a value"},
		{[]string{"--since", "soon"}, `invalid --since "soon"`},
		{[]string{"--bogus", "x"}, `unknown diagnostics export option "--bogus"`},
		{[]string{"--bogus"}, `unknown diagnostics export option "--bogus"`},
		{[]string{"--bogus="}, `unknown diagnostics export option "--bogus"`},
		{[]string{"--source", "menu", "--bogus"}, `unknown diagnostics export option "--bogus"`},
	} {
		if _, err := parseExportFilter(bad.args, now); err == nil || !strings.Contains(err.Error(), bad.want) {
			t.Errorf("%v: err = %v, want %q", bad.args, err, bad.want)
		}
	}
	if _, _, _, err := parseCommand([]string{"diagnostics", "export", "--source", "menu"}); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := parseCommand([]string{"diagnostics", "export", "--nope"}); err == nil {
		t.Fatal("bad option accepted")
	}
}

func TestRecordCapEnv(t *testing.T) {
	t.Setenv("RECTANGLEGO_DIAGNOSTICS_LIMIT", "3")
	if diagnosticRecordCap() != 3 {
		t.Fatal("limit ignored")
	}
	t.Setenv("RECTANGLEGO_DIAGNOSTICS_LIMIT", "100000")
	if diagnosticRecordCap() != diagnosticRecordLimit {
		t.Fatal("limit may not exceed the built-in bound")
	}
	t.Setenv("RECTANGLEGO_DIAGNOSTICS_LIMIT", "x")
	if diagnosticRecordCap() != diagnosticRecordLimit {
		t.Fatal("invalid limit not ignored")
	}
}
