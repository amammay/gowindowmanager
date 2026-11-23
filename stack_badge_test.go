package main

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// fakeStackBadge is the badge's natives. It records every call, so the off state
// can be checked to make none, and it holds a queue of list events for Take.
type fakeStackBadge struct {
	cursor    Point
	cursorOK  bool
	windows   []stackCycleWindow
	windowErr error
	screens   []Display
	titles    map[stackWindowID][2]string
	events    []stackBadgeEvent

	calls      int
	shown      bool
	showCalls  int
	hideCalls  int
	rows       []stackBadgeRow
	selected   int
	frame      Rect
	selects    []int
	key        bool
	makeKeys   int
	focused    []stackWindowID
	focusedPID []int
	focusErr   error
}

func newFakeStackBadge() *fakeStackBadge {
	return &fakeStackBadge{cursorOK: true, titles: map[stackWindowID][2]string{}}
}

func (f *fakeStackBadge) Cursor() (Point, bool) {
	f.calls++
	return f.cursor, f.cursorOK
}

func (f *fakeStackBadge) Windows() ([]stackCycleWindow, error) {
	f.calls++
	return append([]stackCycleWindow(nil), f.windows...), f.windowErr
}

func (f *fakeStackBadge) Screens() ([]Display, error) {
	f.calls++
	return f.screens, nil
}

func (f *fakeStackBadge) Title(w stackCycleWindow) (string, string) {
	f.calls++
	t := f.titles[w.ID]
	return t[0], t[1]
}

func (f *fakeStackBadge) Show(rows []stackBadgeRow, selected int, frame Rect) error {
	f.calls++
	f.showCalls++
	f.shown = true
	f.rows = append([]stackBadgeRow(nil), rows...)
	f.selected = selected
	f.frame = frame
	return nil
}

func (f *fakeStackBadge) Select(index int) {
	f.calls++
	f.selects = append(f.selects, index)
	f.selected = index
}

func (f *fakeStackBadge) Hide() {
	f.calls++
	f.hideCalls++
	f.shown = false
	f.key = false
}

func (f *fakeStackBadge) Visible() bool { f.calls++; return f.shown }
func (f *fakeStackBadge) IsKey() bool   { f.calls++; return f.key }

func (f *fakeStackBadge) MakeKey() {
	f.calls++
	f.makeKeys++
	f.key = true
}

func (f *fakeStackBadge) Take() (stackBadgeEvent, bool) {
	f.calls++
	if len(f.events) == 0 {
		return stackBadgeEvent{}, false
	}
	event := f.events[0]
	f.events = f.events[1:]
	return event, true
}

func (f *fakeStackBadge) Focus(pid int, id stackWindowID) error {
	f.calls++
	f.focused = append(f.focused, id)
	f.focusedPID = append(f.focusedPID, pid)
	return f.focusErr
}

// badgeScreen is a 1200 by 1200 usable area, so the grid corners fall on round
// numbers: (400, 400) is a third-by-third corner.
var badgeScreen = Display{Frame: Rect{0, 0, 1200, 1200}, Visible: Rect{0, 0, 1200, 1200}}

// badgeStackWindows is a two-window stack at (400, 400), the front window first.
func badgeStackWindows() []stackCycleWindow {
	return []stackCycleWindow{
		{ID: 1, PID: 10, Frame: Rect{400, 400, 300, 200}},
		{ID: 2, PID: 11, Frame: Rect{411, 411, 300, 200}},
	}
}

// newBadgeFixture returns a manager over a fake with the two-window stack and
// their titles. The front window is titled "Editor - notes.md" by "Editor".
func newBadgeFixture() (*stackBadgeManager, *fakeStackBadge) {
	f := newFakeStackBadge()
	f.screens = []Display{badgeScreen}
	f.windows = badgeStackWindows()
	f.titles[1] = [2]string{"Editor - notes.md", "Editor"}
	f.titles[2] = [2]string{"Terminal", "Terminal"}
	m := newStackBadgeManager(f)
	m.settings = stackBadgeSettings{offsetSize: 11, maxCascade: 1}
	return m, f
}

