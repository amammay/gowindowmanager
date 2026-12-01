package main

import (
	"github.com/amammay/gowindowmanager/internal/coop"
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

// coopFakeWindow is one window the fake Accessibility layer knows. Handles are
// separate values that share it, as Accessibility handles share a window.
type coopFakeWindow struct {
	id           uint32
	frame        Rect
	resizable    bool
	minimum      *coop.Size
	systemDialog bool
	// writes are the frames requested of the window, in order.
	writes []Rect
	// land maps a requested frame to the frame the application takes. nil takes
	// the request exactly, as a window that accepts every size does.
	land func(Rect) Rect
}

// coopFakeHandle is an Accessibility handle to a fake window.
type coopFakeHandle struct {
	window *coopFakeWindow
	closed int
}

func (h *coopFakeHandle) Frame() Rect { return h.window.frame }
func (h *coopFakeHandle) Apply(target Rect) error {
	actual := h.write(target)
	if actual != target {
		return &constrainedPlacementError{Actual: actual, msg: "window manager constrained placement"}
	}
	return nil
}
func (h *coopFakeHandle) Same(other historyWindow) bool {
	o, ok := other.(*coopFakeHandle)
	return ok && o.window.id == h.window.id
}
func (h *coopFakeHandle) Close() { h.closed++ }

// write records a requested frame and returns the frame the window takes.
func (h *coopFakeHandle) write(target Rect) Rect {
	h.window.writes = append(h.window.writes, target)
	actual := target
	if h.window.land != nil {
		actual = h.window.land(target)
	}
	h.window.frame = actual
	return actual
}

func (h *coopFakeHandle) freshFrame() (Rect, bool) { return h.window.frame, true }
func (h *coopFakeHandle) writeFrame(frame Rect) error {
	h.write(frame)
	return nil
}
func (h *coopFakeHandle) windowID() (uint32, bool) { return h.window.id, true }
func (h *coopFakeHandle) traits() coop.WindowTraits {
	return coop.WindowTraits{Resizable: h.window.resizable, MinimumSize: h.window.minimum, SystemDialog: h.window.systemDialog}
}

// coopFakeSource enumerates every window of the fake desktop, with a fresh handle
// to each window on every call, as the native enumeration does.
type coopFakeSource struct {
	windows []*coopFakeWindow
	// calls counts the enumerations, which only the coordinator makes, so a
	// source that does not cooperate leaves it at zero.
	calls int
}

func (f *coopFakeSource) Windows() ([]coopLiveWindow, error) {
	f.calls++
	out := make([]coopLiveWindow, 0, len(f.windows))
	for _, w := range f.windows {
		out = append(out, coopLiveWindow{
			ID:          w.id,
			Frame:       w.frame,
			Resizable:   w.resizable,
			MinimumSize: w.minimum,
			Window:      &coopFakeHandle{window: w},
		})
	}
	return out, nil
}

// coopFakeDesktop is a session over the fake windows. focused is the window the
// keyboard acts on, and the test changes it to act on another window.
type coopFakeDesktop struct {
	t       *testing.T
	session *actionSession
	source  *coopFakeSource
	focused *coopFakeWindow
}

func newCoopFakeDesktop(t *testing.T, displays []Display, mode SubsequentExecutionMode, gap float64, windows ...*coopFakeWindow) *coopFakeDesktop {
	t.Helper()
	d := &coopFakeDesktop{t: t, source: &coopFakeSource{windows: windows}, focused: windows[0]}
	d.session = &actionSession{
		displays:                func() ([]Display, int, error) { return displays, 0, nil },
		subsequentExecutionMode: mode,
		selectedCycleSizes:      defaultCycleSizeBits,
		cooperativeCornerResize: true,
		cooperativeWindows:      d.source,
		gapSize:                 gap,
	}
	d.session.open = func() (historyWindow, error) {
		return &coopFakeHandle{window: d.focused}, nil
	}
	return d
}

// act runs action on the window w from keyboard, as a shortcut would.
func (d *coopFakeDesktop) act(w *coopFakeWindow, action string) {
	d.t.Helper()
	d.focused = w
	if err := d.session.Perform(action); err != nil {
		require.FailNowf(d.t, "test failure", "Perform(%s) on %d: %v", action, w.id, err)
	}
}

func (d *coopFakeDesktop) close() { d.session.Close() }

// twoDisplay is one 2560 x 1600 display, the layout of the side-by-side tests.
func oneDisplay() []Display {
	screen := Rect{0, 0, 2560, 1600}
	return []Display{{Frame: screen, Visible: screen}}
}

func sideBySide(leftResizable, rightResizable bool) (*coopFakeWindow, *coopFakeWindow) {
	left := &coopFakeWindow{id: 1, frame: Rect{0, 0, 1280, 1600}, resizable: leftResizable}
	right := &coopFakeWindow{id: 2, frame: Rect{1280, 0, 1280, 1600}, resizable: rightResizable}
	return left, right
}

// A keyboard left-half that repeats to 2/3 shrinks the right neighbour to the
// remaining width, and the focused window takes its 2/3 frame.
func TestCooperativeKeyboardRepeatShrinksRightNeighbour(t *testing.T) {
	left, right := sideBySide(true, true)
	d := newCoopFakeDesktop(t, oneDisplay(), SubsequentResize, 0, left, right)
	defer d.close()

	d.act(left, "left-half")
	d.act(left, "left-half")

	if want := (Rect{0, 0, 1706, 1600}); left.frame != want {
		require.FailNowf(t, "test failure", "focused frame = %+v; want %+v", left.frame, want)
	}
	if want := (Rect{1706, 0, 854, 1600}); right.frame != want {
		require.FailNowf(t, "test failure", "right neighbour frame = %+v; want %+v", right.frame, want)
	}
}

// With gaps, the two windows keep the gap between them, and the neighbour takes
// the focused window's vertical span, inset by the gap as the focused window is.
// Its far edge, which the move does not touch, stays where it was.
func TestCooperativeKeyboardRepeatKeepsGapsBetweenWindows(t *testing.T) {
	left, right := sideBySide(true, true)
	d := newCoopFakeDesktop(t, oneDisplay(), SubsequentResize, 10, left, right)
	defer d.close()

	d.act(left, "left-half")
	d.act(left, "left-half")

	if got := right.frame.X - (left.frame.X + left.frame.Width); math.Abs(got-10) > 1 {
		require.FailNowf(t, "test failure", "gap between windows = %g; want 10 (left %+v, right %+v)", got, left.frame, right.frame)
	}
	if right.frame.Y != left.frame.Y || right.frame.Height != left.frame.Height {
		require.FailNowf(t, "test failure", "right span y=%g h=%g; want the focused span y=%g h=%g", right.frame.Y, right.frame.Height, left.frame.Y, left.frame.Height)
	}
	{
		got := right.frame.X + right.frame.Width
		require.Equalf(t, float64(2560), got, "right window ends at %g; its far edge was never moved, so want 2560", got)
	}
}

// A neighbour with a minimum width limits the move: the focused window is clamped
// so the neighbour keeps its minimum, and the neighbour is not squeezed past it.
func TestCooperativeNeighbourMinimumClampsFocusedWindow(t *testing.T) {
	left, right := sideBySide(true, true)
	right.minimum = &coop.Size{Width: 1000, Height: 0}
	d := newCoopFakeDesktop(t, oneDisplay(), SubsequentResize, 0, left, right)
	defer d.close()

	d.act(left, "left-half")
	d.act(left, "left-half")

	if right.frame.Width < 1000 {
		require.FailNowf(t, "test failure", "right neighbour width = %g; below its minimum 1000", right.frame.Width)
	}
	if want := (Rect{0, 0, 1560, 1600}); left.frame != want {
		require.FailNowf(t, "test failure", "focused frame = %+v; want the clamped %+v", left.frame, want)
	}
	if want := (Rect{1560, 0, 1000, 1600}); right.frame != want {
		require.FailNowf(t, "test failure", "right neighbour frame = %+v; want %+v", right.frame, want)
	}
}

// A corner repeat adjusts the neighbours that share the moved edge and the
// focused window's span. Expanding horizontally moves the right-hand neighbour
// that spans the top half; expanding vertically moves the lower neighbour that
// spans the left half. The other quadrants do not share a span and do not move.
func TestCooperativeCornerRepeatAdjustsQuadrantNeighbours(t *testing.T) {
	quadrants := func() (*coopFakeWindow, *coopFakeWindow, *coopFakeWindow, *coopFakeWindow) {
		topLeft := &coopFakeWindow{id: 1, frame: Rect{0, 0, 1280, 800}, resizable: true}
		topRight := &coopFakeWindow{id: 2, frame: Rect{1280, 0, 1280, 800}, resizable: true}
		bottomLeft := &coopFakeWindow{id: 3, frame: Rect{0, 800, 1280, 800}, resizable: true}
		bottomRight := &coopFakeWindow{id: 4, frame: Rect{1280, 800, 1280, 800}, resizable: true}
		return topLeft, topRight, bottomLeft, bottomRight
	}

	t.Run("horizontal", func(t *testing.T) {
		topLeft, topRight, bottomLeft, bottomRight := quadrants()
		d := newCoopFakeDesktop(t, oneDisplay(), SubsequentResize, 0, topLeft, topRight, bottomLeft, bottomRight)
		defer d.close()

		d.act(topLeft, "top-left")
		d.act(topLeft, "top-left")

		if want := (Rect{0, 0, 1706, 800}); topLeft.frame != want {
			require.FailNowf(t, "test failure", "focused frame = %+v; want %+v", topLeft.frame, want)
		}
		if want := (Rect{1706, 0, 854, 800}); topRight.frame != want {
			require.FailNowf(t, "test failure", "top-right frame = %+v; want %+v", topRight.frame, want)
		}
		if len(bottomRight.writes) != 0 {
			require.FailNowf(t, "test failure", "bottom-right was written %v; it does not share the focused span", bottomRight.writes)
		}
		if len(bottomLeft.writes) != 0 {
			require.FailNowf(t, "test failure", "bottom-left was written %v; it is not on the moved edge", bottomLeft.writes)
		}
	})

	t.Run("vertical", func(t *testing.T) {
		topLeft, topRight, bottomLeft, bottomRight := quadrants()
		d := newCoopFakeDesktop(t, oneDisplay(), SubsequentResize, 0, topLeft, topRight, bottomLeft, bottomRight)
		defer d.close()
		d.session.cornerCycleExpansionAxis = cornerCycleExpansionVertical

		d.act(topLeft, "top-left")
		d.act(topLeft, "top-left")

		if topLeft.frame.Height <= 800 {
			require.FailNowf(t, "test failure", "focused frame = %+v; want it taller than a quadrant", topLeft.frame)
		}
		if want := topLeft.frame.Height; bottomLeft.frame.Y != want {
			require.FailNowf(t, "test failure", "bottom-left top = %g; want the focused bottom %g", bottomLeft.frame.Y, want)
		}
		if len(bottomRight.writes) != 0 {
			require.FailNowf(t, "test failure", "bottom-right was written %v; it does not share the focused span", bottomRight.writes)
		}
		if len(topRight.writes) != 0 {
			require.FailNowf(t, "test failure", "top-right was written %v; it is not on the moved edge", topRight.writes)
		}
	})
}

// A menu item does not resize cooperatively: the focused window moves alone.
func TestCooperativeMenuSourceWritesNoNeighbour(t *testing.T) {
	left, right := sideBySide(true, true)
	d := newCoopFakeDesktop(t, oneDisplay(), SubsequentResize, 0, left, right)
	defer d.close()

	d.focused = left
	noErr(t, d.session.PerformMenu("left-half"))
	noErr(t, d.session.PerformMenu("left-half"))

	if want := (Rect{0, 0, 1706, 1600}); left.frame != want {
		require.FailNowf(t, "test failure", "focused frame = %+v; want %+v", left.frame, want)
	}
	if len(right.writes) != 0 {
		require.FailNowf(t, "test failure", "right neighbour was written %v; a menu item must not resize it", right.writes)
	}
}

// A drag-to-snap placement resizes cooperatively, as a keyboard shortcut does.
func TestCooperativeDragSnapResizesNeighbour(t *testing.T) {
	left, right := sideBySide(true, true)
	d := newCoopFakeDesktop(t, oneDisplay(), SubsequentResize, 0, left, right)
	defer d.close()

	noErr(t, d.session.performWindow(&coopFakeHandle{window: left}, "left-half", nil, "", coop.SourceDragToSnap))
	noErr(t, d.session.performWindow(&coopFakeHandle{window: left}, "left-half", nil, "", coop.SourceDragToSnap))

	if want := (Rect{1706, 0, 854, 1600}); right.frame != want {
		require.FailNowf(t, "test failure", "right neighbour frame = %+v; want %+v after a drag snap", right.frame, want)
	}
}

// A window that cannot be resized stays where the action puts it, and its
// neighbour is not moved.
func TestCooperativeFixedSizeFocusedWindowPlansNothing(t *testing.T) {
	left, right := sideBySide(false, true)
	d := newCoopFakeDesktop(t, oneDisplay(), SubsequentResize, 0, left, right)
	defer d.close()

	d.act(left, "left-half")
	d.act(left, "left-half")

	if len(right.writes) != 0 {
		require.FailNowf(t, "test failure", "right neighbour was written %v; a fixed-size focused window must not cooperate", right.writes)
	}
}

// A window on another display does not take part, even when its edge meets the
// moved edge. The candidate filter keeps only windows that meet the destination.
func TestCooperativeNeighbourOnAnotherDisplayIgnored(t *testing.T) {
	displays := []Display{
		{Frame: Rect{0, 0, 1280, 1600}, Visible: Rect{0, 0, 1280, 1600}},
		{Frame: Rect{1280, 0, 1280, 1600}, Visible: Rect{1280, 0, 1280, 1600}},
	}
	left := &coopFakeWindow{id: 1, frame: Rect{0, 0, 1280, 1600}, resizable: true}
	other := &coopFakeWindow{id: 2, frame: Rect{1280, 0, 1280, 1600}, resizable: true}
	d := newCoopFakeDesktop(t, displays, SubsequentResize, 0, left, other)
	defer d.close()

	d.act(left, "left-half")
	d.act(left, "left-half")

	if want := (Rect{0, 0, 853, 1600}); left.frame != want {
		require.FailNowf(t, "test failure", "focused frame = %+v; want %+v", left.frame, want)
	}
	if len(other.writes) != 0 {
		require.FailNowf(t, "test failure", "window on the other display was written %v", other.writes)
	}
}

// A neighbour that refuses its write leaves the focused window at the edge it
// really has. The settling pass plans against the frame the neighbour kept.
func TestCooperativeRefusedNeighbourWriteSettles(t *testing.T) {
	left, right := sideBySide(true, true)
	right.land = func(Rect) Rect { return Rect{1280, 0, 1280, 1600} }
	d := newCoopFakeDesktop(t, oneDisplay(), SubsequentResize, 0, left, right)
	defer d.close()

	d.act(left, "left-half")
	d.act(left, "left-half")

	require.NotEmpty(t, right.writes, "right neighbour was never asked to shrink")
	if want := (Rect{1280, 0, 1280, 1600}); right.frame != want {
		require.FailNowf(t, "test failure", "right neighbour frame = %+v; it refused the write, so it should keep %+v", right.frame, want)
	}
	if left.frame.Width != 1280 {
		require.FailNowf(t, "test failure", "focused width = %g; want 1280, the edge the neighbour kept", left.frame.Width)
	}
}

// A neighbour that cooperated gets a history state, and its next repeat cycles
// from the frame it now has.
func TestCooperativeNeighbourHistoryCyclesOnRepeat(t *testing.T) {
	left, right := sideBySide(true, true)
	d := newCoopFakeDesktop(t, oneDisplay(), SubsequentResize, 0, left, right)
	defer d.close()

	d.act(left, "left-half")
	d.act(left, "left-half")

	idx := d.session.find(&coopFakeHandle{window: right})
	require.GreaterOrEqual(t, idx, 0, "right neighbour has no history state after cooperating")
	state := d.session.states[idx]
	if state.lastAction != "right-half" {
		require.FailNowf(t, "test failure", "neighbour lastAction = %q; want right-half", state.lastAction)
	}
	if state.lastFrame != right.frame {
		require.FailNowf(t, "test failure", "neighbour lastFrame = %+v; want its frame %+v", state.lastFrame, right.frame)
	}

	d.act(right, "right-half")

	if want := (Rect{854, 0, 1706, 1600}); right.frame != want {
		require.FailNowf(t, "test failure", "right neighbour repeat frame = %+v; want %+v", right.frame, want)
	}
	if want := (Rect{0, 0, 854, 1600}); left.frame != want {
		require.FailNowf(t, "test failure", "focused frame after the neighbour's repeat = %+v; want %+v", left.frame, want)
	}
}

// A cooperative placement learns the split it achieved, and the next half on that
// display uses it.
func TestCooperativeAchievedRatioIsLearned(t *testing.T) {
	left, right := sideBySide(true, true)
	d := newCoopFakeDesktop(t, oneDisplay(), SubsequentResize, 0, left, right)
	defer d.close()

	d.act(left, "left-half")
	d.act(left, "left-half")

	store := d.session.sideRatioStore()
	got := store.horizontalRatio(oneDisplay()[0].Visible, d.session.configuredSplitPercents())
	require.LessOrEqualf(t, math.Abs(got-1706.0/2560), 0.001, "learned horizontal split = %g; want the achieved %g", got, 1706.0/2560)
}

// Without a window source, as in a one-shot command or a test session, the
// placement is unchanged: the focused window moves and nothing else does.
func TestCooperativeWithoutWindowSourceMovesFocusedOnly(t *testing.T) {
	left, right := sideBySide(true, true)
	d := newCoopFakeDesktop(t, oneDisplay(), SubsequentResize, 0, left, right)
	defer d.close()
	d.session.cooperativeWindows = nil

	d.act(left, "left-half")
	d.act(left, "left-half")

	if want := (Rect{0, 0, 1706, 1600}); left.frame != want {
		require.FailNowf(t, "test failure", "focused frame = %+v; want %+v", left.frame, want)
	}
	if len(right.writes) != 0 {
		require.FailNowf(t, "test failure", "right neighbour was written %v without a window source", right.writes)
	}
}

// Upstream's WindowManager returns before the move's completion when the window
// is already at its target, so a move that needs no write runs no cleanup.
func TestCooperativeAlreadyAtTargetSkipsCleanup(t *testing.T) {
	frame := Rect{0, 0, 1280, 1600}
	require.True(t, (&coopMove{}).alreadyAtTarget(frame, frame), "an unplanned move onto the same frame should be already at its target")
	require.False(t, (&coopMove{}).alreadyAtTarget(frame, Rect{0, 0, 854, 1600}), "an unplanned move to another frame is not already at its target")
	planned := &coopMove{plan: &coopApplicationPlan{}}
	require.False(t, planned.alreadyAtTarget(frame, Rect{0, 0, 854, 1600}), "a planned move that needs writes is not already at its target")
	planned.achieved = true
	require.True(t, planned.alreadyAtTarget(frame, Rect{0, 0, 854, 1600}), "a planned move that needs no write is already at its target")
}
