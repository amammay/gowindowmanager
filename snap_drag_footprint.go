package main

import "github.com/amammay/gowindowmanager/internal/snaparea"

// snapFootprintNative is the preview overlay's native surface. Tests substitute a
// fake. The native implementation is in native_footprint_darwin.go, and native_other.go has
// a stub.
type snapFootprintNative interface {
	// Show orders the overlay in over the flipped, top-left-origin frame, with the
	// presentation. It replaces any frame shown.
	Show(frame Rect, presentation footprintPresentation)
	// Hold orders the blurred overlay below the window during placement.
	Hold(windowID uint32) bool
	// Hide orders the overlay out. It is safe when the overlay is not shown.
	Hide()
	// Close removes the overlay. A later Show creates it again.
	Close()
	// Accessibility reads the display's accessibility flags, which each show uses.
	Accessibility() footprintAccessibility
}

// ShowPreview shows the footprint of area over the dragged window's zone. The
// target is snapPreviewRect's, and the Todo state is the one the lookup recorded
// for this gesture. When no target can be computed, the footprint is hidden
// instead, so no stale zone is left on screen. The machine calls it when the
// zone changes, so a zone change re-shows the overlay at the new target.
// TODO: upstream's showSnapPreview recreates the window when the screen changes.
// The frame move covers the same case here, since the panel is not tied to a screen.
func (c *snapDragController) ShowPreview(area snaparea.Area, _ snapDragWindow, current Rect) {
	if c.footprintHeld {
		c.HidePreview()
	}
	if c.footprint == nil {
		return
	}
	target, ok := c.session.snapPreviewRect(current, area, c.draggedTodo)
	if !ok {
		c.HidePreview()
		return
	}
	presentation := footprintPresentationFor(c.footprintSettings, c.footprint.Accessibility())
	if presentation.AnimationSeconds > 0 {
		presentation.AnimationStart = footprintAnimationStart(target, area.Directional)
	}
	c.footprintGeneration++
	c.footprint.Show(target, presentation)
	c.footprintShown, c.footprintArea, c.footprintBlurred = true, area, presentation.UsesBlur
}

// HidePreview orders the footprint out. It does nothing when none is shown, so
// the machine's frequent hides cost no native call.
func (c *snapDragController) HidePreview() {
	if c.footprint == nil || !c.footprintShown {
		return
	}
	c.footprintShown, c.footprintHeld = false, false
	c.footprint.Hide()
}

// HoldPreview keeps a blurred preview only when this release still targets that
// zone and the window can animate. Other releases hide before committing.
func (c *snapDragController) HoldPreview(area snaparea.Area, window snapDragWindow, id uint32) bool {
	if !c.footprintShown || !c.footprintBlurred || area != c.footprintArea {
		return false
	}
	if action, ok := LookupAction(area.Action); !ok || action.kind == kindTodo {
		return false
	}
	a, ok := window.(*snapDragWindowAdapter)
	if !ok || !a.owned {
		return false
	}
	w, ok := c.session.animatableWindow(a.w)
	if !ok {
		return false
	}
	if actualID, known := w.WindowID(); !known || actualID != id {
		return false
	}
	c.footprintHeld = c.footprint.Hold(id)
	return c.footprintHeld
}

// closeFootprint removes the preview overlay, which a later show creates again.
func (c *snapDragController) closeFootprint() {
	if c.footprint != nil {
		c.footprint.Close()
	}
	c.footprintShown, c.footprintHeld = false, false
}