// dwellAt rests the pointer at p and ticks past the dwell. The first tick sees
// the pointer move from its origin and starts the dwell at now.
func dwellAt(t *testing.T, m *stackBadgeManager, p Point, now float64) {
	t.Helper()
	if err := m.Tick(now, p); err != nil {
		t.Fatal(err)
	}
	if err := m.Tick(now+0.16, p); err != nil {
		t.Fatal(err)
	}
}

func TestStackBadgeDwellShowsAfterRestingAtCorner(t *testing.T) {
	m, f := newBadgeFixture()
	p := Point{X: 410, Y: 410}
	if err := m.Tick(0, p); err != nil {
		t.Fatal(err)
	}
	if err := m.Tick(0.10, p); err != nil {
		t.Fatal(err)
	}
	if f.showCalls != 0 {
		t.Fatal("list shown before the dwell interval")
	}
	if err := m.Tick(0.16, p); err != nil {
		t.Fatal(err)
	}
	if f.showCalls != 1 || !f.shown {
		t.Fatalf("list not shown after the dwell: shows = %d", f.showCalls)
	}
	if len(f.rows) != 2 || f.rows[0].ID != 1 || f.rows[1].ID != 2 {
		t.Fatalf("rows = %+v; want the front window first after sorting by title", f.rows)
	}
	if f.rows[0].Title != "notes.md" || f.rows[1].Title != "Terminal" {
		t.Fatalf("titles = %q, %q", f.rows[0].Title, f.rows[1].Title)
	}
	if f.selected != 0 {
		t.Fatalf("selected row = %d; want the front window's row 0", f.selected)
	}
	// A list that is already shown does not open again while the pointer rests.
	if err := m.Tick(0.5, p); err != nil {
		t.Fatal(err)
	}
	if f.showCalls != 1 {
		t.Fatalf("resting again showed the list %d times", f.showCalls)
	}
}

func TestStackBadgeMovingResetsDwell(t *testing.T) {
	m, f := newBadgeFixture()
	p := Point{X: 410, Y: 410}
	if err := m.Tick(0, p); err != nil {
		t.Fatal(err)
	}
	if err := m.Tick(0.16, Point{X: 413, Y: 410}); err != nil {
		t.Fatal(err)
	}
	if err := m.Tick(0.20, Point{X: 413, Y: 410}); err != nil {
		t.Fatal(err)
	}
	if f.showCalls != 0 {
		t.Fatal("a pointer that moved more than the tolerance was shown")
	}
	if err := m.Tick(0.32, Point{X: 413, Y: 410}); err != nil {
		t.Fatal(err)
	}
	if f.showCalls != 1 {
		t.Fatal("list not shown once the pointer rested after moving")
	}
}

func TestStackBadgeSmallDriftKeepsDwell(t *testing.T) {
	m, f := newBadgeFixture()
	p := Point{X: 410, Y: 410}
	if err := m.Tick(0, p); err != nil {
		t.Fatal(err)
	}
	if err := m.Tick(0.10, Point{X: 411.5, Y: 410}); err != nil {
		t.Fatal(err)
	}
	if err := m.Tick(0.16, Point{X: 411.5, Y: 410}); err != nil {
		t.Fatal(err)
	}
	if f.showCalls != 1 {
		t.Fatal("a drift within the 2-point tolerance restarted the dwell")
	}
}

