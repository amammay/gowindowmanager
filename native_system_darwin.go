//go:build darwin && cgo

package main

/*
#include <stdlib.h>
#include "native_darwin.h"
*/
import "C"
import (
	"errors"
	"fmt"
	"strings"
	"unsafe"
)

// openFileWithDefaultApp opens path with its default application (Finder's open).
func openFileWithDefaultApp(path string) error {
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))
	switch C.rg_open_file(cPath) {
	case -1:
		return fmt.Errorf("could not open %q: the path is not valid UTF-8", path)
	case 0:
		return fmt.Errorf("could not open %s", path)
	}
	return nil
}

// preferredLanguages returns the user's preferred languages in macOS's order, as
// NSLocale reports them, for setDisplayLanguage.
func preferredLanguages() []string {
	var buf [1024]C.char
	if C.rg_preferred_languages(&buf[0], C.int(len(buf))) == 0 {
		return nil
	}
	return strings.Split(C.GoString(&buf[0]), "\n")
}

// nativeStageState reads the Stage Manager preferences through rg_stage_state. A
// failed read reports Stage Manager off, which reserves nothing.
func nativeStageState() stageState {
	var enabled, stripShow, rtl C.bool
	var orientation C.int
	if C.rg_stage_state(&enabled, &stripShow, &orientation, &rtl) != 0 {
		return stageState{}
	}
	return stageState{Enabled: bool(enabled), StripShow: bool(stripShow), Orientation: int(orientation), RTL: bool(rtl)}
}

// nativeStageStripWindowFrames lists the frames of the on-screen windows that the
// WindowManager process owns, which include the Stage Manager strip's windows.
func nativeStageStripWindowFrames() []Rect {
	var frames []Rect
	for _, w := range (darwinCursorSource{}).WindowList(0) {
		if w.OwnerName == "WindowManager" {
			frames = append(frames, w.Frame)
		}
	}
	return frames
}

// nativeStageGroups reads the strip groups through rg_stage_groups, on the display
// frame, or on any display when display is nil. Each group lists its window
// identifiers; a group whose identifiers do not fit the buffers is dropped with the
// rest of the list.
func nativeStageGroups(display *Rect) [][]uint32 {
	var cDisplay *C.RGRect
	if display != nil {
		c := C.RGRect{x: C.double(display.X), y: C.double(display.Y), w: C.double(display.Width), h: C.double(display.Height)}
		cDisplay = &c
	}
	ids := make([]C.uint32_t, 512)
	sizes := make([]C.int, 64)
	var idCount C.int
	n := int(C.rg_stage_groups(cDisplay, &ids[0], C.int(len(ids)), &sizes[0], C.int(len(sizes)), &idCount))
	if n <= 0 {
		return nil
	}
	var groups [][]uint32
	pos := 0
	for i := 0; i < min(n, len(sizes)); i++ {
		size := int(sizes[i])
		if pos+size > int(idCount) {
			break
		}
		group := make([]uint32, size)
		for k := range group {
			group[k] = uint32(ids[pos+k])
		}
		groups = append(groups, group)
		pos += size
	}
	return groups
}

// urlNativeBufferBytes is RG_URL_CAP, the size of the URL buffer the native queue
// copies into. A longer URL is reported as truncated and is never parsed.
const urlNativeBufferBytes = 4096

// darwinURLEvents is the URL event queue of the running listener, backed by the
// kAEGetURL handler, and the confirmation alert of execute-task URLs.
type darwinURLEvents struct{}

// startURLEvents installs the URL handler and returns the queue. The listener
// calls it before its first event pump, so a URL that launched the app is kept.
// startTrustChangeNotifications observes the system's Accessibility change
// notification and returns its delivery count.
func startTrustChangeNotifications() func() uint64 {
	C.rg_trust_notifications_start()
	return func() uint64 { return uint64(C.rg_trust_notifications_count()) }
}

func startURLEvents() urlEventSource {
	C.rg_url_events_start()
	return darwinURLEvents{}
}

func (darwinURLEvents) Take() (urlEvent, bool) {
	var url [urlNativeBufferBytes]C.char
	var bundle [512]C.char
	var bundleAvailable, selfTriggered C.bool
	n := C.rg_url_take(&url[0], C.int(len(url)), &bundle[0], C.int(len(bundle)), &bundleAvailable, &selfTriggered)
	if n == 0 {
		return urlEvent{}, false
	}
	return urlEvent{
		URL:                  C.GoString(&url[0]),
		Truncated:            n == 2,
		FrontmostBundleID:    C.GoString(&bundle[0]),
		HasFrontmostBundleID: bool(bundleAvailable),
		SelfTriggered:        bool(selfTriggered),
	}, true
}

func (darwinURLEvents) Confirm(action, bundleID string) bool {
	title, message, allow, cancel := urlTaskAlertText(action, bundleID)
	cTitle := C.CString(title)
	defer C.free(unsafe.Pointer(cTitle))
	cMessage := C.CString(message)
	defer C.free(unsafe.Pointer(cMessage))
	cAllow := C.CString(allow)
	defer C.free(unsafe.Pointer(cAllow))
	cCancel := C.CString(cancel)
	defer C.free(unsafe.Pointer(cCancel))
	return C.rg_confirm_url_task(cTitle, cMessage, cAllow, cCancel) != 0
}

// nativeSMAppServiceStatus returns the SMAppServiceStatus of the main app, or -1
// when SMAppService is unavailable.
func nativeSMAppServiceStatus() int {
	return int(C.rg_smappservice_status())
}

// nativeSMAppServiceRegister registers the main app as a login item.
func nativeSMAppServiceRegister() error {
	var buf [512]C.char
	if C.rg_smappservice_register(&buf[0], C.int(len(buf))) == 0 {
		return nil
	}
	return errors.New(C.GoString(&buf[0]))
}

// nativeSMAppServiceUnregister removes the main app's login item.
func nativeSMAppServiceUnregister() error {
	var buf [512]C.char
	if C.rg_smappservice_unregister(&buf[0], C.int(len(buf))) == 0 {
		return nil
	}
	return errors.New(C.GoString(&buf[0]))
}

// processMemory reads this process's resident size and physical footprint in bytes.
// It is a test hook for the opt-in GOWINDOWMANAGER_NATIVE_SOAK check.
func processMemory() (resident, footprint uint64, ok bool) {
	var r, f C.uint64_t
	if C.rg_test_memory(&r, &f) != 0 {
		return 0, 0, false
	}
	return uint64(r), uint64(f), true
}
