package main

import (
	"errors"
	"strings"
)

// This file wires the drag-to-snap machine (snap_drag.go) to the listener. A
// native tap queues mouse and key events, and Poll feeds them to the machine in
// order. The machine reads and writes windows, history and zones through the
// adapters below, and a release that lands in a zone is committed through
// performSnap, which runs the placement on the zone's display.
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
// in footprint_presentation.go and native_darwin.m. The Stage Manager branch of
// the window lookup (dragFromStage) is in window_under_cursor.go.

// snapTapNative is the native surface of the drag controller. Tests substitute
// a fake. The native implementation is in native_darwin.go, and a stub that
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
	Take() []snapDragEvent
	// Hit returns the window under the point, as upstream's window-under-cursor
	// lookup finds it: eventWindowID is the window the mouse-down names, 0 when none,
	// and opts are the system-wide settings. The handle is retained for the caller.
	Hit(at snapPoint, eventWindowID uint32, opts cursorLookupOptions) (historyWindow, bool)
	// CursorLocation is the mouse position in the flipped global space.
	CursorLocation() (snapPoint, bool)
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

// snapFootprintNative is the preview overlay's native surface. Tests substitute a
// fake. The native implementation is in native_darwin.go, and native_other.go has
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

// snapDragController runs drag snapping for one listener session. It starts the
// native tap while windowSnapping is on, and it feeds the queued events to the
// machine on every Poll.
type snapDragController struct {
	native  snapTapNative
	session *actionSession
	machine *snapDragMachine
	started bool
	// mc is the Mission Control configuration the started tap was installed with,
	// so that a settings change to it restarts the tap.
	mc        snapMissionControl
	frontmost func() (string, bool)
	logf      func(format string, args ...any)

	// opts are the resolver inputs from the settings, and ignoreDragSnapToo is
	// the setting that pauses listening for a disabled frontmost application.
	opts              snapAreaOptions
	ignoreDragSnapToo bool
	// fullIgnoreBundleIds are the prefixes that pause listening for a disabled
	// frontmost application when ignoreDragSnapToo is off.
	fullIgnoreBundleIds []string
	// haptic plays the alignment haptic. It is the native call, or a fake in tests.
	haptic func()
	// cursor are the window-under-cursor settings, from the latest Sync.
	cursor cursorLookupOptions
	// draggedTodo is true when the window under the latest lookup is the Todo
	// window, which the Todo exception of the resolver needs.
	draggedTodo bool
	// live holds the handles handed out since the last release pass.
	live []*snapDragWindowAdapter
	// footprint is the preview overlay, and footprintShown is true while it is
	// ordered in, so that a hide with nothing shown makes no native call.
	footprint           snapFootprintNative
	footprintShown      bool
	footprintArea       snapArea
	footprintBlurred    bool
	footprintHeld       bool
	footprintGeneration uint64
	// footprintSettings are the footprint settings of the latest Sync. Each show
	// builds its presentation from them and the display's accessibility flags.
	footprintSettings SettingsSnapshot
	snapping          bool
	// onMouseDown, when set, is called for each left mouse-down the tap delivers, so the
	// window animator can cancel a motion the user grabs.
	onMouseDown func(timestamp float64)
	// onRelease, when set, finishes the running window animation at a release into a zone.
	onRelease func()
}

// newSnapDragController builds the controller. frontmost reports the bundle
// identifier of the frontmost application, and it may be nil.
func newSnapDragController(native snapTapNative, session *actionSession, frontmost func() (string, bool), logf func(format string, args ...any)) *snapDragController {
	c := &snapDragController{
		native:            native,
		session:           session,
		frontmost:         frontmost,
		logf:              logf,
		opts:              defaultSnapAreaOptions(),
		footprint:         newSnapFootprintNative(),
		footprintSettings: DefaultSettings(),
		haptic:            hapticAlignment,
		cursor:            cursorLookupOptionsFor(DefaultSettings()),
	}
	c.machine = newSnapDragMachine(snapDragConfigFrom(DefaultSettings()), snapDragDeps{
		Native:  snapDragEnv{c: c},
		History: snapDragHistoryEnv{c: c},
		Sink:    c,
		Resolve: c.resolve,
		Screens: c.screenList,
	})
	c.machine.finishMotion = func() {
		if c.onRelease != nil {
			c.onRelease()
		}
	}
	return c
}

