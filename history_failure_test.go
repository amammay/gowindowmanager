package main

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// ffWindowState is the shared, scriptable model of one real window.
// Each handle the session opens points at the same state, the way two
// AXUIElement references point at one window.
type ffWindowState struct {
	id     string
	frame  Rect
	script []ffApply // consumed one entry per Apply; empty means adopt the requested frame
	gone   error     // when set, every Apply fails with it (window disappeared)
}

type ffApplyKind int

const (
	ffAdopt     ffApplyKind = iota // frame becomes the requested frame, no error
	ffReject                       // frame unchanged, error returned
	ffConstrain                    // frame becomes the step frame (app-enforced), a *constrainedPlacementError is returned
)

type ffApply struct {
	kind  ffApplyKind
	err   error
	frame Rect
}

var (
	errFFReject   = errors.New("ff: AX element rejected the write")
	errFFStale    = errors.New("ff: AX element is no longer valid")
	errFFOpen     = errors.New("ff: could not open focused window")
	errFFDisplays = errors.New("ff: display query failed")
	errFFRestore  = errors.New("ff: restore write rejected")
)

// ffConstrainedMsg is the text the native verification reports for a constrained write.
const ffConstrainedMsg = "window manager constrained placement (AX errors 0/0/0; actual frame differs from requested)"

func ffWin(id string, frame Rect) *ffWindowState { return &ffWindowState{id: id, frame: frame} }

// ffHandle is one historyWindow object. Frame reports the frame captured when
// the handle was opened, as the native focusedWindow does. Close is counted per
// handle so double closes and leaks are visible.
type ffHandle struct {
	state    *ffWindowState
	snapshot Rect
	closes   int
}

func (h *ffHandle) Frame() Rect { return h.snapshot }
func (h *ffHandle) Apply(r Rect) error {
	s := h.state
	if s.gone != nil {
		return s.gone
	}
	step := ffApply{kind: ffAdopt}
	if len(s.script) > 0 {
		step = s.script[0]
		s.script = s.script[1:]
	}
	switch step.kind {
	case ffReject:
		return step.err
	case ffConstrain:
		s.frame = step.frame
		return &constrainedPlacementError{Requested: r, Actual: step.frame, msg: ffConstrainedMsg}
	default:
		s.frame = r
		return nil
	}
}
func (h *ffHandle) Same(other historyWindow) bool {
	o, ok := other.(*ffHandle)
	return ok && o.state.id == h.state.id
}
func (h *ffHandle) Close() { h.closes++ }

type ffBackend struct {
	windows      map[string]*ffWindowState
	order        []string // window id returned by each successive open call
	handles      []*ffHandle
	opens        int
	openErr      error
	displayErr   error
	empty        bool
	displayCalls int
}

func newFFBackend(windows ...*ffWindowState) *ffBackend {
	b := &ffBackend{windows: map[string]*ffWindowState{}}
	for _, w := range windows {
		b.windows[w.id] = w
	}
	return b
}

func (b *ffBackend) queue(ids ...string) { b.order = append(b.order, ids...) }

func (b *ffBackend) open() (historyWindow, error) {
	b.opens++
	if b.openErr != nil {
		return nil, b.openErr
	}
	if len(b.order) == 0 {
		return nil, errors.New("ff: no scripted open left")
	}
	id := b.order[0]
	b.order = b.order[1:]
	s := b.windows[id]
	h := &ffHandle{state: s, snapshot: s.frame}
	b.handles = append(b.handles, h)
	return h, nil
}

func (b *ffBackend) displays() ([]Display, int, error) {
	b.displayCalls++
	if b.displayErr != nil {
		return nil, 0, b.displayErr
	}
	if b.empty {
		return nil, 0, nil
	}
	full := Rect{0, 0, 1200, 800}
	return []Display{{Frame: full, Visible: full}}, 0, nil
}

func ffSession(b *ffBackend, repeat bool, mode SubsequentExecutionMode) *actionSession {
	return &actionSession{open: b.open, displays: b.displays, repeatedMaximizeRestoresPrevious: repeat, subsequentExecutionMode: mode, selectedCycleSizes: defaultCycleSizeBits}
}

func ffSnapshot(s *actionSession) []historyState {
	out := make([]historyState, len(s.states))
	for i, st := range s.states {
		out[i] = *st
	}
	return out
}

func ffAssertStates(t *testing.T, s *actionSession, before []historyState) {
	t.Helper()
	if after := ffSnapshot(s); !reflect.DeepEqual(before, after) {
		t.Fatalf("session state changed by failed call:\nbefore=%+v\nafter =%+v", before, after)
	}
}

