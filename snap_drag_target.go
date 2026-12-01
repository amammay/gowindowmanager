package main

import (
	"github.com/amammay/gowindowmanager/internal/geometry"
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"github.com/amammay/gowindowmanager/internal/snapdrag"
)

// The dragged window's identity and geometry reads, the snap modifier and zone
// checks, and the effects sent to the sink.

// commitSnap posts the snap. A sink can keep a blurred preview through the placement.
func (m *snapDragMachine) commitSnap(area snaparea.Area) {
	// A commit hands the window to the session, so no size restore may follow
	// it. Upstream's restore is cleared by a snap posted from the zone branch,
	// and the same holds for the moved-without-resizing branch here.
	m.nativeSizeRestore = nil
	id, hasID := idValue(m.windowID)
	handoff, canHold := m.sink.(snapDragPreviewHandoff)
	if !m.previewShown || !hasID || !canHold || !handoff.HoldPreview(area, m.windowElement, id) {
		m.hidePreview()
	}
	m.previewShown = false
	m.sink.Commit(area, m.windowElement, id, hasID)
}

// haptic plays the alignment haptic through the sink, when it offers one.
func (m *snapDragMachine) haptic() {
	if h, ok := m.sink.(snapDragHaptics); ok {
		h.Haptic()
	}
}

func (m *snapDragMachine) showPreview(area snaparea.Area, current Rect) {
	m.previewShown = true
	m.sink.ShowPreview(area, m.windowElement, current)
}

// hidePreview is box?.orderOut(nil). It runs even when no preview is shown.
func (m *snapDragMachine) hidePreview() {
	m.previewShown = false
	m.sink.HidePreview()
}

// canSnap checks the snap modifiers, and that the window is not in a Stage Manager
// strip group, as upstream's SnappingManager.canSnap does.
func (m *snapDragMachine) canSnap(ev snapdrag.Event) bool {
	if m.cfg.SnapModifiers > 0 && ev.Modifiers&snapdrag.DeviceIndependentMask != m.cfg.SnapModifiers {
		return false
	}
	if m.windowID != nil && m.stageStrip != nil && m.stageStrip(*m.windowID) {
		return false
	}
	return true
}

// cursorFor is the release or drag location, or the cursor when the event has none.
func (m *snapDragMachine) cursorFor(ev snapdrag.Event) snaparea.Point {
	if ev.HasLocation {
		return snaparea.Point(ev.Location)
	}
	return m.native.CursorLocation()
}

func (m *snapDragMachine) snapAreaForNativeRelease(ev snapdrag.Event, prior *snaparea.Area) *snaparea.Area {
	if m.nativeGesture.Cancelled || !m.canSnap(ev) {
		return nil
	}
	return m.resolve(m.cursorFor(ev), prior)
}

// windowUnderCursor is the window lookup for the mouse-down location and the
// event's target window. It returns nil when no window is found.
func (m *snapDragMachine) windowUnderCursor() snapDragWindow {
	var loc snaparea.Point
	if m.initialCursorLocation != nil {
		loc = *m.initialCursorLocation
	}
	w, ok := m.native.WindowUnderCursor(loc, m.initialCursorLocation != nil, m.initialEventWindowID)
	if !ok {
		return nil
	}
	return w
}

// readWindowIdentity reads the ID, AX frame and WindowServer frame of
// windowElement, as the mouse-down and window-ID retry paths do.
func (m *snapDragMachine) readWindowIdentity() {
	m.windowID = windowIDOf(m.windowElement)
	m.initialWindowRect = windowFrameOf(m.windowElement)
	m.initialWindowServerRect = m.serverFrameOf(m.windowID)
}

func (m *snapDragMachine) serverFrameOf(id *uint32) *Rect {
	if id == nil {
		return nil
	}
	r, ok := m.native.ServerFrame(*id)
	if !ok {
		return nil
	}
	return &r
}

func (m *snapDragMachine) dragGeometry() (snapdrag.WindowDragGeometry, bool) {
	return snapdrag.NewWindowDragGeometry((*geometry.Rect)(m.initialWindowRect), (*geometry.Rect)(m.initialWindowServerRect), (*geometry.Rect)(m.serverFrameOf(m.windowID)),
		func() (geometry.Rect, bool) {
			if m.windowElement == nil {
				return geometry.Rect{}, false
			}
			r, ok := m.windowElement.Frame()
			return geometry.Rect(r), ok
		})
}

func windowIDOf(w snapDragWindow) *uint32 {
	if w == nil {
		return nil
	}
	id, ok := w.ID()
	if !ok {
		return nil
	}
	return &id
}

func windowFrameOf(w snapDragWindow) *Rect {
	if w == nil {
		return nil
	}
	r, ok := w.Frame()
	if !ok {
		return nil
	}
	return &r
}

func idValue(p *uint32) (uint32, bool) {
	if p == nil {
		return 0, false
	}
	return *p, true
}
