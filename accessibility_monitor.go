package main

import "time"

// accessibilityMonitorInterval is the spacing of the running listener's trust
// samples. Upstream polls AXIsProcessTrusted every 300 ms only while it waits for
// access at launch (accessibilityPollInterval here) and not at all once it runs, so
// the running check is spaced out to keep an idle listener cheap. A revocation is
// still reported within about a second.
const accessibilityMonitorInterval = time.Second

// accessibilityMonitor watches Accessibility trust while the listener runs, as the
// onboarding wait does at startup (upstream polls AXIsProcessTrusted every 300 ms).
// Trust can be revoked or re-granted at any time in System Settings. The monitor
// reports each transition once: a loss logs the guidance and runs onLost, a recovery
// logs and runs onRegained. Actions that run while trust is missing already fail with
// the guidance text and change no window, so nothing else needs to pause.
type accessibilityMonitor struct {
	trusted    func() bool
	now        func() time.Time
	interval   time.Duration
	logf       func(format string, args ...any)
	onLost     func()
	onRegained func()

	known bool // the last observed state is valid
	last  bool
	next  time.Time
}

const accessibilityLostLine = "Accessibility access was revoked; window actions are paused until it is granted again in System Settings > Privacy & Security > Accessibility"
const accessibilityRegainedLine = "Accessibility access was granted again; window actions resumed"

// Poll samples trust at most once per interval.
func (m *accessibilityMonitor) Poll() {
	now := m.now()
	if m.known && now.Before(m.next) {
		return
	}
	interval := m.interval
	if interval <= 0 {
		interval = accessibilityMonitorInterval
	}
	m.next = now.Add(interval)
	trusted := m.trusted()
	if !m.known {
		m.known, m.last = true, trusted
		return
	}
	if trusted == m.last {
		return
	}
	m.last = trusted
	if trusted {
		m.logf("%s", accessibilityRegainedLine)
		if m.onRegained != nil {
			m.onRegained()
		}
		return
	}
	m.logf("%s", accessibilityLostLine)
	if m.onLost != nil {
		m.onLost()
	}
}
