package main

import (
	"errors"
	"testing"
)

// fakeSnapTap stands in for snapTapNative. Windows are fakeWindow values, so the
// closes of every handle of one window are counted on its shared state.
type fakeSnapTap struct {
	events        []snapDragEvent
	hit           historyWindow
	hits          int
	starts, stops int
	mcSets        int
	startErr      error
	// lastStart is the Mission Control configuration of the latest Start.
	lastStart snapMissionControl
	ids       map[string]uint32
	servers   map[uint32]Rect
	cursor    snapPoint
	retains   int
	sets      []Rect
	// fullScreen and fullFrame are the focused window's full-screen read. fullFail
	// makes the read fail, and fullReads counts the reads.
	fullScreen bool
	fullFrame  Rect
	fullFail   bool
	fullReads  int
}

func (f *fakeSnapTap) FocusedWindowFullScreen() (bool, Rect, bool) {
	f.fullReads++
	if f.fullFail {
		return false, Rect{}, false
	}
	return f.fullScreen, f.fullFrame, true
}

func (f *fakeSnapTap) Start(mc snapMissionControl) error {
	f.starts++
	f.lastStart = mc
	if f.startErr != nil {
		return f.startErr
	}
	return nil
}

func (f *fakeSnapTap) Stop() { f.stops++ }

func (f *fakeSnapTap) SetMissionControl(mc snapMissionControl) {
	f.mcSets++
	f.lastStart = mc
}

func (f *fakeSnapTap) Take() []snapDragEvent {
	out := f.events
	f.events = nil
	return out
}

func (f *fakeSnapTap) Hit(snapPoint, uint32, cursorLookupOptions) (historyWindow, bool) {
	f.hits++
	if f.hit == nil {
		return nil, false
	}
	return f.hit, true
}

func (f *fakeSnapTap) CursorLocation() (snapPoint, bool) { return f.cursor, true }

func (f *fakeSnapTap) ServerFrame(id uint32) (Rect, bool) {
	r, ok := f.servers[id]
	return r, ok
}

func (f *fakeSnapTap) WindowID(w historyWindow) (uint32, bool) {
	fw, ok := w.(*fakeWindow)
	if !ok {
		return 0, false
	}
	id, ok := f.ids[fw.state.id]
	return id, ok
}

func (f *fakeSnapTap) CurrentFrame(w historyWindow) (Rect, bool) {
	fw, ok := w.(*fakeWindow)
	if !ok {
		return Rect{}, false
	}
	return fw.state.frame, true
}

// Refresh copies the state's frame into the handle's cached frame.
func (f *fakeSnapTap) Refresh(w historyWindow) historyWindow {
	fw := w.(*fakeWindow)
	fw.snapshot = fw.state.frame
	return fw
}

func (f *fakeSnapTap) SetFrame(w historyWindow, frame Rect, adjustPosition bool) error {
	fw := w.(*fakeWindow)
	f.sets = append(f.sets, frame)
	if adjustPosition {
		fw.state.frame.X, fw.state.frame.Y = frame.X, frame.Y
	}
	fw.state.frame.Width, fw.state.frame.Height = frame.Width, frame.Height
	return nil
}

// Retain returns a second handle to the same window: same identity, separate Close.
func (f *fakeSnapTap) Retain(w historyWindow) (historyWindow, bool) {
	fw, ok := w.(*fakeWindow)
	if !ok {
		return nil, false
	}
	f.retains++
	return &fakeWindow{state: fw.state, snapshot: fw.snapshot}, true
}

func newSnapTestController(t *testing.T, tap *fakeSnapTap, backend *fakeHistoryBackend, frontmost func() (string, bool)) (*snapDragController, *actionSession) {
	t.Helper()
	s := newFakeSession(backend, false)
	s.disabledApps = nil
	c := newSnapDragController(tap, s, frontmost, nil)
	// Tests never reach the AppKit overlay.
	c.footprint = &fakeFootprint{}
	return c, s
}

// singleScreenBackend has one 1000 by 800 display at the origin.
func singleScreenBackend(states ...*fakeWindowState) *fakeHistoryBackend {
	b := &fakeHistoryBackend{states: map[string]*fakeWindowState{}, displayList: []Display{{
		Frame:   Rect{0, 0, 1000, 800},
		Visible: Rect{0, 0, 1000, 800},
	}}}
	for _, st := range states {
		b.states[st.id] = st
	}
	return b
}