func TestStackBadgeZoneHitAndMiss(t *testing.T) {
	tests := []struct {
		name string
		p    Point
		want bool
	}{
		{"just inside the corner", Point{X: 400, Y: 400}, true},
		{"slightly above and left", Point{X: 396, Y: 396}, true},
		{"edge of the 48-point zone", Point{X: 448, Y: 448}, true},
		{"past the zone to the right", Point{X: 449, Y: 410}, false},
		{"past the zone below", Point{X: 410, Y: 449}, false},
		{"left of the slack", Point{X: 395, Y: 410}, false},
		{"above the slack", Point{X: 410, Y: 395}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, f := newBadgeFixture()
			dwellAt(t, m, tt.p, 0)
			if got := f.showCalls == 1; got != tt.want {
				t.Fatalf("shown = %v at %v; want %v", got, tt.p, tt.want)
			}
		})
	}
}

func TestStackBadgeGapWidensZone(t *testing.T) {
	m, f := newBadgeFixture()
	m.settings.gap = 20
	dwellAt(t, m, Point{X: 460, Y: 410}, 0)
	if f.showCalls != 1 {
		t.Fatal("a 20-point gap did not widen the hover zone past the 48-point reach")
	}
}

func TestStackBadgeSingleWindowDoesNotShow(t *testing.T) {
	m, f := newBadgeFixture()
	f.windows = f.windows[:1]
	dwellAt(t, m, Point{X: 410, Y: 410}, 0)
	if f.showCalls != 0 {
		t.Fatal("a window with nothing stacked with it showed a list")
	}
}

func TestStackBadgeSameSizeOnlyDropsOtherSizes(t *testing.T) {
	m, f := newBadgeFixture()
	m.settings.sameSizeOnly = true
	f.windows[1].Frame = Rect{411, 411, 900, 700}
	dwellAt(t, m, Point{X: 410, Y: 410}, 0)
	if f.showCalls != 0 {
		t.Fatal("a window of another size was listed in a same-size stack")
	}
	f.windows[1].Frame = Rect{411, 411, 310, 205}
	m.dwellFired = false
	dwellAt(t, m, Point{X: 410, Y: 410}, 1)
	if f.showCalls != 1 {
		t.Fatal("a window within the size tolerance was dropped from the same-size stack")
	}
}

func TestStackBadgeDismissesWhenPointerLeavesList(t *testing.T) {
	m, f := newBadgeFixture()
	dwellAt(t, m, Point{X: 410, Y: 410}, 0)
	if err := m.Tick(1, Point{X: 900, Y: 900}); err != nil {
		t.Fatal(err)
	}
	if f.shown || f.hideCalls != 1 {
		t.Fatalf("list still shown after the pointer left: shown=%v hides=%d", f.shown, f.hideCalls)
	}
}

func TestStackBadgeStaysWhileCursorInCorridor(t *testing.T) {
	m, f := newBadgeFixture()
	dwellAt(t, m, Point{X: 410, Y: 410}, 0)
	// The list starts 50 points below the stack's top edge, at x 412.
	if err := m.Tick(1, Point{X: 420, Y: 460}); err != nil {
		t.Fatal(err)
	}
	if !f.shown {
		t.Fatal("list dismissed while the pointer was on it")
	}
	if f.makeKeys != 1 {
		t.Fatalf("keyboard taken %d times on entering the list; want 1", f.makeKeys)
	}
	if err := m.Tick(1.1, Point{X: 420, Y: 460}); err != nil {
		t.Fatal(err)
	}
	if f.makeKeys != 1 {
		t.Fatal("the keyboard was taken again while the list already had it")
	}
}

func TestStackBadgeDismissesWhenSystemHidesList(t *testing.T) {
	m, f := newBadgeFixture()
	dwellAt(t, m, Point{X: 410, Y: 410}, 0)
	f.shown = false
	if err := m.Tick(1, Point{X: 410, Y: 410}); err != nil {
		t.Fatal(err)
	}
	if len(m.visible) != 0 || m.shown {
		t.Fatal("the manager still holds a list the system hid")
	}
}

