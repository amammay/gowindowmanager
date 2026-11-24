package main

import (
	"fmt"
	"strings"
	"testing"
)

// dragRecorder collects the visible calls that the fakes receive, in order.
// Reads are not recorded, except the window lookups and zone resolutions,
// which show the machine's retries and zone checks.
type dragRecorder struct{ calls []string }

func (r *dragRecorder) add(format string, args ...any) {
	r.calls = append(r.calls, fmt.Sprintf(format, args...))
}

func fmtPoint(p snapPoint) string { return fmt.Sprintf("%g,%g", p.X, p.Y) }

func fmtRect(r Rect) string { return fmt.Sprintf("%g,%g,%g,%g", r.X, r.Y, r.Width, r.Height) }

type fakeDragNative struct {
	rec    *dragRecorder
	under  *fakeDragWindow
	server map[uint32]Rect
	cursor snapPoint
}

func (n *fakeDragNative) WindowUnderCursor(loc snapPoint, hasLoc bool, eventWindowID uint32) (snapDragWindow, bool) {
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

func (n *fakeDragNative) CursorLocation() snapPoint { return n.cursor }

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

func (s *fakeDragSink) ShowPreview(area snapArea, _ snapDragWindow, _ Rect) {
	s.rec.add("show %s", area.Action)
}

func (s *fakeDragSink) HidePreview() { s.rec.add("hide") }

func (s *fakeDragSink) Commit(area snapArea, _ snapDragWindow, id uint32, hasID bool) {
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
func testZones(rec *dragRecorder) func(snapPoint, *snapArea) *snapArea {
	return func(loc snapPoint, prior *snapArea) *snapArea {
		rec.add("resolve %s prior=%s", fmtPoint(loc), priorZoneName(prior))
		switch {
		case loc.Y <= 10:
			return &snapArea{Screen: 0, Directional: dirTop, Action: testMaximize}
		case loc.X >= 500:
			return &snapArea{Screen: 0, Directional: dirRight, Action: testRightHalf}
		}
		return nil
	}
}

func priorZoneName(prior *snapArea) string {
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

func newDragFixture(cfg snapDragConfig) *dragFixture {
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

func (f *dragFixture) send(ev snapDragEvent) { f.m.Handle(ev) }

// expect checks the calls since the last expect and clears them.
func (f *dragFixture) expect(t *testing.T, want ...string) {
	t.Helper()
	got := f.rec.calls
	f.rec.calls = nil
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("calls:\n got:\n  %s\n want:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func dragDown(x, y, ts float64) snapDragEvent {
	return snapDragEvent{Kind: snapDragDown, Location: snapPoint{X: x, Y: y}, HasLocation: true, Timestamp: ts}
}

func dragDragged(x, y, ts float64) snapDragEvent {
	return snapDragEvent{Kind: snapDragDragged, Location: snapPoint{X: x, Y: y}, HasLocation: true, Timestamp: ts}
}

func dragUp(x, y, ts float64) snapDragEvent {
	return snapDragEvent{Kind: snapDragUp, Location: snapPoint{X: x, Y: y}, HasLocation: true, Timestamp: ts}
}

func dragKey(code int, ts float64) snapDragEvent {
	return snapDragEvent{Kind: snapDragKeyDown, KeyCode: code, Timestamp: ts}
}

func withMods(ev snapDragEvent, mods uint64) snapDragEvent {
	ev.Modifiers = mods
	return ev
}

// previewOnly disables the restore paths, so a test sees only zone effects.
var previewOnly = snapDragConfig{UnsnapRestore: false, UnsnapRestoreFromSizeChange: true, ObtainWindowOnClick: true}

var restoreOn = snapDragConfig{UnsnapRestore: true, UnsnapRestoreFromSizeChange: true, ObtainWindowOnClick: true}

func TestSnapDragPreviewShowsOncePerZone(t *testing.T) {
	f := newDragFixture(previewOnly)
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")

	f.moveTo(Rect{X: 200, Y: 150, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 1.02))
	f.expect(t, "resolve 300,160 prior=none")

	f.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	f.send(dragDragged(520, 160, 1.04))
	f.expect(t, "resolve 520,160 prior=none", "show rightHalf")

	f.send(dragDragged(530, 165, 1.06))
	f.expect(t, "resolve 530,165 prior=rightHalf")
	f.send(dragDragged(600, 170, 1.08))
	f.expect(t, "resolve 600,170 prior=rightHalf")

	f.send(dragDragged(300, 170, 1.10))
	f.expect(t, "resolve 300,170 prior=rightHalf", "hide")
	f.send(dragDragged(300, 175, 1.12))
	f.expect(t, "resolve 300,175 prior=none")

	f.send(dragDragged(520, 180, 1.14))
	f.expect(t, "resolve 520,180 prior=none", "show rightHalf")

	f.send(dragUp(520, 180, 1.16))
	f.expect(t, "resolve 520,180 prior=rightHalf", "hide", "commit rightHalf id=7")
	if f.m.currentSnapArea != nil {
		t.Fatalf("currentSnapArea after commit = %+v, want nil", *f.m.currentSnapArea)
	}
}

func TestSnapDragZoneChangeReshows(t *testing.T) {
	f := newDragFixture(previewOnly)
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")
	f.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 1.02))
	f.expect(t, "resolve 300,160 prior=none")
	f.send(dragDragged(520, 160, 1.04))
	f.expect(t, "resolve 520,160 prior=none", "show rightHalf")

	// Moving into the top band changes the zone: the new preview replaces the old one with no hide between.
	f.send(dragDragged(300, 5, 1.06))
	f.expect(t, "resolve 300,5 prior=rightHalf", "show maximize")

	// Release at the same place commits the zone under the release.
	f.send(dragUp(300, 5, 1.08))
	f.expect(t, "resolve 300,5 prior=maximize", "hide", "commit maximize id=7")
}

func TestSnapDragReleaseWithdrawnFromEdgeCommitsNothing(t *testing.T) {
	f := newDragFixture(previewOnly)
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")
	f.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 1.02))
	f.expect(t, "resolve 300,160 prior=none")
	f.send(dragDragged(520, 160, 1.04))
	f.expect(t, "resolve 520,160 prior=none", "show rightHalf")

	// The release is outside every zone. The preview hides, and the fast-drag
	// fallback finds nothing at the same position, so nothing commits.
	f.send(dragUp(300, 160, 1.10))
	f.expect(t, "resolve 300,160 prior=rightHalf", "hide", "resolve 300,160 prior=none")
}

func TestSnapDragUpWithoutZoneCommitsNothing(t *testing.T) {
	f := newDragFixture(previewOnly)
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")
	f.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 1.02))
	f.expect(t, "resolve 300,160 prior=none")
	f.send(dragUp(300, 160, 1.04))
	f.expect(t, "resolve 300,160 prior=none")
}

