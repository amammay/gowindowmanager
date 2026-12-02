package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAccessibilityMonitorReportsTransitionsOnce(t *testing.T) {
	trusted := true
	clock := time.Unix(0, 0)
	var logs []string
	lost, regained := 0, 0
	m := &accessibilityMonitor{
		trusted:    func() bool { return trusted },
		now:        func() time.Time { return clock },
		interval:   300 * time.Millisecond,
		logf:       func(f string, a ...any) { logs = append(logs, f) },
		onLost:     func() { lost++ },
		onRegained: func() { regained++ },
	}
	step := func() { clock = clock.Add(300 * time.Millisecond); m.Poll() }
	m.Poll() // baseline, no report
	step()
	if lost+regained != 0 || len(logs) != 0 {
		t.Fatalf("steady trust reported: %v", logs)
	}
	trusted = false
	clock = clock.Add(100 * time.Millisecond)
	m.Poll() // inside the interval: not sampled
	require.Equal(t, 0, lost, "sampled before the interval elapsed")
	step()
	step()
	if lost != 1 || regained != 0 || len(logs) != 1 {
		t.Fatalf("loss reported %d times, logs %v", lost, logs)
	}
	trusted = true
	step()
	step()
	if lost != 1 || regained != 1 || len(logs) != 2 {
		t.Fatalf("recovery: lost %d regained %d logs %v", lost, regained, logs)
	}
}

func TestAccessibilityMonitorStartingUntrustedIsNotALoss(t *testing.T) {
	m := &accessibilityMonitor{trusted: func() bool { return false }, now: time.Now, logf: func(string, ...any) { require.FailNow(t, "logged") }, onLost: func() { require.FailNow(t, "lost") }}
	m.Poll()
}

// The running listener samples trust once per accessibilityMonitorInterval, which
// is also the default for a monitor without an interval.
func TestAccessibilityMonitorDefaultsToTheRunningInterval(t *testing.T) {
	require.Equalf(t, time.Second, time.Duration(accessibilityMonitorInterval), "accessibilityMonitorInterval = %v; want 1s", accessibilityMonitorInterval)
	clock := time.Unix(0, 0)
	samples := 0
	m := &accessibilityMonitor{
		trusted: func() bool { samples++; return true },
		now:     func() time.Time { return clock },
		logf:    func(string, ...any) {},
	}
	for range 100 { // ten seconds of 100 ms loop passes
		m.Poll()
		clock = clock.Add(100 * time.Millisecond)
	}
	require.Equalf(t, 10, samples, "trust sampled %d times in 10 s; want 10", samples)
}

// With the change notification observed, a notification samples trust at once and
// then every accessibilityPollInterval for accessibilityChangeReads, after which the
// samples fall back to the monitor's long interval.
func TestAccessibilityMonitorSamplesAfterAChangeNotification(t *testing.T) {
	clock := time.Unix(0, 0)
	trusted := true
	samples := 0
	var count uint64
	lost := 0
	m := &accessibilityMonitor{
		trusted:  func() bool { samples++; return trusted },
		now:      func() time.Time { return clock },
		interval: accessibilitySafetyInterval,
		logf:     func(string, ...any) {},
		onLost:   func() { lost++ },
		changes:  func() uint64 { return count },
	}
	m.Poll()
	require.Equal(t, 1, samples, "first pass samples")
	got, ok := m.NextDeadline()
	require.True(t, ok)
	require.Equal(t, accessibilitySafetyInterval, got, "idle: next sample is the safety sample")

	clock = clock.Add(10 * time.Second)
	m.Poll()
	require.Equal(t, 1, samples, "no notification, no sample before the safety interval")

	// The notification arrives before AXIsProcessTrusted changes.
	count++
	m.Poll()
	require.Equal(t, 2, samples, "a notification samples at once")
	require.Equal(t, 0, lost)
	got, _ = m.NextDeadline()
	require.Equal(t, accessibilityPollInterval, got, "samples follow the notification closely")

	trusted = false
	clock = clock.Add(accessibilityPollInterval)
	m.Poll()
	require.Equal(t, 3, samples)
	require.Equal(t, 1, lost, "the trailing change is reported")

	clock = clock.Add(accessibilityChangeReads)
	m.Poll()
	got, _ = m.NextDeadline()
	require.Equal(t, accessibilitySafetyInterval, got, "after the reads, back to the safety interval")
}