// ffAssertCloses checks the exact close count of every handle opened so far, in open order.
func ffAssertCloses(t *testing.T, b *ffBackend, want []int) {
	t.Helper()
	if len(b.handles) != len(want) {
		t.Fatalf("opened %d handles, want %d", len(b.handles), len(want))
	}
	for i, h := range b.handles {
		if h.closes != want[i] {
			t.Fatalf("handle %d (window %s) closed %d times, want %d", i, h.state.id, h.closes, want[i])
		}
	}
}

// ffRestoreUnavailable asserts the error a restore returns when nothing was tracked.
func ffRestoreUnavailable(t *testing.T, err error) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), "restore unavailable") {
		t.Fatalf("restore err=%v, want restore unavailable", err)
	}
}

type ffStep struct {
	action string
	fail   bool // reject the Apply of this call; the failed call must leave all state untouched
}

func ffWithoutFailures(steps []ffStep) []ffStep {
	var out []ffStep
	for _, st := range steps {
		if !st.fail {
			out = append(out, st)
		}
	}
	return out
}

// ffRunScenario runs steps against one window, injecting a rejected write for
// each fail step and asserting the session state is byte-for-byte unchanged by
// that call. It returns the window frame after every successful call, then after
// a final restore (which must return the original frame).
func ffRunScenario(t *testing.T, mode SubsequentExecutionMode, repeat bool, orig Rect, steps []ffStep) []Rect {
	t.Helper()
	w := ffWin("a", orig)
	b := newFFBackend(w)
	for range len(steps) + 1 { // one open per call, plus the final restore
		b.queue("a")
	}
	s := ffSession(b, repeat, mode)
	var frames []Rect
	for _, st := range steps {
		if st.fail {
			w.script = append(w.script, ffApply{kind: ffReject, err: errFFReject})
			before := ffSnapshot(s)
			frameBefore := w.frame
			if err := s.Perform(st.action); !errors.Is(err, errFFReject) {
				t.Fatalf("%s: injected rejection returned %v", st.action, err)
			}
			if w.frame != frameBefore {
				t.Fatalf("%s: rejected write moved the window to %+v", st.action, w.frame)
			}
			ffAssertStates(t, s, before)
			continue
		}
		if err := s.Perform(st.action); err != nil {
			t.Fatalf("%s: %v", st.action, err)
		}
		frames = append(frames, w.frame)
	}
	if err := s.Perform("restore"); err != nil {
		t.Fatalf("final restore: %v", err)
	}
	frames = append(frames, w.frame)
	if w.frame != orig {
		t.Fatalf("final restore frame=%+v want original %+v", w.frame, orig)
	}
	s.Close()
	return frames
}

func ffCompareFrames(t *testing.T, got, want []Rect) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("failed call changed later placements:\ngot =%+v\nwant=%+v", got, want)
	}
}

func TestFFFailedFirstPlacementTracksNothingAndClosesHandleOnce(t *testing.T) {
	w := ffWin("a", Rect{10, 10, 300, 200})
	w.script = []ffApply{{kind: ffReject, err: errFFReject}}
	b := newFFBackend(w)
	b.queue("a", "a")
	s := ffSession(b, false, SubsequentNone)
	if err := s.Perform("left-half"); !errors.Is(err, errFFReject) {
		t.Fatalf("err=%v want rejection", err)
	}
	if len(s.states) != 0 {
		t.Fatalf("failed first placement tracked %d windows", len(s.states))
	}
	if w.frame != (Rect{10, 10, 300, 200}) {
		t.Fatalf("rejected write moved window to %+v", w.frame)
	}
	ffAssertCloses(t, b, []int{1})
	ffRestoreUnavailable(t, s.Perform("restore"))
	ffAssertCloses(t, b, []int{1, 1})
	s.Close()
	ffAssertCloses(t, b, []int{1, 1})
}

func TestFFConstrainedFirstPlacementTracksRestoreFrame(t *testing.T) {
	orig := Rect{10, 10, 300, 200}
	constrained := Rect{0, 0, 640, 800}
	w := ffWin("a", orig)
	w.script = []ffApply{{kind: ffConstrain, frame: constrained}}
	b := newFFBackend(w)
	b.queue("a", "a")
	s := ffSession(b, false, SubsequentNone)
	if err := s.Perform("left-half"); !ffIsConstrained(err, constrained) {
		t.Fatalf("err=%v want constrained error at %+v", err, constrained)
	}
	if w.frame != constrained {
		t.Fatalf("constrained window frame=%+v want %+v", w.frame, constrained)
	}
	// Upstream records the restore frame before the write, so restore works.
	if len(s.states) != 1 {
		t.Fatalf("constrained first placement tracked %d windows, want 1", len(s.states))
	}
	ffAssertCloses(t, b, []int{0})
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if w.frame != orig {
		t.Fatalf("restore frame=%+v want %+v", w.frame, orig)
	}
	ffAssertCloses(t, b, []int{0, 1})
}