func TestSnapDragEscapeCancelsUntilNextDown(t *testing.T) {
	f := newDragFixture(previewOnly)
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")
	f.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 1.02))
	f.expect(t, "resolve 300,160 prior=none")
	f.send(dragDragged(520, 160, 1.04))
	f.expect(t, "resolve 520,160 prior=none", "show rightHalf")

	// Other keys are ignored. Escape hides the preview and cancels the gesture.
	f.send(dragKey(0, 1.05))
	f.expect(t)
	f.send(dragKey(snapDragEscapeKeyCode, 1.06))
	f.expect(t, "hide")
	if f.m.currentSnapArea != nil || !f.m.nativeGesture.cancelled {
		t.Fatalf("after escape: currentSnapArea=%v cancelled=%v", f.m.currentSnapArea, f.m.nativeGesture.cancelled)
	}

	// Later drags and the release do nothing.
	f.send(dragDragged(520, 170, 1.08))
	f.send(dragUp(520, 170, 1.10))
	f.expect(t)

	// The next mouse-down starts a new gesture.
	f.send(dragDown(150, 110, 2.00))
	f.expect(t, "lookup 150,110 eid=0")
	if f.m.nativeGesture.cancelled || !f.m.nativeGesture.held {
		t.Fatalf("new gesture: cancelled=%v held=%v", f.m.nativeGesture.cancelled, f.m.nativeGesture.held)
	}
}

func TestSnapDragResizeIsNotAMove(t *testing.T) {
	f := newDragFixture(previewOnly)
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")

	// Same origin and a larger size: two shared edges, so this is a resize.
	f.moveTo(Rect{X: 100, Y: 100, Width: 500, Height: 300})
	f.send(dragDragged(300, 160, 1.02))
	f.expect(t, "forget 7")

	// A cursor in a zone during a resize shows nothing, and the window is not moving.
	f.send(dragDragged(520, 160, 1.04))
	f.expect(t, "forget 7")

	// The release commits nothing, since the size changed.
	f.send(dragUp(520, 160, 1.06))
	f.expect(t)
}

func TestSnapDragModifiersMismatchHidesAndPreventsCommit(t *testing.T) {
	cfg := snapDragConfig{SnapModifiers: 0x100000, UnsnapRestoreFromSizeChange: true, ObtainWindowOnClick: true}
	const cmd = uint64(0x100000)
	f := newDragFixture(cfg)
	f.send(withMods(dragDown(150, 110, 1.00), cmd))
	f.expect(t, "lookup 150,110 eid=0")

	f.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	f.send(withMods(dragDragged(300, 160, 1.02), cmd))
	f.expect(t, "resolve 300,160 prior=none")

	// Extra bits outside the device-independent mask do not count.
	f.send(withMods(dragDragged(520, 160, 1.04), cmd|0x1))
	f.expect(t, "resolve 520,160 prior=none", "show rightHalf")

	// A mismatch hides the preview and clears the zone.
	f.send(withMods(dragDragged(520, 170, 1.06), 0))
	f.expect(t, "hide")
	// While the mismatch lasts, drags do not resolve zones.
	f.send(withMods(dragDragged(520, 175, 1.08), cmd|0x200000))
	f.expect(t)

	// The release without the modifiers still resolves the zone in the
	// fallback path, but it only hides and does not commit.
	f.send(withMods(dragUp(520, 160, 1.10), 0))
	f.expect(t, "resolve 520,160 prior=none", "hide")
}

