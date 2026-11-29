//go:build darwin && cgo

package main

/*
#include "native_darwin.h"
*/
import "C"
import (
	"fmt"
	"unsafe"
)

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