func TestFFFailedTrackedPlacementLeavesStateIdenticalAndRestoreOriginal(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	w := ffWin("a", orig)
	b := newFFBackend(w)
	b.queue("a", "a", "a")
	s := ffSession(b, false, SubsequentResize)
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	before := ffSnapshot(s)
	w.script = []ffApply{{kind: ffReject, err: errFFReject}}
	if err := s.Perform("left-half"); !errors.Is(err, errFFReject) {
		t.Fatalf("err=%v want rejection", err)
	}
	ffAssertStates(t, s, before)
	// Handle counts: the retained handle is untouched, the per-call handle closed once.
	ffAssertCloses(t, b, []int{0, 1})
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if w.frame != orig {
		t.Fatalf("restore frame=%+v want original %+v", w.frame, orig)
	}
	s.Close()
	ffAssertCloses(t, b, []int{1, 1, 1})
}

func TestFFFailedHalfResizeCycleIsInvisibleToLaterCalls(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	steps := []ffStep{{"left-half", false}, {"left-half", false}, {"left-half", true}, {"left-half", false}, {"left-half", false}}
	got := ffRunScenario(t, SubsequentResize, false, orig, steps)
	want := ffRunScenario(t, SubsequentResize, false, orig, ffWithoutFailures(steps))
	ffCompareFrames(t, got, want)
	// Pin the cycle itself: 1/2, 2/3, 1/3, 1/2 of the 1200pt display, then the original frame.
	ffCompareFrames(t, got, []Rect{{0, 0, 600, 800}, {0, 0, 800, 800}, {0, 0, 400, 800}, {0, 0, 600, 800}, orig})
}

func TestFFFailedThirdAndFourthCyclesAreInvisibleToLaterCalls(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	thirds := []ffStep{{"first-third", false}, {"first-third", false}, {"first-third", true}, {"first-third", false}, {"first-third", false}}
	got := ffRunScenario(t, SubsequentResize, false, orig, thirds)
	ffCompareFrames(t, got, ffRunScenario(t, SubsequentResize, false, orig, ffWithoutFailures(thirds)))
	ffCompareFrames(t, got, []Rect{{0, 0, 400, 800}, {400, 0, 400, 800}, {800, 0, 400, 800}, {0, 0, 400, 800}, orig})

	fourths := []ffStep{{"first-fourth", false}, {"first-fourth", true}, {"first-fourth", false}, {"first-fourth", false}, {"first-fourth", false}}
	ffCompareFrames(t,
		ffRunScenario(t, SubsequentResize, false, orig, fourths),
		ffRunScenario(t, SubsequentResize, false, orig, ffWithoutFailures(fourths)))
}

func TestFFFailedRepeatedMaximizeIsInvisibleAndRestoresPrevious(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	full := Rect{0, 0, 1200, 800}
	// The second call fails while it would have been the repeat-restore; the third
	// must still restore the pre-maximize frame, exactly as if the failure never happened.
	steps := []ffStep{{"maximize", false}, {"maximize", true}, {"maximize", false}, {"maximize", false}}
	got := ffRunScenario(t, SubsequentNone, true, orig, steps)
	ffCompareFrames(t, got, ffRunScenario(t, SubsequentNone, true, orig, ffWithoutFailures(steps)))
	ffCompareFrames(t, got, []Rect{full, orig, full, orig})
}

func TestFFTrackedWindowHandlesCloseOncePerCallAndRetainedOnlyUntilClose(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	w := ffWin("a", orig)
	b := newFFBackend(w)
	b.queue("a", "a", "a", "a")
	s := ffSession(b, false, SubsequentNone)
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	ffAssertCloses(t, b, []int{0})
	w.script = []ffApply{{kind: ffReject, err: errFFReject}}
	if err := s.Perform("right-half"); err == nil {
		t.Fatal("expected rejection")
	}
	ffAssertCloses(t, b, []int{0, 1})
	if err := s.Perform("right-half"); err != nil {
		t.Fatal(err)
	}
	ffAssertCloses(t, b, []int{0, 1, 1})
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	ffAssertCloses(t, b, []int{0, 1, 1, 1})
	s.Close()
	ffAssertCloses(t, b, []int{1, 1, 1, 1})
	s.Close()
	ffAssertCloses(t, b, []int{1, 1, 1, 1})
}

