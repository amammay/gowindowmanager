package main

import (
	"github.com/amammay/gowindowmanager/internal/geometry"
	"github.com/amammay/gowindowmanager/internal/snapdrag"
)

// Poll feeds the queued events to the machine. It first runs the size restore
// that the previous mouse-up recorded, so that restore runs on the next loop
// after the release. While the frontmost application is one whose drag
// snapping is paused, the queued events are dropped and the gesture is reset.
// A batch with a mouse-down first refreshes the fullscreen gate, and is dropped
// with a reset while the gate suspends listening. Runs of consecutive dragged
// events are coalesced to the last of each run, so the machine sees the latest
// position of each run.
func (c *snapDragController) Poll() {
	if !c.started {
		return
	}
	c.machine.RunDeferred()
	c.releaseUnreferenced()
	events := c.native.Take()
	if len(events) == 0 {
		return
	}
	if !c.snapping || c.suppressed() {
		c.dropEvents(events)
		return
	}
	if snapdrag.HasDown(events) {
		c.refreshFullScreenGate()
		if c.machine.fullScreenGate.SuspendsListening {
			c.dropEvents(events)
			return
		}
	}
	for _, ev := range snapdrag.CoalesceEvents(events) {
		if ev.Kind == snapdrag.KindDown && c.onMouseDown != nil {
			c.onMouseDown(ev.Timestamp)
		}
		if ev.Kind == snapdrag.KindKeyDown {
			// Any key press ends a preview that waits for the placement, as
			// upstream's keyDown does with box.waitingForPlacement. The motion
			// continues, and the held preview's later cleanup does nothing.
			c.HidePreview()
		}
		c.machine.Handle(ev)
		c.releaseUnreferenced()
	}
}

// dropEvents discards a batch that the machine must not see: it reports the
// mouse-downs, resets the gesture and releases its handles.
func (c *snapDragController) dropEvents(events []snapdrag.Event) {
	c.notifyMouseDowns(events)
	c.machine.Reset()
	c.releaseUnreferenced()
}

func (c *snapDragController) notifyMouseDowns(events []snapdrag.Event) {
	if c.onMouseDown == nil {
		return
	}
	for _, ev := range events {
		if ev.Kind == snapdrag.KindDown {
			c.onMouseDown(ev.Timestamp)
		}
	}
}

// suppressed reports whether listening is paused for the frontmost application.
// That application must be in disabledApps. Then listening pauses under
// ignoreDragSnapToo, and otherwise only when its bundle identifier starts with
// an entry of fullIgnoreBundleIds, as upstream's frontAppChanged decides. The
// frontmost application is read only when there are events to decide about.
func (c *snapDragController) suppressed() bool {
	if c.frontmost == nil || len(c.session.disabledApps) == 0 {
		return false
	}
	bundleID, available := c.frontmost()
	if !shortcutsSuspendedFor(bundleID, available, c.session.disabledApps) {
		return false
	}
	if c.ignoreDragSnapToo {
		return true
	}
	return snapdrag.BundleIDHasPrefix(bundleID, available, c.fullIgnoreBundleIDs)
}

// refreshFullScreenGate reads the focused window's fullscreen state and the
// display frames, and gives the machine the gate. Upstream recomputes the gate
// on space, app, session and screen notifications. Here it is read at a
// mouse-down, which is when the gate decides.
func (c *snapDragController) refreshFullScreenGate() {
	fullScreen, frame, ok := c.native.FocusedWindowFullScreen()
	fullScreen = fullScreen && ok
	var windowFrame *geometry.Rect
	if fullScreen {
		windowFrame = (*geometry.Rect)(&frame)
	}
	var displayFrames []geometry.Rect
	for _, screen := range c.screenList() {
		displayFrames = append(displayFrames, geometry.Rect(screen.Frame))
	}
	c.machine.SetFullScreenGate(snapdrag.NewFullScreenGate(fullScreen, windowFrame, displayFrames))
}

// screenList returns the session's displays, flipped, for the size restores and
// the fullscreen gate. It is empty when the displays cannot be read.
func (c *snapDragController) screenList() []snapDragScreen {
	ds, _, ok := c.readDisplays()
	if !ok {
		return nil
	}
	out := make([]snapDragScreen, len(ds))
	for i, d := range ds {
		out[i] = snapDragScreen{Frame: d.Frame, Visible: d.Visible}
	}
	return out
}

// readDisplays reads the session's displays and the primary display's index. ok
// is false when the session has no display source or the read fails.
func (c *snapDragController) readDisplays() ([]Display, int, bool) {
	if c.session.displays == nil {
		return nil, 0, false
	}
	ds, primary, err := c.session.displays()
	if err != nil {
		return nil, 0, false
	}
	return ds, primary, true
}

// releaseUnreferenced closes the handles that the machine no longer holds and
// forgets the handles that were transferred. A handle that a pending released
// size restore holds is kept.
func (c *snapDragController) releaseUnreferenced() {
	kept := c.live[:0]
	for _, a := range c.live {
		if !a.owned {
			continue
		}
		if c.machine.holdsWindow(a) {
			kept = append(kept, a)
			continue
		}
		a.release()
	}
	for i := len(kept); i < len(c.live); i++ {
		c.live[i] = nil
	}
	c.live = kept
}
