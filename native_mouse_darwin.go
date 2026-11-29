//go:build darwin && cgo

package main

/*
#include "native_darwin.h"
*/
import "C"
import (
	"errors"
	"fmt"
	"runtime"
)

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