func snapSettings(mutate func(*SettingsSnapshot)) SettingsSnapshot {
	s := DefaultSettings()
	if mutate != nil {
		mutate(&s)
	}
	return s
}

func TestSnapCoalesceKeepsLastDraggedOfEachRun(t *testing.T) {
	events := []snapDragEvent{
		{Kind: snapDragDragged, Timestamp: 1},
		{Kind: snapDragDragged, Timestamp: 2},
		{Kind: snapDragDragged, Timestamp: 3, Modifiers: 0x100000},
		{Kind: snapDragUp, Timestamp: 4},
		{Kind: snapDragDragged, Timestamp: 5},
		{Kind: snapDragKeyDown, Timestamp: 6},
		{Kind: snapDragDragged, Timestamp: 7},
		{Kind: snapDragDragged, Timestamp: 8},
	}
	got := coalesceSnapDragEvents(events)
	want := []struct {
		kind snapDragEventKind
		ts   float64
	}{{snapDragDragged, 3}, {snapDragUp, 4}, {snapDragDragged, 5}, {snapDragKeyDown, 6}, {snapDragDragged, 8}}
	if len(got) != len(want) {
		t.Fatalf("coalesced to %d events, want %d: %+v", len(got), len(want), got)
	}
	for i, w := range want {
		if got[i].Kind != w.kind || got[i].Timestamp != w.ts {
			t.Fatalf("event %d = kind %d at %g, want kind %d at %g", i, got[i].Kind, got[i].Timestamp, w.kind, w.ts)
		}
	}
	if got[0].Modifiers != 0x100000 {
		t.Fatalf("the last event of a run must keep its modifiers, got %#x", got[0].Modifiers)
	}
	if len(coalesceSnapDragEvents(nil)) != 0 {
		t.Fatal("no events must coalesce to none")
	}
}

func TestSnapScreenFramesSinglePrimary(t *testing.T) {
	frames, top := snapScreenFrames([]Display{{Frame: Rect{0, 0, 1000, 800}}}, 0)
	if top != 800 {
		t.Fatalf("top = %g, want 800", top)
	}
	if frames[0] != (snapFrame{X: 0, Y: 0, W: 1000, H: 800}) {
		t.Fatalf("frame = %+v", frames[0])
	}
	if p := snapFlippedToCocoa(snapPoint{X: 10, Y: 20}, top); p != (snapPoint{X: 10, Y: 780}) {
		t.Fatalf("point = %+v, want (10, 780)", p)
	}
}

func TestSnapScreenFramesAbovePrimaryAndLeftOfIt(t *testing.T) {
	// The primary is at the origin. The second display sits above it in the
	// flipped space, which is above it in Cocoa too, and the third is left of it.
	ds := []Display{
		{Frame: Rect{0, 0, 1000, 800}},
		{Frame: Rect{0, -600, 1200, 600}},
		{Frame: Rect{-1280, 0, 1280, 800}},
	}
	frames, top := snapScreenFrames(ds, 0)
	if frames[1] != (snapFrame{X: 0, Y: 800, W: 1200, H: 600}) {
		t.Fatalf("display above = %+v, want Y 800", frames[1])
	}
	if frames[2] != (snapFrame{X: -1280, Y: 0, W: 1280, H: 800}) {
		t.Fatalf("display left = %+v", frames[2])
	}
	// A point on the display above, at flipped (100, -100), is Cocoa (100, 900),
	// inside its Cocoa frame and outside the primary's.
	p := snapFlippedToCocoa(snapPoint{X: 100, Y: -100}, top)
	if p != (snapPoint{X: 100, Y: 900}) {
		t.Fatalf("point = %+v, want (100, 900)", p)
	}
	if !(p.Y >= frames[1].minY() && p.Y < frames[1].maxY()) {
		t.Fatal("the point does not lie on the display above")
	}
}

