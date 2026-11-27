package main

import (
	"testing"
	"time"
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
	if lost != 0 {
		t.Fatal("sampled before the interval elapsed")
	}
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
	m := &accessibilityMonitor{trusted: func() bool { return false }, now: time.Now, logf: func(string, ...any) { t.Fatal("logged") }, onLost: func() { t.Fatal("lost") }}
	m.Poll()
}

// The running listener samples trust once per accessibilityMonitorInterval, which
// is also the default for a monitor without an interval.
func TestAccessibilityMonitorDefaultsToTheRunningInterval(t *testing.T) {
	if accessibilityMonitorInterval != time.Second {
		t.Fatalf("accessibilityMonitorInterval = %v; want 1s", accessibilityMonitorInterval)
	}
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
	if samples != 10 {
		t.Fatalf("trust sampled %d times in 10 s; want 10", samples)
	}
}
