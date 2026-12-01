package winanim

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/amammay/gowindowmanager/internal/geometry"
)

// fakeWindow is a scripted window for the direct core. Its AX frame is what
// frame() reports, and its WindowServer frame follows every accepted write unless
// serverHidden is set. maxSize clamps the size, as an application that refuses a larger
// one does. gone makes every read and write fail, as a closed window does. The
// constrained write is simplified: it places the frame by the placement, clamped to
// maxSize, and writes the position and then the size.
type fakeWindow struct {
	windowState
	id           uint32
	processID    int32
	bundle       string
	ax           geometry.Rect
	serverHidden bool
	maxSize      *Size
	gone         bool
	fullScreen   bool
	positions    []Point
	sizes        []Size
	adjustments  int
	restores     int
}

func newFakeWindow(frame geometry.Rect) *fakeWindow {
	return &fakeWindow{
		windowState: newWindowState(),
		id:          42,
		processID:   100,
		bundle:      "com.example.app",
		ax:          frame,
	}
}

func (w *fakeWindow) windowID() uint32                 { return w.id }
func (w *fakeWindow) pid() (int32, bool)               { return w.processID, true }
func (w *fakeWindow) bundleIdentifier() (string, bool) { return w.bundle, true }
func (w *fakeWindow) isFullScreen() bool               { return w.fullScreen }
func (w *fakeWindow) minimumSize() (Size, bool)        { return Size{}, false }
func (w *fakeWindow) state() *windowState              { return &w.windowState }

func (w *fakeWindow) animationAllowsSizeRead(bool) bool { return true }

func (w *fakeWindow) frame() geometry.Rect {
	if w.gone {
		return nullFrame
	}
	return w.ax
}

func (w *fakeWindow) size() (Size, bool) {
	if w.gone {
		return Size{}, false
	}
	return sizeOf(w.ax), true
}

// serverFrame is the WindowServer frame the injected reader reports.
func (w *fakeWindow) serverFrame() (geometry.Rect, bool) {
	if w.gone || w.serverHidden {
		return geometry.Rect{}, false
	}
	return w.ax, true
}

func (w *fakeWindow) clampSize(size Size) Size {
	if w.maxSize != nil {
		size.Width = math.Min(size.Width, w.maxSize.Width)
		size.Height = math.Min(size.Height, w.maxSize.Height)
	}
	return size
}

func (w *fakeWindow) writeAnimationPosition(position Point) AXResult {
	if w.gone {
		return AXFailure
	}
	if w.reads != nil {
		w.reads.invalidate()
	}
	w.ax.X, w.ax.Y = position.X, position.Y
	w.positions = append(w.positions, position)
	return AXSuccess
}

func (w *fakeWindow) writeAnimationSize(size Size) AXResult {
	if w.gone {
		return AXFailure
	}
	if w.reads != nil {
		w.reads.invalidate()
	}
	size = w.clampSize(size)
	w.ax.Width, w.ax.Height = size.Width, size.Height
	w.sizes = append(w.sizes, size)
	return AXSuccess
}

func (w *fakeWindow) setFrame(frame geometry.Rect, adjustSizeFirst, adjustPosition bool) {
	if adjustSizeFirst && w.writeAnimationSize(sizeOf(frame)) != AXSuccess {
		return
	}
	if adjustPosition && w.writeAnimationPosition(Point{X: frame.X, Y: frame.Y}) != AXSuccess {
		return
	}
	w.writeAnimationSize(sizeOf(frame))
}

func (w *fakeWindow) setAnimationFrame(frame geometry.Rect, resizeOnly bool) bool {
	if w.writeAnimationSize(sizeOf(frame)) != AXSuccess {
		return false
	}
	if !resizeOnly && w.writeAnimationPosition(Point{X: frame.X, Y: frame.Y}) != AXSuccess {
		return false
	}
	return true
}

