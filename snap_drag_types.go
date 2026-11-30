package main

import (
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"github.com/amammay/gowindowmanager/internal/snapdrag"
)

// The machine's inputs and the interfaces of its collaborators. The event,
// configuration and gesture types are in internal/snapdrag.

// snapDragConfigFrom reads the drag settings from a snapshot.
func snapDragConfigFrom(s SettingsSnapshot) snapdrag.Config {
	var mods uint64
	if s.SnapModifiers > 0 {
		mods = uint64(s.SnapModifiers)
	}
	return snapdrag.Config{
		SnapModifiers:               mods,
		UnsnapRestore:               s.UnsnapRestore,
		UnsnapRestoreFromSizeChange: s.UnsnapRestoreFromSizeChange,
		ObtainWindowOnClick:         s.ObtainWindowOnClick,
		HapticFeedbackOnSnap:        s.HapticFeedbackOnSnap,
	}
}

// snapDragNative is the native reads the machine needs.
type snapDragNative interface {
	// WindowUnderCursor is AccessibilityElement.getWindowElementUnderCursor.
	// It returns false when no window is found.
	WindowUnderCursor(loc snaparea.Point, hasLoc bool, eventWindowID uint32) (snapDragWindow, bool)
	// ServerFrame is the WindowServer bounds of a window.
	ServerFrame(id uint32) (Rect, bool)
	// CursorLocation is NSEvent.mouseLocation, used when an event has no location.
	CursorLocation() snaparea.Point
}

// snapDragWindow is one window's Accessibility element.
type snapDragWindow interface {
	ID() (uint32, bool)
	// Frame is the AX frame. It returns false where upstream's frame is .null.
	Frame() (Rect, bool)
	// SetFrame writes the position when adjustPosition is set, then the size,
	// as upstream's setFrame does with adjustSizeFirst: false, which every
	// restore path passes. AX failures are not reported upstream either, so the
	// caller reads the achieved frame back instead.
	SetFrame(frame Rect, adjustPosition bool) error
}

// snapDragHistory is the part of AppDelegate.windowHistory the machine uses.
type snapDragHistory interface {
	// LastAction is lastRectangleActions[id]. sizeCategory is action.category == .size.
	LastAction(id uint32) (rect Rect, sizeCategory bool, ok bool)
	ForgetLastAction(id uint32)
	// RestoreRect is restoreRects[id].
	RestoreRect(id uint32) (Rect, bool)
	SetRestoreRect(id uint32, r Rect)
	// ClearRestoreRect is restoreRects[id] = nil.
	ClearRestoreRect(id uint32)
}

// snapDragSink receives the machine's visible effects.
type snapDragSink interface {
	// ShowPreview replaces getBoxRect and showSnapPreview. current is the
	// window's frame as the machine read it. The box geometry belongs to a
	// later slice.
	ShowPreview(area snaparea.Area, window snapDragWindow, current Rect)
	// HidePreview is box?.orderOut.
	HidePreview()
	// Commit is action.postSnap. window and the id may be absent.
	Commit(area snaparea.Area, window snapDragWindow, id uint32, hasID bool)
}

// snapDragPreviewHandoff lets the native sink retain a visible blurred
// preview for the identified window until the placement completes.
type snapDragPreviewHandoff interface {
	HoldPreview(snaparea.Area, snapDragWindow, uint32) bool
}

// snapDragHaptics is an optional sink method. The machine calls it when
// HapticFeedbackOnSnap is set and a drag enters a new zone, as upstream plays
// the alignment haptic before it shows the preview. A sink without the method
// gets no haptic.
type snapDragHaptics interface {
	Haptic()
}

// snapDragDeps bundles the machine's collaborators.
type snapDragDeps struct {
	Native  snapDragNative
	History snapDragHistory
	Sink    snapDragSink
	Resolve func(loc snaparea.Point, prior *snaparea.Area) *snaparea.Area
	// Screens returns the displays, flipped, for the size restores.
	Screens func() []snapDragScreen
}