func TestSnapScreenFramesBelowAndNonZeroPrimary(t *testing.T) {
	// The primary is the second entry, so the top edge comes from it.
	ds := []Display{
		{Frame: Rect{0, -800, 1000, 800}}, // above the primary
		{Frame: Rect{0, 0, 1000, 800}},    // primary
		{Frame: Rect{0, 800, 1000, 600}},  // below the primary
	}
	frames, top := snapScreenFrames(ds, 1)
	if top != 800 {
		t.Fatalf("top = %g, want the primary's flipped maxY 800", top)
	}
	if frames[0].Y != 800 || frames[2].Y != -600 {
		t.Fatalf("above Y = %g, below Y = %g; want 800 and -600", frames[0].Y, frames[2].Y)
	}
	if frames[1] != (snapFrame{X: 0, Y: 0, W: 1000, H: 800}) {
		t.Fatalf("primary = %+v", frames[1])
	}
}

func TestSnapHistoryLastActionAndSizeCategory(t *testing.T) {
	st := &fakeWindowState{id: "a", frame: Rect{1, 2, 3, 4}}
	backend := singleScreenBackend(st)
	tap := &fakeSnapTap{ids: map[string]uint32{"a": 7}}
	c, s := newSnapTestController(t, tap, backend, nil)
	defer s.Close()
	w := &fakeWindow{state: st, snapshot: st.frame}
	s.states = append(s.states, &historyState{window: w, restoreFrame: Rect{9, 9, 9, 9}, lastAction: "larger", lastFrame: Rect{5, 6, 7, 8}})
	h := snapDragHistoryEnv{c: c}

	rect, size, ok := h.LastAction(7)
	if !ok || !size || rect != (Rect{5, 6, 7, 8}) {
		t.Fatalf("LastAction = %+v size %v ok %v; want the larger frame, size category", rect, size, ok)
	}
	if _, _, ok := h.LastAction(8); ok {
		t.Fatal("an untracked id must have no last action")
	}

	h.ForgetLastAction(7)
	if _, _, ok := h.LastAction(7); ok {
		t.Fatal("ForgetLastAction must clear the last action")
	}
	if s.states[0].lastFrame != (Rect{}) {
		t.Fatal("ForgetLastAction must clear the last frame")
	}
	if r, ok := h.RestoreRect(7); !ok || r != (Rect{9, 9, 9, 9}) {
		t.Fatalf("RestoreRect after forget = %+v %v; the saved frame must survive", r, ok)
	}

	h.ClearRestoreRect(7)
	if _, ok := h.RestoreRect(7); ok {
		t.Fatal("ClearRestoreRect must leave no saved frame")
	}
	h.SetRestoreRect(7, Rect{1, 1, 2, 2})
	if r, ok := h.RestoreRect(7); !ok || r != (Rect{1, 1, 2, 2}) {
		t.Fatalf("SetRestoreRect on a tracked window = %+v %v", r, ok)
	}
	if len(s.states) != 1 {
		t.Fatalf("a tracked window must not gain a state, have %d", len(s.states))
	}
}

func TestSnapHistorySizeCategoryList(t *testing.T) {
	size := []string{"almost-maximize", "maximize-height", "larger", "smaller", "larger-width", "smaller-width", "larger-height", "smaller-height"}
	for _, name := range size {
		if !snapSizeAction(name) {
			t.Fatalf("%s must be a size action", name)
		}
	}
	for _, name := range []string{"left-half", "maximize", "first-third", "center", "move-left", "tile-rows", "restore", "left-todo"} {
		if snapSizeAction(name) {
			t.Fatalf("%s must not be a size action", name)
		}
	}
}

func TestSnapHistoryAddsUntrackedWindowWithItsOwnHandle(t *testing.T) {
	st := &fakeWindowState{id: "w", frame: Rect{100, 100, 400, 300}}
	backend := singleScreenBackend(st)
	tap := &fakeSnapTap{ids: map[string]uint32{"w": 42}}
	c, s := newSnapTestController(t, tap, backend, nil)
	dragged := &snapDragWindowAdapter{native: tap, w: &fakeWindow{state: st, snapshot: st.frame}, owned: true}
	c.machine.windowElement = dragged
	h := snapDragHistoryEnv{c: c}

	h.SetRestoreRect(42, Rect{10, 20, 30, 40})
	if len(s.states) != 1 {
		t.Fatalf("an untracked dragged window needs one state, have %d", len(s.states))
	}
	state := s.states[0]
	if state.restoreFrame != (Rect{10, 20, 30, 40}) || state.lastAction != "" {
		t.Fatalf("state = %+v, want the restore frame and no last action", state)
	}
	if state.window == dragged.w {
		t.Fatal("the session must hold its own handle, not the controller's")
	}
	if tap.retains != 1 {
		t.Fatalf("retains = %d, want 1", tap.retains)
	}
	if _, _, ok := h.LastAction(42); ok {
		t.Fatal("the new state has no last action")
	}

	// Another window that is not the dragged one gets nothing.
	h.SetRestoreRect(43, Rect{1, 1, 1, 1})
	if len(s.states) != 1 {
		t.Fatal("a window that is not being dragged must not gain a state")
	}
	s.Close()
	if st.closed != 1 {
		t.Fatalf("closed = %d; the session's handle closes once, the controller's is not closed here", st.closed)
	}
}