func (w *fakeWindow) setConstrainedAnimationFrame(frame geometry.Rect, placement Placement, origin geometry.Rect,
	progress float64, previous *geometry.Rect, maximumCorrection float64) (geometry.Rect, bool) {
	if w.gone {
		return geometry.Rect{}, false
	}
	size := w.clampSize(sizeOf(frame))
	resolved := placement.frame(frame, size, origin, progress)
	if resolved.X != w.ax.X || resolved.Y != w.ax.Y {
		if w.writeAnimationPosition(Point{X: resolved.X, Y: resolved.Y}) != AXSuccess {
			return geometry.Rect{}, false
		}
	}
	if sizeOf(w.ax) != size {
		if w.writeAnimationSize(size) != AXSuccess {
			return geometry.Rect{}, false
		}
	}
	return w.ax, true
}

func (w *fakeWindow) beginAnimatedAdjustment() func() {
	w.adjustments++
	return func() { w.restores++ }
}

// TestDriver records the driving hooks the core calls.
type testDriver struct {
	rate   int
	starts []geometry.Rect
	stops  int
}

func (d *testDriver) start(destination geometry.Rect) int {
	d.starts = append(d.starts, destination)
	return d.rate
}

func (d *testDriver) stop() { d.stops++ }

// newTestDirect returns a core that reads its clock from *now and reads the
// WindowServer frame of the fake windows. mutate may adjust the options.
func newTestDirect(now *float64, mutate func(*directOptions)) *direct {
	opts := directOptions{
		Clock: func() float64 { return *now },
		ReadServerFrame: func(element element) (geometry.Rect, bool) {
			return element.(*fakeWindow).serverFrame()
		},
	}
	if mutate != nil {
		mutate(&opts)
	}
	return newDirect(opts)
}

// TestPlacement places the window without shared edges or screen constraints.
func testPlacement() Placement {
	return Placement{screenFrame: geometry.Rect{X: 0, Y: 0, Width: 1920, Height: 1080}}
}

// TestRun advances c at 60 Hz, from *now, until done reports true. It fails the
// test when the time limit passes first.
func testRun(t *testing.T, c *direct, now *float64, limit float64, done func() bool) {
	t.Helper()
	for !done() {
		require.Lessf(t, *now, limit, "not done by t=%.3f", limit)
		*now += 1.0 / 60
		c.advance(*now, nil)
	}
}

// TestRunCurve is TestRun for a frame animation from origin to destination
// that started at start. Each position written while the animation runs must lie on
// the curve within one point. It returns the number of positions checked.
func testRunCurve(t *testing.T, c *direct, w *fakeWindow, now *float64, start float64,
	origin, destination geometry.Rect, limit float64, done func() bool) int {
	t.Helper()
	checked := 0
	for !done() {
		require.Lessf(t, *now, limit, "not done by t=%.3f", limit)
		running := c.activity.animation != nil
		before := len(w.positions)
		*now += 1.0 / 60
		c.advance(*now, nil)
		if !running || c.activity.animation == nil {
			continue
		}
		eased := curveValue((*now - start) / curveDuration)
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

// TestDirectMoveFollowsCurveAndSettles checks a placed move: the frames follow
// the curve, the final frame lands exactly on the destination, and the settlement then
// completes with that frame.
func TestDirectMoveFollowsCurveAndSettles(t *testing.T) {
	now := 0.0
	c := newTestDirect(&now, nil)
	w := newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300})
	origin := w.ax
	destination := geometry.Rect{X: 500, Y: 200, Width: 600, Height: 400}
	placement := testPlacement()
	var got []geometry.Rect
	c.animate(w, AnimateRequest{To: destination, Placement: &placement,
		Completion: func(r geometry.Rect) { got = append(got, r) }})
	{
		d, ok := c.destination(w)
		require.Falsef(t, !ok || d != destination, "destination = %+v, %v; want %+v", d, ok, destination)
	}
	checked := testRunCurve(t, c, w, &now, 0, origin, destination, 5, func() bool { return len(got) > 0 })
	assert.GreaterOrEqualf(t, checked, 10, "checked %d curve positions, want the animation to write many frames", checked)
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

// TestDirectConstrainedWindowCompletesAtAchievedFrame checks that a window that
// refuses the requested size completes at the frame it achieved.
func TestDirectConstrainedWindowCompletesAtAchievedFrame(t *testing.T) {
	now := 0.0
	c := newTestDirect(&now, nil)
	w := newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300})
	w.maxSize = &Size{Width: 300, Height: 200}
	destination := geometry.Rect{X: 500, Y: 200, Width: 600, Height: 400}
	placement := testPlacement()
	var got []geometry.Rect
	c.animate(w, AnimateRequest{To: destination, Placement: &placement,
		Completion: func(r geometry.Rect) { got = append(got, r) }})
	testRun(t, c, &now, 5, func() bool { return len(got) > 0 })
	want := geometry.Rect{X: 500, Y: 200, Width: 300, Height: 200}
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