func TestStackBadgeDismissesWhenStackLeavesScreen(t *testing.T) {
	m, f := newBadgeFixture()
	dwellAt(t, m, Point{X: 410, Y: 410}, 0)
	f.windows = nil
	if err := m.Tick(1, Point{X: 410, Y: 410}); err != nil {
		t.Fatal(err)
	}
	if f.shown {
		t.Fatal("list kept after none of its windows is on screen, as after a Space change")
	}
}

func TestStackBadgeKeepsListWhenWindowListUnreadable(t *testing.T) {
	m, f := newBadgeFixture()
	dwellAt(t, m, Point{X: 410, Y: 410}, 0)
	f.windowErr = errors.New("window list is unavailable")
	if err := m.Tick(1, Point{X: 410, Y: 410}); err != nil {
		t.Fatalf("an unreadable window list failed the tick: %v", err)
	}
	if !f.shown {
		t.Fatal("an unreadable window list dismissed the list")
	}
}

func TestStackBadgeKeysNavigateCommitAndDismiss(t *testing.T) {
	m, f := newBadgeFixture()
	dwellAt(t, m, Point{X: 410, Y: 410}, 0)
	f.events = []stackBadgeEvent{
		{kind: stackBadgeEventKey, keyCode: 0x7D},
		{kind: stackBadgeEventKey, keyCode: 0x7D},
		{kind: stackBadgeEventKey, keyCode: 0x7E},
		{kind: stackBadgeEventKey, keyCode: 0x24},
	}
	if err := m.Tick(1, Point{X: 410, Y: 410}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.selects, []int{1, 0}) {
		t.Fatalf("selects = %v; want [1 0] (down clamped at the last row)", f.selects)
	}
	if !slices.Equal(f.focused, []stackWindowID{1}) || f.focusedPID[0] != 10 {
		t.Fatalf("Return raised %v (pids %v); want window 1 of pid 10", f.focused, f.focusedPID)
	}
	if !f.shown {
		t.Fatal("Return dismissed the list; it should stay open after a raise")
	}

	f.events = []stackBadgeEvent{{kind: stackBadgeEventKey, keyCode: 0x35}}
	if err := m.Tick(1.1, Point{X: 900, Y: 900}); err != nil {
		t.Fatal(err)
	}
	if f.shown {
		t.Fatal("Escape did not dismiss the list")
	}
}

func TestStackBadgeOtherKeyDismisses(t *testing.T) {
	m, f := newBadgeFixture()
	dwellAt(t, m, Point{X: 410, Y: 410}, 0)
	f.events = []stackBadgeEvent{{kind: stackBadgeEventKey, keyCode: 0x00}}
	if err := m.Tick(1, Point{X: 410, Y: 410}); err != nil {
		t.Fatal(err)
	}
	if f.shown {
		t.Fatal("a non-navigation key did not dismiss the list")
	}
}

func TestStackBadgeModifiedNavigationKeyDismisses(t *testing.T) {
	m, f := newBadgeFixture()
	dwellAt(t, m, Point{X: 410, Y: 410}, 0)
	f.events = []stackBadgeEvent{{kind: stackBadgeEventKey, keyCode: 0x24, modifiers: 1 << 17}}
	if err := m.Tick(1, Point{X: 410, Y: 410}); err != nil {
		t.Fatal(err)
	}
	if f.shown || len(f.focused) != 0 {
		t.Fatal("shift-Return reached the list; it belongs to the window underneath")
	}
}

func TestStackBadgeClickFocusesRow(t *testing.T) {
	m, f := newBadgeFixture()
	dwellAt(t, m, Point{X: 410, Y: 410}, 0)
	f.events = []stackBadgeEvent{{kind: stackBadgeEventClick, index: 1}}
	if err := m.Tick(1, Point{X: 410, Y: 410}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.focused, []stackWindowID{2}) || f.focusedPID[0] != 11 {
		t.Fatalf("click raised %v (pids %v); want window 2 of pid 11", f.focused, f.focusedPID)
	}
	if !slices.Equal(f.selects, []int{1}) {
		t.Fatalf("click selects = %v; want the clicked row highlighted", f.selects)
	}
	if !f.shown {
		t.Fatal("click dismissed the list")
	}
}

