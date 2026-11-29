package main

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
)

// fakeCursorSource stands in for cursorWindowSource. Each window it returns has a
// handle whose closes are counted on its state, so a test checks that the chosen
// handle is left open and every other one is closed.
type fakeCursorSource struct {
	bundleID   string
	bundleOK   bool
	pid        int
	pidOK      bool
	list       []cursorWindowInfo
	own        []uint32
	element    *cursorWindow
	apps       map[int][]cursorWindow
	listCalls  int
	elemCalls  int
	appCalls   []int
	bundleRead int
	listedIDs  []uint32
}

func (f *fakeCursorSource) FrontmostBundleID() (string, bool) {
	f.bundleRead++
	return f.bundleID, f.bundleOK
}

func (f *fakeCursorSource) FrontmostPID() (int, bool) { return f.pid, f.pidOK }

func (f *fakeCursorSource) WindowList(windowID uint32) []cursorWindowInfo {
	f.listCalls++
	f.listedIDs = append(f.listedIDs, windowID)
	return f.list
}

func (f *fakeCursorSource) OwnWindowIDs() []uint32 { return f.own }

func (f *fakeCursorSource) ElementWindow(Point) (cursorWindow, bool) {
	f.elemCalls++
	if f.element == nil {
		return cursorWindow{}, false
	}
	return *f.element, true
}

func (f *fakeCursorSource) AppWindows(pid int) []cursorWindow {
	f.appCalls = append(f.appCalls, pid)
	return f.apps[pid]
}

// cursorTestWindow is an AX window with a handle whose closes are counted.
func cursorTestWindow(name string, id uint32, pid int, frame Rect) cursorWindow {
	return cursorWindow{
		ID:     id,
		PID:    pid,
		Frame:  frame,
		Window: &fakeWindow{state: &fakeWindowState{id: name, frame: frame}, snapshot: frame},
	}
}

// closes reports how many times the handle of a window was closed.
func closes(w cursorWindow) int {
	if w.Window == nil {
		return 0
	}
	return w.Window.(*fakeWindow).state.closed
}

// assertOwnership checks that the returned handle is open, and that every other
// window the lookup was given is closed exactly once.
func assertOwnership(t *testing.T, got historyWindow, ok bool, all []cursorWindow) {
	t.Helper()
	for _, w := range all {
		if ok && got != nil && w.Window == got {
			if closes(w) != 0 {
				require.FailNowf(t, "test failure", "returned window %v was closed %d times; want 0", w.ID, closes(w))
			}
			continue
		}
		if closes(w) != 1 {
			require.FailNowf(t, "test failure", "window %d closed %d times; want 1", w.ID, closes(w))
		}
	}
}

// winInfo is a normal, visible window of an application.
func winInfo(id uint32, pid int, frame Rect) cursorWindowInfo {
	return cursorWindowInfo{ID: id, PID: pid, Level: 0, Alpha: 1, OwnerName: "App", Frame: frame}
}

var (
	cursorAt       = Point{X: 50, Y: 50}
	cursorBig      = Rect{X: 0, Y: 0, Width: 400, Height: 400}
	cursorSmall    = Rect{X: 10, Y: 10, Width: 100, Height: 100}
	cursorElsewher = Rect{X: 600, Y: 600, Width: 100, Height: 100}
)

func boolPtr(v bool) *bool { return &v }

func TestSystemWideFirstDecision(t *testing.T) {
	apps := []string{"org.languagetool.desktop", "com.microsoft.teams2"}
	tests := []struct {
		name   string
		set    *bool
		bundle string
		ok     bool
		want   bool
	}{
		{"explicit true wins outside the list", boolPtr(true), "com.example", true, true},
		{"explicit false wins inside the list", boolPtr(false), "com.microsoft.teams2", true, false},
		{"not set and listed app", nil, "com.microsoft.teams2", true, true},
		{"not set and unlisted app", nil, "com.example", true, false},
		{"not set and no frontmost identifier", nil, "", false, false},
		{"not set and listed name in another case", nil, "COM.MICROSOFT.TEAMS2", true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := &fakeCursorSource{bundleID: tt.bundle, bundleOK: tt.ok}
			got := systemWideMouseDownFirst(src, cursorLookupOptions{SystemWideMouseDown: tt.set, SystemWideMouseDownApps: apps})
			require.Equalf(t, tt.want, got, "systemWideFirst = %v; want %v", got, tt.want)
		})
	}
	// An explicit setting never reads the frontmost application.
	src := &fakeCursorSource{bundleID: "com.microsoft.teams2", bundleOK: true}
	systemWideMouseDownFirst(src, cursorLookupOptions{SystemWideMouseDown: boolPtr(false), SystemWideMouseDownApps: apps})
	if src.bundleRead != 0 {
		require.FailNowf(t, "test failure", "explicit setting read the frontmost application %d times", src.bundleRead)
	}
}

