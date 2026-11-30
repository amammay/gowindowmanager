package main

import "github.com/amammay/gowindowmanager/internal/stackbadge"

// stackBadgeNative is the window list, pointer, screens and list panel the badge
// uses. The darwin implementation is in native_stack_darwin.go.
type stackBadgeNative interface {
	// Cursor returns the pointer location in flipped coordinates.
	Cursor() (stackbadge.Point, bool)
	// Windows lists the on-screen normal windows, front to back.
	Windows() ([]stackCycleWindow, error)
	// Screens returns the displays, with Visible as the usable frame.
	Screens() ([]Display, error)
	// Title returns the Accessibility title of a window and the name of its
	// application, either of which may be empty.
	Title(w stackCycleWindow) (title, owner string)
	// Show shows the list with the rows and selected row in frame.
	Show(rows []stackbadge.Row, selected int, frame stackbadge.Rect) error
	// Select highlights row index.
	Select(index int)
	// Hide orders the list out.
	Hide()
	// Visible reports whether the list is on screen.
	Visible() bool
	// IsKey reports whether the list has the keyboard.
	IsKey() bool
	// MakeKey gives the list the keyboard without activating the application.
	MakeKey()
	// Take pops the oldest queued list event.
	Take() (stackbadge.Event, bool)
	// Focus raises the window and activates its application.
	Focus(pid int, id stackWindowID) error
}
