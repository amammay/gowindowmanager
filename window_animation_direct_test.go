package main

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// winAnimFakeWindow is a scripted window for the direct core. Its AX frame is what
// frame() reports, and its WindowServer frame follows every accepted write unless
// serverHidden is set. maxSize clamps the size, as an application that refuses a larger
// one does. gone makes every read and write fail, as a closed window does. The
// constrained write is simplified: it places the frame by the placement, clamped to
// maxSize, and writes the position and then the size.
type winAnimFakeWindow struct {
	winAnimWindowState
	id           uint32
	processID    int32
	bundle       string
	ax           Rect
	serverHidden bool
	maxSize      *winAnimSize
	gone         bool
	fullScreen   bool
	positions    []winAnimPoint
	sizes        []winAnimSize
	adjustments  int
	restores     int
}

func newWinAnimFakeWindow(frame Rect) *winAnimFakeWindow {
	return &winAnimFakeWindow{
		winAnimWindowState: newWinAnimWindowState(),
		id:                 42,
		processID:          100,
		bundle:             "com.example.app",
		ax:                 frame,
	}
}

func (w *winAnimFakeWindow) windowID() uint32                 { return w.id }
func (w *winAnimFakeWindow) pid() (int32, bool)               { return w.processID, true }
func (w *winAnimFakeWindow) bundleIdentifier() (string, bool) { return w.bundle, true }
func (w *winAnimFakeWindow) isFullScreen() bool               { return w.fullScreen }
func (w *winAnimFakeWindow) minimumSize() (winAnimSize, bool) { return winAnimSize{}, false }
func (w *winAnimFakeWindow) state() *winAnimWindowState       { return &w.winAnimWindowState }

func (w *winAnimFakeWindow) animationAllowsSizeRead(bool) bool { return true }

func (w *winAnimFakeWindow) frame() Rect {
	if w.gone {
		return winAnimNullFrame
	}
	return w.ax
}

func (w *winAnimFakeWindow) size() (winAnimSize, bool) {
	if w.gone {
		return winAnimSize{}, false
	}
	return winAnimSizeOf(w.ax), true
}

// serverFrame is the WindowServer frame the injected reader reports.
func (w *winAnimFakeWindow) serverFrame() (Rect, bool) {
	if w.gone || w.serverHidden {
		return Rect{}, false
	}
	return w.ax, true
}

func (w *winAnimFakeWindow) clampSize(size winAnimSize) winAnimSize {
	if w.maxSize != nil {
		size.Width = math.Min(size.Width, w.maxSize.Width)
		size.Height = math.Min(size.Height, w.maxSize.Height)
	}
	return size
}

func (w *winAnimFakeWindow) writeAnimationPosition(position winAnimPoint) winAnimAXResult {
	if w.gone {
		return winAnimAXFailure
	}
	if w.reads != nil {
		w.reads.invalidate()
	}
	w.ax.X, w.ax.Y = position.X, position.Y
	w.positions = append(w.positions, position)
	return winAnimAXSuccess
}

func (w *winAnimFakeWindow) writeAnimationSize(size winAnimSize) winAnimAXResult {
	if w.gone {
		return winAnimAXFailure
	}
	if w.reads != nil {
		w.reads.invalidate()
	}
	size = w.clampSize(size)
	w.ax.Width, w.ax.Height = size.Width, size.Height
	w.sizes = append(w.sizes, size)
	return winAnimAXSuccess
}

func (w *winAnimFakeWindow) setFrame(frame Rect, adjustSizeFirst, adjustPosition bool) {
	if adjustSizeFirst && w.writeAnimationSize(winAnimSizeOf(frame)) != winAnimAXSuccess {
		return
	}
	if adjustPosition && w.writeAnimationPosition(winAnimPoint{X: frame.X, Y: frame.Y}) != winAnimAXSuccess {
		return
	}
	w.writeAnimationSize(winAnimSizeOf(frame))
}

func (w *winAnimFakeWindow) setAnimationFrame(frame Rect, resizeOnly bool) bool {
	if w.writeAnimationSize(winAnimSizeOf(frame)) != winAnimAXSuccess {
		return false
	}
	if !resizeOnly && w.writeAnimationPosition(winAnimPoint{X: frame.X, Y: frame.Y}) != winAnimAXSuccess {
		return false
	}
	return true
}

