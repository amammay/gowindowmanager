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
	"github.com/amammay/gowindowmanager/internal/coop"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/amammay/gowindowmanager/internal/winanim"

	"github.com/amammay/gowindowmanager/internal/geometry"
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
		hasFrame = !frame.IsNull()
	}
	hash, hasHash := elementHash(w.handle)
	runtime.KeepAlive(w)
	return resolveWindowID(windowIDInput{PID: w.processID, Frame: frame, HasFrame: hasFrame, Hash: hash, HasHash: hasHash}, onScreenSpaceRecords)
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
func (w *focusedWindow) traits() coop.WindowTraits {
	var t C.RGWindowTraits
	rc := C.rg_window_traits(w.handle, &t)
	runtime.KeepAlive(w)
	if rc != 0 {
		return coop.WindowTraits{Resizable: true}
	}
	return nativeWindowTraits(t)
}

// WindowTraits reports the traits the fixed-size mover reads before a write, as
// upstream reads isResizable() and isSystemDialog when it picks the mover chain. A
// failed read counts the window as resizable and not a dialog.
func (w *focusedWindow) WindowTraits() windowTraits {
	t := w.traits()
	return windowTraits{resizable: t.Resizable, systemDialog: t.SystemDialog}
}

func nativeWindowTraits(t C.RGWindowTraits) coop.WindowTraits {
	out := coop.WindowTraits{Resizable: bool(t.resizable), SystemDialog: bool(t.systemDialog)}
	if bool(t.hasMinimumSize) {
		out.MinimumSize = &coop.Size{Width: float64(t.minWidth), Height: float64(t.minHeight)}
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
			Resizable:   traits.Resizable,
			MinimumSize: traits.MinimumSize,
			Window: &focusedWindow{
				handle:    handle,
				frame:     frame,
				processID: int(record.processID),
			},
		}
		inputs[i] = windowIDInput{ID: out[i].ID, PID: int(record.processID), Frame: frame, HasFrame: true, Hash: hash, HasHash: hasHash}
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

// rectFromNative copies a native rectangle without changing its coordinate space.
func rectFromNative(r C.RGRect) Rect {
	return Rect{X: float64(r.x), Y: float64(r.y), Width: float64(r.w), Height: float64(r.h)}
}

// darwinWindowRaw is the Accessibility window behind a window animation element. It owns
// one retained reference to the window, released by release. A released raw reports
// kAXErrorIllegalArgument for every call, which the element treats as a failed write.
type darwinWindowRaw struct {
	handle    unsafe.Pointer
	processID int
}

func (r *darwinWindowRaw) Position() (winanim.Point, winanim.AXResult) {
	var x, y C.double
	rc := C.rg_window_position_read(r.handle, &x, &y)
	runtime.KeepAlive(r)
	return winanim.Point{X: float64(x), Y: float64(y)}, winanim.AXResult(rc)
}

func (r *darwinWindowRaw) Size() (winanim.Size, winanim.AXResult) {
	var w, h C.double
	rc := C.rg_window_size_read(r.handle, &w, &h)
	runtime.KeepAlive(r)
	return winanim.Size{Width: float64(w), Height: float64(h)}, winanim.AXResult(rc)
}

func (r *darwinWindowRaw) Geometry() (geometry.Rect, winanim.AXResult) {
	var out C.RGRect
	rc := C.rg_window_geometry_read(r.handle, &out)
	runtime.KeepAlive(r)
	return geometry.Rect(rectFromNative(out)), winanim.AXResult(rc)
}

func (r *darwinWindowRaw) WritePosition(p winanim.Point) winanim.AXResult {
	rc := C.rg_window_write_position(r.handle, C.double(p.X), C.double(p.Y))
	runtime.KeepAlive(r)
	return winanim.AXResult(rc)
}

func (r *darwinWindowRaw) WriteSize(s winanim.Size) winanim.AXResult {
	rc := C.rg_window_write_size(r.handle, C.double(s.Width), C.double(s.Height))
	runtime.KeepAlive(r)
	return winanim.AXResult(rc)
}

func (r *darwinWindowRaw) FullScreen() (bool, bool) {
	var full C.bool
	rc := C.rg_window_fullscreen_read(r.handle, &full)
	runtime.KeepAlive(r)
	return bool(full), rc == 0
}

// minimumSize reads the minimum size hint that window traits report, from AXMinSize or
// AXMinimumSize.
func (r *darwinWindowRaw) MinimumSize() (winanim.Size, bool) {
	var t C.RGWindowTraits
	rc := C.rg_window_traits(r.handle, &t)
	runtime.KeepAlive(r)
	if rc != 0 || !bool(t.hasMinimumSize) {
		return winanim.Size{}, false
	}
	return winanim.Size{Width: float64(t.minWidth), Height: float64(t.minHeight)}, true
}

// beginAdjustment opens the Enhanced UI bracket of the window's application, with the
// restore decision of the current Enhanced UI mode, and returns the function that closes it.
func (r *darwinWindowRaw) BeginAdjustment() func() {
	scope := C.rg_window_adjust_begin(r.handle, C.bool(enhancedUIRestoreFor(r.processID)))
	runtime.KeepAlive(r)
	return func() { C.rg_window_adjust_end(scope) }
}

func (r *darwinWindowRaw) ApplyAchieved(target geometry.Rect) (geometry.Rect, error) {
	achieved, err := applyNativeWindow(r.handle, r.processID, Rect(target), true)
	runtime.KeepAlive(r)
	return geometry.Rect(achieved), err
}

func (r *darwinWindowRaw) Release() {
	if r.handle != nil {
		C.rg_focused_close(r.handle)
		r.handle = nil
	}
}

// WindowID is windowID, as the window animator names it.
func (w *focusedWindow) WindowID() (uint32, bool) { return w.windowID() }

// animationRaw returns the window's Accessibility handle for an animation element. The
// element keeps this retained reference, so the window can be closed while a motion runs.
func (w *focusedWindow) AnimationRaw() winanim.WindowRaw {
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