func TestSnapPerformSnapUsesAreaScreen(t *testing.T) {
	st := &fakeWindowState{id: "w", frame: Rect{1100, 100, 400, 300}}
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": st}, next: []string{"w"}, displayList: []Display{
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
	}}
	s := newFakeSession(backend, false)
	defer s.Close()
	// The window is on display 1, but the zone is on display 0.
	w, _ := backend.open()
	if err := s.performSnap(w, snapArea{Screen: 0, Action: "left-half"}); err != nil {
		t.Fatal(err)
	}
	if got := st.applied[len(st.applied)-1]; got != (Rect{0, 0, 500, 800}) {
		t.Fatalf("placed at %+v, want the left half of display 0", got)
	}
	if s.forcedDisplaySet {
		t.Fatal("the display override must end with the placement")
	}
}

func TestSnapPerformSnapKeepsTrackedRestoreFrame(t *testing.T) {
	st := &fakeWindowState{id: "w", frame: Rect{100, 100, 400, 300}}
	backend := singleScreenBackend(st)
	s := newFakeSession(backend, false)
	defer s.Close()
	w := &fakeWindow{state: st, snapshot: st.frame}
	saved := Rect{7, 8, 9, 10}
	s.states = append(s.states, &historyState{window: &fakeWindow{state: st, snapshot: st.frame}, restoreFrame: saved})
	// The window's frame at release differs from the saved frame, which is the
	// displacement that would otherwise replace the restore frame.
	st.frame = Rect{300, 300, 400, 300}
	if err := s.performSnap(w, snapArea{Screen: 0, Action: "left-half"}); err != nil {
		t.Fatal(err)
	}
	if len(s.states) != 1 || s.states[0].restoreFrame != saved {
		t.Fatalf("restore frame = %+v, want the saved frame kept", s.states[0].restoreFrame)
	}
}

func TestSnapPerformSnapOverridesCursorDetection(t *testing.T) {
	st := &fakeWindowState{id: "w", frame: Rect{100, 100, 400, 300}}
	backend := &fakeHistoryBackend{states: map[string]*fakeWindowState{"w": st}, next: []string{"w"}, displayList: []Display{
		{Frame: Rect{0, 0, 1000, 800}, Visible: Rect{0, 0, 1000, 800}},
		{Frame: Rect{1000, 0, 1000, 800}, Visible: Rect{1000, 0, 1000, 800}},
	}}
	s := newFakeSession(backend, false)
	defer s.Close()
	s.useCursorScreenDetection = true
	s.cursorLocation = func() (float64, float64, bool) { return 1500, 100, true }
	w, _ := backend.open()
	if err := s.performSnap(w, snapArea{Screen: 0, Action: "right-half"}); err != nil {
		t.Fatal(err)
	}
	if got := st.applied[len(st.applied)-1]; got != (Rect{500, 0, 500, 800}) {
		t.Fatalf("placed at %+v, want the right half of display 0, not the cursor's display", got)
	}
}

func TestSnapPerformSnapRoutesTodoToReflow(t *testing.T) {
	st := &fakeWindowState{id: "w", frame: Rect{100, 100, 400, 300}}
	backend := singleScreenBackend(st)
	s := newFakeSession(backend, false)
	defer s.Close()
	w := &fakeWindow{state: st, snapshot: st.frame}
	err := s.performSnap(w, snapArea{Screen: 0, Action: "left-todo"})
	if !errors.Is(err, errTodoApplicationUnset) {
		t.Fatalf("err = %v, want the todo reflow's unset error", err)
	}
	if st.closed != 1 {
		t.Fatalf("the reflow owns and closes the window, closed = %d", st.closed)
	}
	if len(st.applied) != 0 {
		t.Fatal("a todo snap must not place the window")
	}
}