// TestDirectCancelStopsWritesWithoutStaleWrite checks that cancel stops the motion
// at once: no completion, no later write, and the Enhanced UI restore runs once.
func TestDirectCancelStopsWritesWithoutStaleWrite(t *testing.T) {
	now := 0.0
	c := newTestDirect(&now, nil)
	w := newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300})
	destination := geometry.Rect{X: 500, Y: 200, Width: 600, Height: 400}
	placement := testPlacement()
	var got []geometry.Rect
	c.animate(w, AnimateRequest{To: destination, Placement: &placement,
		Completion: func(r geometry.Rect) { got = append(got, r) }})
	for range 5 {
		now += 1.0 / 60
		c.advance(now, nil)
	}
	c.cancelFor(newFakeWindow(geometry.Rect{X: 0, Y: 0, Width: 100, Height: 100}))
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
	assert.Emptyf(t, got, "completion ran after cancel: %+v", got)
	if w.adjustments != 1 || w.restores != 1 {
		assert.Failf(t, "test failure", "adjustments = %d, restores = %d; want one each", w.adjustments, w.restores)
	}
	{
		_, ok := c.destination(w)
		assert.Falsef(t, ok, "destination still reported after cancel")
	}
}

// TestDirectRapidReplacementContinuesFromCurrentFrame checks that a second request
// replaces the first one mid-motion: the first never completes, and the second moves from
// the frame the window has reached along its own curve.
func TestDirectRapidReplacementContinuesFromCurrentFrame(t *testing.T) {
	now := 0.0
	c := newTestDirect(&now, nil)
	w := newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300})
	first := geometry.Rect{X: 500, Y: 200, Width: 600, Height: 400}
	second := geometry.Rect{X: 200, Y: 500, Width: 500, Height: 300}
	placement := testPlacement()
	var firstDone, secondDone []geometry.Rect
	c.animate(w, AnimateRequest{To: first, Placement: &placement,
		Completion: func(r geometry.Rect) { firstDone = append(firstDone, r) }})
	for range 10 {
		now += 1.0 / 60
		c.advance(now, nil)
	}
	replacedFrom := w.ax
	replacedAt := now
	c.animate(w, AnimateRequest{To: second, Placement: &placement,
		Completion: func(r geometry.Rect) { secondDone = append(secondDone, r) }})
	if w.restores != 1 || w.adjustments != 2 {
		assert.Failf(t, "test failure", "after replacement adjustments = %d, restores = %d; want 2 and 1", w.adjustments, w.restores)
	}
	{
		d, ok := c.destination(w)
		assert.Falsef(t, !ok || d != second, "destination after replacement = %+v, %v; want %+v", d, ok, second)
	}
	checked := testRunCurve(t, c, w, &now, replacedAt, replacedFrom, second, 5,
		func() bool { return len(secondDone) > 0 })
	assert.GreaterOrEqualf(t, checked, 5, "checked %d curve positions after replacement, want the second move to write frames", checked)
	assert.Emptyf(t, firstDone, "the replaced animation completed: %+v", firstDone)
	assert.Falsef(t, len(secondDone) != 1 || secondDone[0] != second, "second completion = %+v, want one at %+v", secondDone, second)
	if w.ax != second {
		assert.Failf(t, "test failure", "window frame = %+v, want %+v", w.ax, second)
	}
}

