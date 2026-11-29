package main

import (
	"errors"
	"math"
	"slices"
)

// Stack badge (upstream issue #12, StackBadgeManager, StackBadgeGeometry and
// StackBadgeListPanel). When the pointer rests near the top-left corner of a
// stack of windows, a list of the stack's windows opens below the corner, and
// a click or Return on a row raises that window.
//
// Every position here is in the flipped space of rg_displays and the window
// list: the origin is the top-left of the primary display and y grows down.
// Upstream works in AppKit space, so where a formula is written in AppKit terms
// the flipped form is noted beside it.
//
// The manager is driven by Tick from the listener loop, about every 100 ms, in
// place of upstream's timer. Its natives are an interface, so tests drive it
// with fakes.

const (
	// stackBadgeDwell is how long the pointer must rest, in seconds, before the
	// corner is checked. Upstream dwellInterval.
	stackBadgeDwell = 0.15
	// stackBadgeMoveTolerance is how far, in points, the pointer may drift on
	// either axis and still count as resting. Upstream moveTolerance.
	stackBadgeMoveTolerance = 2.0
)

// stackBadgeManager is the badge's state machine. It holds the list while it is
// shown and the dwell state of the pointer.
type stackBadgeManager struct {
	native   stackBadgeNative
	settings stackBadgeSettings

	last       Point
	lastMove   float64
	dwellFired bool

	shown       bool
	list        Rect
	rows        []stackBadgeRow
	selected    int
	visible     []Rect
	awaitingKey bool
}

func newStackBadgeManager(native stackBadgeNative) *stackBadgeManager {
	return &stackBadgeManager{native: native}
}

// Tick advances the badge by one poll. now is in seconds on a monotonic clock,
// and cursor is the pointer location. It handles queued list events, dismisses
// the list when the pointer leaves it or the stack's windows leave the screen,
// and opens the list when the pointer has rested at a stack's corner for the
// dwell. It mirrors StackBadgeManager.tick.
func (m *stackBadgeManager) Tick(now float64, cursor Point) error {
	eventErr := m.drainEvents()
	if m.shown && !m.stillOnScreen() {
		m.dismiss()
		return eventErr
	}
	if m.trackPointer(now, cursor) {
		m.pointerMoved(cursor)
		return eventErr
	}
	if err := m.pointerRested(now, cursor); err != nil {
		return errors.Join(eventErr, err)
	}
	return eventErr
}

// trackPointer reports whether the pointer moved past the tolerance since it last
// came to rest, and if so restarts the dwell from cursor.
func (m *stackBadgeManager) trackPointer(now float64, cursor Point) bool {
	dx := cursor.X - m.last.X
	dy := cursor.Y - m.last.Y
	if math.Abs(dx) <= stackBadgeMoveTolerance && math.Abs(dy) <= stackBadgeMoveTolerance {
		return false
	}
	m.last = cursor
	m.lastMove = now
	m.dwellFired = false
	return true
}

// pointerMoved dismisses a shown list the pointer has left, and otherwise looks
// after its keyboard.
func (m *stackBadgeManager) pointerMoved(cursor Point) {
	if len(m.visible) == 0 {
		return
	}
	if !stackBadgeInsideVisible(m.visible, cursor) {
		m.dismiss()
		return
	}
	m.takeKeyIfCursorIsOnIt(cursor)
	m.reclaimKeyIfNeeded()
}

// pointerRested looks after a shown list, and opens one once per rest, when the
// dwell has passed with no list up and the pointer is at a corner.
func (m *stackBadgeManager) pointerRested(now float64, cursor Point) error {
	// The list goes away if the system hid it, as a Space change can do.
	if m.shown && !m.native.Visible() {
		m.dismiss()
		return nil
	}
	m.takeKeyIfCursorIsOnIt(cursor)
	m.reclaimKeyIfNeeded()
	if m.dwellFired || now-m.lastMove < stackBadgeDwell {
		return nil
	}
	m.dwellFired = true
	if len(m.visible) > 0 {
		return nil
	}
	screen, ok, err := m.screenAt(cursor)
	if err != nil || !ok {
		return err
	}
	corner, ok := stackBadgeCorner(cursor, stackBadgeCornerPoints(screen), stackBadgeHoverZone+m.settings.gap)
	if !ok {
		return nil
	}
	return m.query(corner, screen, cursor)
}

// Stop dismisses the list and forgets the dwell. It is what turning the badge off does.
func (m *stackBadgeManager) Stop() {
	m.dismiss()
	m.dwellFired = false
}

// screenAt returns the usable frame of the display that holds p.
func (m *stackBadgeManager) screenAt(p Point) (Rect, bool, error) {
	screens, err := m.native.Screens()
	if err != nil {
		return Rect{}, false, err
	}
	for _, screen := range screens {
		if stackBadgeContains(screen.Frame, p) {
			return screen.Visible, true, nil
		}
	}
	return Rect{}, false, nil
}

// stillOnScreen reports whether any listed window is still on screen. A window
// list that cannot be read counts as still there, so a failed read does not
// dismiss the list.
func (m *stackBadgeManager) stillOnScreen() bool {
	windows, err := m.native.Windows()
	if err != nil {
		return true
	}
	for _, row := range m.rows {
		if slices.ContainsFunc(windows, func(w stackCycleWindow) bool { return w.ID == row.ID }) {
			return true
		}
	}
	return false
}
