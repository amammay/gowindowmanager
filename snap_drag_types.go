package main

// The machine's inputs and the interfaces of its collaborators.

type snapDragEventKind int

const (
	snapDragDown snapDragEventKind = iota
	snapDragUp
	snapDragDragged
	snapDragKeyDown
)

// snapDragEvent is the part of an NSEvent that the machine reads.
type snapDragEvent struct {
	Kind        snapDragEventKind
	Location    snapPoint // flipped; read only when HasLocation
	HasLocation bool
	Modifiers   uint64  // NSEvent modifier flags
	KeyCode     int     // keyDown only
	Timestamp   float64 // seconds, as NSEvent.timestamp
	// EventWindowID is the window the event targets, 0 when it names none.
	EventWindowID uint32
}

func (ev snapDragEvent) locationPtr() *snapPoint {
	if !ev.HasLocation {
		return nil
	}
	p := ev.Location
	return &p
}

const (
	snapDragEscapeKeyCode         = 53
	snapDragDeviceIndependentMask = uint64(0xffff0000)
	snapDragWindowIDAttemptLimit  = 20
	snapDragWindowIDRetryInterval = 0.1
	snapDragSizeTolerance         = 1.0
)

// snapDragConfig holds the settings the machine reads on every event.
type snapDragConfig struct {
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

// snapDragConfigFrom reads the drag settings from a snapshot.
func snapDragConfigFrom(s SettingsSnapshot) snapDragConfig {
	var mods uint64
	if s.SnapModifiers > 0 {
		mods = uint64(s.SnapModifiers)
	}
	return snapDragConfig{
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
	WindowUnderCursor(loc snapPoint, hasLoc bool, eventWindowID uint32) (snapDragWindow, bool)
	// ServerFrame is the WindowServer bounds of a window.
	ServerFrame(id uint32) (Rect, bool)
	// CursorLocation is NSEvent.mouseLocation, used when an event has no location.
	CursorLocation() snapPoint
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
	ShowPreview(area snapArea, window snapDragWindow, current Rect)
	// HidePreview is box?.orderOut.
	HidePreview()
	// Commit is action.postSnap. window and the id may be absent.
	Commit(area snapArea, window snapDragWindow, id uint32, hasID bool)
}

// snapDragPreviewHandoff lets the native sink retain a visible blurred
// preview for the identified window until the placement completes.
type snapDragPreviewHandoff interface {
	HoldPreview(snapArea, snapDragWindow, uint32) bool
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
	Resolve func(loc snapPoint, prior *snapArea) *snapArea
	// Screens returns the displays, flipped, for the size restores.
	Screens func() []snapDragScreen
}
