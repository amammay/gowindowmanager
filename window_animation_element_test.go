package main

import (
	"reflect"
	"strings"
	"testing"
)

// animElement builds an element over a fake window and a clock.
func animElement(frame Rect) (*winAnimAXWindow, *animAXState, *animFakeRaw) {
	st := &animAXState{frame: frame}
	raw := &animFakeRaw{st: st}
	clock := &animClock{}
	e := newWinAnimAXWindow(raw, winAnimElementOptions{pid: 4242, hasPID: true, bundle: "com.example.app", hasBundle: true,
		windowID: 7, clock: clock.read, displayRate: 1.0 / 60})
	return e, st, raw
}

func TestElementConstrainedFinalFrameWritesSizeThenPosition(t *testing.T) {
	e, st, _ := animElement(Rect{100, 100, 200, 200})
	placement := winAnimPlacement{screenFrame: Rect{0, 0, 1000, 800}}
	target := Rect{300, 150, 400, 300}
	got, ok := e.setConstrainedAnimationFrame(target, placement, Rect{100, 100, 200, 200}, 1, nil, 0)
	if !ok {
		t.Fatal("final constrained write reported failure")
	}
	if !animSameRect(got, target) || !animSameRect(st.frame, target) {
		t.Fatalf("achieved %+v, window %+v; want %+v", got, st.frame, target)
	}
	if st.sizeWrites != 1 || st.positionWrites != 1 {
		t.Fatalf("writes size=%d position=%d; want one each", st.sizeWrites, st.positionWrites)
	}
}

func TestElementConstrainedWriteFailsWhenSizeIsRefused(t *testing.T) {
	e, st, _ := animElement(Rect{100, 100, 200, 200})
	st.rejectSize = true
	placement := winAnimPlacement{screenFrame: Rect{0, 0, 1000, 800}}
	if _, ok := e.setConstrainedAnimationFrame(Rect{300, 150, 400, 300}, placement, Rect{100, 100, 200, 200}, 1, nil, 0); ok {
		t.Fatal("a refused size reported success")
	}
}

func TestElementRebindReleasesTheOldHandle(t *testing.T) {
	e, _, oldRaw := animElement(Rect{0, 0, 10, 10})
	newState := &animAXState{frame: Rect{0, 0, 10, 10}}
	newRaw := &animFakeRaw{st: newState}
	e.rebind(newRaw)
	if !oldRaw.released || newRaw.released {
		t.Fatalf("rebind: old released=%v new released=%v", oldRaw.released, newRaw.released)
	}
	e.release()
	if !newRaw.released || e.raw != nil {
		t.Fatal("release did not drop the live handle")
	}
}

func TestElementFrameIsNullWhenTheWindowCannotBeRead(t *testing.T) {
	e, _, raw := animElement(Rect{0, 0, 10, 10})
	raw.released = true
	if f := e.frame(); winAnimValid(f) {
		t.Fatalf("frame of a released window = %+v, want the null frame", f)
	}
}

func TestElementSizeReadIsAllowedWithoutABudgetDeadline(t *testing.T) {
	e, _, _ := animElement(Rect{0, 0, 10, 10})
	if !e.animationAllowsSizeRead(true) {
		t.Fatal("a size read with no deadline was refused")
	}
}

func TestElementSizeReadIsRefusedPastItsDeadline(t *testing.T) {
	e, _, _ := animElement(Rect{0, 0, 10, 10})
	past := -1.0
	e.budget.deadline = &past
	e.budget.sizeReadCost = 0.5
	if e.animationAllowsSizeRead(true) {
		t.Fatal("a 0.5 s size read fit before a deadline already passed")
	}
}

func TestElementWritesCountAndReleaseCleansReads(t *testing.T) {
	e, st, _ := animElement(Rect{0, 0, 10, 10})
	reads := &winAnimReadCache{}
	e.st.reads = reads
	if e.writeAnimationSize(winAnimSize{Width: 20, Height: 20}) != winAnimAXSuccess {
		t.Fatal("size write failed")
	}
	if reads.size != nil || reads.position != nil {
		t.Fatal("a size write left its readbacks cached")
	}
	if e.writeCount != 1 || st.sizeWrites != 1 {
		t.Fatalf("writeCount=%d sizeWrites=%d", e.writeCount, st.sizeWrites)
	}
}

func TestSettingsDefaultsForWindowAnimation(t *testing.T) {
	s := DefaultSettings()
	if s.ExperimentalWindowAnimations {
		t.Fatal("experimentalWindowAnimations defaults on")
	}
	if s.FootprintAnimationDurationMultiplier != 0 {
		t.Fatalf("footprintAnimationDurationMultiplier = %v, want 0", s.FootprintAnimationDurationMultiplier)
	}
	if want := []string{"com.colliderli.iina"}; !reflect.DeepEqual(s.DirectAnimationNativeResizeApps, want) {
		t.Fatalf("directAnimationNativeResizeApps = %v, want %v", s.DirectAnimationNativeResizeApps, want)
	}
}

func TestSettingsWindowAnimationRoundTrip(t *testing.T) {
	s := DefaultSettings()
	s.ExperimentalWindowAnimations = true
	s.FootprintAnimationDurationMultiplier = 1.5
	s.DirectAnimationNativeResizeApps = []string{"com.example.resizer", "com.example.other"}
	data, err := EncodeSettings(s)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeSettings(strings.NewReader(string(data)))
	if err != nil {
		t.Fatalf("decode: %v\n%s", err, data)
	}
	if !got.ExperimentalWindowAnimations || got.FootprintAnimationDurationMultiplier != 1.5 ||
		!reflect.DeepEqual(got.DirectAnimationNativeResizeApps, s.DirectAnimationNativeResizeApps) {
		t.Fatalf("round trip lost a window animation setting: %+v", got)
	}
}

func TestSettingsWindowAnimationValidation(t *testing.T) {
	cases := map[string]string{
		`{"version":1,"footprintAnimationDurationMultiplier":-1}`:            "footprintAnimationDurationMultiplier must not be negative",
		`{"version":1,"directAnimationNativeResizeApps":[" com.example.x"]}`: "directAnimationNativeResizeApps entries",
		`{"version":1,"directAnimationNativeResizeApps":["a.b","a.b"]}`:      "duplicate bundle identifier",
		`{"version":1,"experimentalWindowAnimations":"yes"}`:                 "invalid experimentalWindowAnimations",
	}
	for doc, want := range cases {
		_, err := DecodeSettings(strings.NewReader(doc))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %v, want it to mention %q", doc, err, want)
		}
	}
}

func TestSnapMouseDownForwardsToTheAnimator(t *testing.T) {
	tap := &fakeSnapTap{}
	backend := singleScreenBackend()
	c, _ := newSnapTestController(t, tap, backend, func() (string, bool) { return "", false })
	if err := c.Sync(DefaultSettings()); err != nil {
		t.Fatal(err)
	}
	downs := 0
	c.onMouseDown = func(float64) { downs++ }
	tap.events = []snapDragEvent{{Kind: snapDragDown, Location: snapPoint{X: 5, Y: 5}, HasLocation: true}}
	c.Poll()
	if downs != 1 {
		t.Fatalf("mouse-down forwarded %d times, want 1", downs)
	}
	tap.events = []snapDragEvent{{Kind: snapDragDragged, Location: snapPoint{X: 6, Y: 6}, HasLocation: true}}
	c.Poll()
	if downs != 1 {
		t.Fatalf("a drag was forwarded as a mouse-down: %d", downs)
	}
}