func (w *winAnimFakeWindow) setConstrainedAnimationFrame(frame Rect, placement winAnimPlacement, origin Rect,
	progress float64, previous *Rect, maximumCorrection float64) (Rect, bool) {
	if w.gone {
		return Rect{}, false
	}
	size := w.clampSize(winAnimSizeOf(frame))
	resolved := placement.frame(frame, size, origin, progress)
	if resolved.X != w.ax.X || resolved.Y != w.ax.Y {
		if w.writeAnimationPosition(winAnimPoint{X: resolved.X, Y: resolved.Y}) != winAnimAXSuccess {
			return Rect{}, false
		}
	}
	if winAnimSizeOf(w.ax) != size {
		if w.writeAnimationSize(size) != winAnimAXSuccess {
			return Rect{}, false
		}
	}
	return w.ax, true
}

func (w *winAnimFakeWindow) beginAnimatedAdjustment() func() {
	w.adjustments++
	return func() { w.restores++ }
}

// winAnimTestDriver records the driving hooks the core calls.
type winAnimTestDriver struct {
	rate   int
	starts []Rect
	stops  int
}

func (d *winAnimTestDriver) start(destination Rect) int {
	d.starts = append(d.starts, destination)
	return d.rate
}

func (d *winAnimTestDriver) stop() { d.stops++ }

// newWinAnimTestDirect returns a core that reads its clock from *now and reads the
// WindowServer frame of the fake windows. mutate may adjust the options.
func newWinAnimTestDirect(now *float64, mutate func(*winAnimDirectOptions)) *winAnimDirect {
	opts := winAnimDirectOptions{
		Clock: func() float64 { return *now },
		ReadServerFrame: func(element winAnimElement) (Rect, bool) {
			return element.(*winAnimFakeWindow).serverFrame()
		},
	}
	if mutate != nil {
		mutate(&opts)
	}
	return newWinAnimDirect(opts)
}

// winAnimTestPlacement places the window without shared edges or screen constraints.
func winAnimTestPlacement() winAnimPlacement {
	return winAnimPlacement{screenFrame: Rect{X: 0, Y: 0, Width: 1920, Height: 1080}}
}

// winAnimTestRun advances c at 60 Hz, from *now, until done reports true. It fails the
// test when the time limit passes first.
func winAnimTestRun(t *testing.T, c *winAnimDirect, now *float64, limit float64, done func() bool) {
	t.Helper()
	for !done() {
		require.Falsef(t, *now >= limit, "not done by t=%.3f", limit)
		*now += 1.0 / 60
		c.advance(*now, nil)
	}
}

// winAnimTestRunCurve is winAnimTestRun for a frame animation from origin to destination
// that started at start. Each position written while the animation runs must lie on
// the curve within one point. It returns the number of positions checked.
func winAnimTestRunCurve(t *testing.T, c *winAnimDirect, w *winAnimFakeWindow, now *float64, start float64,
	origin, destination Rect, limit float64, done func() bool) int {
	t.Helper()
	checked := 0
	for !done() {
		require.Falsef(t, *now >= limit, "not done by t=%.3f", limit)
		running := c.activity.animation != nil
		before := len(w.positions)
		*now += 1.0 / 60
		c.advance(*now, nil)
		if !running || c.activity.animation == nil {
			continue
		}
		eased := winAnimCurveValue((*now - start) / winAnimCurveDuration)
		wantX := origin.X + (destination.X-origin.X)*eased
		wantY := origin.Y + (destination.Y-origin.Y)*eased
		for _, p := range w.positions[before:] {
			if math.Abs(p.X-wantX) > 1 || math.Abs(p.Y-wantY) > 1 {
				require.FailNowf(t, "test failure", "t=%.4f wrote (%v, %v), want about (%.2f, %.2f) on the curve", *now, p.X, p.Y, wantX, wantY)
			}
			checked++
		}
	}
	return checked
}