func TestFFDisplayFailuresTrackNothingAndCloseHandles(t *testing.T) {
	cases := []struct {
		name  string
		err   error
		empty bool
		want  error
	}{
		{"error", errFFDisplays, false, errFFDisplays},
		{"zero displays", nil, true, errNoDisplays},
	}
	for _, tc := range cases {
		t.Run(tc.name+"/new window", func(t *testing.T) {
			w := ffWin("a", Rect{10, 10, 300, 200})
			b := newFFBackend(w)
			b.queue("a")
			b.displayErr = tc.err
			b.empty = tc.empty
			s := ffSession(b, false, SubsequentNone)
			if err := s.Perform("left-half"); !errors.Is(err, tc.want) {
				t.Fatalf("err=%v want %v", err, tc.want)
			}
			if len(s.states) != 0 {
				t.Fatalf("tracked %d windows", len(s.states))
			}
			ffAssertCloses(t, b, []int{1})
			if w.frame != (Rect{10, 10, 300, 200}) {
				t.Fatalf("window moved to %+v", w.frame)
			}
		})
		t.Run(tc.name+"/tracked window", func(t *testing.T) {
			w := ffWin("a", Rect{10, 10, 300, 200})
			b := newFFBackend(w)
			b.queue("a", "a")
			s := ffSession(b, false, SubsequentNone)
			if err := s.Perform("left-half"); err != nil {
				t.Fatal(err)
			}
			before := ffSnapshot(s)
			frame := w.frame
			b.displayErr = tc.err
			b.empty = tc.empty
			if err := s.Perform("right-half"); !errors.Is(err, tc.want) {
				t.Fatalf("err=%v want %v", err, tc.want)
			}
			ffAssertStates(t, s, before)
			if w.frame != frame {
				t.Fatalf("window moved to %+v", w.frame)
			}
			ffAssertCloses(t, b, []int{0, 1})
		})
	}
}

func TestFFOpenFailureTracksNothingAndClosesNothing(t *testing.T) {
	w := ffWin("a", Rect{10, 10, 300, 200})
	b := newFFBackend(w)
	b.openErr = errFFOpen
	s := ffSession(b, false, SubsequentNone)
	if err := s.Perform("left-half"); !errors.Is(err, errFFOpen) {
		t.Fatalf("err=%v want open error", err)
	}
	if len(s.states) != 0 || len(b.handles) != 0 || b.displayCalls != 0 {
		t.Fatalf("states=%d handles=%d displayCalls=%d", len(s.states), len(b.handles), b.displayCalls)
	}

	// A tracked window whose open fails keeps its history and closes nothing.
	b.openErr = nil
	b.queue("a")
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	before := ffSnapshot(s)
	b.openErr = errFFOpen
	if err := s.Perform("restore"); !errors.Is(err, errFFOpen) {
		t.Fatalf("err=%v want open error", err)
	}
	ffAssertStates(t, s, before)
	ffAssertCloses(t, b, []int{0})
}

func TestFFDisappearedWindowKeepsStateAndNewWindowGetsFreshHistory(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	placed := Rect{0, 0, 600, 800}
	other := Rect{30, 30, 400, 300}
	a := ffWin("a", orig)
	bw := ffWin("b", other)
	b := newFFBackend(a, bw)
	b.queue("a", "a", "b", "b")
	s := ffSession(b, false, SubsequentNone)
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	before := ffSnapshot(s)

	// The window disappears: its element is stale, so the next write fails.
	a.gone = errFFStale
	if err := s.Perform("right-half"); !errors.Is(err, errFFStale) {
		t.Fatalf("err=%v want stale element", err)
	}
	ffAssertStates(t, s, before)
	ffAssertCloses(t, b, []int{0, 1})

	// A different window gets its own history, based on its own frame.
	if err := s.Perform("right-half"); err != nil {
		t.Fatal(err)
	}
	if len(s.states) != 2 {
		t.Fatalf("states=%d want 2 (dead window stays retained until eviction or Close)", len(s.states))
	}
	if s.states[1].restoreFrame != other {
		t.Fatalf("new window restoreFrame=%+v want its own %+v", s.states[1].restoreFrame, other)
	}
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if bw.frame != other {
		t.Fatalf("restore on new window frame=%+v want %+v", bw.frame, other)
	}
	if a.frame != placed {
		t.Fatalf("dead window frame changed to %+v", a.frame)
	}
	// The dead window's retained handle is only released by session Close.
	ffAssertCloses(t, b, []int{0, 1, 0, 1})
	s.Close()
	ffAssertCloses(t, b, []int{1, 1, 1, 1})
}