func TestSnapDragFullScreenIgnoresGestureOnItsDisplay(t *testing.T) {
	f := newDragFixture(previewOnly)
	window := Rect{X: 0, Y: 0, Width: 1000, Height: 800}
	displays := []Rect{{X: 0, Y: 0, Width: 1000, Height: 800}, {X: 1000, Y: 0, Width: 1000, Height: 800}}
	f.m.SetFullScreenGate(newFullScreenSnapGate(true, &window, displays))

	// A gesture that starts on the fullscreen display is left alone.
	f.send(dragDown(500, 400, 1.00))
	f.send(dragDragged(520, 410, 1.02))
	f.send(dragUp(520, 410, 1.04))
	f.expect(t)

	// One that starts on the other display is tracked as usual.
	f.send(dragDown(1500, 400, 2.00))
	f.expect(t, "lookup 1500,400 eid=0")
	f.moveTo(Rect{X: 1520, Y: 400, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 2.02))
	f.expect(t, "resolve 300,160 prior=none")
}

func TestSnapDragFullScreenResetsHeldGesture(t *testing.T) {
	f := newDragFixture(previewOnly)
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")
	f.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 1.02))
	f.expect(t, "resolve 300,160 prior=none")
	f.send(dragDragged(520, 160, 1.04))
	f.expect(t, "resolve 520,160 prior=none", "show rightHalf")

	// The window goes fullscreen with the release lost. The next mouse-down
	// on its display ends the held gesture, which hides the preview.
	window := Rect{X: 0, Y: 0, Width: 1000, Height: 800}
	f.m.SetFullScreenGate(newFullScreenSnapGate(true, &window, []Rect{{X: 0, Y: 0, Width: 1000, Height: 800}}))
	f.send(dragDown(500, 400, 1.10))
	f.expect(t, "hide")
	if f.m.nativeGesture.held || f.m.currentSnapArea != nil {
		t.Fatalf("held=%v currentSnapArea=%v after reset", f.m.nativeGesture.held, f.m.currentSnapArea)
	}

	// The remaining events of that gesture are ignored, and so is a mouse-down
	// without a location while fullscreen.
	f.send(dragDragged(520, 170, 1.12))
	f.send(dragUp(520, 170, 1.14))
	f.send(snapDragEvent{Kind: snapDragDown, Timestamp: 1.16})
	f.expect(t)
}

func TestSnapDragWindowIDRetryCapAndThrottle(t *testing.T) {
	f := newDragFixture(previewOnly)
	f.native.under = nil
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")

	// Each drag is a lookup attempt, subject to the 0.1 s interval.
	f.send(dragDragged(300, 160, 1.00))
	f.expect(t, "lookup 150,110 eid=0")
	f.send(dragDragged(300, 160, 1.05)) // within 0.1 s of the last attempt
	f.expect(t)
	f.send(dragDragged(300, 160, 1.20))
	f.expect(t, "lookup 150,110 eid=0")
	if f.m.windowIdAttempt != 2 {
		t.Fatalf("windowIdAttempt = %d, want 2", f.m.windowIdAttempt)
	}

	// Drags 0.2 s apart use up the remaining attempts, and no more are made.
	for i := 0; i < 30; i++ {
		f.send(dragDragged(300, 160, 2.00+0.2*float64(i)))
	}
	lookups := 0
	for _, c := range f.rec.calls {
		if strings.HasPrefix(c, "lookup") {
			lookups++
		}
	}
	f.rec.calls = nil
	if lookups != 18 {
		t.Fatalf("lookups in the capped run = %d, want 18", lookups)
	}
	if f.m.windowIdAttempt != snapDragWindowIDAttemptLimit {
		t.Fatalf("windowIdAttempt = %d, want %d", f.m.windowIdAttempt, snapDragWindowIDAttemptLimit)
	}
	f.send(dragDragged(300, 160, 9.00))
	f.expect(t)
}

