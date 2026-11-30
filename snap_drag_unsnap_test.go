package main

import (
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"github.com/amammay/gowindowmanager/internal/snapdrag"
	"testing"

	"github.com/stretchr/testify/require"
)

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
	{
		_, ok := f.history.last[7]
		require.Falsef(t, ok, "last action still recorded after restore")
	}
	if f.m.nativeSizeRestore != nil {
		require.FailNowf(t, "test failure", "nativeSizeRestore = %+v, want nil when the size was achieved", *f.m.nativeSizeRestore)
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
	{
		_, ok := f.history.last[7]
		require.Truef(t, ok, "last action forgotten with restore disabled")
	}
}

func TestSnapDragSizeChangeSuppressesRestoreOnlyForSizeActions(t *testing.T) {
	cfg := snapdrag.Config{UnsnapRestore: true, UnsnapRestoreFromSizeChange: false, ObtainWindowOnClick: true}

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
	require.Falsef(t, pending == nil || pending.windowID != 7 || pending.size != (snapdrag.Size{Width: 800, Height: 600}) ||
		pending.lastAttemptOrigin != (snaparea.Point{X: 200, Y: 150}), "nativeSizeRestore = %+v, want window 7 at 800x600 from 200,150", pending)

	// The window is now 600x600, so the release is not a movement without
	// resizing and does not look up a zone. Mouse-up moves the pending size to
	// the released restore, which runs on the next poll.
	f.send(dragUp(300, 160, 1.10))
	f.expect(t)
	require.Nilf(t, f.m.nativeSizeRestore, "nativeSizeRestore not cleared on release")
	rr := f.m.releasedRestore
	require.Falsef(t, rr == nil || rr.windowID != 7 || rr.size != (snapdrag.Size{Width: 800, Height: 600}), "releasedRestore = %+v, want window 7 at 800x600", rr)

	// The next mouse-down starts a fresh gesture and clears the released restore.
	f.send(dragDown(150, 110, 2.00))
	f.expect(t, "lookup 150,110 eid=0")
	require.Nilf(t, f.m.releasedRestore, "releasedRestore survived a new mouse-down")
}
