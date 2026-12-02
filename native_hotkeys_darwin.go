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
	"time"
	"unsafe"
)

type darwinHotkeys struct{ shortcuts []Shortcut }

// listenerWake makes the listener loop's current or next wait return early. It is
// safe from any goroutine.
func listenerWake() { C.rg_listener_wake() }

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
		return Shortcut{}, fmt.Errorf("event pump failed in Carbon (OSStatus %d)", code)
	}
	if code > len(h.shortcuts) {
		return Shortcut{}, fmt.Errorf("unknown shortcut index %d from Carbon", code)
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