func TestSnapControllerSyncStartsStopsWithoutRestarting(t *testing.T) {
	tap := &fakeSnapTap{}
	c, _ := newSnapTestController(t, tap, singleScreenBackend(), nil)
	on := snapSettings(nil)
	if err := c.Sync(on); err != nil {
		t.Fatal(err)
	}
	if err := c.Sync(on); err != nil {
		t.Fatal(err)
	}
	if tap.starts != 1 || !c.started {
		t.Fatalf("starts = %d started %v; a repeated sync must not restart the tap", tap.starts, c.started)
	}
	off := snapSettings(func(s *SettingsSnapshot) { s.WindowSnapping = false })
	if err := c.Sync(off); err != nil {
		t.Fatal(err)
	}
	if tap.stops != 1 || c.started {
		t.Fatalf("stops = %d started %v; turning snapping off stops the tap", tap.stops, c.started)
	}
	if err := c.Sync(off); err != nil || tap.stops != 1 {
		t.Fatalf("a second stop must not call the tap again, stops = %d err %v", tap.stops, err)
	}
}

func TestSnapControllerDeliversAnimationMouseDownWithSnappingOff(t *testing.T) {
	tap := &fakeSnapTap{}
	c, _ := newSnapTestController(t, tap, singleScreenBackend(), nil)
	downs := 0
	c.onMouseDown = func(float64) { downs++ }
	settings := snapSettings(func(s *SettingsSnapshot) {
		s.WindowSnapping = false
		s.ExperimentalWindowAnimations = true
		s.MissionControlDragging = false
	})
	if err := c.Sync(settings); err != nil {
		t.Fatal(err)
	}
	tap.events = []snapDragEvent{{Kind: snapDragDown}}
	c.Poll()
	if tap.starts != 1 || tap.lastStart.Filter || downs != 1 || tap.hits != 0 {
		t.Fatalf("starts=%d filter=%v downs=%d drag lookups=%d", tap.starts, tap.lastStart.Filter, downs, tap.hits)
	}
	settings.ExperimentalWindowAnimations = false
	if err := c.Sync(settings); err != nil || tap.stops != 1 {
		t.Fatalf("disabling animation: stops=%d err=%v", tap.stops, err)
	}
}

func TestSnapControllerStartFailureLeavesTapStopped(t *testing.T) {
	tap := &fakeSnapTap{startErr: errors.New("no input monitoring")}
	c, _ := newSnapTestController(t, tap, singleScreenBackend(), nil)
	if err := c.Sync(snapSettings(nil)); err == nil {
		t.Fatal("a start failure must be returned")
	}
	if c.started {
		t.Fatal("a failed start must leave the tap stopped")
	}
	c.Poll()
	if tap.hits != 0 {
		t.Fatal("a stopped controller must not read events")
	}
}

func TestSnapControllerDisabledFrontmostDropsEventsAndResets(t *testing.T) {
	run := func(ignore bool) int {
		st := &fakeWindowState{id: "w", frame: Rect{100, 100, 400, 300}}
		tap := &fakeSnapTap{ids: map[string]uint32{"w": 1}, hit: &fakeWindow{state: st, snapshot: st.frame}}
		frontmost := func() (string, bool) { return "com.example.game", true }
		c, s := newSnapTestController(t, tap, singleScreenBackend(st), frontmost)
		defer s.Close()
		s.disabledApps = []string{"com.example.game"}
		if err := c.Sync(snapSettings(func(x *SettingsSnapshot) { x.IgnoreDragSnapToo = ignore })); err != nil {
			t.Fatal(err)
		}
		tap.events = []snapDragEvent{dragDown(300, 250, 1)}
		c.Poll()
		return tap.hits
	}
	if hits := run(true); hits != 0 {
		t.Fatalf("with ignoreDragSnapToo, a disabled frontmost app must not reach the window lookup, hits = %d", hits)
	}
	if hits := run(false); hits != 1 {
		t.Fatalf("without ignoreDragSnapToo, the event is handled, hits = %d", hits)
	}
}