func TestSnapDragWindowIDRetryFindsLateWindow(t *testing.T) {
	f := newDragFixture(previewOnly)
	f.native.under = nil
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")
	f.send(dragDragged(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")

	// The window is found on the retry. Its frame has not moved yet, so the
	// first drag only starts tracking.
	f.native.under = f.win
	f.send(dragDragged(150, 110, 1.20))
	f.expect(t, "lookup 150,110 eid=0")
	if f.m.windowId == nil || *f.m.windowId != 7 {
		t.Fatalf("windowId = %v, want 7", f.m.windowId)
	}

	f.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	f.send(dragDragged(520, 160, 1.40))
	f.expect(t, "resolve 520,160 prior=none", "show rightHalf")
}

func TestSnapDragFastDragCommitsOnMouseUp(t *testing.T) {
	f := newDragFixture(previewOnly)
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")

	// No drag events arrive. The window has moved by mouse-up, and the zone
	// is found there, so the fallback commits.
	f.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	f.send(dragUp(520, 160, 1.10))
	f.expect(t, "resolve 520,160 prior=none", "hide", "commit rightHalf id=7")
}

func TestSnapDragFastDragUnsnapRestoresBeforeFallback(t *testing.T) {
	f := newDragFixture(restoreOn)
	f.history.last[7] = fakeLastAction{rect: dragInitialFrame}
	f.history.restore[7] = Rect{X: 50, Y: 50, Width: 800, Height: 600}
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")

	f.moveTo(Rect{X: 200, Y: 150, Width: 400, Height: 300})
	f.send(dragUp(300, 160, 1.10))
	// The restore runs first. Then the zone at the release is checked, and
	// there is none here.
	f.expect(t, "setframe 200,150,800,600 pos=false", "forget 7", "resolve 300,160 prior=none")
}

func TestSnapDragUnsnapRestoreAppliesSavedSize(t *testing.T) {
	f := newDragFixture(restoreOn)
	f.history.last[7] = fakeLastAction{rect: dragInitialFrame}
	f.history.restore[7] = Rect{X: 50, Y: 50, Width: 800, Height: 600}
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")

	// The grab point (150,110) maps to (250,160) on the moved window. The
	// frame needs no shift, so the origin stays at the current position.
	f.moveTo(Rect{X: 200, Y: 150, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 1.02))
	f.expect(t, "setframe 200,150,800,600 pos=false", "forget 7", "resolve 300,160 prior=none")
	if _, ok := f.history.last[7]; ok {
		t.Fatalf("last action still recorded after restore")
	}
	if f.m.nativeSizeRestore != nil {
		t.Fatalf("nativeSizeRestore = %+v, want nil when the size was achieved", *f.m.nativeSizeRestore)
	}
}

func TestSnapDragUnsnapRecordsRestoreRectForUnplacedWindow(t *testing.T) {
	f := newDragFixture(restoreOn)
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")

	f.moveTo(Rect{X: 200, Y: 150, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 1.02))
	f.expect(t, "restore-set 7 100,100,400,300", "resolve 300,160 prior=none")
}

func TestSnapDragUnsnapRecordsRestoreRectWhenLastActionIsElsewhere(t *testing.T) {
	f := newDragFixture(restoreOn)
	// The last action was at some other frame, so this window was not placed where it is.
	f.history.last[7] = fakeLastAction{rect: Rect{X: 1, Y: 1, Width: 1, Height: 1}}
	f.history.restore[7] = Rect{Width: 800, Height: 600}
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")
	f.moveTo(Rect{X: 200, Y: 150, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 1.02))
	f.expect(t, "restore-set 7 100,100,400,300", "resolve 300,160 prior=none")
}

func TestSnapDragUnsnapRestoreDisabledDoesNothing(t *testing.T) {
	f := newDragFixture(previewOnly)
	f.history.last[7] = fakeLastAction{rect: dragInitialFrame}
	f.history.restore[7] = Rect{Width: 800, Height: 600}
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")

	f.moveTo(Rect{X: 200, Y: 150, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 1.02))
	f.expect(t, "resolve 300,160 prior=none")
	if _, ok := f.history.last[7]; !ok {
		t.Fatalf("last action forgotten with restore disabled")
	}
}

func TestSnapDragSizeChangeSuppressesRestoreOnlyForSizeActions(t *testing.T) {
	cfg := snapDragConfig{UnsnapRestore: true, UnsnapRestoreFromSizeChange: false, ObtainWindowOnClick: true}

	t.Run("size action", func(t *testing.T) {
		f := newDragFixture(cfg)
		f.history.last[7] = fakeLastAction{rect: dragInitialFrame, size: true}
		f.history.restore[7] = Rect{Width: 800, Height: 600}
		f.send(dragDown(150, 110, 1.00))
		f.expect(t, "lookup 150,110 eid=0")
		f.moveTo(Rect{X: 200, Y: 150, Width: 400, Height: 300})
		f.send(dragDragged(300, 160, 1.02))
		f.expect(t, "resolve 300,160 prior=none")
	})

	t.Run("move action", func(t *testing.T) {
		f := newDragFixture(cfg)
		f.history.last[7] = fakeLastAction{rect: dragInitialFrame, size: false}
		f.history.restore[7] = Rect{Width: 800, Height: 600}
		f.send(dragDown(150, 110, 1.00))
		f.expect(t, "lookup 150,110 eid=0")
		f.moveTo(Rect{X: 200, Y: 150, Width: 400, Height: 300})
		f.send(dragDragged(300, 160, 1.02))
		f.expect(t, "setframe 200,150,800,600 pos=false", "forget 7", "resolve 300,160 prior=none")
	})
}

func TestSnapDragAchievedSizeMismatchKeepsNativeSizeRestorePending(t *testing.T) {
	f := newDragFixture(restoreOn)
	f.win.clampWidth = 600
	f.history.last[7] = fakeLastAction{rect: dragInitialFrame}
	f.history.restore[7] = Rect{Width: 800, Height: 600}
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")

	f.moveTo(Rect{X: 200, Y: 150, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 1.02))
	f.expect(t, "setframe 200,150,800,600 pos=false", "forget 7", "resolve 300,160 prior=none")

	pending := f.m.nativeSizeRestore
	if pending == nil || pending.windowID != 7 || pending.size != (snapDragSize{Width: 800, Height: 600}) ||
		pending.lastAttemptOrigin != (snapPoint{X: 200, Y: 150}) {
		t.Fatalf("nativeSizeRestore = %+v, want window 7 at 800x600 from 200,150", pending)
	}

	// The window is now 600x600, so the release is not a movement without
	// resizing and does not look up a zone. Mouse-up moves the pending size to
	// the released restore, which runs on the next poll.
	f.send(dragUp(300, 160, 1.10))
	f.expect(t)
	if f.m.nativeSizeRestore != nil {
		t.Fatalf("nativeSizeRestore not cleared on release")
	}
	rr := f.m.releasedRestore
	if rr == nil || rr.windowID != 7 || rr.size != (snapDragSize{Width: 800, Height: 600}) {
		t.Fatalf("releasedRestore = %+v, want window 7 at 800x600", rr)
	}

	// The next mouse-down starts a fresh gesture and clears the released restore.
	f.send(dragDown(150, 110, 2.00))
	f.expect(t, "lookup 150,110 eid=0")
	if f.m.releasedRestore != nil {
		t.Fatalf("releasedRestore survived a new mouse-down")
	}
}

func TestSnapDragBeginNativeDragCountsGenerations(t *testing.T) {
	f := newDragFixture(previewOnly)
	first := f.m.beginNativeDrag()
	second := f.m.beginNativeDrag()
	if second != first+1 {
		t.Fatalf("generations = %d then %d, want consecutive", first, second)
	}
}

func TestWindowDragGeometrySelectsSource(t *testing.T) {
	initial := Rect{X: 100, Y: 100, Width: 400, Height: 300}
	initialServer := Rect{X: 100, Y: 100, Width: 400, Height: 300}
	server := Rect{X: 200, Y: 150, Width: 400, Height: 300}
	ax := Rect{X: 0, Y: 0, Width: 1, Height: 1}
	axFrame := func() (Rect, bool) { return ax, true }

	t.Run("server frames when both valid", func(t *testing.T) {
		g, ok := newWindowDragGeometry(&initial, &initialServer, &server, axFrame)
		if !ok || g.currentFrame != server || *g.initialFrame != initialServer {
			t.Fatalf("got %+v ok=%v, want server frames", g, ok)
		}
		if !g.isMoving() {
			t.Fatalf("server move not seen as moving")
		}
	})
	t.Run("AX when the server frame is missing", func(t *testing.T) {
		g, ok := newWindowDragGeometry(&initial, &initialServer, nil, axFrame)
		if !ok || g.currentFrame != ax || *g.initialFrame != initial {
			t.Fatalf("got %+v ok=%v, want AX frames", g, ok)
		}
	})
	t.Run("AX when the server frame is empty", func(t *testing.T) {
		empty := Rect{X: 200, Y: 150}
		g, ok := newWindowDragGeometry(&initial, &initialServer, &empty, axFrame)
		if !ok || g.currentFrame != ax {
			t.Fatalf("got %+v ok=%v, want AX frames", g, ok)
		}
	})
	t.Run("AX empty frame is still accepted", func(t *testing.T) {
		zero := Rect{X: 5, Y: 5}
		g, ok := newWindowDragGeometry(&initial, nil, nil, func() (Rect, bool) { return zero, true })
		if !ok || g.currentFrame != zero {
			t.Fatalf("got %+v ok=%v, want the AX frame", g, ok)
		}
	})
	t.Run("no frame at all", func(t *testing.T) {
		if _, ok := newWindowDragGeometry(&initial, nil, nil, func() (Rect, bool) { return Rect{}, false }); ok {
			t.Fatalf("geometry built without any frame")
		}
	})
	t.Run("server initial frame is used even when the AX initial is nil", func(t *testing.T) {
		g, ok := newWindowDragGeometry(nil, &initialServer, &server, axFrame)
		if !ok || *g.initialFrame != initialServer {
			t.Fatalf("got %+v ok=%v, want the server initial frame", g, ok)
		}
	})
	t.Run("AX without an initial frame is never moving or restored", func(t *testing.T) {
		g, ok := newWindowDragGeometry(nil, nil, nil, func() (Rect, bool) { return server, true })
		if !ok {
			t.Fatalf("no geometry")
		}
		if !g.isResizing() || g.isMoving() || g.movedWithoutResizing() {
			t.Fatalf("nil initial: resizing=%v moving=%v moved=%v", g.isResizing(), g.isMoving(), g.movedWithoutResizing())
		}
	})
}

func TestWindowDragGeometryClassification(t *testing.T) {
	initial := Rect{X: 100, Y: 100, Width: 400, Height: 300}
	geo := func(cur Rect) windowDragGeometry {
		g, ok := newWindowDragGeometry(&initial, nil, nil, func() (Rect, bool) { return cur, true })
		if !ok {
			t.Fatalf("no geometry for %v", cur)
		}
		return g
	}
	tests := []struct {
		name                         string
		cur                          Rect
		resizing, moving, movedNoRsz bool
	}{
		{"unchanged", initial, false, false, false},
		{"move keeps size", Rect{X: 200, Y: 150, Width: 400, Height: 300}, false, true, true},
		{"resize from the bottom right", Rect{X: 100, Y: 100, Width: 500, Height: 400}, true, false, false},
		{"resize from the right edge", Rect{X: 100, Y: 100, Width: 500, Height: 300}, true, false, false},
		{"size change with one shared edge is a move", Rect{X: 200, Y: 150, Width: 300, Height: 200}, false, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			g := geo(tt.cur)
			if g.isResizing() != tt.resizing || g.isMoving() != tt.moving || g.movedWithoutResizing() != tt.movedNoRsz {
				t.Fatalf("resizing=%v moving=%v moved=%v, want %v %v %v",
					g.isResizing(), g.isMoving(), g.movedWithoutResizing(), tt.resizing, tt.moving, tt.movedNoRsz)
			}
		})
	}
}

func TestNumSharedEdges(t *testing.T) {
	base := Rect{X: 100, Y: 100, Width: 400, Height: 300}
	tests := []struct {
		name string
		b    Rect
		want int
	}{
		{"identical", base, 4},
		{"same origin, narrower", Rect{X: 100, Y: 100, Width: 200, Height: 300}, 3},
		{"same origin and size shifted by one", Rect{X: 101, Y: 100, Width: 400, Height: 300}, 2},
		{"disjoint", Rect{X: 0, Y: 0, Width: 10, Height: 10}, 0},
		{"negative width normalizes to the same edges", Rect{X: 500, Y: 100, Width: -400, Height: 300}, 4},
		{"exact equality, not a tolerance", Rect{X: 100 + 1e-12, Y: 100, Width: 400, Height: 300}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := numSharedEdges(base, tt.b); got != tt.want {
				t.Fatalf("numSharedEdges = %d, want %d", got, tt.want)
			}
		})
	}
}

