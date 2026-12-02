package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/amammay/gowindowmanager/internal/coop"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
		noErr(t, dec.Decode(&r))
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
			return s.performWindow(w, "left-half", nil, "", coop.SourceDragToSnap)
		}},
		{"new_window", func(s *actionSession) error {
			w, _ := s.open()
			return s.performWindow(w, "left-half", nil, "", coop.SourceNewWindow)
		}},
	} {
		t.Run(tc.source, func(t *testing.T) {
			var out bytes.Buffer
			s, _ := recordingSession(t, &out, "com.example.app")
			noErr(t, tc.run(s))
			got := outcomeRecords(t, &out)
			require.Falsef(t, len(got) != 1 || got[0].Source != tc.source || got[0].Action != "left-half" || got[0].Status != "applied" ||
				got[0].AppBundleID != "com.example.app" || got[0].RequestedFrame == nil || got[0].Time == "", "records = %+v", got)
			require.NotContainsf(t, out.String(), "secret", "record leaks a window title: %s", &out)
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
			require.Equalf(t, tc.arrange != nil, err != nil, "err = %v", err)
			got := outcomeRecords(t, &out)
			require.Falsef(t, len(got) != 1 || got[0].Status != tc.status || got[0].Reason != tc.reason || got[0].Source != "menu" || got[0].AppBundleID != "com.front.app", "records = %+v", got)
		})
	}
}

func TestTodoRecordsOutcome(t *testing.T) {
	var out bytes.Buffer
	s, _ := recordingSession(t, &out, "com.example.app")
	{
		err := s.reflowTodo(true)
		require.ErrorIsf(t, err, errTodoApplicationUnset, "err = %v", err)
	}
	got := outcomeRecords(t, &out)
	require.Falsef(t, len(got) != 1 || got[0].Action != "reflow-todo" || got[0].Status != "failed" || got[0].AppBundleID != "com.example.app", "records = %+v", got)
}

func TestSkipReasons(t *testing.T) {
	var out bytes.Buffer
	s, b := recordingSession(t, &out, "com.excluded.app")
	s.disabledApps = []string{"com.excluded.app"}
	err := s.Perform("left-half")
	if err == nil || !strings.Contains(err.Error(), "action skipped: disabledApps") || exitCodeFor(err) != exitSkipped {
		require.FailNowf(t, "test failure", "err = %v, exit %d", err, exitCodeFor(err))
	}
	b.openErr = skipped(skipNoFocusedWindow, errors.New("no focused window"))
	s.disabledApps = nil
	s.Perform("left-half")
	b.openErr = &classifiedDiagnosticError{diagnosticAccessibility, errors.New("denied")}
	s.Perform("left-half")
	got := outcomeRecords(t, &out)
	want := []string{"disabled_app", "no_focused_window", "not_authorized"}
	require.Lenf(t, got, 3, "records = %+v", got)
	for i, r := range got {
		require.Falsef(t, r.Status != "skipped" || r.Reason != want[i] || r.Code == "", "record %d = %+v", i, r)
	}
	if got[0].AppBundleID != "com.excluded.app" {
		require.FailNowf(t, "test failure", "skipped record lost the bundle: %+v", got[0])
	}
}

func TestExitCodes(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want int
	}{
		{"plain error fails", errors.New("x"), exitFailed},
		{"skipped for a disabled app", skipped(skipDisabledApp, errors.New("x")), exitSkipped},
		{"skipped with no eligible window", skipped(skipNoEligibleWindow, errors.New("x")), exitSkipped},
		{"accessibility is not authorized", &classifiedDiagnosticError{diagnosticAccessibility, errors.New("x")}, exitNotAuthorized},
		{"wrapped constrained placement", fmt.Errorf("w: %w", &constrainedPlacementError{msg: "x"}), exitConstrained},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := exitCodeFor(tc.err)
			assert.Equalf(t, tc.want, got, "exitCodeFor(%v) = %d, want %d", tc.err, got, tc.want)
		})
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
	mustPerform(t, s, "left-half")
	got := outcomeRecords(t, &out)
	require.Falsef(t, len(got) != 1 || got[0].DurationMS != 40 || got[0].Time != "2026-01-02T03:04:05.04Z", "records = %+v", got)
}

func TestLoggingSinkDoesNotChangePlacement(t *testing.T) {
	run := func(report bool) (Rect, []historyState) {
		var out bytes.Buffer
		s, _ := recordingSession(t, &out, "a.b")
		if !report {
			s.reportPlacement = nil
		}
		mustPerform(t, s, "left-half", "maximize")
		st := ffSnapshot(s)
		return st[0].lastFrame, st
	}
	f1, s1 := run(true)
	f2, s2 := run(false)
	require.Falsef(t, f1 != f2 || len(s1) != len(s2) || s1[0].lastAction != s2[0].lastAction, "placement differs: %+v vs %+v", s1, s2)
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
		name string
		args []string
		want int
	}{
		{"no filters", nil, 4},
		{"since one hour", []string{"--since", "1h"}, 2},
		{"since a timestamp", []string{"--since=" + now.Add(-2*time.Minute).Format(time.RFC3339)}, 1},
		{"source", []string{"--source", "shortcut"}, 2},
		{"outcome", []string{"--outcome", "skipped"}, 1},
		{"source outcome and since together", []string{"--source", "shortcut", "--outcome", "applied", "--since", "1h"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, err := parseExportFilter(tc.args, now)
			require.NoError(t, err)
			{
				got := bytes.Count(filterDiagnostics(data, f), []byte("\n"))
				assert.Equalf(t, tc.want, got, "%v kept %d lines, want %d", tc.args, got, tc.want)
			}
		})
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
		t.Run(bad.want, func(t *testing.T) {
			_, err := parseExportFilter(bad.args, now)
			assert.Falsef(t, err == nil || !strings.Contains(err.Error(), bad.want), "%v: err = %v, want %q", bad.args, err, bad.want)
		})
	}
	{
		_, _, _, err := parseCommand([]string{"diagnostics", "export", "--source", "menu"})
		require.NoError(t, err)
	}
	{
		_, _, _, err := parseCommand([]string{"diagnostics", "export", "--nope"})
		require.Error(t, err, "bad option accepted")
	}
}

func TestRecordCapEnv(t *testing.T) {
	t.Setenv("GOWINDOWMANAGER_DIAGNOSTICS_LIMIT", "3")
	require.Equal(t, 3, diagnosticRecordCap(), "limit ignored")
	t.Setenv("GOWINDOWMANAGER_DIAGNOSTICS_LIMIT", "100000")
	require.Equal(t, diagnosticRecordLimit, diagnosticRecordCap(), "limit may not exceed the built-in bound")
	t.Setenv("GOWINDOWMANAGER_DIAGNOSTICS_LIMIT", "x")
	require.Equal(t, diagnosticRecordLimit, diagnosticRecordCap(), "invalid limit not ignored")
}