func TestSystemWideFirstSelectsElementWindow(t *testing.T) {
	element := cursorTestWindow("element", 7, 100, cursorSmall)
	info := cursorTestWindow("info", 8, 200, cursorBig)
	src := &fakeCursorSource{
		element: &element,
		list:    []cursorWindowInfo{winInfo(8, 200, cursorBig)},
		apps:    map[int][]cursorWindow{200: {info}},
	}
	got, ok := windowUnderCursor(src, cursorLookupOptions{SystemWideMouseDown: boolPtr(true)}, cursorAt, 0)
	require.Falsef(t, !ok || got != element.Window, "got %v, %v; want the element window", got, ok)
	if src.listCalls != 0 {
		require.FailNowf(t, "test failure", "window server list read %d times; system-wide first must return the element window before it", src.listCalls)
	}
	if len(src.appCalls) != 0 {
		require.FailNowf(t, "test failure", "app windows read for %v; want none", src.appCalls)
	}
	assertOwnership(t, got, ok, []cursorWindow{element})
}

func TestSystemWideFirstElementRejectedByEventWindow(t *testing.T) {
	element := cursorTestWindow("element", 7, 100, cursorSmall)
	info := cursorTestWindow("info", 8, 200, cursorBig)
	src := &fakeCursorSource{
		element: &element,
		list:    []cursorWindowInfo{winInfo(8, 200, cursorBig)},
		apps:    map[int][]cursorWindow{200: {info}},
	}
	got, ok := windowUnderCursor(src, cursorLookupOptions{SystemWideMouseDown: boolPtr(true)}, cursorAt, 8)
	require.Falsef(t, !ok || got != info.Window, "got %v, %v; want the event window 8 from the window server", got, ok)
	assertOwnership(t, got, ok, []cursorWindow{element, info})
}

func TestElementWindowAcceptance(t *testing.T) {
	element := cursorTestWindow("element", 7, 100, cursorSmall)
	tests := []struct {
		name    string
		event   uint32
		wantOK  bool
		closed  bool
		comment string
	}{
		{"no event window accepts", 0, true, false, "eventWindowID nil accepts any element window"},
		{"matching event window accepts", 7, true, false, "identifier match"},
		{"mismatched event window rejects and closes", 9, false, true, "identifier mismatch"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := &fakeCursorSource{element: &element, pid: 0, pidOK: false}
			got, ok := elementWindowUnderCursor(src, cursorAt, tt.event)
			require.Equalf(t, tt.wantOK, ok, "ok = %v; want %v", ok, tt.wantOK)
			if tt.closed != (closes(element) == 1) {
				require.FailNowf(t, "test failure", "closed = %d; want closed %v", closes(element), tt.closed)
			}
			if ok {
				closeCursorWindow(got)
			}
			// Reset the count so the next case starts clean.
			element.Window.(*fakeWindow).state.closed = 0
		})
	}
}

func TestWindowServerInfoResolvesByIdentifier(t *testing.T) {
	a := cursorTestWindow("a", 11, 300, cursorSmall)
	b := cursorTestWindow("b", 12, 300, cursorBig)
	src := &fakeCursorSource{
		list: []cursorWindowInfo{winInfo(12, 300, cursorBig)},
		apps: map[int][]cursorWindow{300: {a, b}},
	}
	got, ok := windowUnderCursor(src, cursorLookupOptions{SystemWideMouseDown: boolPtr(false)}, cursorAt, 0)
	require.Falsef(t, !ok || got != b.Window, "got %v, %v; want window 12 by identifier", got, ok)
	if !reflect.DeepEqual(src.appCalls, []int{300}) {
		require.FailNowf(t, "test failure", "app windows read for %v; want [300]", src.appCalls)
	}
	assertOwnership(t, got, ok, []cursorWindow{a, b})
}