// TestWinAnimDirectMoveFollowsCurveAndSettles checks a placed move: the frames follow
// the curve, the final frame lands exactly on the destination, and the settlement then
// completes with that frame.
func TestWinAnimDirectMoveFollowsCurveAndSettles(t *testing.T) {
	now := 0.0
	c := newWinAnimTestDirect(&now, nil)
	w := newWinAnimFakeWindow(Rect{X: 100, Y: 100, Width: 400, Height: 300})
	origin := w.ax
	destination := Rect{X: 500, Y: 200, Width: 600, Height: 400}
	placement := winAnimTestPlacement()
	var got []Rect
	c.animate(w, winAnimAnimateRequest{To: destination, Placement: &placement,
		Completion: func(r Rect) { got = append(got, r) }})
	{
		d, ok := c.destination(w)
		require.Falsef(t, !ok || d != destination, "destination = %+v, %v; want %+v", d, ok, destination)
	}
	checked := winAnimTestRunCurve(t, c, w, &now, 0, origin, destination, 5, func() bool { return len(got) > 0 })
	assert.Falsef(t, checked < 10, "checked %d curve positions, want the animation to write many frames", checked)
	require.Lenf(t, got, 1, "completions = %d, want 1", len(got))
	if got[0] != destination {
		assert.Failf(t, "test failure", "completion = %+v, want %+v", got[0], destination)
	}
	if w.ax != destination {
		assert.Failf(t, "test failure", "window frame = %+v, want %+v", w.ax, destination)
	}
	{
		_, ok := c.destination(w)
		assert.Falsef(t, ok || c.activity.window != nil, "the core still holds the window after completion")
	}
	if w.adjustments != 1 || w.restores != 1 {
		assert.Failf(t, "test failure", "adjustments = %d, restores = %d; want one each", w.adjustments, w.restores)
	}
}

// TestWinAnimDirectConstrainedWindowCompletesAtAchievedFrame checks that a window that
// refuses the requested size completes at the frame it achieved.
func TestWinAnimDirectConstrainedWindowCompletesAtAchievedFrame(t *testing.T) {
	now := 0.0
	c := newWinAnimTestDirect(&now, nil)
	w := newWinAnimFakeWindow(Rect{X: 100, Y: 100, Width: 400, Height: 300})
	w.maxSize = &winAnimSize{Width: 300, Height: 200}
	destination := Rect{X: 500, Y: 200, Width: 600, Height: 400}
	placement := winAnimTestPlacement()
	var got []Rect
	c.animate(w, winAnimAnimateRequest{To: destination, Placement: &placement,
		Completion: func(r Rect) { got = append(got, r) }})
	winAnimTestRun(t, c, &now, 5, func() bool { return len(got) > 0 })
	want := Rect{X: 500, Y: 200, Width: 300, Height: 200}
	require.Lenf(t, got, 1, "completions = %d, want 1", len(got))
	if got[0] != want {
		assert.Failf(t, "test failure", "completion = %+v, want the achieved frame %+v", got[0], want)
	}
	if w.ax != want {
		assert.Failf(t, "test failure", "window frame = %+v, want %+v", w.ax, want)
	}
	if w.restores != 1 {
		assert.Failf(t, "test failure", "restores = %d, want 1", w.restores)
	}
}

// TestWinAnimDirectCancelStopsWritesWithoutStaleWrite checks that cancel stops the motion
// at once: no completion, no later write, and the Enhanced UI restore runs once.
func TestWinAnimDirectCancelStopsWritesWithoutStaleWrite(t *testing.T) {
	now := 0.0
	c := newWinAnimTestDirect(&now, nil)
	w := newWinAnimFakeWindow(Rect{X: 100, Y: 100, Width: 400, Height: 300})
	destination := Rect{X: 500, Y: 200, Width: 600, Height: 400}
	placement := winAnimTestPlacement()
	var got []Rect
	c.animate(w, winAnimAnimateRequest{To: destination, Placement: &placement,
		Completion: func(r Rect) { got = append(got, r) }})
	for range 5 {
		now += 1.0 / 60
		c.advance(now, nil)
	}
	c.cancelFor(newWinAnimFakeWindow(Rect{X: 0, Y: 0, Width: 100, Height: 100}))
	require.NotNilf(t, c.activity.animation, "cancelling another window stopped this animation")
	c.cancelFor(w)
	require.Falsef(t, c.activity.animation != nil || c.activity.window != nil, "cancel left the animation or the window attached")
	writes := len(w.positions) + len(w.sizes)
	frozen := w.ax
	for range 30 {
		now += 1.0 / 60
		c.advance(now, nil)
	}
	{
		after := len(w.positions) + len(w.sizes)
		assert.Equalf(t, writes, after, "writes after cancel = %d, want none", after-writes)
	}
	if w.ax != frozen {
		assert.Failf(t, "test failure", "frame moved after cancel: %+v, want %+v", w.ax, frozen)
	}
	assert.Lenf(t, got, 0, "completion ran after cancel: %+v", got)
	if w.adjustments != 1 || w.restores != 1 {
		assert.Failf(t, "test failure", "adjustments = %d, restores = %d; want one each", w.adjustments, w.restores)
	}
	{
		_, ok := c.destination(w)
		assert.Falsef(t, ok, "destination still reported after cancel")
	}
}