func TestFFSameIdentityHandlesShareHistory(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	a := ffWin("a", orig)
	b := newFFBackend(a)
	b.queue("a", "a")
	s := ffSession(b, false, SubsequentNone)
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if b.handles[0] == b.handles[1] {
		t.Fatal("test precondition: handles must be distinct objects")
	}
	if len(s.states) != 1 {
		t.Fatalf("same identity tracked %d states", len(s.states))
	}
	if a.frame != orig {
		t.Fatalf("second handle restored %+v want first handle's original %+v", a.frame, orig)
	}
	s.Close()
}

func TestFFDistinctIdentityWithIdenticalFramesDoesNotShareHistory(t *testing.T) {
	frame := Rect{0, 0, 800, 600}
	a := ffWin("a", frame)
	bw := ffWin("b", frame)
	b := newFFBackend(a, bw)
	b.queue("a", "b", "b", "b", "a")
	s := ffSession(b, false, SubsequentNone)
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	// b has the same frame as a but is a different window: it must not see a's history.
	ffRestoreUnavailable(t, s.Perform("restore"))
	if len(s.states) != 1 {
		t.Fatalf("states=%d want 1", len(s.states))
	}
	if err := s.Perform("right-half"); err != nil {
		t.Fatal(err)
	}
	if len(s.states) != 2 {
		t.Fatalf("states=%d want 2", len(s.states))
	}
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if bw.frame != frame {
		t.Fatalf("b restored %+v want its own %+v", bw.frame, frame)
	}
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if a.frame != frame {
		t.Fatalf("a restored %+v want its own %+v", a.frame, frame)
	}
	s.Close()
}

func TestFFBoundedRetentionEvictsFirstInsertedWindowAndEvictedIsFresh(t *testing.T) {
	n := maxTrackedWindows
	orig := Rect{5, 5, 50, 50}
	var windows []*ffWindowState
	var order []string
	for i := 0; i <= n; i++ {
		id := fmt.Sprint(i)
		windows = append(windows, ffWin(id, orig))
		if i < n {
			order = append(order, id)
		}
	}
	// Re-place window 0 after the table is full (a touch, not an insert), then add window n.
	order = append(order, "0", fmt.Sprint(n))
	b := newFFBackend(windows...)
	b.queue(order...)
	s := ffSession(b, false, SubsequentNone)
	defer s.Close()
	for i := 0; i < n; i++ {
		if err := s.Perform("left-half"); err != nil {
			t.Fatal(err)
		}
		if len(s.states) > n {
			t.Fatalf("tracked %d windows, bound is %d", len(s.states), n)
		}
	}
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if len(s.states) != n {
		t.Fatalf("touch changed tracked count to %d", len(s.states))
	}
	// Eviction is by first insertion (FIFO): window 0 is evicted even though it was the most recently placed.
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if len(s.states) != n {
		t.Fatalf("tracked %d windows after eviction, want %d", len(s.states), n)
	}
	if got := s.states[0].window.(*ffHandle).state.id; got != "1" {
		t.Fatalf("oldest retained window=%s want 1 (window 0 should be evicted)", got)
	}
	want := make([]int, len(b.handles))
	want[0] = 1 // evicted retained handle for window 0
	want[n] = 1 // per-call handle of the touch on window 0
	ffAssertCloses(t, b, want)

	// The evicted window has no history any more.
	b.queue("0", "0", "0")
	ffRestoreUnavailable(t, s.Perform("restore"))
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	// Its new history starts from the frame it has now, not from the evicted original.
	evictedFrame := windows[0].frame
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if evictedFrame == orig {
		t.Fatalf("test precondition: window 0 should have moved away from %+v", orig)
	}
	if windows[0].frame != evictedFrame {
		t.Fatalf("restore frame=%+v want the post-eviction baseline %+v (evicted original %+v was reused)", windows[0].frame, evictedFrame, orig)
	}
}

func TestFFSessionCloseReleasesRetainedHandlesOnceAndPerformAfterCloseIsFresh(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	a := ffWin("a", orig)
	b1 := ffWin("b", orig)
	c := ffWin("c", orig)
	b := newFFBackend(a, b1, c)
	b.queue("a", "b", "c", "a", "a", "a")
	s := ffSession(b, false, SubsequentNone)
	for range 3 {
		if err := s.Perform("left-half"); err != nil {
			t.Fatal(err)
		}
	}
	ffAssertCloses(t, b, []int{0, 0, 0})
	s.Close()
	ffAssertCloses(t, b, []int{1, 1, 1})
	if len(s.states) != 0 {
		t.Fatalf("states after Close=%d", len(s.states))
	}
	s.Close()
	ffAssertCloses(t, b, []int{1, 1, 1})

	// After Close the session behaves like a new one: the window has no history.
	ffRestoreUnavailable(t, s.Perform("restore"))
	ffAssertCloses(t, b, []int{1, 1, 1, 1})
	reopened := a.frame // the window's frame at reopen is the baseline for the fresh history
	if err := s.Perform("right-half"); err != nil {
		t.Fatal(err)
	}
	if len(s.states) != 1 || s.states[0].restoreFrame != reopened || reopened == orig {
		t.Fatalf("fresh session states=%d restoreFrame=%+v want reopen frame %+v (not original %+v)", len(s.states), s.states[0].restoreFrame, reopened, orig)
	}
	ffAssertCloses(t, b, []int{1, 1, 1, 1, 0})
	s.Close()
	s.Close()
	ffAssertCloses(t, b, []int{1, 1, 1, 1, 1})
}

