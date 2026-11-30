//go:build darwin && cgo

package main

/*
#include <stdlib.h>
#include "native_darwin.h"
*/
import "C"
import (
	"fmt"
	"unsafe"

	"github.com/amammay/gowindowmanager/internal/stackbadge"
)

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

// darwinStackBadge is the stack badge's natives: the window list, the pointer, the
// screens, the list panel and its key and click queue, and the raise on a click.
type darwinStackBadge struct{}

func newStackBadgeNative() stackBadgeNative { return darwinStackBadge{} }

// Cursor returns the pointer location in flipped coordinates.
func (darwinStackBadge) Cursor() (stackbadge.Point, bool) {
	x, y, ok := cursorLocation()
	return stackbadge.Point{X: x, Y: y}, ok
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
func (darwinStackBadge) Show(rows []stackbadge.Row, selected int, frame stackbadge.Rect) error {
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
func (darwinStackBadge) Take() (stackbadge.Event, bool) {
	var event C.RGStackBadgeEvent
	if C.rg_stack_badge_take(&event) == 0 {
		return stackbadge.Event{}, false
	}
	return stackbadge.Event{Kind: stackbadge.EventKind(event.kind), Index: int(event.index), KeyCode: int(event.keyCode), Modifiers: uint64(event.modifiers)}, true
}

// Focus raises the window and activates its application.
func (darwinStackBadge) Focus(pid int, id stackWindowID) error {
	var buf [512]C.char
	if C.rg_stack_focus(C.int(pid), C.uint32_t(id), &buf[0], C.int(len(buf))) != 0 {
		return fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	return nil
}