// TestWinAnimDirectRapidReplacementContinuesFromCurrentFrame checks that a second request
// replaces the first one mid-motion: the first never completes, and the second moves from
// the frame the window has reached along its own curve.
func TestWinAnimDirectRapidReplacementContinuesFromCurrentFrame(t *testing.T) {
	now := 0.0
	c := newWinAnimTestDirect(&now, nil)
	w := newWinAnimFakeWindow(Rect{X: 100, Y: 100, Width: 400, Height: 300})
	first := Rect{X: 500, Y: 200, Width: 600, Height: 400}
	second := Rect{X: 200, Y: 500, Width: 500, Height: 300}
	placement := winAnimTestPlacement()
	var firstDone, secondDone []Rect
	c.animate(w, winAnimAnimateRequest{To: first, Placement: &placement,
		Completion: func(r Rect) { firstDone = append(firstDone, r) }})
	for range 10 {
		now += 1.0 / 60
		c.advance(now, nil)
	}
	replacedFrom := w.ax
	replacedAt := now
	c.animate(w, winAnimAnimateRequest{To: second, Placement: &placement,
		Completion: func(r Rect) { secondDone = append(secondDone, r) }})
	if w.restores != 1 || w.adjustments != 2 {
		assert.Failf(t, "test failure", "after replacement adjustments = %d, restores = %d; want 2 and 1", w.adjustments, w.restores)
	}
	{
		d, ok := c.destination(w)
		assert.Falsef(t, !ok || d != second, "destination after replacement = %+v, %v; want %+v", d, ok, second)
	}
	checked := winAnimTestRunCurve(t, c, w, &now, replacedAt, replacedFrom, second, 5,
		func() bool { return len(secondDone) > 0 })
	assert.Falsef(t, checked < 5, "checked %d curve positions after replacement, want the second move to write frames", checked)
	assert.Lenf(t, firstDone, 0, "the replaced animation completed: %+v", firstDone)
	assert.Falsef(t, len(secondDone) != 1 || secondDone[0] != second, "second completion = %+v, want one at %+v", secondDone, second)
	if w.ax != second {
		assert.Failf(t, "test failure", "window frame = %+v, want %+v", w.ax, second)
	}
}

// TestWinAnimDirectFinishJumpsToDestination checks that finish moves an unplaced frame
// animation to its destination at once, and completes with that frame.
func TestWinAnimDirectFinishJumpsToDestination(t *testing.T) {
	now := 0.0
	c := newWinAnimTestDirect(&now, nil)
	w := newWinAnimFakeWindow(Rect{X: 100, Y: 100, Width: 400, Height: 300})
	destination := Rect{X: 500, Y: 200, Width: 600, Height: 400}
	var got []Rect
	c.animate(w, winAnimAnimateRequest{To: destination, Completion: func(r Rect) { got = append(got, r) }})
	for range 3 {
		now += 1.0 / 60
		c.advance(now, nil)
	}
	require.Lenf(t, got, 0, "completed before finish: %+v", got)
	c.finish()
	assert.Falsef(t, len(got) != 1 || got[0] != destination, "completions = %+v, want one at %+v", got, destination)
	if w.ax != destination {
		assert.Failf(t, "test failure", "window frame = %+v, want %+v", w.ax, destination)
	}
	assert.Falsef(t, c.activity.animation != nil || c.activity.window != nil, "finish left the animation attached")
	if w.adjustments != 1 || w.restores != 1 {
		assert.Failf(t, "test failure", "adjustments = %d, restores = %d; want one each", w.adjustments, w.restores)
	}
}

