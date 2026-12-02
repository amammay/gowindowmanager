//go:build !darwin || !cgo

package main

import (
	"errors"
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"github.com/amammay/gowindowmanager/internal/snapdrag"
	"github.com/amammay/gowindowmanager/internal/stackbadge"
	"time"

	"github.com/amammay/gowindowmanager/internal/textutil"
	"github.com/amammay/gowindowmanager/internal/winanim"
)

type unavailableHotkeys struct{}

func newHotkeySource([]Shortcut) hotkeySource { return &unavailableHotkeys{} }

// listenerWake does nothing without the native listener.
func listenerWake() {}
func (*unavailableHotkeys) Start() error {
	return errors.New("global hotkeys require macOS with cgo enabled")
}
func (*unavailableHotkeys) StartWithShortcuts([]Shortcut) error {
	return errors.New("global hotkeys require macOS with cgo enabled")
}
func (*unavailableHotkeys) Next(time.Duration) (Shortcut, error) {
	return Shortcut{}, errors.New("global hotkeys require macOS with cgo enabled")
}
func (*unavailableHotkeys) Stop() error { return nil }

// Without native support the menu bar cannot start, so the onboarding never runs,
// and the Accessibility functions report that access is not needed.
func accessibilityTrusted() bool { return true }

// localizedStandardCompare stands in for Foundation's order without cgo.
func localizedStandardCompare(a, b string) int { return textutil.NaturalCompare(a, b) }

func promptAccessibility() {}

func openAccessibilitySettings() error {
	return errors.New("opening System Settings requires macOS with cgo enabled")
}

func pumpEvents(time.Duration) {}

func cursorLocation() (float64, float64, bool) { return 0, 0, false }

func warpCursor(x, y float64) bool { return false }

func missionControlActive() bool { return false }

// frontmostBundleID reports no frontmost application, so no shortcut is paused.
func frontmostBundleID() (string, bool) { return "", false }

func commandFrontmostBundleID() (string, bool) { return "", false }

// screensHaveSeparateSpaces reports macOS's default, so combined display mode
// never activates without the native query.
func screensHaveSeparateSpaces() bool { return true }

// dockInfoCached reports no Dock reading without the native query.
func dockInfoCached() (Rect, bool, bool) { return Rect{}, false, false }

func displays() ([]Display, int, error) {
	return nil, 0, errors.New("window placement requires macOS with cgo enabled")
}

type focusedWindow struct{ frame Rect }

func (*focusedWindow) AppBundleID() (string, bool) { return "", false }
func (*focusedWindow) ApplicationWindows() ([]historyWindow, error) {
	return nil, errors.New("multi-window operations require macOS with cgo enabled")
}
func (*focusedWindow) AllWindows() ([]historyWindow, error) {
	return nil, errors.New("multi-window operations require macOS with cgo enabled")
}
func (*focusedWindow) AllWindowsUnfiltered() ([]historyWindow, error) {
	return nil, errors.New("multi-window operations require macOS with cgo enabled")
}
func (w *focusedWindow) Frame() Rect           { return w.frame }
func (w *focusedWindow) Apply(r Rect) error    { return w.apply(r) }
func (*focusedWindow) Same(historyWindow) bool { return false }
func (*focusedWindow) Close()                  {}

func openFocused() (*focusedWindow, error) {
	return nil, errors.New("window placement requires macOS with cgo enabled")
}
func (*focusedWindow) close() {}
func (*focusedWindow) BringToFront() error {
	return errors.New("window bring-to-front requires macOS with cgo enabled")
}
func (*focusedWindow) apply(Rect) error {
	return errors.New("window placement requires macOS with cgo enabled")
}

// unavailableTitleBar reports that title bar double-click needs the native
// tap, so the listener never acts on a click.
type unavailableTitleBar struct{}

func newTitleBarNative() titleBarNative { return unavailableTitleBar{} }

func (unavailableTitleBar) Start() error {
	return errors.New("title bar double-click requires macOS with cgo enabled")
}
func (unavailableTitleBar) Stop()                        {}
func (unavailableTitleBar) Take() (Point, bool)          { return Point{}, false }
func (unavailableTitleBar) TakeMouseDown() (Point, bool) { return Point{}, false }
func (unavailableTitleBar) TakeTabButtonChange() (time.Time, bool) {
	return time.Time{}, false
}
func (unavailableTitleBar) TakeSequenceReset() bool           { return false }
func (unavailableTitleBar) SettleClick()                      {}
func (unavailableTitleBar) SystemDoubleClickActionNone() bool { return false }
func (unavailableTitleBar) Hit(Point) (titleBarHit, error) {
	return titleBarHit{}, errors.New("title bar double-click requires macOS with cgo enabled")
}