func TestReleasedMovement(t *testing.T) {
	at := func(x, y float64) Rect { return Rect{X: x, Y: y, Width: 400, Height: 300} }
	server := func(r Rect) *Rect { return &r }
	tests := []struct {
		name          string
		initialAX     Rect
		initialServer Rect
		ax            Rect
		server        *Rect
		want          bool
	}{
		{"server moved without resizing", at(100, 100), at(100, 100), at(100, 100), server(at(200, 150)), true},
		{"persistent difference between sources is not movement", at(100, 100), at(100, 100), at(200, 150), server(at(100, 100)), false},
		{"AX catches up after a stale mouse-down read", at(100, 100), at(200, 150), at(200, 150), server(at(200, 150)), true},
		{"no server frame and AX moved", at(100, 100), at(100, 100), at(200, 150), nil, false},
		{"nothing moved", at(100, 100), at(100, 100), at(100, 100), server(at(100, 100)), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := releasedMovement(tt.initialAX, tt.initialServer, tt.ax, tt.server); got != tt.want {
				t.Fatalf("releasedMovement = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDragRestorePlacement(t *testing.T) {
	t.Run("reference cursor maps the grab point onto the current frame", func(t *testing.T) {
		initial := Rect{X: 100, Y: 100, Width: 400, Height: 300}
		current := Rect{X: 200, Y: 150, Width: 400, Height: 300}
		got := dragReferenceCursor(current, &initial, &snapPoint{X: 150, Y: 110}, snapPoint{X: -1, Y: -1})
		if got != (snapPoint{X: 250, Y: 160}) {
			t.Fatalf("reference cursor = %v, want 250,160", got)
		}
	})
	t.Run("reference cursor falls back without both references", func(t *testing.T) {
		fallback := snapPoint{X: 9, Y: 8}
		if got := dragReferenceCursor(Rect{}, nil, &snapPoint{}, fallback); got != fallback {
			t.Fatalf("reference cursor = %v, want fallback", got)
		}
		if got := dragReferenceCursor(Rect{}, &Rect{}, nil, fallback); got != fallback {
			t.Fatalf("reference cursor = %v, want fallback", got)
		}
	})

	current := Rect{X: 100, Y: 50, Width: 1000, Height: 300}
	size := snapDragSize{Width: 600, Height: 300}
	tests := []struct {
		name   string
		cursor *snapPoint
		wantX  float64
	}{
		{"no cursor keeps the origin", nil, 100},
		{"grab near the left keeps the origin", &snapPoint{X: 110}, 100},
		{"grab at the right moves as far as needed", &snapPoint{X: 950}, 382},
		{"grab in the middle of the window", &snapPoint{X: 1000}, 432},
		{"shift is capped at the width difference", &snapPoint{X: 1100}, 500},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := dragRestoreFrame(current, size, tt.cursor)
			if got.X != tt.wantX || got.Y != 50 || got.Width != 600 || got.Height != 300 {
				t.Fatalf("frame = %+v, want x=%v with size 600x300", got, tt.wantX)
			}
		})
	}
}

func TestFullScreenSnapGate(t *testing.T) {
	two := []Rect{{X: 0, Y: 0, Width: 1000, Height: 800}, {X: 1000, Y: 0, Width: 1000, Height: 800}}
	one := two[:1]
	at := func(x, y float64) *snapPoint { return &snapPoint{X: x, Y: y} }
	on := func(r Rect) *Rect { return &r }

	t.Run("not fullscreen ignores nothing", func(t *testing.T) {
		g := newFullScreenSnapGate(false, on(two[0]), two)
		if g.ignoresGesture(at(500, 400)) || g.ignoresGesture(nil) || g.suspendsListening || g.displayFrame != nil {
			t.Fatalf("inactive gate: %+v", g)
		}
	})
	t.Run("fullscreen on one of two displays", func(t *testing.T) {
		g := newFullScreenSnapGate(true, on(Rect{X: 1100, Y: 100, Width: 300, Height: 300}), two)
		if g.displayFrame == nil || *g.displayFrame != two[1] || g.suspendsListening {
			t.Fatalf("gate = %+v", g)
		}
		if !g.ignoresGesture(at(1500, 400)) || g.ignoresGesture(at(500, 400)) {
			t.Fatalf("gesture on the fullscreen display should be ignored and the other display kept")
		}
	})
	t.Run("the edge at maxX is outside its display", func(t *testing.T) {
		g := newFullScreenSnapGate(true, on(two[0]), two)
		if g.ignoresGesture(at(1000, 400)) {
			t.Fatalf("maxX edge counted as inside the display")
		}
	})
	t.Run("one display suspends listening", func(t *testing.T) {
		g := newFullScreenSnapGate(true, on(one[0]), one)
		if !g.suspendsListening || !g.ignoresGesture(at(500, 400)) {
			t.Fatalf("gate = %+v", g)
		}
	})
	t.Run("unknown window frame ignores everything and suspends", func(t *testing.T) {
		g := newFullScreenSnapGate(true, nil, two)
		if g.displayFrame != nil || !g.suspendsListening || !g.ignoresGesture(at(500, 400)) {
			t.Fatalf("gate = %+v", g)
		}
	})
	t.Run("gesture without a location is ignored", func(t *testing.T) {
		g := newFullScreenSnapGate(true, on(two[0]), two)
		if !g.ignoresGesture(nil) {
			t.Fatalf("location-less gesture not ignored")
		}
	})
	t.Run("the display with the largest overlap wins", func(t *testing.T) {
		d, ok := fullScreenDisplayContaining(on(Rect{X: 900, Y: 0, Width: 400, Height: 800}), two)
		if !ok || d != two[1] {
			t.Fatalf("display = %+v ok=%v, want the second display", d, ok)
		}
	})
	t.Run("an empty window frame has no display", func(t *testing.T) {
		if _, ok := fullScreenDisplayContaining(on(Rect{X: 10, Y: 10}), two); ok {
			t.Fatalf("empty window matched a display")
		}
	})
}

func TestSnapDragCanSnapModifiers(t *testing.T) {
	const cmd = uint64(0x100000)
	const opt = uint64(0x80000)
	ev := func(mods uint64) snapDragEvent { return snapDragEvent{Modifiers: mods} }

	none := newSnapDragMachine(snapDragConfig{}, snapDragDeps{})
	if !none.canSnap(ev(0)) || !none.canSnap(ev(cmd|opt)) {
		t.Fatalf("no required modifiers should allow any event")
	}

	cmdOnly := newSnapDragMachine(snapDragConfig{SnapModifiers: cmd}, snapDragDeps{})
	if !cmdOnly.canSnap(ev(cmd)) || !cmdOnly.canSnap(ev(cmd|0x1)) {
		t.Fatalf("bits outside the device-independent mask should be ignored")
	}
	if cmdOnly.canSnap(ev(0)) || cmdOnly.canSnap(ev(cmd|opt)) {
		t.Fatalf("a missing or extra modifier should prevent snapping")
	}
}

func TestSnapDragConfigFrom(t *testing.T) {
	cfg := snapDragConfigFrom(SettingsSnapshot{SnapModifiers: 0x100000, UnsnapRestore: true, UnsnapRestoreFromSizeChange: false})
	if cfg.SnapModifiers != 0x100000 || !cfg.UnsnapRestore || cfg.UnsnapRestoreFromSizeChange {
		t.Fatalf("config = %+v", cfg)
	}
	if cfg.ObtainWindowOnClick || cfg.HapticFeedbackOnSnap {
		t.Fatalf("zero settings must leave the lookup and haptic fields false: %+v", cfg)
	}
	def := snapDragConfigFrom(DefaultSettings())
	if !def.ObtainWindowOnClick || def.HapticFeedbackOnSnap {
		t.Fatalf("defaults = %+v; obtainWindowOnClick is on and hapticFeedbackOnSnap is off", def)
	}
	on := snapDragConfigFrom(SettingsSnapshot{ObtainWindowOnClick: false, HapticFeedbackOnSnap: true})
	if on.ObtainWindowOnClick || !on.HapticFeedbackOnSnap {
		t.Fatalf("config = %+v", on)
	}
	if got := snapDragConfigFrom(SettingsSnapshot{SnapModifiers: -5}).SnapModifiers; got != 0 {
		t.Fatalf("negative snap modifiers = %d, want 0", got)
	}
}

// hapticDragSink is the fake sink with the optional haptic method.
type hapticDragSink struct{ *fakeDragSink }

func (s hapticDragSink) Haptic() { s.rec.add("haptic") }

func TestSnapDragObtainWindowOnClickOffLooksUpOnFirstDrag(t *testing.T) {
	cfg := previewOnly
	cfg.ObtainWindowOnClick = false
	f := newDragFixture(cfg)
	f.send(dragDown(150, 110, 1.00))
	f.expect(t) // no lookup on mouse-down
	if f.m.windowElement != nil || f.m.windowId != nil {
		t.Fatalf("mouse-down with the lookup off must not hold a window")
	}

	// The first drag makes the lookup at the mouse-down location, through the
	// retry path. The window has not moved yet, so the drag is not a move.
	f.send(dragDragged(150, 110, 1.02))
	f.expect(t, "lookup 150,110 eid=0")
	if f.m.windowId == nil || *f.m.windowId != 7 {
		t.Fatalf("window ID after the first drag = %v, want 7", f.m.windowId)
	}

	f.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 1.04))
	f.expect(t, "resolve 300,160 prior=none")
}