func TestFFRestoreFailureLeavesStateAndRetrySucceeds(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	placed := Rect{0, 0, 600, 800}
	a := ffWin("a", orig)
	b := newFFBackend(a)
	b.queue("a", "a", "a")
	s := ffSession(b, false, SubsequentNone)
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	before := ffSnapshot(s)
	a.script = []ffApply{{kind: ffReject, err: errFFRestore}}
	if err := s.Perform("restore"); !errors.Is(err, errFFRestore) {
		t.Fatalf("err=%v want restore rejection", err)
	}
	ffAssertStates(t, s, before)
	if a.frame != placed {
		t.Fatalf("rejected restore moved window to %+v", a.frame)
	}
	ffAssertCloses(t, b, []int{0, 1})
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if a.frame != orig {
		t.Fatalf("retried restore frame=%+v want %+v", a.frame, orig)
	}
	ffAssertCloses(t, b, []int{0, 1, 1})
	s.Close()
}

func TestFFRestoreWithoutHistoryClosesItsHandleOnce(t *testing.T) {
	a := ffWin("a", Rect{1, 2, 30, 40})
	b := newFFBackend(a)
	b.queue("a")
	s := ffSession(b, false, SubsequentNone)
	ffRestoreUnavailable(t, s.Perform("restore"))
	if len(s.states) != 0 {
		t.Fatalf("restore without history tracked %d windows", len(s.states))
	}
	ffAssertCloses(t, b, []int{1})
	if b.displayCalls != 0 {
		t.Fatalf("restore queried displays %d times", b.displayCalls)
	}
}

func TestFFUnknownActionNeverOpensWindow(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	a := ffWin("a", orig)
	b := newFFBackend(a)
	b.queue("a")
	s := ffSession(b, false, SubsequentNone)
	err := s.Perform("not-a-real-action")
	if err == nil || !strings.Contains(err.Error(), "invalid action") {
		t.Fatalf("err=%v want invalid action", err)
	}
	if b.opens != 0 || len(b.handles) != 0 || b.displayCalls != 0 || len(s.states) != 0 {
		t.Fatalf("opens=%d handles=%d displayCalls=%d states=%d", b.opens, len(b.handles), b.displayCalls, len(s.states))
	}

	// On a tracked session it also changes nothing.
	b.queue("a")
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	before := ffSnapshot(s)
	opens := b.opens
	if err := s.Perform("bogus"); err == nil {
		t.Fatal("expected invalid action")
	}
	if b.opens != opens {
		t.Fatalf("invalid action opened a window (opens %d -> %d)", opens, b.opens)
	}
	ffAssertStates(t, s, before)
	s.Close()
}

// A constrained (app-enforced) write on a tracked window moves the window but
// returns an error. The next placement sees that moved frame, which is ours, and
// must not rebase restoreFrame onto it. Restore returns the pre-session frame.
func TestFFConstrainedTrackedPlacementDoesNotRebaseRestore(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	constrained := Rect{0, 0, 640, 800}
	a := ffWin("a", orig)
	b := newFFBackend(a)
	b.queue("a", "a", "a", "a")
	s := ffSession(b, false, SubsequentNone)
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	before := ffSnapshot(s)
	a.script = ffConstrainRefusedRealign(constrained)
	if err := s.Perform("right-half"); !ffIsConstrained(err, constrained) {
		t.Fatalf("err=%v want constrained error at %+v", err, constrained)
	}
	ffAssertStatesExceptMarker(t, s, before, constrained)
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if a.frame != orig {
		t.Fatalf("restore after constrained failure frame=%+v want pre-session %+v", a.frame, orig)
	}
	s.Close()
}

// ffConstrainRefusedRealign scripts a constrained write whose realignment write the
// application refuses. Realignment then leaves the constrained error as the reported
// failure, which these tests cover; the refused write leaves the frame unchanged.
func ffConstrainRefusedRealign(frame Rect) []ffApply {
	return []ffApply{{kind: ffConstrain, frame: frame}, {kind: ffReject, err: errFFReject}}
}