// unavailableMenuBar reports that the menu bar status item needs the native
// AppKit bridge, which is absent without macOS and cgo.
type unavailableMenuBar struct{}

func newMenuBarNative() menuBarNative { return unavailableMenuBar{} }

func (unavailableMenuBar) Start() error {
	return errors.New("menu bar status item requires macOS with cgo enabled")
}
func (unavailableMenuBar) Stop()                                             {}
func (unavailableMenuBar) SetMenu([]menuEntry)                               {}
func (unavailableMenuBar) Take() (menuBarClick, bool)                        { return menuBarClick{}, false }
func (unavailableMenuBar) ClickButton()                                      {}
func (unavailableMenuBar) TakeRemoved() bool                                 { return false }
func (unavailableMenuBar) SetPresenter(func(menuOpenInput) menuPresentation) {}

// unavailableSettingsWindow reports that the settings window needs the native
// darwin build.
type unavailableSettingsWindow struct{}

func newSettingsWindowNative() settingsWindowNative { return unavailableSettingsWindow{} }

func (unavailableSettingsWindow) Show([]byte) error {
	return errors.New("the settings window requires macOS with cgo")
}
func (unavailableSettingsWindow) Update([]byte) {}
func (unavailableSettingsWindow) Take() (settingsWindowChange, bool) {
	return settingsWindowChange{}, false
}
func (unavailableSettingsWindow) Close() {}

// openFileWithDefaultApp needs the native open; without it a relaunch cannot open
// the configuration file.
func openFileWithDefaultApp(string) error {
	return errors.New("opening a file needs macOS with cgo enabled")
}

// unavailableGreenButton reports that the green button override needs the
// native tap, so the listener never consumes a click.
type unavailableGreenButton struct{}

func newGreenButtonNative() greenButtonNative { return unavailableGreenButton{} }

func (unavailableGreenButton) Start() error {
	return errors.New("green button override requires macOS with cgo enabled")
}
func (unavailableGreenButton) Stop()                       {}
func (unavailableGreenButton) Take() (historyWindow, bool) { return nil, false }

// unavailableAppActivation has no workspace observer, so only the fallback reads
// run, and they report no frontmost application.
type unavailableAppActivation struct{}

func newAppActivationNative() appActivationNative { return unavailableAppActivation{} }

func (unavailableAppActivation) Start() error {
	return errors.New("application activation notifications require macOS with cgo enabled")
}
func (unavailableAppActivation) Stop()                     {}
func (unavailableAppActivation) Take() (appIdentity, bool) { return appIdentity{}, false }

// unavailableNewWindow reports that the new window action needs the native
// observers, so the listener never places a new window.
type unavailableNewWindow struct{}

func newNewWindowNative() newWindowNative { return unavailableNewWindow{} }

func (unavailableNewWindow) Start() error {
	return errors.New("new window action requires macOS with cgo enabled")
}
func (unavailableNewWindow) Stop()                       {}
func (unavailableNewWindow) RunningApps() []newWindowApp { return nil }
func (unavailableNewWindow) Observe(int) int             { return -1 }
func (unavailableNewWindow) Unobserve(int)               {}
func (unavailableNewWindow) EnqueueExisting(int) error {
	return errors.New("new window action requires macOS with cgo enabled")
}
func (unavailableNewWindow) TakeWorkspaceEvents() []newWindowWorkspaceEvent { return nil }
func (unavailableNewWindow) Take(time.Duration) (historyWindow, bool, bool) {
	return nil, false, false
}

// unavailableStackCycle reports that stacked-window cycling needs the window
// list and Accessibility raise, so the listener never raises a window.
type unavailableStackCycle struct{}

var errStackCycleNative = errors.New("cycle-stacked-windows is unsupported on this platform; it requires macOS with cgo enabled")

func newStackCycleNative() stackCycleNative { return unavailableStackCycle{} }

// unavailableEnhancedUI reports no frontmost application, so the activation policy
// never writes. Window writes never reach it: focusedWindow.apply is unavailable.
type unavailableEnhancedUI struct{}