// Sync applies settings. The tap serves drag snapping and animation cancellation. The machine keeps any gesture in progress, and only its config
// changes. A start failure is returned and leaves the tap stopped.
func (c *snapDragController) Sync(s SettingsSnapshot) error {
	if c.footprintHeld {
		c.HidePreview()
	}
	c.machine.SetConfig(snapDragConfigFrom(s))
	c.opts = snapAreaOptionsFor(s)
	c.ignoreDragSnapToo = s.IgnoreDragSnapToo
	c.fullIgnoreBundleIds = s.FullIgnoreBundleIds
	c.footprintSettings = s
	c.cursor = cursorLookupOptionsFor(s)
	snapping := s.WindowSnapping
	if !snapping && !(s.ExperimentalWindowAnimations && c.onMouseDown != nil) {
		c.Stop()
		return nil
	}
	mc := snapMissionControl{}
	if snapping {
		mc = snapMissionControlFor(s)
	}
	if c.started {
		if mc == c.mc && snapping == c.snapping {
			return nil
		}
		// Upstream reads the filter's distance and duration on every event and
		// restarts its monitor only when the kind changes, so a change to the two
		// numbers alone is applied to the running tap.
		if snapping == c.snapping && mc.Filter == c.mc.Filter {
			c.native.SetMissionControl(mc)
			c.mc = mc
			return nil
		}
		// The tap's mode changed, so it is installed again.
		// The gesture in progress ends, as Stop ends it.
		c.Stop()
	}
	if err := c.native.Start(mc); err != nil {
		return err
	}
	c.started = true
	c.snapping = snapping
	c.mc = mc
	return nil
}

// Stop removes the tap, ends any gesture in progress, and releases every handle
// the controller holds.
func (c *snapDragController) Stop() {
	if c.started {
		c.native.Stop()
		c.started = false
		c.mc = snapMissionControl{}
	}
	c.machine.Reset()
	c.releaseUnreferenced()
	c.closeFootprint()
}

// closeFootprint removes the preview overlay, which a later show creates again.
func (c *snapDragController) closeFootprint() {
	if c.footprint != nil {
		c.footprint.Close()
	}
	c.footprintShown, c.footprintHeld = false, false
}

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
		c.notifyMouseDowns(events)
		c.machine.Reset()
		c.releaseUnreferenced()
		return
	}
	if hasSnapDragDown(events) {
		c.refreshFullScreenGate()
		if c.machine.fullScreenGate.suspendsListening {
			c.notifyMouseDowns(events)
			c.machine.Reset()
			c.releaseUnreferenced()
			return
		}
	}
	for _, ev := range coalesceSnapDragEvents(events) {
		if ev.Kind == snapDragDown && c.onMouseDown != nil {
			c.onMouseDown(ev.Timestamp)
		}
		if ev.Kind == snapDragKeyDown {
			// Any key press ends a preview that waits for the placement, as
			// upstream's keyDown does with box.waitingForPlacement. The motion
			// continues, and the held preview's later cleanup does nothing.
			c.HidePreview()
		}
		c.machine.Handle(ev)
		c.releaseUnreferenced()
	}
}

