package main

import (
	"fmt"
	"github.com/amammay/gowindowmanager/internal/geometry"
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"github.com/amammay/gowindowmanager/internal/snapdrag"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// dragRecorder collects the visible calls that the fakes receive, in order.
// Reads are not recorded, except the window lookups and zone resolutions,
// which show the machine's retries and zone checks.
type dragRecorder struct{ calls []string }

func (r *dragRecorder) add(format string, args ...any) {
	r.calls = append(r.calls, fmt.Sprintf(format, args...))
}

func fmtPoint(p snaparea.Point) string { return fmt.Sprintf("%g,%g", p.X, p.Y) }

func fmtRect(r Rect) string { return fmt.Sprintf("%g,%g,%g,%g", r.X, r.Y, r.Width, r.Height) }

type fakeDragNative struct {
	rec    *dragRecorder
	under  *fakeDragWindow
	server map[uint32]Rect
	cursor snaparea.Point
}

func (n *fakeDragNative) WindowUnderCursor(loc snaparea.Point, hasLoc bool, eventWindowID uint32) (snapDragWindow, bool) {
	name := "none"
	if hasLoc {
		name = fmtPoint(loc)
	}
	n.rec.add("lookup %s eid=%d", name, eventWindowID)
	if n.under == nil {
		return nil, false
	}
	return n.under, true
}

func (n *fakeDragNative) ServerFrame(id uint32) (Rect, bool) {
	r, ok := n.server[id]
	return r, ok
}

func (n *fakeDragNative) CursorLocation() snaparea.Point { return n.cursor }

type fakeDragWindow struct {
	native     *fakeDragNative
	id         uint32
	noID       bool
	frame      Rect
	noFrame    bool
	clampWidth float64 // when set, SetFrame cannot make the window wider than this
}

func (w *fakeDragWindow) ID() (uint32, bool) { return w.id, !w.noID }

func (w *fakeDragWindow) Frame() (Rect, bool) { return w.frame, !w.noFrame }

func (w *fakeDragWindow) SetFrame(f Rect, adjustPosition bool) error {
	w.native.rec.add("setframe %s pos=%v", fmtRect(f), adjustPosition)
	if w.clampWidth > 0 && f.Width > w.clampWidth {
		f.Width = w.clampWidth
	}
	w.frame = f
	w.native.server[w.id] = f
	return nil
}

type fakeLastAction struct {
	rect Rect
	size bool
}

type fakeDragHistory struct {
	rec     *dragRecorder
	last    map[uint32]fakeLastAction
	restore map[uint32]Rect
}

func (h *fakeDragHistory) LastAction(id uint32) (Rect, bool, bool) {
	a, ok := h.last[id]
	return a.rect, a.size, ok
}

func (h *fakeDragHistory) ForgetLastAction(id uint32) {
	h.rec.add("forget %d", id)
	delete(h.last, id)
}

func (h *fakeDragHistory) RestoreRect(id uint32) (Rect, bool) {
	r, ok := h.restore[id]
	return r, ok
}

func (h *fakeDragHistory) SetRestoreRect(id uint32, r Rect) {
	h.rec.add("restore-set %d %s", id, fmtRect(r))
	h.restore[id] = r
}

func (h *fakeDragHistory) ClearRestoreRect(id uint32) {
	h.rec.add("restore-clear %d", id)
	delete(h.restore, id)
}

type fakeDragSink struct{ rec *dragRecorder }

func (s *fakeDragSink) ShowPreview(area snaparea.Area, _ snapDragWindow, _ Rect) {
	s.rec.add("show %s", area.Action)
}

func (s *fakeDragSink) HidePreview() { s.rec.add("hide") }

func (s *fakeDragSink) Commit(area snaparea.Area, _ snapDragWindow, id uint32, hasID bool) {
	if !hasID {
		s.rec.add("commit %s id=none", area.Action)
		return
	}
	s.rec.add("commit %s id=%d", area.Action, id)
}

const (
	testRightHalf = "rightHalf"
	testMaximize  = "maximize"
)

// testZones is the injected zone lookup. The top band (y <= 10) maximizes,
// and the right side (x >= 500) is a right half. Each call is logged with the
// prior zone.
func testZones(rec *dragRecorder) func(snaparea.Point, *snaparea.Area) *snaparea.Area {
	return func(loc snaparea.Point, prior *snaparea.Area) *snaparea.Area {
		rec.add("resolve %s prior=%s", fmtPoint(loc), priorZoneName(prior))
		switch {
		case loc.Y <= 10:
			return &snaparea.Area{Screen: 0, Directional: snaparea.DirTop, Action: testMaximize}
		case loc.X >= 500:
			return &snaparea.Area{Screen: 0, Directional: snaparea.DirRight, Action: testRightHalf}
		}
		return nil
	}
}

func priorZoneName(prior *snaparea.Area) string {
	if prior == nil {
		return "none"
	}
	return prior.Action
}

var dragInitialFrame = Rect{X: 100, Y: 100, Width: 400, Height: 300}

type dragFixture struct {
	rec     *dragRecorder
	native  *fakeDragNative
	history *fakeDragHistory
	win     *fakeDragWindow
	m       *snapDragMachine
}

func newDragFixture(cfg snapdrag.Config) *dragFixture {
	rec := &dragRecorder{}
	native := &fakeDragNative{rec: rec, server: map[uint32]Rect{7: dragInitialFrame}}
	win := &fakeDragWindow{native: native, id: 7, frame: dragInitialFrame}
	native.under = win
	history := &fakeDragHistory{rec: rec, last: map[uint32]fakeLastAction{}, restore: map[uint32]Rect{}}
	m := newSnapDragMachine(cfg, snapDragDeps{
		Native:  native,
		History: history,
		Sink:    &fakeDragSink{rec: rec},
		Resolve: testZones(rec),
	})
	return &dragFixture{rec: rec, native: native, history: history, win: win, m: m}
}

// moveTo sets the window's AX and WindowServer frames together, as a real move does.
func (f *dragFixture) moveTo(r Rect) {
	f.win.frame = r
	f.native.server[7] = r
}

func (f *dragFixture) send(ev snapdrag.Event) { f.m.Handle(ev) }

// expect checks the calls since the last expect and clears them.
func (f *dragFixture) expect(t *testing.T, want ...string) {
	t.Helper()
	got := f.rec.calls
	f.rec.calls = nil
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		require.FailNowf(t, "test failure", "calls:\n got:\n  %s\n want:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func dragDown(x, y, ts float64) snapdrag.Event {
	return snapdrag.Event{Kind: snapdrag.KindDown, Location: geometry.Point{X: x, Y: y}, HasLocation: true, Timestamp: ts}
}

func dragDragged(x, y, ts float64) snapdrag.Event {
	return snapdrag.Event{Kind: snapdrag.KindDragged, Location: geometry.Point{X: x, Y: y}, HasLocation: true, Timestamp: ts}
}

func dragUp(x, y, ts float64) snapdrag.Event {
	return snapdrag.Event{Kind: snapdrag.KindUp, Location: geometry.Point{X: x, Y: y}, HasLocation: true, Timestamp: ts}
}

func dragKey(code int, ts float64) snapdrag.Event {
	return snapdrag.Event{Kind: snapdrag.KindKeyDown, KeyCode: code, Timestamp: ts}
}

func withMods(ev snapdrag.Event, mods uint64) snapdrag.Event {
	ev.Modifiers = mods
	return ev
}

// previewOnly disables the restore paths, so a test sees only zone effects.
var previewOnly = snapdrag.Config{UnsnapRestore: false, UnsnapRestoreFromSizeChange: true, ObtainWindowOnClick: true}

var restoreOn = snapdrag.Config{UnsnapRestore: true, UnsnapRestoreFromSizeChange: true, ObtainWindowOnClick: true}

// hapticDragSink is the fake sink with the optional haptic method.
type hapticDragSink struct{ *fakeDragSink }

func (s hapticDragSink) Haptic() { s.rec.add("haptic") }
