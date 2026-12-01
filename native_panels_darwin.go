//go:build darwin && cgo

package main

/*
#include <stdlib.h>
#include "native_darwin.h"
*/
import "C"
import (
	"time"
	"unsafe"

	"github.com/amammay/gowindowmanager/internal/localize"
)

// darwinSizeWarning is the minimum window size notice's panel.
type darwinSizeWarning struct{}

func newSizeWarningNative() sizeWarningNative { return darwinSizeWarning{} }

// Show shows the notice on the display whose visible frame is visible, with the
// localized title.
func (darwinSizeWarning) Show(visible Rect) {
	showSizeWarningText(visible, localize.Text("Minimum window size reached"))
}

func showSizeWarningText(visible Rect, text string) {
	title := C.CString(text)
	defer C.free(unsafe.Pointer(title))
	C.rg_size_warning_show(C.RGRect{x: C.double(visible.X), y: C.double(visible.Y), w: C.double(visible.Width), h: C.double(visible.Height)}, title)
}

// Hide removes the notice.
func (darwinSizeWarning) Hide() { C.rg_size_warning_hide() }

// panelProbe is the AppKit state of one of this process's panels. It is a test hook
// for the opt-in GOWINDOWMANAGER_NATIVE_PANELS check.
type panelProbe struct {
	WindowNumber                                                  uint32
	Visible, Key, Main, CanBecomeKey, IgnoresMouse, Nonactivating bool
	AppActive, Dark, AppearanceSet, BlurShown                     bool
	Level, BlurMaterial, Rows                                     int
	WindowAlpha, ContentOpacity, BorderWidth                      float64
	Fill                                                          footprintRGBA
}

const (
	panelFootprint   = C.RG_PANEL_FOOTPRINT
	panelSizeWarning = C.RG_PANEL_SIZE_WARNING
	panelStackBadge  = C.RG_PANEL_STACK_BADGE
)

// probePanel reads a panel, false when it has not been created. It is a test hook.
func probePanel(kind int) (panelProbe, bool) {
	var p C.RGPanelProbe
	ok := C.rg_panel_probe(C.int(kind), &p) != 0
	return panelProbe{
		WindowNumber: uint32(p.windowNumber), Visible: bool(p.visible), Key: bool(p.key), Main: bool(p.main),
		CanBecomeKey: bool(p.canBecomeKey), IgnoresMouse: bool(p.ignoresMouse), Nonactivating: bool(p.nonactivating),
		AppActive: bool(p.appActive), Dark: bool(p.dark), AppearanceSet: bool(p.appearanceSet), BlurShown: bool(p.blurShown),
		Level: int(p.level), BlurMaterial: int(p.blurMaterial), Rows: int(p.rows),
		WindowAlpha: float64(p.windowAlpha), ContentOpacity: float64(p.contentOpacity), BorderWidth: float64(p.borderWidth),
		Fill: footprintRGBA{Red: float64(p.fill.red), Green: float64(p.fill.green), Blue: float64(p.fill.blue), Alpha: float64(p.fill.alpha)},
	}, ok
}

// ownWindow is one of this process's on-screen windows as the window server lists it.
type ownWindow struct {
	Number   uint32
	Layer    int
	Alpha    float64
	Onscreen bool
	Bounds   Rect
}

// ownOnscreenWindows lists this process's on-screen windows from
// CGWindowListCopyWindowInfo, in top-left global coordinates. It is a test hook.
func ownOnscreenWindows() []ownWindow {
	var buf [32]C.RGOwnWindow
	n := int(C.rg_own_windows(&buf[0], C.int(len(buf))))
	n = min(n, len(buf))
	out := make([]ownWindow, n)
	for i := range n {
		w := buf[i]
		out[i] = ownWindow{Number: uint32(w.windowNumber), Layer: int(w.layer), Alpha: float64(w.alpha), Onscreen: bool(w.onscreen), Bounds: rectFromNative(w.bounds)}
	}
	return out
}

// spinMainRunLoop runs the main run loop for d, so timers, fades and dispatched hides
// fire. It must be called on the main thread. It is a test hook.
func spinMainRunLoop(d time.Duration) { C.rg_test_spin(C.double(d.Seconds())) }
