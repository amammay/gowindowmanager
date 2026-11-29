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

// darwinTitleBar is the title bar double-click source backed by the native tap
// and Accessibility hit test.
type darwinTitleBar struct{}

func newTitleBarNative() titleBarNative { return darwinTitleBar{} }

func (darwinTitleBar) Start() error {
	var buf [512]C.char
	if C.rg_titlebar_start(&buf[0], C.int(len(buf))) != 0 {
		return fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	return nil
}

func (darwinTitleBar) Stop() { C.rg_titlebar_stop() }

func (darwinTitleBar) Take() (Point, bool) {
	var x, y C.double
	if C.rg_titlebar_take(&x, &y) == 0 {
		return Point{}, false
	}
	return Point{X: float64(x), Y: float64(y)}, true
}

func (darwinTitleBar) TakeMouseDown() (Point, bool) {
	var x, y C.double
	if C.rg_titlebar_take_mouse_down(&x, &y) == 0 {
		return Point{}, false
	}
	return Point{X: float64(x), Y: float64(y)}, true
}

func (darwinTitleBar) TakeSequenceReset() bool { return C.rg_titlebar_take_reset() != 0 }

// TakeTabButtonChange converts the native age of the pending tab-button change
// into the time it was reported.
func (darwinTitleBar) TakeTabButtonChange() (time.Time, bool) {
	var age C.double
	if C.rg_title_bar_take_tab_change(&age) == 0 {
		return time.Time{}, false
	}
	return time.Now().Add(-time.Duration(float64(age) * float64(time.Second))), true
}

func (darwinTitleBar) SettleClick() { C.rg_title_bar_settle_click() }

func (darwinTitleBar) Hit(at Point) (titleBarHit, error) {
	var out C.RGTitleBarHit
	var handle unsafe.Pointer
	var bundleID [512]C.char
	var bundleIDAvailable C.bool
	var processID C.int
	var buf [512]C.char
	if C.rg_titlebar_hit(C.double(at.X), C.double(at.Y), &out, &handle, &bundleID[0], C.int(len(bundleID)), &bundleIDAvailable, &processID, &buf[0], C.int(len(buf))) != 0 {
		return titleBarHit{}, fmt.Errorf("%s", C.GoString(&buf[0]))
	}
	rect := func(r C.RGRect) Rect { return Rect{float64(r.x), float64(r.y), float64(r.w), float64(r.h)} }
	return titleBarHit{
		Window:            &focusedWindow{handle: handle, bundleID: C.GoString(&bundleID[0]), bundleIDAvailable: bool(bundleIDAvailable), processID: int(processID)},
		TitleBar:          rect(out.titleBar),
		HasTitleBar:       bool(out.hasTitleBar),
		Toolbar:           rect(out.toolbar),
		HasToolbar:        bool(out.hasToolbar),
		IsWindow:          bool(out.isWindow),
		IsToolbar:         bool(out.isToolbar),
		IsGroup:           bool(out.isGroup),
		IsTabGroup:        bool(out.isTabGroup),
		IsStaticText:      bool(out.isStaticText),
		IsTitleBarSpacer:  bool(out.isTitleBarSpacer),
		IsTabButton:       bool(out.isTabButton),
		BundleID:          C.GoString(&bundleID[0]),
		BundleIDAvailable: bool(bundleIDAvailable),
	}, nil
}

func (darwinTitleBar) SystemDoubleClickActionNone() bool {
	return C.rg_system_double_click_action_none() != 0
}