func TestSnapControllerCommitsOnlyWhenDragPolicyAllows(t *testing.T) {
	const bundle = "com.example.game"
	for _, tc := range []struct {
		name     string
		ignore   bool
		prefixes []string
		want     int
	}{
		{name: "snapping paused", ignore: true},
		{name: "fully ignored", prefixes: []string{"com.example"}},
		{name: "snapping allowed", want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, s, st, tap := dragEnvironment(t, Rect{200, 200, 400, 300})
			defer s.Close()
			defer c.Stop()
			st.bundleID, st.bundleAvailable = bundle, true
			s.disabledApps = []string{bundle}
			c.frontmost = func() (string, bool) { return bundle, true }
			if err := c.Sync(snapSettings(func(settings *SettingsSnapshot) {
				settings.IgnoreDragSnapToo = tc.ignore
				settings.FullIgnoreBundleIds = tc.prefixes
			})); err != nil {
				t.Fatal(err)
			}
			tap.events = []snapDragEvent{dragDown(300, 250, 1)}
			c.Poll()
			st.frame = Rect{260, 220, 400, 300}
			tap.events = []snapDragEvent{dragDragged(1, 1, 1.1)}
			c.Poll()
			tap.events = []snapDragEvent{dragUp(1, 1, 1.5)}
			c.Poll()

			if got := len(st.applied); got != tc.want {
				t.Fatalf("applied %d frames, want %d", got, tc.want)
			}
			w := &fakeWindow{state: st, snapshot: st.frame}
			if err := s.performWindow(w, "left-half", nil, "", coopSourceKeyboardShortcut); err == nil {
				t.Fatal("keyboard placement accepted the disabled application")
			}
		})
	}
}

func TestSnapTodoUsesDragApplicationPolicy(t *testing.T) {
	settings := todoTestSettings()
	settings.DisabledApps = []string{"com.focus"}
	todo := newTodoTestWindow("todo", Rect{600, 100, 300, 500})
	r := newTodoTestRig(settings, todoOneDisplay, 0, todo)
	defer r.s.Close()
	if err := r.s.reflowTodo(false); err == nil {
		t.Fatal("ordinary Todo reflow accepted the disabled application")
	}
	w, err := r.s.open()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.s.performSnap(w, snapArea{Screen: 0, Action: "right-todo"}); err != nil {
		t.Fatal(err)
	}
	if len(todo.state.applied) != 1 {
		t.Fatalf("placed %d Todo frames, want one", len(todo.state.applied))
	}
}

func TestSnapControllerResetDropsGestureAndIgnoresUntilDown(t *testing.T) {
	st := &fakeWindowState{id: "w", frame: Rect{100, 100, 400, 300}}
	tap := &fakeSnapTap{ids: map[string]uint32{"w": 1}, hit: &fakeWindow{state: st, snapshot: st.frame}}
	apps := "com.example.plain"
	c, s := newSnapTestController(t, tap, singleScreenBackend(st), func() (string, bool) { return apps, true })
	defer s.Close()
	s.disabledApps = []string{"com.example.game"}
	if err := c.Sync(snapSettings(func(x *SettingsSnapshot) { x.IgnoreDragSnapToo = true })); err != nil {
		t.Fatal(err)
	}
	tap.events = []snapDragEvent{dragDown(300, 250, 1)}
	c.Poll()
	if c.machine.windowElement == nil {
		t.Fatal("the down event must start a gesture")
	}
	apps = "com.example.game"
	tap.events = []snapDragEvent{dragDragged(310, 260, 1.1)}
	c.Poll()
	if c.machine.windowElement != nil || len(c.live) != 0 {
		t.Fatal("suspension must reset the gesture and release its window")
	}
	if st.closed != 1 {
		t.Fatalf("closed = %d, want the reset window closed once", st.closed)
	}
	apps = "com.example.plain"
	// A drag without a down after the reset does not start a lookup.
	tap.events = []snapDragEvent{dragDragged(320, 270, 1.2)}
	c.Poll()
	if tap.hits != 1 {
		t.Fatalf("hits = %d; a drag after a reset must not look up a window", tap.hits)
	}
}

