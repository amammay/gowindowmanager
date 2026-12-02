package main

import "time"

// accessibilityMonitorInterval is the spacing of the running listener's trust
// samples when no change notification is available. Upstream polls
// AXIsProcessTrusted every 300 ms only while it waits for access at launch
// (accessibilityPollInterval here) and not at all once it runs, so the running check
// is spaced out to keep an idle listener cheap. A revocation is still reported
// within about a second.
const accessibilityMonitorInterval = time.Second

// accessibilitySafetyInterval is the spacing of the samples while the system's
// Accessibility change notification is observed: the notification starts the
// samples, and this rare one only recovers a missed notification.
const accessibilitySafetyInterval = time.Minute

// accessibilityChangeReads is how long after a change notification trust is sampled
// every accessibilityPollInterval, since AXIsProcessTrusted can trail it.
const accessibilityChangeReads = 3 * time.Second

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
	// changes, when set, counts the system's Accessibility change notifications. A
	// new count samples trust at once and then every accessibilityPollInterval for
	// accessibilityChangeReads.
	changes func() uint64

	seen       uint64
	readsUntil time.Time

	known bool // the last observed state is valid
	last  bool
	next  time.Time
}

const accessibilityLostLine = "Accessibility access was revoked; window actions are paused until it is granted again in System Settings > Privacy & Security > Accessibility"
const accessibilityRegainedLine = "Accessibility access was granted again; window actions resumed"

// Poll samples trust at most once per interval, and promptly after a change
// notification.
func (m *accessibilityMonitor) Poll() {
	now := m.now()
	if m.changes != nil {
		if count := m.changes(); count != m.seen {
			m.seen = count
			m.readsUntil = now.Add(accessibilityChangeReads)
			m.next = now
		}
	}
	if m.known && now.Before(m.next) {
		return
	}
	interval := m.interval
	if interval <= 0 {
		interval = accessibilityMonitorInterval
	}
	if now.Before(m.readsUntil) {
		interval = min(interval, accessibilityPollInterval)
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