func TestSnapDragObtainWindowOnClickOnLooksUpOnDown(t *testing.T) {
	f := newDragFixture(previewOnly)
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")
	if f.m.windowId == nil || *f.m.windowId != 7 {
		t.Fatalf("window ID after mouse-down = %v, want 7", f.m.windowId)
	}
}

func TestSnapDragHapticOnNewZoneEntryOnly(t *testing.T) {
	cfg := previewOnly
	cfg.HapticFeedbackOnSnap = true
	f := newDragFixture(cfg)
	f.m.sink = hapticDragSink{&fakeDragSink{rec: f.rec}}
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")
	f.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 1.02))
	f.expect(t, "resolve 300,160 prior=none")

	// Entering a zone plays one haptic before the preview is shown.
	f.send(dragDragged(520, 160, 1.04))
	f.expect(t, "resolve 520,160 prior=none", "haptic", "show rightHalf")

	// Moving within the same zone plays nothing.
	f.send(dragDragged(530, 165, 1.06))
	f.send(dragDragged(600, 170, 1.08))
	f.expect(t, "resolve 530,165 prior=rightHalf", "resolve 600,170 prior=rightHalf")

	// Leaving the zone hides the preview without a haptic.
	f.send(dragDragged(300, 170, 1.10))
	f.expect(t, "resolve 300,170 prior=rightHalf", "hide")

	// Re-entering the zone is a new entry, and a switch to another zone is one too.
	f.send(dragDragged(520, 180, 1.12))
	f.expect(t, "resolve 520,180 prior=none", "haptic", "show rightHalf")
	f.send(dragDragged(300, 5, 1.14))
	f.expect(t, "resolve 300,5 prior=rightHalf", "haptic", "show maximize")
}