// ffIsConstrained reports whether err is a constrained placement error whose Actual frame is want.
func ffIsConstrained(err error, want Rect) bool {
	var ce *constrainedPlacementError
	return errors.As(err, &ce) && ce.Actual == want
}

// ffAssertStatesExceptMarker asserts every history field matches before, except the
// constrained marker, which must now be valid at marker.
func ffAssertStatesExceptMarker(t *testing.T, s *actionSession, before []historyState, marker Rect) {
	t.Helper()
	after := ffSnapshot(s)
	if len(after) != len(before) {
		t.Fatalf("tracked %d windows, want %d", len(after), len(before))
	}
	for i := range after {
		if !after[i].constrainedValid || after[i].constrainedFrame != marker {
			t.Fatalf("marker valid=%v frame=%+v, want valid at %+v", after[i].constrainedValid, after[i].constrainedFrame, marker)
		}
		after[i].constrainedValid = false
		after[i].constrainedFrame = Rect{}
	}
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("history changed by constrained failure beyond the marker:\nbefore=%+v\nafter =%+v", before, after)
	}
}

// ffMarker returns the marker of the single tracked window.
func ffMarker(t *testing.T, s *actionSession) (Rect, bool) {
	t.Helper()
	if len(s.states) != 1 {
		t.Fatalf("tracked %d windows, want 1", len(s.states))
	}
	return s.states[0].constrainedFrame, s.states[0].constrainedValid
}

// (a) A constrained failure, then a genuine user move to a third frame: the next
// placement rebases restoreFrame onto the user's frame, as before this change.
func TestFFConstrainedFailureThenUserMoveRebasesRestore(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	constrained := Rect{0, 0, 640, 800}
	user := Rect{50, 60, 220, 180}
	a := ffWin("a", orig)
	b := newFFBackend(a)
	b.queue("a", "a", "a", "a")
	s := ffSession(b, false, SubsequentNone)
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	a.script = ffConstrainRefusedRealign(constrained)
	if err := s.Perform("right-half"); !ffIsConstrained(err, constrained) {
		t.Fatalf("err=%v want constrained error", err)
	}
	a.frame = user // the user drags the window somewhere else entirely
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if a.frame != user {
		t.Fatalf("restore frame=%+v want the user's frame %+v", a.frame, user)
	}
	s.Close()
}

// (b) A constrained failure followed by an immediate restore returns the original
// frame and clears the marker.
func TestFFConstrainedFailureThenRestoreReturnsOriginalAndClearsMarker(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	constrained := Rect{0, 0, 640, 800}
	a := ffWin("a", orig)
	b := newFFBackend(a)
	b.queue("a", "a", "a")
	s := ffSession(b, false, SubsequentNone)
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	a.script = ffConstrainRefusedRealign(constrained)
	if err := s.Perform("right-half"); !ffIsConstrained(err, constrained) {
		t.Fatalf("err=%v want constrained error", err)
	}
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if a.frame != orig {
		t.Fatalf("restore frame=%+v want original %+v", a.frame, orig)
	}
	if _, valid := ffMarker(t, s); valid {
		t.Fatal("successful restore left the constrained marker set")
	}
	s.Close()
}

// (c) Two constrained failures with different actual frames, then a success, then
// restore: the original frame is returned, and the marker holds the newest Actual.
func TestFFTwoConstrainedFailuresThenSuccessRestoresOriginal(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	c1 := Rect{0, 0, 640, 800}
	c2 := Rect{0, 0, 1200, 500}
	a := ffWin("a", orig)
	b := newFFBackend(a)
	b.queue("a", "a", "a", "a", "a")
	s := ffSession(b, false, SubsequentNone)
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	a.script = ffConstrainRefusedRealign(c1)
	if err := s.Perform("right-half"); !ffIsConstrained(err, c1) {
		t.Fatalf("first constrained err=%v", err)
	}
	a.script = []ffApply{{kind: ffConstrain, frame: c2}}
	if err := s.Perform("top-half"); !ffIsConstrained(err, c2) {
		t.Fatalf("second constrained err=%v", err)
	}
	if got, valid := ffMarker(t, s); !valid || got != c2 {
		t.Fatalf("marker=%+v valid=%v want newest %+v", got, valid, c2)
	}
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if a.frame != orig {
		t.Fatalf("restore frame=%+v want original %+v", a.frame, orig)
	}
	s.Close()
}