// TestDirectFinishJumpsToDestination checks that finish moves an unplaced frame
// animation to its destination at once, and completes with that frame.
func TestDirectFinishJumpsToDestination(t *testing.T) {
	now := 0.0
	c := newTestDirect(&now, nil)
	w := newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300})
	destination := geometry.Rect{X: 500, Y: 200, Width: 600, Height: 400}
	var got []geometry.Rect
	c.animate(w, AnimateRequest{To: destination, Completion: func(r geometry.Rect) { got = append(got, r) }})
	for range 3 {
		now += 1.0 / 60
		c.advance(now, nil)
	}
	require.Emptyf(t, got, "completed before finish: %+v", got)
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

// TestDirectWindowDisappearsFailsCleanly checks that a window whose reads and
// writes start failing mid-motion completes with a null frame, without writing again.
func TestDirectWindowDisappearsFailsCleanly(t *testing.T) {
	now := 0.0
	c := newTestDirect(&now, nil)
	w := newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300})
	placement := testPlacement()
	var got []geometry.Rect
	c.animate(w, AnimateRequest{To: geometry.Rect{X: 500, Y: 200, Width: 600, Height: 400}, Placement: &placement,
		Completion: func(r geometry.Rect) { got = append(got, r) }})
	for range 4 {
		now += 1.0 / 60
		c.advance(now, nil)
	}
	w.gone = true
	writes := len(w.positions) + len(w.sizes)
	testRun(t, c, &now, 2, func() bool { return len(got) > 0 })
	require.Falsef(t, len(got) != 1 || Valid(got[0]), "completions = %+v, want one null frame", got)
	{
		after := len(w.positions) + len(w.sizes)
		assert.Equalf(t, writes, after, "writes after the window vanished = %d, want none", after-writes)
	}
	if w.restores != 1 {
		assert.Failf(t, "test failure", "restores = %d, want 1", w.restores)
	}
	assert.Falsef(t, c.activity.window != nil || c.activity.animation != nil, "the core still holds the window after failure")
}

// TestDirectKeyboardPathUsesKeyboardMotion checks that the keyboard profile moves
// the window along the keyboard motion, and completes at the destination.
func TestDirectKeyboardPathUsesKeyboardMotion(t *testing.T) {
	now := 0.0
	c := newTestDirect(&now, nil)
	w := newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300})
	origin := w.ax
	destination := geometry.Rect{X: 500, Y: 200, Width: 600, Height: 400}
	placement := testPlacement()
	var got []geometry.Rect
	c.animate(w, AnimateRequest{To: destination, Placement: &placement, Profile: ProfileKeyboard,
		Completion: func(r geometry.Rect) { got = append(got, r) }})
	require.Falsef(t, c.activity.keyboard == nil || c.activity.animation != nil, "the keyboard profile did not start a keyboard session")
	now += 1.0 / 60
	c.advance(now, nil)
	sample := newKeyboardMotion(origin, destination, [4]float64{}, 0, [4]float64{2, 2, 2, 2}).sample(1.0 / 60)
	wantPosition := Point{X: math.Round(sample.Frame.X), Y: math.Round(sample.Frame.Y)}
	wantSize := Size{Width: math.Round(sample.Frame.Width), Height: math.Round(sample.Frame.Height)}
	if len(w.positions) == 0 || w.positions[0] != wantPosition {
		require.FailNowf(t, "test failure", "first keyboard position = %+v, want %+v", w.positions, wantPosition)
	}
	if len(w.sizes) == 0 || w.sizes[0] != wantSize {
		require.FailNowf(t, "test failure", "first keyboard size = %+v, want %+v", w.sizes, wantSize)
	}
	testRun(t, c, &now, 5, func() bool { return len(got) > 0 })
	assert.Falsef(t, len(got) != 1 || got[0] != destination, "completions = %+v, want one at %+v", got, destination)
	if w.ax != destination {
		assert.Failf(t, "test failure", "window frame = %+v, want %+v", w.ax, destination)
	}
	assert.Falsef(t, c.activity.keyboard != nil || c.activity.window != nil, "the keyboard session is still attached after completion")
	if w.adjustments != 1 || w.restores != 1 {
		assert.Failf(t, "test failure", "adjustments = %d, restores = %d; want one each", w.adjustments, w.restores)
	}
}

