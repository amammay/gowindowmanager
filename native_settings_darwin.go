//go:build darwin && cgo

package main

/*
#include <stdlib.h>
#include "native_darwin.h"
*/
import "C"
import (
	"errors"
	"strings"
	"unsafe"
)

// darwinSettingsWindow is the settings window (settings_window.go) backed by an
// AppKit window in native_settings_darwin.m.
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