// TestWinAnimDirectWindowDisappearsFailsCleanly checks that a window whose reads and
// writes start failing mid-motion completes with a null frame, without writing again.
func TestWinAnimDirectWindowDisappearsFailsCleanly(t *testing.T) {
	now := 0.0
	c := newWinAnimTestDirect(&now, nil)
	w := newWinAnimFakeWindow(Rect{X: 100, Y: 100, Width: 400, Height: 300})
	placement := winAnimTestPlacement()
	var got []Rect
	c.animate(w, winAnimAnimateRequest{To: Rect{X: 500, Y: 200, Width: 600, Height: 400}, Placement: &placement,
		Completion: func(r Rect) { got = append(got, r) }})
	for range 4 {
		now += 1.0 / 60
		c.advance(now, nil)
	}
	w.gone = true
	writes := len(w.positions) + len(w.sizes)
	winAnimTestRun(t, c, &now, 2, func() bool { return len(got) > 0 })
	require.Falsef(t, len(got) != 1 || winAnimValid(got[0]), "completions = %+v, want one null frame", got)
	{
		after := len(w.positions) + len(w.sizes)
		assert.Equalf(t, writes, after, "writes after the window vanished = %d, want none", after-writes)
	}
	if w.restores != 1 {
		assert.Failf(t, "test failure", "restores = %d, want 1", w.restores)
	}
	assert.Falsef(t, c.activity.window != nil || c.activity.animation != nil, "the core still holds the window after failure")
}

// TestWinAnimDirectKeyboardPathUsesKeyboardMotion checks that the keyboard profile moves
// the window along the keyboard motion, and completes at the destination.
func TestWinAnimDirectKeyboardPathUsesKeyboardMotion(t *testing.T) {
	now := 0.0
	c := newWinAnimTestDirect(&now, nil)
	w := newWinAnimFakeWindow(Rect{X: 100, Y: 100, Width: 400, Height: 300})
	origin := w.ax
	destination := Rect{X: 500, Y: 200, Width: 600, Height: 400}
	placement := winAnimTestPlacement()
	var got []Rect
	c.animate(w, winAnimAnimateRequest{To: destination, Placement: &placement, Profile: winAnimProfileKeyboard,
		Completion: func(r Rect) { got = append(got, r) }})
	require.Falsef(t, c.activity.keyboard == nil || c.activity.animation != nil, "the keyboard profile did not start a keyboard session")
	now += 1.0 / 60
	c.advance(now, nil)
	sample := newWinAnimKeyboardMotion(origin, destination, [4]float64{}, 0, [4]float64{2, 2, 2, 2}).sample(1.0 / 60)
	wantPosition := winAnimPoint{X: math.Round(sample.Frame.X), Y: math.Round(sample.Frame.Y)}
	wantSize := winAnimSize{Width: math.Round(sample.Frame.Width), Height: math.Round(sample.Frame.Height)}
	if len(w.positions) == 0 || w.positions[0] != wantPosition {
		require.FailNowf(t, "test failure", "first keyboard position = %+v, want %+v", w.positions, wantPosition)
	}
	if len(w.sizes) == 0 || w.sizes[0] != wantSize {
		require.FailNowf(t, "test failure", "first keyboard size = %+v, want %+v", w.sizes, wantSize)
	}
	winAnimTestRun(t, c, &now, 5, func() bool { return len(got) > 0 })
	assert.Falsef(t, len(got) != 1 || got[0] != destination, "completions = %+v, want one at %+v", got, destination)
	if w.ax != destination {
		assert.Failf(t, "test failure", "window frame = %+v, want %+v", w.ax, destination)
	}
	assert.Falsef(t, c.activity.keyboard != nil || c.activity.window != nil, "the keyboard session is still attached after completion")
	if w.adjustments != 1 || w.restores != 1 {
		assert.Failf(t, "test failure", "adjustments = %d, restores = %d; want one each", w.adjustments, w.restores)
	}
}

