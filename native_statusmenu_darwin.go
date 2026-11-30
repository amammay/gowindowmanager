//go:build darwin && cgo

package main

/*
#include <stdlib.h>
#include "native_darwin.h"
*/
import "C"
import (
	"errors"
	"time"
	"unsafe"

	"github.com/amammay/gowindowmanager/internal/textutil"
)

// darwinMenuBar is the menu bar status item backed by the native NSStatusItem.
type darwinMenuBar struct{}

func newMenuBarNative() menuBarNative { return darwinMenuBar{} }

// statusMenuPresenter decides what the status menu shows when it opens. The native
// menu calls it on the main thread, so it is kept here rather than in the controller.
var statusMenuPresenter func(menuOpenInput) menuPresentation

func (darwinMenuBar) SetPresenter(present func(menuOpenInput) menuPresentation) {
	statusMenuPresenter = present
}

//export rg_status_present
func rg_status_present(root, focused C.bool, focusedWindowID C.uint32_t, bundleID *C.char, bundleIDAvailable C.bool, appName *C.char, screenCount C.int, items *C.RGMenuPresentationItem, itemCap C.int, actionEnabled, hideDisplayMoves, showKeyEquivalents *C.bool) C.int {
	input := menuOpenInput{
		Root:              bool(root),
		Focused:           bool(focused),
		FocusedWindowID:   uint32(focusedWindowID),
		BundleIDAvailable: bool(bundleIDAvailable),
		ScreenCount:       int(screenCount),
	}
	if bundleID != nil {
		input.BundleID = C.GoString(bundleID)
	}
	if appName != nil {
		input.AppName = C.GoString(appName)
	}
	presentation := menuPresentation{ActionEnabled: input.Focused}
	if statusMenuPresenter != nil {
		presentation = statusMenuPresenter(input)
	}
	if actionEnabled != nil {
		*actionEnabled = C.bool(presentation.ActionEnabled)
	}
	if hideDisplayMoves != nil {
		*hideDisplayMoves = C.bool(presentation.HideDisplayMoves)
	}
	if showKeyEquivalents != nil {
		*showKeyEquivalents = C.bool(presentation.ShowKeyEquivalents)
	}
	if items == nil || itemCap <= 0 {
		return 0
	}
	out := unsafe.Slice(items, int(itemCap))
	count := 0
	for _, item := range presentation.Items {
		if count == len(out) {
			break
		}
		cItem := &out[count]
		*cItem = C.RGMenuPresentationItem{
			tag:         C.int(item.Tag),
			hidden:      C.bool(item.Hidden),
			enabled:     C.bool(item.Enabled),
			state:       C.int(item.State),
			hasTitle:    C.bool(item.HasTitle),
			hasBundleID: C.bool(item.HasBundleID),
			windowID:    C.uint32_t(item.WindowID),
		}
		setCBuffer(cItem.title[:], item.Title)
		setCBuffer(cItem.bundleID[:], item.BundleID)
		count++
	}
	return C.int(count)
}

// setCBuffer writes value and its terminator into dst, truncating to its length
// between characters.
func setCBuffer(dst []C.char, value string) {
	if len(dst) == 0 {
		return
	}
	value = textutil.UTF8Prefix(value, len(dst)-1)
	for i := 0; i < len(value); i++ {
		dst[i] = C.char(value[i])
	}
	dst[len(value)] = 0
}

func (darwinMenuBar) Start() error {
	var buf [512]C.char
	if C.rg_status_start(&buf[0], C.int(len(buf))) != 0 {
		return errors.New(C.GoString(&buf[0]))
	}
	return nil
}

func (darwinMenuBar) Stop() { C.rg_status_stop() }