func TestWindowServerInfoFrameEqualityOnlyWithoutEventWindow(t *testing.T) {
	// The Accessibility window has no matching identifier but the same frame.
	framed := cursorTestWindow("framed", 0, 300, cursorBig)
	src := &fakeCursorSource{
		list: []cursorWindowInfo{winInfo(12, 300, cursorBig)},
		apps: map[int][]cursorWindow{300: {framed}},
	}
	got, ok := windowUnderCursor(src, cursorLookupOptions{SystemWideMouseDown: boolPtr(false)}, cursorAt, 0)
	require.Falsef(t, !ok || got != framed.Window, "no event id: got %v, %v; want the window with the equal frame", got, ok)
	assertOwnership(t, got, ok, []cursorWindow{framed})

	// With an event window, the frame fallback is not used, so the lookup falls
	// through. The element is missing and the frontmost application has no window.
	framed2 := cursorTestWindow("framed2", 0, 300, cursorBig)
	src2 := &fakeCursorSource{
		list: []cursorWindowInfo{winInfo(12, 300, cursorBig)},
		apps: map[int][]cursorWindow{300: {framed2}},
	}
	got2, ok2 := windowUnderCursor(src2, cursorLookupOptions{SystemWideMouseDown: boolPtr(false)}, cursorAt, 12)
	require.Falsef(t, ok2, "event id: got %v; want no window by frame", got2)
	assertOwnership(t, got2, ok2, []cursorWindow{framed2})
}

func TestWindowInfoFilters(t *testing.T) {
	inside := cursorBig
	tests := []struct {
		name    string
		info    cursorWindowInfo
		ignored []uint32
		event   uint32
		want    bool
	}{
		{"plain window contains point", winInfo(1, 1, inside), nil, 0, true},
		{"level 20 accepted", cursorWindowInfo{ID: 1, Level: 20, Alpha: 1, Frame: inside}, nil, 0, true},
		{"level 21 is Notification Center and skipped", cursorWindowInfo{ID: 1, Level: 21, Alpha: 1, Frame: inside}, nil, 0, false},
		{"transparent window skipped", cursorWindowInfo{ID: 1, Level: 0, Alpha: 0, Frame: inside}, nil, 0, false},
		{"own overlay skipped", winInfo(1, 1, inside), []uint32{1}, 0, false},
		{"Dock skipped", cursorWindowInfo{ID: 1, Alpha: 1, OwnerName: "Dock", Frame: inside}, nil, 0, false},
		{"WindowManager skipped", cursorWindowInfo{ID: 1, Alpha: 1, OwnerName: "WindowManager", Frame: inside}, nil, 0, false},
		{"Notification Center is not excluded here", cursorWindowInfo{ID: 1, Alpha: 1, OwnerName: "Notification Center", Frame: inside}, nil, 0, true},
		{"frame not containing point", winInfo(1, 1, Rect{X: 100, Y: 100, Width: 10, Height: 10}), nil, 0, false},
		{"right edge excluded", winInfo(1, 1, Rect{X: 0, Y: 0, Width: 50, Height: 100}), nil, 0, false},
		{"bottom edge excluded", winInfo(1, 1, Rect{X: 0, Y: 0, Width: 100, Height: 50}), nil, 0, false},
		{"left edge included", winInfo(1, 1, Rect{X: 50, Y: 0, Width: 100, Height: 100}), nil, 0, true},
		{"event id matches regardless of frame", winInfo(9, 1, Rect{X: 900, Y: 900, Width: 1, Height: 1}), nil, 9, true},
		{"event id mismatch skipped", winInfo(8, 1, inside), nil, 9, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, ok := windowInfoUnderCursor(cursorAt, []cursorWindowInfo{tt.info}, tt.event, tt.ignored)
			require.Equalf(t, tt.want, ok, "ok = %v; want %v", ok, tt.want)
		})
	}
}

func TestWindowInfoFirstInStackingOrder(t *testing.T) {
	list := []cursorWindowInfo{
		{ID: 1, Alpha: 1, Frame: cursorBig, OwnerName: "Dock"},
		winInfo(2, 1, cursorBig),
		winInfo(3, 1, cursorBig),
	}
	got, ok := windowInfoUnderCursor(cursorAt, list, 0, nil)
	require.Falsef(t, !ok || got.ID != 2, "got %v, %v; want the first eligible window, 2", got.ID, ok)
}

