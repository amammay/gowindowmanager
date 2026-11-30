package main

import (
	"errors"
	"github.com/amammay/gowindowmanager/internal/snaparea"
)

var errSnapWindowNotHeld = errors.New("drag snap window is no longer held")

// snapDragWindowAdapter is one window that a drag is acting on. It holds one
// retained handle, which the controller closes unless it has been transferred.
type snapDragWindowAdapter struct {
	native snapTapNative
	w      historyWindow
	// owned is true until the handle is closed or handed to the session.
	owned bool
}

func (a *snapDragWindowAdapter) ID() (uint32, bool) {
	if !a.owned {
		return 0, false
	}
	return a.native.WindowID(a.w)
}

// Frame reads the Accessibility frame fresh, as the machine needs for each event.
func (a *snapDragWindowAdapter) Frame() (Rect, bool) {
	if !a.owned {
		return Rect{}, false
	}
	return a.native.CurrentFrame(a.w)
}

func (a *snapDragWindowAdapter) SetFrame(frame Rect, adjustPosition bool) error {
	if !a.owned {
		return errSnapWindowNotHeld
	}
	return a.native.SetFrame(a.w, frame, adjustPosition)
}

// release closes the handle when the controller still owns it.
func (a *snapDragWindowAdapter) release() {
	if a.owned {
		a.owned = false
		a.w.Close()
	}
}

// transfer gives the handle to a caller that closes it, and returns it.
func (a *snapDragWindowAdapter) transfer() historyWindow {
	a.owned = false
	return a.w
}

// windowUnderCursor is the machine's window lookup, upstream's
// getWindowElementUnderCursor with the mouse-down's event window identifier. The
// handle is recorded so that releaseUnreferenced can close it.
func (c *snapDragController) windowUnderCursor(loc snaparea.Point, hasLoc bool, eventWindowID uint32) (snapDragWindow, bool) {
	c.draggedTodo = false
	at := loc
	if !hasLoc {
		p, ok := c.native.CursorLocation()
		if !ok {
			return nil, false
		}
		at = p
	}
	w, ok := c.native.Hit(at, eventWindowID, c.cursor)
	if !ok {
		return nil, false
	}
	adapter := &snapDragWindowAdapter{native: c.native, w: w, owned: true}
	c.live = append(c.live, adapter)
	c.draggedTodo = c.isTodoWindow(adapter)
	return adapter, true
}

// isTodoWindow reports whether w is the Todo window, when Todo mode is on. The
// Todo window lookup enumerates the Todo application, so it runs only for a
// lookup, not for every event.
func (c *snapDragController) isTodoWindow(w *snapDragWindowAdapter) bool {
	s := c.session
	if !s.todoEnabled || !s.todoModeOn || s.todoApplication == "" {
		return false
	}
	id, ok := w.ID()
	if !ok {
		return false
	}
	info, ok := s.todoWindowInfoFor()
	return ok && uint32(info.id) == id
}

// snapDragEnv is the machine's native surface, backed by the controller.
type snapDragEnv struct{ c *snapDragController }

func (e snapDragEnv) WindowUnderCursor(loc snaparea.Point, hasLoc bool, eventWindowID uint32) (snapDragWindow, bool) {
	return e.c.windowUnderCursor(loc, hasLoc, eventWindowID)
}

func (e snapDragEnv) ServerFrame(id uint32) (Rect, bool) { return e.c.native.ServerFrame(id) }

func (e snapDragEnv) CursorLocation() snaparea.Point {
	p, _ := e.c.native.CursorLocation()
	return p
}
