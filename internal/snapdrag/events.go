// Package snapdrag is the pure part of drag-to-snap: the machine's event and
// configuration types, the restore and placement geometry, the fullscreen gate,
// the zone-space conversion and the policy checks. It makes no native calls and
// holds no window, history or session state. The state machine itself, its
// collaborator interfaces and the controller stay in package main, which
// converts at the boundary.
//
// Coordinates are flipped (top-left origin, y down) unless a function says it
// works in Cocoa space.
package snapdrag

import "github.com/amammay/gowindowmanager/internal/geometry"

// EventKind is the kind of input event the machine handles.
type EventKind int

const (
	KindDown EventKind = iota
	KindUp
	KindDragged
	KindKeyDown
)

// Event is the part of an NSEvent that the machine reads.
type Event struct {
	Kind        EventKind
	Location    geometry.Point // flipped; read only when HasLocation
	HasLocation bool
	Modifiers   uint64  // NSEvent modifier flags
	KeyCode     int     // keyDown only
	Timestamp   float64 // seconds, as NSEvent.timestamp
	// EventWindowID is the window the event targets, 0 when it names none.
	EventWindowID uint32
}

// LocationPtr returns the event's location, or nil when the event has none.
func (ev Event) LocationPtr() *geometry.Point {
	if !ev.HasLocation {
		return nil
	}
	p := ev.Location
	return &p
}

const (
	// EscapeKeyCode cancels a gesture in progress.
	EscapeKeyCode = 53
	// DeviceIndependentMask keeps the modifier bits that the snap modifiers compare.
	DeviceIndependentMask = uint64(0xffff0000)
	// WindowIDAttemptLimit caps the window-ID lookups of one gesture.
	WindowIDAttemptLimit = 20
	// WindowIDRetryInterval is the minimum seconds between two lookups.
	WindowIDRetryInterval = 0.1
	// SizeTolerance is the difference, in points, that still counts as the saved size.
	SizeTolerance = 1.0
)

// Config holds the settings the machine reads on every event.
type Config struct {
	// SnapModifiers is upstream's snapModifiers. Zero requires no modifiers.
	SnapModifiers               uint64
	UnsnapRestore               bool
	UnsnapRestoreFromSizeChange bool
	// ObtainWindowOnClick looks up the window at mouse-down, as upstream's
	// obtainWindowOnClick does. When it is false, the lookup happens on the
	// first drag, through the window-ID retry path.
	ObtainWindowOnClick bool
	// HapticFeedbackOnSnap plays the alignment haptic when a drag enters a new
	// snap zone.
	HapticFeedbackOnSnap bool
}

// Gesture is upstream's NativeSnapGesture. Generation is a counter where
// upstream uses a UUID.
type Gesture struct {
	Generation   uint64
	Held         bool
	Cancelled    bool
	ObservedDrag bool
}

// Begin starts a gesture.
func (g *Gesture) Begin() {
	g.Generation++
	g.Held, g.Cancelled, g.ObservedDrag = true, false, false
}

// Drag records that the held gesture moved.
func (g *Gesture) Drag() {
	if g.Held {
		g.ObservedDrag = true
	}
}

// Cancel marks the held gesture cancelled, so its release commits nothing.
func (g *Gesture) Cancel() {
	if g.Held {
		g.Cancelled = true
	}
}

// End releases the gesture.
func (g *Gesture) End() { g.Held = false }

// CoalesceEvents keeps every event except a dragged event that is followed
// directly by another dragged event. So each run of dragged events is reduced to
// its last event, which keeps that event's modifiers and timestamp.
func CoalesceEvents(events []Event) []Event {
	out := make([]Event, 0, len(events))
	for i, ev := range events {
		if ev.Kind == KindDragged && i+1 < len(events) && events[i+1].Kind == KindDragged {
			continue
		}
		out = append(out, ev)
	}
	return out
}

// HasDown reports whether a batch holds a mouse-down, the only event that the
// fullscreen gate decides on.
func HasDown(events []Event) bool {
	for _, ev := range events {
		if ev.Kind == KindDown {
			return true
		}
	}
	return false
}