// (d) Constrained failure, then a plain rejected write (marker survives), then a
// success, then restore: the original frame is returned.
func TestFFConstrainedThenPlainFailureKeepsMarkerThenSuccessRestoresOriginal(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	constrained := Rect{0, 0, 640, 800}
	a := ffWin("a", orig)
	b := newFFBackend(a)
	b.queue("a", "a", "a", "a", "a")
	s := ffSession(b, false, SubsequentNone)
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	a.script = ffConstrainRefusedRealign(constrained)
	if err := s.Perform("right-half"); !ffIsConstrained(err, constrained) {
		t.Fatalf("err=%v want constrained error", err)
	}
	before := ffSnapshot(s)
	a.script = []ffApply{{kind: ffReject, err: errFFReject}}
	if err := s.Perform("left-half"); !errors.Is(err, errFFReject) {
		t.Fatalf("err=%v want rejection", err)
	}
	ffAssertStates(t, s, before)
	if got, valid := ffMarker(t, s); !valid || got != constrained {
		t.Fatalf("plain failure changed marker to %+v valid=%v", got, valid)
	}
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if a.frame != orig {
		t.Fatalf("restore frame=%+v want original %+v", a.frame, orig)
	}
	s.Close()
}

// (e) A constrained failure mid half-cycle in resize mode: the next same-action
// call starts the cycle from the beginning (half width) rather than continuing it.
func TestFFConstrainedFailureMidHalfCycleRestartsCycle(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	constrained := Rect{0, 0, 900, 800}
	a := ffWin("a", orig)
	b := newFFBackend(a)
	b.queue("a", "a", "a", "a", "a")
	s := ffSession(b, false, SubsequentResize)
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if a.frame != (Rect{0, 0, 800, 800}) {
		t.Fatalf("second left-half frame=%+v want 2/3 width", a.frame)
	}
	// The third step of the cycle is constrained by the app.
	a.script = []ffApply{{kind: ffConstrain, frame: constrained}}
	if err := s.Perform("left-half"); !ffIsConstrained(err, constrained) {
		t.Fatalf("err=%v want constrained error", err)
	}
	// The next same-action call starts the cycle from the beginning: half width.
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if a.frame != (Rect{0, 0, 600, 800}) {
		t.Fatalf("after constrained failure frame=%+v want the cycle restarted at 1/2 width {0 0 600 800}", a.frame)
	}
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if a.frame != orig {
		t.Fatalf("restore frame=%+v want original %+v", a.frame, orig)
	}
	s.Close()
}

// (f) A successful placement clears the marker, so a later user move to exactly the
// old constrained frame is a genuine external move and rebases restoreFrame.
func TestFFMarkerClearedBySuccessMakesOldConstrainedFrameAUserMove(t *testing.T) {
	orig := Rect{100, 100, 300, 200}
	constrained := Rect{0, 0, 640, 800}
	a := ffWin("a", orig)
	b := newFFBackend(a)
	b.queue("a", "a", "a", "a", "a")
	s := ffSession(b, false, SubsequentNone)
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	a.script = ffConstrainRefusedRealign(constrained)
	if err := s.Perform("right-half"); !ffIsConstrained(err, constrained) {
		t.Fatalf("err=%v want constrained error", err)
	}
	if err := s.Perform("right-half"); err != nil {
		t.Fatal(err)
	}
	if _, valid := ffMarker(t, s); valid {
		t.Fatal("successful placement left the constrained marker set")
	}
	a.frame = constrained // the user moves the window onto the old constrained frame
	if err := s.Perform("left-half"); err != nil {
		t.Fatal(err)
	}
	if err := s.Perform("restore"); err != nil {
		t.Fatal(err)
	}
	if a.frame != constrained {
		t.Fatalf("restore frame=%+v want the user's frame %+v", a.frame, constrained)
	}
	s.Close()
}

// (g) A constrained failure on a never-tracked window tracks nothing.
func TestFFConstrainedFailureOnUntrackedWindowKeepsRestoreFrameThroughMarker(t *testing.T) {
	orig := Rect{10, 10, 300, 200}
	constrained := Rect{0, 0, 640, 800}
	w := ffWin("a", orig)
	w.script = []ffApply{{kind: ffConstrain, frame: constrained}}
	b := newFFBackend(w)
	b.queue("a", "a")
	s := ffSession(b, false, SubsequentNone)
	if err := s.Perform("left-half"); !ffIsConstrained(err, constrained) {
		t.Fatalf("err=%v want constrained error", err)
	}
	// A following action must not take the constrained frame for a user move.
	if err := s.Perform("right-half"); err != nil {
		t.Fatal(err)
	}
	if got := s.states[0].restoreFrame; got != orig {
		t.Fatalf("restoreFrame=%+v want %+v", got, orig)
	}
}