func newEnhancedUINative() enhancedUIActivationNative { return unavailableEnhancedUI{} }

func (unavailableEnhancedUI) FrontmostProcess() (int, string, bool) { return 0, "", false }
func (unavailableEnhancedUI) AssistiveTechnologyEnabled() bool      { return false }
func (unavailableEnhancedUI) SetEnhancedUI(int, bool) error {
	return errors.New("enhancedUI requires macOS with cgo enabled")
}

func (unavailableStackCycle) Windows() ([]stackCycleWindow, error) { return nil, errStackCycleNative }
func (unavailableStackCycle) WindowID(historyWindow) (stackWindowID, error) {
	return 0, errStackCycleNative
}
func (unavailableStackCycle) Raise(int, stackWindowID, []int) error { return errStackCycleNative }

// unavailableTodo reports that the Todo reflow needs the Accessibility windows of
// the Todo application, so the reflow never moves a window.
type unavailableTodo struct{}

var errTodoNative = errors.New("left-todo and right-todo require macOS with cgo enabled")

func newTodoNative() todoNative { return unavailableTodo{} }

func (unavailableTodo) TodoWindows(string) ([]historyWindow, error) { return nil, errTodoNative }
func (unavailableTodo) WindowID(historyWindow) (stackWindowID, error) {
	return 0, errTodoNative
}

// unavailableSnapFootprint is the preview overlay without macOS. The drag tap
// never starts here, so the overlay is never shown.
type unavailableSnapFootprint struct{}

func newSnapFootprintNative() snapFootprintNative { return unavailableSnapFootprint{} }

func (unavailableSnapFootprint) Show(Rect, footprintPresentation) {}

func (unavailableSnapFootprint) Hold(uint32) bool { return false }
func (unavailableSnapFootprint) Hide()            {}
func (unavailableSnapFootprint) Close()           {}

// Accessibility reports no reduced motion or transparency, which the stub never
// draws with.
func (unavailableSnapFootprint) Accessibility() footprintAccessibility {
	return footprintAccessibility{}
}

// hapticAlignment does nothing without macOS, where the drag tap never starts.
func hapticAlignment() {}

// unavailableSnapTap reports that drag snapping needs the native tap, so the
// listener never acts on a drag.
type unavailableSnapTap struct{}

var errSnapTapNative = errors.New("drag snapping requires macOS with cgo enabled")

func newSnapTapNative() snapTapNative { return unavailableSnapTap{} }

func snapEventClock() float64 { return winanim.DefaultClock() }

func (unavailableSnapTap) Start(snapMissionControl) error       { return errSnapTapNative }
func (unavailableSnapTap) Stop()                                {}
func (unavailableSnapTap) SetMissionControl(snapMissionControl) {}
func (unavailableSnapTap) Take() []snapdrag.Event               { return nil }
func (unavailableSnapTap) Hit(snaparea.Point, uint32, cursorLookupOptions) (historyWindow, bool) {
	return nil, false
}
func (unavailableSnapTap) CursorLocation() (snaparea.Point, bool)      { return snaparea.Point{}, false }
func (unavailableSnapTap) ServerFrame(uint32) (Rect, bool)             { return Rect{}, false }
func (unavailableSnapTap) WindowID(historyWindow) (uint32, bool)       { return 0, false }
func (unavailableSnapTap) CurrentFrame(historyWindow) (Rect, bool)     { return Rect{}, false }
func (unavailableSnapTap) Retain(historyWindow) (historyWindow, bool)  { return nil, false }
func (unavailableSnapTap) SetFrame(historyWindow, Rect, bool) error    { return errSnapTapNative }
func (unavailableSnapTap) Refresh(w historyWindow) historyWindow       { return w }
func (unavailableSnapTap) FocusedWindowFullScreen() (bool, Rect, bool) { return false, Rect{}, false }

// newCooperativeWindowsNative is nil without the native layer, which keeps
// cooperative corner resize off there: no window can take part.
func newCooperativeWindowsNative() coopWindowSource { return nil }

// unavailableMouseButtons reports that mouse-button shortcuts need the native
// event tap, which exists only with macOS and cgo.
type unavailableMouseButtons struct{}

func newMouseButtonNative() mouseButtonNative { return unavailableMouseButtons{} }