func (darwinMenuBar) SetMenu(entries []menuEntry) {
	if len(entries) == 0 {
		C.rg_status_set_menu(nil, 0)
		return
	}
	// The C strings are freed after the call, which copies them into the menu.
	var allocated []unsafe.Pointer
	defer func() {
		for _, p := range allocated {
			C.free(p)
		}
	}()
	cEntries := make([]C.RGMenuEntry, len(entries))
	for i, e := range entries {
		title := C.CString(e.Title)
		key := C.CString(e.KeyEquivalent)
		allocated = append(allocated, unsafe.Pointer(title), unsafe.Pointer(key))
		var image unsafe.Pointer
		var imageLen C.int
		if data := menuImageData(e.Image); len(data) > 0 {
			image = C.CBytes(data)
			imageLen = C.int(len(data))
			allocated = append(allocated, image)
		}
		cEntries[i] = C.RGMenuEntry{
			kind:          C.int(e.Kind),
			tag:           C.int(e.Tag),
			title:         title,
			hidden:        C.bool(e.Hidden),
			disabled:      C.bool(e.Disabled),
			keyEquivalent: key,
			modifierMask:  C.ulonglong(e.ModifierMask),
			image:         image,
			imageLen:      imageLen,
		}
	}
	C.rg_status_set_menu(&cEntries[0], C.int(len(cEntries)))
}

// ClickButton opens the menu as a click on the item does, and returns when it closes.
func (darwinMenuBar) ClickButton() { C.rg_status_click() }

// TakeRemoved reports once that the user removed the item from the menu bar.
func (darwinMenuBar) TakeRemoved() bool { return C.rg_status_take_removed() != 0 }

func (darwinMenuBar) Take() (menuBarClick, bool) {
	var tag C.int
	var bundleID [512]C.char
	var windowID C.uint32_t
	if C.rg_status_take(&tag, &bundleID[0], C.int(len(bundleID)), &windowID) == 0 {
		return menuBarClick{}, false
	}
	return menuBarClick{Tag: int(tag), BundleID: C.GoString(&bundleID[0]), WindowID: stackWindowID(windowID)}, true
}

// statusMenuProbe is the status menu's state, recorded while it tracks. It is a test
// hook for the opt-in GOWINDOWMANAGER_NATIVE_RELAUNCH check.
type statusMenuProbe struct {
	Clicked, Began, ItemVisible, AppActive bool
	MenuItems, VisibleItems, MenuWindows   int
	ButtonBounds, MenuBounds               Rect
}

// armStatusMenuTest makes the next status button click record a probe delay after its
// menu begins tracking and then cancel the tracking. It is a test hook.
func armStatusMenuTest(delay time.Duration) { C.rg_status_test_arm(C.double(delay.Seconds())) }

// takeStatusMenuProbe returns what the armed click recorded, false when the menu never
// reached the probe. It is a test hook.
func takeStatusMenuProbe() (statusMenuProbe, bool) {
	var p C.RGStatusMenuProbe
	ok := C.rg_status_test_probe(&p) != 0
	return statusMenuProbe{
		Clicked: bool(p.clicked), Began: bool(p.began), ItemVisible: bool(p.itemVisible), AppActive: bool(p.appActive),
		MenuItems: int(p.menuItems), VisibleItems: int(p.visibleItems), MenuWindows: int(p.menuWindows),
		ButtonBounds: rectFromNative(p.buttonBounds), MenuBounds: rectFromNative(p.menuBounds),
	}, ok
}

// statusMenuPresentForTest applies the presentation to the started status menu, or to
// its first submenu when root is false, with the opening state given rather than read
// through Accessibility, and clears it as the menu's closing does. It returns the
// number of root items applied, or -1 when there is no such menu. It is a test hook
// for the opt-in GOWINDOWMANAGER_NATIVE_SOAK check.
func statusMenuPresentForTest(root bool, in menuOpenInput) int {
	bundleID := C.CString(in.BundleID)
	defer C.free(unsafe.Pointer(bundleID))
	appName := C.CString(in.AppName)
	defer C.free(unsafe.Pointer(appName))
	return int(C.rg_status_test_present(C.bool(root), C.bool(in.Focused), C.uint32_t(in.FocusedWindowID), bundleID, C.bool(in.BundleIDAvailable), appName))
}
