//go:build darwin && cgo

package main

/*
#include "native_darwin.h"
*/
import "C"
import (
	"fmt"
	"time"
	"unsafe"
)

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
