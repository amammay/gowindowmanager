//go:build darwin && cgo

package main

/*
#include "native_darwin.h"
*/
import "C"
import "unsafe"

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
