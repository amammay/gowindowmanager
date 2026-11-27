//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AppKit -framework QuartzCore -framework ApplicationServices -framework Carbon -framework ServiceManagement
#include <stdlib.h>
#include "native_darwin.h"
*/
import "C"
import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"
)

func init() { runtime.LockOSThread() }

// localizedStandardCompare returns -1, 0 or 1 by Foundation's numeric-aware,
// case-insensitive order, as upstream's stack badge rows use.
func localizedStandardCompare(a, b string) int {
	cA := C.CString(a)
	defer C.free(unsafe.Pointer(cA))
	cB := C.CString(b)
	defer C.free(unsafe.Pointer(cB))
	return int(C.rg_localized_standard_compare(cA, cB))
}

func displays() ([]Display, int, error) {
	var frames, visible [32]C.RGRect
	var topInsets [32]C.double
	var primary C.int
	var buf [512]C.char
	n := C.rg_displays(&frames[0], &visible[0], &topInsets[0], C.int(len(frames)), &primary, &buf[0], C.int(len(buf)))
	if n < 0 {
		return nil, 0, fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	ds := make([]Display, n)
	screenFrames := make([]Rect, n)
	for i := range ds {
		ds[i] = Display{
			Frame:    Rect{float64(frames[i].x), float64(frames[i].y), float64(frames[i].w), float64(frames[i].h)},
			Visible:  Rect{float64(visible[i].x), float64(visible[i].y), float64(visible[i].w), float64(visible[i].h)},
			TopInset: float64(topInsets[i]),
		}
		screenFrames[i] = ds[i].Frame
	}
	// NSScreen.visibleFrame can be stale after the Dock moves or hides, so it is
	// corrected from the Dock's live frame, as upstream DockUtil does. A failed
	// read leaves the reported frames alone.
	dockFrame, dockAvailable, dockAutoHide := dockInfoCached()
	var dock *Rect
	if dockAvailable {
		dock = &dockFrame
	}
	for i := range ds {
		ds[i].Visible = correctedDisplayVisible(ds[i].Frame, ds[i].Visible, screenFrames, dock, dockAutoHide)
	}
	return ds, int(primary), nil
}

// dockInfo reads the Dock's live list frame and whether it hides automatically.
func dockInfo() (Rect, bool, bool) {
	var frame C.RGRect
	var available, autoHide C.bool
	C.rg_dock_info(&frame, &available, &autoHide)
	return rectFromNative(frame), bool(available), bool(autoHide)
}

// dockInfoCacheTTL bounds how often displays() asks the Dock, which the listener
// samples every 250 ms for Todo reflows. A stale entry can only delay a Dock move
// by that long, and each read itself is bounded by the native 0.1 s timeout.
const dockInfoCacheTTL = time.Second

var dockInfoCache struct {
	mu        sync.Mutex
	at        time.Time
	frame     Rect
	available bool
	autoHide  bool
}

// dockInfoCached returns dockInfo, reusing a read younger than dockInfoCacheTTL.
func dockInfoCached() (Rect, bool, bool) {
	dockInfoCache.mu.Lock()
	defer dockInfoCache.mu.Unlock()
	if !dockInfoCache.at.IsZero() && time.Since(dockInfoCache.at) < dockInfoCacheTTL {
		return dockInfoCache.frame, dockInfoCache.available, dockInfoCache.autoHide
	}
	frame, available, autoHide := dockInfo()
	dockInfoCache.at = time.Now()
	dockInfoCache.frame, dockInfoCache.available, dockInfoCache.autoHide = frame, available, autoHide
	return frame, available, autoHide
}

// cursorLocation returns the mouse position in the coordinate space of the
// display frames, and false when the native query is unavailable.
func cursorLocation() (float64, float64, bool) {
	var x, y C.double
	if C.rg_cursor_location(&x, &y) != 0 {
		return 0, 0, false
	}
	return float64(x), float64(y), true
}

// missionControlActive reports whether Mission Control is showing. Failed
// Accessibility reads count as inactive, so no shortcut is suppressed by error.
func missionControlActive() bool {
	return C.rg_mission_control_active() != 0
}

// frontmostBundleID returns the bundle identifier of the frontmost application,
// and false when there is none, it has no identifier, or the identifier does not
// fit the native buffer.
func frontmostBundleID() (string, bool) { return readFrontmostBundleID(true) }

// commandFrontmostBundleID is frontmostBundleID for a one-shot command, read
// from NSWorkspace, which is current in a fresh process and does not depend on
// the frontmost application answering Accessibility requests.
func commandFrontmostBundleID() (string, bool) { return readFrontmostBundleID(false) }

func readFrontmostBundleID(useAccessibility bool) (string, bool) {
	var bundleID [512]C.char
	var available C.bool
	if C.rg_frontmost_bundle_id(&bundleID[0], C.int(len(bundleID)), &available, C.bool(useAccessibility)) != 0 || !bool(available) {
		return "", false
	}
	return C.GoString(&bundleID[0]), true
}

// screensHaveSeparateSpaces reports whether macOS gives each display its own
// Space. Combined display mode only applies when it is false.
func screensHaveSeparateSpaces() bool {
	return C.rg_screens_have_separate_spaces() != 0
}

// warpCursor moves the mouse cursor to (x, y) in the display-frame space and
// reports whether the native call succeeded.
func warpCursor(x, y float64) bool {
	return C.rg_warp_cursor(C.double(x), C.double(y)) == 0
}

type focusedWindow struct {
	handle            unsafe.Pointer
	frame             Rect
	bundleID          string
	bundleIDAvailable bool
	processID         int
}

// focusedOpenError classifies a failed rg_focused_open for the exit code and the
// outcome record: having no focused window is a skip, refused Accessibility is
// not authorized, and anything else is a failure.
func focusedOpenError(status C.int, message string) error {
	err := errors.New(message)
	switch status {
	case C.RG_FOCUSED_NO_WINDOW:
		return skipped(skipNoFocusedWindow, err)
	case C.RG_FOCUSED_NOT_AUTHORIZED:
		return &classifiedDiagnosticError{diagnosticAccessibility, err}
	}
	return err
}

// focusedFailure is the error openFocused returns when no window was found and
// reading the focused one returned the AXError axError.
func focusedFailure(axError int) error {
	var buf [512]C.char
	status := C.rg_focused_failure(C.int(axError), &buf[0], C.int(len(buf)))
	return focusedOpenError(status, C.GoString(&buf[0]))
}

func openFocused() (*focusedWindow, error) {
	var out C.RGRect
	var handle unsafe.Pointer
	var buf [512]C.char
	var bundleID [512]C.char
	var bundleIDAvailable C.bool
	var processID C.int
	if status := C.rg_focused_open(&out, &handle, &bundleID[0], C.int(len(bundleID)), &bundleIDAvailable, &processID, &buf[0], C.int(len(buf))); status != 0 {
		return nil, focusedOpenError(status, C.GoString(&buf[0]))
	}
	return &focusedWindow{handle: handle, frame: Rect{float64(out.x), float64(out.y), float64(out.w), float64(out.h)}, bundleID: C.GoString(&bundleID[0]), bundleIDAvailable: bool(bundleIDAvailable), processID: int(processID)}, nil
}

func (w *focusedWindow) close()                      { C.rg_focused_close(w.handle); w.handle = nil }
func (w *focusedWindow) Close()                      { w.close() }
func (w *focusedWindow) Frame() Rect                 { return w.frame }
func (w *focusedWindow) AppBundleID() (string, bool) { return w.bundleID, w.bundleIDAvailable }
func (w *focusedWindow) ApplicationWindows() ([]historyWindow, error) {
	var records *C.RGWindowInfo
	var count C.int
	var buf [512]C.char
	if C.rg_app_windows_open(C.int(w.processID), &records, &count, &buf[0], C.int(len(buf))) != 0 {
		return nil, fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	defer C.rg_app_windows_records_free(records)
	windows := make([]historyWindow, int(count))
	for i := range windows {
		record := (*C.RGWindowInfo)(unsafe.Add(unsafe.Pointer(records), uintptr(i)*unsafe.Sizeof(*records)))
		windows[i] = &focusedWindow{
			handle:   unsafe.Pointer(record.handle),
			frame:    Rect{float64(record.frame.x), float64(record.frame.y), float64(record.frame.w), float64(record.frame.h)},
			bundleID: w.bundleID, bundleIDAvailable: w.bundleIDAvailable, processID: w.processID,
		}
	}
	return windows, nil
}

// AllWindows enumerates the eligible windows of every application that owns an
// on-screen window, except Dock, WindowManager and Notification Center, as upstream's
// getAllWindowElements does. The result is stably sorted by process ID descending so that each application's
// Accessibility order is kept. Applications whose window lists are unavailable
// are skipped by the native enumeration.
func (w *focusedWindow) AllWindows() ([]historyWindow, error) { return w.allWindows(false) }

// AllWindowsUnfiltered is AllWindows without the eligibility checks, as upstream's
// reverse-all uses: minimized windows, windows of hidden applications, system
// dialogs and non-AXWindow elements are included. Full-screen windows and windows
// without a readable positive frame stay out.
func (w *focusedWindow) AllWindowsUnfiltered() ([]historyWindow, error) { return w.allWindows(true) }

func (w *focusedWindow) allWindows(unfiltered bool) ([]historyWindow, error) {
	var records *C.RGWindowInfo
	var count C.int
	var buf [512]C.char
	if C.rg_all_windows_open(C.bool(unfiltered), &records, &count, &buf[0], C.int(len(buf))) != 0 {
		return nil, fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	defer C.rg_app_windows_records_free(records)
	windows := make([]*focusedWindow, int(count))
	for i := range windows {
		record := (*C.RGWindowInfo)(unsafe.Add(unsafe.Pointer(records), uintptr(i)*unsafe.Sizeof(*records)))
		windows[i] = &focusedWindow{
			handle:    unsafe.Pointer(record.handle),
			frame:     Rect{float64(record.frame.x), float64(record.frame.y), float64(record.frame.w), float64(record.frame.h)},
			processID: int(record.processID),
		}
	}
	sortByPIDDescending(windows, func(window *focusedWindow) int { return window.processID })
	out := make([]historyWindow, len(windows))
	for i, window := range windows {
		out[i] = window
	}
	return out, nil
}

// freshFrame reads the window's frame now, in top-left coordinates. It is the
// cooperative coordinator's read, which must not use the frame cached at open.
func (w *focusedWindow) freshFrame() (Rect, bool) {
	var out C.RGRect
	rc := C.rg_focused_frame(w.handle, &out)
	runtime.KeepAlive(w)
	if rc != 0 {
		return Rect{}, false
	}
	return rectFromNative(out), true
}

// writeFrame sets the frame in upstream's setFrame order: size, then position and
// size. Each write is a separate AX call, and neither is verified, as upstream's
// neighbour writes are not.
func (w *focusedWindow) writeFrame(frame Rect) error {
	c := C.RGRect{x: C.double(frame.X), y: C.double(frame.Y), w: C.double(frame.Width), h: C.double(frame.Height)}
	var buf [512]C.char
	restore := C.bool(enhancedUIRestoreFor(w.processID))
	if C.rg_focused_set_frame(w.handle, c, C.bool(false), restore, &buf[0], C.int(len(buf))) != 0 {
		runtime.KeepAlive(w)
		return fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	rc := C.rg_focused_set_frame(w.handle, c, C.bool(true), restore, &buf[0], C.int(len(buf)))
	runtime.KeepAlive(w)
	if rc != 0 {
		return fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	return nil
}

// windowID is the window's identifier, as upstream's getWindowId resolves it: the
// CGWindowID when macOS vends one, else the CG window with the same process and frame,
// else a derived stand-in from the element's hash. The false result means none. The
// frame is read fresh, and the on-screen list is read, only when the real ID is missing.
func (w *focusedWindow) windowID() (uint32, bool) {
	var id C.uint32_t
	rc := C.rg_window_id(w.handle, &id)
	runtime.KeepAlive(w)
	if rc == 0 {
		return uint32(id), true
	}
	frame, hasFrame := w.freshFrame()
	if !hasFrame {
		frame = w.Frame()
		hasFrame = !frame.isNull()
	}
	hash, hasHash := elementHash(w.handle)
	runtime.KeepAlive(w)
	return resolveWindowID(0, false, w.processID, frame, hasFrame, onScreenSpaceRecords, hash, hasHash)
}

// elementHash is CFHash of a retained Accessibility window handle.
func elementHash(handle unsafe.Pointer) (uint64, bool) {
	var h C.uint64_t
	if C.rg_element_hash(handle, &h) != 0 {
		return 0, false
	}
	return uint64(h), true
}

// onScreenSpaceRecords is the on-screen window list as space records, nil when the
// list is unavailable.
func onScreenSpaceRecords() []spaceWindowRecord {
	records, _ := visibleSpaceRecords()
	return records
}

// traits reads the resizability, minimum size and system-dialog role of the
// window. A failed read counts the window as resizable, as upstream does.
func (w *focusedWindow) traits() coopWindowTraits {
	var t C.RGWindowTraits
	rc := C.rg_window_traits(w.handle, &t)
	runtime.KeepAlive(w)
	if rc != 0 {
		return coopWindowTraits{resizable: true}
	}
	return nativeWindowTraits(t)
}

// WindowTraits reports the traits the fixed-size mover reads before a write, as
// upstream reads isResizable() and isSystemDialog when it picks the mover chain. A
// failed read counts the window as resizable and not a dialog.
func (w *focusedWindow) WindowTraits() windowTraits {
	t := w.traits()
	return windowTraits{resizable: t.resizable, systemDialog: t.systemDialog}
}

func nativeWindowTraits(t C.RGWindowTraits) coopWindowTraits {
	out := coopWindowTraits{resizable: bool(t.resizable), systemDialog: bool(t.systemDialog)}
	if bool(t.hasMinimumSize) {
		out.minimumSize = &coopSize{Width: float64(t.minWidth), Height: float64(t.minHeight)}
	}
	return out
}

// darwinCooperativeWindows enumerates the windows the cooperative coordinator
// works over. Every record is wrapped in a focusedWindow, which owns its handle.
type darwinCooperativeWindows struct{}

func newCooperativeWindowsNative() coopWindowSource { return darwinCooperativeWindows{} }

func (darwinCooperativeWindows) Windows() ([]coopLiveWindow, error) {
	var records *C.RGCoopWindow
	var count C.int
	var buf [512]C.char
	if C.rg_coop_windows_open(&records, &count, &buf[0], C.int(len(buf))) != 0 {
		return nil, fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	defer C.rg_coop_windows_free(records)
	out := make([]coopLiveWindow, int(count))
	inputs := make([]windowIDInput, int(count))
	for i := range out {
		record := (*C.RGCoopWindow)(unsafe.Add(unsafe.Pointer(records), uintptr(i)*unsafe.Sizeof(*records)))
		traits := nativeWindowTraits(record.traits)
		frame := rectFromNative(record.frame)
		handle := unsafe.Pointer(record.handle)
		hash, hasHash := elementHash(handle)
		out[i] = coopLiveWindow{
			ID:          uint32(record.windowID),
			Frame:       frame,
			Resizable:   traits.resizable,
			MinimumSize: traits.minimumSize,
			Window: &focusedWindow{
				handle:    handle,
				frame:     frame,
				processID: int(record.processID),
			},
		}
		inputs[i] = windowIDInput{ID: out[i].ID, PID: int(record.processID), Frame: frame, Hash: hash, HasHash: hasHash}
	}
	// A window whose CGWindowID is unavailable takes the same chain as windowID, with one
	// shared on-screen list read for the whole enumeration.
	ids := resolveWindowIDs(inputs, onScreenSpaceRecords)
	for i := range out {
		out[i].ID = ids[i]
	}
	return out, nil
}

// BringToFront brings the window to the front as upstream's bringToFront does: it
// is set as its application's main window and the application is activated when it
// is not already active. See frontBringableWindow.
func (w *focusedWindow) BringToFront() error {
	var buf [512]C.char
	rc := C.rg_window_bring_to_front(w.handle, &buf[0], C.int(len(buf)))
	runtime.KeepAlive(w)
	if rc != 0 {
		return fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	return nil
}

// ProcessIdentifier is the process that owns the window, for the new window log line.
func (w *focusedWindow) ProcessIdentifier() int { return w.processID }

func (w *focusedWindow) Same(other historyWindow) bool {
	o, ok := other.(*focusedWindow)
	return ok && bool(C.rg_focused_equal(w.handle, o.handle))
}
func (w *focusedWindow) Apply(target Rect) error { _, err := w.ApplyAchieved(target); return err }

// ApplyAchieved writes target and returns the frame the window reached, read back
// after the write. A write the application constrained returns that frame in a
// *constrainedPlacementError.
func (w *focusedWindow) ApplyAchieved(target Rect) (Rect, error) {
	return w.ApplyAchievedOrdered(target, true)
}

// ApplyAchievedOrdered is ApplyAchieved with the write order chosen by the caller:
// sizeFirst resizes before moving, and otherwise the window moves before it resizes.
func (w *focusedWindow) ApplyAchievedOrdered(target Rect, sizeFirst bool) (Rect, error) {
	achieved, err := applyNativeWindow(w.handle, w.processID, target, sizeFirst)
	runtime.KeepAlive(w)
	return achieved, err
}

func applyNativeWindow(handle unsafe.Pointer, processID int, target Rect, sizeFirst bool) (Rect, error) {
	c := C.RGRect{x: C.double(target.X), y: C.double(target.Y), w: C.double(target.Width), h: C.double(target.Height)}
	var actual C.RGRect
	var buf [512]C.char
	rc := C.rg_focused_apply(handle, c, C.bool(enhancedUIRestoreFor(processID)), C.bool(sizeFirst), &actual, &buf[0], C.int(len(buf)))
	achieved := Rect{float64(actual.x), float64(actual.y), float64(actual.w), float64(actual.h)}
	switch rc {
	case 0:
		return achieved, nil
	case -2:
		return achieved, &constrainedPlacementError{
			Requested: target,
			Actual:    achieved,
			msg:       C.GoString(&buf[0]),
		}
	default:
		return target, fmt.Errorf("%s", C.GoString(&buf[0]))
	}
}

type darwinHotkeys struct{ shortcuts []Shortcut }

func newHotkeySource(shortcuts []Shortcut) hotkeySource {
	copied := make([]Shortcut, len(shortcuts))
	for i, s := range shortcuts {
		copied[i] = Shortcut{Key: s.Key, Action: s.Action, Actions: append([]string(nil), s.Actions...), Modifiers: append([]string(nil), s.Modifiers...)}
	}
	return &darwinHotkeys{shortcuts: copied}
}
func (h *darwinHotkeys) Start() error {
	return h.StartWithShortcuts(h.shortcuts)
}

// StartWithShortcuts registers the keyboard shortcuts of shortcuts with Carbon. The
// mouse-button shortcuts are left to the native tap. A set with no keyboard shortcut
// registers nothing, which still lets the listener pump the event loop for the tap.
func (h *darwinHotkeys) StartWithShortcuts(shortcuts []Shortcut) error {
	validated, err := carbonRegistrationSet(shortcuts)
	if err != nil {
		return err
	}
	if len(validated) == 0 {
		h.shortcuts = nil
		return nil
	}
	keys, mods := carbonShortcutValues(validated)
	keyPtr := (*C.uint)(unsafe.Pointer(&keys[0]))
	modPtr := (*C.uint)(unsafe.Pointer(&mods[0]))
	var buf [512]C.char
	if C.rg_hotkeys_start(keyPtr, modPtr, C.int(len(keys)), &buf[0], C.int(len(buf))) != 0 {
		runtime.KeepAlive(keys)
		runtime.KeepAlive(mods)
		code := diagnosticRegistration
		if !accessibilityTrusted() {
			code = diagnosticAccessibility
		}
		return &classifiedDiagnosticError{code, errors.New(C.GoString(&buf[0]))}
	}
	runtime.KeepAlive(keys)
	runtime.KeepAlive(mods)
	h.shortcuts = validated
	return nil
}
func (h *darwinHotkeys) Next(timeout time.Duration) (Shortcut, error) {
	ms := int(timeout / time.Millisecond)
	if ms < 1 {
		ms = 1
	}
	code := int(C.rg_hotkeys_next(C.int(ms)))
	if code == 0 {
		return Shortcut{}, nil
	}
	if code < 0 {
		return Shortcut{}, fmt.Errorf("Carbon event pump failed (OSStatus %d)", code)
	}
	if code > len(h.shortcuts) {
		return Shortcut{}, fmt.Errorf("Carbon returned unknown shortcut index %d", code)
	}
	shortcut := h.shortcuts[code-1]
	shortcut.Modifiers = append([]string(nil), shortcut.Modifiers...)
	shortcut.Actions = append([]string(nil), shortcut.Actions...)
	return shortcut, nil
}
func (*darwinHotkeys) Stop() error {
	var buf [512]C.char
	if C.rg_hotkeys_stop(&buf[0], C.int(len(buf))) != 0 {
		return fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	return nil
}

// darwinTitleBar is the title bar double-click source backed by the native tap
// and Accessibility hit test.
type darwinTitleBar struct{}

func newTitleBarNative() titleBarNative { return darwinTitleBar{} }

func (darwinTitleBar) Start() error {
	var buf [512]C.char
	if C.rg_titlebar_start(&buf[0], C.int(len(buf))) != 0 {
		return fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	return nil
}

func (darwinTitleBar) Stop() { C.rg_titlebar_stop() }

func (darwinTitleBar) Take() (Point, bool) {
	var x, y C.double
	if C.rg_titlebar_take(&x, &y) == 0 {
		return Point{}, false
	}
	return Point{X: float64(x), Y: float64(y)}, true
}

func (darwinTitleBar) TakeMouseDown() (Point, bool) {
	var x, y C.double
	if C.rg_titlebar_take_mouse_down(&x, &y) == 0 {
		return Point{}, false
	}
	return Point{X: float64(x), Y: float64(y)}, true
}

func (darwinTitleBar) TakeSequenceReset() bool { return C.rg_titlebar_take_reset() != 0 }

// TakeTabButtonChange converts the native age of the pending tab-button change
// into the time it was reported.
func (darwinTitleBar) TakeTabButtonChange() (time.Time, bool) {
	var age C.double
	if C.rg_title_bar_take_tab_change(&age) == 0 {
		return time.Time{}, false
	}
	return time.Now().Add(-time.Duration(float64(age) * float64(time.Second))), true
}

func (darwinTitleBar) SettleClick() { C.rg_title_bar_settle_click() }

func (darwinTitleBar) Hit(at Point) (titleBarHit, error) {
	var out C.RGTitleBarHit
	var handle unsafe.Pointer
	var bundleID [512]C.char
	var bundleIDAvailable C.bool
	var processID C.int
	var buf [512]C.char
	if C.rg_titlebar_hit(C.double(at.X), C.double(at.Y), &out, &handle, &bundleID[0], C.int(len(bundleID)), &bundleIDAvailable, &processID, &buf[0], C.int(len(buf))) != 0 {
		return titleBarHit{}, fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	rect := func(r C.RGRect) Rect { return Rect{float64(r.x), float64(r.y), float64(r.w), float64(r.h)} }
	return titleBarHit{
		Window:            &focusedWindow{handle: handle, bundleID: C.GoString(&bundleID[0]), bundleIDAvailable: bool(bundleIDAvailable), processID: int(processID)},
		TitleBar:          rect(out.titleBar),
		HasTitleBar:       bool(out.hasTitleBar),
		Toolbar:           rect(out.toolbar),
		HasToolbar:        bool(out.hasToolbar),
		IsWindow:          bool(out.isWindow),
		IsToolbar:         bool(out.isToolbar),
		IsGroup:           bool(out.isGroup),
		IsTabGroup:        bool(out.isTabGroup),
		IsStaticText:      bool(out.isStaticText),
		IsTitleBarSpacer:  bool(out.isTitleBarSpacer),
		IsTabButton:       bool(out.isTabButton),
		BundleID:          C.GoString(&bundleID[0]),
		BundleIDAvailable: bool(bundleIDAvailable),
	}, nil
}

func (darwinTitleBar) SystemDoubleClickActionNone() bool {
	return C.rg_system_double_click_action_none() != 0
}

// darwinMenuBar is the menu bar status item backed by the native NSStatusItem.
type darwinMenuBar struct{}

func newMenuBarNative() menuBarNative { return darwinMenuBar{} }

// statusMenuPresenter decides what the status menu shows when it opens. The native
// menu calls it on the main thread, so it is kept here rather than in the controller.
var statusMenuPresenter func(menuOpenInput) menuPresentation

func (darwinMenuBar) SetPresenter(present func(menuOpenInput) menuPresentation) {
	statusMenuPresenter = present
}

//export rg_status_present
func rg_status_present(root, focused C.bool, focusedWindowID C.uint32_t, bundleID *C.char, bundleIDAvailable C.bool, appName *C.char, screenCount C.int, items *C.RGMenuPresentationItem, itemCap C.int, actionEnabled, hideDisplayMoves, showKeyEquivalents *C.bool) C.int {
	input := menuOpenInput{
		Root:              bool(root),
		Focused:           bool(focused),
		FocusedWindowID:   uint32(focusedWindowID),
		BundleIDAvailable: bool(bundleIDAvailable),
		ScreenCount:       int(screenCount),
	}
	if bundleID != nil {
		input.BundleID = C.GoString(bundleID)
	}
	if appName != nil {
		input.AppName = C.GoString(appName)
	}
	presentation := menuPresentation{ActionEnabled: input.Focused}
	if statusMenuPresenter != nil {
		presentation = statusMenuPresenter(input)
	}
	if actionEnabled != nil {
		*actionEnabled = C.bool(presentation.ActionEnabled)
	}
	if hideDisplayMoves != nil {
		*hideDisplayMoves = C.bool(presentation.HideDisplayMoves)
	}
	if showKeyEquivalents != nil {
		*showKeyEquivalents = C.bool(presentation.ShowKeyEquivalents)
	}
	if items == nil || itemCap <= 0 {
		return 0
	}
	out := unsafe.Slice(items, int(itemCap))
	count := 0
	for _, item := range presentation.Items {
		if count == len(out) {
			break
		}
		cItem := &out[count]
		*cItem = C.RGMenuPresentationItem{
			tag:         C.int(item.Tag),
			hidden:      C.bool(item.Hidden),
			enabled:     C.bool(item.Enabled),
			state:       C.int(item.State),
			hasTitle:    C.bool(item.HasTitle),
			hasBundleID: C.bool(item.HasBundleID),
			windowID:    C.uint32_t(item.WindowID),
		}
		setCBuffer(cItem.title[:], item.Title)
		setCBuffer(cItem.bundleID[:], item.BundleID)
		count++
	}
	return C.int(count)
}

// setCBuffer writes value and its terminator into dst, truncating to its length
// between characters.
func setCBuffer(dst []C.char, value string) {
	if len(dst) == 0 {
		return
	}
	value = utf8Prefix(value, len(dst)-1)
	for i := 0; i < len(value); i++ {
		dst[i] = C.char(value[i])
	}
	dst[len(value)] = 0
}

func (darwinMenuBar) Start() error {
	var buf [512]C.char
	if C.rg_status_start(&buf[0], C.int(len(buf))) != 0 {
		return errors.New(C.GoString(&buf[0]))
	}
	return nil
}

func (darwinMenuBar) Stop() { C.rg_status_stop() }

func (darwinMenuBar) SetMenu(entries []menuEntry) {
	if len(entries) == 0 {
		C.rg_status_set_menu(nil, 0)
		return
	}
	// The C strings are freed after the call, which copies them into the menu.
	var allocated []unsafe.Pointer
	defer func() {
		for _, p := range allocated {
			C.free(p)
		}
	}()
	cEntries := make([]C.RGMenuEntry, len(entries))
	for i, e := range entries {
		title := C.CString(e.Title)
		key := C.CString(e.KeyEquivalent)
		allocated = append(allocated, unsafe.Pointer(title), unsafe.Pointer(key))
		var image unsafe.Pointer
		var imageLen C.int
		if data := menuImageData(e.Image); len(data) > 0 {
			image = C.CBytes(data)
			imageLen = C.int(len(data))
			allocated = append(allocated, image)
		}
		cEntries[i] = C.RGMenuEntry{
			kind:          C.int(e.Kind),
			tag:           C.int(e.Tag),
			title:         title,
			hidden:        C.bool(e.Hidden),
			disabled:      C.bool(e.Disabled),
			keyEquivalent: key,
			modifierMask:  C.ulonglong(e.ModifierMask),
			image:         image,
			imageLen:      imageLen,
		}
	}
	C.rg_status_set_menu(&cEntries[0], C.int(len(cEntries)))
}

// ClickButton opens the menu as a click on the item does, and returns when it closes.
func (darwinMenuBar) ClickButton() { C.rg_status_click() }

// TakeRemoved reports once that the user removed the item from the menu bar.
func (darwinMenuBar) TakeRemoved() bool { return C.rg_status_take_removed() != 0 }

// darwinSettingsWindow is the settings window (settings_window.go) backed by an
// AppKit window in native_darwin.m.
type darwinSettingsWindow struct{}

func newSettingsWindowNative() settingsWindowNative { return darwinSettingsWindow{} }

func (darwinSettingsWindow) Show(model []byte) error {
	cModel := C.CString(string(model))
	defer C.free(unsafe.Pointer(cModel))
	var buf [256]C.char
	if C.rg_settings_show(cModel, &buf[0], C.int(len(buf))) != 0 {
		return errors.New(C.GoString(&buf[0]))
	}
	return nil
}

func (darwinSettingsWindow) Update(model []byte) {
	cModel := C.CString(string(model))
	defer C.free(unsafe.Pointer(cModel))
	C.rg_settings_update(cModel)
}

// Take returns the oldest queued change whole. A value such as an import or
// export path can be longer than the first buffers, so they grow to the sizes
// the native side reports.
func (darwinSettingsWindow) Take() (settingsWindowChange, bool) {
	id := make([]C.char, 128)
	value := make([]C.char, 256)
	for {
		var idNeeded, valueNeeded C.int
		switch C.rg_settings_take(&id[0], C.int(len(id)), &value[0], C.int(len(value)), &idNeeded, &valueNeeded) {
		case 1:
			return settingsWindowChange{ID: C.GoString(&id[0]), Value: C.GoString(&value[0])}, true
		case -1:
			id = make([]C.char, max(len(id), int(idNeeded)))
			value = make([]C.char, max(len(value), int(valueNeeded)))
		default:
			return settingsWindowChange{}, false
		}
	}
}

func (darwinSettingsWindow) Close() { C.rg_settings_close() }

// settingsWindowKeyLoop returns the labels of the views Tab visits in the open
// settings window, in order. It is a test hook.
func settingsWindowKeyLoop() []string {
	buf := make([]C.char, 16384)
	if C.rg_settings_key_loop(&buf[0], C.int(len(buf))) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(C.GoString(&buf[0]), "\n"), "\n")
}

// settingsWindowSendKey gives the settings window a key-down, in this process only,
// and reports whether the window handled it. flags is an NSEventModifierFlags mask. It
// is a test hook.
func settingsWindowSendKey(keyCode int, flags uint, chars string) bool {
	cChars := C.CString(chars)
	defer C.free(unsafe.Pointer(cChars))
	return C.rg_settings_send_key(C.int(keyCode), C.ulong(flags), cChars) != 0
}

// settingsWindowVisible and settingsWindowTitle read the open window. They are test hooks.
func settingsWindowVisible() bool { return C.rg_settings_is_visible() != 0 }

// settingsWindowPressFocused clicks the focused button, such as a shortcut recorder.
// It is a test hook.
func settingsWindowPressFocused() bool { return C.rg_settings_press_focused() != 0 }

// settingsWindowQueueForTest queues a change as a settings control would. It is a
// test hook and needs no open window.
func settingsWindowQueueForTest(id, value string) {
	cID := C.CString(id)
	defer C.free(unsafe.Pointer(cID))
	cValue := C.CString(value)
	defer C.free(unsafe.Pointer(cValue))
	C.rg_settings_queue_for_test(cID, cValue)
}

func settingsWindowCurrentTitle() string {
	var buf [256]C.char
	C.rg_settings_title(&buf[0], C.int(len(buf)))
	return C.GoString(&buf[0])
}

// The rest are test hooks for the shortcut recorders. settingsWindowSetQuiet makes
// Show leave the process inactive and the window behind others.
func settingsWindowSetQuiet(quiet bool) {
	var v C.int
	if quiet {
		v = 1
	}
	C.rg_settings_set_quiet(v)
}

func settingsWindowAppActive() bool { return C.rg_settings_app_active() != 0 }

// settingsWindowDeliverKey sends the window a key-down, or with down false a
// flags-changed event, in this process only. It returns 1 when the key-equivalent
// path took it, 2 when it went to sendEvent:, and 0 without a window.
func settingsWindowDeliverKey(down bool, keyCode int, flags uint, chars string, repeat bool) int {
	cChars := C.CString(chars)
	defer C.free(unsafe.Pointer(cChars))
	var cDown, cRepeat C.int
	if down {
		cDown = 1
	}
	if repeat {
		cRepeat = 1
	}
	return int(C.rg_settings_deliver_key(cDown, C.int(keyCode), C.ulong(flags), cChars, cRepeat))
}

// settingsWindowClick clicks the recorder with id, or the window background when id
// is "".
func settingsWindowClick(id string) bool {
	cID := C.CString(id)
	defer C.free(unsafe.Pointer(cID))
	return C.rg_settings_click(cID) != 0
}

// settingsWindowRow reads a recorder row. ok is false when there is no such recorder.
func settingsWindowRow(id string) (title, note string, recording, ok bool) {
	cID := C.CString(id)
	defer C.free(unsafe.Pointer(cID))
	var cTitle, cNote [512]C.char
	state := C.rg_settings_row(cID, &cTitle[0], C.int(len(cTitle)), &cNote[0], C.int(len(cNote)))
	return C.GoString(&cTitle[0]), C.GoString(&cNote[0]), state == 1, state >= 0
}

func settingsWindowResignKey() { C.rg_settings_resign_key() }

// openFileWithDefaultApp opens path with its default application (Finder's open).
func openFileWithDefaultApp(path string) error {
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))
	switch C.rg_open_file(cPath) {
	case -1:
		return fmt.Errorf("could not open %q: the path is not valid UTF-8", path)
	case 0:
		return fmt.Errorf("could not open %s", path)
	}
	return nil
}

func (darwinMenuBar) Take() (menuBarClick, bool) {
	var tag C.int
	var bundleID [512]C.char
	var windowID C.uint32_t
	if C.rg_status_take(&tag, &bundleID[0], C.int(len(bundleID)), &windowID) == 0 {
		return menuBarClick{}, false
	}
	return menuBarClick{Tag: int(tag), BundleID: C.GoString(&bundleID[0]), WindowID: stackWindowID(windowID)}, true
}

// accessibilityTrusted reports whether the process is trusted for Accessibility.
func accessibilityTrusted() bool { return C.rg_accessibility_trusted() != 0 }

// promptAccessibility shows the system Accessibility prompt. The onboarding wait
// calls it once, when the listener starts without access.
func promptAccessibility() { C.rg_accessibility_prompt() }

// openAccessibilitySettings opens System Settings at Privacy & Security > Accessibility.
func openAccessibilitySettings() error {
	if C.rg_open_accessibility_settings() == 0 {
		return errors.New("could not open System Settings")
	}
	return nil
}

// pumpEvents runs the application event loop for up to d, so the status menu stays
// responsive while the onboarding waits.
func pumpEvents(d time.Duration) { C.rg_pump_events(C.int(d / time.Millisecond)) }

// darwinGreenButton is the green button override backed by the active native tap.
type darwinGreenButton struct{}

func newGreenButtonNative() greenButtonNative { return darwinGreenButton{} }

func (darwinGreenButton) Start() error {
	var buf [512]C.char
	if C.rg_green_button_start(&buf[0], C.int(len(buf))) != 0 {
		return fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	return nil
}

func (darwinGreenButton) Stop() { C.rg_green_button_stop() }

// Take returns the pending clicked window, which the caller closes, with the
// frame read when the click completed.
func (darwinGreenButton) Take() (historyWindow, bool) {
	var out C.RGRect
	var handle unsafe.Pointer
	var bundleID [512]C.char
	var bundleIDAvailable C.bool
	var processID C.int
	if C.rg_green_button_take(&out, &handle, &bundleID[0], C.int(len(bundleID)), &bundleIDAvailable, &processID) == 0 {
		return nil, false
	}
	return &focusedWindow{
		handle:            handle,
		frame:             Rect{float64(out.x), float64(out.y), float64(out.w), float64(out.h)},
		bundleID:          C.GoString(&bundleID[0]),
		bundleIDAvailable: bool(bundleIDAvailable),
		processID:         int(processID),
	}, true
}

// darwinAppActivation is the disabledApps observer of workspace activations.
type darwinAppActivation struct{}

func newAppActivationNative() appActivationNative { return darwinAppActivation{} }

func (darwinAppActivation) Start() error {
	C.rg_app_activation_start()
	return nil
}

func (darwinAppActivation) Stop() { C.rg_app_activation_stop() }

func (darwinAppActivation) Take() (appIdentity, bool) {
	var bundleID [512]C.char
	var available C.bool
	if !bool(C.rg_app_activation_take(&bundleID[0], C.int(len(bundleID)), &available)) {
		return appIdentity{}, false
	}
	if !bool(available) {
		return appIdentity{}, true
	}
	return appIdentity{bundleID: C.GoString(&bundleID[0]), available: true}, true
}

// darwinNewWindow is the new window action source backed by the native observer
// thread and the Accessibility window-created notification.
type darwinNewWindow struct{}

func newNewWindowNative() newWindowNative { return darwinNewWindow{} }

func (darwinNewWindow) Start() error {
	var buf [512]C.char
	if C.rg_new_window_start(&buf[0], C.int(len(buf))) != 0 {
		return fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	return nil
}

func (darwinNewWindow) Stop() { C.rg_new_window_stop() }

// RunningApps reads the regular running applications, growing its buffer when
// more applications run than it holds.
func (darwinNewWindow) RunningApps() []newWindowApp {
	capacity := 64
	for {
		pids := make([]C.int, capacity)
		finished := make([]C.bool, capacity)
		n := int(C.rg_running_regular_apps(&pids[0], &finished[0], C.int(capacity)))
		if n <= capacity {
			apps := make([]newWindowApp, n)
			for i := range apps {
				apps[i] = newWindowApp{PID: int(pids[i]), Finished: bool(finished[i])}
			}
			return apps
		}
		capacity = n
	}
}

func (darwinNewWindow) Observe(pid int) int {
	return int(C.rg_new_window_observe(C.int(pid)))
}

func (darwinNewWindow) Unobserve(pid int) { C.rg_new_window_unobserve(C.int(pid)) }

func (darwinNewWindow) EnqueueExisting(pid int) error {
	if C.rg_app_existing_windows_enqueue(C.int(pid)) != 0 {
		return fmt.Errorf("the application's window list is unavailable")
	}
	return nil
}

//export rg_new_window_probe
func rg_new_window_probe(handle unsafe.Pointer, frame *C.RGRect) C.bool {
	role := C.rg_new_window_read_role(handle)
	return C.bool(newWindowEligible(bool(role.window), bool(role.standard), bool(role.sheet),
		func() bool { return bool(C.rg_new_window_is_minimized(handle)) },
		func() bool {
			var full C.bool
			return C.rg_window_fullscreen_read(handle, &full) == 0 && bool(full)
		},
		func() bool { return C.rg_focused_frame(handle, frame) == 0 },
	))
}

// TakeWorkspaceEvents drains the native workspace queue in batches until it is
// empty, keeping the arrival order.
func (darwinNewWindow) TakeWorkspaceEvents() []newWindowWorkspaceEvent {
	var buf [32]C.RGWorkspaceEvent
	var events []newWindowWorkspaceEvent
	for {
		n := int(C.rg_new_window_take_workspace_events(&buf[0], C.int(len(buf))))
		for _, e := range buf[:n] {
			var kind newWindowWorkspaceKind
			switch int(e.kind) {
			case int(C.RG_WORKSPACE_LAUNCH):
				kind = workspaceLaunch
			case int(C.RG_WORKSPACE_ACTIVATE):
				kind = workspaceActivate
			case int(C.RG_WORKSPACE_TERMINATE):
				kind = workspaceTerminate
			default:
				continue
			}
			events = append(events, newWindowWorkspaceEvent{Kind: kind, PID: int(e.pid), Regular: bool(e.regular)})
		}
		if n < len(buf) {
			return events
		}
	}
}

// Take returns the applied window, which the caller owns, when the verdict is
// to place it. A rejected window is released by the native side.
func (darwinNewWindow) Take(minAge time.Duration) (historyWindow, bool, bool) {
	var out C.RGRect
	var handle unsafe.Pointer
	var bundleID [512]C.char
	var bundleIDAvailable C.bool
	var processID, verdict C.int
	if C.rg_new_window_take(C.double(minAge.Seconds()), &out, &handle, &bundleID[0], C.int(len(bundleID)), &bundleIDAvailable, &processID, &verdict) == 0 {
		return nil, false, false
	}
	if verdict == 0 {
		return nil, false, true
	}
	return &focusedWindow{
		handle:            handle,
		frame:             Rect{float64(out.x), float64(out.y), float64(out.w), float64(out.h)},
		bundleID:          C.GoString(&bundleID[0]),
		bundleIDAvailable: bool(bundleIDAvailable),
		processID:         int(processID),
	}, true, true
}

// darwinStackCycle is the window list and raise source of cycle-stacked-windows.
type darwinStackCycle struct{}

func newStackCycleNative() stackCycleNative { return darwinStackCycle{} }

// Windows lists the on-screen normal windows of the other applications, front to back.
func (darwinStackCycle) Windows() ([]stackCycleWindow, error) {
	var records *C.RGStackWindow
	var count C.int
	var buf [512]C.char
	if C.rg_stack_windows(&records, &count, &buf[0], C.int(len(buf))) != 0 {
		return nil, fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	defer C.rg_stack_windows_free(records)
	windows := make([]stackCycleWindow, int(count))
	for i := range windows {
		record := (*C.RGStackWindow)(unsafe.Add(unsafe.Pointer(records), uintptr(i)*unsafe.Sizeof(*records)))
		windows[i] = stackCycleWindow{
			ID:    stackWindowID(record.id),
			PID:   int(record.pid),
			Frame: Rect{float64(record.frame.x), float64(record.frame.y), float64(record.frame.w), float64(record.frame.h)},
		}
	}
	return windows, nil
}

// WindowID returns the identifier of an Accessibility window opened by this
// package: its CGWindowID, or the derived stand-in when macOS vends none. The window
// is not retained or released here.
func (darwinStackCycle) WindowID(w historyWindow) (stackWindowID, error) {
	fw, ok := w.(*focusedWindow)
	if !ok {
		return 0, fmt.Errorf("focused window identifier is unavailable")
	}
	id, ok := fw.windowID()
	if !ok {
		return 0, fmt.Errorf("focused window identifier is unavailable")
	}
	return stackWindowID(id), nil
}

// Raise raises the stacked window and activates its application when the
// frontmost application is one of cyclePIDs.
func (darwinStackCycle) Raise(pid int, id stackWindowID, cyclePIDs []int) error {
	pids := make([]C.int, len(cyclePIDs))
	for i, p := range cyclePIDs {
		pids[i] = C.int(p)
	}
	var first *C.int
	if len(pids) > 0 {
		first = &pids[0]
	}
	var buf [512]C.char
	if C.rg_stack_raise(C.int(pid), C.uint32_t(id), first, C.int(len(pids)), &buf[0], C.int(len(buf))) != 0 {
		return fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	return nil
}

// darwinTodo finds the Todo application's windows through the same Accessibility
// enumeration the other window actions use.
type darwinTodo struct{}

func newTodoNative() todoNative { return darwinTodo{} }

// TodoWindows finds the first running application with bundleID and lists its
// windows. It returns no windows when the application is not running.
func (darwinTodo) TodoWindows(bundleID string) ([]historyWindow, error) {
	if bundleID == "" || len(bundleID) >= 512 {
		return nil, fmt.Errorf("todoApplication %q is not a usable bundle identifier", bundleID)
	}
	var cBundle [512]C.char
	for i := 0; i < len(bundleID); i++ {
		cBundle[i] = C.char(bundleID[i])
	}
	var pid C.int
	switch C.rg_running_app_pid(&cBundle[0], &pid) {
	case 1:
	case 0:
		return nil, nil
	default:
		return nil, fmt.Errorf("todo application %s could not be looked up", bundleID)
	}
	app := &focusedWindow{processID: int(pid), bundleID: bundleID, bundleIDAvailable: true}
	return app.ApplicationWindows()
}

// WindowID returns the CGWindowID of an Accessibility window, as the stacked-window
// cycle reads it.
func (darwinTodo) WindowID(w historyWindow) (stackWindowID, error) {
	return darwinStackCycle{}.WindowID(w)
}

// darwinSnapTap is the drag snapping tap and the window access that the drag
// controller needs. It is stateless: the tap and its ring live in native_darwin.m.
type darwinSnapTap struct{}

func newSnapTapNative() snapTapNative { return darwinSnapTap{} }

func snapEventClock() float64 { return float64(C.rg_snap_event_clock()) }

func (darwinSnapTap) Start(mc snapMissionControl) error {
	var buf [512]C.char
	if C.rg_snap_start(C.bool(mc.Filter), C.double(mc.AllowedOffscreen), C.int(mc.DisallowedMs), &buf[0], C.int(len(buf))) != 0 {
		return fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	return nil
}

func (darwinSnapTap) Stop() { C.rg_snap_stop() }

// SetMissionControl changes the running filter's distance and duration in place.
func (darwinSnapTap) SetMissionControl(mc snapMissionControl) {
	C.rg_snap_set_mc_params(C.double(mc.AllowedOffscreen), C.int(mc.DisallowedMs))
}

// nativeMCFilterReset sets the drag filter's parameters and clears its state, for
// the parity test. No tap is involved.
func nativeMCFilterReset(allowedOffscreen float64, disallowedMs int) {
	C.rg_mc_filter_reset(C.double(allowedOffscreen), C.int(disallowedMs))
}

// nativeMCFilterStep runs the C copy of the drag filter for one event, for the
// parity test. Kinds other than snapDragUp and snapDragDragged are not filtered.
func nativeMCFilterStep(kind snapDragEventKind, y, deltaY, minY float64, nowMs uint64) (float64, bool) {
	native := C.int(C.RG_SNAP_KEYDOWN)
	switch kind {
	case snapDragUp:
		native = C.RG_SNAP_UP
	case snapDragDragged:
		native = C.RG_SNAP_DRAGGED
	}
	var out C.double
	moved := C.rg_mc_filter_step(native, C.double(y), C.double(deltaY), C.double(minY), C.uint64_t(nowMs), &out)
	return float64(out), moved != 0
}

// Take drains every queued event, oldest first.
func (darwinSnapTap) Take() []snapDragEvent {
	var batch [128]C.RGSnapEvent
	var out []snapDragEvent
	for {
		n := int(C.rg_snap_take(&batch[0], C.int(len(batch))))
		for i := 0; i < n; i++ {
			out = append(out, snapDragEventFromNative(batch[i]))
		}
		if n < len(batch) {
			return out
		}
	}
}

// snapDragEventFromNative converts one recorded event. Kinds the machine does
// not read are returned with an unknown kind, which the machine ignores.
func snapDragEventFromNative(e C.RGSnapEvent) snapDragEvent {
	ev := snapDragEvent{
		Location:      snapPoint{X: float64(e.x), Y: float64(e.y)},
		HasLocation:   bool(e.hasLocation),
		Modifiers:     uint64(e.flags),
		KeyCode:       int(e.keycode),
		Timestamp:     float64(e.timestamp),
		EventWindowID: uint32(e.windowID),
		Kind:          snapDragEventKind(-1),
	}
	switch int(e.kind) {
	case int(C.RG_SNAP_DOWN):
		ev.Kind = snapDragDown
	case int(C.RG_SNAP_UP):
		ev.Kind = snapDragUp
	case int(C.RG_SNAP_DRAGGED):
		ev.Kind = snapDragDragged
	case int(C.RG_SNAP_KEYDOWN):
		ev.Kind = snapDragKeyDown
	}
	return ev
}

// Hit returns the window under at, through windowUnderCursor with the event's
// window identifier. The handle is retained and the caller closes it.
func (darwinSnapTap) Hit(at snapPoint, eventWindowID uint32, opts cursorLookupOptions) (historyWindow, bool) {
	return windowUnderCursor(darwinCursorSource{}, opts, Point(at), eventWindowID)
}

func (darwinSnapTap) CursorLocation() (snapPoint, bool) {
	x, y, ok := cursorLocation()
	return snapPoint{X: x, Y: y}, ok
}

func (darwinSnapTap) ServerFrame(id uint32) (Rect, bool) {
	var out C.RGRect
	if !bool(C.rg_window_server_frame(C.uint32_t(id), &out)) {
		return Rect{}, false
	}
	return rectFromNative(out), true
}

func (darwinSnapTap) WindowID(w historyWindow) (uint32, bool) {
	id, err := darwinStackCycle{}.WindowID(w)
	if err != nil {
		return 0, false
	}
	return uint32(id), true
}

// CurrentFrame reads the Accessibility frame now, not the frame captured at
// enumeration.
func (darwinSnapTap) CurrentFrame(w historyWindow) (Rect, bool) {
	fw, ok := w.(*focusedWindow)
	if !ok {
		return Rect{}, false
	}
	var out C.RGRect
	rc := C.rg_focused_frame(fw.handle, &out)
	runtime.KeepAlive(fw)
	if rc != 0 {
		return Rect{}, false
	}
	return rectFromNative(out), true
}

func (darwinSnapTap) SetFrame(w historyWindow, frame Rect, adjustPosition bool) error {
	fw, ok := w.(*focusedWindow)
	if !ok {
		return fmt.Errorf("window move is unavailable for this window")
	}
	c := C.RGRect{x: C.double(frame.X), y: C.double(frame.Y), w: C.double(frame.Width), h: C.double(frame.Height)}
	var buf [512]C.char
	rc := C.rg_focused_set_frame(fw.handle, c, C.bool(adjustPosition), C.bool(enhancedUIRestoreFor(fw.processID)), &buf[0], C.int(len(buf)))
	runtime.KeepAlive(fw)
	if rc != 0 {
		return fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	return nil
}

// Retain returns a second handle to the same window, which the caller closes.
func (darwinSnapTap) Retain(w historyWindow) (historyWindow, bool) {
	fw, ok := w.(*focusedWindow)
	if !ok || fw.handle == nil {
		return nil, false
	}
	handle := C.rg_focused_retain(fw.handle)
	runtime.KeepAlive(fw)
	return &focusedWindow{handle: handle, frame: fw.frame, bundleID: fw.bundleID, bundleIDAvailable: fw.bundleIDAvailable, processID: fw.processID}, true
}

// FocusedWindowFullScreen reads the full-screen state and frame of the focused
// window of the frontmost application. The drag gate reads it at a mouse-down.
func (darwinSnapTap) FocusedWindowFullScreen() (bool, Rect, bool) {
	var full C.bool
	var out C.RGRect
	if C.rg_focused_fullscreen(&full, &out) != 0 {
		return false, Rect{}, false
	}
	return bool(full), rectFromNative(out), true
}

// Refresh wraps the handle in a window whose cached frame is the frame now. The
// old wrapper is dropped without a close, so the handle has one owner.
func (d darwinSnapTap) Refresh(w historyWindow) historyWindow {
	fw, ok := w.(*focusedWindow)
	if !ok {
		return w
	}
	frame, ok := d.CurrentFrame(fw)
	if !ok {
		return w
	}
	return &focusedWindow{handle: fw.handle, frame: frame, bundleID: fw.bundleID, bundleIDAvailable: fw.bundleIDAvailable, processID: fw.processID}
}

// darwinCursorSource is the native surface of the window-under-cursor lookup. It
// holds no state: each call reads the system at the time it runs.
type darwinCursorSource struct{}

func (darwinCursorSource) FrontmostBundleID() (string, bool) { return frontmostBundleID() }

func (darwinCursorSource) FrontmostPID() (int, bool) {
	var pid C.int
	if C.rg_frontmost_pid(&pid) != 0 {
		return 0, false
	}
	return int(pid), true
}

func (darwinCursorSource) WindowList(windowID uint32) []cursorWindowInfo {
	out, _ := listWindowRecords(windowID)
	return out
}

// listWindowRecords reads the CG window list, with the same fields for every
// caller. ok is false when macOS does not supply the list.
func listWindowRecords(windowID uint32) ([]cursorWindowInfo, bool) {
	var records *C.RGListedWindow
	var count C.int
	var buf [512]C.char
	if C.rg_window_list_open(C.uint32_t(windowID), &records, &count, &buf[0], C.int(len(buf))) != 0 {
		return nil, false
	}
	defer C.rg_window_list_free(records)
	out := make([]cursorWindowInfo, int(count))
	for i := range out {
		record := (*C.RGListedWindow)(unsafe.Add(unsafe.Pointer(records), uintptr(i)*unsafe.Sizeof(*records)))
		out[i] = cursorWindowInfo{
			ID:        uint32(record.windowID),
			PID:       int(record.processID),
			Level:     int(record.level),
			Alpha:     float64(record.alpha),
			OwnerName: C.GoString(&record.ownerName[0]),
			Frame:     rectFromNative(record.bounds),
		}
	}
	return out, true
}

// VisibleWindowRecords lists every on-screen window, with no layer filter, as
// upstream's current-Space check does. ok is false when the list is unavailable.
func (w *focusedWindow) VisibleWindowRecords() ([]spaceWindowRecord, bool) {
	return visibleSpaceRecords()
}

// visibleSpaceRecords reads the on-screen window list with no layer filter, front to
// back, as space records. ok is false when the list is unavailable.
func visibleSpaceRecords() ([]spaceWindowRecord, bool) {
	list, ok := listWindowRecords(0)
	if !ok {
		return nil, false
	}
	records := make([]spaceWindowRecord, len(list))
	for i, info := range list {
		records[i] = spaceWindowRecord{id: info.ID, pid: info.PID, frame: info.Frame}
	}
	return records, true
}

// OwnWindowIDs is the drag-snap overlay's window number, when the overlay exists.
func (darwinCursorSource) OwnWindowIDs() []uint32 {
	var id C.uint32_t
	if C.rg_footprint_window_id(&id) == 0 {
		return nil
	}
	return []uint32{uint32(id)}
}

func (darwinCursorSource) ElementWindow(at Point) (cursorWindow, bool) {
	var handle unsafe.Pointer
	var windowID C.uint32_t
	var processID C.int
	var frame C.RGRect
	var buf [512]C.char
	if C.rg_ax_window_at_point(C.double(at.X), C.double(at.Y), &handle, &windowID, &processID, &frame, &buf[0], C.int(len(buf))) != 0 {
		return cursorWindow{}, false
	}
	pid := int(processID)
	bundleID, available := pidBundleID(pid)
	return cursorWindow{
		ID:    uint32(windowID),
		PID:   pid,
		Frame: rectFromNative(frame),
		Window: &focusedWindow{
			handle: handle, frame: rectFromNative(frame), bundleID: bundleID, bundleIDAvailable: available, processID: pid,
		},
	}, true
}

// AppWindows wraps each Accessibility window of the process. Each wrapper owns its
// handle, so the lookup closes the ones it does not choose.
func (darwinCursorSource) AppWindows(pid int) []cursorWindow {
	var records *C.RGPidWindow
	var count C.int
	var buf [512]C.char
	if C.rg_pid_windows_open(C.int(pid), &records, &count, &buf[0], C.int(len(buf))) != 0 {
		return nil
	}
	defer C.rg_pid_windows_free(records)
	bundleID, available := pidBundleID(pid)
	out := make([]cursorWindow, int(count))
	for i := range out {
		record := (*C.RGPidWindow)(unsafe.Add(unsafe.Pointer(records), uintptr(i)*unsafe.Sizeof(*records)))
		frame := rectFromNative(record.frame)
		out[i] = cursorWindow{
			ID:    uint32(record.windowID),
			PID:   pid,
			Frame: frame,
			Window: &focusedWindow{
				handle: unsafe.Pointer(record.handle), frame: frame, bundleID: bundleID, bundleIDAvailable: available, processID: pid,
			},
		}
	}
	return out
}

// pidBundleID is the bundle identifier of a running process, and false when it has
// none or it does not fit the buffer.
func pidBundleID(pid int) (string, bool) {
	var buf [512]C.char
	var available C.bool
	if C.rg_pid_bundle_id(C.int(pid), &buf[0], C.int(len(buf)), &available) != 0 || !bool(available) {
		return "", false
	}
	return C.GoString(&buf[0]), true
}

// enhancedUIRestoreFor reports whether a frame write to a window of processID
// re-enables AXEnhancedUserInterface after the write, when the native write found
// it enabled. The decision is taken here, from the mode and, for automatic only,
// the bundle identifier and the assistive technology flag; the native write does
// the read itself, right before it writes.
func enhancedUIRestoreFor(processID int) bool {
	mode := currentEnhancedUIMode()
	if mode != enhancedUIAutomatic {
		return mode.restoresEnhancedUI("", false)
	}
	bundleID, _ := pidBundleID(processID)
	return mode.restoresEnhancedUI(bundleID, builtInAssistiveTechnologyEnabled())
}

// builtInAssistiveTechnologyEnabled reports whether VoiceOver or Switch Control is on.
func builtInAssistiveTechnologyEnabled() bool { return C.rg_builtin_assistive_enabled() != 0 }

// darwinEnhancedUI is the native surface of the activation policy. It holds no state.
type darwinEnhancedUI struct{}

func newEnhancedUINative() enhancedUIActivationNative { return darwinEnhancedUI{} }

func (darwinEnhancedUI) FrontmostProcess() (int, string, bool) {
	pid, ok := darwinCursorSource{}.FrontmostPID()
	if !ok {
		return 0, "", false
	}
	bundleID, _ := pidBundleID(pid)
	return pid, bundleID, true
}

func (darwinEnhancedUI) AssistiveTechnologyEnabled() bool { return builtInAssistiveTechnologyEnabled() }

func (darwinEnhancedUI) SetEnhancedUI(processID int, enabled bool) error {
	var buf [512]C.char
	if C.rg_enhanced_ui_set(C.int(processID), C.bool(enabled), &buf[0], C.int(len(buf))) != 0 {
		return fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	return nil
}

// darwinFootprint is the drag-snap preview overlay. The panel lives in
// native_darwin.m, so this type holds no state.
type darwinFootprint struct{}

func newSnapFootprintNative() snapFootprintNative { return darwinFootprint{} }

//export rg_footprint_interpolate
func rg_footprint_interpolate(from, target C.RGRect, elapsed C.double, out *C.RGRect) {
	frame := footprintAnimationFrame(rectFromNative(from), rectFromNative(target), float64(elapsed))
	*out = C.RGRect{x: C.double(frame.X), y: C.double(frame.Y), w: C.double(frame.Width), h: C.double(frame.Height)}
}

func (darwinFootprint) Show(frame Rect, p footprintPresentation) {
	var style C.RGFootprintStyle
	style.usesBlur = C.bool(p.UsesBlur)
	style.alpha = C.double(p.Alpha)
	style.fadeIn = C.double(p.FadeInSeconds)
	style.fadeOut = C.double(p.FadeOutSeconds)
	style.animationSeconds = C.double(p.AnimationSeconds)
	start := p.AnimationStart
	style.animationStart = C.RGRect{x: C.double(start.X), y: C.double(start.Y), w: C.double(start.Width), h: C.double(start.Height)}
	style.borderWidth = C.double(p.BorderWidth)
	style.blurAppearance = C.int(p.BlurAppearance)
	for i := range 2 {
		style.fill[i] = footprintColorC(p.Fill[i])
		style.border[i] = footprintColorC(p.Border[i])
		style.shadowOpacity[i] = C.double(p.ShadowOpacity[i])
	}
	C.rg_footprint_show(C.double(frame.X), C.double(frame.Y), C.double(frame.Width), C.double(frame.Height), style)
}

// footprintColorC converts a footprint color to its C form.
func footprintColorC(c footprintRGBA) C.RGFootprintColor {
	return C.RGFootprintColor{red: C.double(c.Red), green: C.double(c.Green), blue: C.double(c.Blue), alpha: C.double(c.Alpha)}
}

// Accessibility reads the display's reduce-motion and reduce-transparency flags.
func (darwinFootprint) Accessibility() footprintAccessibility {
	var reduceMotion, reduceTransparency C.bool
	C.rg_footprint_accessibility(&reduceMotion, &reduceTransparency)
	return footprintAccessibility{ReduceMotion: bool(reduceMotion), ReduceTransparency: bool(reduceTransparency)}
}

func (darwinFootprint) Hold(windowID uint32) bool {
	return bool(C.rg_footprint_hold(C.uint32_t(windowID)))
}

func (darwinFootprint) Hide() { C.rg_footprint_hide() }

func (darwinFootprint) Close() { C.rg_footprint_close() }

// hapticAlignment performs the alignment haptic that upstream plays when a drag
// enters a new snap zone.
func hapticAlignment() { C.rg_haptic_alignment() }

// rectFromNative copies a native rectangle without changing its coordinate space.
func rectFromNative(r C.RGRect) Rect {
	return Rect{X: float64(r.x), Y: float64(r.y), Width: float64(r.w), Height: float64(r.h)}
}

// darwinMouseButtons is the mouse-button shortcut source backed by the active
// native tap and the window hit test.
type darwinMouseButtons struct{}

func newMouseButtonNative() mouseButtonNative { return darwinMouseButtons{} }

func (darwinMouseButtons) Start() error {
	var buf [512]C.char
	if C.rg_mouse_buttons_start(&buf[0], C.int(len(buf))) != 0 {
		return fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	return nil
}

func (darwinMouseButtons) Stop() { C.rg_mouse_buttons_stop() }

func (darwinMouseButtons) Bind(bindings []mouseButtonBinding) error {
	native := make([]C.RGMouseBinding, len(bindings))
	for i, b := range bindings {
		native[i] = C.RGMouseBinding{button: C.int(b.Button), mods: C.uint32_t(b.Mods)}
	}
	var first *C.RGMouseBinding
	if len(native) > 0 {
		first = &native[0]
	}
	rc := C.rg_mouse_buttons_bind(first, C.int(len(native)))
	runtime.KeepAlive(native)
	if rc != 0 {
		return fmt.Errorf("no more than %d mouse button shortcuts can be bound", mouseButtonBindingCapacity)
	}
	return nil
}

func (darwinMouseButtons) Held() bool { return C.rg_mouse_buttons_held() != 0 }

func (darwinMouseButtons) Take() (mouseButtonPress, bool) {
	var out C.RGMousePress
	if C.rg_mouse_buttons_take(&out) == 0 {
		return mouseButtonPress{}, false
	}
	return mouseButtonPress{
		Index:    int(out.index),
		Location: Point{float64(out.x), float64(out.y)},
		WindowID: uint32(out.windowID),
	}, true
}

// WindowAt returns the window under the press, through windowUnderCursor. The
// caller closes it.
func (darwinMouseButtons) WindowAt(at Point, windowID uint32, opts cursorLookupOptions) (historyWindow, error) {
	w, ok := windowUnderCursor(darwinCursorSource{}, opts, at, windowID)
	if !ok {
		return nil, errors.New("no window under the pointer")
	}
	return w, nil
}

func (darwinMouseButtons) Beep() { C.rg_beep() }

// nativeMouseRoute runs the C copy of the router that the tap callback calls, with
// the same arguments, and updates held as the callback does. The parity test compares
// it with mouseButtonRouter.
func nativeMouseRoute(ev mouseButtonEvent, button int, mods uint32, bound []mouseButtonBinding, held *uint32) (mouseButtonDecision, int) {
	native := make([]C.RGMouseBinding, len(bound))
	for i, b := range bound {
		native[i] = C.RGMouseBinding{button: C.int(b.Button), mods: C.uint32_t(b.Mods)}
	}
	var first *C.RGMouseBinding
	if len(native) > 0 {
		first = &native[0]
	}
	var kind C.int
	switch ev {
	case mouseButtonDown:
		kind = C.RG_MOUSE_EVENT_DOWN
	case mouseButtonDragged:
		kind = C.RG_MOUSE_EVENT_DRAGGED
	case mouseButtonUp:
		kind = C.RG_MOUSE_EVENT_UP
	}
	cHeld := C.uint32_t(*held)
	var index C.int
	decision := C.rg_mouse_route(kind, C.int(button), C.uint32_t(mods), first, C.int(len(native)), &cHeld, &index)
	runtime.KeepAlive(native)
	*held = uint32(cHeld)
	return mouseButtonDecision(decision), int(index)
}

// darwinStackBadge is the stack badge's natives: the window list, the pointer, the
// screens, the list panel and its key and click queue, and the raise on a click.
type darwinStackBadge struct{}

func newStackBadgeNative() stackBadgeNative { return darwinStackBadge{} }

// Cursor returns the pointer location in flipped coordinates.
func (darwinStackBadge) Cursor() (Point, bool) {
	x, y, ok := cursorLocation()
	return Point{X: x, Y: y}, ok
}

// Windows lists the on-screen normal windows of the other applications, front to back.
func (darwinStackBadge) Windows() ([]stackCycleWindow, error) {
	return darwinStackCycle{}.Windows()
}

// Screens returns the displays with their usable frames.
func (darwinStackBadge) Screens() ([]Display, error) {
	screens, _, err := displays()
	return screens, err
}

// Title returns the Accessibility title of the window and the localized name of
// its application. Both are empty when unavailable.
func (darwinStackBadge) Title(w stackCycleWindow) (string, string) {
	var title, owner [256]C.char
	C.rg_stack_badge_title(C.int(w.PID), C.uint32_t(w.ID), &title[0], C.int(len(title)), &owner[0], C.int(len(owner)))
	return C.GoString(&title[0]), C.GoString(&owner[0])
}

// nativeUTF8PrefixForTest copies text into a C buffer of size bytes as
// rg_stack_badge_title copies a window title. It is a test hook.
func nativeUTF8PrefixForTest(text string, size int) string {
	cText := C.CString(text)
	defer C.free(unsafe.Pointer(cText))
	buf := make([]C.char, size)
	C.rg_utf8_prefix_for_test(cText, &buf[0], C.int(len(buf)))
	return C.GoString(&buf[0])
}

// Show shows the list with rows, the selected row highlighted, in frame.
func (darwinStackBadge) Show(rows []stackBadgeRow, selected int, frame Rect) error {
	cRows := make([]C.RGStackBadgeRow, len(rows))
	for i, row := range rows {
		cRows[i].windowID = C.uint32_t(row.ID)
		cRows[i].processID = C.int(row.PID)
		setCBuffer(cRows[i].title[:], row.Title)
	}
	var first *C.RGStackBadgeRow
	if len(cRows) > 0 {
		first = &cRows[0]
	}
	var buf [512]C.char
	if C.rg_stack_badge_show(first, C.int(len(cRows)), C.int(selected),
		C.RGRect{x: C.double(frame.X), y: C.double(frame.Y), w: C.double(frame.Width), h: C.double(frame.Height)},
		&buf[0], C.int(len(buf))) != 0 {
		return fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	return nil
}

// Select highlights row index.
func (darwinStackBadge) Select(index int) { C.rg_stack_badge_select(C.int(index)) }

// Hide orders the list out.
func (darwinStackBadge) Hide() { C.rg_stack_badge_hide() }

// Visible reports whether the list is on screen.
func (darwinStackBadge) Visible() bool { return C.rg_stack_badge_visible() != 0 }

// IsKey reports whether the list has the keyboard.
func (darwinStackBadge) IsKey() bool { return C.rg_stack_badge_is_key() != 0 }

// MakeKey gives the list the keyboard without activating the application.
func (darwinStackBadge) MakeKey() { C.rg_stack_badge_make_key() }

// Take pops the oldest queued key press or row click.
func (darwinStackBadge) Take() (stackBadgeEvent, bool) {
	var event C.RGStackBadgeEvent
	if C.rg_stack_badge_take(&event) == 0 {
		return stackBadgeEvent{}, false
	}
	return stackBadgeEvent{kind: int(event.kind), index: int(event.index), keyCode: int(event.keyCode), modifiers: uint64(event.modifiers)}, true
}

// Focus raises the window and activates its application.
func (darwinStackBadge) Focus(pid int, id stackWindowID) error {
	var buf [512]C.char
	if C.rg_stack_focus(C.int(pid), C.uint32_t(id), &buf[0], C.int(len(buf))) != 0 {
		return fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	return nil
}

// darwinSizeWarning is the minimum window size notice's panel.
type darwinSizeWarning struct{}

func newSizeWarningNative() sizeWarningNative { return darwinSizeWarning{} }

// Show shows the notice on the display whose visible frame is visible, with the
// localized title.
func (darwinSizeWarning) Show(visible Rect) {
	showSizeWarningText(visible, localize("Minimum window size reached"))
}

func showSizeWarningText(visible Rect, text string) {
	title := C.CString(text)
	defer C.free(unsafe.Pointer(title))
	C.rg_size_warning_show(C.RGRect{x: C.double(visible.X), y: C.double(visible.Y), w: C.double(visible.Width), h: C.double(visible.Height)}, title)
}

// Hide removes the notice.
func (darwinSizeWarning) Hide() { C.rg_size_warning_hide() }

// runWelcomeNative shows the welcome window modally, with the localized texts, and
// returns its choice.
func runWelcomeNative() welcomeChoice {
	texts := localizedWelcomeTexts()
	heading := C.CString(texts.heading)
	subtitle := C.CString(texts.subtitle)
	recommended := C.CString(texts.recommended)
	spectacle := C.CString(texts.spectacle)
	conflict := C.CString(texts.conflict)
	cycles := C.CString(texts.cycles)
	defer func() {
		for _, p := range []*C.char{heading, subtitle, recommended, spectacle, conflict, cycles} {
			C.free(unsafe.Pointer(p))
		}
	}()
	return welcomeChoice(C.rg_welcome_run(heading, subtitle, recommended, spectacle, conflict, cycles))
}

// preferredLanguages returns the user's preferred languages in macOS's order, as
// NSLocale reports them, for setDisplayLanguage.
func preferredLanguages() []string {
	var buf [1024]C.char
	if C.rg_preferred_languages(&buf[0], C.int(len(buf))) == 0 {
		return nil
	}
	return strings.Split(C.GoString(&buf[0]), "\n")
}

// nativeStageState reads the Stage Manager preferences through rg_stage_state. A
// failed read reports Stage Manager off, which reserves nothing.
func nativeStageState() stageState {
	var enabled, stripShow, rtl C.bool
	var orientation C.int
	if C.rg_stage_state(&enabled, &stripShow, &orientation, &rtl) != 0 {
		return stageState{}
	}
	return stageState{Enabled: bool(enabled), StripShow: bool(stripShow), Orientation: int(orientation), RTL: bool(rtl)}
}

// nativeStageStripWindowFrames lists the frames of the on-screen windows that the
// WindowManager process owns, which include the Stage Manager strip's windows.
func nativeStageStripWindowFrames() []Rect {
	var frames []Rect
	for _, w := range (darwinCursorSource{}).WindowList(0) {
		if w.OwnerName == "WindowManager" {
			frames = append(frames, w.Frame)
		}
	}
	return frames
}

// nativeStageGroups reads the strip groups through rg_stage_groups, on the display
// frame, or on any display when display is nil. Each group lists its window
// identifiers; a group whose identifiers do not fit the buffers is dropped with the
// rest of the list.
func nativeStageGroups(display *Rect) [][]uint32 {
	var cDisplay *C.RGRect
	if display != nil {
		c := C.RGRect{x: C.double(display.X), y: C.double(display.Y), w: C.double(display.Width), h: C.double(display.Height)}
		cDisplay = &c
	}
	ids := make([]C.uint32_t, 512)
	sizes := make([]C.int, 64)
	var idCount C.int
	n := int(C.rg_stage_groups(cDisplay, &ids[0], C.int(len(ids)), &sizes[0], C.int(len(sizes)), &idCount))
	if n <= 0 {
		return nil
	}
	var groups [][]uint32
	pos := 0
	for i := 0; i < min(n, len(sizes)); i++ {
		size := int(sizes[i])
		if pos+size > int(idCount) {
			break
		}
		group := make([]uint32, size)
		for k := range group {
			group[k] = uint32(ids[pos+k])
		}
		groups = append(groups, group)
		pos += size
	}
	return groups
}

// StageGroup returns the window identifiers of the Stage Manager group that holds
// the window, as upstream's getStageStripWindowGroup does. It reports false when
// Stage Manager is off or the window is in no group. The search covers every
// display's strip, where upstream searches the main screen's.
func (darwinCursorSource) StageGroup(id uint32) ([]uint32, bool) {
	if !nativeStageState().Enabled {
		return nil, false
	}
	return stageGroupContaining(nativeStageGroups(nil), id)
}

// darwinWindowRaw is the Accessibility window behind a window animation element. It owns
// one retained reference to the window, released by release. A released raw reports
// kAXErrorIllegalArgument for every call, which the element treats as a failed write.
type darwinWindowRaw struct {
	handle    unsafe.Pointer
	processID int
}

func (r *darwinWindowRaw) position() (winAnimPoint, winAnimAXResult) {
	var x, y C.double
	rc := C.rg_window_position_read(r.handle, &x, &y)
	runtime.KeepAlive(r)
	return winAnimPoint{X: float64(x), Y: float64(y)}, winAnimAXResult(rc)
}

func (r *darwinWindowRaw) size() (winAnimSize, winAnimAXResult) {
	var w, h C.double
	rc := C.rg_window_size_read(r.handle, &w, &h)
	runtime.KeepAlive(r)
	return winAnimSize{Width: float64(w), Height: float64(h)}, winAnimAXResult(rc)
}

func (r *darwinWindowRaw) geometry() (Rect, winAnimAXResult) {
	var out C.RGRect
	rc := C.rg_window_geometry_read(r.handle, &out)
	runtime.KeepAlive(r)
	return rectFromNative(out), winAnimAXResult(rc)
}

func (r *darwinWindowRaw) writePosition(p winAnimPoint) winAnimAXResult {
	rc := C.rg_window_write_position(r.handle, C.double(p.X), C.double(p.Y))
	runtime.KeepAlive(r)
	return winAnimAXResult(rc)
}

func (r *darwinWindowRaw) writeSize(s winAnimSize) winAnimAXResult {
	rc := C.rg_window_write_size(r.handle, C.double(s.Width), C.double(s.Height))
	runtime.KeepAlive(r)
	return winAnimAXResult(rc)
}

func (r *darwinWindowRaw) fullScreen() (bool, bool) {
	var full C.bool
	rc := C.rg_window_fullscreen_read(r.handle, &full)
	runtime.KeepAlive(r)
	return bool(full), rc == 0
}

// minimumSize reads the minimum size hint that window traits report, from AXMinSize or
// AXMinimumSize.
func (r *darwinWindowRaw) minimumSize() (winAnimSize, bool) {
	var t C.RGWindowTraits
	rc := C.rg_window_traits(r.handle, &t)
	runtime.KeepAlive(r)
	if rc != 0 || !bool(t.hasMinimumSize) {
		return winAnimSize{}, false
	}
	return winAnimSize{Width: float64(t.minWidth), Height: float64(t.minHeight)}, true
}

// beginAdjustment opens the Enhanced UI bracket of the window's application, with the
// restore decision of the current Enhanced UI mode, and returns the function that closes it.
func (r *darwinWindowRaw) beginAdjustment() func() {
	scope := C.rg_window_adjust_begin(r.handle, C.bool(enhancedUIRestoreFor(r.processID)))
	runtime.KeepAlive(r)
	return func() { C.rg_window_adjust_end(scope) }
}

func (r *darwinWindowRaw) applyAchieved(target Rect) (Rect, error) {
	achieved, err := applyNativeWindow(r.handle, r.processID, target, true)
	runtime.KeepAlive(r)
	return achieved, err
}

func (r *darwinWindowRaw) release() {
	if r.handle != nil {
		C.rg_focused_close(r.handle)
		r.handle = nil
	}
}

// animationRaw returns the window's Accessibility handle for an animation element. The
// element keeps this retained reference, so the window can be closed while a motion runs.
func (w *focusedWindow) animationRaw() winAnimWindowRaw {
	handle := C.rg_focused_retain(w.handle)
	runtime.KeepAlive(w)
	// Upstream's animation element bounds each call to 50 ms, so one unresponsive
	// application cannot stall every frame of a motion.
	C.rg_window_set_timeout(handle, 0.05)
	return &darwinWindowRaw{handle: handle, processID: w.processID}
}

// processLaunchTime reads the launch time of a process, seconds since 1970, for the
// window animation identity check. It reports false when the process has no readable time.
func processLaunchTime(pid int) (float64, bool) {
	var out C.double
	if C.rg_process_launch_time(C.int(pid), &out) != 0 {
		return 0, false
	}
	return float64(out), true
}

// windowServerFrame reads the WindowServer bounds of a CGWindowID, false when it is not listed.
func windowServerFrame(id uint32) (Rect, bool) {
	var out C.RGRect
	if !bool(C.rg_window_server_frame(C.uint32_t(id), &out)) {
		return Rect{}, false
	}
	return rectFromNative(out), true
}

// reduceMotionEnabled reports the Reduce Motion display setting.
func reduceMotionEnabled() bool { return bool(C.rg_reduce_motion_enabled()) }

// frontmostProcessID is the process of the focused application, false when there is none.
func frontmostProcessID() (int32, bool) {
	var pid C.int
	if C.rg_frontmost_pid(&pid) != 0 {
		return 0, false
	}
	return int32(pid), true
}

// urlNativeBufferBytes is RG_URL_CAP, the size of the URL buffer the native queue
// copies into. A longer URL is reported as truncated and is never parsed.
const urlNativeBufferBytes = 4096

// darwinURLEvents is the URL event queue of the running listener, backed by the
// kAEGetURL handler, and the confirmation alert of execute-task URLs.
type darwinURLEvents struct{}

// startURLEvents installs the URL handler and returns the queue. The listener
// calls it before its first event pump, so a URL that launched the app is kept.
func startURLEvents() urlEventSource {
	C.rg_url_events_start()
	return darwinURLEvents{}
}

func (darwinURLEvents) Take() (urlEvent, bool) {
	var url [urlNativeBufferBytes]C.char
	var bundle [512]C.char
	var bundleAvailable, selfTriggered C.bool
	n := C.rg_url_take(&url[0], C.int(len(url)), &bundle[0], C.int(len(bundle)), &bundleAvailable, &selfTriggered)
	if n == 0 {
		return urlEvent{}, false
	}
	return urlEvent{
		URL:                  C.GoString(&url[0]),
		Truncated:            n == 2,
		FrontmostBundleID:    C.GoString(&bundle[0]),
		HasFrontmostBundleID: bool(bundleAvailable),
		SelfTriggered:        bool(selfTriggered),
	}, true
}

func (darwinURLEvents) Confirm(action, bundleID string) bool {
	title, message, allow, cancel := urlTaskAlertText(action, bundleID)
	cTitle := C.CString(title)
	defer C.free(unsafe.Pointer(cTitle))
	cMessage := C.CString(message)
	defer C.free(unsafe.Pointer(cMessage))
	cAllow := C.CString(allow)
	defer C.free(unsafe.Pointer(cAllow))
	cCancel := C.CString(cancel)
	defer C.free(unsafe.Pointer(cCancel))
	return C.rg_confirm_url_task(cTitle, cMessage, cAllow, cCancel) != 0
}

// nativeSMAppServiceStatus returns the SMAppServiceStatus of the main app, or -1
// when SMAppService is unavailable.
func nativeSMAppServiceStatus() int {
	return int(C.rg_smappservice_status())
}

// nativeSMAppServiceRegister registers the main app as a login item.
func nativeSMAppServiceRegister() error {
	var buf [512]C.char
	if C.rg_smappservice_register(&buf[0], C.int(len(buf))) == 0 {
		return nil
	}
	return errors.New(C.GoString(&buf[0]))
}

// nativeSMAppServiceUnregister removes the main app's login item.
func nativeSMAppServiceUnregister() error {
	var buf [512]C.char
	if C.rg_smappservice_unregister(&buf[0], C.int(len(buf))) == 0 {
		return nil
	}
	return errors.New(C.GoString(&buf[0]))
}

// panelProbe is the AppKit state of one of this process's panels. It is a test hook
// for the opt-in RECTANGLEGO_NATIVE_PANELS check.
type panelProbe struct {
	WindowNumber                                                  uint32
	Visible, Key, Main, CanBecomeKey, IgnoresMouse, Nonactivating bool
	AppActive, Dark, AppearanceSet, BlurShown                     bool
	Level, BlurMaterial, Rows                                     int
	WindowAlpha, ContentOpacity, BorderWidth                      float64
	Fill                                                          footprintRGBA
}

const (
	panelFootprint   = C.RG_PANEL_FOOTPRINT
	panelSizeWarning = C.RG_PANEL_SIZE_WARNING
	panelStackBadge  = C.RG_PANEL_STACK_BADGE
)

// probePanel reads a panel, false when it has not been created. It is a test hook.
func probePanel(kind int) (panelProbe, bool) {
	var p C.RGPanelProbe
	ok := C.rg_panel_probe(C.int(kind), &p) != 0
	return panelProbe{
		WindowNumber: uint32(p.windowNumber), Visible: bool(p.visible), Key: bool(p.key), Main: bool(p.main),
		CanBecomeKey: bool(p.canBecomeKey), IgnoresMouse: bool(p.ignoresMouse), Nonactivating: bool(p.nonactivating),
		AppActive: bool(p.appActive), Dark: bool(p.dark), AppearanceSet: bool(p.appearanceSet), BlurShown: bool(p.blurShown),
		Level: int(p.level), BlurMaterial: int(p.blurMaterial), Rows: int(p.rows),
		WindowAlpha: float64(p.windowAlpha), ContentOpacity: float64(p.contentOpacity), BorderWidth: float64(p.borderWidth),
		Fill: footprintRGBA{Red: float64(p.fill.red), Green: float64(p.fill.green), Blue: float64(p.fill.blue), Alpha: float64(p.fill.alpha)},
	}, ok
}

// ownWindow is one of this process's on-screen windows as the window server lists it.
type ownWindow struct {
	Number   uint32
	Layer    int
	Alpha    float64
	Onscreen bool
	Bounds   Rect
}

// ownOnscreenWindows lists this process's on-screen windows from
// CGWindowListCopyWindowInfo, in top-left global coordinates. It is a test hook.
func ownOnscreenWindows() []ownWindow {
	var buf [32]C.RGOwnWindow
	n := int(C.rg_own_windows(&buf[0], C.int(len(buf))))
	n = min(n, len(buf))
	out := make([]ownWindow, n)
	for i := range n {
		w := buf[i]
		out[i] = ownWindow{Number: uint32(w.windowNumber), Layer: int(w.layer), Alpha: float64(w.alpha), Onscreen: bool(w.onscreen), Bounds: rectFromNative(w.bounds)}
	}
	return out
}

// spinMainRunLoop runs the main run loop for d, so timers, fades and dispatched hides
// fire. It must be called on the main thread. It is a test hook.
func spinMainRunLoop(d time.Duration) { C.rg_test_spin(C.double(d.Seconds())) }

// welcomeProbe is the welcome window's AppKit and window server state, recorded inside
// its modal loop. It is a test hook for the opt-in RECTANGLEGO_NATIVE_WELCOME check.
type welcomeProbe struct {
	Modal, Key, AppActive, Titled, Closable, TitleHidden, TransparentTitlebar   bool
	Listed, Onscreen, RecommendedHasImage, RecommendedDefault, SpectacleDefault bool
	WindowNumber                                                                uint32
	Layer, ButtonCount                                                          int
	Bounds, ScreenFrame                                                         Rect
	Heading, Recommended, Spectacle                                             string
}

// welcomeTestPress is how armWelcomeTest ends the welcome window's modal loop.
type welcomeTestPress int

const (
	welcomeTestClose       welcomeTestPress = 0
	welcomeTestRecommended welcomeTestPress = 1
	welcomeTestSpectacle   welcomeTestPress = 2
	welcomeTestReturnKey   welcomeTestPress = 3
)

// armWelcomeTest makes the next welcome window record a probe after delay and then end
// with press, inside this process. It is a test hook.
func armWelcomeTest(press welcomeTestPress, delay time.Duration) {
	C.rg_welcome_test_arm(C.int(press), C.double(delay.Seconds()))
}

// takeWelcomeProbe returns the probe the armed welcome window recorded, false when it
// recorded none. It is a test hook.
func takeWelcomeProbe() (welcomeProbe, bool) {
	var p C.RGWelcomeProbe
	ok := C.rg_welcome_test_probe(&p) != 0
	return welcomeProbe{
		Modal: bool(p.modal), Key: bool(p.key), AppActive: bool(p.appActive), Titled: bool(p.titled),
		Closable: bool(p.closable), TitleHidden: bool(p.titleHidden), TransparentTitlebar: bool(p.transparentTitlebar),
		Listed: bool(p.listed), Onscreen: bool(p.onscreen), RecommendedHasImage: bool(p.recommendedHasImage),
		RecommendedDefault: bool(p.recommendedDefault), SpectacleDefault: bool(p.spectacleDefault),
		WindowNumber: uint32(p.windowNumber), Layer: int(p.layer), ButtonCount: int(p.buttonCount),
		Bounds: rectFromNative(p.bounds), ScreenFrame: rectFromNative(p.screenFrame),
		Heading: C.GoString(&p.heading[0]), Recommended: C.GoString(&p.recommended[0]), Spectacle: C.GoString(&p.spectacle[0]),
	}, ok
}

// statusMenuProbe is the status menu's state, recorded while it tracks. It is a test
// hook for the opt-in RECTANGLEGO_NATIVE_RELAUNCH check.
type statusMenuProbe struct {
	Clicked, Began, ItemVisible, AppActive bool
	MenuItems, VisibleItems, MenuWindows   int
	ButtonBounds, MenuBounds               Rect
}

// armStatusMenuTest makes the next status button click record a probe delay after its
// menu begins tracking and then cancel the tracking. It is a test hook.
func armStatusMenuTest(delay time.Duration) { C.rg_status_test_arm(C.double(delay.Seconds())) }

// takeStatusMenuProbe returns what the armed click recorded, false when the menu never
// reached the probe. It is a test hook.
func takeStatusMenuProbe() (statusMenuProbe, bool) {
	var p C.RGStatusMenuProbe
	ok := C.rg_status_test_probe(&p) != 0
	return statusMenuProbe{
		Clicked: bool(p.clicked), Began: bool(p.began), ItemVisible: bool(p.itemVisible), AppActive: bool(p.appActive),
		MenuItems: int(p.menuItems), VisibleItems: int(p.visibleItems), MenuWindows: int(p.menuWindows),
		ButtonBounds: rectFromNative(p.buttonBounds), MenuBounds: rectFromNative(p.menuBounds),
	}, ok
}

// statusMenuPresentForTest applies the presentation to the started status menu, or to
// its first submenu when root is false, with the opening state given rather than read
// through Accessibility, and clears it as the menu's closing does. It returns the
// number of root items applied, or -1 when there is no such menu. It is a test hook
// for the opt-in RECTANGLEGO_NATIVE_SOAK check.
func statusMenuPresentForTest(root bool, in menuOpenInput) int {
	bundleID := C.CString(in.BundleID)
	defer C.free(unsafe.Pointer(bundleID))
	appName := C.CString(in.AppName)
	defer C.free(unsafe.Pointer(appName))
	return int(C.rg_status_test_present(C.bool(root), C.bool(in.Focused), C.uint32_t(in.FocusedWindowID), bundleID, C.bool(in.BundleIDAvailable), appName))
}

// processMemory reads this process's resident size and physical footprint in bytes.
// It is a test hook for the opt-in RECTANGLEGO_NATIVE_SOAK check.
func processMemory() (resident, footprint uint64, ok bool) {
	var r, f C.uint64_t
	if C.rg_test_memory(&r, &f) != 0 {
		return 0, 0, false
	}
	return uint64(r), uint64(f), true
}
