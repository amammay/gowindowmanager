package main

import (
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"github.com/amammay/gowindowmanager/internal/snapdrag"
)

// This file and its siblings wire the drag-to-snap machine (snap_drag.go) to the
// listener. A native tap queues mouse and key events, and Poll feeds them to the
// machine in order. The machine reads and writes windows, history and zones through
// the adapters, and a release that lands in a zone is committed through
// performSnap, which runs the placement on the zone's display.
//
//   snap_drag_native.go      the native tap's interface
//   snap_drag_controller.go  the controller, its settings and the tap's lifetime
//   snap_drag_poll.go        event delivery and the gates that drop events
//   snap_drag_window.go      window handles, and the machine's native surface
//   snap_drag_history.go     the machine's view of the session history
//   snap_drag_zones.go       zone lookup in Cocoa coordinates
//   snap_drag_footprint.go   the preview overlay
//   snap_drag_commit.go      the placement of a release in a zone
//
// Window ownership. Every window handle the machine sees is retained by the
// native lookup. The controller keeps a list of the handles it has handed out
// (live). After each event, a handle that the machine no longer references is
// closed, so a gesture that ends without a commit leaves nothing open. A commit
// transfers the handle to performSnap, which closes it or keeps it in the
// session's history, and marks it not owned so that the controller never closes
// it again. The history adapter never shares a handle: when a dragged window
// needs a history entry it creates one from a second retained handle
// (Retain), which the session owns and closes on its own. A size restore that
// runs after mouse-up keeps its handle while the machine holds it in
// releasedRestore, so the handle is closed only once RunDeferred has run, or
// when the restore is cleared. Stop releases every handle the controller still
// holds.
//
// The preview overlay is shown through snapFootprintNative. Its target comes from
// snapPreviewRect, which uses the same display steps as the commit.
//
// The fullscreen gate is read at each mouse-down rather than on the window
// notifications upstream uses, so a fullscreen change between two presses is
// seen at the next press only. Upstream also stops listening at once when a
// window goes fullscreen during a drag, which this port applies from the next
// press.
//
// The preview's blur, fade, appearance and geometry animation are implemented
// in footprint_presentation.go and native_footprint_darwin.m. The Stage Manager
// branch of the window lookup (dragFromStage) is in window_under_cursor.go.

// snapTapNative is the native surface of the drag controller. Tests substitute
// a fake. The native implementation is in native_snap_darwin.go, and a stub that
// reports the feature as unavailable is in native_other.go.
type snapTapNative interface {
	// Start installs the drag tap with the Mission Control configuration. Without
	// the filter the tap is listen-only, which needs Input Monitoring access; with
	// it the tap is active and needs Accessibility access. It fails when the tap
	// cannot be created.
	Start(mc snapMissionControl) error
	// SetMissionControl changes the running filter's distance and duration
	// without reinstalling the tap or clearing the filter's state.
	SetMissionControl(mc snapMissionControl)
	// Stop removes the tap and empties its queue. It is safe to call when the
	// tap is not installed.
	Stop()
	// Take returns every queued event, oldest first, and empties the queue.
	Take() []snapdrag.Event
	// Hit returns the window under the point, as upstream's window-under-cursor
	// lookup finds it: eventWindowID is the window the mouse-down names, 0 when none,
	// and opts are the system-wide settings. The handle is retained for the caller.
	Hit(at snaparea.Point, eventWindowID uint32, opts cursorLookupOptions) (historyWindow, bool)
	// CursorLocation is the mouse position in the flipped global space.
	CursorLocation() (snaparea.Point, bool)
	// ServerFrame is the WindowServer bounds of the window with the identifier.
	ServerFrame(id uint32) (Rect, bool)
	// WindowID is the CGWindowID of a window handle.
	WindowID(w historyWindow) (uint32, bool)
	// CurrentFrame reads the window's Accessibility frame now.
	CurrentFrame(w historyWindow) (Rect, bool)
	// FocusedWindowFullScreen reads whether the focused window of the frontmost
	// application is in full screen, and its frame. ok is false when the read
	// fails or there is no focused window; the gate then treats the window as
	// not fullscreen.
	FocusedWindowFullScreen() (fullScreen bool, frame Rect, ok bool)
	// SetFrame writes the window's position when adjustPosition is set, then its size.
	SetFrame(w historyWindow, frame Rect, adjustPosition bool) error
	// Retain returns a second retained handle to the same window, which the
	// caller closes.
	Retain(w historyWindow) (historyWindow, bool)
	// Refresh returns a handle to the same window whose cached frame is the
	// frame now. The given handle is replaced: the caller must not close it.
	Refresh(w historyWindow) historyWindow
}