func TestStackBadgeFocusReclaimsKeyboard(t *testing.T) {
	m, f := newBadgeFixture()
	rest := Point{X: 410, Y: 410}
	dwellAt(t, m, rest, 0)
	if !f.key {
		m.native.MakeKey()
	}
	f.makeKeys = 0
	// A click on row 0 raises its window. The list still has the keyboard until
	// the activation lands, so nothing is reclaimed yet.
	f.events = []stackBadgeEvent{{kind: stackBadgeEventClick, index: 0}}
	if err := m.Tick(1, rest); err != nil {
		t.Fatal(err)
	}
	if len(f.focused) != 1 {
		t.Fatalf("click raised %v; want one raise", f.focused)
	}
	if f.makeKeys != 0 {
		t.Fatal("keyboard reclaimed before the activation took it")
	}
	// The activation takes the keyboard from the list. The pointer stays where it
	// is, outside the list, so only the reclaim can give the keyboard back.
	f.key = false
	if err := m.Tick(1.1, rest); err != nil {
		t.Fatal(err)
	}
	if !f.shown {
		t.Fatal("the list closed on a raise; it should stay open")
	}
	if f.makeKeys != 1 || !f.key {
		t.Fatalf("keyboard not reclaimed after the raise: makeKeys=%d key=%v", f.makeKeys, f.key)
	}
	if err := m.Tick(1.2, rest); err != nil {
		t.Fatal(err)
	}
	if f.makeKeys != 1 {
		t.Fatal("reclaim repeated after the keyboard was returned")
	}
}

func TestStackBadgeFocusFailureIsReported(t *testing.T) {
	m, f := newBadgeFixture()
	dwellAt(t, m, Point{X: 410, Y: 410}, 0)
	f.focusErr = errors.New("window has closed")
	f.events = []stackBadgeEvent{{kind: stackBadgeEventKey, keyCode: 0x24}}
	if err := m.Tick(1, Point{X: 410, Y: 410}); err == nil || !strings.Contains(err.Error(), "closed") {
		t.Fatalf("focus failure = %v; want the native error", err)
	}
}

func TestStackBadgeSelectionTable(t *testing.T) {
	tests := []struct {
		current, delta, count int
		want                  int
		ok                    bool
	}{
		{0, -1, 3, 0, true},
		{0, 1, 3, 1, true},
		{2, 1, 3, 2, true},
		{1, 1, 3, 2, true},
		{2, -5, 3, 0, true},
		{1, 0, 1, 0, true},
		{0, 1, 0, 0, false},
		{0, -1, 0, 0, false},
	}
	for _, tt := range tests {
		got, ok := stackBadgeSelection(tt.current, tt.delta, tt.count)
		if got != tt.want || ok != tt.ok {
			t.Errorf("selection(%d, %d, %d) = %d, %v; want %d, %v", tt.current, tt.delta, tt.count, got, ok, tt.want, tt.ok)
		}
	}
}

func TestStackBadgeRowsThatFitTable(t *testing.T) {
	tests := []struct {
		top, bottom float64
		want        int
	}{
		{100, 400, 13}, // 292 / 22 = 13.27
		{100, 130, 1},  // 22 / 22
		{100, 129, 0},  // 21 / 22
		{100, 100, 0},  // no room for the padding
		{100, 50, 0},   // list below the screen edge
		{100, 100 + 8 + 22*5, 5},
	}
	for _, tt := range tests {
		if got := stackBadgeRowsThatFit(tt.top, tt.bottom); got != tt.want {
			t.Errorf("rowsThatFit(%v, %v) = %d; want %d", tt.top, tt.bottom, got, tt.want)
		}
	}
}

