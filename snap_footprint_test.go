package main

import (
	"github.com/amammay/gowindowmanager/internal/coop"
	"github.com/amammay/gowindowmanager/internal/snaparea"
	"github.com/amammay/gowindowmanager/internal/snapdrag"
	"testing"

	"github.com/stretchr/testify/require"
)

// fakeFootprint stands in for snapFootprintNative. It records each native call,
// so the tests can check which calls reach the overlay and in what order.
type fakeFootprint struct {
	shown  bool
	frame  Rect
	style  footprintPresentation
	calls  []string
	closes int
	// access is the accessibility the fake reports, which each show reads.
	access footprintAccessibility
	// onHide runs when the overlay is ordered out, so a test can check the order
	// against other effects.
	onHide func()
}

func (f *fakeFootprint) Show(frame Rect, style footprintPresentation) {
	f.calls = append(f.calls, "show")
	f.shown, f.frame, f.style = true, frame, style
}

func (f *fakeFootprint) Hold(uint32) bool {
	f.calls = append(f.calls, "hold")
	return f.shown
}

func (f *fakeFootprint) Accessibility() footprintAccessibility {
	return f.access
}

// footprintFloat returns a pointer to v, for the optional footprint settings.
func footprintFloat(v float64) *float64 { return &v }

func (f *fakeFootprint) Hide() {
	f.calls = append(f.calls, "hide")
	f.shown = false
	if f.onHide != nil {
		f.onHide()
	}
}

func (f *fakeFootprint) Close() {
	f.calls = append(f.calls, "close")
	f.closes++
	f.shown = false
}

// footprintEnvironment is dragEnvironment with the fake overlay, and the window
// held by a mouse-down on it.
func footprintEnvironment(t *testing.T) (*snapDragController, *actionSession, *fakeWindowState, *fakeSnapTap, *fakeFootprint) {
	t.Helper()
	c, s, st, tap := dragEnvironment(t, Rect{200, 200, 400, 300})
	fp := c.footprint.(*fakeFootprint)
	tap.events = []snapdrag.Event{dragDown(300, 250, 1)}
	c.Poll()
	// The window moves with the cursor, as it does while the drag is held.
	st.frame = Rect{260, 220, 400, 300}
	return c, s, st, tap, fp
}

func TestSnapFootprintShowsZoneTargetAtWindowAlphaAndBorder(t *testing.T) {
	c, s, _, tap, fp := footprintEnvironment(t)
	defer s.Close()
	tap.events = []snapdrag.Event{dragDragged(1, 1, 1.1)}
	c.Poll()
	if !fp.shown || fp.frame != (Rect{0, 0, 500, 400}) {
		require.FailNowf(t, "test failure", "footprint shown %v at %+v, want the top-left quarter", fp.shown, fp.frame)
	}
	// The defaults are upstream's: no blur, alpha 0.3, border 2, and black at tint 1
	// in both appearances, with the fade on.
	if fp.style.UsesBlur || fp.style.Alpha != 0.3 || fp.style.BorderWidth != 2 || fp.style.Fill[footprintLight] != (footprintRGBA{Alpha: 1}) || fp.style.Fill[footprintDark] != (footprintRGBA{Alpha: 1}) {
		require.FailNowf(t, "test failure", "style %+v, want the upstream defaults without blur", fp.style)
	}
	if !fp.style.Fades || fp.style.FadeInSeconds != 0.12 || fp.style.FadeOutSeconds != 0.09 {
		require.FailNowf(t, "test failure", "fades %v in %v out %v, want the upstream fades", fp.style.Fades, fp.style.FadeInSeconds, fp.style.FadeOutSeconds)
	}
	if fp.style.AnimationSeconds != 0 {
		require.FailNowf(t, "test failure", "default preview animation duration = %v, want 0", fp.style.AnimationSeconds)
	}
}

func TestSnapFootprintAnimationSettingsReachShow(t *testing.T) {
	c, s, _, _, fp := footprintEnvironment(t)
	defer s.Close()
	noErr(t, c.Sync(snapSettings(func(x *SettingsSnapshot) {
		x.FootprintAnimationDurationMultiplier = 1.5
		x.FootprintBlur = true
	})))
	area := snaparea.Area{Screen: 0, Directional: snaparea.DirRight, Action: "right-half"}
	current := Rect{100, 100, 300, 300}
	c.ShowPreview(area, nil, current)
	if fp.style.AnimationSeconds != 0.4 || fp.style.AnimationStart != (Rect{999, 400, 1, 1}) || !fp.style.UsesBlur || !fp.style.Fades {
		require.FailNowf(t, "test failure", "presentation = %+v, want a 0.4 s preview from the right edge with blur and fades", fp.style)
	}
	fp.access.ReduceTransparency = true
	c.ShowPreview(area, nil, current)
	if fp.style.AnimationSeconds != 0.4 || fp.style.UsesBlur || fp.style.Fades {
		require.FailNowf(t, "test failure", "Reduce Transparency must keep geometry animation while disabling blur and fades: %+v", fp.style)
	}
	fp.access.ReduceMotion = true
	c.ShowPreview(area, nil, current)
	if fp.style.AnimationSeconds != 0 || fp.style.AnimationStart != (Rect{}) {
		require.FailNowf(t, "test failure", "Reduce Motion must disable geometry animation: %+v", fp.style)
	}
}

