//go:build darwin && cgo

package main

/*
#include "native_darwin.h"
*/
import "C"
import (
	"fmt"
	"github.com/amammay/gowindowmanager/internal/geometry"
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"github.com/amammay/gowindowmanager/internal/snapdrag"
	"runtime"
)

// darwinSnapTap is the drag snapping tap and the window access that the drag
// controller needs. It is stateless: the tap and its ring live in native_snap_darwin.m.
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
// parity test. Kinds other than snapdrag.KindUp and snapdrag.KindDragged are not filtered.
func nativeMCFilterStep(kind snapdrag.EventKind, y, deltaY, minY float64, nowMs uint64) (float64, bool) {
	native := C.int(C.RG_SNAP_KEYDOWN)
	switch kind {
	case snapdrag.KindUp:
		native = C.RG_SNAP_UP
	case snapdrag.KindDragged:
		native = C.RG_SNAP_DRAGGED
	}
	var out C.double
	moved := C.rg_mc_filter_step(native, C.double(y), C.double(deltaY), C.double(minY), C.uint64_t(nowMs), &out)
	return float64(out), moved != 0
}

// Take drains every queued event, oldest first.
func (darwinSnapTap) Take() []snapdrag.Event {
	var batch [128]C.RGSnapEvent
	var out []snapdrag.Event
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
func snapDragEventFromNative(e C.RGSnapEvent) snapdrag.Event {
	ev := snapdrag.Event{
		Location:      geometry.Point{X: float64(e.x), Y: float64(e.y)},
		HasLocation:   bool(e.hasLocation),
		Modifiers:     uint64(e.flags),
		KeyCode:       int(e.keycode),
		Timestamp:     float64(e.timestamp),
		EventWindowID: uint32(e.windowID),
		Kind:          snapdrag.EventKind(-1),
	}
	switch int(e.kind) {
	case int(C.RG_SNAP_DOWN):
		ev.Kind = snapdrag.KindDown
	case int(C.RG_SNAP_UP):
		ev.Kind = snapdrag.KindUp
	case int(C.RG_SNAP_DRAGGED):
		ev.Kind = snapdrag.KindDragged
	case int(C.RG_SNAP_KEYDOWN):
		ev.Kind = snapdrag.KindKeyDown
	}
	return ev
}

// Hit returns the window under at, through windowUnderCursor with the event's
// window identifier. The handle is retained and the caller closes it.
func (darwinSnapTap) Hit(at snaparea.Point, eventWindowID uint32, opts cursorLookupOptions) (historyWindow, bool) {
	return windowUnderCursor(darwinCursorSource{}, opts, Point(at), eventWindowID)
}

func (darwinSnapTap) CursorLocation() (snaparea.Point, bool) {
	x, y, ok := cursorLocation()
	return snaparea.Point{X: x, Y: y}, ok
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