func TestWindowServerListDecisionAndOwnership(t *testing.T) {
	// The overlay is in front of the window and must not be chosen.
	a := cursorTestWindow("a", 21, 400, cursorBig)
	src := &fakeCursorSource{
		own:  []uint32{5},
		list: []cursorWindowInfo{winInfo(5, 500, cursorBig), winInfo(21, 400, cursorBig)},
		apps: map[int][]cursorWindow{400: {a}},
	}
	got, ok := windowUnderCursor(src, cursorLookupOptions{SystemWideMouseDown: boolPtr(false)}, cursorAt, 0)
	require.Falsef(t, !ok || got != a.Window, "got %v, %v; want window 21 under the overlay", got, ok)
	if len(src.appCalls) != 1 || src.appCalls[0] != 400 {
		require.FailNowf(t, "test failure", "app windows read for %v; want only the window's process 400", src.appCalls)
	}
	assertOwnership(t, got, ok, []cursorWindow{a})
}

func TestWindowServerListReceivesEventWindow(t *testing.T) {
	src := &fakeCursorSource{}
	windowUnderCursor(src, cursorLookupOptions{SystemWideMouseDown: boolPtr(false)}, cursorAt, 42)
	if !reflect.DeepEqual(src.listedIDs, []uint32{42}) {
		require.FailNowf(t, "test failure", "list asked for %v; want [42]", src.listedIDs)
	}
}

func TestElementFallbackWhenNotSystemWide(t *testing.T) {
	element := cursorTestWindow("element", 7, 100, cursorSmall)
	src := &fakeCursorSource{element: &element}
	got, ok := windowUnderCursor(src, cursorLookupOptions{SystemWideMouseDown: boolPtr(false)}, cursorAt, 0)
	require.Falsef(t, !ok || got != element.Window, "got %v, %v; want the element fallback", got, ok)
	assertOwnership(t, got, ok, []cursorWindow{element})
}

func TestElementFallbackRejectedByEventWindowAndFrontmostFallsBack(t *testing.T) {
	element := cursorTestWindow("element", 7, 100, cursorSmall)
	front := cursorTestWindow("front", 9, 100, cursorBig)
	src := &fakeCursorSource{
		element: &element,
		pid:     100,
		pidOK:   true,
		apps:    map[int][]cursorWindow{100: {front}},
	}
	got, ok := windowUnderCursor(src, cursorLookupOptions{SystemWideMouseDown: boolPtr(false)}, cursorAt, 9)
	require.Falsef(t, !ok || got != front.Window, "got %v, %v; want the frontmost window 9", got, ok)
	assertOwnership(t, got, ok, []cursorWindow{element, front})
}

func TestFrontmostFallbackSmallestContainingWindow(t *testing.T) {
	big := cursorTestWindow("big", 1, 100, cursorBig)
	small := cursorTestWindow("small", 2, 100, cursorSmall)
	tie := cursorTestWindow("tie", 3, 100, cursorSmall)
	away := cursorTestWindow("away", 4, 100, cursorElsewher)
	src := &fakeCursorSource{pid: 100, pidOK: true, apps: map[int][]cursorWindow{100: {big, small, tie, away}}}
	got, ok := frontWindowUnderCursor(src, cursorAt, 0)
	require.Falsef(t, !ok || got.Window != small.Window, "got %v, %v; want the first of the smallest containing windows, 2", got.ID, ok)
	assertOwnership(t, got.Window, true, []cursorWindow{big, small, tie, away})
	closeCursorWindow(got)
}

func TestFrontmostFallbackEventWindowSelectsByIdentifier(t *testing.T) {
	small := cursorTestWindow("small", 2, 100, cursorSmall)
	away := cursorTestWindow("away", 4, 100, cursorElsewher)
	src := &fakeCursorSource{pid: 100, pidOK: true, apps: map[int][]cursorWindow{100: {small, away}}}
	got, ok := frontWindowUnderCursor(src, cursorAt, 4)
	require.Falsef(t, !ok || got.Window != away.Window, "got %v, %v; want window 4 by identifier even outside the point", got.ID, ok)
	assertOwnership(t, got.Window, true, []cursorWindow{small, away})
	closeCursorWindow(got)

	fresh := cursorTestWindow("fresh", 2, 100, cursorSmall)
	none := &fakeCursorSource{pid: 100, pidOK: true, apps: map[int][]cursorWindow{100: {fresh}}}
	{
		_, ok := frontWindowUnderCursor(none, cursorAt, 99)
		require.False(t, ok, "event window 99 is not among the frontmost windows; want none")
	}
	assertOwnership(t, nil, false, []cursorWindow{fresh})
}

