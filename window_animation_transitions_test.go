package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// requireWinAnimActivity checks the invariant at request/tick boundaries, rather
// than during a handoff's temporary unbound or payload-free state.
func requireWinAnimActivity(t *testing.T, c *winAnimDirect, window winAnimElement, phase string) {
	t.Helper()
	var phases []string
	for name, active := range map[string]bool{
		"keyboard":   c.activity.keyboard != nil,
		"frame":      c.activity.animation != nil,
		"release":    c.activity.pendingRelease != nil,
		"settlement": c.activity.pendingSettlement != nil,
	} {
		if active {
			phases = append(phases, name)
		}
	}
	if phase == "idle" {
		require.Empty(t, phases)
		require.Nil(t, c.activity.window)
		return
	}
	require.Equal(t, []string{phase}, phases, "exactly one phase must own the window")
	require.Same(t, window, c.activity.window)
}

func TestWinAnimCancelAcrossActivityPhases(t *testing.T) {
	for _, tc := range []struct {
		name            string
		profile         winAnimProfile
		release, settle bool
		phase           string
	}{
		{"frame motion", winAnimProfileStandard, false, false, "frame"},
		{"keyboard motion", winAnimProfileKeyboard, false, false, "keyboard"},
		{"release wait", winAnimProfileStandard, true, false, "release"},
		{"frame settlement", winAnimProfileStandard, false, true, "settlement"},
		{"keyboard settlement", winAnimProfileKeyboard, false, true, "settlement"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := 0.0
			driver := &winAnimTestDriver{rate: 60}
			c := newWinAnimTestDirect(&now, func(o *winAnimDirectOptions) {
				o.AutomaticallyAdvances, o.Driver = true, driver
			})
			w := newWinAnimFakeWindow(Rect{100, 100, 400, 300})
			w.serverHidden = tc.release
			placement := winAnimTestPlacement()
			completed := 0
			c.animate(w, winAnimAnimateRequest{
				To: Rect{500, 200, 600, 400}, Placement: &placement,
				Profile: tc.profile, ReleasedSnap: tc.release,
				Completion: func(Rect) { completed++ },
			})
			if tc.settle {
				winAnimTestRun(t, c, &now, 5, func() bool { return c.activity.pendingSettlement != nil })
			}
			requireWinAnimActivity(t, c, w, tc.phase)
			stops, sizes, positions := driver.stops, len(w.sizes), len(w.positions)

			c.cancel()
			requireWinAnimActivity(t, c, nil, "idle")
			assert.Equal(t, stops+1, driver.stops)
			wantAdjustments := 1
			if tc.release {
				wantAdjustments = 0
			}
			assert.Equal(t, wantAdjustments, w.adjustments)
			assert.Equal(t, wantAdjustments, w.restores, "every started adjustment is restored once")
			assert.Zero(t, completed, "cancellation never invokes completion")
			restores := w.restores
			c.cancel()
			now += 1.0 / 60
			c.advance(now, nil)
			assert.Equal(t, restores, w.restores)
			assert.Equal(t, stops+1, driver.stops)
			assert.Len(t, w.sizes, sizes)
			assert.Len(t, w.positions, positions)
		})
	}
}

func TestWinAnimKeyboardSettlementRetargetKeepsAdjustmentAndDriver(t *testing.T) {
	for _, sameTarget := range []bool{true, false} {
		name := "new target"
		if sameTarget {
			name = "same target"
		}
		t.Run(name, func(t *testing.T) {
			now := 0.0
			driver := &winAnimTestDriver{rate: 60}
			c := newWinAnimTestDirect(&now, func(o *winAnimDirectOptions) {
				o.AutomaticallyAdvances, o.Driver = true, driver
			})
			w := newWinAnimFakeWindow(Rect{100, 100, 400, 300})
			placement := winAnimTestPlacement()
			first := Rect{500, 200, 600, 400}
			var oldDone, newDone []Rect
			c.animate(w, winAnimAnimateRequest{To: first, Placement: &placement, Profile: winAnimProfileKeyboard,
				Completion: func(frame Rect) { oldDone = append(oldDone, frame) }})
			winAnimTestRun(t, c, &now, 5, func() bool { return c.activity.pendingSettlement != nil })
			requireWinAnimActivity(t, c, w, "settlement")
			pending := c.activity.pendingSettlement
			starts, stops := len(driver.starts), driver.stops
			target := first
			if !sameTarget {
				target = Rect{300, 150, 500, 350}
			}

			c.animate(w, winAnimAnimateRequest{To: target, Placement: &placement, Profile: winAnimProfileKeyboard,
				Completion: func(frame Rect) { newDone = append(newDone, frame) }})
			if sameTarget {
				requireWinAnimActivity(t, c, w, "settlement")
				assert.Same(t, pending, c.activity.pendingSettlement)
			} else {
				requireWinAnimActivity(t, c, w, "keyboard")
			}
			assert.Equal(t, starts, len(driver.starts))
			assert.Equal(t, stops, driver.stops)
			assert.Equal(t, 1, w.adjustments)
			assert.Zero(t, w.restores)

			winAnimTestRun(t, c, &now, 5, func() bool { return len(newDone) > 0 })
			requireWinAnimActivity(t, c, nil, "idle")
			assert.Empty(t, oldDone)
			assert.Equal(t, []Rect{target}, newDone)
			assert.Equal(t, 1, w.restores)
		})
	}
}

