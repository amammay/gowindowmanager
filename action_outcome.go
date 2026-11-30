package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/amammay/gowindowmanager/internal/coop"
	"os"
	"strconv"
	"strings"
	"time"
)

// outcomeClock is the time source for outcome timestamps and durations.
var outcomeClock = time.Now

// Skip reasons. A skipped action is one the program declined to run, so no
// window changed. Reasons are stable identifiers in outcome records.
type skipReason string

const (
	skipDisabledApp      skipReason = "disabled_app"
	skipNoFocusedWindow  skipReason = "no_focused_window"
	skipNotAuthorized    skipReason = "not_authorized"
	skipNoEligibleWindow skipReason = "no_eligible_windows"
	// reasonFixedSize annotates a constrained outcome for a window that cannot
	// be resized, which keeps its size and is only aligned in the target zone.
	reasonFixedSize = "fixed_size"
)

const diagnosticSkipped diagnosticCode = "action_skipped"

// skippedActionError marks an error as a skip with a stable reason. Error()
// is the wrapped message, so human-readable output does not change.
type skippedActionError struct {
	reason skipReason
	err    error
}

func (e *skippedActionError) Error() string { return e.err.Error() }
func (e *skippedActionError) Unwrap() error { return e.err }

func skipped(reason skipReason, err error) error { return &skippedActionError{reason, err} }

// Process exit codes of a one-shot command. Documented in the README.
const (
	exitFailed        = 2
	exitSkipped       = 3
	exitNotAuthorized = 4
	exitConstrained   = 5
)

func exitCodeFor(err error) int {
	var skip *skippedActionError
	var constrained *constrainedPlacementError
	var categorized *classifiedDiagnosticError
	switch {
	case errors.As(err, &constrained):
		return exitConstrained
	case errors.As(err, &skip):
		if skip.reason == skipNotAuthorized {
			return exitNotAuthorized
		}
		return exitSkipped
	case errors.As(err, &categorized) && categorized.code == diagnosticAccessibility:
		return exitNotAuthorized
	}
	return exitFailed
}

func describeSkip(reason skipReason) string {
	switch reason {
	case skipDisabledApp:
		return "The action was skipped because the application is disabled in settings."
	case skipNoFocusedWindow:
		return "The action was skipped because there is no focused window."
	case skipNotAuthorized:
		return "Grant Accessibility access in macOS Privacy & Security and retry."
	case skipNoEligibleWindow:
		return "The action was skipped because there are no eligible windows."
	}
	return "The action was skipped."
}

// newPlacementOutcome starts a record for an action from source. The start
// time anchors the duration written with the record.
func newPlacementOutcome(source string) *placementOutcome {
	return &placementOutcome{Source: source, started: outcomeClock()}
}

func (o *placementOutcome) setSource(source string) {
	if o != nil {
		o.Source = source
	}
}

// setApp records the bundle identifier of w's application. Window titles are
// never recorded.
func (o *placementOutcome) setApp(w any) {
	if o == nil {
		return
	}
	if identified, ok := w.(bundleIdentifierWindow); ok {
		if id, ok := identified.AppBundleID(); ok {
			o.AppBundleID = id
		}
	}
}

func (o *placementOutcome) finish() {
	now := outcomeClock()
	o.Time = now.UTC().Format(time.RFC3339Nano)
	if !o.started.IsZero() {
		o.DurationMS = now.Sub(o.started).Milliseconds()
	}
}

// recordNonWindowAction runs fn, an action that does not place one window
// (multi-window, stack cycle, Todo), and reports one outcome for it when the
// session reports placements. A failure is marked reported, so the listener
// does not print it twice.
func (s *actionSession) recordNonWindowAction(action string, source coop.Source, w any, fn func() error) error {
	if s.reportPlacement == nil {
		return fn()
	}
	outcome := listenerPlacementOutcome(action, source)
	outcome.setApp(w)
	if outcome.AppBundleID == "" && s.frontmostBundle != nil {
		if id, ok := s.frontmostBundle(); ok {
			outcome.AppBundleID = id
		}
	}
	err := fn()
	s.reportPlacement(outcome, err)
	if err != nil {
		return &reportedPlacementError{err}
	}
	return nil
}

// outcomeSummary is the one-line listener log for an outcome that did not
// apply cleanly. It carries no window titles.
func outcomeSummary(o *placementOutcome) string {
	line := fmt.Sprintf("%s %s", o.Action, o.Status)
	if o.Source != "" {
		line += " from " + o.Source
	}
	if o.Reason != "" {
		line += " (" + o.Reason + ")"
	}
	if o.Message != "" {
		line += ": " + o.Message
	}
	return line
}

// Diagnostic export filters.
type exportFilter struct {
	since   time.Time
	source  string
	outcome string
}

func (f exportFilter) active() bool { return !f.since.IsZero() || f.source != "" || f.outcome != "" }

func parseSince(value string, now time.Time) (time.Time, error) {
	if d, err := time.ParseDuration(value); err == nil && d >= 0 {
		return now.Add(-d), nil
	}
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		// The zero time means no --since, which would export every line unfiltered.
		if t.IsZero() {
			t = t.Add(time.Nanosecond)
		}
		return t, nil
	}
	return time.Time{}, fmt.Errorf("invalid --since %q: use a duration such as 1h or an RFC 3339 time", value)
}

func parseExportFilter(args []string, now time.Time) (exportFilter, error) {
	var f exportFilter
	for i := 0; i < len(args); i++ {
		name, value, ok := strings.Cut(args[i], "=")
		switch name {
		case "--since", "--source", "--outcome":
		default:
			return f, fmt.Errorf("unknown diagnostics export option %q", name)
		}
		if !ok {
			if i+1 >= len(args) {
				return f, fmt.Errorf("%s requires a value", name)
			}
			i++
			value = args[i]
		}
		if value == "" {
			return f, fmt.Errorf("%s requires a value", name)
		}
		switch name {
		case "--since":
			t, err := parseSince(value, now)
			if err != nil {
				return f, err
			}
			f.since = t
		case "--source":
			f.source = value
		case "--outcome":
			f.outcome = value
		}
	}
	return f, nil
}

// filterDiagnostics keeps the records of data that match f. Lines that are not
// outcome records (no time or status) never match an active filter.
func filterDiagnostics(data []byte, f exportFilter) []byte {
	if !f.active() {
		return data
	}
	var out bytes.Buffer
	for _, line := range bytes.SplitAfter(data, []byte{'\n'}) {
		var rec struct {
			Time   string `json:"time"`
			Source string `json:"source"`
			Status string `json:"status"`
		}
		if json.Unmarshal(line, &rec) != nil || rec.Status == "" {
			continue
		}
		if f.source != "" && rec.Source != f.source || f.outcome != "" && rec.Status != f.outcome {
			continue
		}
		if !f.since.IsZero() {
			t, err := time.Parse(time.RFC3339Nano, rec.Time)
			if err != nil || t.Before(f.since) {
				continue
			}
		}
		out.Write(line)
	}
	return out.Bytes()
}

// diagnosticRecordCap returns the retained record limit: the
// GOWINDOWMANAGER_DIAGNOSTICS_LIMIT value when it is a smaller positive number.
func diagnosticRecordCap() int {
	if n, err := strconv.Atoi(os.Getenv("GOWINDOWMANAGER_DIAGNOSTICS_LIMIT")); err == nil && n > 0 && n < diagnosticRecordLimit {
		return n
	}
	return diagnosticRecordLimit
}
