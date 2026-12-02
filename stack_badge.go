package main

import (
	"errors"
	"math"
	"slices"

	"github.com/amammay/gowindowmanager/internal/stackbadge"
)

// Stack badge (upstream issue #12, StackBadgeManager, StackBadgeGeometry and
// StackBadgeListPanel). When the pointer rests near the top-left corner of a
// stack of windows, a list of the stack's windows opens below the corner, and
// a click or Return on a row raises that window.
//
// Every position here is in the flipped space of rg_displays and the window
// list: the origin is the top-left of the primary display and y grows down.
// Upstream works in AppKit space, so where a formula is written in AppKit terms
// the flipped form is noted beside it. The geometry, the list model and the
// layout are in internal/stackbadge; this file is the state machine that drives
// them from the natives.
//
// The manager is driven by Tick from the listener loop, about every 100 ms while
// the badge is on (its NextDeadline), in place of upstream's timer. Its natives are
// an interface, so tests drive it with fakes.

// stackBadgeManager is the badge's state machine. It holds the list while it is
// shown and the dwell state of the pointer.
type stackBadgeManager struct {
	native   stackBadgeNative
	settings stackBadgeSettings

	last       stackbadge.Point
	lastMove   float64
	dwellFired bool

	shown       bool
	list        stackbadge.Rect
	rows        []stackbadge.Row
	selected    int
	visible     []stackbadge.Rect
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
func (m *stackBadgeManager) Tick(now float64, cursor stackbadge.Point) error {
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
func (m *stackBadgeManager) trackPointer(now float64, cursor stackbadge.Point) bool {
	dx := cursor.X - m.last.X
	dy := cursor.Y - m.last.Y
	if math.Abs(dx) <= stackbadge.MoveTolerance && math.Abs(dy) <= stackbadge.MoveTolerance {
		return false
	}
	m.last = cursor
	m.lastMove = now
	m.dwellFired = false
	return true
}

// pointerMoved dismisses a shown list the pointer has left, and otherwise looks
// after its keyboard.
func (m *stackBadgeManager) pointerMoved(cursor stackbadge.Point) {
	if len(m.visible) == 0 {
		return
	}
	if !stackbadge.InsideVisible(m.visible, cursor) {
		m.dismiss()
		return
	}
	m.takeKeyIfCursorIsOnIt(cursor)
	m.reclaimKeyIfNeeded()
}

// pointerRested looks after a shown list, and opens one once per rest, when the
// dwell has passed with no list up and the pointer is at a corner.
func (m *stackBadgeManager) pointerRested(now float64, cursor stackbadge.Point) error {
	// The list goes away if the system hid it, as a Space change can do.
	if m.shown && !m.native.Visible() {
		m.dismiss()
		return nil
	}
	m.takeKeyIfCursorIsOnIt(cursor)
	m.reclaimKeyIfNeeded()
	if m.dwellFired || now-m.lastMove < stackbadge.Dwell {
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
	corner, ok := stackbadge.Corner(cursor, stackbadge.CornerPoints(screen), stackbadge.HoverZone+m.settings.gap)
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
func (m *stackBadgeManager) screenAt(p stackbadge.Point) (stackbadge.Rect, bool, error) {
	screens, err := m.native.Screens()
	if err != nil {
		return stackbadge.Rect{}, false, err
	}
	for _, screen := range screens {
		if stackbadge.Contains(stackbadge.Rect(screen.Frame), p) {
			return stackbadge.Rect(screen.Visible), true, nil
		}
	}
	return stackbadge.Rect{}, false, nil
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
		if slices.ContainsFunc(windows, func(w stackCycleWindow) bool { return w.ID == stackWindowID(row.ID) }) {
			return true
		}
	}
	return false
}
