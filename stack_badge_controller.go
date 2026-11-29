package main

import "time"

// stackBadgeToggleMarker labels the toggleStackBadge binding in a registration
// set. It is internal: LookupAction rejects it, as the Todo markers are.
const stackBadgeToggleMarker = "internal:stack-badge-toggle"

// stackBadgeSettings are the settings the badge reads: the gap, which widens the
// hover zone and the candidate box, and the cascade settings, which size the
// stack.
type stackBadgeSettings struct {
	gap          float64
	offsetSize   float64
	maxCascade   int
	sameSizeOnly bool
}

func stackBadgeSettingsFrom(config listenerConfig) stackBadgeSettings {
	return stackBadgeSettings{
		gap:          config.GapSize,
		offsetSize:   config.CyclingOverlapOffsetSize,
		maxCascade:   config.CyclingOverlapMaxCascade,
		sameSizeOnly: config.StackSameSizeOnly,
	}
}

// stackBadgeController owns the badge's session state and the poll. The enabled
// state starts from the stackBadge setting and is flipped by the toggle shortcut
// for the running listener only. A reload keeps the flipped state unless the
// file's own stackBadge changed since the previous load, as the Todo mode does.
type stackBadgeController struct {
	manager   *stackBadgeManager
	enabled   bool
	fileValue bool
	clock     func() float64
}

// newStackBadgeController returns a controller for config. The clock reads
// seconds on a monotonic clock; nil uses the process clock.
func newStackBadgeController(native stackBadgeNative, config listenerConfig, clock func() float64) *stackBadgeController {
	if clock == nil {
		start := time.Now()
		clock = func() float64 { return time.Since(start).Seconds() }
	}
	manager := newStackBadgeManager(native)
	manager.settings = stackBadgeSettingsFrom(config)
	return &stackBadgeController{manager: manager, enabled: config.StackBadge, fileValue: config.StackBadge, clock: clock}
}

// Poll runs one badge tick. It reads nothing and calls no native while the badge
// is off, so an off badge costs nothing in the loop.
func (c *stackBadgeController) Poll() error {
	if c == nil || !c.enabled {
		return nil
	}
	cursor, ok := c.manager.native.Cursor()
	if !ok {
		return nil
	}
	return c.manager.Tick(c.clock(), cursor)
}

// Toggle flips the badge for this session. Turning it off dismisses the list.
// It mirrors toggling Defaults.stackBadge, without writing the settings file.
func (c *stackBadgeController) Toggle() error {
	if c == nil {
		return nil
	}
	c.enabled = !c.enabled
	if !c.enabled {
		c.manager.Stop()
	}
	return nil
}

// Sync applies a reloaded config.
func (c *stackBadgeController) Sync(config listenerConfig) {
	if c == nil {
		return
	}
	c.enabled = reloadedStackBadge(c.enabled, c.fileValue, config.StackBadge)
	c.fileValue = config.StackBadge
	c.manager.settings = stackBadgeSettingsFrom(config)
	if !c.enabled {
		c.manager.Stop()
	}
}

// reloadedStackBadge is the effective stackBadge after a reload: the session's
// value, unless the file's value changed since the last load, in which case the
// file's value wins. It follows reloadedTodoMode.
func reloadedStackBadge(effective, fileAtLastLoad, fileNow bool) bool {
	if fileNow != fileAtLastLoad {
		return fileNow
	}
	return effective
}
