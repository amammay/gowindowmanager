// Package stackbadge is the pure part of the stack badge: the policy constants,
// the corner and list geometry, the rows of the list and their order, the
// navigation keys and selection, and the layout of the list for a stack. Frames
// are geometry.Rect in the flipped space of the window list, where the origin is
// the top-left of the primary display and y grows down.
//
// Nothing here touches a window, a display or the keyboard. The caller reads the
// window list and the pointer, passes them in as plain values, and applies what
// the package returns. The choice of which windows form a stack stays in the
// main package, because it shares the cascade clustering with the stack cycle.
package stackbadge

import "github.com/amammay/gowindowmanager/internal/geometry"

// Rect is the rectangle type the badge computes with.
type Rect = geometry.Rect

// Point is the point type the badge computes with.
type Point = geometry.Point

// Dwell is how long the pointer must rest, in seconds, before the corner is
// checked. Upstream dwellInterval.
const Dwell = 0.15

// MoveTolerance is how far, in points, the pointer may drift on either axis and
// still count as resting. Upstream moveTolerance.
const MoveTolerance = 2.0

// HoverZone is the square, in points, right of and below a corner that opens the
// list, before the gap is added. Upstream hoverZone.
const HoverZone = 48.0

// TitleBarClearance is how far below the stack's top edge the list starts, clear
// of the title bar. Upstream titleBarClearance.
const TitleBarClearance = 50.0

// ListInset is how far right of the stack's left edge the list starts.
const ListInset = 12.0

// ListWidth is the width of the list panel. Upstream uses 260.
const ListWidth = 260.0

// RowHeight and ListPadding size the rows and the padding around them. Upstream
// rowHeight and listPadding.
const (
	RowHeight   = 22.0
	ListPadding = 4.0
)

// CornerSlack is how far, in points, the pointer may sit above or left of a
// corner and still be in its zone. Upstream uses 4 there.
const CornerSlack = 4.0

// UIInset grows the visible UI frames when the pointer is tested against them.
// Upstream insetBy(dx: -8, dy: -8).
const UIInset = 8.0

// WindowID is a CGWindowID: the system's identifier for one window.
type WindowID uint32

// Window is one entry of the window list a stack is found in: its identifier, its
// process and its frame. The list is front to back.
type Window struct {
	ID    WindowID
	PID   int
	Frame Rect
}

// Row is one listed window: its identifier and process, which focusing needs, and
// the title the row shows.
type Row struct {
	ID    WindowID
	PID   int
	Title string
}

// EventKind is the kind of an input from the list panel.
type EventKind int

const (
	// EventKey is a key press while the panel is key.
	EventKey EventKind = 1
	// EventClick is a click on a row.
	EventClick EventKind = 2
)

// Event is one queued input from the list panel. Index is the clicked row, and
// KeyCode and Modifiers describe a key press.
type Event struct {
	Kind      EventKind
	Index     int
	KeyCode   int
	Modifiers uint64
}

// Key is a navigation key of the list. Other keys dismiss it.
type Key int

const (
	KeyUp Key = iota + 1
	KeyDown
	KeyCommit
	KeyEscape
)
