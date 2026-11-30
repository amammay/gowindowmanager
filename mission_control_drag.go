package main

import "github.com/amammay/gowindowmanager/internal/snapdrag"

// This file holds the settings and the Go mirror of the Mission Control drag filter
// (upstream issue #9). Upstream SnappingManager.filter(event:) runs on an active
// event tap, and only when missionControlDragging is off. The filter itself runs in
// native_snap_darwin.m (rgMCDragStep), on the tap the drag controller starts. The mirror
// here runs the same rule, for the tests and for the parity check against the C
// copy in mission_control_drag_native_darwin_test.go.

// snapMissionControl is the filter configuration a drag tap starts with. Filter is
// true when missionControlDragging is off, which makes the tap active and filters
// its drag events. The two numbers apply only then, so they are zero otherwise. A
// change to Filter restarts the tap, as upstream's reloadFromDefaults restarts the
// monitor when its kind changes; the two numbers alone are updated in place.
type snapMissionControl struct {
	Filter           bool
	AllowedOffscreen float64
	DisallowedMs     int
}

// snapMissionControlFor is the tap configuration for the settings.
func snapMissionControlFor(s SettingsSnapshot) snapMissionControl {
	if s.MissionControlDragging {
		return snapMissionControl{}
	}
	return snapMissionControl{
		Filter:           true,
		AllowedOffscreen: s.MissionControlDraggingAllowedOffscreenDistance,
		DisallowedMs:     s.MissionControlDraggingDisallowedDuration,
	}
}

// mcDragFilter is the Go mirror of rgMCDragStep. Its state is the previous drag's
// y, which the filter kept, and the expiry of the restriction in uptime
// milliseconds. A mouse-up clears the previous y.
type mcDragFilter struct {
	allowedOffscreen float64
	disallowedMs     uint64
	hasPrevY         bool
	prevY            float64
	expiresAtMs      uint64
}

// newMCDragFilter builds a filter with the upstream parameters. A negative duration
// is treated as zero, as the C copy does.
func newMCDragFilter(allowedOffscreen float64, disallowedMs int) *mcDragFilter {
	f := &mcDragFilter{}
	f.reset(allowedOffscreen, disallowedMs)
	return f
}

func (f *mcDragFilter) reset(allowedOffscreen float64, disallowedMs int) {
	*f = mcDragFilter{allowedOffscreen: allowedOffscreen, disallowedMs: uint64(max(disallowedMs, 0))}
}

// Step runs filter(event:) for one event. kind is snapdrag.KindUp or snapdrag.KindDragged;
// other kinds pass unchanged. y and deltaY are the event's location y and mouse
// delta, minY is the flipped minimum y of the main screen, and nowMs is the uptime.
// It returns the y the event keeps, and whether the event was moved to minY + 1.
func (f *mcDragFilter) Step(kind snapdrag.EventKind, y, deltaY, minY float64, nowMs uint64) (float64, bool) {
	switch kind {
	case snapdrag.KindUp:
		f.hasPrevY = false
		return y, false
	case snapdrag.KindDragged:
	default:
		return y, false
	}
	moved := false
	if y == minY && f.hasPrevY && f.prevY == minY {
		switch {
		case deltaY < -f.allowedOffscreen:
			y = minY + 1
			f.expiresAtMs = nowMs + f.disallowedMs
			moved = true
		case nowMs <= f.expiresAtMs:
			y = minY + 1
			moved = true
		}
	}
	f.hasPrevY = true
	f.prevY = y
	return y, moved
}