func TestSnapFootprintSettingsReachShow(t *testing.T) {
	c, s, _, tap, fp := footprintEnvironment(t)
	defer s.Close()
	noErr(t, c.Sync(snapSettings(func(x *SettingsSnapshot) {
		x.FootprintAlpha = footprintFloat(0.6)
		x.FootprintBorderWidth = footprintFloat(5)
		x.FootprintColor = &footprintColor{Red: 0.25, Green: 0.5, Blue: 0.75, Alpha: 0.4}
	})))
	tap.events = []snapdrag.Event{dragDragged(1, 1, 1.1)}
	c.Poll()
	// The color's own alpha is replaced by the tint, so the fill is opaque.
	want := footprintRGBA{Red: 0.25, Green: 0.5, Blue: 0.75, Alpha: 1}
	if !fp.shown || fp.style.Alpha != 0.6 || fp.style.BorderWidth != 5 || fp.style.Fill[footprintLight] != want || fp.style.Fill[footprintDark] != want {
		require.FailNowf(t, "test failure", "shown %v style %+v, want alpha 0.6, border 5 and fill %+v", fp.shown, fp.style, want)
	}
}

func TestSnapFootprintUnsetColorFillsBlack(t *testing.T) {
	c, s, _, _, fp := footprintEnvironment(t)
	defer s.Close()
	noErr(t, c.Sync(snapSettings(func(x *SettingsSnapshot) { x.FootprintColor = nil })))
	c.ShowPreview(snaparea.Area{Screen: 0, Action: "left-half"}, nil, Rect{100, 100, 300, 300})
	{
		fill := fp.style.Fill[footprintLight]
		require.Equalf(t, footprintRGBA{Alpha: 1}, fill, "fill %+v, want black at tint 1 when the color is unset", fill)
	}
}

func TestSnapFootprintSettingsApplyOnNextShow(t *testing.T) {
	c, s, _, _, fp := footprintEnvironment(t)
	defer s.Close()
	c.ShowPreview(snaparea.Area{Screen: 0, Action: "left-half"}, nil, Rect{100, 100, 300, 300})
	calls := len(fp.calls)
	noErr(t, c.Sync(snapSettings(func(x *SettingsSnapshot) { x.FootprintAlpha = footprintFloat(0.9) })))
	if len(fp.calls) != calls {
		require.FailNowf(t, "test failure", "Sync made native calls %v; a settings change must wait for the next show", fp.calls[calls:])
	}
	if fp.style.Alpha != 0.3 {
		require.FailNowf(t, "test failure", "the shown overlay changed to alpha %v before the next show", fp.style.Alpha)
	}
	c.ShowPreview(snaparea.Area{Screen: 0, Action: "left-half"}, nil, Rect{100, 100, 300, 300})
	if fp.style.Alpha != 0.9 {
		require.FailNowf(t, "test failure", "next show alpha %v, want 0.9", fp.style.Alpha)
	}
}

func TestSnapFootprintZoneChangeReshowsNewTarget(t *testing.T) {
	c, s, _, tap, fp := footprintEnvironment(t)
	defer s.Close()
	tap.events = []snapdrag.Event{dragDragged(1, 1, 1.1)}
	c.Poll()
	tap.events = []snapdrag.Event{dragDragged(998, 798, 1.2)}
	c.Poll()
	if !fp.shown || fp.frame != (Rect{500, 400, 500, 400}) {
		require.FailNowf(t, "test failure", "footprint at %+v, want the bottom-right quarter after the zone change", fp.frame)
	}
	{
		got := fp.calls
		require.Falsef(t, len(got) != 2 || got[0] != "show" || got[1] != "show", "calls = %v, want the zone change to show again without hiding", got)
	}
}