func (c *snapDragController) notifyMouseDowns(events []snapDragEvent) {
	if c.onMouseDown == nil {
		return
	}
	for _, ev := range events {
		if ev.Kind == snapDragDown {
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
	return bundleIDHasPrefix(bundleID, available, c.fullIgnoreBundleIds)
}

// bundleIDHasPrefix reports whether the bundle identifier is available and starts
// with one of the prefixes. Upstream's starts(with:) matches an empty prefix too,
// but settings reject empty entries, so an empty prefix never reaches here.
func bundleIDHasPrefix(bundleID string, available bool, prefixes []string) bool {
	if !available {
		return false
	}
	for _, prefix := range prefixes {
		if strings.HasPrefix(bundleID, prefix) {
			return true
		}
	}
	return false
}

// Haptic plays the alignment haptic. It is the snapDragHaptics method that the
// machine calls when a drag enters a new zone.
func (c *snapDragController) Haptic() {
	if c.haptic != nil {
		c.haptic()
	}
}

// hasSnapDragDown reports whether a batch holds a mouse-down, the only event
// that the fullscreen gate decides on.
func hasSnapDragDown(events []snapDragEvent) bool {
	for _, ev := range events {
		if ev.Kind == snapDragDown {
			return true
		}
	}
	return false
}

// refreshFullScreenGate reads the focused window's fullscreen state and the
// display frames, and gives the machine the gate. Upstream recomputes the gate
// on space, app, session and screen notifications. Here it is read at a
// mouse-down, which is when the gate decides.
func (c *snapDragController) refreshFullScreenGate() {
	fullScreen, frame, ok := c.native.FocusedWindowFullScreen()
	fullScreen = fullScreen && ok
	var windowFrame *Rect
	if fullScreen {
		windowFrame = &frame
	}
	var displayFrames []Rect
	for _, screen := range c.screenList() {
		displayFrames = append(displayFrames, screen.Frame)
	}
	c.machine.SetFullScreenGate(newFullScreenSnapGate(fullScreen, windowFrame, displayFrames))
}

// screenList returns the session's displays, flipped, for the size restores and
// the fullscreen gate. It is empty when the displays cannot be read.
func (c *snapDragController) screenList() []snapDragScreen {
	s := c.session
	if s.displays == nil {
		return nil
	}
	ds, _, err := s.displays()
	if err != nil {
		return nil
	}
	out := make([]snapDragScreen, len(ds))
	for i, d := range ds {
		out[i] = snapDragScreen{Frame: d.Frame, Visible: d.Visible}
	}
	return out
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

// coalesceSnapDragEvents keeps every event except a dragged event that is
// followed directly by another dragged event. So each run of dragged events is
// reduced to its last event, which keeps that event's modifiers and timestamp.
func coalesceSnapDragEvents(events []snapDragEvent) []snapDragEvent {
	out := make([]snapDragEvent, 0, len(events))
	for i, ev := range events {
		if ev.Kind == snapDragDragged && i+1 < len(events) && events[i+1].Kind == snapDragDragged {
			continue
		}
		out = append(out, ev)
	}
	return out
}

// windowUnderCursor is the machine's window lookup, upstream's
// getWindowElementUnderCursor with the mouse-down's event window identifier. The
// handle is recorded so that releaseUnreferenced can close it.
func (c *snapDragController) windowUnderCursor(loc snapPoint, hasLoc bool, eventWindowID uint32) (snapDragWindow, bool) {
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

// resolve is the machine's zone lookup. It converts the flipped location and the
// display frames to Cocoa space and runs the zone resolver. Its area.Screen indexes
// the session's displays, in the same order.
func (c *snapDragController) resolve(loc snapPoint, prior *snapArea) *snapArea {
	s := c.session
	if s.displays == nil {
		return nil
	}
	ds, primary, err := s.displays()
	if err != nil || len(ds) == 0 {
		return nil
	}
	frames, top := snapScreenFrames(ds, primary)
	opts := c.opts
	opts.TodoActive = s.todoEnabled && s.todoModeOn && c.draggedTodo
	opts.TodoSide = s.todoSidebarSide
	return snapAreaContainingCursor(frames, snapFlippedToCocoa(loc, top), prior, opts)
}

// snapScreenFrames converts display frames from the flipped, top-left space to
// Cocoa's bottom-left space, and returns the flipped top edge that the conversion
// uses. The primary display is the one at the origin of Cocoa space, which
// rg_displays reports as NSScreen.screens[0]. Its flipped maxY is the top edge,
// so a Cocoa Y is top minus a flipped maxY. The frames keep the order of ds.
func snapScreenFrames(ds []Display, primary int) ([]snapFrame, float64) {
	if primary < 0 || primary >= len(ds) {
		primary = 0
	}
	top := ds[primary].Frame.maxY()
	frames := make([]snapFrame, len(ds))
	for i, d := range ds {
		f := d.Frame
		frames[i] = snapFrame{X: f.X, Y: top - f.maxY(), W: f.Width, H: f.Height}
	}
	return frames, top
}

// snapFlippedToCocoa converts a flipped point to Cocoa space, using the top edge
// from snapScreenFrames.
func snapFlippedToCocoa(p snapPoint, top float64) snapPoint {
	return snapPoint{X: p.X, Y: top - p.Y}
}

// snapDragEnv is the machine's native surface, backed by the controller.
type snapDragEnv struct{ c *snapDragController }

func (e snapDragEnv) WindowUnderCursor(loc snapPoint, hasLoc bool, eventWindowID uint32) (snapDragWindow, bool) {
	return e.c.windowUnderCursor(loc, hasLoc, eventWindowID)
}

func (e snapDragEnv) ServerFrame(id uint32) (Rect, bool) { return e.c.native.ServerFrame(id) }

func (e snapDragEnv) CursorLocation() snapPoint {
	p, _ := e.c.native.CursorLocation()
	return p
}

// snapDragHistoryEnv is the machine's view of the session history, keyed by
// CGWindowID. It uses the same states as the keyboard and title bar actions.
type snapDragHistoryEnv struct{ c *snapDragController }

// LastAction is the session's last successful action for the window, with the
// frame it left the window at, and whether the action is a size action. A state
// without a last action reports none.
func (h snapDragHistoryEnv) LastAction(id uint32) (Rect, bool, bool) {
	state := h.c.stateFor(id)
	if state == nil || state.lastAction == "" {
		return Rect{}, false, false
	}
	return state.lastFrame, snapSizeAction(state.lastAction), true
}

// ForgetLastAction clears the last action and the frame it left, as removing
// the upstream record does. The next placement then takes the window's current
// frame as its restore frame.
func (h snapDragHistoryEnv) ForgetLastAction(id uint32) {
	if state := h.c.stateFor(id); state != nil {
		state.lastAction = ""
		state.lastFrame = Rect{}
	}
}

func (h snapDragHistoryEnv) RestoreRect(id uint32) (Rect, bool) {
	state := h.c.stateFor(id)
	if state == nil || rectIsEmpty(state.restoreFrame) {
		return Rect{}, false
	}
	return state.restoreFrame, true
}

func (h snapDragHistoryEnv) SetRestoreRect(id uint32, r Rect) { h.c.setRestoreRect(id, r) }

// ClearRestoreRect empties the saved frame of a tracked window. The restore
// action then reports that no frame is saved.
func (h snapDragHistoryEnv) ClearRestoreRect(id uint32) {
	if state := h.c.stateFor(id); state != nil {
		state.restoreFrame = Rect{}
	}
}

// stateFor is the session state of the window with the CGWindowID, or nil.
func (c *snapDragController) stateFor(id uint32) *historyState {
	for _, state := range c.session.states {
		if sid, ok := c.native.WindowID(state.window); ok && sid == id {
			return state
		}
	}
	return nil
}

// setRestoreRect saves the frame to restore for a window. A tracked window gets
// the frame in its state. An untracked window that is being dragged gets a new
// state, built from a second handle to it, so the state has its own handle. For
// a window that is neither, nothing is recorded.
func (c *snapDragController) setRestoreRect(id uint32, r Rect) {
	if state := c.stateFor(id); state != nil {
		state.restoreFrame = r
		return
	}
	current, ok := c.machine.windowElement.(*snapDragWindowAdapter)
	if !ok || !current.owned {
		return
	}
	if cid, ok := current.ID(); !ok || cid != id {
		return
	}
	kept, ok := c.native.Retain(current.w)
	if !ok {
		return
	}
	c.session.trackWindow(&historyState{window: kept, restoreFrame: r, cycleSizes: c.session.selectedCycleSizes})
}

// snapSizeActions are the actions whose upstream category is .size, the ones
// that unsnap restoration can be suppressed for.
var snapSizeActions = map[string]bool{
	"almost-maximize": true,
	"maximize-height": true,
	"larger":          true,
	"smaller":         true,
	"larger-width":    true,
	"smaller-width":   true,
	"larger-height":   true,
	"smaller-height":  true,
}

// snapSizeAction reports whether the action is one of the .size actions.
func snapSizeAction(name string) bool { return snapSizeActions[name] }

// ShowPreview shows the footprint of area over the dragged window's zone. The
// target is snapPreviewRect's, and the Todo state is the one the lookup recorded
// for this gesture. When no target can be computed, the footprint is hidden
// instead, so no stale zone is left on screen. The machine calls it when the
// zone changes, so a zone change re-shows the overlay at the new target.
// TODO: upstream's showSnapPreview recreates the window when the screen changes.
// The frame move covers the same case here, since the panel is not tied to a screen.
func (c *snapDragController) ShowPreview(area snapArea, _ snapDragWindow, current Rect) {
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
func (c *snapDragController) HoldPreview(area snapArea, window snapDragWindow, id uint32) bool {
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
	if actualID, known := w.windowID(); !known || actualID != id {
		return false
	}
	c.footprintHeld = c.footprint.Hold(id)
	return c.footprintHeld
}

// Commit runs the snap of area on the dragged window. The handle moves to the
// session, which closes it or keeps it in history. The machine's window ID and
// its ID flag are not needed, since the session finds history by the handle.
func (c *snapDragController) Commit(area snapArea, window snapDragWindow, _ uint32, _ bool) {
	a, ok := window.(*snapDragWindowAdapter)
	if !ok || !a.owned {
		c.HidePreview()
		return
	}
	a.transfer()
	// The frame cached at the lookup is the one from mouse-down. The placement
	// reads the frame at release, so the handle is refreshed first.
	w := c.native.Refresh(a.w)
	animator := c.session.animator
	var motion uint64
	if animator != nil {
		motion = animator.motionGeneration
	}
	err := c.session.performSnap(w, area)
	if c.footprintHeld {
		generation := c.footprintGeneration
		if err != nil || !animator.holdPreviewForNewMotion(motion, func() {
			if c.footprintHeld && generation == c.footprintGeneration {
				c.HidePreview()
			}
		}) {
			c.HidePreview()
		}
	}
	if err != nil && c.logf != nil {
		c.logf("drag snap to %s failed: %v", area.Action, err)
	}
}

// performSnap runs a drag-to-snap placement of area.Action on w, which the
// session takes ownership of. Placements act on area.Screen, the display of the
// zone, rather than on the cursor's or the window's display. The Todo actions run
// the Todo reflow with w as the focused window, as the title bar action does.
// The controller applies application exclusions before processing drag events.
//
// A snap does not change a tracked window's restore frame. Upstream records the
// restore rect only for keyboard and title bar actions, so the frame saved
// before the drag stays, and performWindow's displacement rule, which would
// replace it with the frame at release, is undone here.
func (s *actionSession) performSnap(w historyWindow, area snapArea) error {
	if d, ok := LookupAction(area.Action); ok && d.kind == kindTodo {
		return s.reflowTodoFrom(w, true, coopSourceDragToSnap)
	}
	prevDisplay, prevSet := s.forcedDisplay, s.forcedDisplaySet
	s.forcedDisplay, s.forcedDisplaySet = area.Screen, true
	defer func() { s.forcedDisplay, s.forcedDisplaySet = prevDisplay, prevSet }()
	idx := s.find(w)
	var keep Rect
	if idx >= 0 {
		keep = s.states[idx].restoreFrame
	}
	err := s.performWindow(w, area.Action, nil, "", coopSourceDragToSnap)
	if err == nil && idx >= 0 && idx < len(s.states) {
		s.states[idx].restoreFrame = keep
	}
	return err
}

// trackWindow adds a window to the session's history, closing the oldest
// tracked window when the limit is exceeded, as performWindow does.
func (s *actionSession) trackWindow(state *historyState) {
	s.states = append(s.states, state)
	if len(s.states) > maxTrackedWindows {
		s.states[0].window.Close()
		s.states = s.states[1:]
	}
}