func TestFrontmostFallbackNeedsContainingWindow(t *testing.T) {
	away := cursorTestWindow("away", 4, 100, cursorElsewher)
	src := &fakeCursorSource{pid: 100, pidOK: true, apps: map[int][]cursorWindow{100: {away}}}
	{
		_, ok := frontWindowUnderCursor(src, cursorAt, 0)
		require.False(t, ok, "no frontmost window contains the point; want none")
	}
	assertOwnership(t, nil, false, []cursorWindow{away})

	unknown := &fakeCursorSource{}
	{
		_, ok := frontWindowUnderCursor(unknown, cursorAt, 0)
		require.False(t, ok, "no frontmost application; want none")
	}
}

func TestWindowUnderCursorNil(t *testing.T) {
	// No element is at the point, the window server's window does not contain it,
	// and the frontmost windows all lie elsewhere.
	for _, systemWide := range []bool{true, false} {
		far := cursorTestWindow("far", 8, 200, cursorElsewher)
		front := cursorTestWindow("front", 9, 100, cursorElsewher)
		src := &fakeCursorSource{
			list:  []cursorWindowInfo{winInfo(8, 200, cursorElsewher)},
			apps:  map[int][]cursorWindow{100: {front}, 200: {far}},
			pid:   100,
			pidOK: true,
		}
		got, ok := windowUnderCursor(src, cursorLookupOptions{SystemWideMouseDown: boolPtr(systemWide)}, cursorAt, 0)
		require.Falsef(t, ok || got != nil, "systemWide %v: got %v, %v; want nil", systemWide, got, ok)
		// The window server's window lies elsewhere, so its process is never read.
		if len(src.appCalls) != 1 || src.appCalls[0] != 100 {
			require.FailNowf(t, "test failure", "systemWide %v: app windows read for %v; want only the frontmost 100", systemWide, src.appCalls)
		}
		assertOwnership(t, nil, false, []cursorWindow{front})
	}
}

func TestWindowUnderCursorSystemWideNotSetUsesApplicationList(t *testing.T) {
	// The element and the window-server window are different windows, so the test
	// shows which lookup ran first.
	element := cursorTestWindow("element", 7, 100, cursorSmall)
	info := cursorTestWindow("info", 8, 200, cursorBig)
	apps := []string{"org.languagetool.desktop"}

	listed := &fakeCursorSource{bundleID: "org.languagetool.desktop", bundleOK: true, element: &element,
		list: []cursorWindowInfo{winInfo(8, 200, cursorBig)}, apps: map[int][]cursorWindow{200: {info}}}
	got, ok := windowUnderCursor(listed, cursorLookupOptions{SystemWideMouseDownApps: apps}, cursorAt, 0)
	if !ok || got != element.Window || listed.listCalls != 0 {
		require.FailNowf(t, "test failure", "listed app: got %v, %v with %d list reads; want the element first", got, ok, listed.listCalls)
	}
	got.Close()

	// The element is the window the system reports, so the window server's window is
	// found first and the element is only a fallback.
	info2 := cursorTestWindow("info2", 8, 200, cursorBig)
	element2 := cursorTestWindow("element2", 7, 100, cursorSmall)
	unlisted := &fakeCursorSource{bundleID: "com.example", bundleOK: true, element: &element2,
		list: []cursorWindowInfo{winInfo(8, 200, cursorBig)}, apps: map[int][]cursorWindow{200: {info2}}}
	got2, ok2 := windowUnderCursor(unlisted, cursorLookupOptions{SystemWideMouseDownApps: apps}, cursorAt, 0)
	require.Falsef(t, !ok2 || got2 != info2.Window, "unlisted app: got %v, %v; want the window-server window first", got2, ok2)
	assertOwnership(t, got2, ok2, []cursorWindow{info2})
}

func TestCursorLookupOptionsFor(t *testing.T) {
	s := DefaultSettings()
	opts := cursorLookupOptionsFor(s)
	if opts.SystemWideMouseDown != nil {
		require.FailNowf(t, "test failure", "default SystemWideMouseDown = %v; want nil (not set)", *opts.SystemWideMouseDown)
	}
	require.Equalf(t, []string{"com.microsoft.teams2", "org.languagetool.desktop"}, opts.SystemWideMouseDownApps, "default apps = %v", opts.SystemWideMouseDownApps)
	s.SystemWideMouseDown = boolPtr(false)
	opts = cursorLookupOptionsFor(s)
	require.Falsef(t, opts.SystemWideMouseDown == nil || *opts.SystemWideMouseDown, "explicit false = %v; want a pointer to false", opts.SystemWideMouseDown)
	// The copy does not share the settings' storage.
	s.SystemWideMouseDownApps[0] = "changed"
	require.NotEqual(t, string("changed"), opts.SystemWideMouseDownApps[0], "lookup options share the settings' app list")
}
