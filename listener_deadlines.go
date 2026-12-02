package main

import "time"

// The listener loop sleeps up to listenerIdleWait between passes. Native sources
// wake it as soon as they queue something, so only work that is due at a time needs
// a deadline. Each NextDeadline below reports how long until its controller's Poll
// has timed work to do, and false when it has none, so an idle listener with its
// features off wakes about once a second.

// untilDeadline is the wait from now until at, never negative.
func untilDeadline(now, at time.Time) time.Duration {
	if d := at.Sub(now); d > 0 {
		return d
	}
	return 0
}

// NextDeadline is the next fallback read of the frontmost application.
func (t *frontAppTracker) NextDeadline() (time.Duration, bool) {
	if t == nil {
		return 0, false
	}
	return untilDeadline(t.clock(), t.nextRead), true
}

// NextDeadline is the next trust sample.
func (m *accessibilityMonitor) NextDeadline() (time.Duration, bool) {
	if m == nil {
		return 0, false
	}
	if !m.known {
		return 0, true
	}
	return untilDeadline(m.now(), m.next), true
}

// NextDeadline is a pending Enhanced UI write, or the next read while the frontmost
// application is still being read after an activation. It has none in a mode that
// never disables Enhanced UI on activation.
func (c *enhancedUIActivation) NextDeadline() (time.Duration, bool) {
	if c == nil {
		return 0, false
	}
	if m := c.mode(); m != enhancedUIFrontmostDisable && m != enhancedUIAutomatic {
		return 0, false
	}
	now := c.now()
	var wait time.Duration
	found := false
	if c.pending != nil {
		wait, found = untilDeadline(now, c.pending.due), true
	}
	// Without the activation count every pass reads, and with it the reads continue
	// until readUntil, at the loop's polling pace.
	if c.activations == nil || !c.primed || now.Before(c.readUntil) {
		if !found || hotkeyPollInterval < wait {
			wait = hotkeyPollInterval
		}
		found = true
	}
	return wait, found
}

// NextDeadline is the next layout sample, or the settle of a pending change, while
// Todo mode could reflow.
func (r *todoDisplayReflow) NextDeadline() (time.Duration, bool) {
	if r == nil || !r.todoActive() {
		return 0, false
	}
	now := r.now()
	if r.sampledAt.IsZero() {
		return 0, true
	}
	wait := untilDeadline(now, r.sampledAt.Add(r.sampleInterval))
	if r.changing {
		wait = min(wait, untilDeadline(now, r.lastChange.Add(r.settleDelay)))
	}
	return wait, true
}

// NextDeadline keeps the badge's hover tick at the polling pace while the badge is
// on, since it follows the pointer, which no source reports.
func (c *stackBadgeController) NextDeadline() (time.Duration, bool) {
	if c == nil || !c.enabled {
		return 0, false
	}
	return hotkeyPollInterval, true
}

// NextDeadline keeps the new-window action at the polling pace while it runs: queued
// windows wait for a minimum age, and observers and rescans retry on their own timers.
func (c *newWindowController) NextDeadline() (time.Duration, bool) {
	if c == nil || !c.started {
		return 0, false
	}
	return hotkeyPollInterval, true
}

// NextDeadline is the size restore a mouse-up recorded, which Poll runs on a later
// pass than the release, as it did when every pass was a poll interval apart.
func (c *snapDragController) NextDeadline() (time.Duration, bool) {
	if c == nil || !c.started || c.machine == nil || c.machine.releasedRestore == nil {
		return 0, false
	}
	return hotkeyPollInterval, true
}

// NextDeadline checks for the release of a held button while the tap stays installed
// only for it, after its shortcuts were removed.
func (c *mouseButtonController) NextDeadline() (time.Duration, bool) {
	if c == nil || !c.started || len(c.shortcuts) > 0 {
		return 0, false
	}
	return hotkeyPollInterval, true
}
