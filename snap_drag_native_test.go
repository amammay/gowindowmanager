package main

import (
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"github.com/amammay/gowindowmanager/internal/snapdrag"
	"testing"

	"github.com/stretchr/testify/require"
)

// fakeSnapTap stands in for snapTapNative. Windows are fakeWindow values, so the
// closes of every handle of one window are counted on its shared state.
type fakeSnapTap struct {
	events        []snapdrag.Event
	hit           historyWindow
	hits          int
	starts, stops int
	mcSets        int
	startErr      error
	// lastStart is the Mission Control configuration of the latest Start.
	lastStart snapMissionControl
	ids       map[string]uint32
	servers   map[uint32]Rect
	cursor    snaparea.Point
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

func (f *fakeSnapTap) Take() []snapdrag.Event {
	out := f.events
	f.events = nil
	return out
}

func (f *fakeSnapTap) Hit(snaparea.Point, uint32, cursorLookupOptions) (historyWindow, bool) {
	f.hits++
	if f.hit == nil {
		return nil, false
	}
	return f.hit, true
}

func (f *fakeSnapTap) CursorLocation() (snaparea.Point, bool) { return f.cursor, true }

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

// dragEnvironment runs a gesture on a window at the frame, and returns the
// controller and the backing session.
func dragEnvironment(t *testing.T, frame Rect) (*snapDragController, *actionSession, *fakeWindowState, *fakeSnapTap) {
	t.Helper()
	st := &fakeWindowState{id: "w", frame: frame}
	backend := singleScreenBackend(st)
	tap := &fakeSnapTap{ids: map[string]uint32{"w": 101}, hit: &fakeWindow{state: st, snapshot: frame}}
	c, s := newSnapTestController(t, tap, backend, nil)
	{
		err := c.Sync(snapSettings(nil))
		require.NoError(t, err)
	}
	return c, s, st, tap
}