// TestWinAnimDirectRepeatedKeyboardActionRetargetsSession checks that a keyboard request
// during a keyboard motion retargets the same session: one Enhanced UI adjustment, the
// newest completion, and the newest destination.
func TestWinAnimDirectRepeatedKeyboardActionRetargetsSession(t *testing.T) {
	now := 0.0
	c := newWinAnimTestDirect(&now, nil)
	w := newWinAnimFakeWindow(Rect{X: 100, Y: 100, Width: 400, Height: 300})
	placement := winAnimTestPlacement()
	firstDestination := Rect{X: 500, Y: 200, Width: 600, Height: 400}
	secondDestination := Rect{X: 300, Y: 150, Width: 500, Height: 350}
	var firstDone, secondDone []Rect
	c.animate(w, winAnimAnimateRequest{To: firstDestination, Placement: &placement, Profile: winAnimProfileKeyboard,
		Completion: func(r Rect) { firstDone = append(firstDone, r) }})
	for range 3 {
		now += 1.0 / 60
		c.advance(now, nil)
	}
	c.animate(w, winAnimAnimateRequest{To: secondDestination, Placement: &placement, Profile: winAnimProfileKeyboard,
		Completion: func(r Rect) { secondDone = append(secondDone, r) }})
	if w.adjustments != 1 {
		assert.Failf(t, "test failure", "adjustments = %d, want 1: a retarget must not begin another adjustment", w.adjustments)
	}
	require.Falsef(t, c.activity.keyboard == nil || c.activity.keyboard.motion.destination != secondDestination, "keyboard session did not retarget to %+v", secondDestination)
	winAnimTestRun(t, c, &now, 5, func() bool { return len(secondDone) > 0 })
	assert.Lenf(t, firstDone, 0, "the superseded completion ran: %+v", firstDone)
	assert.Falsef(t, len(secondDone) != 1 || secondDone[0] != secondDestination, "completion = %+v, want one at %+v", secondDone, secondDestination)
	if w.restores != 1 {
		assert.Failf(t, "test failure", "restores = %d, want 1", w.restores)
	}
}

// TestWinAnimDirectMouseDownRule checks the mouse-down rule: a running frame animation
// is finished, a released snap that has not started is cancelled, and nothing else
// happens when the core is idle.
func TestWinAnimDirectMouseDownRule(t *testing.T) {
	t.Run("running frame animation finishes", func(t *testing.T) {
		now := 0.0
		c := newWinAnimTestDirect(&now, nil)
		w := newWinAnimFakeWindow(Rect{X: 100, Y: 100, Width: 400, Height: 300})
		destination := Rect{X: 500, Y: 200, Width: 600, Height: 400}
		var got []Rect
		c.animate(w, winAnimAnimateRequest{To: destination, Completion: func(r Rect) { got = append(got, r) }})
		now += 1.0 / 60
		c.advance(now, nil)
		c.mouseDown()
		assert.Falsef(t, len(got) != 1 || got[0] != destination, "completions = %+v, want one at %+v", got, destination)
	})
	t.Run("pending released snap cancels", func(t *testing.T) {
		now := 0.0
		c := newWinAnimTestDirect(&now, nil)
		w := newWinAnimFakeWindow(Rect{X: 100, Y: 100, Width: 400, Height: 300})
		w.serverHidden = true
		placement := winAnimTestPlacement()
		var got []Rect
		c.animate(w, winAnimAnimateRequest{To: Rect{X: 500, Y: 200, Width: 600, Height: 400}, Placement: &placement,
			ReleasedSnap: true, Completion: func(r Rect) { got = append(got, r) }})
		require.NotNilf(t, c.activity.pendingRelease, "released snap did not wait")
		c.mouseDown()
		assert.Falsef(t, c.activity.pendingRelease != nil || c.activity.window != nil, "mouse down left the released snap pending")
		assert.Lenf(t, got, 0, "cancelled released snap completed: %+v", got)
		if w.adjustments != 0 {
			assert.Failf(t, "test failure", "adjustments = %d, want none before the snap starts", w.adjustments)
		}
	})
	t.Run("idle core does nothing", func(t *testing.T) {
		now := 0.0
		c := newWinAnimTestDirect(&now, nil)
		c.mouseDown()
		assert.Falsef(t, c.activity.animation != nil || c.activity.window != nil, "idle mouse down attached state")
	})
}

// TestWinAnimDirectCancelIfTargetDiffersByPID checks that the pid rule cancels only a
// motion for another process, and never cancels for an unknown pid.
func TestWinAnimDirectCancelIfTargetDiffersByPID(t *testing.T) {
	now := 0.0
	c := newWinAnimTestDirect(&now, nil)
	w := newWinAnimFakeWindow(Rect{X: 100, Y: 100, Width: 400, Height: 300})
	placement := winAnimTestPlacement()
	destination := Rect{X: 500, Y: 200, Width: 600, Height: 400}
	start := func() {
		c.animate(w, winAnimAnimateRequest{To: destination, Placement: &placement})
	}
	start()
	other := int32(200)
	same := int32(100)
	c.cancelIfTargetDiffers(nil)
	c.cancelIfTargetDiffers(&same)
	require.NotNilf(t, c.activity.animation, "a matching or unknown pid cancelled the animation")
	c.cancelIfTargetDiffers(&other)
	assert.Falsef(t, c.activity.animation != nil || c.activity.window != nil, "a different pid did not cancel the animation")
}