// TestDirectRepeatedKeyboardActionRetargetsSession checks that a keyboard request
// during a keyboard motion retargets the same session: one Enhanced UI adjustment, the
// newest completion, and the newest destination.
func TestDirectRepeatedKeyboardActionRetargetsSession(t *testing.T) {
	now := 0.0
	c := newTestDirect(&now, nil)
	w := newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300})
	placement := testPlacement()
	firstDestination := geometry.Rect{X: 500, Y: 200, Width: 600, Height: 400}
	secondDestination := geometry.Rect{X: 300, Y: 150, Width: 500, Height: 350}
	var firstDone, secondDone []geometry.Rect
	c.animate(w, AnimateRequest{To: firstDestination, Placement: &placement, Profile: ProfileKeyboard,
		Completion: func(r geometry.Rect) { firstDone = append(firstDone, r) }})
	for range 3 {
		now += 1.0 / 60
		c.advance(now, nil)
	}
	c.animate(w, AnimateRequest{To: secondDestination, Placement: &placement, Profile: ProfileKeyboard,
		Completion: func(r geometry.Rect) { secondDone = append(secondDone, r) }})
	if w.adjustments != 1 {
		assert.Failf(t, "test failure", "adjustments = %d, want 1: a retarget must not begin another adjustment", w.adjustments)
	}
	require.Falsef(t, c.activity.keyboard == nil || c.activity.keyboard.motion.destination != secondDestination, "keyboard session did not retarget to %+v", secondDestination)
	testRun(t, c, &now, 5, func() bool { return len(secondDone) > 0 })
	assert.Emptyf(t, firstDone, "the superseded completion ran: %+v", firstDone)
	assert.Falsef(t, len(secondDone) != 1 || secondDone[0] != secondDestination, "completion = %+v, want one at %+v", secondDone, secondDestination)
	if w.restores != 1 {
		assert.Failf(t, "test failure", "restores = %d, want 1", w.restores)
	}
}

// TestDirectMouseDownRule checks the mouse-down rule: a running frame animation
// is finished, a released snap that has not started is cancelled, and nothing else
// happens when the core is idle.
func TestDirectMouseDownRule(t *testing.T) {
	t.Run("running frame animation finishes", func(t *testing.T) {
		now := 0.0
		c := newTestDirect(&now, nil)
		w := newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300})
		destination := geometry.Rect{X: 500, Y: 200, Width: 600, Height: 400}
		var got []geometry.Rect
		c.animate(w, AnimateRequest{To: destination, Completion: func(r geometry.Rect) { got = append(got, r) }})
		now += 1.0 / 60
		c.advance(now, nil)
		c.mouseDown()
		assert.Falsef(t, len(got) != 1 || got[0] != destination, "completions = %+v, want one at %+v", got, destination)
	})
	t.Run("pending released snap cancels", func(t *testing.T) {
		now := 0.0
		c := newTestDirect(&now, nil)
		w := newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300})
		w.serverHidden = true
		placement := testPlacement()
		var got []geometry.Rect
		c.animate(w, AnimateRequest{To: geometry.Rect{X: 500, Y: 200, Width: 600, Height: 400}, Placement: &placement,
			ReleasedSnap: true, Completion: func(r geometry.Rect) { got = append(got, r) }})
		require.NotNilf(t, c.activity.pendingRelease, "released snap did not wait")
		c.mouseDown()
		assert.Falsef(t, c.activity.pendingRelease != nil || c.activity.window != nil, "mouse down left the released snap pending")
		assert.Emptyf(t, got, "cancelled released snap completed: %+v", got)
		if w.adjustments != 0 {
			assert.Failf(t, "test failure", "adjustments = %d, want none before the snap starts", w.adjustments)
		}
	})
	t.Run("idle core does nothing", func(t *testing.T) {
		now := 0.0
		c := newTestDirect(&now, nil)
		c.mouseDown()
		assert.Falsef(t, c.activity.animation != nil || c.activity.window != nil, "idle mouse down attached state")
	})
}

