package winanim

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

// requireWinAnimActivity checks the invariant at request/tick boundaries, rather
// than during a handoff's temporary unbound or payload-free state.
func requireWinAnimActivity(t *testing.T, c *Direct, window Element, phase string) {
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
		profile         Profile
		release, settle bool
		phase           string
	}{
		{"frame motion", ProfileStandard, false, false, "frame"},
		{"keyboard motion", ProfileKeyboard, false, false, "keyboard"},
		{"release wait", ProfileStandard, true, false, "release"},
		{"frame settlement", ProfileStandard, false, true, "settlement"},
		{"keyboard settlement", ProfileKeyboard, false, true, "settlement"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := 0.0
			driver := &testDriver{rate: 60}
			c := newTestDirect(&now, func(o *DirectOptions) {
				o.AutomaticallyAdvances, o.Driver = true, driver
			})
			w := newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300})
			w.serverHidden = tc.release
			placement := testPlacement()
			completed := 0
			c.animate(w, AnimateRequest{
				To: geometry.Rect{X: 500, Y: 200, Width: 600, Height: 400}, Placement: &placement,
				Profile: tc.profile, ReleasedSnap: tc.release,
				Completion: func(geometry.Rect) { completed++ },
			})
			if tc.settle {
				testRun(t, c, &now, 5, func() bool { return c.activity.pendingSettlement != nil })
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
			driver := &testDriver{rate: 60}
			c := newTestDirect(&now, func(o *DirectOptions) {
				o.AutomaticallyAdvances, o.Driver = true, driver
			})
			w := newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300})
			placement := testPlacement()
			first := geometry.Rect{X: 500, Y: 200, Width: 600, Height: 400}
			var oldDone, newDone []geometry.Rect
			c.animate(w, AnimateRequest{To: first, Placement: &placement, Profile: ProfileKeyboard,
				Completion: func(frame geometry.Rect) { oldDone = append(oldDone, frame) }})
			testRun(t, c, &now, 5, func() bool { return c.activity.pendingSettlement != nil })
			requireWinAnimActivity(t, c, w, "settlement")
			pending := c.activity.pendingSettlement
			starts, stops := len(driver.starts), driver.stops
			target := first
			if !sameTarget {
				target = geometry.Rect{X: 300, Y: 150, Width: 500, Height: 350}
			}

			c.animate(w, AnimateRequest{To: target, Placement: &placement, Profile: ProfileKeyboard,
				Completion: func(frame geometry.Rect) { newDone = append(newDone, frame) }})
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

			testRun(t, c, &now, 5, func() bool { return len(newDone) > 0 })
			requireWinAnimActivity(t, c, nil, "idle")
			assert.Empty(t, oldDone)
			assert.Equal(t, []geometry.Rect{target}, newDone)
			assert.Equal(t, 1, w.restores)
		})
	}
}

func TestWinAnimFinishingPreviousWindowKeepsReentrantRequest(t *testing.T) {
	now := 0.0
	c := newTestDirect(&now, nil)
	first := newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300})
	second := newFakeWindow(geometry.Rect{X: 200, Y: 100, Width: 400, Height: 300})
	newest := newFakeWindow(geometry.Rect{X: 300, Y: 100, Width: 400, Height: 300})
	target := geometry.Rect{X: 500, Y: 200, Width: 600, Height: 400}
	var firstDone, secondDone, newestDone []geometry.Rect
	c.animate(first, AnimateRequest{To: target, Completion: func(frame geometry.Rect) {
		firstDone = append(firstDone, frame)
		c.animate(newest, AnimateRequest{To: target, Completion: func(frame geometry.Rect) {
			newestDone = append(newestDone, frame)
		}})
	}})

	c.animate(second, AnimateRequest{To: target, Completion: func(frame geometry.Rect) {
		secondDone = append(secondDone, frame)
	}})

	requireWinAnimActivity(t, c, newest, "frame")
	assert.Equal(t, []geometry.Rect{target}, firstDone)
	assert.Zero(t, second.adjustments, "the superseded request must never start")
	testRun(t, c, &now, 5, func() bool { return len(newestDone) > 0 })
	requireWinAnimActivity(t, c, nil, "idle")
	assert.Empty(t, secondDone)
	assert.Equal(t, []geometry.Rect{target}, newestDone)
}

func TestWinAnimSettlementCompletionCanStartNewRequest(t *testing.T) {
	for _, profile := range []Profile{ProfileStandard, ProfileKeyboard} {
		name := "frame"
		if profile == ProfileKeyboard {
			name = "keyboard"
		}
		t.Run(name, func(t *testing.T) {
			now := 0.0
			c := newTestDirect(&now, nil)
			w := newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300})
			next := newFakeWindow(geometry.Rect{X: 200, Y: 100, Width: 400, Height: 300})
			placement := testPlacement()
			target := geometry.Rect{X: 500, Y: 200, Width: 600, Height: 400}
			var firstDone, nextDone []geometry.Rect
			c.animate(w, AnimateRequest{To: target, Placement: &placement, Profile: profile,
				Completion: func(frame geometry.Rect) {
					requireWinAnimActivity(t, c, nil, "idle")
					assert.Equal(t, 1, w.restores, "cleanup precedes completion")
					firstDone = append(firstDone, frame)
					c.animate(next, AnimateRequest{To: target, Completion: func(frame geometry.Rect) {
						nextDone = append(nextDone, frame)
					}})
				}})

			testRun(t, c, &now, 5, func() bool { return len(firstDone) > 0 })
			requireWinAnimActivity(t, c, next, "frame")
			testRun(t, c, &now, 5, func() bool { return len(nextDone) > 0 })
			requireWinAnimActivity(t, c, nil, "idle")
			assert.Equal(t, []geometry.Rect{target}, firstDone)
			assert.Equal(t, []geometry.Rect{target}, nextDone)
			assert.Equal(t, 1, next.restores)
		})
	}
}

func TestWinAnimFrameSettlementDoesNotReuseKeyboardAdjustment(t *testing.T) {
	now := 0.0
	c := newTestDirect(&now, nil)
	w := newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300})
	placement := testPlacement()
	target := geometry.Rect{X: 100, Y: 100, Width: 600, Height: 400}
	var oldDone, newDone []geometry.Rect
	// Resize-only requests use frame motion even with the keyboard profile. Their
	// settlements must not inherit keyboard motion's adjustment reuse policy.
	c.animate(w, AnimateRequest{To: target, Placement: &placement,
		Profile: ProfileKeyboard, ResizeOnly: true,
		Completion: func(frame geometry.Rect) { oldDone = append(oldDone, frame) }})
	requireWinAnimActivity(t, c, w, "frame")
	testRun(t, c, &now, 5, func() bool { return c.activity.pendingSettlement != nil })

	c.animate(w, AnimateRequest{To: target, Placement: &placement, Profile: ProfileKeyboard,
		Completion: func(frame geometry.Rect) { newDone = append(newDone, frame) }})

	requireWinAnimActivity(t, c, w, "keyboard")
	assert.Equal(t, 2, w.adjustments)
	assert.Equal(t, 1, w.restores)
	testRun(t, c, &now, 5, func() bool { return len(newDone) > 0 })
	requireWinAnimActivity(t, c, nil, "idle")
	assert.Empty(t, oldDone)
	assert.Equal(t, []geometry.Rect{target}, newDone)
	assert.Equal(t, 2, w.restores)
}
