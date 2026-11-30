package main

import (
	"strconv"
	"strings"

	"github.com/amammay/gowindowmanager/internal/textutil"
)

// Mouse-button shortcuts (upstream issue #8, MouseButtonShortcut.swift). A
// shortcut may name an other-mouse button instead of a key. Its key name is
// MiddleButton for button number 2, and Button{N+1} for button number N in 3...31,
// as upstream numbers the buttons from 1 for the left one. Left and right clicks
// cannot be shortcuts, and neither can Button3, which has no name of its own.
//
// Upstream stores a mouse shortcut as a key code no key produces, 0xFFC0 plus the
// button number. This project keeps the names in shortcut documents and maps them
// to that code only for Rectangle import and export.
//
// The router is the decision rule of upstream's MouseButtonShortcutRouter. The
// native active tap in native_mouse_darwin.m runs a C copy of it inside the event
// callback, where a decision must be made synchronously. A parity test checks
// the two against the same cases.

const (
	// mouseButtonKeyCodeBase is the first code of the mouse-button range.
	mouseButtonKeyCodeBase = 0xFFC0
	mouseButtonMinNumber   = 2
	mouseButtonMaxNumber   = 31
	mouseButtonMiddleName  = "MiddleButton"
	// mouseButtonBindingCapacity is the most mouse bindings the native tap holds. It
	// is the 32-entry shortcut cap, since a mouse shortcut takes one of those slots.
	mouseButtonBindingCapacity = 32
)

// mouseButtonName returns the canonical key name of an event button number, and
// false when the button cannot be a shortcut.
func mouseButtonName(button int) (string, bool) {
	if button < mouseButtonMinNumber || button > mouseButtonMaxNumber {
		return "", false
	}
	if button == mouseButtonMinNumber {
		return mouseButtonMiddleName, true
	}
	return "Button" + strconv.Itoa(button+1), true
}

// mouseButtonNumber parses a mouse-button key name, ignoring case, and returns
// its event button number. It accepts MiddleButton and Button4 through Button32.
// Button1, Button2 and Button3 are rejected, as is anything else.
func mouseButtonNumber(raw string) (int, bool) {
	name := textutil.ASCIIUpper(strings.TrimSpace(raw))
	if name == strings.ToUpper(mouseButtonMiddleName) {
		return mouseButtonMinNumber, true
	}
	if !strings.HasPrefix(name, "BUTTON") {
		return 0, false
	}
	digits := name[len("BUTTON"):]
	display, err := strconv.Atoi(digits)
	if err != nil || strconv.Itoa(display) != digits {
		return 0, false
	}
	button := display - 1
	if button <= mouseButtonMinNumber || button > mouseButtonMaxNumber {
		return 0, false
	}
	return button, true
}

// isMouseButtonKey reports whether a key name names a mouse button.
func isMouseButtonKey(key string) bool {
	_, ok := mouseButtonNumber(key)
	return ok
}

// mouseButtonKeyCode returns the Rectangle key code of a mouse-button key name.
func mouseButtonKeyCode(key string) (uint32, bool) {
	button, ok := mouseButtonNumber(key)
	if !ok {
		return 0, false
	}
	return mouseButtonKeyCodeBase + uint32(button), true
}

// mouseButtonForKeyCode returns the canonical key name of a Rectangle key code in
// the mouse-button range, and false for any other code.
func mouseButtonForKeyCode(code int64) (string, bool) {
	button := code - mouseButtonKeyCodeBase
	if button < mouseButtonMinNumber || button > mouseButtonMaxNumber {
		return "", false
	}
	return mouseButtonName(int(button))
}

// splitMouseButtonShortcuts partitions a registration set into the keyboard
// shortcuts, which Carbon registers, and the mouse-button shortcuts, which the
// active tap binds. Both keep the order of set.
func splitMouseButtonShortcuts(set []Shortcut) (keyboard, mouse []Shortcut) {
	for _, s := range set {
		if isMouseButtonKey(s.Key) {
			mouse = append(mouse, s)
		} else {
			keyboard = append(keyboard, s)
		}
	}
	return keyboard, mouse
}