// TestDirectCancelIfTargetDiffersByPID checks that the pid rule cancels only a
// motion for another process, and never cancels for an unknown pid.
func TestDirectCancelIfTargetDiffersByPID(t *testing.T) {
	now := 0.0
	c := newTestDirect(&now, nil)
	w := newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300})
	placement := testPlacement()
	destination := geometry.Rect{X: 500, Y: 200, Width: 600, Height: 400}
	start := func() {
		c.animate(w, AnimateRequest{To: destination, Placement: &placement})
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

// TestDirectReleasedSnapStartsWhenStable checks that a released snap waits for
// WindowServer to agree with AX and stay still, then animates from that frame.
func TestDirectReleasedSnapStartsWhenStable(t *testing.T) {
	now := 0.0
	c := newTestDirect(&now, nil)
	w := newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300})
	origin := w.ax
	destination := geometry.Rect{X: 500, Y: 200, Width: 600, Height: 400}
	placement := testPlacement()
	var got []geometry.Rect
	c.animate(w, AnimateRequest{To: destination, Placement: &placement, ReleasedSnap: true,
		Completion: func(r geometry.Rect) { got = append(got, r) }})
	require.Falsef(t, c.activity.pendingRelease == nil || w.adjustments != 0, "released snap started before WindowServer settled")
	// The motion starts when the snap is ready, so the curve clock starts there.
	for c.activity.animation == nil {
		require.Lessf(t, now, 5.0, "released snap never started")
		now += 1.0 / 60
		c.advance(now, nil)
	}
	start := now
	testRunCurve(t, c, w, &now, start, origin, destination, 5, func() bool { return len(got) > 0 })
	assert.Falsef(t, len(got) != 1 || got[0] != destination, "completions = %+v, want one at %+v", got, destination)
}

// TestDirectReleasedSnapFallsBackWithoutWindowServer checks that a released snap
// whose WindowServer frame never appears gives up after its wait, without moving the window.
func TestDirectReleasedSnapFallsBackWithoutWindowServer(t *testing.T) {
	now := 0.0
	c := newTestDirect(&now, nil)
	w := newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300})
	w.serverHidden = true
	placement := testPlacement()
	var got []geometry.Rect
	c.animate(w, AnimateRequest{To: geometry.Rect{X: 500, Y: 200, Width: 600, Height: 400}, Placement: &placement,
		ReleasedSnap: true, Completion: func(r geometry.Rect) { got = append(got, r) }})
	testRun(t, c, &now, 2, func() bool { return len(got) > 0 })
	require.Falsef(t, len(got) != 1 || Valid(got[0]), "completions = %+v, want one null frame", got)
	if w.adjustments != 0 || len(w.positions) != 0 {
		assert.Failf(t, "test failure", "the window was moved after the snap gave up: adjustments %d, positions %v", w.adjustments, w.positions)
	}
}

