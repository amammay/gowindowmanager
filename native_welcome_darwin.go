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
)

// accessibilityTrusted reports whether the process is trusted for Accessibility.
func accessibilityTrusted() bool { return C.rg_accessibility_trusted() != 0 }

// promptAccessibility shows the system Accessibility prompt. The onboarding wait
// calls it once, when the listener starts without access.
func promptAccessibility() { C.rg_accessibility_prompt() }

// openAccessibilitySettings opens System Settings at Privacy & Security > Accessibility.
func openAccessibilitySettings() error {
	if C.rg_open_accessibility_settings() == 0 {
		return errors.New("could not open System Settings")
	}
	return nil
}

// pumpEvents runs the application event loop for up to d, so the status menu stays
// responsive while the onboarding waits.
func pumpEvents(d time.Duration) { C.rg_pump_events(C.int(d / time.Millisecond)) }

// runWelcomeNative shows the welcome window modally, with the localized texts, and
// returns its choice.
func runWelcomeNative() welcomeChoice {
	texts := localizedWelcomeTexts()
	heading := C.CString(texts.heading)
	subtitle := C.CString(texts.subtitle)
	recommended := C.CString(texts.recommended)
	spectacle := C.CString(texts.spectacle)
	conflict := C.CString(texts.conflict)
	cycles := C.CString(texts.cycles)
	defer func() {
		for _, p := range []*C.char{heading, subtitle, recommended, spectacle, conflict, cycles} {
			C.free(unsafe.Pointer(p))
		}
	}()
	return welcomeChoice(C.rg_welcome_run(heading, subtitle, recommended, spectacle, conflict, cycles))
}

// welcomeProbe is the welcome window's AppKit and window server state, recorded inside
// its modal loop. It is a test hook for the opt-in GOWINDOWMANAGER_NATIVE_WELCOME check.
type welcomeProbe struct {
	Modal, Key, AppActive, Titled, Closable, TitleHidden, TransparentTitlebar   bool
	Listed, Onscreen, RecommendedHasImage, RecommendedDefault, SpectacleDefault bool
	WindowNumber                                                                uint32
	Layer, ButtonCount                                                          int
	Bounds, ScreenFrame                                                         Rect
	Heading, Recommended, Spectacle                                             string
}

// welcomeTestPress is how armWelcomeTest ends the welcome window's modal loop.
type welcomeTestPress int

const (
	welcomeTestClose       welcomeTestPress = 0
	welcomeTestRecommended welcomeTestPress = 1
	welcomeTestSpectacle   welcomeTestPress = 2
	welcomeTestReturnKey   welcomeTestPress = 3
)

// armWelcomeTest makes the next welcome window record a probe after delay and then end
// with press, inside this process. It is a test hook.
func armWelcomeTest(press welcomeTestPress, delay time.Duration) {
	C.rg_welcome_test_arm(C.int(press), C.double(delay.Seconds()))
}

// takeWelcomeProbe returns the probe the armed welcome window recorded, false when it
// recorded none. It is a test hook.
func takeWelcomeProbe() (welcomeProbe, bool) {
	var p C.RGWelcomeProbe
	ok := C.rg_welcome_test_probe(&p) != 0
	return welcomeProbe{
		Modal: bool(p.modal), Key: bool(p.key), AppActive: bool(p.appActive), Titled: bool(p.titled),
		Closable: bool(p.closable), TitleHidden: bool(p.titleHidden), TransparentTitlebar: bool(p.transparentTitlebar),
		Listed: bool(p.listed), Onscreen: bool(p.onscreen), RecommendedHasImage: bool(p.recommendedHasImage),
		RecommendedDefault: bool(p.recommendedDefault), SpectacleDefault: bool(p.spectacleDefault),
		WindowNumber: uint32(p.windowNumber), Layer: int(p.layer), ButtonCount: int(p.buttonCount),
		Bounds: rectFromNative(p.bounds), ScreenFrame: rectFromNative(p.screenFrame),
		Heading: C.GoString(&p.heading[0]), Recommended: C.GoString(&p.recommended[0]), Spectacle: C.GoString(&p.spectacle[0]),
	}, ok
}
