package main

import (
	"github.com/amammay/gowindowmanager/internal/snapdrag"
	"testing"

	"github.com/stretchr/testify/require"
)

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
		require.FailNowf(t, "test failure", "currentSnapArea after commit = %+v, want nil", *f.m.currentSnapArea)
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
	f.send(dragKey(snapdrag.EscapeKeyCode, 1.06))
	f.expect(t, "hide")
	if f.m.currentSnapArea != nil || !f.m.nativeGesture.Cancelled {
		require.FailNowf(t, "test failure", "after escape: currentSnapArea=%v cancelled=%v", f.m.currentSnapArea, f.m.nativeGesture.Cancelled)
	}

	// Later drags and the release do nothing.
	f.send(dragDragged(520, 170, 1.08))
	f.send(dragUp(520, 170, 1.10))
	f.expect(t)

	// The next mouse-down starts a new gesture.
	f.send(dragDown(150, 110, 2.00))
	f.expect(t, "lookup 150,110 eid=0")
	if f.m.nativeGesture.Cancelled || !f.m.nativeGesture.Held {
		require.FailNowf(t, "test failure", "new gesture: cancelled=%v held=%v", f.m.nativeGesture.Cancelled, f.m.nativeGesture.Held)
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
	cfg := snapdrag.Config{SnapModifiers: 0x100000, UnsnapRestoreFromSizeChange: true, ObtainWindowOnClick: true}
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

func TestSnapDragBeginNativeDragCountsGenerations(t *testing.T) {
	f := newDragFixture(previewOnly)
	first := f.m.beginNativeDrag()
	second := f.m.beginNativeDrag()
	require.Equalf(t, first+1, second, "generations = %d then %d, want consecutive", first, second)
}