// TestDirectMissionControlCancelsAtNextCheck checks that Mission Control refuses
// a motion at once, and cancels a running one at the next environment check.
func TestDirectMissionControlCancelsAtNextCheck(t *testing.T) {
	t.Run("refused when already showing", func(t *testing.T) {
		now := 0.0
		c := newTestDirect(&now, func(o *directOptions) {
			o.MissionControlActive = func() bool { return true }
		})
		w := newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300})
		var got []geometry.Rect
		c.animate(w, AnimateRequest{To: geometry.Rect{X: 500, Y: 200, Width: 600, Height: 400},
			Completion: func(r geometry.Rect) { got = append(got, r) }})
		if len(got) != 1 || Valid(got[0]) || w.adjustments != 0 {
			assert.Failf(t, "test failure", "completions = %+v, adjustments = %d; want one null frame and no adjustment", got, w.adjustments)
		}
	})
	t.Run("running motion cancels", func(t *testing.T) {
		now := 0.0
		showing := false
		c := newTestDirect(&now, func(o *directOptions) {
			o.MissionControlActive = func() bool { return showing }
		})
		w := newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300})
		placement := testPlacement()
		var got []geometry.Rect
		c.animate(w, AnimateRequest{To: geometry.Rect{X: 500, Y: 200, Width: 600, Height: 400}, Placement: &placement,
			Completion: func(r geometry.Rect) { got = append(got, r) }})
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
		assert.Emptyf(t, got, "a cancelled motion completed: %+v", got)
		if w.restores != 1 {
			assert.Failf(t, "test failure", "restores = %d, want 1", w.restores)
		}
	})
}

// TestDirectDisabledCompletesWithoutWriting checks that a disabled core refuses
// the motion without touching the window.
func TestDirectDisabledCompletesWithoutWriting(t *testing.T) {
	now := 0.0
	c := newTestDirect(&now, func(o *directOptions) {
		o.Enabled = func() bool { return false }
	})
	w := newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300})
	placement := testPlacement()
	var got []geometry.Rect
	c.animate(w, AnimateRequest{To: geometry.Rect{X: 500, Y: 200, Width: 600, Height: 400}, Placement: &placement,
		Completion: func(r geometry.Rect) { got = append(got, r) }})
	assert.Falsef(t, len(got) != 1 || Valid(got[0]), "completions = %+v, want one null frame", got)
	assert.Falsef(t, w.adjustments != 0 || len(w.positions) != 0 || len(w.sizes) != 0, "a disabled core wrote to the window")
}

// TestDirectDriverHooks checks the driving hooks: a driven core starts its driver
// for the active destination, stops it on cancel, drives at the reported rate, and
// throttles drive calls. A core that does not advance itself never calls the driver.
func TestDirectDriverHooks(t *testing.T) {
	now := 0.0
	driver := &testDriver{rate: 120}
	c := newTestDirect(&now, func(o *directOptions) {
		o.AutomaticallyAdvances = true
		o.Driver = driver
	})
	w := newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300})
	placement := testPlacement()
	destination := geometry.Rect{X: 500, Y: 200, Width: 600, Height: 400}
	c.animate(w, AnimateRequest{To: destination, Placement: &placement})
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

	idle := &testDriver{rate: 60}
	quiet := newTestDirect(&now, func(o *directOptions) { o.Driver = idle })
	quiet.animate(newFakeWindow(geometry.Rect{X: 100, Y: 100, Width: 400, Height: 300}),
		AnimateRequest{To: destination, Placement: &placement})
	if len(idle.starts) != 0 || idle.stops != 0 {
		assert.Failf(t, "test failure", "a core that does not advance itself called the driver: starts %d, stops %d", len(idle.starts), idle.stops)
	}
}

// TestDriverFrameRate checks the rate the driver reports is capped and defaulted.
func TestDriverFrameRate(t *testing.T) {
	cases := map[int]int{0: 60, -1: 60, 60: 60, 120: 120, 240: 120}
	for in, want := range cases {
		{
			got := driverFrameRate(in)
			assert.Equalf(t, want, got, "DriverFrameRate(%d) = %d, want %d", in, got, want)
		}
	}
}