func TestSnapFootprintLeavingZoneHides(t *testing.T) {
	c, s, _, tap, fp := footprintEnvironment(t)
	defer s.Close()
	tap.events = []snapdrag.Event{dragDragged(1, 1, 1.1)}
	c.Poll()
	// The centre of the display is in no zone.
	tap.events = []snapdrag.Event{dragDragged(500, 400, 1.2)}
	c.Poll()
	if fp.shown || fp.calls[len(fp.calls)-1] != "hide" {
		require.FailNowf(t, "test failure", "calls = %v shown %v, want the footprint hidden after leaving the zone", fp.calls, fp.shown)
	}
}

func TestSnapFootprintReleaseHidesBeforeCommit(t *testing.T) {
	for name, blur := range map[string]bool{"flat": false, "blurred": true} {
		t.Run(name, func(t *testing.T) {
			c, s, st, tap, fp := footprintEnvironment(t)
			defer s.Close()
			c.footprintSettings.FootprintBlur = blur
			appliedAtHide := -1
			fp.onHide = func() { appliedAtHide = len(st.applied) }
			tap.events = []snapdrag.Event{dragDragged(1, 1, 1.1)}
			c.Poll()
			tap.events = []snapdrag.Event{dragUp(1, 1, 1.5)}
			c.Poll()
			require.False(t, fp.shown, "footprint still shown after release")
			require.Equalf(t, 0, appliedAtHide, "the footprint was hidden with %d placements made, want it hidden before the commit", appliedAtHide)
			if len(st.applied) != 1 {
				require.FailNowf(t, "test failure", "applied = %d, want the commit once", len(st.applied))
			}
		})
	}
}

func TestSnapFootprintEscapeHidesAndCancels(t *testing.T) {
	c, s, st, tap, fp := footprintEnvironment(t)
	defer s.Close()
	tap.events = []snapdrag.Event{dragDragged(1, 1, 1.1)}
	c.Poll()
	tap.events = []snapdrag.Event{dragKey(53, 1.2)}
	c.Poll()
	require.False(t, fp.shown, "escape must hide the footprint")
	tap.events = []snapdrag.Event{dragUp(1, 1, 1.5)}
	c.Poll()
	if len(st.applied) != 0 {
		require.FailNowf(t, "test failure", "a cancelled gesture must not commit, applied = %+v", st.applied)
	}
}

func TestSnapFootprintHideWithNothingShownMakesNoNativeCall(t *testing.T) {
	c, s, _, _, fp := footprintEnvironment(t)
	defer s.Close()
	c.HidePreview()
	c.HidePreview()
	if len(fp.calls) != 0 {
		require.FailNowf(t, "test failure", "calls = %v, want no native call when nothing is shown", fp.calls)
	}
}

func TestSnapFootprintUnavailableTargetHides(t *testing.T) {
	c, s, _, _, fp := footprintEnvironment(t)
	defer s.Close()
	c.ShowPreview(snaparea.Area{Screen: 0, Action: "left-half"}, nil, Rect{100, 100, 300, 300})
	require.True(t, fp.shown, "a computable target must show the footprint")
	c.ShowPreview(snaparea.Area{Screen: 4, Action: "left-half"}, nil, Rect{100, 100, 300, 300})
	if fp.shown || fp.calls[len(fp.calls)-1] != "hide" {
		require.FailNowf(t, "test failure", "calls = %v, want a zone with no display to hide the footprint", fp.calls)
	}
}

func TestSnapFootprintStopClosesOverlay(t *testing.T) {
	c, s, _, _, fp := footprintEnvironment(t)
	defer s.Close()
	c.ShowPreview(snaparea.Area{Screen: 0, Action: "left-half"}, nil, Rect{100, 100, 300, 300})
	c.Stop()
	if fp.closes != 1 || fp.shown {
		require.FailNowf(t, "test failure", "closes = %d shown %v, want the overlay closed once and not shown", fp.closes, fp.shown)
	}
	c.Stop()
	if fp.closes != 2 {
		// Stop closes the overlay each time it is called; the native close is a no-op
		// once the panel is gone.
		require.FailNowf(t, "test failure", "closes = %d after a second stop, want 2", fp.closes)
	}
}

func TestSnapFootprintBlurAndAccessibilityReachShow(t *testing.T) {
	c, s, _, _, fp := footprintEnvironment(t)
	defer s.Close()
	noErr(t, c.Sync(snapSettings(func(x *SettingsSnapshot) { x.FootprintBlur = true })))
	c.ShowPreview(snaparea.Area{Screen: 0, Action: "left-half"}, nil, Rect{100, 100, 300, 300})
	if !fp.style.UsesBlur || fp.style.Alpha != 1 || fp.style.Fill[footprintLight].Alpha != 0 {
		require.FailNowf(t, "test failure", "blur style %+v, want the blurred window with a tint of the unset alpha 0", fp.style)
	}

	// Reduce transparency is read at each show, and turns the blur off.
	fp.access = footprintAccessibility{ReduceTransparency: true}
	c.ShowPreview(snaparea.Area{Screen: 0, Action: "left-half"}, nil, Rect{100, 100, 300, 300})
	if fp.style.UsesBlur || fp.style.Alpha != 0.3 || fp.style.Fades {
		require.FailNowf(t, "test failure", "reduce transparency style %+v, want the flat fill at the default alpha without fades", fp.style)
	}
}