func (unavailableMouseButtons) Start() error {
	return errors.New("mouse button shortcuts require macOS with cgo enabled")
}
func (unavailableMouseButtons) Stop()                           {}
func (unavailableMouseButtons) Bind([]mouseButtonBinding) error { return nil }
func (unavailableMouseButtons) Held() bool                      { return false }
func (unavailableMouseButtons) Take() (mouseButtonPress, bool)  { return mouseButtonPress{}, false }
func (unavailableMouseButtons) Beep()                           {}
func (unavailableMouseButtons) WindowAt(Point, uint32, cursorLookupOptions) (historyWindow, error) {
	return nil, errors.New("mouse button shortcuts require macOS with cgo enabled")
}

// unavailableStackBadge reports that the stack badge needs the window list and the
// list panel, so the badge never shows without macOS and cgo.
type unavailableStackBadge struct{}

var errStackBadgeNative = errors.New("the stacked window badge requires macOS with cgo enabled")

func newStackBadgeNative() stackBadgeNative { return unavailableStackBadge{} }

func (unavailableStackBadge) Cursor() (stackbadge.Point, bool)     { return stackbadge.Point{}, false }
func (unavailableStackBadge) Windows() ([]stackCycleWindow, error) { return nil, errStackBadgeNative }
func (unavailableStackBadge) Screens() ([]Display, error)          { return nil, errStackBadgeNative }
func (unavailableStackBadge) Title(stackCycleWindow) (string, string) {
	return "", ""
}
func (unavailableStackBadge) Show([]stackbadge.Row, int, stackbadge.Rect) error {
	return errStackBadgeNative
}
func (unavailableStackBadge) Select(int)                     {}
func (unavailableStackBadge) Hide()                          {}
func (unavailableStackBadge) Visible() bool                  { return false }
func (unavailableStackBadge) IsKey() bool                    { return false }
func (unavailableStackBadge) MakeKey()                       {}
func (unavailableStackBadge) Take() (stackbadge.Event, bool) { return stackbadge.Event{}, false }
func (unavailableStackBadge) Focus(int, stackWindowID) error { return errStackBadgeNative }

// unavailableSizeWarning is the minimum window size notice without macOS. No
// placement reaches the post-write check here, so the notice is never shown.
type unavailableSizeWarning struct{}

func newSizeWarningNative() sizeWarningNative { return unavailableSizeWarning{} }

// preferredLanguages reports no preferred language, so the desktop UI stays English
// without the native query.
func preferredLanguages() []string { return nil }

// runWelcomeNative reports that the welcome window is unavailable. The menu bar, and
// so the onboarding that leads to the window, cannot start without native support.
func runWelcomeNative() welcomeChoice { return welcomeUnavailable }

func (unavailableSizeWarning) Show(Rect) {}
func (unavailableSizeWarning) Hide()     {}

// Without native support Stage Manager is off: nothing is reserved and no strip
// group is found.
func nativeStageState() stageState         { return stageState{} }
func nativeStageStripWindowFrames() []Rect { return nil }
func nativeStageGroups(*Rect) [][]uint32   { return nil }

// windowServerFrame has no WindowServer to read without native support.
func windowServerFrame(uint32) (Rect, bool) { return Rect{}, false }

// reduceMotionEnabled reports no Reduce Motion without native support.
func reduceMotionEnabled() bool { return false }

// builtInAssistiveTechnologyEnabled reports no VoiceOver or Switch Control without native support.
func builtInAssistiveTechnologyEnabled() bool { return false }

// frontmostProcessID reports no focused application without native support.
func frontmostProcessID() (int32, bool) { return 0, false }

// startURLEvents reports no URL queue without native support, so URL actions are
// not delivered to the listener.
func startURLEvents() urlEventSource { return nil }

// startTrustChangeNotifications reports no change notification without native
// support, so the trust monitor samples on its interval.
func startTrustChangeNotifications() func() uint64 { return nil }

// processLaunchTime is unavailable without native support. Window animation needs the
// native layer, so the launch-time identity check never runs.
func processLaunchTime(int) (float64, bool) { return 0, false }

// SMAppService needs macOS with cgo, so without it the status is -1 (unavailable)
// and the selection keeps the LaunchAgent.
func nativeSMAppServiceStatus() int { return -1 }

func nativeSMAppServiceRegister() error {
	return errors.New("SMAppService requires macOS with cgo enabled")
}

func nativeSMAppServiceUnregister() error {
	return errors.New("SMAppService requires macOS with cgo enabled")
}