func TestWinAnimFinishingPreviousWindowKeepsReentrantRequest(t *testing.T) {
	now := 0.0
	c := newWinAnimTestDirect(&now, nil)
	first := newWinAnimFakeWindow(Rect{100, 100, 400, 300})
	second := newWinAnimFakeWindow(Rect{200, 100, 400, 300})
	newest := newWinAnimFakeWindow(Rect{300, 100, 400, 300})
	target := Rect{500, 200, 600, 400}
	var firstDone, secondDone, newestDone []Rect
	c.animate(first, winAnimAnimateRequest{To: target, Completion: func(frame Rect) {
		firstDone = append(firstDone, frame)
		c.animate(newest, winAnimAnimateRequest{To: target, Completion: func(frame Rect) {
			newestDone = append(newestDone, frame)
		}})
	}})

	c.animate(second, winAnimAnimateRequest{To: target, Completion: func(frame Rect) {
		secondDone = append(secondDone, frame)
	}})

	requireWinAnimActivity(t, c, newest, "frame")
	assert.Equal(t, []Rect{target}, firstDone)
	assert.Zero(t, second.adjustments, "the superseded request must never start")
	winAnimTestRun(t, c, &now, 5, func() bool { return len(newestDone) > 0 })
	requireWinAnimActivity(t, c, nil, "idle")
	assert.Empty(t, secondDone)
	assert.Equal(t, []Rect{target}, newestDone)
}

func TestWinAnimSettlementCompletionCanStartNewRequest(t *testing.T) {
	for _, profile := range []winAnimProfile{winAnimProfileStandard, winAnimProfileKeyboard} {
		name := "frame"
		if profile == winAnimProfileKeyboard {
			name = "keyboard"
		}
		t.Run(name, func(t *testing.T) {
			now := 0.0
			c := newWinAnimTestDirect(&now, nil)
			w := newWinAnimFakeWindow(Rect{100, 100, 400, 300})
			next := newWinAnimFakeWindow(Rect{200, 100, 400, 300})
			placement := winAnimTestPlacement()
			target := Rect{500, 200, 600, 400}
			var firstDone, nextDone []Rect
			c.animate(w, winAnimAnimateRequest{To: target, Placement: &placement, Profile: profile,
				Completion: func(frame Rect) {
					requireWinAnimActivity(t, c, nil, "idle")
					assert.Equal(t, 1, w.restores, "cleanup precedes completion")
					firstDone = append(firstDone, frame)
					c.animate(next, winAnimAnimateRequest{To: target, Completion: func(frame Rect) {
						nextDone = append(nextDone, frame)
					}})
				}})

			winAnimTestRun(t, c, &now, 5, func() bool { return len(firstDone) > 0 })
			requireWinAnimActivity(t, c, next, "frame")
			winAnimTestRun(t, c, &now, 5, func() bool { return len(nextDone) > 0 })
			requireWinAnimActivity(t, c, nil, "idle")
			assert.Equal(t, []Rect{target}, firstDone)
			assert.Equal(t, []Rect{target}, nextDone)
			assert.Equal(t, 1, next.restores)
		})
	}
}

func TestWinAnimFrameSettlementDoesNotReuseKeyboardAdjustment(t *testing.T) {
	now := 0.0
	c := newWinAnimTestDirect(&now, nil)
	w := newWinAnimFakeWindow(Rect{100, 100, 400, 300})
	placement := winAnimTestPlacement()
	target := Rect{100, 100, 600, 400}
	var oldDone, newDone []Rect
	// Resize-only requests use frame motion even with the keyboard profile. Their
	// settlements must not inherit keyboard motion's adjustment reuse policy.
	c.animate(w, winAnimAnimateRequest{To: target, Placement: &placement,
		Profile: winAnimProfileKeyboard, ResizeOnly: true,
		Completion: func(frame Rect) { oldDone = append(oldDone, frame) }})
	requireWinAnimActivity(t, c, w, "frame")
	winAnimTestRun(t, c, &now, 5, func() bool { return c.activity.pendingSettlement != nil })

	c.animate(w, winAnimAnimateRequest{To: target, Placement: &placement, Profile: winAnimProfileKeyboard,
		Completion: func(frame Rect) { newDone = append(newDone, frame) }})

	requireWinAnimActivity(t, c, w, "keyboard")
	assert.Equal(t, 2, w.adjustments)
	assert.Equal(t, 1, w.restores)
	winAnimTestRun(t, c, &now, 5, func() bool { return len(newDone) > 0 })
	requireWinAnimActivity(t, c, nil, "idle")
	assert.Empty(t, oldDone)
	assert.Equal(t, []Rect{target}, newDone)
	assert.Equal(t, 2, w.restores)
}