// dragEnvironment runs a gesture on a window at the frame, and returns the
// controller and the backing session.
func dragEnvironment(t *testing.T, frame Rect) (*snapDragController, *actionSession, *fakeWindowState, *fakeSnapTap) {
	t.Helper()
	st := &fakeWindowState{id: "w", frame: frame}
	backend := singleScreenBackend(st)
	tap := &fakeSnapTap{ids: map[string]uint32{"w": 101}, hit: &fakeWindow{state: st, snapshot: frame}}
	c, s := newSnapTestController(t, tap, backend, nil)
	if err := c.Sync(snapSettings(nil)); err != nil {
		t.Fatal(err)
	}
	return c, s, st, tap
}

func TestSnapControllerReleaseCommitsOnceAndHandsOffWindow(t *testing.T) {
	c, s, st, tap := dragEnvironment(t, Rect{200, 200, 400, 300})
	defer s.Close()
	// Mouse down on the window, then the window moves and the cursor reaches the
	// top-left corner zone.
	tap.events = []snapDragEvent{dragDown(300, 250, 1)}
	c.Poll()
	st.frame = Rect{260, 220, 400, 300}
	tap.events = []snapDragEvent{dragDragged(1, 1, 1.1)}
	c.Poll()
	tap.events = []snapDragEvent{dragUp(1, 1, 1.5)}
	c.Poll()

	if got := st.applied; len(got) != 1 || got[0] != (Rect{0, 0, 500, 400}) {
		t.Fatalf("applied = %+v, want the top-left quarter once", got)
	}
	// The window's first handle went to performWindow, which closes it. The
	// history keeps a second handle, which the session closes.
	if st.closed != 1 {
		t.Fatalf("closed after commit = %d, want 1", st.closed)
	}
	if len(s.states) != 1 {
		t.Fatalf("states = %d, want the committed window tracked", len(s.states))
	}
	if len(c.live) != 0 || c.machine.windowElement != nil {
		t.Fatal("the commit must leave no window held by the controller")
	}
	s.Close()
	if st.closed != 2 {
		t.Fatalf("closed after session close = %d, want exactly one close per handle (2)", st.closed)
	}
}

func TestSnapControllerGestureWithoutCommitClosesWindowOnce(t *testing.T) {
	c, s, st, tap := dragEnvironment(t, Rect{200, 200, 400, 300})
	defer s.Close()
	tap.events = []snapDragEvent{dragDown(300, 250, 1), dragUp(300, 250, 1.2)}
	c.Poll()
	if st.closed != 1 {
		t.Fatalf("closed = %d, want the window closed once after a release with no zone", st.closed)
	}
	if len(st.applied) != 0 || len(s.states) != 0 {
		t.Fatal("a release with no zone and no move must not place or track the window")
	}
	c.Poll()
	if st.closed != 1 {
		t.Fatalf("a later poll must not close the window again, closed = %d", st.closed)
	}
}

func TestSnapControllerStopReleasesHeldWindow(t *testing.T) {
	c, s, st, tap := dragEnvironment(t, Rect{200, 200, 400, 300})
	defer s.Close()
	tap.events = []snapDragEvent{dragDown(300, 250, 1)}
	c.Poll()
	c.Stop()
	if st.closed != 1 {
		t.Fatalf("closed = %d after stop, want the held window closed once", st.closed)
	}
	if tap.stops != 1 || c.started {
		t.Fatalf("stops = %d started %v", tap.stops, c.started)
	}
	c.Stop()
	if st.closed != 1 {
		t.Fatalf("a second stop must not close again, closed = %d", st.closed)
	}
}

func TestSnapCocoaZoneIsResolvedOnDisplayOfEvent(t *testing.T) {
	// Right of the primary, a point on the top-right corner of the second display
	// resolves to that display's index, which is what the placement uses.
	ds := []Display{
		{Frame: Rect{0, 0, 1000, 800}},
		{Frame: Rect{1000, 0, 1000, 800}},
	}
	c := &snapDragController{opts: snapAreaOptionsFor(DefaultSettings())}
	c.session = &actionSession{displays: func() ([]Display, int, error) { return ds, 0, nil }}
	area := c.resolve(snapPoint{X: 1995, Y: 1}, nil)
	if area == nil || area.Screen != 1 || area.Action != "top-right" {
		t.Fatalf("area = %+v, want top-right on display 1", area)
	}
}