// mouseButtonEvent is the kind of an other-mouse event the router sees.
type mouseButtonEvent int

const (
	mouseButtonDown mouseButtonEvent = iota + 1
	mouseButtonDragged
	mouseButtonUp
)

// mouseButtonDecision is what the tap does with one event.
type mouseButtonDecision int

const (
	// mouseButtonPass delivers the event to the application.
	mouseButtonPass mouseButtonDecision = iota
	// mouseButtonSwallow consumes the event, as part of a press that triggered.
	mouseButtonSwallow
	// mouseButtonTrigger consumes a bound press and reports which binding it hit.
	mouseButtonTrigger
)

// mouseButtonBinding is the identity of a mouse shortcut: its event button number
// and its modifier mask. Mods uses the Carbon bit layout of carbonShortcutValues,
// so the native tap can compare it with the device flags it reads.
type mouseButtonBinding struct {
	Button int
	Mods   uint32
}

// mouseButtonBindingFor returns the binding of a mouse-button shortcut.
func mouseButtonBindingFor(s Shortcut) (mouseButtonBinding, bool) {
	button, ok := mouseButtonNumber(s.Key)
	if !ok {
		return mouseButtonBinding{}, false
	}
	return mouseButtonBinding{Button: button, Mods: carbonModifierMask(s.Modifiers)}, true
}

// mouseButtonRouter decides what becomes of each other-mouse event while bindings
// exist. A press that triggers a binding has its drags and its release swallowed,
// so the application never sees half a click. The held set holds the buttons with
// such a press still down, one bit per event button number.
type mouseButtonRouter struct {
	held uint32
}

// mouseButtonInRange reports whether a button number can be a shortcut button.
func mouseButtonInRange(button int) bool {
	return button >= mouseButtonMinNumber && button <= mouseButtonMaxNumber
}

func (r *mouseButtonRouter) isHeld(button int) bool {
	return mouseButtonInRange(button) && r.held&(uint32(1)<<uint(button)) != 0
}

// Route returns the decision for one event, and for a trigger the index in bound
// of the binding that matched; otherwise the index is -1. A button that goes down
// while still marked held has lost its release, so the mark is dropped first, as
// upstream does.
func (r *mouseButtonRouter) Route(ev mouseButtonEvent, button int, mods uint32, bound []mouseButtonBinding) (mouseButtonDecision, int) {
	switch ev {
	case mouseButtonDown:
		if mouseButtonInRange(button) {
			r.held &^= uint32(1) << uint(button)
		}
		if !mouseButtonInRange(button) {
			return mouseButtonPass, -1
		}
		for i, b := range bound {
			if b.Button == button && b.Mods == mods {
				r.held |= uint32(1) << uint(button)
				return mouseButtonTrigger, i
			}
		}
		return mouseButtonPass, -1
	case mouseButtonDragged:
		if r.isHeld(button) {
			return mouseButtonSwallow, -1
		}
		return mouseButtonPass, -1
	case mouseButtonUp:
		if r.isHeld(button) {
			r.held &^= uint32(1) << uint(button)
			return mouseButtonSwallow, -1
		}
		return mouseButtonPass, -1
	}
	return mouseButtonPass, -1
}

// carbonModifierMask returns the Carbon modifier bits of canonical modifier names,
// as carbonShortcutValues encodes them.
func carbonModifierMask(mods []string) uint32 {
	var mask uint32
	for _, m := range mods {
		switch m {
		case "Control":
			mask |= 1 << 12
		case "Option":
			mask |= 1 << 11
		case "Shift":
			mask |= 1 << 9
		case "Command":
			mask |= 1 << 8
		}
	}
	return mask
}