// TestWinAnimDirectReleasedSnapStartsWhenStable checks that a released snap waits for
// WindowServer to agree with AX and stay still, then animates from that frame.
func TestWinAnimDirectReleasedSnapStartsWhenStable(t *testing.T) {
	now := 0.0
	c := newWinAnimTestDirect(&now, nil)
	w := newWinAnimFakeWindow(Rect{X: 100, Y: 100, Width: 400, Height: 300})
	origin := w.ax
	destination := Rect{X: 500, Y: 200, Width: 600, Height: 400}
	placement := winAnimTestPlacement()
	var got []Rect
	c.animate(w, winAnimAnimateRequest{To: destination, Placement: &placement, ReleasedSnap: true,
		Completion: func(r Rect) { got = append(got, r) }})
	require.Falsef(t, c.activity.pendingRelease == nil || w.adjustments != 0, "released snap started before WindowServer settled")
	// The motion starts when the snap is ready, so the curve clock starts there.
	for c.activity.animation == nil {
		require.Falsef(t, now >= 5, "released snap never started")
		now += 1.0 / 60
		c.advance(now, nil)
	}
	start := now
	winAnimTestRunCurve(t, c, w, &now, start, origin, destination, 5, func() bool { return len(got) > 0 })
	assert.Falsef(t, len(got) != 1 || got[0] != destination, "completions = %+v, want one at %+v", got, destination)
}

// TestWinAnimDirectReleasedSnapFallsBackWithoutWindowServer checks that a released snap
// whose WindowServer frame never appears gives up after its wait, without moving the window.
func TestWinAnimDirectReleasedSnapFallsBackWithoutWindowServer(t *testing.T) {
	now := 0.0
	c := newWinAnimTestDirect(&now, nil)
	w := newWinAnimFakeWindow(Rect{X: 100, Y: 100, Width: 400, Height: 300})
	w.serverHidden = true
	placement := winAnimTestPlacement()
	var got []Rect
	c.animate(w, winAnimAnimateRequest{To: Rect{X: 500, Y: 200, Width: 600, Height: 400}, Placement: &placement,
		ReleasedSnap: true, Completion: func(r Rect) { got = append(got, r) }})
	winAnimTestRun(t, c, &now, 2, func() bool { return len(got) > 0 })
	require.Falsef(t, len(got) != 1 || winAnimValid(got[0]), "completions = %+v, want one null frame", got)
	if w.adjustments != 0 || len(w.positions) != 0 {
		assert.Failf(t, "test failure", "the window was moved after the snap gave up: adjustments %d, positions %v", w.adjustments, w.positions)
	}
}

// TestWinAnimDirectMissionControlCancelsAtNextCheck checks that Mission Control refuses
// a motion at once, and cancels a running one at the next environment check.
func TestWinAnimDirectMissionControlCancelsAtNextCheck(t *testing.T) {
	t.Run("refused when already showing", func(t *testing.T) {
		now := 0.0
		c := newWinAnimTestDirect(&now, func(o *winAnimDirectOptions) {
			o.MissionControlActive = func() bool { return true }
		})
		w := newWinAnimFakeWindow(Rect{X: 100, Y: 100, Width: 400, Height: 300})
		var got []Rect
		c.animate(w, winAnimAnimateRequest{To: Rect{X: 500, Y: 200, Width: 600, Height: 400},
			Completion: func(r Rect) { got = append(got, r) }})
		if len(got) != 1 || winAnimValid(got[0]) || w.adjustments != 0 {
			assert.Failf(t, "test failure", "completions = %+v, adjustments = %d; want one null frame and no adjustment", got, w.adjustments)
		}
	})
	t.Run("running motion cancels", func(t *testing.T) {
		now := 0.0
		showing := false
		c := newWinAnimTestDirect(&now, func(o *winAnimDirectOptions) {
			o.MissionControlActive = func() bool { return showing }
		})
		w := newWinAnimFakeWindow(Rect{X: 100, Y: 100, Width: 400, Height: 300})
		placement := winAnimTestPlacement()
		var got []Rect
		c.animate(w, winAnimAnimateRequest{To: Rect{X: 500, Y: 200, Width: 600, Height: 400}, Placement: &placement,
			Completion: func(r Rect) { got = append(got, r) }})
		for now < 0.05 {
			now += 1.0 / 60
			c.advance(now, nil)
		}
		showing = true
		for range 20 {
			now += 1.0 / 60
			c.advance(now, nil)
		}
		assert.Falsef(t, c.activity.animation != nil || c.activity.window != nil, "Mission Control did not cancel the running motion")
		assert.Lenf(t, got, 0, "a cancelled motion completed: %+v", got)
		if w.restores != 1 {
			assert.Failf(t, "test failure", "restores = %d, want 1", w.restores)
		}
	})
}