func TestSnapDragHapticOffOrWithoutSinkMethodIsSilent(t *testing.T) {
	// Off: the sink offers the method, but the setting is off.
	f := newDragFixture(previewOnly)
	f.m.sink = hapticDragSink{&fakeDragSink{rec: f.rec}}
	f.send(dragDown(150, 110, 1.00))
	f.expect(t, "lookup 150,110 eid=0")
	f.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 1.02))
	f.expect(t, "resolve 300,160 prior=none")
	f.send(dragDragged(520, 160, 1.04))
	f.expect(t, "resolve 520,160 prior=none", "show rightHalf")

	// On, with a sink that has no haptic method: the zone still shows, with no call.
	cfg := previewOnly
	cfg.HapticFeedbackOnSnap = true
	g := newDragFixture(cfg)
	g.send(dragDown(150, 110, 1.00))
	g.expect(t, "lookup 150,110 eid=0")
	g.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	g.send(dragDragged(300, 160, 1.02))
	g.expect(t, "resolve 300,160 prior=none")
	g.send(dragDragged(520, 160, 1.04))
	g.expect(t, "resolve 520,160 prior=none", "show rightHalf")
}

func TestSnapDragReleaseIntoZoneFinishesMotion(t *testing.T) {
	f := newDragFixture(previewOnly)
	finished := 0
	f.m.finishMotion = func() { finished++ }
	f.send(dragDown(150, 110, 1.00))
	f.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 1.02))
	f.send(dragDragged(520, 160, 1.04))
	if finished != 0 {
		t.Fatalf("finish during the drag = %d, want 0", finished)
	}
	f.send(dragUp(520, 180, 1.16))
	if finished != 1 {
		t.Fatalf("finish at a release into a zone = %d, want 1", finished)
	}
}

func TestSnapDragReleaseWithoutZoneDoesNotFinishMotion(t *testing.T) {
	f := newDragFixture(previewOnly)
	finished := 0
	f.m.finishMotion = func() { finished++ }
	f.send(dragDown(150, 110, 1.00))
	f.moveTo(Rect{X: 320, Y: 160, Width: 400, Height: 300})
	f.send(dragDragged(300, 160, 1.02))
	f.send(dragUp(300, 160, 1.04))
	if finished != 0 {
		t.Fatalf("finish without a zone = %d, want 0", finished)
	}
}