type animatedFootprintTap struct{ fakeSnapTap }

func (*animatedFootprintTap) Refresh(w historyWindow) historyWindow { return w }

func TestBlurredSnapFootprintPlacementHandoff(t *testing.T) {
	tests := []struct {
		name   string
		finish func(*testing.T, *animRig, *snapDragController)
		shown  bool
	}{
		{"settles", func(t *testing.T, r *animRig, c *snapDragController) { r.settle(t) }, false},
		{"cancelled", func(_ *testing.T, r *animRig, c *snapDragController) { r.animator.Cancel() }, false},
		{"settings reload", func(t *testing.T, r *animRig, c *snapDragController) {
			noErr(t, c.Sync(c.footprintSettings))
			r.settle(t)
		}, false},
		{"stopped", func(t *testing.T, r *animRig, c *snapDragController) { c.Stop(); r.settle(t) }, false},
		{"key press", func(t *testing.T, r *animRig, c *snapDragController) {
			tap := c.native.(*animatedFootprintTap)
			tap.events = []snapdrag.Event{{Kind: snapdrag.KindKeyDown, KeyCode: 0}}
			c.Poll()
			require.False(t, c.footprintHeld || !r.animator.Busy(), "a key press did not dismiss the waiting preview while the animation continued")
			r.settle(t)
		}, false},
		{"new immediate action", func(t *testing.T, r *animRig, c *snapDragController) {
			frame := Rect{240, 180, 300, 260}
			other := &animTestWindow{id: 8, pid: 4242, ax: &animAXState{frame: frame}, snapshot: frame, fixedSize: true}
			noErr(t, c.session.performWindow(other, "center", nil, "", coop.SourceMenuItem))
			require.False(t, c.footprintHeld || !r.animator.Busy(), "new action did not dismiss the preview while the old animation continued")
			r.settle(t)
		}, false},
		{"replacement snap", func(t *testing.T, r *animRig, c *snapDragController) {
			area := snaparea.Area{Screen: 0, Directional: snaparea.DirRight, Action: "right-half"}
			id := uint32(7)
			c.machine.windowElement = &snapDragWindowAdapter{native: c.native, w: r.window(id), owned: true}
			c.machine.windowID = &id
			c.machine.showPreview(area, r.ax.frame)
			c.machine.commitSnap(area)
			require.False(t, !c.footprintHeld || !r.animator.Busy(), "old cleanup dismissed the replacement preview")
			r.settle(t)
		}, false},
		{"new preview", func(t *testing.T, r *animRig, c *snapDragController) {
			c.ShowPreview(snaparea.Area{Screen: 0, Directional: snaparea.DirRight, Action: "right-half"}, nil, r.ax.frame)
			r.settle(t)
		}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			initial := Rect{200, 200, 400, 300}
			r := newAnimRig(initial, true)
			s := animSession(t, r, func() *animTestWindow { return r.window(7) }, singleDisplay, true)
			defer s.Close()
			tap := &animatedFootprintTap{}
			c := newSnapDragController(tap, s, nil, nil)
			fp := &fakeFootprint{}
			c.footprint = fp
			settings := DefaultSettings()
			settings.FootprintBlur = true
			noErr(t, c.Sync(settings))
			defer c.Stop()
			id := uint32(7)
			area := snaparea.Area{Screen: 0, Directional: snaparea.DirLeft, Action: "left-half"}
			c.machine.windowElement = &snapDragWindowAdapter{native: tap, w: r.window(id), owned: true}
			c.machine.windowID = &id
			c.machine.showPreview(area, initial)
			c.machine.commitSnap(area)
			if !fp.shown || !c.footprintHeld || !r.animator.Busy() {
				require.FailNowf(t, "test failure", "released preview shown=%t held=%t animating=%t", fp.shown, c.footprintHeld, r.animator.Busy())
			}
			if len(fp.calls) != 2 || fp.calls[0] != "show" || fp.calls[1] != "hold" {
				require.FailNowf(t, "test failure", "premature preview hide: %v", fp.calls)
			}
			tt.finish(t, r, c)
			if fp.shown != tt.shown || c.footprintHeld {
				require.FailNowf(t, "test failure", "after placement, shown=%t held=%t, want shown=%t and no hold", fp.shown, c.footprintHeld, tt.shown)
			}
		})
	}
}