// suppressedFor reports the controller's suppression for a frontmost application
// with the given identifier, the disabledApps list above and the settings.
func suppressedFor(t *testing.T, ignore bool, ids []string, bundleID string, available bool) bool {
	t.Helper()
	st := &fakeWindowState{id: "w", frame: Rect{100, 100, 400, 300}}
	tap := &fakeSnapTap{ids: map[string]uint32{"w": 1}, hit: &fakeWindow{state: st, snapshot: st.frame}}
	c, s := newSnapTestController(t, tap, singleScreenBackend(st), func() (string, bool) { return bundleID, available })
	defer s.Close()
	s.disabledApps = []string{"com.example.game", "com.install4j.installer"}
	if err := c.Sync(snapSettings(func(x *SettingsSnapshot) {
		x.IgnoreDragSnapToo = ignore
		x.FullIgnoreBundleIds = ids
	})); err != nil {
		t.Fatal(err)
	}
	return c.suppressed()
}

func TestSnapControllerFullIgnoreBundleIdsMatrix(t *testing.T) {
	defaults := defaultFullIgnoreBundleIds()
	cases := []struct {
		name      string
		ignore    bool
		ids       []string
		bundleID  string
		available bool
		want      bool
	}{
		{"ignore on, disabled app", true, defaults, "com.example.game", true, true},
		{"ignore on, enabled app", true, defaults, "com.example.editor", true, false},
		{"ignore on, unavailable identity", true, defaults, "", false, false},
		{"ignore off, disabled app on the full list", false, defaults, "com.install4j.installer", true, true},
		{"ignore off, disabled app not on the full list", false, defaults, "com.example.game", true, false},
		{"ignore off, full-list app not in disabledApps", false, defaults, "com.adobe.illustrator", true, false},
		{"ignore off, empty full list", false, []string{}, "com.install4j.installer", true, false},
		{"ignore off, shorter prefix", false, []string{"com.install"}, "com.install4j.installer", true, true},
		{"ignore off, other prefix", false, []string{"com.other"}, "com.install4j.installer", true, false},
		{"ignore off, prefix is not a substring", false, []string{"install4j"}, "com.install4j.installer", true, false},
		{"ignore off, unavailable identity", false, defaults, "com.install4j.installer", false, false},
		{"ignore off, prefix of a disabled app", false, []string{"com.example"}, "com.example.game", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := suppressedFor(t, tc.ignore, tc.ids, tc.bundleID, tc.available); got != tc.want {
				t.Fatalf("suppressed = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSnapControllerObtainWindowOnClickSyncsLookup(t *testing.T) {
	run := func(obtain bool) int {
		st := &fakeWindowState{id: "w", frame: Rect{100, 100, 400, 300}}
		tap := &fakeSnapTap{ids: map[string]uint32{"w": 1}, hit: &fakeWindow{state: st, snapshot: st.frame}}
		c, s := newSnapTestController(t, tap, singleScreenBackend(st), nil)
		defer s.Close()
		if err := c.Sync(snapSettings(func(x *SettingsSnapshot) { x.ObtainWindowOnClick = obtain })); err != nil {
			t.Fatal(err)
		}
		tap.events = []snapDragEvent{dragDown(300, 250, 1)}
		c.Poll()
		return tap.hits
	}
	if hits := run(true); hits != 1 {
		t.Fatalf("with obtainWindowOnClick, the mouse-down looks up the window, hits = %d", hits)
	}
	if hits := run(false); hits != 0 {
		t.Fatalf("without obtainWindowOnClick, the mouse-down makes no lookup, hits = %d", hits)
	}
}

func TestSnapControllerHapticCallsNative(t *testing.T) {
	st := &fakeWindowState{id: "w", frame: Rect{100, 100, 400, 300}}
	tap := &fakeSnapTap{ids: map[string]uint32{"w": 1}, hit: &fakeWindow{state: st, snapshot: st.frame}}
	c, s := newSnapTestController(t, tap, singleScreenBackend(st), nil)
	defer s.Close()
	calls := 0
	c.haptic = func() { calls++ }
	c.Haptic()
	if calls != 1 {
		t.Fatalf("haptic calls = %d, want 1", calls)
	}
	c.haptic = nil
	c.Haptic() // no native call configured: must not panic
}