func TestStackBadgeNavigationKeyTable(t *testing.T) {
	const (
		shift    = 1 << 17
		control  = 1 << 18
		option   = 1 << 19
		command  = 1 << 20
		function = 1 << 23
		numPad   = 1 << 21
	)
	tests := []struct {
		name      string
		key       int
		modifiers uint64
		want      int
		ok        bool
	}{
		{"up", 0x7E, 0, stackBadgeKeyUp, true},
		{"down", 0x7D, 0, stackBadgeKeyDown, true},
		{"return", 0x24, 0, stackBadgeKeyCommit, true},
		{"keypad enter", 0x4C, 0, stackBadgeKeyCommit, true},
		{"escape", 0x35, 0, stackBadgeKeyEscape, true},
		{"up with function flag", 0x7E, function | numPad, stackBadgeKeyUp, true},
		{"shift up", 0x7E, shift, 0, false},
		{"option return", 0x24, option, 0, false},
		{"command escape", 0x35, command, 0, false},
		{"control down", 0x7D, control, 0, false},
		{"letter a", 0x00, 0, 0, false},
		{"caps lock is not a modifier", 0x24, 1 << 16, stackBadgeKeyCommit, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := stackBadgeNavigationKey(tt.key, tt.modifiers)
			if got != tt.want || ok != tt.ok {
				t.Fatalf("navigationKey(%#x, %#x) = %d, %v; want %d, %v", tt.key, tt.modifiers, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestStackBadgeCornerGeometry(t *testing.T) {
	corners := stackBadgeCornerPoints(badgeScreen.Visible)
	for _, want := range []Point{{0, 0}, {600, 600}, {400, 400}, {800, 1200 - 400}} {
		if !slices.Contains(corners, want) {
			t.Errorf("corners lack %v", want)
		}
	}
	if got := len(stackBadgeCornerPoints(Rect{})); got != 0 {
		t.Errorf("empty screen has %d corners", got)
	}
	if got, ok := stackBadgeCorner(Point{X: 410, Y: 410}, corners, 48); !ok || got != (Point{X: 400, Y: 400}) {
		t.Errorf("corner near (410, 410) = %v, %v; want (400, 400)", got, ok)
	}
	if _, ok := stackBadgeCorner(Point{X: 500, Y: 500}, corners, 48); ok {
		t.Error("a point between corners matched a corner")
	}
}

func TestStackBadgeDisplayTitle(t *testing.T) {
	tests := []struct {
		owner, title, want string
	}{
		{"Editor", "Editor - notes.md", "notes.md"},
		{"Editor", "Editor — notes.md", "notes.md"},
		{"Editor", "Editor: notes.md", "notes.md"},
		{"Editor", "Notes", "Notes"},
		{"Editor", "", "Editor"},
		{"", "", ""},
	}
	for _, tt := range tests {
		if got := stackBadgeDisplayTitle(tt.owner, tt.title); got != tt.want {
			t.Errorf("displayTitle(%q, %q) = %q; want %q", tt.owner, tt.title, got, tt.want)
		}
	}
}

func TestStackBadgeControllerOffMakesNoNativeCalls(t *testing.T) {
	f := newFakeStackBadge()
	c := newStackBadgeController(f, DefaultSettings(), func() float64 { return 0 })
	for i := 0; i < 5; i++ {
		if err := c.Poll(); err != nil {
			t.Fatal(err)
		}
	}
	if f.calls != 0 {
		t.Fatalf("badge off made %d native calls", f.calls)
	}
}

func TestStackBadgeToggleFlipsSessionAndStopsList(t *testing.T) {
	f := newFakeStackBadge()
	f.screens = []Display{badgeScreen}
	f.windows = badgeStackWindows()
	now := 0.0
	c := newStackBadgeController(f, DefaultSettings(), func() float64 { return now })
	if err := c.Toggle(); err != nil {
		t.Fatal(err)
	}
	if !c.enabled {
		t.Fatal("toggle did not turn the badge on")
	}
	f.cursor = Point{X: 410, Y: 410}
	if err := c.Poll(); err != nil {
		t.Fatal(err)
	}
	now = 0.2
	if err := c.Poll(); err != nil {
		t.Fatal(err)
	}
	if f.showCalls != 1 {
		t.Fatalf("enabled badge showed the list %d times", f.showCalls)
	}
	if err := c.Toggle(); err != nil {
		t.Fatal(err)
	}
	if c.enabled || f.shown {
		t.Fatalf("toggling off left enabled=%v shown=%v", c.enabled, f.shown)
	}
}

func TestStackBadgeReloadKeepsSessionToggleUnlessFileChanges(t *testing.T) {
	f := newFakeStackBadge()
	c := newStackBadgeController(f, DefaultSettings(), nil)
	if err := c.Toggle(); err != nil {
		t.Fatal(err)
	}
	c.Sync(DefaultSettings())
	if !c.enabled {
		t.Fatal("a reload with an unchanged file reset the session toggle")
	}
	on := DefaultSettings()
	on.StackBadge = true
	c.Sync(on)
	if !c.enabled {
		t.Fatal("a file change to on did not apply")
	}
	if err := c.Toggle(); err != nil {
		t.Fatal(err)
	}
	c.Sync(on)
	if c.enabled {
		t.Fatal("a reload with the file still on overrode the session toggle off")
	}
}

func TestStackBadgeListenerShortcutSet(t *testing.T) {
	toggle := &Shortcut{Key: "S", Modifiers: []string{"Control", "Option"}}
	config := DefaultSettings()
	config.StackBadgeToggleShortcut = toggle
	set, skipped := listenerShortcutSet(config, false)
	if len(skipped) != 0 || !hasTodoMarker(set, stackBadgeToggleMarker) {
		t.Fatalf("set = %+v skipped = %q; want the toggle bound", set, skipped)
	}

	config.Shortcuts = append(config.Shortcuts, Shortcut{Key: "S", Modifiers: []string{"Control", "Option"}, Action: "left-half"})
	set, skipped = listenerShortcutSet(config, false)
	if hasTodoMarker(set, stackBadgeToggleMarker) {
		t.Fatal("a toggle that conflicts with a configured shortcut was bound")
	}
	if len(skipped) != 1 || !strings.Contains(skipped[0], "toggleStackBadge") || !strings.Contains(skipped[0], "configured shortcut") {
		t.Fatalf("skipped = %q; want one toggleStackBadge message", skipped)
	}

	unbound := DefaultSettings()
	if set, _ := listenerShortcutSet(unbound, false); hasTodoMarker(set, stackBadgeToggleMarker) {
		t.Fatal("the toggle is bound by default; upstream has no default chord")
	}
}

func TestStackBadgeToggleStaysBoundWithDisabledApp(t *testing.T) {
	config := todoBindingConfig(false, false)
	config.StackBadgeToggleShortcut = &Shortcut{Key: "S", Modifiers: []string{"Control", "Option"}}
	full, _ := listenerShortcutSet(config, false)
	if !hasTodoMarker(full, stackBadgeToggleMarker) {
		t.Fatal("toggle missing from the full set")
	}
	// Upstream's StackBadgeManager keeps its own key while an app is ignored.
	if !hasTodoMarker(registrationFor(full, true), stackBadgeToggleMarker) {
		t.Fatal("toggle dropped while the disabled application was frontmost")
	}
	if !hasTodoMarker(registrationFor(full, false), stackBadgeToggleMarker) {
		t.Fatal("toggle dropped while no application is disabled")
	}
}

func TestStackBadgeToggleShortcutFlipsBadge(t *testing.T) {
	config := todoBindingConfig(false, false)
	config.StackBadgeToggleShortcut = &Shortcut{Key: "S", Modifiers: []string{"Control", "Option"}}
	rig := newTodoHotkeyRig(t, config)
	if !hasTodoMarker(rig.fake.registered, stackBadgeToggleMarker) {
		t.Fatalf("toggle not registered: %+v", rig.fake.registered)
	}
	f := newFakeStackBadge()
	c := newStackBadgeController(f, config, nil)
	rig.h.stackBadge = c
	if err := rig.h.PerformShortcut(Shortcut{Action: stackBadgeToggleMarker}); err != nil {
		t.Fatal(err)
	}
	if !c.enabled {
		t.Fatal("toggle shortcut did not turn the badge on")
	}
	if err := rig.h.PerformShortcut(Shortcut{Action: stackBadgeToggleMarker}); err != nil {
		t.Fatal(err)
	}
	if c.enabled {
		t.Fatal("second press did not turn the badge off")
	}
	if len(rig.todo.state.applied) != 0 {
		t.Fatal("the badge toggle ran a Todo reflow")
	}
}

func TestStackBadgeToggleSuppressedInMissionControl(t *testing.T) {
	config := todoBindingConfig(false, false)
	rig := newTodoHotkeyRig(t, config)
	rig.r.s.missionControlActive = func() bool { return true }
	c := newStackBadgeController(newFakeStackBadge(), config, nil)
	rig.h.stackBadge = c
	if err := rig.h.PerformShortcut(Shortcut{Action: stackBadgeToggleMarker}); err != nil {
		t.Fatal(err)
	}
	if c.enabled {
		t.Fatal("the badge toggle acted while Mission Control was active")
	}
}

func TestStackBadgeMarkerCannotBeConfigured(t *testing.T) {
	doc := `{"version":1,"shortcuts":[{"key":"A","modifiers":["Control"],"action":"` + stackBadgeToggleMarker + `"}]}`
	if _, err := DecodeSettings(strings.NewReader(doc)); err == nil {
		t.Fatal("DecodeSettings accepted the internal stack badge action")
	}
}

func TestStackBadgeSettingsDefaultsAndParse(t *testing.T) {
	d := DefaultSettings()
	if d.StackBadge || d.StackBadgeToggleShortcut != nil {
		t.Fatalf("defaults = %v, %+v; want off and unbound", d.StackBadge, d.StackBadgeToggleShortcut)
	}
	s, err := decodeStackSettings(t, `"stackBadge":true,"toggleStackBadge":{"key":"S","modifiers":["Control","Option"]}`)
	if err != nil {
		t.Fatal(err)
	}
	if !s.StackBadge || s.StackBadgeToggleShortcut == nil || s.StackBadgeToggleShortcut.Key != "S" {
		t.Fatalf("decoded %v, %+v", s.StackBadge, s.StackBadgeToggleShortcut)
	}
	s, err = decodeStackSettings(t, `"toggleStackBadge":{}`)
	if err != nil {
		t.Fatal(err)
	}
	if s.StackBadgeToggleShortcut != nil {
		t.Fatal("an empty toggleStackBadge object did not unbind")
	}
	for _, body := range []string{`"stackBadge":null`, `"stackBadge":"yes"`, `"toggleStackBadge":{"key":"S","modifiers":["Control"],"action":"x"}`} {
		if _, err := decodeStackSettings(t, body); err == nil {
			t.Errorf("decode accepted %s", body)
		}
	}
}

// Rows sort by localizedStandardCompare of their titles, then by window identifier.
// The titles here differ only in digit runs or are identical, so Foundation and
// naturalCompare order them the same way.
func TestStackBadgeRowLessOrdersNumericallyThenByID(t *testing.T) {
	rows := []stackBadgeRow{
		{ID: 1, Title: "Window 10"},
		{ID: 3, Title: "Window 2"},
		{ID: 2, Title: "Window 2"},
	}
	slices.SortStableFunc(rows, stackBadgeRowLess)
	want := []stackWindowID{2, 3, 1}
	for i, row := range rows {
		if row.ID != want[i] {
			t.Fatalf("row %d = %+v; want window %d (order %v)", i, row, want[i], rows)
		}
	}
}
