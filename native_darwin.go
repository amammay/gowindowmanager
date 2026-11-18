//go:build darwin && cgo

package main

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AppKit -framework ApplicationServices -framework Carbon
#include "native_darwin.h"
*/
import "C"
import (
	"fmt"
	"runtime"
	"time"
	"unsafe"
)

func init() { runtime.LockOSThread() }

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
	for i := range ds {
		ds[i] = Display{
			Frame:    Rect{float64(frames[i].x), float64(frames[i].y), float64(frames[i].w), float64(frames[i].h)},
			Visible:  Rect{float64(visible[i].x), float64(visible[i].y), float64(visible[i].w), float64(visible[i].h)},
			TopInset: float64(topInsets[i]),
		}
	}
	return ds, int(primary), nil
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

func openFocused() (*focusedWindow, error) {
	var out C.RGRect
	var handle unsafe.Pointer
	var buf [512]C.char
	var bundleID [512]C.char
	var bundleIDAvailable C.bool
	var processID C.int
	if C.rg_focused_open(&out, &handle, &bundleID[0], C.int(len(bundleID)), &bundleIDAvailable, &processID, &buf[0], C.int(len(buf))) != 0 {
		return nil, fmt.Errorf("%s", C.GoString(&buf[0]))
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

// AllWindows enumerates the eligible windows of every regular running
// application, stably sorted by process ID descending so that each application's
// Accessibility order is kept. Applications whose window lists are unavailable
// are skipped by the native enumeration.
func (w *focusedWindow) AllWindows() ([]historyWindow, error) {
	var records *C.RGWindowInfo
	var count C.int
	var buf [512]C.char
	if C.rg_all_windows_open(&records, &count, &buf[0], C.int(len(buf))) != 0 {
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

// Raise raises the window within its application (AXRaise). It does not
// activate the application; see raisableWindow.
func (w *focusedWindow) Raise() error {
	var buf [512]C.char
	rc := C.rg_focused_raise(w.handle, &buf[0], C.int(len(buf)))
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
func (w *focusedWindow) Apply(target Rect) error { return w.apply(target) }
func (w *focusedWindow) apply(target Rect) error {
	c := C.RGRect{x: C.double(target.X), y: C.double(target.Y), w: C.double(target.Width), h: C.double(target.Height)}
	var actual C.RGRect
	var buf [512]C.char
	rc := C.rg_focused_apply(w.handle, c, &actual, &buf[0], C.int(len(buf)))
	runtime.KeepAlive(w)
	switch rc {
	case 0:
		return nil
	case -2:
		return &constrainedPlacementError{
			Actual: Rect{float64(actual.x), float64(actual.y), float64(actual.w), float64(actual.h)},
			msg:    C.GoString(&buf[0]),
		}
	default:
		return fmt.Errorf("%s", C.GoString(&buf[0]))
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

func (h *darwinHotkeys) StartWithShortcuts(shortcuts []Shortcut) error {
	validated, err := validateRegistrationShortcuts(shortcuts)
	if err != nil {
		return err
	}
	keys, mods := carbonShortcutValues(validated)
	if len(keys) == 0 {
		return fmt.Errorf("no shortcuts configured")
	}
	keyPtr := (*C.uint)(unsafe.Pointer(&keys[0]))
	modPtr := (*C.uint)(unsafe.Pointer(&mods[0]))
	var buf [512]C.char
	if C.rg_hotkeys_start(keyPtr, modPtr, C.int(len(keys)), &buf[0], C.int(len(buf))) != 0 {
		runtime.KeepAlive(keys)
		runtime.KeepAlive(mods)
		return fmt.Errorf("%s", C.GoString(&buf[0]))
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
		BundleID:          C.GoString(&bundleID[0]),
		BundleIDAvailable: bool(bundleIDAvailable),
	}, nil
}

func (darwinTitleBar) SystemDoubleClickActionNone() bool {
	return C.rg_system_double_click_action_none() != 0
}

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

func (darwinNewWindow) PrimaryButtonDown() bool { return C.rg_primary_mouse_button_down() != 0 }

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

// WindowID returns the CGWindowID of an Accessibility window opened by this
// package. The window is not retained or released here.
func (darwinStackCycle) WindowID(w historyWindow) (stackWindowID, error) {
	fw, ok := w.(*focusedWindow)
	if !ok {
		return 0, fmt.Errorf("focused window identifier is unavailable")
	}
	var id C.uint32_t
	rc := C.rg_window_id(fw.handle, &id)
	runtime.KeepAlive(fw)
	if rc != 0 {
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