// TestWinAnimDirectDisabledCompletesWithoutWriting checks that a disabled core refuses
// the motion without touching the window.
func TestWinAnimDirectDisabledCompletesWithoutWriting(t *testing.T) {
	now := 0.0
	c := newWinAnimTestDirect(&now, func(o *winAnimDirectOptions) {
		o.Enabled = func() bool { return false }
	})
	w := newWinAnimFakeWindow(Rect{X: 100, Y: 100, Width: 400, Height: 300})
	placement := winAnimTestPlacement()
	var got []Rect
	c.animate(w, winAnimAnimateRequest{To: Rect{X: 500, Y: 200, Width: 600, Height: 400}, Placement: &placement,
		Completion: func(r Rect) { got = append(got, r) }})
	assert.Falsef(t, len(got) != 1 || winAnimValid(got[0]), "completions = %+v, want one null frame", got)
	assert.Falsef(t, w.adjustments != 0 || len(w.positions) != 0 || len(w.sizes) != 0, "a disabled core wrote to the window")
}

// TestWinAnimDirectDriverHooks checks the driving hooks: a driven core starts its driver
// for the active destination, stops it on cancel, drives at the reported rate, and
// throttles drive calls. A core that does not advance itself never calls the driver.
func TestWinAnimDirectDriverHooks(t *testing.T) {
	now := 0.0
	driver := &winAnimTestDriver{rate: 120}
	c := newWinAnimTestDirect(&now, func(o *winAnimDirectOptions) {
		o.AutomaticallyAdvances = true
		o.Driver = driver
	})
	w := newWinAnimFakeWindow(Rect{X: 100, Y: 100, Width: 400, Height: 300})
	placement := winAnimTestPlacement()
	destination := Rect{X: 500, Y: 200, Width: 600, Height: 400}
	c.animate(w, winAnimAnimateRequest{To: destination, Placement: &placement})
	if len(driver.starts) != 1 || driver.starts[0] != destination {
		require.FailNowf(t, "test failure", "driver starts = %+v, want one for %+v", driver.starts, destination)
	}
	if c.drivingInterval != 1.0/120 {
		assert.Failf(t, "test failure", "drive interval = %v, want 1/120", c.drivingInterval)
	}
	c.drive(nil)
	now = 0.004
	c.drive(nil)
	assert.Falsef(t, c.lastDrivenAt == nil || *c.lastDrivenAt != 0, "a drive call inside 90%% of the interval was not throttled")
	now = 0.01
	c.drive(nil)
	assert.Falsef(t, c.lastDrivenAt == nil || *c.lastDrivenAt != 0.01, "drive after the interval did not run")
	stopsBefore := driver.stops
	c.cancel()
	if driver.stops != stopsBefore+1 {
		assert.Failf(t, "test failure", "cancel stopped the driver %d times, want 1", driver.stops-stopsBefore)
	}

	idle := &winAnimTestDriver{rate: 60}
	quiet := newWinAnimTestDirect(&now, func(o *winAnimDirectOptions) { o.Driver = idle })
	quiet.animate(newWinAnimFakeWindow(Rect{X: 100, Y: 100, Width: 400, Height: 300}),
		winAnimAnimateRequest{To: destination, Placement: &placement})
	if len(idle.starts) != 0 || idle.stops != 0 {
		assert.Failf(t, "test failure", "a core that does not advance itself called the driver: starts %d, stops %d", len(idle.starts), idle.stops)
	}
}

// TestWinAnimDriverFrameRate checks the rate the driver reports is capped and defaulted.
func TestWinAnimDriverFrameRate(t *testing.T) {
	cases := map[int]int{0: 60, -1: 60, 60: 60, 120: 120, 240: 120}
	for in, want := range cases {
		{
			got := winAnimDriverFrameRate(in)
			assert.Equalf(t, want, got, "winAnimDriverFrameRate(%d) = %d, want %d", in, got, want)
		}
	}
}
